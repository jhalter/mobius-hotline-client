package pict

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

// builder writes PICT pictures for tests.
type builder struct {
	v2   bool
	body bytes.Buffer // from picSize on; version 2 alignment counts from here
}

// newPicture starts a picture with the given frame. A version 2 picture
// gets a standard header opcode.
func newPicture(v2 bool, frame image.Rectangle) *builder {
	b := &builder{v2: v2}
	b.u16(0) // picSize
	b.rect(frame)
	if v2 {
		b.u16(0x0011)
		b.u16(0x02FF)
		b.u16(opHeader)
		b.u16(0xFFFF) // version -1
		b.pad(22)
	} else {
		b.u8(0x11)
		b.u8(0x01)
	}
	return b
}

func (b *builder) u8(v byte)     { b.body.WriteByte(v) }
func (b *builder) u16(v uint16)  { b.body.Write(binary.BigEndian.AppendUint16(nil, v)) }
func (b *builder) u32(v uint32)  { b.body.Write(binary.BigEndian.AppendUint32(nil, v)) }
func (b *builder) raw(p ...byte) { b.body.Write(p) }
func (b *builder) pad(n int)     { b.body.Write(make([]byte, n)) }

func (b *builder) rect(r image.Rectangle) {
	for _, v := range []int{r.Min.Y, r.Min.X, r.Max.Y, r.Max.X} {
		b.u16(uint16(int16(v)))
	}
}

func (b *builder) op(op uint16) {
	if !b.v2 {
		b.u8(byte(op))
		return
	}
	if b.body.Len()%2 == 1 {
		b.u8(0)
	}
	b.u16(op)
}

// bytes ends the picture, with a PICT file's 512-byte header if asked.
func (b *builder) bytes(fileHeader bool) []byte {
	b.op(opEndPic)
	if !fileHeader {
		return b.body.Bytes()
	}
	return append(make([]byte, fileHeaderSize), b.body.Bytes()...)
}

// pixMap writes a pixel map's rowBytes and the fields after it.
func (b *builder) pixMap(rowBytes int, bounds image.Rectangle, packType, pixelSize, cmpCount uint16) {
	b.u16(uint16(rowBytes) | 0x8000)
	b.rect(bounds)
	b.u16(0) // pmVersion
	b.u16(packType)
	b.pad(4 + 4 + 4) // packSize, hRes, vRes
	b.u16(0)         // pixelType
	b.u16(pixelSize)
	b.u16(cmpCount)
	b.u16(8)         // cmpSize
	b.pad(4 + 4 + 4) // planeBytes, pmTable, pmReserved
}

// bitmap1 writes a 1-bit PackBitsRect of unpacked rows (rowBytes < 8),
// drawn from src to dst.
func (b *builder) bitmap1(bounds, src, dst image.Rectangle, rows ...byte) {
	b.op(opPackBitsRect)
	b.u16(1) // rowBytes
	b.rect(bounds)
	b.rect(src)
	b.rect(dst)
	b.u16(0) // srcCopy
	b.raw(rows...)
}

var (
	white = color.RGBA{0xff, 0xff, 0xff, 0xff}
	black = color.RGBA{0, 0, 0, 0xff}
	red   = color.RGBA{0xff, 0, 0, 0xff}
	blue  = color.RGBA{0, 0, 0xff, 0xff}
)

func decode(t *testing.T, data []byte) *image.RGBA {
	t.Helper()
	img, err := Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	return img.(*image.RGBA)
}

func expectPixels(t *testing.T, img *image.RGBA, want map[image.Point]color.RGBA) {
	t.Helper()
	for p, c := range want {
		if got := img.RGBAAt(p.X, p.Y); got != c {
			t.Errorf("pixel %v = %v, want %v", p, got, c)
		}
	}
}

func TestDecodeVersion1Bitmap(t *testing.T) {
	r := image.Rect(0, 0, 4, 2)
	b := newPicture(false, r)
	b.bitmap1(r, r, r, 0b10100000, 0b01010000)
	img := decode(t, b.bytes(false))
	if img.Bounds() != r {
		t.Fatalf("bounds = %v", img.Bounds())
	}
	expectPixels(t, img, map[image.Point]color.RGBA{
		{0, 0}: black, {1, 0}: white, {2, 0}: black, {3, 0}: white,
		{0, 1}: white, {1, 1}: black, {2, 1}: white, {3, 1}: black,
	})
}

func TestDecodeIndexedPixMapWithFileHeader(t *testing.T) {
	r := image.Rect(0, 0, 8, 2)
	b := newPicture(true, r)
	b.op(opPackBitsRect)
	b.pixMap(8, r, 0, 8, 1)
	// Color table: two entries, red at 0 and blue at 1.
	b.u32(0)
	b.u16(0)
	b.u16(1)
	b.u16(0)
	b.raw(0xff, 0xff, 0, 0, 0, 0)
	b.u16(1)
	b.raw(0, 0, 0, 0, 0xff, 0xff)
	b.rect(r)
	b.rect(r)
	b.u16(0)
	b.raw(2, 0xF9, 1)                   // row 0: index 1, eight times
	b.raw(9, 7, 0, 1, 0, 1, 0, 1, 0, 1) // row 1: eight literal indexes
	img := decode(t, b.bytes(true))
	expectPixels(t, img, map[image.Point]color.RGBA{
		{0, 0}: blue, {7, 0}: blue,
		{0, 1}: red, {1, 1}: blue, {6, 1}: red, {7, 1}: blue,
	})
}

func TestDecodeDirectPixMaps(t *testing.T) {
	r := image.Rect(0, 0, 2, 1)
	tests := []struct {
		name string
		row  func(b *builder)
		pack uint16
		size uint16
		cmp  uint16
		rb   int
	}{
		{"32-bit planes", func(b *builder) {
			b.raw(7, 5, 0xff, 0, 0, 0, 0, 0xff) // R R G G B B
		}, 0, 32, 3, 8},
		{"32-bit planes with alpha", func(b *builder) {
			b.raw(9, 7, 0, 0, 0xff, 0, 0, 0, 0, 0xff) // A A R R G G B B
		}, 4, 32, 4, 8},
		{"32-bit unpacked", func(b *builder) {
			b.raw(0, 0xff, 0, 0, 0, 0, 0, 0xff) // x R G B, x R G B
		}, 1, 32, 3, 8},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := newPicture(true, r)
			b.op(opDirectBitsRect)
			b.u32(0xFF) // baseAddr
			b.pixMap(tt.rb, r, tt.pack, tt.size, tt.cmp)
			b.rect(r)
			b.rect(r)
			b.u16(0)
			tt.row(b)
			expectPixels(t, decode(t, b.bytes(false)), map[image.Point]color.RGBA{{0, 0}: red, {1, 0}: blue})
		})
	}

	t.Run("16-bit words", func(t *testing.T) {
		r := image.Rect(0, 0, 4, 1)
		b := newPicture(true, r)
		b.op(opDirectBitsRect)
		b.u32(0xFF)
		b.pixMap(8, r, 0, 16, 3)
		b.rect(r)
		b.rect(r)
		b.u16(0)
		b.raw(3, 0xFD, 0x7C, 0x00) // red, four times
		expectPixels(t, decode(t, b.bytes(false)), map[image.Point]color.RGBA{{0, 0}: red, {3, 0}: red})
	})
}

func TestDecodeScalesFromSourceToDestination(t *testing.T) {
	frame := image.Rect(10, 20, 14, 24) // a frame away from the origin
	b := newPicture(true, frame)
	b.bitmap1(image.Rect(0, 0, 2, 2), image.Rect(0, 0, 2, 2), frame, 0b10000000, 0b01000000)
	img := decode(t, b.bytes(false))
	if img.Bounds() != image.Rect(0, 0, 4, 4) {
		t.Fatalf("bounds = %v, want the frame moved to the origin", img.Bounds())
	}
	expectPixels(t, img, map[image.Point]color.RGBA{
		{0, 0}: black, {1, 1}: black, {2, 0}: white, {3, 1}: white,
		{0, 2}: white, {2, 2}: black, {3, 3}: black,
	})
}

func TestDecodeExtendedVersion2UsesItsSourceRectangle(t *testing.T) {
	b := &builder{v2: true}
	b.u16(0)
	b.rect(image.Rect(0, 0, 2, 2)) // the frame at 72 dpi
	b.u16(0x0011)
	b.u16(0x02FF)
	b.u16(opHeader)
	b.u16(0xFFFE) // version -2
	b.pad(2 + 4 + 4)
	b.rect(image.Rect(0, 0, 4, 4)) // at 144 dpi
	b.pad(4)
	b.bitmap1(image.Rect(0, 0, 4, 1), image.Rect(0, 0, 4, 1), image.Rect(0, 3, 4, 4), 0b00010000)
	data := b.bytes(false)

	config, err := DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width != 4 || config.Height != 4 {
		t.Fatalf("DecodeConfig() = %+v, %v; want 4×4", config, err)
	}
	expectPixels(t, decode(t, data), map[image.Point]color.RGBA{{3, 3}: black, {2, 3}: white})
}

// quickTimeOpcode writes a QuickTime-compressed image of the given codec
// covering dst.
func (b *builder) quickTimeOpcode(codec string, dst image.Rectangle, img []byte) {
	var q builder
	q.u16(0) // version
	q.u32(0x10000)
	q.u32(0)
	q.u32(0) // matrix: identity
	q.u32(0)
	q.u32(0x10000)
	q.u32(0)
	q.u32(0)
	q.u32(0)
	q.u32(0x40000000)
	q.u32(0)    // matteSize
	q.pad(8)    // matteRect
	q.u16(0)    // mode
	q.rect(dst) // srcRect
	q.u32(0)    // accuracy
	q.u32(0)    // maskSize
	q.u32(imageDescriptionSize)
	q.raw([]byte(codec)...)
	q.pad(36)
	q.u32(uint32(len(img))) // dataSize
	q.pad(imageDescriptionSize - 48)
	q.raw(img...)

	b.op(opCompressedQuickTime)
	b.u32(uint32(q.body.Len()))
	b.raw(q.body.Bytes()...)
}

func TestQuickTimeImagesAndTheirFallback(t *testing.T) {
	r := image.Rect(0, 0, 8, 8)
	solid := image.NewRGBA(r)
	for i := range solid.Pix {
		solid.Pix[i] = []byte{0, 0xc0, 0, 0xff}[i%4]
	}
	var jpg bytes.Buffer
	if err := jpeg.Encode(&jpg, solid, &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	picture := func(codec string) []byte {
		b := newPicture(true, r)
		b.quickTimeOpcode(codec, r, jpg.Bytes())
		// QuickTime's bitmap for readers without QuickTime: all black.
		b.bitmap1(image.Rect(0, 0, 1, 1), image.Rect(0, 0, 1, 1), r, 0b10000000)
		return b.bytes(true)
	}

	got := decode(t, picture("jpeg")).RGBAAt(4, 4)
	if got.R > 0x10 || got.G < 0xb0 || got.B > 0x10 {
		t.Fatalf("JPEG pixel = %v, want green, not the fallback", got)
	}
	if got := decode(t, picture("rle ")).RGBAAt(4, 4); got != black {
		t.Fatalf("unsupported codec pixel = %v, want the fallback's black", got)
	}
}

func TestDecodeSkipsWhatItDoesNotDraw(t *testing.T) {
	r := image.Rect(0, 0, 1, 1)
	b := newPicture(true, r)
	b.op(opClip)
	b.u16(10)
	b.rect(r)
	b.op(opLongComment)
	b.u16(100)
	b.u16(3)
	b.raw(1, 2, 3)
	b.op(0x001A) // RGBFgCol
	b.pad(6)
	b.op(0x0028) // LongText
	b.pad(4)
	b.u8(5)
	b.raw([]byte("Hello")...)
	b.op(0x0030) // frameRect
	b.rect(r)
	b.op(0x0070) // framePoly
	b.u16(10)
	b.rect(r)
	b.op(opFillPixPat) // a dither pattern
	b.u16(2)
	b.pad(8 + 6)
	b.op(opPnPixPat) // a color pattern: 8×8, 1-bit, two colors
	b.u16(1)
	b.pad(8)
	b.pixMap(1, image.Rect(0, 0, 8, 8), 0, 1, 1)
	b.u32(0)
	b.u16(0)
	b.u16(1)
	b.pad(2 * 8)
	b.raw(1, 2, 3, 4, 5, 6, 7, 8)
	b.op(0x0029) // DHText
	b.u8(2)
	b.u8(2)
	b.raw('h', 'i')
	b.op(0x0060) // frameArc
	b.rect(r)
	b.pad(4)
	b.op(0x00A0) // ShortComment
	b.u16(1)
	b.op(0x0100) // reserved: two bytes
	b.pad(2)
	b.op(0x00D0) // reserved: a 32-bit length
	b.u32(3)
	b.pad(3)
	b.op(0x8201) // UncompressedQuickTime
	b.u32(2)
	b.pad(2)
	b.bitmap1(r, r, r, 0b10000000)
	expectPixels(t, decode(t, b.bytes(false)), map[image.Point]color.RGBA{{0, 0}: black})
}

func TestDecodeRefusesWhatItCannotDraw(t *testing.T) {
	r := image.Rect(0, 0, 4, 4)
	vector := newPicture(true, r)
	vector.op(0x0031) // paintRect
	vector.rect(r)
	if _, err := Decode(bytes.NewReader(vector.bytes(false))); !errors.Is(err, ErrNoImage) {
		t.Fatalf("vector picture error = %v, want ErrNoImage", err)
	}

	var formatErr FormatError
	if _, err := Decode(bytes.NewReader([]byte("not a picture at all"))); !errors.As(err, &formatErr) {
		t.Fatalf("garbage error = %v, want a FormatError", err)
	}

	whole := newPicture(true, r)
	whole.bitmap1(r, r, r, 0, 0, 0, 0)
	data := whole.bytes(false)
	for n := 14; n < len(data)-3; n++ {
		if _, err := Decode(bytes.NewReader(data[:n])); err == nil {
			t.Fatalf("a picture cut to %d bytes decoded", n)
		}
	}
}

func TestPICTIsARegisteredImageFormat(t *testing.T) {
	r := image.Rect(0, 0, 3, 2)
	for _, fileHeader := range []bool{false, true} {
		for _, v2 := range []bool{false, true} {
			b := newPicture(v2, r)
			b.bitmap1(r, r, r, 0, 0)
			data := b.bytes(fileHeader)
			config, format, err := image.DecodeConfig(bytes.NewReader(data))
			if err != nil || format != "pict" || config.Width != 3 || config.Height != 2 {
				t.Fatalf("v2=%v header=%v: image.DecodeConfig() = %+v, %q, %v", v2, fileHeader, config, format, err)
			}
			if _, format, err := image.Decode(bytes.NewReader(data)); err != nil || format != "pict" {
				t.Fatalf("v2=%v header=%v: image.Decode() = %q, %v", v2, fileHeader, format, err)
			}
		}
	}
}

func TestUnpackBits(t *testing.T) {
	tests := []struct {
		name       string
		data       []byte
		want, unit int
		out        []byte
	}{
		{"literal", []byte{2, 1, 2, 3}, 3, 1, []byte{1, 2, 3}},
		{"run", []byte{0xFE, 9}, 3, 1, []byte{9, 9, 9}},
		{"no-op header", []byte{0x80, 0, 7}, 1, 1, []byte{7}},
		{"words", []byte{0xFF, 1, 2, 0, 3, 4}, 6, 2, []byte{1, 2, 1, 2, 3, 4}},
		{"short output is padded", []byte{0, 5}, 3, 1, []byte{5, 0, 0}},
		{"long output is cut", []byte{0xF0, 1}, 2, 1, []byte{1, 1}},
		{"truncated run", []byte{0xFE}, 2, 1, []byte{0, 0}},
		{"truncated literal", []byte{5, 1}, 2, 1, []byte{1, 0}},
	}
	for _, tt := range tests {
		if got := unpackBits(tt.data, tt.want, tt.unit); !bytes.Equal(got, tt.out) {
			t.Errorf("%s: unpackBits() = %v, want %v", tt.name, got, tt.out)
		}
	}
}

func FuzzDecode(f *testing.F) {
	r := image.Rect(0, 0, 4, 2)
	for _, v2 := range []bool{false, true} {
		b := newPicture(v2, r)
		b.bitmap1(r, r, r, 0xA0, 0x50)
		f.Add(b.bytes(false))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		config, err := DecodeConfig(bytes.NewReader(data))
		if err != nil || config.Width*config.Height > 1<<20 {
			return
		}
		img, err := Decode(bytes.NewReader(data))
		if err == nil && (img.Bounds().Dx() != config.Width || img.Bounds().Dy() != config.Height) {
			t.Fatalf("Decode() size %v disagrees with DecodeConfig() %+v", img.Bounds(), config)
		}
	})
}
