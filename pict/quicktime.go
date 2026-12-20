package pict

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
)

// QuickTime's compressed picture data (opcode 0x8200) begins with this
// fixed part: version, transformation matrix, matte size and rectangle,
// transfer mode, source rectangle, accuracy and mask size.
const quickTimeHeaderSize = 68

// imageDescriptionSize is the smallest QuickTime image description.
const imageDescriptionSize = 86

// quickTime draws a QuickTime-compressed image. One that can't be drawn,
// because of its codec or its transformation, is skipped, and the bitmap
// QuickTime writes after it for readers without QuickTime is drawn instead.
func (d *decoder) quickTime() error {
	size := d.r.u32()
	data := d.r.bytes(int64(size))
	if d.r.err != nil {
		return d.r.err
	}
	img, dst, err := decodeQuickTime(data)
	if err != nil {
		return nil
	}
	b := img.Bounds()
	d.drawScaled(dst, image.Rect(0, 0, b.Dx(), b.Dy()), func(x, y int) (color.RGBA, bool) {
		return color.RGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.RGBA), true
	})
	d.skipNextBits = true
	return nil
}

// decodeQuickTime decodes the image in QuickTime compressed picture data and
// returns it with the rectangle it is drawn into.
func decodeQuickTime(data []byte) (image.Image, image.Rectangle, error) {
	if len(data) < quickTimeHeaderSize {
		return nil, image.Rectangle{}, FormatError("short QuickTime header")
	}
	u32 := func(at int) uint32 { return binary.BigEndian.Uint32(data[at:]) }
	fixed := func(at int) float64 { return float64(int32(u32(at))) / 65536 }

	// The matrix maps the source rectangle into the picture. Only scaling
	// and moving are supported.
	const matrix = 2
	a, b, c, dd := fixed(matrix), fixed(matrix+4), fixed(matrix+12), fixed(matrix+16)
	tx, ty := fixed(matrix+24), fixed(matrix+28)
	if b != 0 || c != 0 {
		return nil, image.Rectangle{}, UnsupportedError("rotated QuickTime image")
	}
	src := rectAt(data[52:60])
	dst := image.Rect(
		round(a*float64(src.Min.X)+tx), round(dd*float64(src.Min.Y)+ty),
		round(a*float64(src.Max.X)+tx), round(dd*float64(src.Max.Y)+ty),
	).Canon()

	at := quickTimeHeaderSize
	if matteSize := int(u32(38)); matteSize > 0 {
		// A matte image description, then its data.
		if matteSize < imageDescriptionSize || at+matteSize > len(data) {
			return nil, image.Rectangle{}, FormatError("bad QuickTime matte")
		}
		at += matteSize + int(u32(at+44))
	}
	at += int(u32(64)) // mask region
	if at < 0 || at+imageDescriptionSize > len(data) {
		return nil, image.Rectangle{}, FormatError("short QuickTime image description")
	}

	descSize := int(u32(at))
	codec := string(data[at+4 : at+8])
	dataSize := int(u32(at + 44))
	if descSize < imageDescriptionSize || at+descSize > len(data) {
		return nil, image.Rectangle{}, FormatError("bad QuickTime image description")
	}
	body := data[at+descSize:]
	if dataSize > 0 && dataSize <= len(body) {
		body = body[:dataSize]
	}

	var decodeConfig func(*bytes.Reader) (image.Config, error)
	var decode func(*bytes.Reader) (image.Image, error)
	switch codec {
	case "jpeg":
		decodeConfig = func(r *bytes.Reader) (image.Config, error) { return jpeg.DecodeConfig(r) }
		decode = func(r *bytes.Reader) (image.Image, error) { return jpeg.Decode(r) }
	case "png ":
		decodeConfig = func(r *bytes.Reader) (image.Config, error) { return png.DecodeConfig(r) }
		decode = func(r *bytes.Reader) (image.Image, error) { return png.Decode(r) }
	default:
		return nil, image.Rectangle{}, UnsupportedError(fmt.Sprintf("QuickTime codec %q", codec))
	}
	config, err := decodeConfig(bytes.NewReader(body))
	if err != nil {
		return nil, image.Rectangle{}, err
	}
	if int64(config.Width)*int64(config.Height) > maxPixels {
		return nil, image.Rectangle{}, UnsupportedError("QuickTime image larger than 2^28 pixels")
	}
	img, err := decode(bytes.NewReader(body))
	if err != nil {
		return nil, image.Rectangle{}, err
	}
	if dst.Empty() {
		// No source rectangle: draw the image at its own size.
		dst = image.Rect(round(tx), round(ty), round(tx)+config.Width, round(ty)+config.Height)
	}
	return img, dst, nil
}

func round(f float64) int { return int(math.Round(f)) }
