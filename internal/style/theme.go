package style

import (
	"charm.land/lipgloss/v2"
	"image/color"

	"charm.land/tone"
)

// Theme defines the color palette for the application UI.
// Neutrals come from the CharmTone palette (charm.land/tone).
type Theme struct {
	Name string

	// Text colors
	TextColor  color.Color // Default color of text
	TextMuted  color.Color // Muted/de-emphasized text (join/leave messages, stats, empty states)
	TextSubtle color.Color // Subtle text (help descriptions)
	TextDim    color.Color // Backdrop text behind dialogs

	// Highlight/accent colors
	Highlight color.Color // Primary highlight (titles, active items, categories)
	Accent    color.Color // Secondary accent (hotkeys, active tab)

	// Status colors
	Success color.Color // Completed/success states
	Warning color.Color // Away users, pending states
	Error   color.Color // Error/failed states
	Info    color.Color // Informational notices

	// User styling
	Admin color.Color // Admin user names

	// Border colors
	BorderPrimary color.Color // Main borders (chat, panels)
	BorderMuted   color.Color // Inactive/scrollback borders

	// Background colors
	BackgroundPanel  color.Color // Panel/subscreen backgrounds
	BackgroundRaised color.Color // Raised surfaces such as the status bar and toasts
	// BackgroundBackdrop fills the area around panels and behind dialogs,
	// darker than the panels so they stand out.
	BackgroundBackdrop color.Color

	// Dialog/Modal
	DialogBorder color.Color // Modal border color

	// Gradient colors (banner, app name, dialog titles, progress bars)
	GradientStart color.Color
	GradientEnd   color.Color

	// FocusGradient colors the border of the focused pane and dialogs.
	FocusGradient []color.Color

	// HotlineRed is the Hotline brand color, the base of the home screen.
	HotlineRed color.Color
	// HotlineTop and HotlineBottom shade the home banner from top to bottom.
	HotlineTop, HotlineBottom color.Color
	// HotlineShadow colors the banner's shade glyphs and the resting border.
	HotlineShadow color.Color
	// HotlineGlint is the highlight that sweeps over the banner and runs
	// around the home border.
	HotlineGlint color.Color

	// NickColors is the palette that usernames are hashed into.
	NickColors []color.Color

	// Whitespace/subtle background pattern
	Subtle color.Color

	BackgroundChar string
}

// Hotline palette. Everything leans on Hotline red, the color of the
// original Hotline client and of the home screen, with salmon as the second
// color. Green, amber and rose stay distinct so status still reads at a
// glance; neutrals come from CharmTone.
var (
	hotlineRed    = lipgloss.Color("#FF0000") // xterm 196, the classic Hotline red
	hotlineBright = lipgloss.Color("#FF3B2F") // top of the home banner
	hotlineMain   = lipgloss.Color("#E8202A") // titles, selections, active tab; white text reads on it
	hotlineDeep   = lipgloss.Color("#C4001A") // bottom of the home banner, borders
	hotlineShadow = lipgloss.Color("#5C0A12") // banner shadows, resting home border
	hotlineSalmon = lipgloss.Color("#FF8A70") // hotkeys and second accent
	hotlinePale   = lipgloss.Color("#FFC2B3") // links and notices
	hotlineGlint  = lipgloss.Color("#FFE3DC") // highlights in the home animation
	hotlineGold   = lipgloss.Color("#FFC94D") // admins
	hotlineRose   = lipgloss.Color("#FF4F7B") // errors, apart from the brand red
	warmBorder    = lipgloss.Color("#3E2A2D") // inactive borders
	warmPattern   = lipgloss.Color("#3F242A") // the ☃ background pattern
	warmBackdrop  = lipgloss.Color("#141113") // behind panels and dialogs, darker than them
)

// CurrentTheme is the active theme used throughout the application.
var CurrentTheme = Theme{
	Name:               "Hotline",
	TextColor:          tone.Salt,
	TextMuted:          tone.Squid,
	TextSubtle:         tone.Oyster,
	TextDim:            tone.Iron,
	Highlight:          hotlineMain,
	Accent:             hotlineSalmon,
	Success:            tone.Guac,
	Warning:            tone.Mustard,
	Error:              hotlineRose,
	Info:               hotlinePale,
	Admin:              hotlineGold,
	BorderPrimary:      hotlineDeep,
	BorderMuted:        warmBorder,
	BackgroundPanel:    tone.Pepper,
	BackgroundRaised:   tone.BBQ,
	BackgroundBackdrop: warmBackdrop,
	DialogBorder:       hotlineMain,
	GradientStart:      hotlineSalmon,
	GradientEnd:        hotlineMain,
	// The ends stay at deep red: near-black reds barely show on the dark
	// background, and one of them rendered green in a user's terminal.
	FocusGradient: []color.Color{hotlineDeep, hotlineMain, hotlineSalmon, hotlineMain, hotlineDeep},
	HotlineRed:    hotlineRed,
	HotlineTop:    hotlineBright,
	HotlineBottom: hotlineDeep,
	HotlineShadow: hotlineShadow,
	HotlineGlint:  hotlineGlint,
	// Warm colors first, with a few cool ones so names stay easy to tell
	// apart.
	NickColors: []color.Color{
		tone.Coral, tone.Salmon, tone.Tang, tone.Mustard, tone.Citron,
		tone.Cheeky, tone.Pony, tone.Hazy, hotlineSalmon, hotlineGold,
		lipgloss.Color("#FF6B5E"), lipgloss.Color("#FFA36C"),
		tone.Julep, tone.Guac, tone.Bok, tone.Malibu, tone.Guppy,
	},
	Subtle:         warmPattern,
	BackgroundChar: "☃",
}
