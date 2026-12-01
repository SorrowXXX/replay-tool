# R6 Siege .rec Binary Format Reference

## File Structure

`.rec` files use zstd compression. Modern replays (Y8S4+) use chunked compression
with multiple zstd frames. Older replays are a single zstd stream.

After decompression, the binary contains (analyzer view: the patterns its
listeners look for; the byte-exact layout is the file model below):

1. **Header magic** — version identifier and game metadata
2. **Player data** — triggered by pattern `22 07 94 9B DC` (one per player)
3. **Operator swap data** — pattern `22 A9 26 0B E4` (attacker swaps during prep)
4. **Spawn points** — pattern `AF 98 99 CA`
5. **Game state replication stream** — the bulk of the file

> **Validation key.** Statements tagged *validated* were re-tested by an
> independent validator on **22 rounds from all 12 matches** of the Y11S1
> corpus (ground truth = analyzer JSON on 20 of them; the 2 others used to
> crash the analyzer, fixed in pass 1). *Probable* statements passed the same
> tests only partly, or were not tested against ground truth. Hypothesis ids
> (H-xxx) refer to `re-work/hypotheses.md`, decisions (D-x) to
> `re-work/decisions.md`. The byte-level coverage tool `cmd/coverage`
> implements every grammar below.

### File model: prelude + sections (pass 1, Y11S1)

The decompressed stream is **not** "header + records + tail": it is a prelude
followed by a list of **sections** that read to the last byte of the file
(validated, H-300a: 22/22 rounds; 79/79 rounds with `cmd/coverage`).

```
prelude  = x blocks [len u32][u32 0][payload]      one block per section (x = number of sections, 10 or 11)
           u32 0
           (N u32, x u32, u32 0)                    N = tick of the last entry of every section
section  = [hash u32][a u32][b u32][u8 0][cnt u32][u32 0]  then cnt entries
entry    = [tick u32][len u32][flags u32 = 0][payload: len bytes]
           first entry = (t0, 0, 0) start marker ; last entry = (N, 0, 0) end marker
```

- `x` is found without guessing: exactly one value in 1..40 makes the prelude
  end on `0, (N, x, 0)` (22/22 rounds).
- Each prelude block is the **initial state** of one section and reads with
  that section's grammar (probable, H-300b: 174/228 blocks attributed to
  exactly one grammar, no duplicates; unread forms: `0x35C4A4AC` variants,
  `0xC1C2B926` `02 00…` blocks). Block order varies between files.
- `a`, `b` in the section header: not studied. Ticks: ≈ 220–247 per second
  (measured against the round timer), not calibrated.
- The pass-0 "14-byte frame marker" is an entry header `[tick][len][0]` plus
  the `[u16 n]` record count of an entity-record entry. The pass-0 "0.3 %
  record-stream desync" was sections `0x35C4A4AC` / `0x1C78F6E3`.
- Do not rely on section order (it varies); use the hash.

| Section | Content | Grammar | Size (79 rounds) | Status (22 rounds / 12 matches) |
|---------|---------|---------|-----------------:|--------|
| `0xE3C4A520` | entity records (ex "records" region) | `[u16 n]` + n records (below) | 3 552 MB | framing validated (H-001); bodies H-200..H-212 |
| `0xD354FE63` | per-entity state lists | H-307 | 494 MB | validated, 100 % of bytes |
| `0x3D6AEEF5` | id-keyed event lists | H-311 | 143.5 MB | validated, 100 % of bytes |
| `0x0BDD8FA9` | property operation stream (kills, score, ammo, health…) | H-301..H-306 | 52.7 MB | validated, 100 % of bytes |
| `0x35C4A4AC` | per-account observation list | H-313 | 7.8 MB | probable (≈ 90 % read) |
| `0x6F97875F` | `[u32 n][n × 82 B][u32]` (ids, 4 × 1.0, XYZ, quaternion) | H-314 | 4.8 MB | probable (99.99 %) |
| `0xC1C2B926` | 59-byte located events `01 00` + XYZ + 1.0 + id64 + … | H-314 | 0.2 MB | probable (83 %) |
| `0x832DE4EE` | `[u32 n][n × 57 B]`, cumulative list of account ids + refs | H-314 | 0.1 MB | probable (100 %) |
| `0x1C78F6E3` | 3–7 bytes of state | H-314 | < 0.1 MB | probable |
| `0xF43A4E01` | `[u32 n][n × (0x163EF7B1, u32 0x13, id64)][u32 0]` (some files) | H-314 | < 0.1 MB | probable (78 %) |
| `0x67425EBE` | always empty | — | — | 22/22 |

#### Property operation stream — `0x0BDD8FA9` and its prelude block (validated, 22 rounds / 12 matches)

```
payload = [u8 K = 4]  K × channel                      (H-301: 13 901 877 / 13 901 877 bytes read)
channel = [u32 len] lots                               channel 0: class 0x09E48417 (one root per round)
lot     = 18 [ref8 root] [u32 class] [u32 n]  + n ops  channel 1: class 0x79366538 (killfeed)
                                                       channel 2: always empty
                                                       channel 3: class 0x1A2BABC1 (second kill stream)
```

| Op | Layout | Size | Meaning |
|----|--------|-----:|---------|
| `0x22` | `hash u8len val` | 6 + len | property of the current object |
| `0x23` | `ref8 hash u8len val` | 14 + len | property of an explicit object |
| `0x1A` | `hash ref8 hash2` | 17 | reference property, current object |
| `0x1B` | `ref8 hash ref8 hash2` | 25 | reference property, explicit object |
| `0x26` | `hash u32idx u8len val` | 10 + len | element of a value array |
| `0x1E` | `hash u32idx ref8 hash2` | 21 | element of a reference array |
| `0x18` | `ref8 class u32 n` | 17 | lot header |

- No other opcode occurs (H-302: 0 unknown opcode on 22 rounds; 79/79 with
  `cmd/coverage`). Bit 0 of an *operation* opcode means "explicit ref8";
  `0x18` carries a ref8 although its bit 0 is 0.
- `hash2` is the **class** of the target object: one hash2 per ref
  (2 999/2 999), null ref ⇔ hash2 = 0 (6 220/6 220) (H-305, validated).
- A `0x1E` run is always opened by `22/23 hash 01 01`; a `0x26` run by an op of
  the same hash and length 8 (`FF×8` or a `…65` string id) (H-304, validated:
  5 027/5 027 and 11 753/11 753).
- Killfeed ops (`KillerName`…) live only in channels 1 and 3; every
  `binaryFeedback` offset of the analyzer is an op start (146/146) (H-306,
  validated on 20 rounds / 12 matches). Kills can be read with this grammar
  instead of a 256-byte window.
- Probable (H-303): an op without ref applies to the last explicitly
  designated object (82 % class-consistent vs 10 % for the best control).
- The pass-0 "TLV" patterns (`22 hash len val`, ammo blocks, scoreboard,
  timer…) are special cases of these ops.

#### `0xD354FE63` (validated framing, 22 rounds / 12 matches)

```
payload = [u16 mask] ; for each set bit i (increasing): [u16 n] n × record_i
bit 0: 56 bytes + 2 × ([u8 k] + k × [u8 kind][38 bytes, none if kind = 0xFF])
bit 1: 24  [id8][x y z f32][u32 0]        positions (probable, H-308)
bit 2: 24  [id8][quaternion]               unit norm 2 105 720 / 2 105 720 (validated); owner meaning probable
bit 3: 16  [id8][hash][u32 enum or hash]
bit 4: 16  [id8][hash][f32]               float parameters (all hashes unnamed)
bit 5: 11 ; bit 6: 8 (u64 string id …65) ; bit 7: 12 [ref8][u16 a][u16 seq]
```

138 627 837 / 138 627 837 bytes read (H-307). Bit 0, probable (H-309): `+0`
owner ref, `+28` / `+32` f32 X / Y of the owner (median 0.27 m from the owner's
ground-truth position, 92.5 % < 1 m; another player: 18.3 m; 20 rounds / 12
matches).

#### `0x3D6AEEF5` (validated framing, 22 rounds / 12 matches)

```
payload = [u8 mask] ; bits read in the order 0, 2, 3, 4, 5, 1, 6, 7: [u32 n] n × record
sizes: bit0 36, bit2 12, bit3 12, bit4 24, bit5 24, bit1 7,
       bit6 [u32][u32][u32 k][k × 16], bit7 typed by its first byte (1 → 34, 2 → 6, 3 → 41)
```

81 491 458 / 81 491 458 bytes read (H-311). The pass-0 "41-byte fixed record"
is kind 3 of bit 7. Meaning (H-312) is weak: id-keyed effect / event
messages (`0x77EC438C`, `0x66B0F313`); not used.

#### `0x35C4A4AC` (probable, H-313, 22 rounds / 12 matches)

`[u8 n]` + n × (`[id64 account][u8 f][u8 g][u8 0xFF]` + 1 byte if `f&0x40` +
ref8 if `f&0x80` + 2 × f32 if `g&0x08`). n = 9 (the other players) in 91 % of
entries; 90 % of the bytes read. The `f&0x80` ref is an entity observed by the
player (drone, gadget, unknown objects).

### Property Hash Naming

Property and slot hashes are **CRC-32 (IEEE, `zlib.crc32`) of the PascalCase field
name**. Examples:

| Hash | Name |
|------|------|
| `0x4EA45BC3` | `IsHeadshot` |
| `0xBA3C13D9` | `KillerName` |
| `0x700F19AC` | `VictimName` |
| `0x9B559835` | `Reinforcement` |
| `0xAFB455D8` | `SecondaryGadget` |

Unknown hashes can therefore be named by dictionary attack (H-100,
validated on 22 rounds / 12 matches: 157/174 PascalCase names hit an observed
hash, 0 for camelCase, `m_`, snake_case or `Class::Field` variants). The full
table of named hashes is at the end of this document. `crc32("PrimaryWeapon")`
= `0xC2CFDC64` is the right slot value (H-101).

## Entity records (section `0xE3C4A520`)

```
entry payload = [u16 n] n × record
record        = [entity ref u64][size u32][archetype u32 0xFE8573xx][body: size-4 bytes]   (H-001)
```

Every entry is filled exactly (39 561 / 39 561 on 8 dumps; 100 % on 79 rounds
with `cmd/coverage`). Archetypes: `0x60` FC-UPDATE, `0x61` SPAWN, `0x62`
SPAWN-like object, `0x63` destruction (size 4, no body; the ref is never seen
again: 694/694). Entity class = the SPAWN `size` (494 player, 266, …),
including the SPAWN records of the prelude block (without them half of the
players have no class).

### FC-UPDATE body (H-200, probable: 95.0 % of the bytes framed to the last byte, 22 rounds / 12 matches)

```
body = [M u8]                    group mask; bits 0x01..0x04 rare (< 0.1 %)
       [M&0x80 ? transform]
       [M&0x40 ? P packet | polyline [u32 n] n × (XYZ f32, f32)]
       [M&0x20 ? lists L (classes 494 and 266) | P packet (other classes)]
       [M&0x10 ? P packet]
       [M&0x08 ? D properties (player form or class-266 form)]
```

The pass-0 "u16 type code" is **M plus the first byte of the first group**
(e.g. `0x03B8` = M `0xB8` + transform sub-mask 3; `0x0630` = M `0x30` + 6
lists; `0x0410` = M `0x10` + P sub-mask 4). Group records by M only. Reversing
the group order breaks the parse (1/70 421).

**Transform** (H-201, H-202, validated, 22 rounds / 12 matches: 474 158 /
474 158 zero pads, 334 858 / 334 858 unit quaternions):

```
[S u8]  S&0x01: X Y Z f32 + u32 0   (16 B — the pass-0 "4-byte scalar before the quaternion" is this 0 word)
        S&0x02: qx qy qz qw f32     (16 B)
        S&0x04: u8 ; S&0x08: u16 ; S&0x10: attachment list (not decoded; projectiles M = 0xC0 / 0xE0)
```

Bit 0x80 of M means "transform", not "position": `0x02B8` has a transform
without position. The body quaternion is pure yaw; the aim (with pitch) is in
the D group, bit 1.

**Lists L** (H-203, validated, 22 rounds / 12 matches: Y ∈ {0, 0x0101} in
5 196 942 / 5 196 942 lists):

```
[nL u8]  nL × ( [X u16][a u8][cnt u8]  cnt × item  [Y u16] )
item = [type u8][hash u32][payload]
payload (H-204, probable — 100 % conforming, but the ref targets are unknown):
  0x00: XYZ, f32 1.0, quaternion, f32 weight in [0,1]   (36 B)
  0x04: XYZ, f32 1.0, quaternion, u32 0xFFFFFFxx         (36 B)
  0x03: u16 idx, ref u64 F0, u32 0, f32 1.0               (18 B)
  0x07: u16 idx, ref u64 F0, u32 0, u32 0xFFFFFFxx        (18 B)
  0x0B: u16 idx, ref u64 F0, u32 0, f32, f32              (22 B)
```

The pass-0 "bone count 6/7/8" is nL. Item hashes named by exact CRC32:
`0x58988870` LeftFoot, `0x9B14362C` RightFoot, `0xB675F36C` LeftHand,
`0x75F94D30` RightHand (see "Bone Data").

**P packet** (H-206, probable, 22 rounds / 12 matches):

```
[S u8]  S&4: [u16 len][hash u32][len-4 bytes]        fixed-size block per hash
        S&8: [u8 n] n × [hash u32][u32 1][f32]        only hash seen: 0xA5B2F3A5, n = 1
```

Blocks: `0x42D554AB` (player, 717 bytes, word 0 = `0x02B5`: 716 824 / 716 824),
`0xAA075363` (class 266, 72 bytes), `0xF288B395`, `0x190A55AD`, `0xECBB4B55`,
… Content opaque, except in the player block (H-207, probable, 20 rounds / 12
matches): `+0x140` f32 horizontal speed (m/s; ratio to ground truth median
1.04), `+0x034` (copied at `+0x144`) movement direction, `+0x030` target
speed. Offsets are counted after the block hash.

**D properties, player** (H-208, probable; bit 1 validated, 22 rounds / 12 matches):

```
[u32 mask] fields by increasing bit, then [u8 n][n bytes]
bit 1: 16 aim quaternion (yaw = transform yaw, median 0.001°, p90 0.15°; pitch p10/p90 −6.9°/+8.7°)
bit 3, 4, 7, 8: 4 ; bit 5: 8 ; bit 6: 19 ; bit 10: 24 ; bit 15, 16: 1
bit 19: [u32 n] n × (0xDB16A235, f32) ; bit 20: 8 (0xA644FE30 + f32)
```

**D properties, class 266** (H-212, probable): `[u8 n]` n × `[u8 tag][value]`,
tag 0x02 / 0x03 → 2 bytes, 0x04 → 6 bytes (tags 0x06, 0x0A not decoded).

### SPAWN body (H-210, validated: 8 613 / 8 613, 22 rounds / 12 matches)

```
+0x00 ref u64 (echo)    +0x08 u32 0    +0x0C XYZ f32    +0x18 quaternion
+0x28 u8 flags {0,1,3}  +0x29 parent ref u64 (0 or F0)
+0x31 [u32 n] n × class hash
      asset id u64 ; u32 0 ; [u32 m] m × (value u64, slot hash u32, category u32)
      17-byte tail (u64 id or 0, then 9 × 0)
size = 90 + 4n + 16m
```

The SPAWN "counter" (494, 146, …) is the record size, a function of (n, m).
Player (494): n = 5, m = 24 equipment pairs (see "Slot auxHashes"). The pass-0
"hashA at +60" falls inside the asset id when n = 1.

Archetype `0x62` (H-211, probable): 127-byte body = SPAWN body (n = 1, class
`0x351CA56E`, m = 0) + full transform `[S=0x1F][XYZ+pad][quat][u8 1][u16
0x8000][u8 0]`. About 17 records per round (in the prelude block) have class
`0x725A7F58` or `0x2959F6D0` instead (2 883 / 3 260 conforming).

## Movement Packets (analyzer view)

### FC-UPDATE (Position/Rotation)

**Archetype**: `0xFE857360` (LE bytes: `60 73 85 FE`)

```
Offset from pattern (i = first byte of pattern):
  -12..-9   Entity ref low 32b (u32 LE, F0-prefix for game entities)
   -8..-5   Entity ref high 32b — always 0 (the engine's u64 id is sparse)
   -4..-1   Packet size (u32 LE)
    0.. 3   Pattern [60 73 85 FE]
    4.. 5   Type field (u16 LE, bitfield)
   +6..+7   Echo of entity ref low 16b
    8+      Payload
```

> **NOTE**: an earlier revision of this doc placed the entity ref at
> `-16..-13` and the packet size at `-8..-5`. Those positions hold zero /
> arbitrary bytes; the real layout matches `dissect/movement.go`
> (`r.b[i-12:i-8]` for ref, `r.b[i-4:i]` for size).

**Type field bits** (pass-0 reading, superseded by "FC-UPDATE body" above):
- byte[0] is the group mask M; byte[1] is already data (transform sub-mask,
  list count…). Bit 7 of M means "transform present", **not** "position
  present" (`0x02B8` has no position).
- Type `0x0880`: drone view marker (no position data)
- `0x03xx` types: transform sub-mask 3 = position + quaternion; the "4 bytes
  before the quaternion" are the 0 word of the position vector (H-201).

**Position types** (with XYZ): `0x03B8`, `0x01B0`, `0x01B8`, `0x01C0`, `0x1Fxx`
**Property-only types** (no XYZ): `0x0440`, `0x0130`, `0x0420`, `0x0630`

### SPAWN Records

**Archetype**: `0xFE857361` (LE bytes: `61 73 85 FE`)

```
Offset from pattern (i = first byte of pattern):
  -12..-9   Entity ref low 32b (u32 LE)
   -8..-5   Entity ref high 32b — always 0
   -4..-1   Counter (u32 LE)
   +4..+7   Echo of entity ref low 32b
   +8..+11  Always 0
  +60..+63  hashA (u32 LE) — gadget/sub-type identifier
  +64..+67  hashB (u32 LE) — paired with hashA for some counter=146 entities
```

> **Pass 1**: see "SPAWN body" above for the full layout (H-210, validated).
> With n = 1 the analyzer's hashA / hashB fall inside the asset id u64: they
> identify the asset, they are not a free-standing hash pair.

> **NOTE**: an earlier revision of this doc placed the counter at `+8..+9` as
> a `u16`. Those bytes are always zero (high 16 bits of the entity-ref echo);
> the real counter is the u32 at `-4..-1`, matching `dissect/movement.go`
> (`r.b[i-4:i]`). Counters use the full 32-bit width — values up to 494
> appear in normal replays, so a `u16` read happens to truncate the field.

**Counter values** observed across 79 Y11S1 replays (31 038 SPAWN records,
by descending population):

| Counter | Per-match avg | Mapped meaning | Source |
|--------:|--------------:|----------------|--------|
| `98`  | 54.7 | projectile / VFX (paired with `266`) | distribution analysis |
| `94`  | 30.6 | unknown — not classified | – |
| `142` | 44.5 | secondary gadget (impact, claymore, jammer, …) | `dissect.classifySpawnCounters` |
| `130` | 43.9 | barricade (door / window / hatch reinforcement) | `dissect.classifySpawnCounters` |
| `146` | 35.4 | deployed gadget | `dissect.classifySpawnCounters` |
| `138` | 33.8 | primary weapon (or Azami Kiba, by spawn hash) | `dissect.classifySpawnCounters` |
| `126` | 33.5 | Alibi Prisma — and other counter-126 carriers | `dissect.classifySpawnCounters` |
| `254` | 29.8 | secondary weapon | `dissect.classifySpawnCounters` |
| `122` | 22.2 | unknown — short hashA values (`0x0000XXXX`) suggest spawn-point indices | – |
| `266` | 20.0 | projectile / VFX phase 2 (same hashA as `98`) | distribution analysis |
| `154` | 15.1 | player-controlled drone | `dissect.classifySpawnCounters` |
| `494` | 10.0 | player entity (one per loadout slot) | `dissect.classifySpawnCounters` |
| `150` | 5.7  | deployable secondary equipment (shield, …) | `dissect.classifySpawnCounters` |
| `158`/`162`/`110`/`90` | <0.1 | rare — undecoded | – |

> **`__9A` vs `__16` family pattern** (counter=142): every gadget hash with
> the `9A` low byte is a *placed* utility (jammer, battery, canister, kiba);
> every hash with the `16` low byte is a *thrown* explosive (C4 =
> `0x2D1E3B16`, plus 7 unmapped `XXXX_XX16` siblings). The low byte appears
> to be a class tag in the underlying name hash — useful as a fallback
> classifier when the exact gadget is not yet identified.

### SPAWN Gadget Identification (+60 / +64 from archetype)

| Counter | hashA @+60 | hashB @+64 | Gadget |
|---------|------------|------------|--------|
| 142 | `0x2D1E3A9A` |  | Mute Jammer |
| 142 | `0x2D1AAB9A` |  | Frost Welcome Mat |
| 142 | `0xD2F8F39A` |  | Bandit Battery |
| 142 | `0xFC72B39A` |  | Goyo Canister |
| 142 | `0x2D1E3B16` |  | Nitro Cell |
| 146 | `0x133B519A` | `0x0CC9B9B2` | Thunderbird Kóna Station |
| 146 | `0x133B519A` | `0x4F01B6B2` | Melusi Banshee |
| 146 | `0x133B519A` | `0x2D1C4FB2` | Jäger ADS |
| 146 | `0x1CA56E9A` | `0x2D1DAE35` | Mira Black Mirror |
| 138 | `0x9B72AE9A` |  | Azami Kiba Barrier |
| 150 | `0x1CA56E9A` |  | Deployable Shield |
| 126 | hash @+56: `0x45324600` |  | Alibi Prisma |

Resolved gadget name is exposed as `entities[].spawnGadgetName` in the JSON output.

### Gadget Inventory Counts

Late-file inventory records carry per-gadget primary/secondary counts:

```
[0x22 marker] [hash u32 LE] [0x04 type byte] [count u32 LE]
```

| Hash | Field |
|------|-------|
| `0x4FBDD114` | Primary gadget count — pass-1 name `Ammo`, followed by `MaxAmmo` `0xDC43B23E` (probable) |
| `0x44186B66` | Secondary gadget count — pass-1 name `Count`, u32 0..8 with sentinel `0xFFFFFFFF` (probable) |

Entity attribution: scan backward up to 128 bytes for a `0x22` or `0x23` marker
followed by an F0-prefix uint32 — that's the WEAPON / GADGET entity ref (not
the player entity ref directly; resolve via library `Loadouts.Primary/.Secondary`
entity refs). Exposed as `analysis.gadgetInventory[]` in JSON output.

## Bone Data — the "head / chest" bones are the feet (H-205, validated, 22 rounds / 12 matches)

The two byte signatures the analyzer reads are items of the player **list
group** (see "Lists L" above), not head and chest bones:

| Signature | Item | Proof |
|-----------|------|-------|
| BMA `02 00 70 88 98 58` | `cnt = 2`, type `0x00`, hash `0x58988870` = crc32("LeftFoot") | exact CRC32 |
| BMB `00 2C 36 14 9B` | end of the previous item, type `0x00`, hash `0x9B14362C` = crc32("RightFoot") | exact CRC32 |

Payload (36 bytes after the hash, item type `0x00`, H-204):

```
[0:12]  X Y Z f32   — foot position (list X=0,a=0: local frame; list X=0,a=3: world frame)
[12:16] f32 1.0
[16:32] quaternion  — foot orientation (NOT an aim direction)
[32:36] f32 weight in [0, 1]
```

- World-space feet (list X=0, a=3) sit 0.36 m (median horizontal distance)
  from the root point and 0.11 m above it (n = 163 140 × 2); no item is ever at
  head height (~1.5 m). In the local frame, z median 0.11 m.
- The analyzer's former `hoX…hqW` / `coX…cqW` JSON fields equal the LeftFoot /
  RightFoot items in 98.8 % of frames (pass-1 decoder, 1 round). They are now
  published as `lfoX…lfqW` / `rfoX…rfqW`.
- `leftFootYaw` / `leftFootPitch` (formerly `headAimYaw` / `headAimPitch`,
  body quat × BMA quat) are a foot orientation, not an aim. The aim quaternion of a player is bit 1 of the
  player D group (H-208).
- Other named items: `0xB675F36C` LeftHand, `0x75F94D30` RightHand (type
  `0x07`, attached to another entity — weapon?).
- The former statement "R6 replays persist only head and chest bones" is wrong:
  a player record carries a set of lists (feet in two frames, hands, other
  transforms), see H-203.

### Two Bone Extraction Implementations

| Aspect | `dissect/movement.go` (streaming) | `analysis/bone.go` (batch) |
|--------|-----------------------------------|----------------------------|
| Trigger | Inline after each FC-UPDATE packet | Post-hoc full-buffer pass |
| Attach to | The just-appended PositionUpdate | Nearest position frame by binary offset |
| Entity resolve | Implicit (last PU's entity) | Backward scan for `60 73 85 FE` → entity ref at `-12` |
| BMB window | 10 bytes after BMA Section A | Same: `[BMAstart+36, BMAstart+46]` |
| Per-binary scan cost | O(packets) | O(bytes) for BMA hits + O(500) backward per hit |
| Coverage on R06 (25 619 player frames) | n/a (library doesn't expose to analysis) | 87.6% per frame |

## Ammo Events

**Pattern**: `77 CA 96 DE` (4 bytes)

```
  -8..-5   Weapon entity ID (u32 LE, F0-prefix)
  -4..-1   Zero padding (00 00 00 00)
   0.. 3   Pattern [77 CA 96 DE]
   4+       TLV fields (repeating)
```

**TLV field format**: `[04] [value u32 LE] [22 or 23] [hash u32 LE]` (10 bytes each)

**Property hashes** (pass-1 names, H-104, probable — 22 rounds / 12 matches:
`0 ≤ TotalAmmo − AmmoLeft ≤ MagazineSize + 1` in 11 587 / 11 587 cases):
| Hash | Name | Meaning |
|------|------|---------|
| `0x29C80A40` | `TotalAmmo` | Decrements by one per shot (pass-0 "current magazine") |
| `0x3E6D5B6D` | `AmmoLeft` | **Reserve**: drops by one magazine on reload (pass-0 "loaded" was wrong) |
| `0xAA4BBC34` | `MagazineCount` | Number of magazines (pass-0 "reserve") |
| `0x0A44F556` | `MagazineSize` | Magazine capacity |
| `0x219E95DE` | — | Grand total (pass-0 reading, not re-tested) |
| `0x653E26DD` | — | Running total (pass-0 reading, not re-tested) |

The `77 CA 96 DE` pattern and the `[04][u32][22|23][hash]` "TLV fields" are
the end / start of consecutive operations of the property stream (`… u8len=4
val4` followed by the next `22` / `23` op).

## Weapon Init Blocks

**Pattern**: `5F 85 CC 85` (last 5% of binary)

Two sub-types:
- **Type A**: byte at +4 = `0x1A`, weapon EID at +9
- **Type B**: byte at +4 = `0x22` and +5 = `0x14`, weapon EID at +16

Weapon EIDs are F0-prefix, matching ammo events. Two team clusters: DEF at ~98.5%, ATK at ~99%.

## Equipment Loadout

16-byte records in the header area (first 25% of file):

```
[GameID u64 LE] [auxHash u32 LE] [category u32 LE]
```

Categories:
- `0x16` / `0x18`: operator (solo/ranked)
- `0x0A`: weapon
- `0x03`: gadget

### Slot auxHashes (CRC32 of slot name)

These 16-byte records are the m equipment pairs of the player SPAWN body
(H-210). Slot keys validated (H-101, 22 rounds / 12 matches): 220 / 220 player
SPAWNs carry the four CRC values below, and the hex values listed by earlier
revisions of this doc (`0xC2C7C124`, `0x651572EE`, `0x70DAB934`) never occur.
The decimal values used by the analyzer were always the right ones.

| auxHash (decimal) | auxHash (hex) | Slot | Category |
|-------------------|---------------|------|----------|
| `3268402276`      | `0xC2CFDC64`  | PrimaryWeapon | `0x0A` |
| `1696241262`      | `0x651A966E`  | MeleeWeapon (session-variable IDs) | `0x0A` |
| `1893246388`      | `0x70D8A5B4`  | SecondaryWeapon (canonical IDs — preferred) | `0x0A` |
| `2606078005`      | `0x9B559835`  | Reinforcement (defender wall reinforcement) | `0x03` |
| `2947831256`      | `0xAFB455D8`  | SecondaryGadget (universal throwable / utility) | `0x03` |
| `497232904`       | `0x1DA32C08`  | **PrimaryGadget** (signature gadget — Bandit's SHOCK WIRE, etc.; not "OperatorGadget") | `0x03` |

The 24 pair keys of a player are constant: weapons `0x0A` (Primary, Secondary,
Melee, `0x3FAFE46C` unnamed), gadgets `0x03` (PrimaryGadget, SecondaryGadget,
TertiaryGadget `0x8B142041`, Drone `0x2F4A3E60`, RappelGadget `0xE8097618`,
Reinforcement), cosmetics `0x00` (Uniform `0x3991402B`, Headgear `0xC3CEE486`,
CharacterSet `0xB11FC381`, OperatorCardBackground `0x4EEE953C`,
OperatorCardPortrait `0xBAAD6C77`, …) and `0xD801464E` in category `0x02`.
Drone / RappelGadget are filled on the attack side, Reinforcement on the
defense side (≈ 87 %; the exceptions suggest player entities swapped in the
ground truth).

Per-player loadout block ≈ 506 bytes; defender blocks come first, then attackers. The
`MeleeWeapon` slot stores session-variable weapon IDs (`0x38C8D6___` family) that change
per match. The `SecondaryWeapon` slot stores canonical hashes that resolve to weapon names
via `gameItemNames` — always prefer `SecondaryWeapon` over `MeleeWeapon`.

### Ammo Hash2 slot identifiers

The Hash2 field in `AmmoUpdate` records identifies which slot the update is for:

| Hash2 | Slot |
|-------|------|
| `0x00000000` | Primary weapon |
| `0x29C80A40` | Secondary weapon |
| `0xAA4BBC34` | Throwable / grenade |
| `0x653E26DD` | Operator-specific gadget |

## Timer Ticks

**Pattern**: `1F 07 EF C9 04 [seconds u32 LE]`

Countdown timer (seconds remaining). Prep phase: counts down ~44s. Action phase: counts down ~180s.

## Kill Events

**Kill indicator**: `22 D9 13 3C BA` (5 bytes)

```
+0         Attacker username length (1 byte)
+1..+N     Attacker username (ASCII)
+N+1..+N+15  Skip 15 bytes
+N+16      Target username length (1 byte)
+N+17..+M  Target username (ASCII)
+M+1..+M+56  Skip 56 bytes
+M+57      Headshot flag (0 or 1)
```

**DBNO marker**: `22 96 E2 29 7F` — appears within ±256 bytes of a kill indicator when the kill was a finish (DBNO → confirm). Window was widened from 70 to 256 bytes for Y11S1+ which inserts additional TLV fields between markers.

### Kill TLV Hashes

After the kill indicator, TLV fields with these hashes:

| Hash | Meaning |
|------|---------|
| `0xD13DA88D` | **Attacker team index + 1** (u32) — `1` for team 0, `2` for team 1. **Validated** 220 / 220 (20 rounds / 12 matches): this is the team field |
| `0x3187B853` | **Victim team index + 1** (u32) (decoded R06) |
| `0x70DE98C1` | `KillerColor` (u32: 1 or 2) — **not** team + 1 (115 / 220): a per-round colour of the killer's team (consistent within a round 440 / 440, the 2 teams always differ). Probable |
| `0x700F19AC` | `VictimName` (string) |
| `0x507B2E78` | `VictimColor` (u32) — same remark as `KillerColor`. Probable |
| `0x4EA45BC3` | **Headshot flag (u8: 0x01)** — `IsHeadshot` |
| `0x65DD6CF8` | **Canonical weapon hash for this kill** (u64) — consistent across kills with same weapon |
| `0x41B24805` | `Index` (u32, values 0..2) — not a cumulative kill count. Probable |
| `0x7F29E296` | `Duration` (f32, always 5.0 in the Y11S1 corpus) — pass-0 "DBNO marker". Probable |
| `0xF32D7DF5` | `StartAnimation` (always 1) — pass-0 "DBNO finish flag". Probable |
| `0x56B4E07A` | DBNO knocker team (u32) |
| `0xD241FB6C` | DBNO finisher team (u32) |

### Extended Kill TLVs

Additional TLV fields. Present from Y9S2+ (one or two TLVs absent in Y9S1). Scanned in a 256-byte window around each kill marker. Each TLV: marker (`0x22` or `0x23`) + hash u32 LE + type byte + value. Type bytes: `0x01`=u8, `0x04`=u32, `0x08`=u64.

Distributions verified across **402 kills** from **85 replays** spanning Y9S1, Y9S2_Beta01, Y10S3_Alpha02, Y11S1_Alpha03.

| Hash | Type | Decoded Meaning |
|------|------|-----------------|
| `0x790009E3` | u64 | `Message` — localized-string id (high byte `0x65`, 106 / 106) or `FF×8` (probable, H-108) |
| `0x8F0292B5` | u8  | Reserved — always `0` across all 402 kills |
| `0x5BC4BC84` | u32 | **Y11-introduced kill metadata** — pre-Y11 always `1`; in Y11S1 splits 61%/39% between `1`/`2`. Specific semantics undecoded — possible candidates: wallbang flag, DBNO-finish flag, marked-target kill, or new Y11 mechanic |
| `0x37BF3E90` | u32 | Always `1` — kill-type marker |
| `0xD13DA88D` | u32 | **AttackerTeam + 1** (`1`=team 0, `2`=team 1) |
| `0x3187B853` | u32 | **VictimTeam + 1** |
| `0x0B64ADA5` | u32 | Reserved — always `0` across all 402 kills |
| `0x65DD6CF8` | u64 | **Canonical weapon hash** — same value across all kills with the same weapon |
| `0x4EA45BC3` | u8  | **Headshot flag** — corroborates the byte-offset headshot bit |

#### Sub-stream Kill TLVs (PR #5 — 4 new) — decoded semantics

| Hash | Type | Field | Meaning |
|------|------|-------|---------|
| `0x6C463718` | u32 | `roundTimeMs` | ms since round start |
| `0xC9527BDD` | f32 | `killDamage` | **`PreviousHealthRatio`** — the `HealthRatio` before the lot (376 / 387 vs 11 / 387 for the control). Probable. Not a damage value |
| `0xFB9DBF08` | f32 | `killRange` | **`HealthRatio` = Health / MaxHealth** — validated 852 / 854 (20 rounds / 12 matches). Not a range |
| `0xA5F688E7` | u32 | `hitZone` | **`PlayerLifeState`** (probable): 0 ⇒ health > 0 (268 / 268), 2 / 3 / 4 around DBNO and deaths, same distribution for headshots and body shots. **Not a hit zone** |

> The JSON fields are now `previousHealthRatio`, `healthRatio` and
> `playerLifeState` (formerly `killDamage`, `killRange`, `hitZone`).

#### Sub-stream Duplicate Records (PR #4)

Y11S1 emits each kill TWICE — once in the primary stream and once in a parallel
sub-stream that carries additional metadata. Instead of skipping the duplicate
(as older code did), the scanner now merges TLVs from the duplicate into the
first event by key `(type, attacker, target)`:

| Hash | Type | Field | Meaning |
|------|------|-------|---------|
| `0x2219EC10` | u8  | `substreamFlag` | `1` = this record was produced by the secondary sub-stream |
| `0xEDB81094` | u32 | `extraEnumA` | observed `0..4` |
| `0x694D0B82` | u32 | `extraEnumB` | observed `0..3` |
| `0xC470472F` | u32 | `extraEnumC` | observed `2..5` — pass-1 name `KillCount` (probable) |

### Per-Entity TLV Catalogue (0x23 marker)

Beside the kill-record TLVs, the binary stream carries a large catalogue of
per-entity property updates encoded as
`0x23 [ref8] [hash u32 LE] [type] [value]` — the `0x23` operation of the
property stream (H-302; the "type" byte is the value length). The entity ref is the F0-prefix
id of the SPAWN entity (or a sub-entity that does not get its own SPAWN —
common for world-state and animation sub-objects).

Hashes that occurred more than 1 000 times across a 79-replay corpus, with
the value type observed and our best current interpretation. Items marked
**probable** match a clear value pattern but have not been cross-validated
against game behaviour; treat them as hints, not contracts.

| Hash | Type | Occurrences | Distinct entities | Probable meaning |
|------|------|------------:|------------------:|------------------|
| `0xA374F4B6` | u32 | 697 184 | 1 369 | Per-entity tick / sequence counter (values 0..249, monotone in time) — **probable** |
| `0x6C463718` | u32 | 337 182 | 79 (one per replay) | **Round timestamp ms** (also re-used as kill TLV `roundTimeMs`) |
| `0xA80080B0` | u8 | 76 146 | 3 294 | Boolean flag — active/inactive state — **probable** |
| `0xD373835C` | f32 | 68 591 | 942 | Animation lerp 0..1 — **probable**. Pass-1 name: `ProgressRatio` (probable). |
| `0x54E5D055` | f32 | 69 725 | 138 | Animation lerp 0..1 — **probable**. Pass-1 name: `RefillRatio` (probable). |
| `0xCA9998AF` | u64 | 27 515 | 1 667 | Sentinel `0xFFFFFFFFFFFFFFFF` — points to SPAWN system. Pass-1 name: `LocationName` (probable). |
| `0xC13FD73B` | u8 | 25 454 | 4 810 | Boolean flag — visibility / replication-side — **probable**. Pass-1 name: `IsEquipped` (probable). |
| `0xC1406A0D` | f32 | 22 898 | 3 766 | Values cluster 88..110, sometimes 0 — possibly speed scalar or anim timer. Pass-1 name: `Angle` (probable). |
| `0x0AD3AA3E` | u64 | 14 317 | 2 850 | Entity ref (parent / owner) — **probable**. Pass-1 name: `UniqueID` (probable). |
| `0x6252FDFF` | u32 | 13 122 | 6 382 | Small enum 0/1/2 — **probable** state field. Pass-1 name: `State` (probable). |
| `0xC9EF071F` | u32 | 12 944 | 79 (one per replay) | Per-replay tick counter — **probable** server tick |
| `0x2477AC66` | u32 | 12 819 | 1 398 | Small enum 0..3 — **probable**. Pass-1 name: `EquippedWeaponType` (probable). |
| `0xEC0D4FF6` | f32 | 10 477 | 20 (one per 20/79 replays) | f32 0..1 lerp — candidates: defuser progress, drone deploy anim |
| `0xD48DDCA4` | u8 | 10 065 | 789 | Boolean flag — **probable**. Pass-1 name: `CanFire` (probable). |
| `0xA436B096` | f32 | 9 557 | 73 | Animation lerp 0..1 — **probable** |
| `0x88BE9E0E` | u64 | 8 655 | 7 482 | "Session item id" — families `0x1F1E397...`, `0x516BC...` — session-scoped instance IDs |
| `0xAFB7ACBC` | u8 | 8 363 | 1 679 | Always `1` — sub-stream presence marker — **probable** |
| `0x804FDAEC` | u32 | 6 837 | 948 | Small counter — **uncertain**. Pass-1 name: `MatchScore` (probable). |
| `0xD55F88F8` | u8 | 6 508 | 1 001 | Boolean flag — **probable**. Pass-1 name: `IsReloading` (probable). |
| `0x78B46D4F` | u8 | 6 175 | 941 | Boolean flag — **probable**. Pass-1 name: `IsAiming` (probable). |
| `0x4E254E7C` | u64 | 26 | 21 | **Operator role-portrait id** — matches `roleImage` of player-header records — **probable** |

## Health Property

> **Warning (D-4, H-310).** `0x4171D3C3` is **not player health** (validated
> on 22 rounds / 12 matches). It is a float parameter of list 4 of section
> `0xD354FE63`, carried by 70–154 non-F0 ids per round and never by a player
> ref (0 F0 id on 22 / 22 rounds), most of them with one value, 0.0. The
> analyzer's `healthUpdates` attach these records to players by byte
> proximity: they are artefacts (up to 18 "health = 0" for the same player)
> and must not be used as player health. Player health is `Health`
> `0xC9762625` / `MaxHealth` `0x72A64911` / `HealthRatio` `0xFB9DBF08` in the
> property stream (one health object per player, linked from the player
> object by property `0xC4DC5441`; 20 / 20 rounds). Dating deaths with
> `Health` is not demonstrated: it works for 85 / 145 deaths (59 %), updates
> are sparse and the prelude carries the previous round's state — target of
> pass 2.

**Hash**: `0x4171D3C3` (in post-80% region)

Record format: `[ref8 8B] [hash 4B] [value f32 4B]` = 16 bytes

Values: `0.0` (dead), `100.0` (full), intermediates = damage taken.

**Co-located properties** (same ref8 block) — pass-0 readings. All are
unnamed `[id8][hash][f32]` records of `0xD354FE63` list 4; their meaning is
not established:
| Hash | Meaning |
|------|---------|
| `0x848F67CF` | Time-related float |
| `0xF634093A` | Hit/tick counter |
| `0x475BB68B` | Damage rate — **decoded as hit type** |
| `0xC2D846F8` | Max health (0 or 100) |

**Damage-rate → hit-type decoding** (exposed as `healthUpdate.hitType`):

| Damage rate value | Decoded `hitType` |
|-------------------|-------------------|
| `0.067` (±0.005) | `"dot"` — gas/poison/bleed tick |
| `0.133` (±0.005) | `"bullet"` — direct firearm hit |
| other | `""` — unknown / not applicable |

## Scoreboard

| Pattern | Field |
|---------|-------|
| `EC DA 4F 80` | Cumulative score (u32) |
| `1C D2 B1 9D` | Kill count (u32) |
| `4D 73 7F 9E` | Assist count (u32) |

Offset -18 from pattern: marker `0x23`; offset -17 to -14: 4-byte player ID.

## Camera Frames

**Signature**: `[0xa5b2f3a5] [0x01] [varies 4B] [0x02] [qx qy qz qw]`

Entity ID: scan forward after quaternion for archetype `0xFE857360`, entity ref at -12 from archetype.

> **Pass 1 (H-209, validated on 20 rounds / 12 matches): false pattern.**
> `A5B2F3A5 01000000 f32` is the `S&8` item `[hash][u32 1][f32]` of a P packet
> (334 596 / 334 596 signatures), and `02000000 + quat` is the player D group
> with mask 2 (96.2 %; the other 3.8 % have no bit 1 and the pattern reads a
> false quaternion). The quaternion is the **aim of the entity of the same
> record** (yaw within 0.01° median of that entity's transform), not of the
> recording player (median 89.6°, < 5° in 3.2 %); the forward scan may also
> pick the ref of the next record. The f32 of the item is not the pitch
> (correlation 0.005). `cameraFrames` are therefore per-player aim samples:
> the analyzer now attributes each one to the entity of the record that
> contains it (`entityRef`, `playerIndex`). Check on 2 rounds: yaw vs the
> owner's track, median 0.0° / p90 4–7° (was 66–82° / 157°).
> `spectatorPeriods` was built on the old assumption and has been removed.

## Game Actions

| Pattern (10 bytes) | Action |
|---|---|
| `46 00 00 00 00 00 00 00 04 35` | Reinforce complete |
| `50 00 00 00 00 00 00 00 04 3F` | Gadget deployed |

## Defuser Timer Ticks

**Pattern**: `22 A9 C8 58 D9` (defuser timer event)

Each occurrence is a frame of plant/defuse progress. The library now emits one `DefuserTick`
per call with state derived from `r.planted` and `r.defuserDisabling`:

| State | Condition |
|-------|-----------|
| `planting` | `!r.planted` |
| `disabling` | `r.planted && (r.defuserDisabling \|\| timer increased vs prev)` |
| `planted_idle` | `r.planted` and not disabling |

Tick fields: `timeInSeconds`, `time` (mm:ss), `rawValue` (current timer), `prevValue` (previous timer), `state`.

## FC-UPDATE Flag Fingerprints

The 2-byte type code at `patternStart + 4` doubles as a behavioural classifier
when accumulated across an entity's packet stream.

| Flag | Meaning |
|------|---------|
| `0x0280` | Grapple line projectile |
| `0x07C0` | Impact grenade (also appears in thrown set) |
| `0x1FC0` | Impact init (first-flag-only) |
| `0x0380` | Thrown projectile (one of three present) |
| `0x3FC0` | Thrown projectile (final flag) |
| `0x1FE0` | Barricade — confirms counter=130 entity |
| `0x0440` | Property-only packet — used for gadget fingerprinting |
| `0x03C0` | Pairs with 0x0440 size to discriminate Lesion vs Kaid |

**Projectile sub-type classifier**: if an entity's flag set contains
`{0x0380, 0x07C0, 0x3FC0}` → thrown projectile.
If only `0x0280` → grapple. If `{0x1FC0, 0x07C0}` → impact grenade.

**0x0440 packet-size discriminator** for Alibi / Lesion / Kaid:

| 0x0440 dominant size | `0x03C0` present | Frame count | Identified |
|----------------------|------------------|-------------|------------|
| 24 | — | > 200 | Alibi Prisma |
| 21 | yes | — | Lesion Gu Mine |
| 21 | no | — | Kaid Rtila Electroclaw |

## Other Patterns

| Pattern | Purpose |
|---------|---------|
| `22 07 94 9B DC` | Player data record |
| `22 A9 26 0B E4` | Attacker operator swap |
| `AF 98 99 CA` | Spawn point data |
| `59 34 E5 8B 04` | Match feedback (kill/DBNO/death) |
| `22 A9 C8 58 D9` | Defuser timer (per-frame tick) |

---

## Usage Recipes

> **Pass 1 warning.** The recipes "world-space aim", "per-shot bullet
> direction", "geometrically validate headshot" and "recover recording player
> POV" rely on the "head bone" (the LeftFoot item, H-205) and on
> `cameraFrames` (false pattern, H-209): they do not give an aim direction.
> The aim quaternion is bit 1 of the player D group (H-208). "Classify hit
> type per health event" and the HP timeline of "track entity lifecycle" rely
> on `0x4171D3C3`, which is not player health (H-310).

### Reconstruct Exact World-Space Aim Per Frame
1. Read `frame.headQX/QY/QZ/QW` (head bone quat in body-local space)
2. Read `frame.qx/qy/qz/qw` (body quat from `0x03xx` packet) — or reconstruct
   from `frame.yawDeg / pitchDeg` using ZXY Euler if the body quat is zero
3. `head_world = body_quat × head_local_quat` (Hamilton product)
4. Extract yaw/pitch from `head_world` using the formulas in the bone section
5. Result: pixel-level aim direction accounting for lean / nod / crouch

### Build Per-Shot Bullet Direction Vector
1. Each `libraryShots[i]` carries `headQX/QY/QZ/QW` at the moment of fire
2. Compute `head_world` quat as above
3. Rotate the game's forward axis (e.g. `(0, 1, 0)`) by `head_world` →
   3D bullet direction vector from the shooter's eye

### Correlate Kill → Shot
1. Parse kill event → get attacker username + `timeSecs`
2. Find the attacker's last `libraryShots[i]` with `timeSecs <= killTime`
3. Shot carries `x/y/z` (shooter pos) + head quat (aim direction)
4. Victim's `playerTrack.frames[nearest_time].x/y/z` = victim pos at death
5. Result: full kill geometry — where the shot came from, which direction,
   where the victim was

### Geometrically Validate Headshot
1. Compute shooter's world-space head aim (as above)
2. Compute victim's head-world position:
   ```
   victimHead = victim.frames[t].xyz + rotate(victim.frame.headOffXYZ, victim.frame.bodyQuat)
   ```
3. Cast a ray from shooter eye along aim direction
4. If the ray intersects a sphere of radius ~0.15m around `victimHead` →
   geometric headshot
5. Cross-validate with `binaryFeedback[].headshotByte` (`0x4EA45BC3`)

### Track Entity Lifecycle (Drone / Gadget / Barricade)
1. Parse SPAWN record → entity ref + counter
2. Look up counter table to get type label
3. Look up `+60` (and `+64` for counter-146) hash for specific gadget name
4. Read every FC-UPDATE for that entity ref → full position history
5. `entityTrack.healthEvents` → HP timeline; HP=0 → destruction event
6. Final `entityTrack.spawnGadgetName` is the identified gadget

### Classify Hit Type per Health Event
1. `healthUpdate.damageRate` is the raw f32 from hash `0x475BB68B`
2. Decoded `healthUpdate.hitType`:
   - `"bullet"` (0.133 ±0.005) — direct firearm hit
   - `"dot"` (0.067 ±0.005) — gas/poison/bleed tick
   - `""` — unknown / no rate recorded
3. Lets you separate Smoke gas / Lesion mines / bleeding from direct shots

### Per-Player Aim
1. `analysis.cameraFrames[]` holds aim samples attributed to the record entity
   (`entityRef`, `playerIndex`), from D group bit 1 (H-208/H-209)
2. They are NOT the recording player's camera; the recording player POV is
   still undecoded

### Round Timeline (Elapsed from Tick Anchors)
1. Timer ticks: pattern `1F 07 EF C9 04 [seconds u32 LE]` (countdown)
2. Phase gap > 5 s between ticks = new phase (prep → action)
3. `elapsed = phaseStartCountdown - currentCountdown`
4. For events with `binOffset`: interpolate piecewise linearly between adjacent
   tick anchors to get `elapsed`. Fall back to `roundDuration - countdown` for
   events whose offsets are outside the tick range (Y11S1 health stream lives
   below the first tick anchor; see `AssignHealthTimes`)

---

## Named hashes (pass 1)

Names are CRC32 of the PascalCase name (H-100). Source: `re-work/hashes.md`;
the same list feeds `cmd/coverage/rules.go`. Names marked "doubtful" there
(dictionary hits of mixed words) are not listed. A consistent type and value
range is necessary but not sufficient: only tests of meaning against ground
truth validate a name.

### Validated against ground truth (22 rounds / 12 matches; 20 with ground truth)

| Hash | Name | Evidence |
|------|------|----------|
| `0xC2CFDC64` | `PrimaryWeapon` (slot) | 220 / 220 player SPAWNs (H-101) |
| `0x651A966E` | `MeleeWeapon` (slot) | idem |
| `0x70D8A5B4` | `SecondaryWeapon` (slot) | idem |
| `0x1DA32C08` | `PrimaryGadget` (slot) | idem |
| `0x9B559835` | `Reinforcement` (slot) | defenders 85 / 96 vs attackers 13 / 91 |
| `0xAFB455D8` | `SecondaryGadget` (slot) | pass 0 |
| `0xFB9DBF08` | `HealthRatio` | = Health / MaxHealth, 852 / 854 (H-102) |
| `0xD13DA88D` | killer team + 1 (unnamed) | 220 / 220 (D-3) |
| `0x4EA45BC3` | `IsHeadshot` | pass 0 |
| `0xBA3C13D9` | `KillerName` | pass 0; killfeed channels 1 and 3 only (H-306) |
| `0x700F19AC` | `VictimName` | pass 0 |
| `0x58988870` / `0x9B14362C` | `LeftFoot` / `RightFoot` (list items) | H-205 |
| `0xB675F36C` / `0x75F94D30` | `LeftHand` / `RightHand` (list items) | exact CRC32 |

Also cross-checked by the validator but kept "probable" by decision D-1:
`ReplayUserName` `0xDC9B9407` (192 / 198), `ObservedPlayerName` `0x2847E85B`
(1 445 / 1 446), `MatchKills` `0x9DB1D21C` (186 / 192), `MatchDeaths`
`0x725D9CCD` (189 / 192), `OperatorName` `0x8F18CC63` (184 / 192),
`KillerColor` / `VictimColor` (a colour, not the team). In `cmd/coverage`,
hashes whose meaning the analyzer already parsed and that pass 1 did not
contradict (scoreboard, player record, timer, spawn point…) keep the
"decoded" level.

### Probable (type and value range consistent; meaning not cross-validated)

Probable slot names: `Drone` `0x2F4A3E60`, `RappelGadget` `0xE8097618`,
`TertiaryGadget` `0x8B142041`, `Uniform` `0x3991402B`, `Headgear`
`0xC3CEE486`, `CharacterSet` `0xB11FC381`, `OperatorCardBackground`
`0x4EEE953C`, `OperatorCardPortrait` `0xBAAD6C77`.

| Hash | Name | Hash | Name | Hash | Name |
|------|------|------|------|------|------|
| `0x01820DFD` | `IsDeployed` | `0x05ABF5B3` | `IsInfinite` | `0x08F439FF` | `IsDefuserStarted` |
| `0x09CAAEDE` | `IsOwner` | `0x0A44F556` | `MagazineSize` | `0x0AD3AA3E` | `UniqueID` |
| `0x0AE4FE76` | `VoteState` | `0x0F5C6611` | `DeployedCount` | `0x104B8E5C` | `ResourceStatus` |
| `0x1127D6B3` | `IsElite` | `0x11B51A34` | `ScanCooldown` | `0x133AE83C` | `HasGauge` |
| `0x16FF9C78` | `DetectionZonePosition` | `0x17525B9E` | `MaxTier` | `0x18FCD47D` | `PlayerPlatform` |
| `0x1A8B9A95` | `IsAvailable` | `0x2477AC66` | `EquippedWeaponType` | `0x2847E85B` | `ObservedPlayerName` |
| `0x29C80A40` | `TotalAmmo` | `0x29F229E0` | `WallMaxCount` | `0x2C5859B4` | `IsBot` |
| `0x2CECF817` | `Type` | `0x2E4CD7C7` | `CooldownStatus` | `0x30D2D709` | `DeviceState` |
| `0x30EF638D` | `IsPrimaryWeapon` | `0x3106A3BE` | `DisplayedHealth` | `0x3308E6AF` | `CanInteract` |
| `0x33DF4ED9` | `IsRappeling` | `0x36B8CEE7` | `PlatformPlayerID` | `0x3D35120B` | `IsEnemy` |
| `0x3D4324F5` | `IsLethal` | `0x3E633AE3` | `IsBlocked` | `0x3E6D5B6D` | `AmmoLeft` |
| `0x3F44C40B` | `HackStatus` | `0x41B24805` | `Index` | `0x44186B66` | `Count` |
| `0x457AEBA0` | `GadgetName` | `0x46A751AF` | `CurrentTier` | `0x484CB451` | `InteractionText` |
| `0x49B9C705` | `ProfileType` | `0x4A6A6FB3` | `IsAttacker` | `0x4CF6B9B5` | `IsSelected` |
| `0x4E640825` | `CurrentRoundIndex` | `0x4FBDD114` | `Ammo` | `0x4FDC6133` | `ActionID` |
| `0x5016F6EB` | `ActiveReticle` | `0x507B2E78` | `VictimColor` | `0x50A168D0` | `IsDisabled` |
| `0x5438EED9` | `IsConnecting` | `0x54E5D055` | `RefillRatio` | `0x55F8688D` | `HasDefuser` |
| `0x57034B6C` | `GrenadeType` | `0x59493B0C` | `ShellState` | `0x596972C5` | `HackCriticalDistance` |
| `0x5AD5B3B8` | `DroneMaxCount` | `0x5B23B652` | `ShieldState` | `0x5B35A4C7` | `OverlayType` |
| `0x5B4093CD` | `ActiveMarkers` | `0x6252FDFF` | `State` | `0x63A6A169` | `TotalCookingTime` |
| `0x65F0F32F` | `HackedItemCount` | `0x675EC68C` | `Disclaimer` | `0x67FBCFDA` | `ScanChargesAvailable` |
| `0x6C4335CA` | `HasLeft` | `0x70DE98C1` | `KillerColor` | `0x7242F48D` | `CurrentOperatorIcon` |
| `0x725D9CCD` | `MatchDeaths` | `0x72A64911` | `MaxHealth` | `0x7300948E` | `IsActive` |
| `0x76064063` | `DroneDeployedCount` | `0x78B46D4F` | `IsAiming` | `0x790009E3` | `Message` |
| `0x7BF1ACFE` | `UsesNickname` | `0x7ECDBC7D` | `GadgetIcon` | `0x7F29E296` | `Duration` |
| `0x804FDAEC` | `MatchScore` | `0x82FAC0D0` | `IsLegendary` | `0x831A1DF8` | `IsCritical` |
| `0x8485355B` | `DroneState` | `0x87B26BAF` | `SquadStatus` | `0x87C40DAC` | `DetectionZoneSize` |
| `0x8801B1A6` | `ObservedOperatorIcon` | `0x8F18CC63` | `OperatorName` | `0x90D07624` | `IsDroneActive` |
| `0x94D35E2C` | `HasCounter` | `0x9787C28F` | `GadgetType` | `0x9A52D8F5` | `IsRefilling` |
| `0x9B814FCB` | `ResourceProgressRatio` | `0x9CE0E389` | `GameModeType` | `0x9DB1D21C` | `MatchKills` |
| `0x9E2E594D` | `HackedGadgetIcon` | `0x9E7F734D` | `MatchAssists` | `0x9E86393A` | `IsVisible` |
| `0x9F305CD3` | `MaxCount` | `0xA06FEEB9` | `ScanProgressRatio` | `0xA24D3709` | `IsCooking` |
| `0xA2A7AB58` | `ShowTargetLocation` | `0xA2CFA3C2` | `DroneCount` | `0xA5F688E7` | `PlayerLifeState` |
| `0xA7E8EB9D` | `Location` | `0xA9319941` | `HackProgressRatio` | `0xA9A2612E` | `TeamColor` |
| `0xAA4BBC34` | `MagazineCount` | `0xAAA817BB` | `CanShoot` | `0xAADC3D32` | `ResultType` |
| `0xAB11F11E` | `Timer` | `0xAB241D84` | `MatchPlacementLabel` | `0xB23048FE` | `HasCooldown` |
| `0xB4AF9BBE` | `OperatorIcon` | `0xB5D53960` | `BanState` | `0xB5F44CC8` | `CooldownRatio` |
| `0xB8C0C92D` | `HackDistance` | `0xC13FD73B` | `IsEquipped` | `0xC1406A0D` | `Angle` |
| `0xC43218CC` | `SelectedWeaponType` | `0xC470472F` | `KillCount` | `0xC5A686E5` | `Icon` |
| `0xC9527BDD` | `PreviousHealthRatio` | `0xC9762625` | `Health` | `0xCA9998AF` | `LocationName` |
| `0xCEFCC5F5` | `PlayersVoteCount` | `0xD01DD053` | `IsShieldEquipped` | `0xD21DB7B6` | `PlayerSlotType` |
| `0xD2C0DF13` | `MaxPreparations` | `0xD34F09BB` | `TimerState` | `0xD373835C` | `ProgressRatio` |
| `0xD48DDCA4` | `CanFire` | `0xD55F88F8` | `IsReloading` | `0xD5ACCB53` | `TargetLocation` |
| `0xD88FA697` | `IsHudActive` | `0xDB303EE4` | `TriggeredTrapCount` | `0xDC43B23E` | `MaxAmmo` |
| `0xDC9B9407` | `ReplayUserName` | `0xDCE9C4BC` | `IsInteracting` | `0xDF924EF3` | `ActiveTrapCount` |
| `0xE1034947` | `IsScreenActive` | `0xE105AAA9` | `IsDeployable` | `0xE1F4B047` | `CurrentStatus` |
| `0xE3BA4741` | `CookingTime` | `0xE5D5FDCC` | `IsBlinking` | `0xE64A7EF3` | `SelectedIndex` |
| `0xE9068CE5` | `DefuserInteractionType` | `0xEA0CE4E7` | `HasDuration` | `0xEAF7576F` | `Title` |
| `0xEB28D56F` | `ActiveReticleType` | `0xEB7FA3E9` | `DefuserInteractionProgress` | `0xEE3FCD0D` | `IsReady` |
| `0xF0AE3B1B` | `IsAimed` | `0xF1E2874C` | `IsExtended` | `0xF2E1E039` | `Height` |
| `0xF32D7DF5` | `StartAnimation` | `0xF3944B39` | `HideAmmoLeft` | `0xF4F41083` | `MatchPlacement` |
| `0xF5DD782A` | `WeaponReticleType` | `0xF62AA42C` | `VotingType` | `0xF81C1A0B` | `IsPierceable` |
