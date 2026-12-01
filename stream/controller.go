package stream

// ControllerElem is one element of a ControllerChannel payload (H-326,
// validated 99.979 % of the bytes on 24 rounds):
//
//	[id64 account][u8 f][u8 g]
//	+ [u8 h]                      if f&0x20
//	+ 2 bytes                     if f&0x18 (bits 0x10 and 0x08 always together)
//	+ 1 byte                      if f&0x40
//	+ ref8 observed entity        if f&0x80
//	+ 2 x f32                     if g&0x08
//	+ ref8 player entity (pawn)   if g&0x02
//	+ 8 bytes                     if g&0x04
//	+ 13 bytes [u32][id64][u8]    if g&0x10
type ControllerElem struct {
	Tick      int // -1 for the prelude block
	AccountID uint64
	F, G      byte
	Observed  uint64 // f&0x80
	Pawn      uint64 // g&0x02: entity ref of the player's pawn (EntityChannel record ref)
}

// HasPawn reports whether the element carries the pawn reference (g&0x02).
func (e *ControllerElem) HasPawn() bool { return e.G&0x02 != 0 }

// parseController reads one payload [u8 n] n x element; exact or rejected.
func parseController(b []byte, p, e, tick int, out []ControllerElem) ([]ControllerElem, bool) {
	n0 := len(out)
	c := &cursor{b: b, p: p, e: e}
	n := c.u8()
	for i := 0; i < n && !c.bad; i++ {
		el := ControllerElem{Tick: tick}
		el.AccountID = c.u64()
		el.F = byte(c.u8())
		el.G = byte(c.u8())
		if el.F&0x20 != 0 {
			c.u8()
		}
		if el.F&0x18 != 0 {
			c.bytes(2)
		}
		if el.F&0x40 != 0 {
			c.u8()
		}
		if el.F&0x80 != 0 {
			el.Observed = c.u64()
		}
		if el.G&0x08 != 0 {
			c.bytes(8)
		}
		if el.G&0x02 != 0 {
			el.Pawn = c.u64()
		}
		if el.G&0x04 != 0 {
			c.bytes(8)
		}
		if el.G&0x10 != 0 {
			c.bytes(13)
		}
		if !c.bad {
			out = append(out, el)
		}
	}
	if c.bad || c.p != e {
		return out[:n0], false
	}
	return out, true
}

// ControllerElems returns the ControllerChannel elements of the prelude block
// (Tick = -1) and of every section entry that reads exactly.
func ControllerElems(b []byte, f *File) []ControllerElem {
	sc := f.Section(ControllerChannel)
	if sc == nil {
		return nil
	}
	var out []ControllerElem
	for _, bl := range f.Blocks {
		if bl.Len == 0 {
			continue
		}
		out, _ = parseController(b, bl.Off, bl.Off+bl.Len, preludeTick, out)
	}
	for _, en := range sc.Entries {
		if en.Len == 0 {
			continue
		}
		out, _ = parseController(b, en.Off, en.Off+en.Len, en.Tick, out)
	}
	return out
}
