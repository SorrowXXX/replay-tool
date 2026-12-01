package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

// level is how well a byte is understood. Levels only ever go up.
type level uint8

const (
	levelUnknown  level = iota // nothing known
	levelFramed                // structure / boundaries known, meaning not
	levelProbable              // meaning guessed from value patterns
	levelDecoded               // meaning confirmed and parsed
)

var levelNames = [...]string{"unknown", "framed", "probable", "decoded"}

func (l level) String() string { return levelNames[l] }

// Region of the decompressed replay.
type Region struct {
	Name  string `json:"name"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

// record is one entity-replication record: [ref8][size u32][archetype u32][body].
type record struct {
	off   int    // offset of the ref (record start)
	size  int    // size field (bytes from archetype start to record end)
	arch  byte   // 0x60..0x63
	typ   uint16 // only for 0x60 (FC-UPDATE)
	isMrk bool   // 14-byte frame marker
}

type tlvHit struct {
	hash   uint32
	length int
	value  []byte
	region string
}

type scanner struct {
	b       []byte
	lv      []level
	regions []Region
	records []record
	gaps    [][2]int // unparsed spans inside the record stream
	tlvs    []tlvHit // TLVs with unknown hashes
}

func newScanner(b []byte) *scanner {
	return &scanner{b: b, lv: make([]level, len(b))}
}

func (s *scanner) mark(a, z int, l level) {
	if a < 0 {
		a = 0
	}
	if z > len(s.b) {
		z = len(s.b)
	}
	for i := a; i < z; i++ {
		if s.lv[i] < l {
			s.lv[i] = l
		}
	}
}

func (s *scanner) u32(i int) uint32 { return binary.LittleEndian.Uint32(s.b[i:]) }

func (s *scanner) regionAt(off int) string {
	for _, r := range s.regions {
		if off >= r.Start && off < r.End {
			return r.Name
		}
	}
	return "?"
}

// isRecordAt reports whether a well-formed record starts at i.
func (s *scanner) isRecordAt(i int) bool {
	n := len(s.b)
	if i < 0 || i+18 > n {
		return false
	}
	a := s.b[i+12 : i+16]
	if a[1] != 0x73 || a[2] != 0x85 || a[3] != 0xFE || a[0] < 0x60 || a[0] > 0x63 {
		return false
	}
	size := int(s.u32(i + 8))
	return size >= 4 && i+12+size <= n
}

// walkRecords frames the entity-replication stream and splits the file into
// prelude / records / tail regions.
func (s *scanner) walkRecords() {
	n := len(s.b)
	archTail := []byte{0x73, 0x85, 0xFE}
	start := -1
	for j := bytes.Index(s.b, archTail); j >= 0; {
		if s.isRecordAt(j - 13) {
			start = j - 13
			break
		}
		k := bytes.Index(s.b[j+1:], archTail)
		if k < 0 {
			break
		}
		j += 1 + k
	}
	if start < 0 {
		s.regions = []Region{{"tail", 0, n}}
		return
	}
	i, lastEnd := start, start
	for i < n-18 {
		if s.isRecordAt(i) {
			size := int(s.u32(i + 8))
			r := record{off: i, size: size, arch: s.b[i+12]}
			if r.arch == 0x60 {
				r.typ = binary.LittleEndian.Uint16(s.b[i+16:])
			}
			s.records = append(s.records, r)
			i += 12 + size
			lastEnd = i
			continue
		}
		if s.isRecordAt(i + 14) { // 14-byte frame marker between records
			s.records = append(s.records, record{off: i, size: 2, isMrk: true})
			i += 14
			lastEnd = i
			continue
		}
		// Desync: look for the next record start.
		next := -1
		for j := i + 1; j < n; {
			k := bytes.Index(s.b[j:], archTail)
			if k < 0 {
				break
			}
			if s.isRecordAt(j + k - 13) {
				next = j + k - 13
				break
			}
			j += k + 1
		}
		if next < 0 {
			break
		}
		s.gaps = append(s.gaps, [2]int{i, next})
		i = next
	}
	s.regions = []Region{{"prelude", 0, start}, {"records", start, lastEnd}, {"tail", lastEnd, n}}
}

// markRecords applies the known field layout of each record.
func (s *scanner) markRecords() {
	for _, r := range s.records {
		if r.isMrk {
			s.mark(r.off, r.off+14, levelFramed)
			continue
		}
		end := r.off + 12 + r.size
		body := r.off + 16
		s.mark(r.off, body, levelDecoded) // ref8 + size + archetype
		s.mark(body, end, levelFramed)
		switch r.arch {
		case 0x60:
			s.mark(body, body+2, levelDecoded) // type code
			p := body + 2
			if r.typ&0x80 != 0 && p+12 <= end {
				s.mark(p, p+12, levelDecoded) // XYZ
				if r.typ&0xFF00 == 0x0300 && p+32 <= end {
					s.mark(p+16, p+32, levelDecoded) // quaternion (after 4-byte unknown scalar)
				}
			}
			s.markBones(p, end)
			s.markDroneTail(body, end)
		case 0x61: // SPAWN
			s.mark(body, body+8, levelDecoded) // echo of entity ref
			if body+56 <= end {
				s.mark(body+56, body+64, levelProbable) // hashA / hashB (gadget id)
			}
		}
	}
}

func (s *scanner) markBones(a, z int) {
	for _, m := range [][]byte{boneHead, boneChest} {
		for i := a; i < z; {
			k := bytes.Index(s.b[i:z], m)
			if k < 0 {
				break
			}
			p := i + k
			s.mark(p, p+len(m)+36, levelDecoded)
			i = p + 1
		}
	}
}

func (s *scanner) markDroneTail(a, z int) {
	from := z - 200
	if from < a {
		from = a
	}
	for i := from; i+7 <= z; i++ {
		if s.b[i] == 0x04 && s.b[i+1] == 0xFF && s.b[i+6] == 0xF0 {
			s.mark(i, i+7, levelDecoded)
			return
		}
	}
}

// parseTLV parses [0x22][hash][len][value] or [0x23][ref8][hash][len][value] at i.
// Returns hash, header length, value length, ok.
func (s *scanner) parseTLV(i int) (uint32, int, int, bool) {
	n := len(s.b)
	var hdr int
	switch s.b[i] {
	case 0x22:
		hdr = 1
	case 0x23:
		if i+9 > n || s.b[i+4] != 0xF0 || s.u32(i+5) != 0 {
			return 0, 0, 0, false
		}
		hdr = 9
	default:
		return 0, 0, 0, false
	}
	if i+hdr+5 > n {
		return 0, 0, 0, false
	}
	h := s.u32(i + hdr)
	l := int(s.b[i+hdr+4])
	hdr += 5
	if i+hdr+l > n {
		return 0, 0, 0, false
	}
	if _, known := knownHashes[h]; !known && l != 1 && l != 2 && l != 4 && l != 8 {
		return 0, 0, 0, false
	}
	return h, hdr, l, true
}

// markTLVs finds TLV chains anywhere in the file. An unknown-hash TLV is only
// accepted when it is part of a chain of at least two TLVs, to limit false
// positives in float data.
func (s *scanner) markTLVs() {
	n := len(s.b)
	for i := 0; i < n-6; {
		c := s.b[i]
		if c != 0x22 && c != 0x23 {
			i++
			continue
		}
		type item struct {
			off, hdr, l int
			h           uint32
		}
		var chain []item
		for j := i; j < n-6; {
			h, hdr, l, ok := s.parseTLV(j)
			if !ok {
				break
			}
			chain = append(chain, item{j, hdr, l, h})
			j += hdr + l
		}
		if len(chain) == 0 {
			i++
			continue
		}
		if len(chain) == 1 {
			if _, known := knownHashes[chain[0].h]; !known {
				i++
				continue
			}
		}
		for _, t := range chain {
			end := t.off + t.hdr + t.l
			if kh, ok := knownHashes[t.h]; ok {
				s.mark(t.off, end, kh.Confidence)
			} else {
				s.mark(t.off, end, levelFramed)
				s.tlvs = append(s.tlvs, tlvHit{t.h, t.l, s.b[t.off+t.hdr : end], s.regionAt(t.off)})
			}
		}
		last := chain[len(chain)-1]
		i = last.off + last.hdr + last.l
	}
}

func (s *scanner) markPatterns() {
	n := len(s.b)
	findAll := func(p []byte, f func(i int)) {
		for i := 0; ; {
			k := bytes.Index(s.b[i:], p)
			if k < 0 {
				return
			}
			f(i + k)
			i += k + 1
		}
	}
	// Health-style [ref8][hash][f32] records.
	for _, h := range healthHashes {
		var p [4]byte
		binary.LittleEndian.PutUint32(p[:], h)
		findAll(p[:], func(i int) {
			if i >= 8 && i+8 <= n && s.b[i-5] == 0xF0 && s.u32(i-4) == 0 {
				s.mark(i-8, i+8, knownHashes[h].Confidence)
			}
		})
	}
	// Loadout slot records [GameID u64][auxHash][category].
	for _, h := range loadoutSlotHashes {
		var p [4]byte
		binary.LittleEndian.PutUint32(p[:], h)
		findAll(p[:], func(i int) {
			if i >= 8 && i+8 <= n {
				switch s.u32(i + 4) {
				case 0x16, 0x18, 0x0A, 0x03:
					s.mark(i-8, i+8, levelDecoded)
				}
			}
		})
	}
	// Ammo blocks: [ref4][0000][77 CA 96 DE] then 10-byte [04][u32][22|23][hash] fields.
	findAll(ammoSig, func(i int) {
		if i < 8 || s.b[i-5] != 0xF0 {
			return
		}
		s.mark(i-8, i+4, levelDecoded)
		for j := i + 4; j+10 <= n && s.b[j] == 0x04 && (s.b[j+5] == 0x22 || s.b[j+5] == 0x23); j += 10 {
			s.mark(j, j+10, levelDecoded)
		}
	})
	// Camera frames: sig, 01, [4], 02, quat.
	findAll(cameraSig, func(i int) {
		if i+26 <= n && s.b[i+4] == 0x01 && s.b[i+9] == 0x02 {
			s.mark(i, i+10, levelFramed)
			s.mark(i, i+4, levelDecoded)
			s.mark(i+10, i+26, levelDecoded)
		}
	})
	for _, fp := range fixedPatterns {
		findAll(fp.Bytes, func(i int) { s.mark(i, i+len(fp.Bytes), levelDecoded) })
	}
}

func (s *scanner) run() {
	s.walkRecords()
	s.markRecords()
	s.markPatterns()
	s.markTLVs()
}

func hexPreview(b []byte, max int) string {
	if len(b) > max {
		b = b[:max]
	}
	return fmt.Sprintf("% x", b)
}
