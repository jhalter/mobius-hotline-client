package style

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"

	"charm.land/tone"
)

// Theme defines the color palette for the application UI.
// Neutrals come from the CharmTone palette (charm.land/tone).
type Theme struct {
	Name string

	// Dark is true for themes drawn on a dark background. It picks the
	// light or dark variants of the Bubbles and Huh base styles, whatever
	// the terminal's own background, since the theme paints its own.
	Dark bool

	// Text colors
	TextColor  color.Color // Default color of text
	TextMuted  color.Color // Muted/de-emphasized text (join/leave messages, stats, empty states)
	TextSubtle color.Color // Subtle text (help descriptions)
	TextDim    color.Color // Backdrop text behind dialogs

	// TextOnHighlight is text drawn on the Highlight or Accent color, such
	// as selected rows, the active tab and focused buttons.
	TextOnHighlight color.Color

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

// HotlineTheme is the default theme, built on Hotline red.
var HotlineTheme = Theme{
	Name:               "Hotline",
	Dark:               true,
	TextColor:          tone.Salt,
	TextMuted:          tone.Squid,
	TextSubtle:         tone.Oyster,
	TextDim:            tone.Iron,
	TextOnHighlight:    tone.Salt,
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

// Catppuccin Mocha palette (https://catppuccin.com/palette).
var (
	mochaRosewater = lipgloss.Color("#F5E0DC")
	mochaFlamingo  = lipgloss.Color("#F2CDCD")
	mochaPink      = lipgloss.Color("#F5C2E7")
	mochaMauve     = lipgloss.Color("#CBA6F7")
	mochaRed       = lipgloss.Color("#F38BA8")
	mochaMaroon    = lipgloss.Color("#EBA0AC")
	mochaPeach     = lipgloss.Color("#FAB387")
	mochaYellow    = lipgloss.Color("#F9E2AF")
	mochaGreen     = lipgloss.Color("#A6E3A1")
	mochaTeal      = lipgloss.Color("#94E2D5")
	mochaSky       = lipgloss.Color("#89DCEB")
	mochaSapphire  = lipgloss.Color("#74C7EC")
	mochaBlue      = lipgloss.Color("#89B4FA")
	mochaLavender  = lipgloss.Color("#B4BEFE")
	mochaText      = lipgloss.Color("#CDD6F4")
	mochaSubtext0  = lipgloss.Color("#A6ADC8")
	mochaOverlay1  = lipgloss.Color("#7F849C")
	mochaSurface2  = lipgloss.Color("#585B70")
	mochaSurface1  = lipgloss.Color("#45475A")
	mochaSurface0  = lipgloss.Color("#313244")
	mochaBase      = lipgloss.Color("#1E1E2E")
	mochaCrust     = lipgloss.Color("#11111B")
)

// CatppuccinTheme is Catppuccin Mocha: soft pastels on a dark base.
var CatppuccinTheme = Theme{
	Name:               "Catppuccin",
	Dark:               true,
	TextColor:          mochaText,
	TextMuted:          mochaOverlay1,
	TextSubtle:         mochaSubtext0,
	TextDim:            mochaSurface2,
	TextOnHighlight:    mochaBase,
	Highlight:          mochaMauve,
	Accent:             mochaPink,
	Success:            mochaGreen,
	Warning:            mochaYellow,
	Error:              mochaRed,
	Info:               mochaSky,
	Admin:              mochaPeach,
	BorderPrimary:      mochaLavender,
	BorderMuted:        mochaSurface1,
	BackgroundPanel:    mochaBase,
	BackgroundRaised:   mochaSurface0,
	BackgroundBackdrop: mochaCrust,
	DialogBorder:       mochaMauve,
	GradientStart:      mochaPink,
	GradientEnd:        mochaMauve,
	FocusGradient:      []color.Color{mochaBlue, mochaMauve, mochaPink, mochaMauve, mochaBlue},
	HotlineRed:         mochaMauve,
	HotlineTop:         mochaPink,
	HotlineBottom:      mochaMauve,
	HotlineShadow:      mochaSurface1,
	HotlineGlint:       mochaRosewater,
	NickColors: []color.Color{
		mochaRosewater, mochaFlamingo, mochaPink, mochaMauve, mochaRed,
		mochaMaroon, mochaPeach, mochaYellow, mochaGreen, mochaTeal,
		mochaSky, mochaSapphire, mochaBlue, mochaLavender,
	},
	Subtle:         mochaSurface0,
	BackgroundChar: "·",
}

// Platinum palette: grey windows on a violet desktop, after the classic
// Mac OS look that many Hotline users first met it on.
var (
	platinumWindow    = lipgloss.Color("#DDDDDD")
	platinumRaised    = lipgloss.Color("#EEEEEE")
	platinumDesktop   = lipgloss.Color("#666699")
	platinumPattern   = lipgloss.Color("#7575A8")
	platinumInk       = lipgloss.Color("#111111")
	platinumGrey      = lipgloss.Color("#5A5A5A")
	platinumDim       = lipgloss.Color("#8C8CAA")
	platinumBorder    = lipgloss.Color("#A8A8A8")
	platinumSelection = lipgloss.Color("#3B3BB0")
	platinumViolet    = lipgloss.Color("#6B4FBB")
	platinumLavender  = lipgloss.Color("#9A86E0")
)

// PlatinumTheme is a light theme in classic Mac OS greys.
var PlatinumTheme = Theme{
	Name:               "Platinum",
	Dark:               false,
	TextColor:          platinumInk,
	TextMuted:          platinumGrey,
	TextSubtle:         lipgloss.Color("#444444"),
	TextDim:            platinumDim,
	TextOnHighlight:    lipgloss.Color("#FFFFFF"),
	Highlight:          platinumSelection,
	Accent:             platinumViolet,
	Success:            lipgloss.Color("#1F7A2E"),
	Warning:            lipgloss.Color("#9A6A00"),
	Error:              lipgloss.Color("#C0283C"),
	Info:               lipgloss.Color("#2B5FB0"),
	Admin:              lipgloss.Color("#A0520A"),
	BorderPrimary:      lipgloss.Color("#555577"),
	BorderMuted:        platinumBorder,
	BackgroundPanel:    platinumWindow,
	BackgroundRaised:   platinumRaised,
	BackgroundBackdrop: platinumDesktop,
	DialogBorder:       platinumSelection,
	GradientStart:      platinumViolet,
	GradientEnd:        platinumSelection,
	FocusGradient:      []color.Color{platinumSelection, platinumViolet, platinumLavender, platinumViolet, platinumSelection},
	HotlineRed:         platinumSelection,
	HotlineTop:         lipgloss.Color("#5A5AD0"),
	HotlineBottom:      lipgloss.Color("#2A2A80"),
	HotlineShadow:      lipgloss.Color("#9A9AB8"),
	HotlineGlint:       lipgloss.Color("#FFFFFF"),
	NickColors: []color.Color{
		lipgloss.Color("#B0283C"), lipgloss.Color("#B85000"), lipgloss.Color("#7A6200"),
		lipgloss.Color("#1F7A2E"), lipgloss.Color("#00737C"), lipgloss.Color("#2B5FB0"),
		lipgloss.Color("#5A3FB0"), lipgloss.Color("#A0307A"), lipgloss.Color("#6A4A2A"),
		lipgloss.Color("#4A6A00"), lipgloss.Color("#005F8A"), lipgloss.Color("#8A2A6A"),
	},
	Subtle:         platinumPattern,
	BackgroundChar: "░",
}

// Themes lists the themes a user can choose, the default first.
var Themes = []Theme{HotlineTheme, CatppuccinTheme, PlatinumTheme}

// CurrentTheme is the active theme used throughout the application.
var CurrentTheme = HotlineTheme

// ThemeNames returns the names of the available themes, the default first.
func ThemeNames() []string {
	names := make([]string, len(Themes))
	for i, theme := range Themes {
		names[i] = theme.Name
	}
	return names
}

// SetTheme makes the named theme current and rebuilds the styles from it.
// An unknown or empty name selects the default theme. It reports whether
// the name was known.
func SetTheme(name string) bool {
	theme, known := Themes[0], false
	for _, candidate := range Themes {
		if strings.EqualFold(candidate.Name, name) {
			theme, known = candidate, true
			break
		}
	}
	CurrentTheme = theme
	regenerateStyles()
	return known
}
