package usericon

import (
	"image"
	"image/color"
	"strings"
	"testing"
)

func TestEveryIconLoads(t *testing.T) {
	icons := All()
	if len(icons) != 649 {
		t.Fatalf("%d icons, want the original client's 649", len(icons))
	}
	for i, icon := range icons {
		if i > 0 && icons[i-1].ID >= icon.ID {
			t.Fatalf("icon %d comes after %d", icon.ID, icons[i-1].ID)
		}
		opaque := 0
		for p := 3; p < len(icon.img.Pix); p += 4 {
			if icon.img.Pix[p] != 0 {
				opaque++
			}
		}
		if opaque == 0 || icon.Label() == "" {
			t.Errorf("icon %d (%q) has %d visible pixels", icon.ID, icon.Label(), opaque)
		}
	}
}

func TestLookup(t *testing.T) {
	icon, ok := Lookup(DefaultID)
	if !ok || icon.Name != "User" || icon.Wide() {
		t.Fatalf("default icon = %+v, %v", icon, ok)
	}
	if moof, _ := Lookup(2125); moof.Label() != "Moof" || !moof.Wide() {
		t.Fatalf("icon 2125 is %q, wide %v", moof.Label(), moof.Wide())
	}
	if unnamed, _ := Lookup(4123); unnamed.Label() != "Icon 4123" {
		t.Fatalf("unnamed icon's label = %q", unnamed.Label())
	}
	if _, ok := Lookup(1); ok {
		t.Fatal("found an icon that is not in the set")
	}
}

func TestMatches(t *testing.T) {
	icon := Icon{ID: 2125, Name: "Moof"}
	for query, want := range map[string]bool{"": true, "moo": true, " OOF ": true, "212": true, "125": false, "cow": false} {
		if icon.Matches(query) != want {
			t.Errorf("Matches(%q) = %v", query, !want)
		}
	}
}

func TestParseRejectsBrokenIndexes(t *testing.T) {
	for name, index := range map[string]string{
		"missing field": "1\t16\t16\n",
		"not a number":  "1\t16\tx\tname\n",
		"too big":       "1\t16\t9999\tname\n",
	} {
		if _, err := parse(sheetPNG, index); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := parse([]byte("not a png"), ""); err == nil {
		t.Error("broken sheet: no error")
	}
}

func TestScaledSizeKeepsPixelsWhole(t *testing.T) {
	for _, c := range []struct{ picture, box, want image.Point }{
		{image.Pt(16, 16), image.Pt(16, 17), image.Pt(16, 16)}, // as it is
		{image.Pt(16, 16), image.Pt(32, 34), image.Pt(32, 32)}, // doubled
		{image.Pt(16, 16), image.Pt(20, 20), image.Pt(16, 16)}, // sharp, if a little small
		{image.Pt(16, 16), image.Pt(28, 28), image.Pt(28, 28)}, // 16 would be much too small
		{image.Pt(32, 32), image.Pt(16, 16), image.Pt(16, 16)}, // shrunk
		{image.Pt(32, 16), image.Pt(32, 32), image.Pt(32, 16)}, // keeps its shape
	} {
		if w, h := scaledSize(c.picture, c.box); image.Pt(w, h) != c.want {
			t.Errorf("%v in %v = %d×%d, want %v", c.picture, c.box, w, h, c.want)
		}
	}
}

// checkerboard is an icon of alternating red and transparent pixels.
func checkerboard() Icon {
	img := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	img.SetNRGBA(0, 0, color.NRGBA{0xff, 0, 0, 0xff})
	img.SetNRGBA(1, 1, color.NRGBA{0xff, 0, 0, 0xff})
	return Icon{ID: 1, img: img}
}

func TestDrawCentersSharpPixels(t *testing.T) {
	got := checkerboard().Draw(image.Pt(4, 6), Style{Opacity: 1})
	want := strings.TrimSpace(`
....
##..
##..
..##
..##
....`)
	var rows []string
	for y := range 6 {
		row := ""
		for x := range 4 {
			switch got.NRGBAAt(x, y) {
			case color.NRGBA{0xff, 0, 0, 0xff}:
				row += "#"
			case color.NRGBA{}:
				row += "."
			default:
				row += "?"
			}
		}
		rows = append(rows, row)
	}
	if strings.Join(rows, "\n") != want {
		t.Fatalf("drew\n%s\nwant\n%s", strings.Join(rows, "\n"), want)
	}
}

func TestDrawBlendsOnlyWithinTheIcon(t *testing.T) {
	// Shrunk to one pixel, half of it is covered, and the clear half must
	// not darken the red.
	if got := checkerboard().Draw(image.Pt(1, 1), Style{Opacity: 1}).NRGBAAt(0, 0); got != (color.NRGBA{0xff, 0, 0, 0x80}) {
		t.Fatalf("averaged pixel = %v", got)
	}
	if got := checkerboard().Draw(image.Pt(2, 2), Style{Opacity: 0.5}).NRGBAAt(0, 0); got.R != 0xff || got.A != 0x80 {
		t.Fatalf("half-opaque pixel = %v", got)
	}
	if got := checkerboard().Draw(image.Point{}, Style{Opacity: 1}); !got.Rect.Empty() {
		t.Fatalf("picture with no size has bounds %v", got.Rect)
	}
}

func TestIconsThatWouldNotShowGetAPlate(t *testing.T) {
	camel, _ := Lookup(183) // all black
	face, _ := Lookup(DefaultID)
	dark, light := color.NRGBA{0x20, 0x1f, 0x26, 0xff}, color.NRGBA{0xdd, 0xdd, 0xdd, 0xff}
	plated := func(icon Icon, background color.Color) bool {
		// The middle of the left edge is clear in both icons.
		return icon.Draw(image.Pt(48, 32), Style{Background: background, Opacity: 1}).NRGBAAt(0, 16).A != 0
	}
	if !plated(camel, dark) || plated(camel, light) || plated(face, dark) || plated(face, light) {
		t.Fatalf("plates: camel on dark %v, on light %v; face on dark %v, on light %v",
			plated(camel, dark), plated(camel, light), plated(face, dark), plated(face, light))
	}
	if luminance(plateColor(dark)) < 0.5 || luminance(plateColor(light)) > 0.1 {
		t.Fatal("plates do not contrast with their backgrounds")
	}
}
