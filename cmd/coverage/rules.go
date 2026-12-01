package main

// Knowledge base used by the coverage engine.
//
// Every time a field is decoded (and implemented in dissect/ or analysis/),
// add it here too so the coverage report reflects real progress. Keep this file
// in sync with docs/BINARY_FORMAT.md.
//
// Levels (see scan.go): a validated *structure* makes bytes at least "framed";
// a field whose *meaning* is validated against ground truth is "decoded"; a
// meaning that is only probable is "probable". Never mark "decoded" on the sole
// basis of a structure. Hypothesis ids (H-xxx) refer to re-work/hypotheses.md.

// Confidence of a known property hash.
const (
	Probable  = levelProbable // value pattern understood, semantics not cross-validated
	Confirmed = levelDecoded  // semantics validated against ground truth
)

type knownHash struct {
	Name       string
	Confidence level
}

// knownHashes maps a u32 property hash (the hash of a 0x22 / 0x23 / 0x26 /
// 0x1A / 0x1B / 0x1E operation of the property stream, H-302) to its meaning.
//
// Pass 1 (decision D-1): "decoded" is reserved for names cross-checked against
// ground truth (slots H-101, HealthRatio, 0xD13DA88D) and for the semantics the
// analyzer already parses and that pass 1 did not contradict. Every other name
// from re-work/hashes.md is "probable"; names marked "douteux" there are not
// used. Meanings contradicted by pass 1 (D-3) were downgraded and renamed.
var knownHashes = map[uint32]knownHash{
	// Semantics parsed by dissect listeners, not contradicted by pass 1.
	0xDC9B9407: {"ReplayUserName (player record)", Confirmed},
	0xE40B26A9: {"attacker operator swap", Confirmed},
	0xCA9998AF: {"LocationName (spawn point)", Confirmed},
	0xC9EF071F: {"round timer tick (countdown seconds)", Confirmed},
	0x8BE53459: {"match feedback (kill/DBNO/death)", Confirmed},
	0xD958C8A9: {"defuser timer", Confirmed},
	0x804FDAEC: {"MatchScore (scoreboard score)", Confirmed},
	0x9DB1D21C: {"MatchKills (scoreboard kills)", Confirmed},
	0x9E7F734D: {"MatchAssists (scoreboard assists)", Confirmed},
	0xDE96CA77: {"ammo block", Confirmed},
	0x85CC855F: {"weapon init block", Confirmed},
	0x219E95DE: {"ammo: grand total", Confirmed},
	0x653E26DD: {"ammo: running total", Confirmed},

	// Kill / killfeed operations (channels 1 and 3 of 0x0BDD8FA9, H-306).
	0xBA3C13D9: {"KillerName", Confirmed},
	0x700F19AC: {"VictimName", Confirmed},
	0x4EA45BC3: {"IsHeadshot", Confirmed},
	0xD13DA88D: {"kill: killer team + 1", Confirmed}, // validated 220/220 (D-3)
	0x3187B853: {"kill: victim team + 1", Confirmed},
	0x65DD6CF8: {"kill: canonical weapon hash", Confirmed},
	0x56B4E07A: {"kill: DBNO knocker team", Confirmed},
	0xD241FB6C: {"kill: DBNO finisher team", Confirmed},
	0x8F0292B5: {"kill: reserved (always 0)", Confirmed},
	0x37BF3E90: {"kill: kill-type marker (always 1)", Confirmed},
	0x0B64ADA5: {"kill: reserved (always 0)", Confirmed},
	0x6C463718: {"round timestamp ms", Confirmed},
	0x2219EC10: {"kill: sub-stream flag", Confirmed},
	0x5BC4BC84: {"kill: Y11 metadata 1/2 (semantics unknown)", Probable},
	0xEDB81094: {"kill: extra enum A", Probable},
	0x694D0B82: {"kill: extra enum B", Probable},
	// D-3 corrections: these are not team / damage / range / hit zone.
	0x70DE98C1: {"KillerColor (not team + 1)", Probable},
	0x507B2E78: {"VictimColor (not team + 1)", Probable},
	0xFB9DBF08: {"HealthRatio (Health / MaxHealth)", Confirmed}, // ex "killRange", 852/854
	0xC9527BDD: {"PreviousHealthRatio", Probable},               // ex "killDamage"
	0xA5F688E7: {"PlayerLifeState", Probable},                   // ex "hitZone", not headshot-related
	0x41B24805: {"Index", Probable},                             // ex "cumulative kill count"
	0x7F29E296: {"Duration", Probable},                          // ex "DBNO marker", always 5.0
	0xF32D7DF5: {"StartAnimation", Probable},                    // ex "DBNO finish flag"
	0x790009E3: {"Message", Probable},                           // localized-string id
	0xC470472F: {"KillCount", Probable},

	// Ammo (H-104): AmmoLeft is the reserve, TotalAmmo drops by one per shot.
	0x29C80A40: {"TotalAmmo", Probable},
	0x3E6D5B6D: {"AmmoLeft", Probable},
	0xAA4BBC34: {"MagazineCount", Probable},
	0x0A44F556: {"MagazineSize", Probable},
	0x4FBDD114: {"Ammo", Probable},
	0x44186B66: {"Count", Probable},

	// Per-entity catalogue (pass 0 guesses, renamed by pass 1 when a name exists).
	0xA374F4B6: {"entity tick / sequence counter", Probable},
	0xA80080B0: {"entity active flag", Probable},
	0xD373835C: {"ProgressRatio", Probable},
	0x54E5D055: {"RefillRatio", Probable},
	0xC13FD73B: {"IsEquipped", Probable},
	0xC1406A0D: {"Angle", Probable},
	0x0AD3AA3E: {"UniqueID", Probable},
	0x6252FDFF: {"State", Probable},
	0x2477AC66: {"EquippedWeaponType", Probable},
	0xEC0D4FF6: {"lerp 0..1 (defuser/drone?)", Probable},
	0xD48DDCA4: {"CanFire", Probable},
	0xA436B096: {"animation lerp", Probable},
	0x88BE9E0E: {"session item id", Probable},
	0xAFB7ACBC: {"sub-stream presence marker", Probable},
	0xD55F88F8: {"IsReloading", Probable},
	0x78B46D4F: {"IsAiming", Probable},
	0x4E254E7C: {"operator role-portrait id", Probable},

	// Names from re-work/hashes.md, status "probable" (H-100, H-102..H-108).
	0xB5F44CC8: {"CooldownRatio", Probable},
	0x9B814FCB: {"ResourceProgressRatio", Probable},
	0xEB28D56F: {"ActiveReticleType", Probable},
	0x5B35A4C7: {"OverlayType", Probable},
	0x104B8E5C: {"ResourceStatus", Probable},
	0x5438EED9: {"IsConnecting", Probable},
	0xB23048FE: {"HasCooldown", Probable},
	0x8485355B: {"DroneState", Probable},
	0x01820DFD: {"IsDeployed", Probable},
	0x05ABF5B3: {"IsInfinite", Probable},
	0x7300948E: {"IsActive", Probable},
	0x1A8B9A95: {"IsAvailable", Probable},
	0x5016F6EB: {"ActiveReticle", Probable},
	0x2E4CD7C7: {"CooldownStatus", Probable},
	0x8801B1A6: {"ObservedOperatorIcon", Probable},
	0x9A52D8F5: {"IsRefilling", Probable},
	0x831A1DF8: {"IsCritical", Probable},
	0x133AE83C: {"HasGauge", Probable},
	0xDC43B23E: {"MaxAmmo", Probable},
	0xEB7FA3E9: {"DefuserInteractionProgress", Probable},
	0x9787C28F: {"GadgetType", Probable},
	0x09CAAEDE: {"IsOwner", Probable},
	0xC43218CC: {"SelectedWeaponType", Probable},
	0x457AEBA0: {"GadgetName", Probable},
	0xC9762625: {"Health", Probable},
	0x9E86393A: {"IsVisible", Probable},
	0x30EF638D: {"IsPrimaryWeapon", Probable},
	0x4CF6B9B5: {"IsSelected", Probable},
	0x3D4324F5: {"IsLethal", Probable},
	0x57034B6C: {"GrenadeType", Probable},
	0x55F8688D: {"HasDefuser", Probable},
	0xF3944B39: {"HideAmmoLeft", Probable},
	0xE9068CE5: {"DefuserInteractionType", Probable},
	0x484CB451: {"InteractionText", Probable},
	0xF5DD782A: {"WeaponReticleType", Probable},
	0x4A6A6FB3: {"IsAttacker", Probable},
	0x82FAC0D0: {"IsLegendary", Probable},
	0x725D9CCD: {"MatchDeaths", Probable},
	0x7242F48D: {"CurrentOperatorIcon", Probable},
	0x8F18CC63: {"OperatorName", Probable},
	0x72A64911: {"MaxHealth", Probable},
	0xE5D5FDCC: {"IsBlinking", Probable},
	0x50A168D0: {"IsDisabled", Probable},
	0x2CECF817: {"Type", Probable},
	0x94D35E2C: {"HasCounter", Probable},
	0xEA0CE4E7: {"HasDuration", Probable},
	0x0F5C6611: {"DeployedCount", Probable},
	0x0AE4FE76: {"VoteState", Probable},
	0x11B51A34: {"ScanCooldown", Probable},
	0x2847E85B: {"ObservedPlayerName", Probable},
	0xA9A2612E: {"TeamColor", Probable},
	0x3308E6AF: {"CanInteract", Probable},
	0x18FCD47D: {"PlayerPlatform", Probable},
	0xAB241D84: {"MatchPlacementLabel", Probable},
	0xD21DB7B6: {"PlayerSlotType", Probable},
	0xF4F41083: {"MatchPlacement", Probable},
	0x2C5859B4: {"IsBot", Probable},
	0x36B8CEE7: {"PlatformPlayerID", Probable},
	0x3E633AE3: {"IsBlocked", Probable},
	0x49B9C705: {"ProfileType", Probable},
	0x6C4335CA: {"HasLeft", Probable},
	0x7BF1ACFE: {"UsesNickname", Probable},
	0x87B26BAF: {"SquadStatus", Probable},
	0xAADC3D32: {"ResultType", Probable},
	0xB5D53960: {"BanState", Probable},
	0x76064063: {"DroneDeployedCount", Probable},
	0x3D35120B: {"IsEnemy", Probable},
	0x9F305CD3: {"MaxCount", Probable},
	0xA2CFA3C2: {"DroneCount", Probable},
	0xC5A686E5: {"Icon", Probable},
	0xE105AAA9: {"IsDeployable", Probable},
	0xD34F09BB: {"TimerState", Probable},
	0xF2E1E039: {"Height", Probable},
	0xF0AE3B1B: {"IsAimed", Probable},
	0x5B4093CD: {"ActiveMarkers", Probable},
	0x1127D6B3: {"IsElite", Probable},
	0x17525B9E: {"MaxTier", Probable},
	0x46A751AF: {"CurrentTier", Probable},
	0xA24D3709: {"IsCooking", Probable},
	0xEE3FCD0D: {"IsReady", Probable},
	0x08F439FF: {"IsDefuserStarted", Probable},
	0xA06FEEB9: {"ScanProgressRatio", Probable},
	0xB4AF9BBE: {"OperatorIcon", Probable},
	0xCEFCC5F5: {"PlayersVoteCount", Probable},
	0xEAF7576F: {"Title", Probable},
	0xF62AA42C: {"VotingType", Probable},
	0x30D2D709: {"DeviceState", Probable},
	0x63A6A169: {"TotalCookingTime", Probable},
	0xE3BA4741: {"CookingTime", Probable},
	0x7ECDBC7D: {"GadgetIcon", Probable},
	0xDCE9C4BC: {"IsInteracting", Probable},
	0x9CE0E389: {"GameModeType", Probable},
	0x67FBCFDA: {"ScanChargesAvailable", Probable},
	0x29F229E0: {"WallMaxCount", Probable},
	0x4E640825: {"CurrentRoundIndex", Probable},
	0x5AD5B3B8: {"DroneMaxCount", Probable},
	0xA7E8EB9D: {"Location", Probable},
	0xD01DD053: {"IsShieldEquipped", Probable},
	0xAAA817BB: {"CanShoot", Probable},
	0xDF924EF3: {"ActiveTrapCount", Probable},
	0xE1F4B047: {"CurrentStatus", Probable},
	0xE1034947: {"IsScreenActive", Probable},
	0x16FF9C78: {"DetectionZonePosition", Probable},
	0x87C40DAC: {"DetectionZoneSize", Probable},
	0xDB303EE4: {"TriggeredTrapCount", Probable},
	0xD5ACCB53: {"TargetLocation", Probable},
	0x4FDC6133: {"ActionID", Probable},
	0x3106A3BE: {"DisplayedHealth", Probable},
	0xF1E2874C: {"IsExtended", Probable},
	0x59493B0C: {"ShellState", Probable},
	0xA2A7AB58: {"ShowTargetLocation", Probable},
	0xB8C0C92D: {"HackDistance", Probable},
	0xD88FA697: {"IsHudActive", Probable},
	0xD2C0DF13: {"MaxPreparations", Probable},
	0x33DF4ED9: {"IsRappeling", Probable},
	0x9E2E594D: {"HackedGadgetIcon", Probable},
	0xE64A7EF3: {"SelectedIndex", Probable},
	0x3F44C40B: {"HackStatus", Probable},
	0x5B23B652: {"ShieldState", Probable},
	0x596972C5: {"HackCriticalDistance", Probable},
	0x65F0F32F: {"HackedItemCount", Probable},
	0x90D07624: {"IsDroneActive", Probable},
	0xA9319941: {"HackProgressRatio", Probable},
	0xF81C1A0B: {"IsPierceable", Probable},
	0x675EC68C: {"Disclaimer", Probable},
	0xAB11F11E: {"Timer", Probable},
}

// slotHashes are the equipment slot keys of the player SPAWN pairs
// [value u64][slot hash u32][category u32] (H-101, H-210). The pass-0 doc values
// 0xC2C7C124 / 0x651572EE / 0x70DAB934 were wrong; 0x1DA32C08 is PrimaryGadget
// (not "OperatorGadget").
var slotHashes = map[uint32]knownHash{
	0xC2CFDC64: {"PrimaryWeapon", Confirmed},
	0x651A966E: {"MeleeWeapon", Confirmed},
	0x70D8A5B4: {"SecondaryWeapon", Confirmed},
	0x1DA32C08: {"PrimaryGadget", Confirmed},
	0x9B559835: {"Reinforcement", Confirmed},
	0xAFB455D8: {"SecondaryGadget", Confirmed},
	0x2F4A3E60: {"Drone", Probable},
	0x3991402B: {"Uniform", Probable},
	0x4EEE953C: {"OperatorCardBackground", Probable},
	0x8B142041: {"TertiaryGadget", Probable},
	0xB11FC381: {"CharacterSet", Probable},
	0xBAAD6C77: {"OperatorCardPortrait", Probable},
	0xC3CEE486: {"Headgear", Probable},
	0xE8097618: {"RappelGadget", Probable},
}

// Section hashes (pass 1 file model, H-300a). The file is a prelude (one block
// per section) followed by sections [hash][a][b][u8 0][cnt][u32 0] + entries.
const (
	secRecords = 0xE3C4A520 // entity records (ex "records" region)
	secProps   = 0x0BDD8FA9 // property operation stream (H-301..H-306)
	secD354    = 0xD354FE63 // per-entity state lists (H-307..H-309)
	sec3D6A    = 0x3D6AEEF5 // id-keyed event lists (H-311, H-312)
	sec35C4    = 0x35C4A4AC // per-account observation list (H-313)
	sec6F97    = 0x6F97875F // [u32 n][n x 82][u32] (H-314)
	sec832D    = 0x832DE4EE // [u32 n][n x 57] (H-314)
	secF43A    = 0xF43A4E01 // [u32 n][n x 16][u32 0] (H-314)
	secC1C2    = 0xC1C2B926 // 59-byte located events (H-314)
	sec6742    = 0x67425EBE // always empty
	sec1C78    = 0x1C78F6E3 // 3..7 bytes of state
)

// sectionAlias gives a short human label to each known section hash.
var sectionAlias = map[uint32]string{
	secRecords: "entity records",
	secProps:   "property ops",
	secD354:    "entity state lists",
	sec3D6A:    "event lists",
	sec35C4:    "account list",
	sec6F97:    "82-byte list",
	sec832D:    "57-byte list",
	secF43A:    "id list",
	secC1C2:    "located events",
	sec6742:    "empty",
	sec1C78:    "small state",
}

// ---- Entity records (section 0xE3C4A520) --------------------------------

// Record archetypes (u32 0xFE8573xx, low byte).
const (
	archUpdate  = 0x60 // FC-UPDATE: [M u8] + groups (H-200)
	archSpawn   = 0x61 // SPAWN, size = 90 + 4n + 16m (H-210)
	archObj62   = 0x62 // SPAWN-like body + full transform (H-211)
	archDestroy = 0x63 // destruction, no body
)

// Entity classes = SPAWN size field (function of n, m; H-210).
const (
	classPlayer = 494
	class266    = 266
)

// listItemSize: payload size per list item type (H-203, H-204).
var listItemSize = map[byte]int{0x00: 36, 0x04: 36, 0x03: 18, 0x07: 18, 0x0B: 22}

// boneHashes: list item hashes named by exact CRC32 (H-205). The pass-0
// "head" / "chest" bones (BMA 02 00 70 88 98 58, BMB 00 2C 36 14 9B) are the
// LeftFoot / RightFoot items.
var boneHashes = map[uint32]string{
	0x58988870: "LeftFoot",
	0x9B14362C: "RightFoot",
	0xB675F36C: "LeftHand",
	0x75F94D30: "RightHand",
}

// playerDBitSize: fixed field sizes of the player D group (group 0x08, H-208).
// Bit 19 is [u32 n] n x (hash, f32). Bit 1 = aim quaternion (validated).
var playerDBitSize = map[int]int{1: 16, 3: 4, 4: 4, 5: 8, 6: 19, 7: 4, 8: 4, 10: 24, 15: 1, 16: 1, 20: 8}

// class266DTag: value size per tag of the class-266 D group (H-212).
var class266DTag = map[byte]int{0x02: 2, 0x03: 2, 0x04: 6}

// cameraItemHash is the only hash seen in the P-packet S&8 item list
// [n u8] n x [hash u32][u32 1][f32] (H-206). Pass 0 read "A5B2F3A5 01 .. 02
// quat" as a recorder camera frame; it is this item followed by the player D
// group with mask 2, i.e. the aim quaternion of the record's own entity (H-209).
// The f32 of the item is not the pitch (unknown).
const cameraItemHash = 0xA5B2F3A5

// playerBlockHash is the 717-byte player block of P packets (H-206, H-207).
const playerBlockHash = 0x42D554AB

// playerBlockFields: probable f32 fields of the player block (offsets after the
// block hash, H-207).
var playerBlockFields = []struct {
	Off  int
	Name string
}{
	{0x030, "target speed"},
	{0x034, "movement direction (deg)"},
	{0x140, "horizontal speed (m/s)"},
	{0x144, "movement direction copy"},
}

// ---- Other sections -------------------------------------------------------

// d354Size: record size per list bit of 0xD354FE63 (H-307). Bit 0 is
// 56 bytes + 2 x ([u8 k] + k x [u8 kind][38 bytes unless kind 0xFF]).
var d354Size = [8]int{0, 24, 24, 16, 16, 11, 8, 12}

// d3d6aOrder / d3d6aSize: list order and record sizes of 0x3D6AEEF5 (H-311).
// Bit 6 = [u32][u32][u32 k][k x 16]; bit 7 is typed by its first byte.
var (
	d3d6aOrder   = [8]int{0, 2, 3, 4, 5, 1, 6, 7}
	d3d6aSize    = map[int]int{0: 36, 2: 12, 3: 12, 4: 24, 5: 24, 1: 7}
	d3d6aB7Kinds = map[byte]int{1: 34, 2: 6, 3: 41}
)
