package style

import (
	"image/color"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

func TestBlendColors(t *testing.T) {
	if got := blendColors(4, color.Black); got != nil {
		t.Fatalf("blendColors() with one stop = %#v, want nil", got)
	}

	got := blendColors(5, color.Black, color.White)
	if len(got) != 5 {
		t.Fatalf("blendColors() length = %d, want 5", len(got))
	}

	got = blendColors(7, color.Black, color.White, color.Black)
	if len(got) != 7 {
		t.Fatalf("multi-segment blendColors() length = %d, want 7", len(got))
	}
}

func TestApplyBoldForegroundGradHandlesTextShapes(t *testing.T) {
	if got := ApplyBoldForegroundGrad("", color.Black, color.White); got != "" {
		t.Fatalf("empty gradient = %q, want empty", got)
	}
	if got := ApplyBoldForegroundGrad("A", color.Black, color.White); !strings.Contains(got, "A") {
		t.Fatalf("single-character gradient = %q, want A", got)
	}
	if got := ApplyBoldForegroundGrad("A界", color.Black, color.White); !strings.Contains(got, "A") || !strings.Contains(got, "界") {
		t.Fatalf("unicode gradient = %q", got)
	}
}

func TestStyleHelpersRenderContent(t *testing.T) {
	help := NewHelp()
	if help.Width() != 0 {
		t.Fatalf("new help width = %d, want 0", help.Width())
	}

	rainbow := Rainbow(lipgloss.NewStyle(), "Hotline", []color.Color{color.Black, color.White})
	for _, character := range "Hotline" {
		if !strings.ContainsRune(rainbow, character) {
			t.Fatalf("Rainbow() = %q, missing %q", rainbow, character)
		}
	}

	view := RenderSubscreen(40, 10, "Title", "Body")
	if !strings.Contains(view, "Title") || !strings.Contains(view, "Body") {
		t.Fatalf("RenderSubscreen() omitted content: %q", view)
	}
}
