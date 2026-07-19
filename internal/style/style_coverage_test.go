package style

import "testing"

func TestFormThemeBuildsLightAndDarkPalettes(t *testing.T) {
	for _, isDark := range []bool{false, true} {
		styles := FormTheme.Theme(isDark)
		if styles == nil {
			t.Fatalf("FormTheme.Theme(%v) returned nil", isDark)
		}
		if got := styles.Focused.Title.Render("Title"); got == "" {
			t.Fatalf("focused title rendered empty text for dark=%v", isDark)
		}
		if got := styles.Blurred.TextInput.Prompt.Render("> "); got == "" {
			t.Fatalf("blurred prompt rendered empty text for dark=%v", isDark)
		}
	}
}
