package pict

import (
	"fmt"
	"image"
	"image/color"
)

// Pixel data packings (a pixel map's packType).
const (
	packDefault   = 0 // PackBits on bytes, or the pixel size's own default
	packNone      = 1 // unpacked
	packDropPad   = 2 // 32-bit pixels without their pad byte, unpacked
	packWords     = 3 // PackBits on 16-bit words
	packComponent = 4 // PackBits on each row's red, green and blue planes
)

// pixMap is the part of a QuickDraw bitmap or pixel map a picture records.
// A plain bitmap is a 1-bit pixel map with a black and white palette.
type pixMap struct {
	bounds    image.Rectangle
	packType  uint16
	pixelSize uint16
	cmpCount  uint16
}

// pixMapRest reads the pixel map fields after rowBytes.
func (d *decoder) pixMapRest() pixMap {
	r := d.r
	m := pixMap{bounds: r.rect()}
	r.skip(2) // pmVersion
	m.packType = r.u16()
	r.skip(4 + 4 + 4 + 2) // packSize, hRes, vRes, pixelType
	m.pixelSize = r.u16()
	m.cmpCount = r.u16()
	r.skip(2 + 4 + 4 + 4) // cmpSize, planeBytes, pmTable, pmReserved
	return m
}

// colorTable reads a color table into a 256-entry palette. Entries the table
// leaves out are black.
func (d *decoder) colorTable() []color.RGBA {
	r := d.r
	r.skip(4) // ctSeed
	device := r.u16()&0x8000 != 0
	count := int(r.u16()) + 1
	if count > 0x8000 {
		count = 0 // an empty table, written as -1
	}
	palette := make([]color.RGBA, 256)
	for i := range palette {
		palette[i] = color.RGBA{A: 0xff}
	}
	for i := 0; i < count && r.err == nil; i++ {
		index := int(r.u16())
		red, green, blue := r.u16(), r.u16(), r.u16()
		if device {
			// A device's table is in index order; the value field is not
			// meaningful.
			index = i
		}
		if index < len(palette) {
			palette[index] = color.RGBA{uint8(red >> 8), uint8(green >> 8), uint8(blue >> 8), 0xff}
		}
	}
	return palette
}

// bits draws a bitmap or pixel map opcode.
func (d *decoder) bits(op uint16) error {
	r := d.r
	direct := op == opDirectBitsRect || op == opDirectBitsRgn
	if direct {
		r.skip(4) // baseAddr
	}
	raw := r.u16()
	rowBytes := int(raw & 0x3FFF)
	m := pixMap{pixelSize: 1, cmpCount: 1}
	isPixMap := raw&0x8000 != 0
	if isPixMap {
		m = d.pixMapRest()
	} else {
		m.bounds = r.rect()
	}
	if r.err != nil {
		return r.err
	}

	var palette []color.RGBA
	switch {
	case direct:
		if !isPixMap || (m.pixelSize != 16 && m.pixelSize != 32) {
			return UnsupportedError(fmt.Sprintf("direct pixel map of %d bits", m.pixelSize))
		}
	case isPixMap:
		switch m.pixelSize {
		case 1, 2, 4, 8:
		default:
			return UnsupportedError(fmt.Sprintf("indexed pixel map of %d bits", m.pixelSize))
		}
		palette = d.colorTable()
	default:
		palette = []color.RGBA{{0xff, 0xff, 0xff, 0xff}, {0, 0, 0, 0xff}}
	}

	src, dst := r.rect(), r.rect()
	r.skip(2) // transfer mode
	if op&1 == 1 {
		d.skipSized() // mask region
	}
	packed := op != opBitsRect && op != opBitsRgn
	rows, packType := d.pixelRows(rowBytes, m, packed, direct)
	if r.err != nil {
		return r.err
	}
	if d.skipNextBits {
		d.skipNextBits = false
		return nil
	}

	width := m.bounds.Dx()
	d.drawScaled(dst, src, func(x, y int) (color.RGBA, bool) {
		x, y = x-m.bounds.Min.X, y-m.bounds.Min.Y
		if x < 0 || x >= width || y < 0 || y >= len(rows) {
			return color.RGBA{}, false
		}
		return pixel(rows[y], x, width, m, packType, palette)
	})
	return nil
}

// pixelRows reads the rows of a bitmap or pixel map, unpacked, and returns
// them with the packing their layout follows.
func (d *decoder) pixelRows(rowBytes int, m pixMap, packed, direct bool) ([][]byte, uint16) {
	r := d.r
	height, width := m.bounds.Dy(), m.bounds.Dx()
	if height <= 0 || width <= 0 || rowBytes == 0 {
		return nil, packNone
	}

	packType := m.packType
	switch {
	case !packed, rowBytes < 8:
		packType = packNone // short rows are never packed
	case !direct:
		packType = packDefault
	case m.pixelSize == 16:
		if packType != packNone {
			packType = packWords
		}
	case packType == packDefault:
		packType = packComponent
	}

	var rows [][]byte
	for y := 0; y < height && r.err == nil; y++ {
		var row []byte
		switch packType {
		case packNone:
			row = r.bytes(int64(rowBytes))
		case packDropPad:
			row = r.bytes(int64(width) * 3)
		default:
			var n int
			if rowBytes > 250 {
				n = int(r.u16())
			} else {
				n = int(r.u8())
			}
			data := r.bytes(int64(n))
			switch packType {
			case packWords:
				row = unpackBits(data, rowBytes, 2)
			case packComponent:
				row = unpackBits(data, int(m.cmpCount)*width, 1)
			default:
				row = unpackBits(data, rowBytes, 1)
			}
		}
		rows = append(rows, row)
	}
	return rows, packType
}

// unpackBits expands PackBits data into want bytes, in units of unit bytes
// (1, or 2 for 16-bit pixels). Output the data leaves short is zero; output
// past want is dropped.
func unpackBits(data []byte, want, unit int) []byte {
	out := make([]byte, 0, want)
	for i := 0; i < len(data) && len(out) < want; {
		header := int8(data[i])
		i++
		switch {
		case header >= 0: // the next header+1 units, literally
			n := min((int(header)+1)*unit, len(data)-i)
			out = append(out, data[i:i+n]...)
			i += n
		case header != -128: // the next unit, 1-header times
			if i+unit > len(data) {
				i = len(data)
				break
			}
			for range 1 - int(header) {
				out = append(out, data[i:i+unit]...)
			}
			i += unit
		}
	}
	if len(out) > want {
		out = out[:want]
	}
	for len(out) < want {
		out = append(out, 0)
	}
	return out
}

// pixel returns the color of pixel x of a row.
func pixel(row []byte, x, width int, m pixMap, packType uint16, palette []color.RGBA) (color.RGBA, bool) {
	switch size := int(m.pixelSize); size {
	case 1, 2, 4, 8:
		bit := x * size
		if bit/8 >= len(row) {
			return color.RGBA{}, false
		}
		index := int(row[bit/8]>>(8-size-bit%8)) & (1<<size - 1)
		if index >= len(palette) {
			return color.RGBA{A: 0xff}, true
		}
		return palette[index], true
	case 16:
		if 2*x+1 >= len(row) {
			return color.RGBA{}, false
		}
		v := uint16(row[2*x])<<8 | uint16(row[2*x+1])
		five := func(c uint16) uint8 { c &= 0x1F; return uint8(c<<3 | c>>2) }
		return color.RGBA{five(v >> 10), five(v >> 5), five(v), 0xff}, true
	case 32:
		switch packType {
		case packComponent:
			// Each row holds its planes one after another: alpha first when
			// there are four, then red, green and blue.
			plane := 0
			if m.cmpCount >= 4 {
				plane = 1
			}
			at := func(p int) int { return (plane+p)*width + x }
			if at(2) >= len(row) {
				return color.RGBA{}, false
			}
			return color.RGBA{row[at(0)], row[at(1)], row[at(2)], 0xff}, true
		case packDropPad:
			if 3*x+2 >= len(row) {
				return color.RGBA{}, false
			}
			return color.RGBA{row[3*x], row[3*x+1], row[3*x+2], 0xff}, true
		default: // unpacked: a pad byte, then red, green and blue
			if 4*x+3 >= len(row) {
				return color.RGBA{}, false
			}
			return color.RGBA{row[4*x+1], row[4*x+2], row[4*x+3], 0xff}, true
		}
	}
	return color.RGBA{}, false
}

// drawScaled draws onto dst, in picture coordinates, the part src of a
// source whose pixels at gives, scaling it to fit as QuickDraw's CopyBits
// does (nearest neighbor). at reports false for pixels it does not have.
func (d *decoder) drawScaled(dst, src image.Rectangle, at func(x, y int) (color.RGBA, bool)) {
	if dst.Empty() || src.Empty() {
		return
	}
	area := dst.Sub(d.frame.Min).Intersect(d.canvas.Bounds())
	for y := area.Min.Y; y < area.Max.Y; y++ {
		sy := src.Min.Y + (y+d.frame.Min.Y-dst.Min.Y)*src.Dy()/dst.Dy()
		for x := area.Min.X; x < area.Max.X; x++ {
			sx := src.Min.X + (x+d.frame.Min.X-dst.Min.X)*src.Dx()/dst.Dx()
			if c, ok := at(sx, sy); ok {
				d.canvas.SetRGBA(x, y, c)
			}
		}
	}
	d.drew = true
}
