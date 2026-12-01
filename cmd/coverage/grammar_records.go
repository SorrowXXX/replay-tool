package main

import (
	"encoding/binary"
	"fmt"
)

// Entity records of section 0xE3C4A520 (and of its prelude block).
//
//	entry payload = [u16 n] n x record
//	record        = [ref u64][size u32][archetype u32 0xFE8573xx][body: size-4 bytes]  (H-001)

// recordsFrame checks that [p, e) is exactly [u16 n] + n records and returns
// the record offsets. It has no side effects.
func (s *scanner) recordsFrame(p, e int) ([]int, bool) {
	if p+2 > e {
		return nil, false
	}
	n := int(binary.LittleEndian.Uint16(s.b[p:]))
	q := p + 2
	offs := make([]int, 0, n)
	for q+16 <= e {
		arch := s.u32(q + 12)
		size := int(s.u32(q + 8))
		if arch&0xFFFFFF00 != 0xFE857300 || size < 4 || q+12+size > e {
			return nil, false
		}
		offs = append(offs, q)
		q += 12 + size
	}
	return offs, q == e && len(offs) == n
}

func (s *scanner) gRecords(c *cur, _ string) {
	offs, ok := s.recordsFrame(c.p, c.e)
	if !ok {
		c.bad = true
		return
	}
	for _, q := range offs {
		ref := binary.LittleEndian.Uint64(s.b[q:])
		size := int(s.u32(q + 8))
		arch := s.b[q+12]
		end := q + 12 + size
		c.o.spans = append(c.o.spans, span{q, q + 16, levelDecoded}) // ref8 + size + archetype (H-001)
		body := q + 16
		var key string
		parsed := false
		rc := &cur{b: s.b, p: body, e: end, o: c.o}
		sp := rc.save()
		switch arch {
		case archUpdate:
			if body < end {
				key = fmt.Sprintf("update M=0x%02X", s.b[body])
			} else {
				key = "update (empty)"
			}
			s.gUpdate(rc, s.classes[ref])
		case archSpawn:
			key = fmt.Sprintf("spawn size %d", size)
			s.classes[ref] = size
			s.gSpawn(rc, false)
		case archObj62:
			key = "archetype 0x62"
			s.gSpawn(rc, true)
		case archDestroy:
			key = "archetype 0x63"
			rc.bad = size != 4
		default:
			key = fmt.Sprintf("archetype 0x%02X", arch)
			rc.bad = true
		}
		if !rc.bad && rc.p == end {
			parsed = true
		} else {
			rc.restore(sp)
		}
		c.o.records = append(c.o.records, recordRef{off: q, end: end, key: key, parsed: parsed})
	}
	c.p = c.e
}

// gUpdate reads an FC-UPDATE body (H-200, probable): [M u8] then one group per
// set bit of M, in the order 0x80, 0x40, 0x20, 0x10, 0x08. The group form of
// 0x20 / 0x08 depends on the entity class (SPAWN size, 0 when unknown).
func (s *scanner) gUpdate(c *cur, cls int) {
	m := c.u8()
	c.markBack(c.p-1, levelProbable) // group mask (H-200)
	if c.bad || m&0x07 != 0 {
		c.bad = true
		return
	}
	if m&0x80 != 0 {
		gTransform(c, false)
	}
	if m&0x40 != 0 && !c.bad {
		c.try(false, func() { gPacket(c) }, func() { gPolyline(c) })
	}
	if m&0x20 != 0 && !c.bad {
		switch {
		case cls == classPlayer || cls == class266:
			gLists(c)
		case cls != 0:
			gPacket(c)
		default:
			c.try(false, func() { gLists(c) }, func() { gPacket(c) })
		}
	}
	if m&0x10 != 0 && !c.bad {
		gPacket(c)
	}
	if m&0x08 != 0 && !c.bad {
		switch cls {
		case classPlayer:
			gPlayerD(c)
		case class266:
			gD266(c)
		case 0:
			c.try(true, func() { gPlayerD(c) }, func() { gD266(c) })
		default:
			c.bad = true // D group of other classes: not described
		}
	}
}

// gTransform reads the transform group (H-201, H-202, validated):
// [S u8] S&1: XYZ f32 + u32 0 ; S&2: quaternion ; S&4: u8 ; S&8: u16.
// S&0x10 (attachment list) is not decoded, except the empty list of 0x62.
func gTransform(c *cur, in62 bool) {
	lv := levelDecoded
	if in62 {
		lv = levelProbable // H-211 is probable
	}
	sb := c.u8()
	if c.bad || sb&0xE0 != 0 || (sb&0x10 != 0 && !in62) {
		c.bad = true
		return
	}
	if sb&1 != 0 {
		c.take(12, lv) // position
		c.take(4, lv)  // 4th word of the position vector, always 0 (H-201)
	}
	if sb&2 != 0 {
		c.take(16, lv) // orientation quaternion
	}
	if sb&4 != 0 {
		c.take(1, levelFramed)
	}
	if sb&8 != 0 {
		c.take(2, levelFramed)
	}
	if sb&0x10 != 0 && c.u8() != 0 {
		c.bad = true
	}
}

// gLists reads the list group of player / class-266 entities (H-203, validated):
// [nL u8] nL x ([X u16][a u8][cnt u8] cnt x item [Y u16]),
// item = [type u8][hash u32][payload] (payload layout H-204, probable).
func gLists(c *cur) {
	nl := c.u8()
	for i := 0; i < nl && !c.bad; i++ {
		c.take(3, levelFramed)
		cnt := c.u8()
		for k := 0; k < cnt && !c.bad; k++ {
			t := byte(c.u8())
			h := c.u32()
			n, ok := listItemSize[t]
			if !ok || c.bad {
				c.bad = true
				return
			}
			bone, isBone := boneHashes[h]
			if isBone {
				c.markBack(c.p-4, levelDecoded) // exact CRC32 name (H-205)
			}
			if isBone && t == 0x00 && (bone == "LeftFoot" || bone == "RightFoot") {
				c.take(12, levelDecoded) // foot position (H-205)
				c.take(4, levelProbable) // f32 1.0
				c.take(16, levelDecoded) // foot orientation
				c.take(4, levelProbable) // weight in [0, 1]
				continue
			}
			if t == 0x00 || t == 0x04 {
				// H-204 (probable): XYZ, f32 1.0, quaternion, then weight / u32 0xFFFFFFxx.
				c.take(12, levelProbable)
				c.take(4, levelFramed)
				c.take(16, levelProbable)
				c.take(4, levelFramed)
				continue
			}
			// 0x03 / 0x07 / 0x0B: u16 idx, ref F0 (target unknown), u32 0, f32 / u32.
			c.take(n, levelFramed)
		}
		c.take(2, levelFramed) // Y
	}
}

// gPacket reads a P packet (H-206, probable): [S u8] S&4: [u16 len][hash][len-4]
// fixed-size block ; S&8: [u8 n] n x [hash u32][u32 1][f32] (camera item, H-209).
func gPacket(c *cur) {
	sb := c.u8()
	if c.bad || sb&^0x0C != 0 {
		c.bad = true
		return
	}
	if sb&4 != 0 {
		l := c.u16()
		h := c.u32()
		if c.bad || l < 4 {
			c.bad = true
			return
		}
		start := c.p
		c.take(l-4, levelFramed)
		if !c.bad && h == playerBlockHash && l-4 == 717 {
			for _, f := range playerBlockFields {
				c.o.spans = append(c.o.spans, span{start + f.Off, start + f.Off + 4, levelProbable}) // H-207
			}
		}
	}
	if sb&8 != 0 {
		n := c.u8()
		c.take(12*n, levelFramed) // f32 of the camera item: meaning unknown (H-209)
	}
}

// gPolyline reads the 0x40 polyline form [u32 n] n x (XYZ f32, f32).
func gPolyline(c *cur) {
	n := int(c.u32())
	if c.bad || n == 0 || n > 64 {
		c.bad = true
		return
	}
	for i := 0; i < n && !c.bad; i++ {
		c.take(12, levelProbable)
		c.take(4, levelFramed)
	}
}

// gPlayerD reads the player D group (H-208): [u32 mask] fields by increasing
// bit, then [u8 n][n bytes]. Bit 1 is the aim quaternion (validated, H-209).
func gPlayerD(c *cur) {
	mask := c.u32()
	for bit := 0; bit < 32 && !c.bad; bit++ {
		if mask>>uint(bit)&1 == 0 {
			continue
		}
		if bit == 19 {
			n := int(c.u32())
			c.take(8*n, levelFramed)
			continue
		}
		sz, ok := playerDBitSize[bit]
		if !ok {
			c.bad = true
			return
		}
		if bit == 1 {
			c.take(sz, levelDecoded) // aim quaternion of the record's entity
		} else {
			c.take(sz, levelFramed)
		}
	}
	n := c.u8()
	c.take(n, levelFramed)
}

// gD266 reads the class-266 D group (H-212): [u8 n] n x [u8 tag][value].
func gD266(c *cur) {
	n := c.u8()
	for i := 0; i < n && !c.bad; i++ {
		sz, ok := class266DTag[byte(c.u8())]
		if !ok {
			c.bad = true
			return
		}
		c.take(sz, levelFramed)
	}
}

// gSpawn reads a SPAWN body (H-210, validated): echo ref, u32 0, XYZ, quat,
// u8 flags, parent ref, [u32 n] n x class hash, asset id u64, u32 0,
// [u32 m] m x (value u64, slot hash u32, category u32), 17-byte tail.
// With in62, the body is followed by a full transform (archetype 0x62, H-211).
func (s *scanner) gSpawn(c *cur, in62 bool) {
	lv := levelDecoded
	if in62 {
		lv = levelProbable
	}
	c.take(8, lv)  // echo of the entity ref
	c.take(4, lv)  // always 0
	c.take(12, lv) // position
	c.take(16, lv) // orientation
	c.take(1, levelFramed)
	c.take(8, levelProbable) // parent ref (0 or F0)
	n := int(c.u32())
	c.take(4*n, levelFramed) // class hash chain
	c.take(8, levelProbable) // asset id
	c.take(4, levelFramed)
	m := int(c.u32())
	for i := 0; i < m && !c.bad; i++ {
		if !c.need(16) {
			return
		}
		key := binary.LittleEndian.Uint32(c.b[c.p+8:])
		if kh, ok := slotHashes[key]; ok {
			c.take(16, kh.Confidence) // [item id u64][slot hash][category]
		} else {
			c.take(16, levelFramed)
		}
	}
	c.take(17, levelFramed)
	if in62 {
		gTransform(c, true)
	}
}
