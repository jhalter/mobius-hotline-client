package style

import (
	"hash/fnv"
	"image/color"
	"regexp"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/list"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
)

// Style variables - regenerated when theme changes.
var (
	AppStyle                 lipgloss.Style
	HotkeyStyle              lipgloss.Style
	ServerTitleStyle         lipgloss.Style
	SubTitleStyle            lipgloss.Style
	BoxStyle                 lipgloss.Style
	AdminUserStyle           lipgloss.Style
	AwayUserStyle            lipgloss.Style
	AwayAdminUserStyle       lipgloss.Style
	UsernameStyle            lipgloss.Style
	SubScreenStyle           lipgloss.Style
	TaskWidgetStyle          lipgloss.Style
	TaskActiveStyle          lipgloss.Style
	TaskCompleteStyle        lipgloss.Style
	TaskFailedStyle          lipgloss.Style
	CategoryStyle            lipgloss.Style
	TitleStyle               lipgloss.Style
	DialogBoxStyle           lipgloss.Style
	ScrollbackIndicatorStyle lipgloss.Style
	SystemMessageStyle       lipgloss.Style
	PrivateMessageStyle      lipgloss.Style
	TimestampStyle           lipgloss.Style
	LinkStyle                lipgloss.Style
	SelectedRowStyle         lipgloss.Style
	BackdropStyle            lipgloss.Style
	ToastStyle               lipgloss.Style
	TableHeaderStyle         lipgloss.Style
	TableCellStyle           lipgloss.Style
	TableBorderStyle         lipgloss.Style
	MentionMarkerStyle       lipgloss.Style
	BroadcastMarkerStyle     lipgloss.Style
	BroadcastLabelStyle      lipgloss.Style
	BroadcastTextStyle       lipgloss.Style
	DayDividerStyle          lipgloss.Style
	// MentionBackground tints chat lines that mention the user.
	MentionBackground color.Color
	Subtle            color.Color
	FormTheme         huh.Theme
	ListItemStyles    list.DefaultItemStyles
	HelpStyles        help.Styles
)

func init() {
	regenerateStyles()
}

// regenerateStyles rebuilds all styles from the current theme.
func regenerateStyles() {
	t := CurrentTheme

	// Base app style
	AppStyle = lipgloss.NewStyle().Padding(1, 2)

	// Banner styles
	HotkeyStyle = lipgloss.NewStyle().
		Foreground(t.Accent).
		Bold(true)

	// Styling for the main server screen title.
	ServerTitleStyle = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.Highlight)

	SubTitleStyle = lipgloss.NewStyle().
		Bold(true).
		Padding(0, 0, 1).
		Foreground(t.Highlight)

	BoxStyle = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.BorderPrimary).
		Height(2).
		Padding(0, 1)

	AdminUserStyle = lipgloss.NewStyle().
		Foreground(t.Admin).
		Bold(true)

	AwayUserStyle = lipgloss.NewStyle().
		Faint(true)

	AwayAdminUserStyle = lipgloss.NewStyle().
		Foreground(t.Admin).
		Bold(true).
		Faint(true)

	UsernameStyle = lipgloss.NewStyle().Bold(true)

	// SubScreenStyle frames a subscreen. Render it with RenderSubscreen or
	// RenderGradientBorder to give its border the focus gradient.
	SubScreenStyle = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.BorderPrimary).
		Padding(1, 1)

	TaskWidgetStyle = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.BorderPrimary).
		Padding(0, 1)

	TaskActiveStyle = lipgloss.NewStyle().
		Foreground(t.Highlight).
		Bold(true)

	TaskCompleteStyle = lipgloss.NewStyle().
		Foreground(t.Success)

	TaskFailedStyle = lipgloss.NewStyle().
		Foreground(t.Error)

	CategoryStyle = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.Highlight)

	TitleStyle = lipgloss.NewStyle().
		Bold(true).
		Foreground(t.Highlight)

	ScrollbackIndicatorStyle = lipgloss.NewStyle().
		Bold(true).
		Padding(0, 1).
		Foreground(t.TextOnHighlight).
		Background(t.Highlight)

	// DialogBoxStyle has no border color of its own: RenderDialog adds the
	// gradient, and error dialogs use a solid error color. (A border blend
	// cannot be unset once applied to a style.) Dialogs are drawn over the
	// backdrop, so the border's cells take its color, as subscreen panels'
	// do: left unset, they show the terminal's background, which the app
	// sets to the panel color, as a light ring around the dialog.
	DialogBoxStyle = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		Background(t.BackgroundPanel).
		BorderBackground(t.BackgroundBackdrop).
		Padding(1, 2)

	SystemMessageStyle = lipgloss.NewStyle().
		Foreground(t.TextMuted).
		Italic(true)

	PrivateMessageStyle = lipgloss.NewStyle().
		Foreground(t.Highlight).
		Bold(true)

	TimestampStyle = lipgloss.NewStyle().
		Foreground(t.TextDim)

	LinkStyle = lipgloss.NewStyle().
		Foreground(t.Info).
		Underline(true)

	SelectedRowStyle = lipgloss.NewStyle().
		Foreground(t.TextOnHighlight).
		Background(t.Highlight).
		Bold(true)

	BackdropStyle = lipgloss.NewStyle().
		Foreground(t.TextDim).
		Background(t.BackgroundBackdrop)

	ToastStyle = lipgloss.NewStyle().
		Foreground(t.TextColor).
		Background(t.BackgroundRaised).
		Border(lipgloss.RoundedBorder()).
		BorderBackground(t.BackgroundPanel).
		Padding(0, 1)

	TableHeaderStyle = lipgloss.NewStyle().
		Foreground(t.Highlight).
		Bold(true).
		Padding(0, 1)

	TableCellStyle = lipgloss.NewStyle().
		Padding(0, 1)

	TableBorderStyle = lipgloss.NewStyle().
		Foreground(t.BorderMuted)

	MentionMarkerStyle = lipgloss.NewStyle().Foreground(t.Highlight).Bold(true)
	MentionBackground = mix(t.BackgroundPanel, t.Highlight, 0.22)

	BroadcastMarkerStyle = lipgloss.NewStyle().Foreground(t.Accent).Bold(true)
	BroadcastLabelStyle = lipgloss.NewStyle().
		Foreground(t.Accent).
		Background(t.BackgroundRaised).
		Bold(true)
	BroadcastTextStyle = lipgloss.NewStyle().
		Foreground(t.TextColor).
		Background(t.BackgroundRaised)

	DayDividerStyle = lipgloss.NewStyle().Foreground(t.TextMuted)

	Subtle = t.Subtle

	// Form theme for huh forms - uses a ThemeFunc to implement the Theme interface
	FormTheme = huh.ThemeFunc(func(isDark bool) *huh.Styles {
		// The theme paints its own background, so its own darkness
		// decides the base styles rather than the terminal's.
		styles := huh.ThemeCharm(t.Dark)
		styles.Focused.Title = styles.Focused.Title.Foreground(t.Highlight)
		styles.Focused.SelectSelector = styles.Focused.SelectSelector.Foreground(t.Highlight)
		styles.Focused.SelectedOption = styles.Focused.SelectedOption.Foreground(t.Highlight)
		styles.Focused.FocusedButton = styles.Focused.FocusedButton.
			Foreground(t.TextOnHighlight).
			Background(t.Highlight)
		styles.Focused.BlurredButton = styles.Focused.BlurredButton.
			Foreground(t.TextMuted).
			Background(t.BackgroundRaised)
		styles.Focused.TextInput.Cursor = styles.Focused.TextInput.Cursor.Foreground(t.Highlight)
		styles.Focused.TextInput.Prompt = styles.Focused.TextInput.Prompt.Foreground(t.Accent)
		styles.Blurred.Title = styles.Blurred.Title.Foreground(t.TextMuted)
		styles.Blurred.TextInput.Prompt = styles.Blurred.TextInput.Prompt.Foreground(t.TextMuted)
		styles.Blurred.SelectedOption = styles.Blurred.SelectedOption.Foreground(t.Highlight)
		styles.Blurred.FocusedButton = styles.Blurred.FocusedButton.
			Foreground(t.TextOnHighlight).
			Background(t.Highlight)
		styles.Blurred.BlurredButton = styles.Blurred.BlurredButton.
			Foreground(t.TextMuted).
			Background(t.BackgroundRaised)
		return styles
	})

	// List item styles for bubbles/list component
	ListItemStyles = list.NewDefaultItemStyles(t.Dark)
	ListItemStyles.NormalTitle = ListItemStyles.NormalTitle.Foreground(t.TextColor)
	ListItemStyles.NormalDesc = ListItemStyles.NormalDesc.Foreground(t.TextMuted)
	ListItemStyles.DimmedTitle = ListItemStyles.DimmedTitle.Foreground(t.TextMuted)
	ListItemStyles.DimmedDesc = ListItemStyles.DimmedDesc.Foreground(t.TextDim)
	ListItemStyles.FilterMatch = ListItemStyles.FilterMatch.Foreground(t.Accent)
	ListItemStyles.SelectedTitle = ListItemStyles.SelectedTitle.
		Foreground(t.Highlight).
		BorderForeground(t.Accent)
	ListItemStyles.SelectedDesc = ListItemStyles.SelectedDesc.
		Foreground(t.TextMuted).
		BorderForeground(t.Accent)

	// Help styles for keybinding display
	HelpStyles = help.Styles{
		ShortKey:       lipgloss.NewStyle().Foreground(t.Accent),
		ShortDesc:      lipgloss.NewStyle().Foreground(t.TextSubtle),
		ShortSeparator: lipgloss.NewStyle().Foreground(t.TextDim),
		Ellipsis:       lipgloss.NewStyle().Foreground(t.TextDim),
		FullKey:        lipgloss.NewStyle().Foreground(t.Accent),
		FullDesc:       lipgloss.NewStyle().Foreground(t.TextSubtle),
		FullSeparator:  lipgloss.NewStyle().Foreground(t.TextDim),
	}
}

// ListStyles returns the bubbles/list chrome (title, filter, status bar,
// pagination) in the current theme.
func ListStyles() list.Styles {
	t := CurrentTheme
	s := list.DefaultStyles(t.Dark)
	s.Title = s.Title.Foreground(t.TextOnHighlight).Background(t.Highlight).Bold(true)
	s.Spinner = s.Spinner.Foreground(t.Accent)
	s.Filter.Focused.Prompt = s.Filter.Focused.Prompt.Foreground(t.Accent)
	s.Filter.Blurred.Prompt = s.Filter.Blurred.Prompt.Foreground(t.TextMuted)
	s.Filter.Cursor.Color = t.Highlight
	s.StatusBar = s.StatusBar.Foreground(t.TextMuted)
	s.StatusEmpty = s.StatusEmpty.Foreground(t.TextMuted)
	s.StatusBarActiveFilter = s.StatusBarActiveFilter.Foreground(t.TextColor)
	s.StatusBarFilterCount = s.StatusBarFilterCount.Foreground(t.TextDim)
	s.NoItems = s.NoItems.Foreground(t.TextMuted)
	s.ArabicPagination = s.ArabicPagination.Foreground(t.TextMuted)
	s.ActivePaginationDot = s.ActivePaginationDot.Foreground(t.Accent)
	s.InactivePaginationDot = s.InactivePaginationDot.Foreground(t.BorderMuted)
	s.DividerDot = s.DividerDot.Foreground(t.BorderMuted)
	return s
}

// StyleList applies the current theme to a list's chrome and help.
func StyleList(l *list.Model) {
	l.Styles = ListStyles()
	l.Help.Styles = HelpStyles
	// list.New leaves the help unbounded until the list is first resized, so
	// a new list's help line runs past its edge. Resizing to the same size
	// bounds it.
	l.SetSize(l.Width(), l.Height())
}

// NewHelp creates a help.Model with the application's HelpStyles applied.
func NewHelp() help.Model {
	h := help.New()
	h.Styles = HelpStyles
	return h
}

// graphemes splits s into grapheme clusters so multi-rune characters keep
// a single color.
func graphemes(s string) []string {
	var clusters []string
	gr := uniseg.NewGraphemes(s)
	for gr.Next() {
		clusters = append(clusters, gr.Str())
	}
	return clusters
}

// Gradient renders text with a horizontal foreground gradient across the
// given color stops, on top of base.
func Gradient(base lipgloss.Style, text string, stops ...color.Color) string {
	clusters := graphemes(text)
	if len(clusters) == 0 {
		return ""
	}
	if len(stops) == 0 {
		return base.Render(text)
	}
	ramp := Blend(max(len(clusters), len(stops)), stops...)
	var b strings.Builder
	for i, cluster := range clusters {
		b.WriteString(base.Foreground(ramp[i]).Render(cluster))
	}
	return b.String()
}

// GradientTitle renders bold text in the theme's title gradient.
func GradientTitle(text string) string {
	return Gradient(lipgloss.NewStyle().Bold(true), text, CurrentTheme.GradientStart, CurrentTheme.GradientEnd)
}

// Blend is lipgloss.Blend1D with every color rounded to 8-bit RGB. Use it
// instead of Blend1D: x/ansi (v0.12) writes a 16-bit channel value below 256
// as if it were already 8-bit, so a blended channel that is nearly but not
// quite zero, such as the green of a dark red, comes out as a stray bright
// value (0.002 becomes 140 rather than 0) and the cell turns olive or gold.
func Blend(steps int, stops ...color.Color) []color.Color {
	blended := lipgloss.Blend1D(steps, stops...)
	colors := make([]color.Color, len(blended))
	for i, c := range blended {
		r, g, b, _ := c.RGBA()
		colors[i] = color.RGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: 0xff}
	}
	return colors
}

// RenderGradientBorder renders content in s, which must have a border on
// all four sides, with the border colored along stops. It works out one
// color per border cell itself: given exactly that many, lipgloss uses them
// as they are rather than blending them (see Blend for why).
func RenderGradientBorder(s lipgloss.Style, content string, stops ...color.Color) string {
	plain := s.Render(content)
	// lipgloss spreads a border blend over (inner width + inner height + 2) * 2
	// cells, which is (outer width + outer height - 2) * 2.
	cells := (lipgloss.Width(plain) + lipgloss.Height(plain) - 2) * 2
	return s.BorderForegroundBlend(Blend(cells, stops...)...).Render(content)
}

// Home banner animation. The banner and border are drawn once per frame
// (homeBannerFrame) with phase counting frames.
const (
	glintSpeed    = 1   // columns the glint moves each frame
	glintWidth    = 8   // columns from the glint's center to where it fades out
	glintPause    = 90  // columns of travel between sweeps, as a pause
	glintStrength = 0.7 // how far the glint's center leans toward HotlineGlint
	cometLap      = 125 // frames per lap: 15s at the home screen's 120ms frames
	cometLength   = 24  // cells from the comet's head to the end of its tail
	cometStrength = 0.3 // how far the comet's head leans toward HotlineGlint
)

// mix returns the color a fraction t of the way from a to b.
func mix(a, b color.Color, t float64) color.Color {
	const steps = 100
	return Blend(steps+1, a, b)[int(t*steps)]
}

// shadeDepth says how far each block-shading glyph leans from the shadow
// color toward its row's color. Banners use them for drop shadows and to
// dither their letters, so denser shades sit closer to the letters.
var shadeDepth = map[string]float64{"░": 0, "▒": 0.3, "▓": 0.6}

// HotlineBanner renders ASCII art in Hotline red: each row shades from
// brighter at the top to deeper at the bottom, shade glyphs fade toward a
// dark shadow by their density, and a pale glint sweeps diagonally across
// now and then.
func HotlineBanner(text string, phase int) string {
	theme := CurrentTheme
	lines := strings.Split(text, "\n")
	width := 0
	for _, line := range lines {
		width = max(width, ansi.StringWidth(line))
	}
	rows := Blend(max(len(lines), 2), theme.HotlineTop, theme.HotlineBottom)

	// The glint's center, in columns along the diagonal x+y. It starts off
	// the left edge and rests off the right edge between sweeps.
	travel := width + len(lines) + 2*glintWidth + glintPause
	center := (phase*glintSpeed)%travel - glintWidth

	const levels = 8
	var b strings.Builder
	for y, line := range lines {
		if y > 0 {
			b.WriteByte('\n')
		}
		face := Blend(levels+1, rows[y], mix(rows[y], theme.HotlineGlint, glintStrength))
		shades := make(map[string]color.Color, len(shadeDepth))
		for glyph, depth := range shadeDepth {
			shades[glyph] = mix(theme.HotlineShadow, rows[y], depth)
		}
		x := 0
		for _, cluster := range graphemes(line) {
			cw := ansi.StringWidth(cluster)
			if strings.TrimSpace(cluster) == "" {
				b.WriteString(cluster)
				x += cw
				continue
			}
			distance := abs(x + y - center)
			level := 0
			if distance < glintWidth {
				level = levels * (glintWidth - distance) / glintWidth
			}
			fg := face[level]
			if shade, ok := shades[cluster]; ok {
				fg = shade // shades stay still
			}
			b.WriteString(lipgloss.NewStyle().Bold(true).Foreground(fg).Render(cluster))
			x += cw
		}
	}
	return b.String()
}

// CometBorder returns the colors for BorderForegroundBlend that draw two
// comets gliding around a box's border, each a light red head with a tail
// that fades into the dark resting color. width and height are the box's size
// inside the border, and phase counts animation frames.
func CometBorder(width, height, phase int) []color.Color {
	theme := CurrentTheme
	// lipgloss spreads blend colors over the border's cells, starting at the
	// top-left corner and going clockwise; one color per cell keeps them
	// exact.
	n := (width + height + 2) * 2
	resting := mix(theme.HotlineShadow, theme.HotlineBottom, 0.3)
	colors := make([]color.Color, n)
	for i := range colors {
		colors[i] = resting
	}
	head := mix(theme.HotlineRed, theme.HotlineGlint, cometStrength)
	// A tail no longer than half the border keeps the comets apart.
	tail := Blend(max(min(cometLength, n/2), 4), head, theme.HotlineBottom, resting)
	// Laps take the same time whatever the box's size.
	travelled := (phase % cometLap) * n / cometLap
	// Two comets, half a lap apart.
	for _, start := range []int{travelled, travelled + n/2} {
		for i, c := range tail {
			colors[((start-i)%n+n)%n] = c
		}
	}
	return colors
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// NickColor deterministically maps a username to a color from the theme's
// nick palette so each person keeps the same color across messages.
func NickColor(name string) color.Color {
	palette := CurrentTheme.NickColors
	if len(palette) == 0 {
		return CurrentTheme.TextColor
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(strings.TrimSpace(name)))
	return palette[h.Sum32()%uint32(len(palette))]
}

// Backdrop flattens a rendered view into dim, unstyled text, for use behind a
// dialog that is drawn on top of it. Powerline glyphs, such as the rounded
// ends of the tabs, are blanked: they're shapes in the color of what they
// end, and flattened they'd be dim blobs around text that lost its color.
func Backdrop(view string, width int) string {
	lines := strings.Split(strings.Map(blankPowerline, ansi.Strip(view)), "\n")
	for i, line := range lines {
		lines[i] = BackdropStyle.Width(max(width, ansi.StringWidth(line))).Render(line)
	}
	return strings.Join(lines, "\n")
}

// blankPowerline turns the Powerline separators (U+E0B0 to U+E0BF), each
// one cell wide, into spaces.
func blankPowerline(r rune) rune {
	if r >= 0xE0B0 && r <= 0xE0BF {
		return ' '
	}
	return r
}

// BackdropWhitespace fills the space lipgloss.Place leaves around a panel
// with the background pattern, on a background darker than the panel so the
// panel stands out.
func BackdropWhitespace() []lipgloss.WhitespaceOption {
	return []lipgloss.WhitespaceOption{
		lipgloss.WithWhitespaceChars(CurrentTheme.BackgroundChar),
		lipgloss.WithWhitespaceStyle(lipgloss.NewStyle().Foreground(Subtle).Background(CurrentTheme.BackgroundBackdrop)),
	}
}

// RenderDialog wraps content in the dialog box, with title set into its top
// border like a panel's.
func RenderDialog(title, content string) string {
	t := CurrentTheme
	return renderDialog(title, content, []color.Color{t.GradientStart, t.GradientEnd}, t.FocusGradient)
}

// renderDialog draws a dialog box around content, with its title and border
// colored along the given stops. The box is made wide enough for the title.
func renderDialog(title, content string, titleStops, borderStops []color.Color) string {
	// Titles can hold names from a server, and a line break would split the
	// border.
	title = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ").Replace(title)
	// The box's frame is six columns wider than its content, which is just
	// what a title needs around it: a corner, a border cell and a space on
	// either side.
	if width := ansi.StringWidth(title); lipgloss.Width(content) < width {
		content = lipgloss.NewStyle().Width(width).Render(content)
	}
	box := RenderGradientBorder(DialogBoxStyle, fillBackground(content), borderStops...)
	return SetBorderLabel(box, borderTitle(title, CurrentTheme.BackgroundBackdrop, titleStops...))
}

// fillBackground paints dialog text on the panel background, all the way to
// its widest line. Styled text resets every attribute after itself, so the
// box's own background would otherwise stop there and leave the rest of the
// line in the terminal's color.
func fillBackground(body string) string {
	width := lipgloss.Width(body)
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		lines[i] = Tint(line, CurrentTheme.BackgroundPanel, width)
	}
	return strings.Join(lines, "\n")
}

// RenderErrorDialog wraps content in the dialog box with the title and
// border in the theme's error color, so failures stand apart from ordinary
// dialogs.
func RenderErrorDialog(title, content string) string {
	t := CurrentTheme
	if !strings.HasPrefix(title, "✖") && !strings.HasPrefix(title, "✗") {
		title = "✖ " + title
	}
	glow := mix(t.Error, t.TextColor, 0.35)
	deep := mix(t.Error, t.BackgroundPanel, 0.35)
	return renderDialog(title, content, []color.Color{t.Error, glow}, []color.Color{deep, t.Error, glow, t.Error, deep})
}

// sgrReset matches the SGR sequences that reset every attribute, the
// background included.
var sgrReset = regexp.MustCompile(`\x1b\[0?m`)

// Tint paints bg behind a rendered line and pads it to width. Styled text in
// the line resets its attributes when it ends, so the background is put back
// after every reset rather than wrapping the line in one style.
func Tint(line string, bg color.Color, width int) string {
	on := ansi.Style{}.BackgroundColor(bg).String()
	pad := max(width-ansi.StringWidth(line), 0)
	return on + sgrReset.ReplaceAllString(line, "${0}"+on) + strings.Repeat(" ", pad) + "\x1b[m"
}

// RenderCompactSubscreen renders a centered subscreen like RenderSubscreen,
// but with no blank row between its top border and its content.
func RenderCompactSubscreen(w, h int, title, content string) string {
	return renderSubscreen(SubScreenStyle.PaddingTop(0), w, h, title, content)
}

// RenderSubscreen renders content in a centered panel for a w × h window,
// with title set into the panel's top border.
func RenderSubscreen(w, h int, title, content string) string {
	return renderSubscreen(SubScreenStyle, w, h, title, content)
}

// SubscreenMarginRows is the rows a subscreen's panel leaves clear of the
// window, one above and one below, so the screen beneath shows around it.
const SubscreenMarginRows = 2

// OnSubscreenClip, when set, is called with a subscreen's title whenever its
// content is too big for the window and is clipped. Tests set it to find
// screens that do not size their content to the window.
var OnSubscreenClip func(title string)

// renderSubscreen frames title and content in frame, a solid panel for a
// w × h window, with the title set into the top border. A title too long for
// the window is cut short, and content that would not fit is clipped, so the
// frame never runs past the window's edge.
func renderSubscreen(frame lipgloss.Style, w, h int, title, content string) string {
	innerWidth := max(w-frame.GetHorizontalFrameSize(), 1)
	innerHeight := max(h-frame.GetVerticalFrameSize()-SubscreenMarginRows, 1)
	if OnSubscreenClip != nil && (lipgloss.Width(content) > innerWidth || lipgloss.Height(content) > innerHeight) {
		OnSubscreenClip(title)
	}
	body := lipgloss.NewStyle().MaxWidth(innerWidth).MaxHeight(innerHeight).Render(content)
	// The title sits two cells in from the top-left corner with a space on
	// either side, and needs a border cell and the corner after it: two
	// columns more than the content beneath it has.
	title = ansi.Truncate(title, max(innerWidth-borderTitleExtra, 0), "…")
	if need := min(ansi.StringWidth(title)+borderTitleExtra, innerWidth); lipgloss.Width(body) < need {
		body = lipgloss.NewStyle().Width(need).Render(body)
	}
	// A solid panel, like the dialogs'. The root view centers it over a
	// dimmed copy of the screen beneath.
	panel := frame.Background(CurrentTheme.BackgroundPanel).BorderBackground(CurrentTheme.BackgroundBackdrop)
	box := RenderGradientBorder(panel, fillBackground(body), CurrentTheme.FocusGradient...)
	return SetBorderTitle(box, title, CurrentTheme.BackgroundBackdrop)
}

// borderTitleExtra is how much wider than its title a panel's content must
// be for the title to fit in the top border: the panel's frame is four
// columns wider than its content, and the title needs six around it (the
// corner and a border cell on each side, and a space either side).
const borderTitleExtra = 2

// SetBorderTitle writes title, in the title gradient on bg, into box's top
// border; see SetBorderLabel.
func SetBorderTitle(box, title string, bg color.Color) string {
	return SetBorderLabel(box, borderTitle(title, bg, CurrentTheme.GradientStart, CurrentTheme.GradientEnd))
}

// borderTitle is title in bold on bg, colored along stops, with a space on
// either side to set it off from a border.
func borderTitle(title string, bg color.Color, stops ...color.Color) string {
	if title == "" {
		return ""
	}
	pad := lipgloss.NewStyle().Background(bg).Render(" ")
	return pad + Gradient(lipgloss.NewStyle().Bold(true).Background(bg), title, stops...) + pad
}

// SetBorderLabel writes label, a rendered line, into box's top border two
// cells in from the left corner, keeping the border's colors on either side.
// A label the border has no room for is left out.
func SetBorderLabel(box, label string) string {
	if label == "" {
		return box
	}
	lines := strings.Split(box, "\n")
	width := ansi.StringWidth(lines[0])
	const start = 2
	end := start + lipgloss.Width(label)
	if end > width-2 {
		return box
	}
	lines[0] = ansi.Cut(lines[0], 0, start) + label + ansi.Cut(lines[0], end, width)
	return strings.Join(lines, "\n")
}
