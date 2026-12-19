package style

import (
	"image/color"

	"charm.land/tone"
)

// Theme defines the color palette for the application UI.
// Uses the CharmTone color palette from charm.land/tone
type Theme struct {
	Name string

	// Text colors
	TextColor  color.Color // Default color of text
	TextMuted  color.Color // Muted/de-emphasized text (join/leave messages, stats, empty states)
	TextSubtle color.Color // Subtle text (help descriptions)

	// Highlight/accent colors
	Highlight color.Color // Primary highlight (titles, active items, categories)
	Accent    color.Color // Secondary accent (hotkeys)

	// Status colors
	Success color.Color // Completed/success states
	Error   color.Color // Error/failed states

	// User styling
	Admin color.Color // Admin user names

	// Border colors
	BorderPrimary color.Color // Main borders (chat, panels)
	BorderMuted   color.Color // Inactive/scrollback borders

	// Background colors
	BackgroundPanel color.Color // Panel/subscreen backgrounds

	// Dialog/Modal
	DialogBorder color.Color // Modal border color

	// Gradient colors (for banner)
	GradientStart color.Color
	GradientEnd   color.Color

	// Whitespace/subtle background pattern
	Subtle color.Color

	BackgroundChar string
}

// CurrentTheme is the active theme used throughout the application.
// Uses the CharmTone color palette as the default and only theme.
var CurrentTheme = Theme{
	Name:            "CharmTone",
	TextColor:       tone.Salt,
	TextMuted:       tone.Squid,
	TextSubtle:      tone.Oyster,
	Highlight:       tone.Charple,
	Accent:          tone.Dolly,
	Success:         tone.Guac,
	Error:           tone.Sriracha,
	Admin:           tone.Sriracha,
	BorderPrimary:   tone.Charple,
	BorderMuted:     tone.Charcoal,
	BackgroundPanel: tone.Pepper,
	DialogBorder:    tone.Sapphire,
	GradientStart:   tone.Coral,
	GradientEnd:     tone.Sriracha,
	Subtle:          tone.Charcoal,
	BackgroundChar:  "☃",
}
