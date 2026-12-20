package pict

import "fmt"

// Opcodes this package acts on. The rest are read past by their size; see
// skip.
const (
	opClip                = 0x0001
	opVersion             = 0x0011
	opBkPixPat            = 0x0012
	opPnPixPat            = 0x0013
	opFillPixPat          = 0x0014
	opBitsRect            = 0x0090
	opBitsRgn             = 0x0091
	opPackBitsRect        = 0x0098
	opPackBitsRgn         = 0x0099
	opDirectBitsRect      = 0x009A
	opDirectBitsRgn       = 0x009B
	opLongComment         = 0x00A1
	opEndPic              = 0x00FF
	opHeader              = 0x0C00
	opCompressedQuickTime = 0x8200
)

// do carries out one opcode.
func (d *decoder) do(op uint16) error {
	switch op {
	case opBitsRect, opBitsRgn, opPackBitsRect, opPackBitsRgn, opDirectBitsRect, opDirectBitsRgn:
		return d.bits(op)
	case opCompressedQuickTime:
		return d.quickTime()
	case opBkPixPat, opPnPixPat, opFillPixPat:
		d.pixPat()
		return d.r.err
	}
	return d.skip(op)
}

// skip reads past an opcode this package does not draw, by the size Inside
// Macintosh gives for it. Opcodes Apple reserved have their size given too,
// so that readers can skip ones defined later.
func (d *decoder) skip(op uint16) error {
	r := d.r
	in := func(lo, hi uint16) bool { return op >= lo && op <= hi }
	switch {
	case op == 0x0000, in(0x0017, 0x0019), op == 0x001C, op == 0x001E,
		in(0x0038, 0x003F), in(0x0048, 0x004F), in(0x0058, 0x005F),
		in(0x0078, 0x007F), in(0x0088, 0x008F), in(0x00B0, 0x00CF),
		in(0x8000, 0x80FF):
		// No data.
	case op == opClip, in(0x0080, 0x0087), in(0x0070, 0x0077):
		// A region or polygon, whose size counts its own size word.
		d.skipSized()
	case op == 0x0004: // TxFace
		r.skip(1)
	case op == 0x0003, op == 0x0005, op == 0x0008, op == 0x000D,
		op == 0x0015, op == 0x0016, op == 0x0023, op == 0x00A0:
		r.skip(2)
	case op == 0x0006, op == 0x0007, op == 0x000B, op == 0x000C,
		op == 0x000E, op == 0x000F, op == 0x0021, in(0x0068, 0x006F):
		r.skip(4)
	case op == 0x001A, op == 0x001B, op == 0x001D, op == 0x001F, op == 0x0022:
		r.skip(6)
	case op == 0x0002, op == 0x0009, op == 0x000A, op == 0x0010, op == 0x0020,
		in(0x0030, 0x0037), in(0x0040, 0x0047), in(0x0050, 0x0057):
		r.skip(8)
	case in(0x0060, 0x0067):
		r.skip(12)
	case op == opVersion:
		if d.v2 {
			r.skip(2)
		} else {
			r.skip(1)
		}
	case op == 0x0028: // LongText: point, then text
		r.skip(4)
		r.skip(int64(r.u8()))
	case op == 0x0029, op == 0x002A: // DHText, DVText
		r.skip(1)
		r.skip(int64(r.u8()))
	case op == 0x002B: // DHDVText
		r.skip(2)
		r.skip(int64(r.u8()))
	case in(0x0024, 0x0027), in(0x002C, 0x002F), in(0x0092, 0x0097),
		in(0x009C, 0x009F), in(0x00A2, 0x00AF):
		r.skip(int64(r.u16()))
	case op == opLongComment:
		r.skip(2) // kind
		r.skip(int64(r.u16()))
	case in(0x00D0, 0x00FE), op >= 0x8100:
		r.skip(int64(r.u32()))
	case in(0x0100, 0x7FFF):
		r.skip(int64(op>>8) * 2)
	default:
		return UnsupportedError(fmt.Sprintf("opcode %#04x", op))
	}
	return r.err
}

// skipSized reads past a region or polygon: a size that counts its own two
// bytes, a bounding rectangle, and the rest.
func (d *decoder) skipSized() {
	size := d.r.u16()
	if size < 10 && d.r.err == nil {
		d.r.err = FormatError(fmt.Sprintf("region or polygon of %d bytes", size))
		return
	}
	d.r.skip(int64(size) - 2)
}

// pixPat reads past a pixel pattern: an old-style pattern, then for a color
// pattern its pixel map, color table and pixels, or for a dither pattern its
// color.
func (d *decoder) pixPat() {
	r := d.r
	patType := r.u16()
	r.skip(8)
	switch patType {
	case 1:
		raw := r.u16()
		m := d.pixMapRest()
		if m.pixelSize > 8 {
			r.err = UnsupportedError(fmt.Sprintf("%d-bit pattern", m.pixelSize))
			return
		}
		d.colorTable()
		d.pixelRows(int(raw&0x3FFF), m, true, false)
	case 2:
		r.skip(6)
	}
}
