package main

import "encoding/binary"

// ---- HUDChannel 0x0BDD8FA9: property operation stream and its prelude block ----
//
//	payload = [u8 K=4] K x channel                       (H-301, validated)
//	channel = [u32 len] lots                               (0: class 0x09E48417, 1: 0x79366538 killfeed,
//	lot     = 18 [ref8 root] [u32 class] [u32 n] n x op     2: always empty, 3: 0x1A2BABC1)
//	op      = 22 hash u8len val | 23 ref8 hash u8len val   (H-302, validated)
//	        | 1A hash ref8 hash2 | 1B ref8 hash ref8 hash2 (hash2 = class of the target, H-305)
//	        | 26 hash u32idx u8len val | 1E hash u32idx ref8 hash2 (arrays, H-304)
func (s *scanner) gOps(c *cur, region string) {
	k := c.u8()
	for i := 0; i < k && !c.bad; i++ {
		l := int(c.u32())
		if !c.need(l) {
			return
		}
		end := c.p + l
		for c.p < end && !c.bad {
			s.gLot(c, end, region)
		}
		if c.p != end {
			c.bad = true
		}
	}
}

func (s *scanner) gLot(c *cur, end int, region string) {
	save := c.e
	c.e = end
	defer func() { c.e = save }()
	if c.u8() != 0x18 {
		c.bad = true
		return
	}
	c.take(16, levelFramed) // root ref8, class, n
	if c.bad {
		return
	}
	if _, ok := classNames[binary.LittleEndian.Uint32(c.b[c.p-8:])]; ok {
		c.o.spans = append(c.o.spans, span{c.p - 8, c.p - 4, levelProbable}) // class name (H-111)
	}
	n := int(binary.LittleEndian.Uint32(c.b[c.p-4:]))
	for i := 0; i < n && !c.bad; i++ {
		s.gOp(c, region)
	}
}

func (s *scanner) gOp(c *cur, region string) {
	start := c.p
	op := c.u8()
	var h uint32
	vlen := -1
	switch op {
	case 0x22:
		h = c.u32()
		vlen = c.u8()
	case 0x23:
		c.u64()
		h = c.u32()
		vlen = c.u8()
	case 0x26:
		h = c.u32()
		c.u32()
		vlen = c.u8()
	case 0x1A:
		h = c.u32()
		c.u64()
		c.u32()
	case 0x1B:
		c.u64()
		h = c.u32()
		c.u64()
		c.u32()
	case 0x1E:
		h = c.u32()
		c.u32()
		c.u64()
		c.u32()
	default:
		c.bad = true
		return
	}
	valStart := c.p
	if vlen >= 0 {
		c.take(vlen, levelFramed)
	}
	if c.bad {
		return
	}
	if kh, ok := knownHashes[h]; ok {
		c.markBack(start, kh.Confidence)
		return
	}
	v := c.b[valStart:c.p]
	if vlen < 0 {
		v = c.b[valStart-12 : c.p] // ref8 + hash2
	}
	c.o.tlvs = append(c.o.tlvs, tlvHit{hash: h, length: vlen, value: v, region: region})
}

// ---- SoundChannel 0xD354FE63 (H-307 validated; H-308 / H-309 / H-331 probable,
// H-330 validated) ----------------------------------------------------------------
//
//	payload = [u16 mask] ; for each bit i (increasing): [u16 n] n x record_i
func (s *scanner) gD354(c *cur, _ string) {
	mask := c.u16()
	if mask&0xFF00 != 0 {
		c.bad = true
		return
	}
	for i := 0; i < 8 && !c.bad; i++ {
		if mask>>uint(i)&1 == 0 {
			continue
		}
		n := c.u16()
		for k := 0; k < n && !c.bad; k++ {
			switch i {
			case 0:
				// Sound start (H-331, probable): +0 emitter ref, +8 u32 0, +12 asset
				// id A, +20 A', +28/+32 X/Y of the emitter (H-309), +36 u16 a,
				// +38 u16 seq (key closed by list 7, H-330), +40 carrier ref,
				// +48 u32 category, +52 u32 (3 <=> A != A'), then 2 extension lists.
				c.take(8, levelProbable)
				c.take(4, levelFramed)
				c.take(16, levelProbable)
				c.take(8, levelProbable)
				c.take(4, levelDecoded) // key a, seq (validated by list 7)
				c.take(16, levelProbable)
				for j := 0; j < 2 && !c.bad; j++ {
					kn := c.u8()
					for x := 0; x < kn && !c.bad; x++ {
						if c.u8() != 0xFF {
							c.take(38, levelFramed)
						}
					}
				}
			case 1: // [id8][x y z][u32 0]: positions
				c.take(8, levelFramed)
				c.take(12, levelProbable)
				c.take(4, levelFramed)
			case 2: // [id8][quaternion] (unit norm validated, owner meaning probable)
				c.take(8, levelFramed)
				c.take(16, levelProbable)
			case 6: // localized-string id ...65 (H-108)
				c.take(8, levelProbable)
			case 7: // [ref8][u16 a][u16 seq]: end of the list-0 sound with the same key (H-330, 375 500/375 500)
				c.take(12, levelDecoded)
			default:
				c.take(d354Size[i], levelFramed)
			}
		}
	}
}

// ---- FXChannel 0x3D6AEEF5 (H-311 validated; H-327 / H-328 pass 2) -------------
//
//	payload = [u8 mask] ; bits in order 0,2,3,4,5,1,6,7: [u32 n] n x record
//	list 7 record, by kind (structure validated, meaning probable):
//	  1 (34) [01][u32 instance][u64 asset][ref8 r1][ref8 r2][u32][u8]   create
//	  2 (6)  [02][u32 instance][u8 code 4/5]                           destroy
//	  3 (41) [03][u32 instance][hash op][u32 type][u32 h13][u64 target][16 value]
func (s *scanner) g3D6A(c *cur, _ string) {
	mask := c.u8()
	for _, i := range d3d6aOrder {
		if c.bad {
			return
		}
		if mask>>uint(i)&1 == 0 {
			continue
		}
		n := int(c.u32())
		for k := 0; k < n && !c.bad; k++ {
			if sz, ok := d3d6aSize[i]; ok {
				c.take(sz, levelFramed)
				continue
			}
			if i == 6 {
				c.take(8, levelFramed)
				kk := int(c.u32())
				c.take(16*kk, levelFramed)
				continue
			}
			if !c.need(1) {
				return
			}
			kind := c.b[c.p]
			sz, ok := d3d6aB7Kinds[kind]
			if !ok || !c.need(sz) {
				c.bad = true
				return
			}
			switch kind {
			case 1:
				c.take(1, levelFramed)
				c.take(4, levelProbable)  // instance id
				c.take(8, levelProbable)  // asset id
				c.take(16, levelProbable) // carrier refs r1, r2
				c.take(5, levelFramed)
			case 2:
				c.take(1, levelFramed)
				c.take(4, levelProbable) // instance id (alive: 937/937)
				c.take(1, levelFramed)
			case 3:
				op := binary.LittleEndian.Uint32(c.b[c.p+5:])
				typ := binary.LittleEndian.Uint32(c.b[c.p+9:])
				c.take(1, levelFramed)
				c.take(4, levelProbable) // instance id
				c.take(8, levelFramed)   // parameter hash, value type
				c.take(4, levelFramed)   // h13 (not a name CRC, H-117)
				c.take(8, levelProbable) // target id
				if typ == 2 && (op == 0x66B0F313 || op == 0x77EC438C) {
					c.take(16, levelProbable) // RGBA colour (x intensity), H-328
				} else {
					c.take(16, levelFramed)
				}
			}
		}
	}
}

// ---- ControllerChannel 0x35C4A4AC (H-326, validated) ------------------------
//
//	entry   = [u8 n] n x element
//	element = [id64 account][u8 f][u8 g] + [u8 h] if f&0x20 + 2 bytes if f&0x18
//	          + 1 byte if f&0x40 + ref8 observed entity if f&0x80 + 2 x f32 if g&0x08
//	          + ref8 pawn if g&0x02 + 8 bytes if g&0x04 + [u32][id64][u8] if g&0x10
//
// The account id64 (= header player id) and the pawn ref are validated by the
// player <-> pawn rule (H-220, 234/234).
func (s *scanner) g35C4(c *cur, _ string) {
	n := c.u8()
	for i := 0; i < n && !c.bad; i++ {
		c.take(8, levelDecoded) // account id64
		f := c.u8()
		g := c.u8()
		if f&0x20 != 0 {
			c.take(1, levelFramed)
		}
		if f&0x18 != 0 {
			c.take(2, levelFramed)
		}
		if f&0x40 != 0 {
			c.take(1, levelFramed)
		}
		if f&0x80 != 0 {
			c.take(8, levelProbable) // entity observed by this player
		}
		if g&0x08 != 0 {
			c.take(8, levelFramed)
		}
		if g&0x02 != 0 {
			c.take(8, levelDecoded) // pawn entity ref (H-220)
		}
		if g&0x04 != 0 {
			c.take(8, levelFramed)
		}
		if g&0x10 != 0 {
			c.take(4, levelFramed)
			c.take(8, levelProbable) // account id64
			c.take(1, levelFramed)
		}
	}
}

// ---- Small sections (H-314, probable) ------------------------------------------
func gSmall(h uint32, c *cur) {
	l := c.e - c.p
	switch h {
	case sec6F97: // [u32 n][n x 82][u32]
		n := int(c.u32())
		if l != 8+82*n {
			c.bad = true
		}
	case sec832D: // [u32 n][n x 57]
		n := int(c.u32())
		if l != 4+57*n {
			c.bad = true
		}
	case secF43A: // [u32 n][n x (0x163EF7B1, u32 0x13, id64)][u32 0]
		n := int(c.u32())
		if l != 8+16*n {
			c.bad = true
			return
		}
		for i := 0; i < n && !c.bad; i++ {
			if c.u32() != 0x163EF7B1 || c.u32() != 0x13 {
				c.bad = true
				return
			}
			c.u64()
		}
		if c.u32() != 0 {
			c.bad = true
		}
	case secC1C2: // 01 00 + 57 bytes
		if l != 59 || c.b[c.p] != 1 || c.b[c.p+1] != 0 {
			c.bad = true
		}
	case sec6742:
		if l != 0 {
			c.bad = true
		}
	case sec1C78:
		if l < 3 || l > 7 {
			c.bad = true
		}
	default:
		c.bad = true
	}
	if !c.bad {
		c.p = c.e
	}
}
