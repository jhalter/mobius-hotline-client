package internal

import (
	"image"
	"io"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/mobius-hotline-client/internal/usericon"
)

// The size of the icon shown in the settings form, in cells: room for 32×32
// pixels, twice the size of most icons, also in cells a little narrower than
// half their height, such as 7×16.
const (
	previewCols = 5
	previewRows = 2
)

// iconPreviewMarks fill the cells the settings form, or a file's information,
// keeps for the picture of the icon, a different one for each row. What they
// are in scrolls and pads its text as it likes, so the screen finds the marks
// in the rendered view to know where the picture goes, and blanks them; see
// placeIconPreview. They are private-use characters, which nothing else in
// the view has.
var iconPreviewMarks = [previewRows]string{"\U000F1C00", "\U000F1C01"}

// maxIconID is the largest icon number the protocol can carry.
const maxIconID = 0xffff

// iconField is a form field for choosing a user icon by stepping through
// them or typing a number.
type iconField struct {
	value   *string     // the icon's number
	preview func() bool // whether the terminal can show the icon

	focused bool
	typing  bool // the next digit adds to the number instead of replacing it
	width   int
	height  int
	theme   huh.Theme
	next    key.Binding
	prev    key.Binding
}

var _ huh.Field = (*iconField)(nil)

func newIconField(value *string, preview func() bool) *iconField {
	return &iconField{value: value, preview: preview}
}

// id is the icon's number, or -1 if the field has none.
func (f *iconField) id() int {
	id, err := strconv.Atoi(*f.value)
	if err != nil {
		return -1
	}
	return id
}

// step moves by one icon through the original set, going round at the ends.
func (f *iconField) step(by int) {
	icons := usericon.All()
	id, at := f.id(), len(icons)
	for i, icon := range icons {
		if icon.ID >= id {
			at = i
			break
		}
	}
	// From a number between two icons, the next one is already the one at.
	if by > 0 && (at == len(icons) || icons[at].ID != id) {
		by--
	}
	f.set(icons[(at+by+len(icons))%len(icons)].ID)
}

func (f *iconField) set(id int) {
	*f.value = strconv.Itoa(id)
	f.typing = false
}

// typeDigits enters digits as they are typed or pasted.
func (f *iconField) typeDigits(text string) {
	text = strings.TrimSpace(text)
	digits := text
	if f.typing {
		digits = *f.value + text
	}
	id, err := strconv.ParseUint(digits, 10, 32)
	if err != nil || id > maxIconID {
		return
	}
	*f.value = strconv.FormatUint(id, 10)
	f.typing = true
}

func (f *iconField) backspace() {
	if n := len(*f.value); n > 0 {
		*f.value = (*f.value)[:n-1]
	}
	f.typing = true
}

// Init implements huh.Field.
func (f *iconField) Init() tea.Cmd { return nil }

// Update implements huh.Field.
func (f *iconField) Update(msg tea.Msg) (huh.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.PasteMsg:
		f.typing = false
		f.typeDigits(msg.Content)
	case tea.KeyPressMsg:
		switch {
		case key.Matches(msg, f.prev):
			return f, huh.PrevField
		case key.Matches(msg, f.next):
			return f, huh.NextField
		}
		switch msg.String() {
		case "left":
			f.step(-1)
		case "right":
			f.step(1)
		case "backspace":
			f.backspace()
		default:
			f.typeDigits(msg.Text)
		}
	}
	return f, nil
}

// View implements huh.Field.
func (f *iconField) View() string {
	theme := f.theme
	if theme == nil {
		theme = huh.ThemeFunc(huh.ThemeCharm)
	}
	styles := theme.Theme(true).Blurred
	if f.focused {
		styles = theme.Theme(true).Focused
	}
	width := max(f.width-styles.Base.GetHorizontalFrameSize(), 1)
	textWidth := width
	showPreview := f.preview()
	if showPreview {
		textWidth = max(width-previewCols-2, 1)
	}

	name := "None"
	if id := f.id(); id >= 0 {
		name = "Not an original icon"
		if icon, ok := usericon.Lookup(id); ok {
			name = icon.Label()
		}
	}
	left, right := styles.PrevIndicator.String(), styles.NextIndicator.String()
	name = ansi.Truncate(name, max(textWidth-lipgloss.Width(left)-lipgloss.Width(right), 1), "…")
	cursor := ""
	if f.focused && f.typing {
		cursor = styles.TextInput.Cursor.Render("▏")
	}
	value := lipgloss.JoinVertical(lipgloss.Left,
		left+styles.SelectedOption.Render(name)+right,
		styles.Description.Render("Icon ID "+*f.value)+cursor,
	)
	if showPreview {
		value = lipgloss.JoinHorizontal(lipgloss.Top, iconPreviewMarkRows(), "  ", value)
	}
	return styles.Base.Width(f.width).Height(f.height).Render(lipgloss.JoinVertical(lipgloss.Left,
		styles.Title.Render("Icon"),
		styles.Description.Render(ansi.Wrap("←/→ to choose, space to browse, or type an ID.", width, "")),
		value,
	))
}

// Focus implements huh.Field.
func (f *iconField) Focus() tea.Cmd {
	f.focused, f.typing = true, false
	return nil
}

// Blur implements huh.Field.
func (f *iconField) Blur() tea.Cmd {
	f.focused, f.typing = false, false
	return nil
}

// Error implements huh.Field.
func (f *iconField) Error() error { return nil }

// Run implements huh.Field.
func (f *iconField) Run() error { return huh.Run(f) }

// RunAccessible implements huh.Field. The client doesn't use huh's
// accessible mode.
func (f *iconField) RunAccessible(io.Writer, io.Reader) error { return nil }

// Skip implements huh.Field.
func (f *iconField) Skip() bool { return false }

// Zoom implements huh.Field.
func (f *iconField) Zoom() bool { return false }

// KeyBinds implements huh.Field.
func (f *iconField) KeyBinds() []key.Binding { return []key.Binding{f.prev, f.next} }

// WithTheme implements huh.Field.
func (f *iconField) WithTheme(theme huh.Theme) huh.Field {
	f.theme = theme
	return f
}

// WithKeyMap implements huh.Field.
func (f *iconField) WithKeyMap(k *huh.KeyMap) huh.Field {
	f.next, f.prev = k.Input.Next, k.Input.Prev
	return f
}

// WithWidth implements huh.Field.
func (f *iconField) WithWidth(width int) huh.Field {
	f.width = width
	return f
}

// WithHeight implements huh.Field.
func (f *iconField) WithHeight(height int) huh.Field {
	f.height = height
	return f
}

// WithPosition implements huh.Field.
func (f *iconField) WithPosition(p huh.FieldPosition) huh.Field {
	f.prev.SetEnabled(!p.IsFirst())
	f.next.SetEnabled(!p.IsLast())
	return f
}

// GetKey implements huh.Field.
func (f *iconField) GetKey() string { return "iconID" }

// GetValue implements huh.Field.
func (f *iconField) GetValue() any { return *f.value }

// iconPreviewMarkRows is the marks that keep the cells of an icon's picture.
func iconPreviewMarkRows() string {
	marks := make([]string, previewRows)
	for i, mark := range iconPreviewMarks {
		marks[i] = strings.Repeat(mark, previewCols)
	}
	return strings.Join(marks, "\n")
}

// iconPreviewView is a view of a rendered panel with the picture of an icon
// where the panel has marks for it. A negative id leaves the cells blank.
func (m *Model) iconPreviewView(panel string, id int) tea.View {
	panel, x, y, rows := placeIconPreview(panel)
	view := tea.NewView(panel)
	if id >= 0 && rows[0] < rows[1] {
		img := m.iconImage(id, previewCols, previewRows, 1)
		img.X, img.Y = x, y
		if rows[1]-rows[0] < previewRows {
			clip := image.Rect(x, rows[0], x+previewCols, rows[1])
			img.Clip = &clip
		}
		view.Images = []tea.Image{img}
	}
	return view
}

// placeIconPreview finds the cells kept for an icon's picture in a
// rendered view. It returns the view with them blanked, and the picture's
// position. A scrolled form may show only some of the picture's rows; clip is
// the visible part, and is empty when none is.
func placeIconPreview(view string) (blanked string, x, y int, clip [2]int) {
	lines := strings.Split(view, "\n")
	for n, line := range lines {
		for row, mark := range iconPreviewMarks {
			at := strings.Index(line, mark)
			if at < 0 {
				continue
			}
			x, y = ansi.StringWidth(line[:at]), n-row
			if clip[0] == clip[1] {
				clip[0] = n
			}
			clip[1] = n + 1
			lines[n] = strings.ReplaceAll(line, mark, " ")
		}
	}
	return strings.Join(lines, "\n"), x, y, clip
}
