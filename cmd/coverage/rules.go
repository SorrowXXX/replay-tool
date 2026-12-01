package main

// Knowledge base used by the coverage engine.
//
// Every time a field is decoded (and implemented in dissect/ or analysis/),
// add it here too so the coverage report reflects real progress. Keep this file
// in sync with docs/BINARY_FORMAT.md.

// Confidence of a known property hash.
const (
	Probable  = levelProbable // value pattern understood, semantics not cross-validated
	Confirmed = levelDecoded  // semantics validated and used by the parser
)

type knownHash struct {
	Name       string
	Confidence level
}

// knownHashes maps a u32 property hash (as it appears little-endian after a
// 0x22 / 0x23 TLV marker) to its meaning.
var knownHashes = map[uint32]knownHash{
	// Stream patterns handled by dissect listeners (bytes after the 0x22 marker).
	0xDC9B9407: {"player record", Confirmed},
	0xE40B26A9: {"attacker operator swap", Confirmed},
	0xCA9998AF: {"spawn point / SPAWN-system sentinel", Confirmed},
	0xC9EF071F: {"round timer tick (countdown seconds)", Confirmed},
	0x8BE53459: {"match feedback (kill/DBNO/death)", Confirmed},
	0xD958C8A9: {"defuser timer", Confirmed},
	0x804FDAEC: {"scoreboard score", Confirmed},
	0x9DB1D21C: {"scoreboard kills", Confirmed},
	0x9E7F734D: {"scoreboard assists", Confirmed},
	0xDE96CA77: {"ammo block", Confirmed},
	0x85CC855F: {"weapon init block", Confirmed},
	0xBA3C13D9: {"kill: attacker username", Confirmed},

	// Ammo TLVs.
	0x29C80A40: {"ammo: magazine", Confirmed},
	0x3E6D5B6D: {"ammo: loaded (mag + chambered)", Confirmed},
	0xAA4BBC34: {"ammo: reserve", Confirmed},
	0x0A44F556: {"ammo: init counter", Probable},
	0x219E95DE: {"ammo: grand total", Confirmed},
	0x653E26DD: {"ammo: running total", Confirmed},

	// Kill record TLVs.
	0xD13DA88D: {"kill: attacker team + 1", Confirmed},
	0x3187B853: {"kill: victim team + 1", Confirmed},
	0x70DE98C1: {"kill: killer team", Confirmed},
	0x700F19AC: {"kill: target username", Confirmed},
	0x507B2E78: {"kill: target team", Confirmed},
	0x4EA45BC3: {"kill: headshot flag", Confirmed},
	0x65DD6CF8: {"kill: canonical weapon hash", Confirmed},
	0x41B24805: {"kill: cumulative kill count", Confirmed},
	0x7F29E296: {"kill: DBNO marker", Confirmed},
	0xF32D7DF5: {"kill: DBNO finish flag", Confirmed},
	0x56B4E07A: {"kill: DBNO knocker team", Confirmed},
	0xD241FB6C: {"kill: DBNO finisher team", Confirmed},
	0x790009E3: {"kill: reserved sentinel (all FF)", Confirmed},
	0x8F0292B5: {"kill: reserved (always 0)", Confirmed},
	0x5BC4BC84: {"kill: Y11 metadata 1/2 (semantics unknown)", Probable},
	0x37BF3E90: {"kill: kill-type marker (always 1)", Confirmed},
	0x0B64ADA5: {"kill: reserved (always 0)", Confirmed},
	0x6C463718: {"round timestamp ms", Confirmed},
	0xC9527BDD: {"kill: damage / max health", Confirmed},
	0xFB9DBF08: {"kill: range factor", Confirmed},
	0xA5F688E7: {"kill: hit zone", Confirmed},
	0x2219EC10: {"kill: sub-stream flag", Confirmed},
	0xEDB81094: {"kill: extra enum A", Probable},
	0x694D0B82: {"kill: extra enum B", Probable},
	0xC470472F: {"kill: extra enum C", Probable},

	// Gadget inventory.
	0x4FBDD114: {"gadget inventory: primary count", Confirmed},
	0x44186B66: {"gadget inventory: secondary count", Confirmed},

	// Health block (also matched as [ref8][hash][f32] records, see healthHashes).
	0x4171D3C3: {"health", Confirmed},
	0x848F67CF: {"health: time-related float", Probable},
	0xF634093A: {"health: hit/tick counter", Probable},
	0x475BB68B: {"health: damage rate (hit type)", Confirmed},
	0xC2D846F8: {"health: max health", Confirmed},

	// Per-entity catalogue (0x23 marker) — mostly probable.
	0xA374F4B6: {"entity tick / sequence counter", Probable},
	0xA80080B0: {"entity active flag", Probable},
	0xD373835C: {"animation lerp", Probable},
	0x54E5D055: {"animation lerp", Probable},
	0xC13FD73B: {"visibility flag", Probable},
	0xC1406A0D: {"speed scalar / anim timer", Probable},
	0x0AD3AA3E: {"parent / owner entity ref", Probable},
	0x6252FDFF: {"state enum 0..2", Probable},
	0x2477AC66: {"state enum 0..3", Probable},
	0xEC0D4FF6: {"lerp 0..1 (defuser/drone?)", Probable},
	0xD48DDCA4: {"boolean flag", Probable},
	0xA436B096: {"animation lerp", Probable},
	0x88BE9E0E: {"session item id", Probable},
	0xAFB7ACBC: {"sub-stream presence marker", Probable},
	0xD55F88F8: {"boolean flag", Probable},
	0x78B46D4F: {"boolean flag", Probable},
	0x4E254E7C: {"operator role-portrait id", Probable},
}

// healthHashes are stored as fixed [ref8][hash u32][f32] records (no marker).
var healthHashes = []uint32{0x4171D3C3, 0x848F67CF, 0xF634093A, 0x475BB68B, 0xC2D846F8}

// loadoutSlotHashes: [GameID u64][auxHash u32][category u32] 16-byte records.
var loadoutSlotHashes = []uint32{0xC2C7C124, 0x651572EE, 0x70DAB934, 0x9B559835, 0xAFB455D8, 0x1DA32C08}

// fixedPatterns are byte sequences whose full length is decoded.
var fixedPatterns = []struct {
	Name  string
	Bytes []byte
}{
	{"game action: reinforce complete", []byte{0x46, 0, 0, 0, 0, 0, 0, 0, 0x04, 0x35}},
	{"game action: gadget deployed", []byte{0x50, 0, 0, 0, 0, 0, 0, 0, 0x04, 0x3F}},
}

var (
	boneHead  = []byte{0x02, 0x00, 0x70, 0x88, 0x98, 0x58} // + 36 bytes payload
	boneChest = []byte{0x00, 0x2C, 0x36, 0x14, 0x9B}       // + 36 bytes payload
	cameraSig = []byte{0xA5, 0xF3, 0xB2, 0xA5}             // u32 0xa5b2f3a5 LE, + 01 [4] 02 [quat 16]
	ammoSig   = []byte{0x77, 0xCA, 0x96, 0xDE}
)
