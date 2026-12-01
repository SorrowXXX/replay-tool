package main

import (
	"fmt"
	"sort"
	"strings"

	"github.com/wnc-replay/replay-tool/analysis"
	"github.com/wnc-replay/replay-tool/dissect"
	"github.com/wnc-replay/replay-tool/stream"
)

// buildPlayerLife converts the HUD life series of the dissect reader into
// analysis.PlayerLife (RE pass 2: H-320, H-321, H-323 validated; H-322 probable).
func buildPlayerLife(reader *dissect.Reader, roundDuration float32) []analysis.PlayerLife {
	h := reader.HUD
	if h == nil || h.Clock == nil {
		return nil
	}
	rd := float64(roundDuration)
	var out []analysis.PlayerLife
	for _, p := range h.Players {
		if len(p.Samples) == 0 && len(p.Events) == 0 {
			continue
		}
		pl := analysis.PlayerLife{PlayerIndex: p.PlayerIndex, Username: p.Name, EntityID: p.Pawn}
		for _, s := range p.Samples {
			pl.Health = append(pl.Health, analysis.HealthSample{
				Tick:      s.Tick,
				TimeSecs:  float32(h.Clock.Elapsed(s.Tick, rd)),
				Health:    s.Health,
				MaxHealth: s.MaxHealth,
				LifeState: stream.LifeStateName(s.State),
			})
		}
		for _, e := range p.Events {
			typ := "death"
			if e.State == stream.LifeDBNO {
				typ = "dbno"
			}
			cd, _ := h.Clock.Countdown(e.Tick)
			pl.Events = append(pl.Events, analysis.LifeEvent{
				Type:          typ,
				Tick:          e.Tick,
				TimeSecs:      float32(h.Clock.Elapsed(e.Tick, rd)),
				CountdownSecs: cd,
			})
		}
		out = append(out, pl)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].PlayerIndex, out[j].PlayerIndex
		if a < 0 || b < 0 {
			return a >= 0 && b < 0
		}
		return a < b
	})
	return out
}

// dbnoGameEvents returns one "dbno" game event per PlayerLifeState -> 3
// transition, timed like the other game events (roundDuration - countdown).
func dbnoGameEvents(life []analysis.PlayerLife, roundDuration float32) []analysis.GameEvent {
	var out []analysis.GameEvent
	for _, pl := range life {
		for _, e := range pl.Events {
			if e.Type != "dbno" {
				continue
			}
			t := roundDuration - float32(e.CountdownSecs)
			if t < 0 {
				t = 0
			}
			out = append(out, analysis.GameEvent{Type: "dbno", TimeSecs: t, Text: pl.Username + " downed"})
		}
	}
	return out
}

// entityMapQuality describes how players were matched to their pawn entity.
func entityMapQuality(reader *dissect.Reader) string {
	var legacy []string
	for i, m := range reader.EntityMapMethod {
		if m == dissect.MapByAccount || m == dissect.MapByName {
			continue
		}
		name := ""
		if i < len(reader.Header.Players) {
			name = reader.Header.Players[i].Username
		}
		legacy = append(legacy, fmt.Sprintf("%s (%s)", name, m))
	}
	msg := "pawn of each player from its account id64 (header player id = 0xC845D4EE of the HUD PlayerViewModel) and the ControllerChannel element with g&0x02 (H-220, validated 234/234 on 24 rounds); the former init-order fallback and spawn swap were wrong for 78/236 players"
	if len(reader.EntityMapMethod) == 0 {
		return "legacy mapping only: the replay does not follow the Y11S1 file model; init-order fallback known to be wrong (pass 2)"
	}
	if len(legacy) > 0 {
		msg += "; NOT resolved by the rule, legacy last resort or unmapped (unreliable): " + strings.Join(legacy, ", ")
	}
	return msg
}
