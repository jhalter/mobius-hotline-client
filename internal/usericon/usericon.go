// Package usericon holds the user icons of the original Hotline client and
// draws them at the sizes a terminal needs.
//
// Hotline sends a user's icon as a number: the ID of a 'cicn' (color icon)
// resource built into the client. The icons here are the ones in Hotline
// Connect Client 1.9.1 for the Mac, under the same IDs.
package usericon

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strconv"
	"strings"
	"sync"
)

// DefaultID is the icon the original client gave new users.
const DefaultID = 414

// The icons sit in one picture, in the order of the index, each in the
// top-left corner of a cell.
const (
	sheetCell    = 32
	sheetColumns = 26
)

//go:embed icons.png
var sheetPNG []byte

// indexTSV has a line for each icon: its ID, width, height and name.
//
//go:embed icons.tsv
var indexTSV string

// Icon is one of the original client's icons.
type Icon struct {
	ID   int
	Name string // the resource's name; many have none
	img  *image.NRGBA
}

// Label is the icon's name, or its number if it has none.
func (i Icon) Label() string {
	if i.Name == "" {
		return fmt.Sprintf("Icon %d", i.ID)
	}
	return i.Name
}

// Wide reports whether the icon is much wider than it is tall, as the 32×16
// ones are, and so needs twice the usual width.
func (i Icon) Wide() bool {
	size := i.img.Rect.Size()
	return size.X*10 > size.Y*14
}

// Matches reports whether the icon fits a search: part of its name, in any
// case, or the start of its number.
func (i Icon) Matches(query string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	return strings.Contains(strings.ToLower(i.Name), query) || strings.HasPrefix(strconv.Itoa(i.ID), query)
}

var load = sync.OnceValue(func() []Icon {
	icons, err := parse(sheetPNG, indexTSV)
	if err != nil {
		panic("usericon: " + err.Error()) // the embedded files are broken
	}
	return icons
})

var byID = sync.OnceValue(func() map[int]Icon {
	m := make(map[int]Icon)
	for _, icon := range load() {
		m[icon.ID] = icon
	}
	return m
})

// All returns every icon, ordered by ID. The caller must not change it.
func All() []Icon { return load() }

// Lookup returns the icon with the given ID.
func Lookup(id int) (Icon, bool) {
	icon, ok := byID()[id]
	return icon, ok
}

// parse cuts the icons listed in index out of the sheet.
func parse(sheetData []byte, index string) ([]Icon, error) {
	sheet, err := png.Decode(bytes.NewReader(sheetData))
	if err != nil {
		return nil, err
	}
	var icons []Icon
	for n, line := range strings.Split(strings.TrimSuffix(index, "\n"), "\n") {
		fields := strings.SplitN(line, "\t", 4)
		if len(fields) != 4 {
			return nil, fmt.Errorf("index line %d: %q", n+1, line)
		}
		var numbers [3]int
		for i := range numbers {
			if numbers[i], err = strconv.Atoi(fields[i]); err != nil {
				return nil, fmt.Errorf("index line %d: %w", n+1, err)
			}
		}
		at := image.Pt(n%sheetColumns*sheetCell, n/sheetColumns*sheetCell)
		img := image.NewNRGBA(image.Rect(0, 0, numbers[1], numbers[2]))
		if !img.Rect.Add(at).In(sheet.Bounds()) {
			return nil, fmt.Errorf("index line %d: icon is outside the sheet", n+1)
		}
		draw.Draw(img, img.Rect, sheet, at, draw.Src)
		icons = append(icons, Icon{ID: numbers[0], Name: fields[3], img: img})
	}
	return icons, nil
}

// Style is how Draw draws an icon.
type Style struct {
	// Background is the color the icon will be shown on. An icon that would
	// hardly show on it, such as a black one on a dark theme, gets a plate
	// in a contrasting shade behind it. The original client's lists were
	// white, and its icons were drawn for that.
	Background color.Color
	// Opacity runs from 0, invisible, to 1.
	Opacity float64
}

// Draw returns a picture of the given size in pixels with the icon centered
// in it, as large as fits.
func (i Icon) Draw(size image.Point, style Style) *image.NRGBA {
	dst := image.NewNRGBA(image.Rectangle{Max: size})
	src := i.img
	w, h := scaledSize(src.Rect.Size(), size)
	if w <= 0 || h <= 0 {
		return dst
	}
	at := image.Rect(0, 0, w, h).Add(image.Pt((size.X-w)/2, (size.Y-h)/2))

	if style.Background != nil && !i.showsOn(style.Background) {
		drawPlate(dst, plateColor(style.Background))
	}
	scaled := resample(src, w, h)
	draw.Draw(dst, at, scaled, image.Point{}, draw.Over)
	for p := 3; p < len(dst.Pix); p += 4 {
		dst.Pix[p] = uint8(math.Round(float64(dst.Pix[p]) * min(max(style.Opacity, 0), 1)))
	}
	return dst
}

// minWholeScale is how much of the largest size that fits a whole multiple
// of the icon's size must reach to be used instead.
const minWholeScale = 0.6

// scaledSize returns the size to draw a picture at to fit it in box. Pixel
// art is only sharp at whole multiples of its size, so it settles for one of
// those unless the picture would come out much too small.
func scaledSize(picture, box image.Point) (w, h int) {
	scale := min(float64(box.X)/float64(picture.X), float64(box.Y)/float64(picture.Y))
	if whole := math.Floor(scale); whole >= scale*minWholeScale {
		scale = whole
	}
	return int(math.Round(float64(picture.X) * scale)), int(math.Round(float64(picture.Y) * scale))
}

// resample scales src to w×h, each pixel the average of the area of src it
// covers. At whole multiples that leaves src's pixels sharp, and at other
// sizes it blends only the ones on an edge.
func resample(src *image.NRGBA, w, h int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	stepX, stepY := float64(src.Rect.Dx())/float64(w), float64(src.Rect.Dy())/float64(h)
	for y := range h {
		for x := range w {
			var r, g, b, a, area float64
			eachCovered(float64(y)*stepY, float64(y+1)*stepY, src.Rect.Dy(), func(sy int, wy float64) {
				eachCovered(float64(x)*stepX, float64(x+1)*stepX, src.Rect.Dx(), func(sx int, wx float64) {
					c, weight := src.NRGBAAt(sx, sy), wx*wy
					alpha := weight * float64(c.A)
					r, g, b = r+alpha*float64(c.R), g+alpha*float64(c.G), b+alpha*float64(c.B)
					a, area = a+alpha, area+weight
				})
			})
			if a > 0 {
				dst.SetNRGBA(x, y, color.NRGBA{
					R: uint8(math.Round(r / a)),
					G: uint8(math.Round(g / a)),
					B: uint8(math.Round(b / a)),
					A: uint8(math.Round(a / area)),
				})
			}
		}
	}
	return dst
}

// eachCovered calls f with each whole pixel the span from lo to hi touches,
// out of n, and how much of it the span covers.
func eachCovered(lo, hi float64, n int, f func(pixel int, weight float64)) {
	const rounding = 1e-9 // ignores slivers that come from rounding
	for p := int(lo); p < n && float64(p) < hi-rounding; p++ {
		if weight := min(hi, float64(p+1)) - max(lo, float64(p)); weight > rounding {
			f(p, weight)
		}
	}
}

// showsOn reports whether enough of the icon stands out from background to
// make it out.
func (i Icon) showsOn(background color.Color) bool {
	const (
		minContrast = 2.0  // contrast ratio of a pixel that stands out
		minShare    = 0.25 // share of the icon's pixels that must
	)
	bg := luminance(background)
	visible, total := 0, 0
	for p := 0; p < len(i.img.Pix); p += 4 {
		if i.img.Pix[p+3] == 0 {
			continue
		}
		total++
		l := luminance(color.NRGBA{i.img.Pix[p], i.img.Pix[p+1], i.img.Pix[p+2], 0xff})
		if (max(l, bg)+0.05)/(min(l, bg)+0.05) >= minContrast {
			visible++
		}
	}
	return float64(visible) >= minShare*float64(total)
}

// luminance is the relative luminance of c, as WCAG defines it.
func luminance(c color.Color) float64 {
	r, g, b, _ := c.RGBA()
	linear := func(v uint32) float64 {
		s := float64(v) / 0xffff
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
}

// plateColor is the shade that goes behind an icon that does not show on
// background.
func plateColor(background color.Color) color.NRGBA {
	if luminance(background) < 0.18 { // darker than middle gray
		return color.NRGBA{0xd4, 0xd2, 0xd6, 0xff}
	}
	return color.NRGBA{0x3a, 0x38, 0x3e, 0xff}
}

// drawPlate fills dst with c, rounding its corners.
func drawPlate(dst *image.NRGBA, c color.NRGBA) {
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	radius := float64(min(w, h)) / 6
	for y := range h {
		for x := range w {
			// How far the pixel's center is into a corner's square.
			dx := max(radius-(float64(x)+0.5), float64(x)+0.5-(float64(w)-radius), 0)
			dy := max(radius-(float64(y)+0.5), float64(y)+0.5-(float64(h)-radius), 0)
			coverage := min(max(radius-math.Hypot(dx, dy)+0.5, 0), 1)
			px := c
			px.A = uint8(math.Round(coverage * 0xff))
			dst.SetNRGBA(x, y, px)
		}
	}
}
