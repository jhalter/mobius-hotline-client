package pict

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"io"
	"strings"
)

// A FormatError reports that the input is not a valid PICT picture.
type FormatError string

func (e FormatError) Error() string { return "pict: invalid format: " + string(e) }

// An UnsupportedError reports that the picture uses a feature this package
// does not decode.
type UnsupportedError string

func (e UnsupportedError) Error() string { return "pict: unsupported feature: " + string(e) }

// ErrNoImage reports a picture that holds nothing this package draws: no
// bitmap, and no QuickTime image in a supported codec. Such pictures are
// usually vector drawings.
var ErrNoImage = errors.New("pict: the picture has no bitmap or supported QuickTime image")

const (
	// fileHeaderSize is the application-defined header PICT files begin
	// with; it is not part of the picture.
	fileHeaderSize = 512
	// maxPixels bounds the picture Decode draws into.
	maxPixels = 1 << 28
)

func init() {
	pad := func(n int) string { return strings.Repeat("?", n) }
	for _, magic := range []string{
		pad(10) + "\x00\x11\x02\xff",                // version 2, bare picture
		pad(10) + "\x11\x01",                        // version 1, bare picture
		pad(fileHeaderSize+10) + "\x00\x11\x02\xff", // version 2, PICT file
		pad(fileHeaderSize+10) + "\x11\x01",         // version 1, PICT file
	} {
		image.RegisterFormat("pict", magic, Decode, DecodeConfig)
	}
}

// DecodeConfig returns the size of a PICT picture without decoding it.
func DecodeConfig(r io.Reader) (image.Config, error) {
	d, err := newDecoder(r)
	if err != nil {
		return image.Config{}, err
	}
	return image.Config{ColorModel: color.RGBAModel, Width: d.frame.Dx(), Height: d.frame.Dy()}, nil
}

// Decode reads a PICT picture and returns it as an image. The picture is
// drawn onto a white canvas the size of its frame, with its origin at
// (0, 0).
func Decode(r io.Reader) (image.Image, error) {
	d, err := newDecoder(r)
	if err != nil {
		return nil, err
	}
	if int64(d.frame.Dx())*int64(d.frame.Dy()) > maxPixels {
		return nil, UnsupportedError("picture larger than 2^28 pixels")
	}
	d.canvas = image.NewRGBA(image.Rect(0, 0, d.frame.Dx(), d.frame.Dy()))
	for i := range d.canvas.Pix {
		d.canvas.Pix[i] = 0xff // QuickDraw's white background
	}

	for {
		op, err := d.opcode()
		if err != nil {
			// Some writers end a picture without OpEndPic.
			if errors.Is(err, io.ErrUnexpectedEOF) && d.drew {
				break
			}
			return nil, err
		}
		if op == opEndPic {
			break
		}
		if err := d.do(op); err != nil {
			return nil, err
		}
	}
	if !d.drew {
		return nil, ErrNoImage
	}
	return d.canvas, nil
}

// decoder holds the state of one picture being decoded.
type decoder struct {
	r      *reader
	v2     bool            // version 2: two-byte opcodes, word aligned
	frame  image.Rectangle // the coordinates the opcodes draw in
	canvas *image.RGBA
	drew   bool
	// skipNextBits is set once a QuickTime image is drawn: the bitmap that
	// follows it is the fallback for readers without QuickTime.
	skipNextBits bool
}

// newDecoder reads a picture's header: the optional file header, the
// picture size and frame, the version, and a version 2 header opcode.
func newDecoder(in io.Reader) (*decoder, error) {
	br := bufio.NewReaderSize(in, 1024)
	peek, _ := br.Peek(fileHeaderSize + 14)
	switch {
	case hasVersion(peek, 10):
	case hasVersion(peek, fileHeaderSize+10):
		if _, err := br.Discard(fileHeaderSize); err != nil {
			return nil, FormatError("short file header")
		}
	default:
		return nil, FormatError("no PICT version opcode")
	}

	d := &decoder{r: &reader{r: br}}
	r := d.r
	r.u16() // picSize: only the low 16 bits of the real size, so unused
	d.frame = r.rect()
	if r.u8() == 0x11 { // version 1: opcode 0x11, version 0x01
		r.u8()
	} else { // version 2: opcode 0x0011, version 0x02FF
		d.v2 = true
		r.skip(3)
	}

	if d.v2 {
		if next, _ := br.Peek(2); len(next) == 2 && binary.BigEndian.Uint16(next) == opHeader {
			r.u16()
			if version := int16(r.u16()); version == -2 {
				// Extended version 2: the picture's native resolution and
				// the frame at that resolution, which the opcodes use.
				r.skip(2 + 4 + 4) // reserved, hRes, vRes
				if src := r.rect(); !src.Empty() {
					d.frame = src
				}
				r.skip(4)
			} else {
				r.skip(22)
			}
		}
	}
	if r.err != nil {
		return nil, r.err
	}
	if d.frame.Empty() {
		return nil, FormatError("empty picture frame")
	}
	return d, nil
}

// hasVersion reports whether a picture's version opcode is at offset at of b.
func hasVersion(b []byte, at int) bool {
	if len(b) >= at+4 && string(b[at:at+4]) == "\x00\x11\x02\xff" {
		return true
	}
	return len(b) >= at+2 && string(b[at:at+2]) == "\x11\x01"
}

// opcode reads the next opcode: two bytes at an even offset in version 2,
// one byte in version 1.
func (d *decoder) opcode() (uint16, error) {
	var op uint16
	if d.v2 {
		if d.r.off%2 == 1 {
			d.r.skip(1)
		}
		op = d.r.u16()
	} else {
		op = uint16(d.r.u8())
	}
	return op, d.r.err
}

// reader reads big-endian values and counts the bytes read, which version 2
// alignment depends on. Its first error sticks: later reads return zeros.
type reader struct {
	r   *bufio.Reader
	off int64
	err error
	buf [8]byte
}

func (r *reader) fail(err error) {
	if r.err != nil {
		return
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		err = io.ErrUnexpectedEOF
	}
	r.err = err
}

func (r *reader) small(n int) []byte {
	b := r.buf[:n]
	if r.err != nil {
		clear(b)
		return b
	}
	if _, err := io.ReadFull(r.r, b); err != nil {
		r.fail(err)
		clear(b)
	}
	r.off += int64(n)
	return b
}

func (r *reader) u8() byte    { return r.small(1)[0] }
func (r *reader) u16() uint16 { return binary.BigEndian.Uint16(r.small(2)) }
func (r *reader) u32() uint32 { return binary.BigEndian.Uint32(r.small(4)) }

// rect reads a QuickDraw rectangle.
func (r *reader) rect() image.Rectangle { return rectAt(r.small(8)) }

// rectAt decodes a QuickDraw rectangle: top, left, bottom and right. A
// rectangle whose sides are swapped is kept as it is, and so is empty.
func rectAt(b []byte) image.Rectangle {
	v := func(at int) int { return int(int16(binary.BigEndian.Uint16(b[at:]))) }
	return image.Rectangle{Min: image.Pt(v(2), v(0)), Max: image.Pt(v(6), v(4))}
}

// bytes reads n bytes. The buffer grows as the data arrives, so a length
// read from a damaged picture cannot allocate more than the input holds.
func (r *reader) bytes(n int64) []byte {
	if r.err != nil || n <= 0 {
		return nil
	}
	var buf bytes.Buffer
	got, err := io.CopyN(&buf, r.r, n)
	r.off += got
	if err != nil {
		r.fail(err)
		return nil
	}
	return buf.Bytes()
}

func (r *reader) skip(n int64) {
	if r.err != nil || n <= 0 {
		return
	}
	got, err := io.CopyN(io.Discard, r.r, n)
	r.off += got
	if err != nil {
		r.fail(err)
	}
}
