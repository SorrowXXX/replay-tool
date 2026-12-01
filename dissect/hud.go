package dissect

import (
	"fmt"
	"strings"

	"github.com/rs/zerolog/log"
	"github.com/wnc-replay/replay-tool/stream"
)

// Player <-> entity mapping methods, reported per header player in
// Reader.EntityMapMethod and in analysis.dataQuality.
const (
	MapByAccount     = "account_id"        // H-220: header player id = account id64 of the HUD player, pawn from ControllerChannel
	MapByName        = "replay_user_name"  // H-220 through ReplayUserName when the header id is missing
	MapLegacyIDScan  = "legacy_id_scan"    // last resort: raw search of the header id followed by an entity ref
	MapLegacyInitOrd = "legacy_init_order" // last resort: init-block order (wrong 45/78 times in pass 2)
	MapNone          = "none"
)

// HUDPlayerState is what the HUD stream says about one player.
type HUDPlayerState struct {
	PlayerIndex int // header player index, -1 when the HUD player is not in the header
	Name        string
	AccountID   uint64
	Pawn        uint32 // pawn entity ref (low 32 bits of the ref8; the high bits are 0)
	Samples     []stream.LifeSample
	Events      []stream.LifeEvent
}

// HUDState holds the data read from the HUDChannel and ControllerChannel
// streams (RE pass 2). Nil when the replay does not follow the Y11S1 file model.
type HUDState struct {
	Players []HUDPlayerState
	Clock   *stream.Clock
}

// PlayerByIndex returns the HUD state of header player i, or nil.
func (h *HUDState) PlayerByIndex(i int) *HUDPlayerState {
	if h == nil {
		return nil
	}
	for k := range h.Players {
		if h.Players[k].PlayerIndex == i {
			return &h.Players[k]
		}
	}
	return nil
}

// readHUD parses the HUD and Controller streams of r.b and fills r.HUD. It
// returns the pawn mapping by account id (H-220): entity ref -> player index.
func (r *Reader) readHUD() map[uint32]int {
	entityToPlayer := map[uint32]int{}
	r.EntityMapMethod = make([]string, len(r.Header.Players))
	for i := range r.EntityMapMethod {
		r.EntityMapMethod[i] = MapNone
	}
	f, ok := stream.Frame(r.b)
	if !ok {
		log.Debug().Msg("hud: file model not found")
		return entityToPlayer
	}
	ops := stream.HUDOps(r.b, f)
	ctrl := stream.ControllerElems(r.b, f)
	hp := stream.Players(ops, ctrl)
	clock := stream.NewClock(ops)
	h := &HUDState{Clock: clock}

	byID := map[uint64]int{}
	byName := map[string]int{}
	for i, p := range r.Header.Players {
		if p.ID != 0 {
			byID[p.ID] = i
		}
		if p.Username != "" {
			byName[strings.ToLower(p.Username)] = i
		}
	}
	claimed := map[int]bool{}
	for _, p := range hp {
		st := HUDPlayerState{PlayerIndex: -1, Name: p.Name, AccountID: p.AccountID}
		if p.Pawn>>32 == 0 {
			st.Pawn = uint32(p.Pawn)
		}
		method := ""
		if i, ok := byID[p.AccountID]; ok && p.AccountID != 0 && !claimed[i] {
			st.PlayerIndex, method = i, MapByAccount
		} else if i, ok := byName[strings.ToLower(p.Name)]; ok && !claimed[i] {
			st.PlayerIndex, method = i, MapByName
		}
		if st.PlayerIndex >= 0 {
			claimed[st.PlayerIndex] = true
			if st.Pawn != 0 {
				if _, dup := entityToPlayer[st.Pawn]; !dup {
					entityToPlayer[st.Pawn] = st.PlayerIndex
					r.EntityMapMethod[st.PlayerIndex] = method
					log.Debug().Str("player", r.Header.Players[st.PlayerIndex].Username).
						Uint32("entityRef", st.Pawn).Str("method", method).Msg("entity_map_account")
				}
			}
		}
		st.Samples, st.Events = stream.LifeTimeline(ops, p.LifeObj, clock.ActionStart)
		h.Players = append(h.Players, st)
	}
	// Header players without a HUD PlayerViewModel: the header id is the
	// account id64, so the ControllerChannel half of the rule still applies.
	pawns := stream.PawnsByAccount(ctrl)
	for i, p := range r.Header.Players {
		if claimed[i] || p.ID == 0 {
			continue
		}
		pv, ok := pawns[p.ID]
		if !ok || pv.Pawn>>32 != 0 || pv.Pawn == 0 {
			continue
		}
		if _, dup := entityToPlayer[uint32(pv.Pawn)]; dup {
			continue
		}
		claimed[i] = true
		entityToPlayer[uint32(pv.Pawn)] = i
		r.EntityMapMethod[i] = MapByAccount
		log.Debug().Str("player", p.Username).Uint32("entityRef", uint32(pv.Pawn)).Msg("entity_map_account_no_hud")
	}
	r.HUD = h
	return entityToPlayer
}

// correctKillTimes sets the time of each killfeed Kill / Death to the death
// time of its victim (PlayerLifeState -> 4, H-323) when one is known: the
// countdown in effect at the death tick. Kill messages are re-written by the
// game each time a new message arrives (H-324), so the time at which the
// analyzer meets a message is not always its creation time.
func (r *Reader) correctKillTimes() {
	if r.HUD == nil || r.HUD.Clock == nil {
		return
	}
	used := map[int]map[int]bool{} // player index -> death event index already used
	for i := range r.MatchFeedback {
		u := &r.MatchFeedback[i]
		victim := u.Target
		if u.Type == Death {
			victim = u.Username
		} else if u.Type != Kill {
			continue
		}
		vi := r.PlayerIndexByUsername(victim)
		hs := r.HUD.PlayerByIndex(vi)
		if vi < 0 || hs == nil {
			continue
		}
		best, bestDiff := -1, 0.0
		for k, ev := range hs.Events {
			if ev.State != stream.LifeDead || used[vi][k] {
				continue
			}
			cd, ok := r.HUD.Clock.Countdown(ev.Tick)
			if !ok {
				continue
			}
			d := float64(cd) - u.TimeInSeconds
			if d < 0 {
				d = -d
			}
			if best < 0 || d < bestDiff {
				best, bestDiff = k, d
			}
		}
		if best < 0 {
			continue
		}
		if used[vi] == nil {
			used[vi] = map[int]bool{}
		}
		used[vi][best] = true
		cd, _ := r.HUD.Clock.Countdown(hs.Events[best].Tick)
		if float64(cd) != u.TimeInSeconds {
			log.Debug().Str("victim", victim).Float64("from", u.TimeInSeconds).Int("to", cd).Msg("kill_time_corrected")
		}
		u.TimeInSeconds = float64(cd)
		u.Time = formatCountdown(cd)
	}
}

func formatCountdown(s int) string { return fmt.Sprintf("%d:%02d", s/60, s%60) }
