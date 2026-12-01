package main

import (
	"encoding/binary"
	"fmt"
	"math/rand"
)

// level is how well a byte is understood. Levels only ever go up.
type level uint8

const (
	levelUnknown  level = iota // nothing known
	levelFramed                // structure / boundaries known, meaning not
	levelProbable              // meaning guessed from value patterns
	levelDecoded               // meaning confirmed against ground truth
)

var levelNames = [...]string{"unknown", "framed", "probable", "decoded"}

func (l level) String() string { return levelNames[l] }

// Region of the decompressed replay: the prelude, or one section (named by its
// hash), or "unframed" when the file model does not apply.
type Region struct {
	Name  string `json:"name"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

// recordRef is one entity record [ref u64][size u32][archetype u32][body] of
// section 0xE3C4A520 (or of its prelude block).
type recordRef struct {
	off, end int
	key      string
	parsed   bool // body read to its last byte by the record grammar
}

type tlvHit struct {
	hash   uint32
	length int // value length; -1 for reference operations (0x1A/0x1B/0x1E)
	value  []byte
	region string
}

// grammarStat counts how many entries of a section (or prelude blocks) a
// grammar reads exactly, to the last byte.
type grammarStat struct {
	Entries   int   `json:"entries"`
	EntriesOK int   `json:"entriesOK"`
	Bytes     int64 `json:"bytes"`
	BytesOK   int64 `json:"bytesOK"`
}

type section struct {
	hash     uint32
	off, end int
	entries  [][3]int // entry header offset, tick, payload length
}

type preludeBlock struct {
	off, n int
	owner  string // section hash the block was attributed to, "" if none
}

type scanner struct {
	b       []byte
	lv      []level
	regions []Region
	records []recordRef
	tlvs    []tlvHit
	stats   map[string]*grammarStat // by section name (+ "prelude blocks")
	classes map[uint64]int          // entity ref -> SPAWN size (entity class)
	// classHash: entity ref -> last hash of the SPAWN class chain
	classHash map[uint64]uint32
	secs      []section
	blocks    []preludeBlock
	framed    bool
	shuffle   bool // control: shuffle entry payloads before reading them
}

func newScanner(b []byte) *scanner {
	return &scanner{b: b, lv: make([]level, len(b)), stats: map[string]*grammarStat{}, classes: map[uint64]int{}, classHash: map[uint64]uint32{}}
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

func secName(h uint32) string { return fmt.Sprintf("0x%08X", h) }

func (s *scanner) stat(name string) *grammarStat {
	st := s.stats[name]
	if st == nil {
		st = &grammarStat{}
		s.stats[name] = st
	}
	return st
}

// ---- Parsing cursor --------------------------------------------------------

type span struct {
	a, z int
	l    level
}

// out collects what a grammar produces; it is applied only when the grammar
// reads its input exactly (commit), so a failed parse leaves no marks.
type out struct {
	spans   []span
	tlvs    []tlvHit
	records []recordRef
}

func (o *out) reset() { o.spans, o.tlvs, o.records = o.spans[:0], o.tlvs[:0], o.records[:0] }

type cur struct {
	b    []byte
	p, e int
	bad  bool
	o    *out
}

func (c *cur) need(n int) bool {
	if c.bad || n < 0 || c.p+n > c.e {
		c.bad = true
		return false
	}
	return true
}

func (c *cur) u8() int {
	if !c.need(1) {
		return 0
	}
	v := c.b[c.p]
	c.p++
	return int(v)
}

func (c *cur) u16() int {
	if !c.need(2) {
		return 0
	}
	v := binary.LittleEndian.Uint16(c.b[c.p:])
	c.p += 2
	return int(v)
}

func (c *cur) u32() uint32 {
	if !c.need(4) {
		return 0
	}
	v := binary.LittleEndian.Uint32(c.b[c.p:])
	c.p += 4
	return v
}

func (c *cur) u64() uint64 {
	if !c.need(8) {
		return 0
	}
	v := binary.LittleEndian.Uint64(c.b[c.p:])
	c.p += 8
	return v
}

// take marks the next n bytes at level l and advances.
func (c *cur) take(n int, l level) {
	if !c.need(n) {
		return
	}
	if l > levelFramed {
		c.o.spans = append(c.o.spans, span{c.p, c.p + n, l})
	}
	c.p += n
}

// markBack marks [a, c.p) at level l (fields already read).
func (c *cur) markBack(a int, l level) {
	if !c.bad && l > levelFramed {
		c.o.spans = append(c.o.spans, span{a, c.p, l})
	}
}

type savePoint struct{ p, ns, nt, nr int }

func (c *cur) save() savePoint {
	return savePoint{c.p, len(c.o.spans), len(c.o.tlvs), len(c.o.records)}
}

func (c *cur) restore(sp savePoint) {
	c.p, c.bad = sp.p, false
	c.o.spans, c.o.tlvs, c.o.records = c.o.spans[:sp.ns], c.o.tlvs[:sp.nt], c.o.records[:sp.nr]
}

// try runs alternatives until one succeeds (and, if exact, ends at c.e).
func (c *cur) try(exact bool, fns ...func()) bool {
	sp := c.save()
	for _, f := range fns {
		f()
		if !c.bad && (!exact || c.p == c.e) {
			return true
		}
		c.restore(sp)
	}
	c.bad = true
	return false
}

func (s *scanner) commit(o *out) {
	for _, sp := range o.spans {
		s.mark(sp.a, sp.z, sp.l)
	}
	s.tlvs = append(s.tlvs, o.tlvs...)
	s.records = append(s.records, o.records...)
}

// ---- File model (H-300a) -----------------------------------------------------

// frameFile finds the prelude block count x such that the prelude reads as x
// blocks [len u32][u32 0][payload], then u32 0 and (N, x, 0), and the sections
// read exactly to the end of the file.
func (s *scanner) frameFile() bool {
	n := len(s.b)
	for x := 1; x <= 40; x++ {
		p := 0
		var blocks []preludeBlock
		ok := true
		for i := 0; i < x; i++ {
			if p+8 > n || s.u32(p+4) != 0 {
				ok = false
				break
			}
			l := int(s.u32(p))
			if p+8+l > n {
				ok = false
				break
			}
			blocks = append(blocks, preludeBlock{off: p + 8, n: l})
			p += 8 + l
		}
		if !ok || p+16 > n || s.u32(p) != 0 || int(s.u32(p+8)) != x || s.u32(p+12) != 0 {
			continue
		}
		secs, ok := s.walkSections(p + 16)
		if !ok {
			continue
		}
		s.blocks, s.secs = blocks, secs
		// Marks: block headers, trailer, section and entry headers are framed.
		q := 0
		for _, bl := range blocks {
			s.mark(q, bl.off+bl.n, levelFramed)
			q = bl.off + bl.n
		}
		s.mark(q, p+16, levelFramed)
		s.regions = append(s.regions, Region{"prelude", 0, p + 16})
		for _, sc := range secs {
			s.mark(sc.off, sc.end, levelFramed)
			for _, en := range sc.entries {
				s.mark(en[0], en[0]+4, levelProbable) // tick (~240 per second, not calibrated)
			}
			s.regions = append(s.regions, Region{secName(sc.hash), sc.off, sc.end})
		}
		return true
	}
	return false
}

func (s *scanner) walkSections(p int) ([]section, bool) {
	n := len(s.b)
	var secs []section
	for p < n {
		if p+21 > n || s.b[p+12] != 0 || s.u32(p+17) != 0 {
			return nil, false
		}
		cnt := int(s.u32(p + 13))
		sc := section{hash: s.u32(p), off: p}
		q := p + 21
		for i := 0; i < cnt; i++ {
			if q+12 > n {
				return nil, false
			}
			l := int(s.u32(q + 4))
			if q+12+l > n || l < 0 {
				return nil, false
			}
			sc.entries = append(sc.entries, [3]int{q, int(s.u32(q)), l})
			q += 12 + l
		}
		sc.end = q
		secs = append(secs, sc)
		p = q
	}
	return secs, len(secs) > 0
}

// ---- Driver ------------------------------------------------------------------

type grammar func(c *cur, region string)

func (s *scanner) grammarFor(h uint32) grammar {
	switch h {
	case secRecords:
		return s.gRecords
	case secProps:
		return s.gOps
	case secD354:
		return s.gD354
	case sec3D6A:
		return s.g3D6A
	case sec35C4:
		return s.g35C4
	case sec6F97, sec832D, secF43A, secC1C2, sec6742, sec1C78:
		return func(c *cur, _ string) { gSmall(h, c) }
	}
	return nil
}

func (s *scanner) shufflePayloads() {
	rng := rand.New(rand.NewSource(20261201))
	shuf := func(a, z int) {
		for i := z - 1; i > a; i-- {
			j := a + rng.Intn(i-a+1)
			s.b[i], s.b[j] = s.b[j], s.b[i]
		}
	}
	for _, bl := range s.blocks {
		shuf(bl.off, bl.off+bl.n)
	}
	for _, sc := range s.secs {
		for _, en := range sc.entries {
			shuf(en[0]+12, en[0]+12+en[2])
		}
	}
}

func (s *scanner) run() {
	if !s.frameFile() {
		s.regions = []Region{{"unframed", 0, len(s.b)}}
		return
	}
	s.framed = true
	if s.shuffle {
		s.shufflePayloads()
	}
	present := map[uint32]bool{}
	for _, sc := range s.secs {
		present[sc.hash] = true
	}
	var o out
	// Prelude: one block per section (H-300a); each block is read by the
	// grammar of its section (H-300b, probable). A block is attributed only
	// when exactly one grammar reads it exactly.
	pst := s.stat("prelude blocks")
	for i, bl := range s.blocks {
		if bl.n == 0 {
			continue
		}
		pst.Entries++
		pst.Bytes += int64(bl.n)
		var owner uint32
		hits := 0
		for _, h := range []uint32{secRecords, secProps, secD354, sec3D6A, sec35C4, sec6F97, sec832D, secF43A, secC1C2} {
			if !present[h] {
				continue
			}
			if h == secRecords {
				if _, ok := s.recordsFrame(bl.off, bl.off+bl.n); ok {
					owner, hits = h, hits+1
				}
				continue
			}
			o.reset()
			c := &cur{b: s.b, p: bl.off, e: bl.off + bl.n, o: &o}
			s.grammarFor(h)(c, "prelude")
			if !c.bad && c.p == c.e {
				owner, hits = h, hits+1
			}
		}
		if hits != 1 {
			continue
		}
		o.reset()
		c := &cur{b: s.b, p: bl.off, e: bl.off + bl.n, o: &o}
		if owner == secRecords {
			s.gRecords(c, "prelude")
		} else {
			s.grammarFor(owner)(c, "prelude")
		}
		if !c.bad && c.p == c.e {
			s.commit(&o)
			s.blocks[i].owner = secName(owner)
			pst.EntriesOK++
			pst.BytesOK += int64(bl.n)
		}
	}
	for _, sc := range s.secs {
		g := s.grammarFor(sc.hash)
		if g == nil {
			continue
		}
		name := secName(sc.hash)
		st := s.stat(name)
		for _, en := range sc.entries {
			if en[2] == 0 {
				continue // start / end markers
			}
			st.Entries++
			st.Bytes += int64(en[2])
			o.reset()
			c := &cur{b: s.b, p: en[0] + 12, e: en[0] + 12 + en[2], o: &o}
			g(c, name)
			if !c.bad && c.p == c.e {
				s.commit(&o)
				st.EntriesOK++
				st.BytesOK += int64(en[2])
			}
		}
	}
}

func hexPreview(b []byte, max int) string {
	if len(b) > max {
		b = b[:max]
	}
	return fmt.Sprintf("% x", b)
}
