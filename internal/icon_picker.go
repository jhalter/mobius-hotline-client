package internal

import (
	"fmt"
	"image"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/mobius-hotline-client/internal/style"
	"github.com/jhalter/mobius-hotline-client/internal/usericon"
)

// The icon picker's grid. Neighboring tiles share the cells between them,
// where the frame of the selected one goes.
const (
	iconPickerMaxCols = 12
	iconPickerMaxRows = 8
	// iconPickerChromeRows is the search line, the selected icon's name, a
	// blank line and the help.
	iconPickerChromeRows = 4
	iconTileGapX         = 2 // a column of frame on each side
	iconTileGapY         = 1 // a row of frame, shared with the tile below
)

type iconPickerKeyMap struct {
	Move   key.Binding
	Search key.Binding
	Choose key.Binding
	Back   key.Binding
}

func (k iconPickerKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Move, k.Search, k.Choose, k.Back}
}

func (k iconPickerKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{k.ShortHelp()}
}

// iconPicker is the settings screen's grid of every original icon. Typing
// searches them.
type iconPicker struct {
	model         *Model
	width, height int
	search        textinput.Model
	help          help.Model
	keys          iconPickerKeyMap

	icons      []usericon.Icon // the ones that match the search
	selected   int             // index in icons
	top        int             // first row of the grid on screen
	cols, rows int             // tiles on screen
	tile       image.Point     // size of a tile's icon, in cells
}

// iconPickerResult is what a key press or click in the picker led to.
type iconPickerResult int

const (
	iconPickerOpen   iconPickerResult = iota // still choosing
	iconPickerChosen                         // the selected icon was chosen
	iconPickerClosed                         // left without choosing
)

func newIconPicker(m *Model, id, width, height int) *iconPicker {
	search := textinput.New()
	search.Placeholder = "Type to search by name or ID"
	search.Prompt = "❯ "
	search.CharLimit = 32
	styleChatInput(&search)
	search.Focus()
	p := &iconPicker{
		model:  m,
		search: search,
		help:   style.NewHelp(),
		keys: iconPickerKeyMap{
			Move:   key.NewBinding(key.WithKeys("up", "down", "left", "right"), key.WithHelp("↑/↓/←/→", "move")),
			Search: key.NewBinding(key.WithKeys("type"), key.WithHelp("type", "search")),
			Choose: key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "choose")),
			Back:   key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back")),
		},
		icons: usericon.All(),
	}
	p.selectID(id)
	p.setSize(width, height)
	// Start with the current icon in the middle, among its neighbors.
	p.top = max(p.selected/p.cols-p.rows/2, 0)
	p.scrollToSelected()
	return p
}

// setSize fits the grid to the window.
func (p *iconPicker) setSize(width, height int) {
	p.width, p.height = width, height
	innerWidth := max(width-style.SubScreenStyle.GetHorizontalFrameSize(), 1)
	innerHeight := height - style.SubScreenStyle.GetVerticalFrameSize() - style.SubscreenMarginRows
	gridRows := innerHeight - iconPickerChromeRows

	p.tile = image.Pt(previewCols, previewRows)
	if !p.model.terminalDrawsImages() {
		// Half blocks draw two pixels a cell, so an icon needs more of them.
		p.tile = image.Pt(16, 8)
		if gridRows < p.tile.Y+2*iconTileGapY {
			p.tile = image.Pt(8, 4)
		}
	}
	p.cols = min(max(innerWidth/(p.tile.X+iconTileGapX), 1), iconPickerMaxCols)
	p.rows = min(max((gridRows-iconTileGapY)/(p.tile.Y+iconTileGapY), 1), iconPickerMaxRows)
	p.search.SetWidth(max(p.gridSize().X-4, 1))
	p.help.SetWidth(innerWidth)
	p.scrollToSelected()
}

// gridSize is the grid's size in cells.
func (p *iconPicker) gridSize() image.Point {
	return image.Pt(p.cols*(p.tile.X+iconTileGapX), p.rows*(p.tile.Y+iconTileGapY)+iconTileGapY)
}

// tileAt is the box of the tile in a column and row of the grid, with its
// frame, in the grid's own cells.
func (p *iconPicker) tileAt(col, row int) image.Rectangle {
	at := image.Pt(col*(p.tile.X+iconTileGapX), row*(p.tile.Y+iconTileGapY))
	return image.Rectangle{Min: at, Max: at.Add(p.tile).Add(image.Pt(iconTileGapX, 2*iconTileGapY))}
}

func (p *iconPicker) selectID(id int) {
	p.selected = 0
	for i, icon := range p.icons {
		if icon.ID == id {
			p.selected = i
		}
	}
}

// selectedIcon is the icon the frame is on; ok is false when no icons match
// the search.
func (p *iconPicker) selectedIcon() (icon usericon.Icon, ok bool) {
	if p.selected >= len(p.icons) {
		return usericon.Icon{}, false
	}
	return p.icons[p.selected], true
}

// move moves the selection by a number of icons, stopping at the ends.
func (p *iconPicker) move(by int) {
	p.selected = max(min(p.selected+by, len(p.icons)-1), 0)
	p.scrollToSelected()
}

// scrollToSelected scrolls the least that brings the selected icon into view.
func (p *iconPicker) scrollToSelected() {
	row := p.selected / p.cols
	p.top = min(max(p.top, row-p.rows+1), row)
	// Don't leave empty rows at the end when there are icons to fill them.
	lastTop := max((len(p.icons)+p.cols-1)/p.cols-p.rows, 0)
	p.top = min(p.top, lastTop)
}

// updateSearch shows the icons that match the search, keeping the selected
// one if it is among them.
func (p *iconPicker) updateSearch() {
	current, _ := p.selectedIcon()
	query := p.search.Value()
	p.icons = nil
	for _, icon := range usericon.All() {
		if icon.Matches(query) {
			p.icons = append(p.icons, icon)
		}
	}
	p.selectID(current.ID)
	p.scrollToSelected()
}

func (p *iconPicker) update(msg tea.Msg) (iconPickerResult, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		switch msg.String() {
		case "esc":
			if p.search.Value() == "" {
				return iconPickerClosed, nil
			}
			p.search.Reset()
			p.updateSearch()
			return iconPickerOpen, nil
		case "enter":
			if _, ok := p.selectedIcon(); ok {
				return iconPickerChosen, nil
			}
			return iconPickerOpen, nil
		case "left", "shift+tab":
			p.move(-1)
			return iconPickerOpen, nil
		case "right", "tab":
			p.move(1)
			return iconPickerOpen, nil
		case "up":
			if p.selected >= p.cols {
				p.move(-p.cols)
			}
			return iconPickerOpen, nil
		case "down":
			if p.selected/p.cols < (len(p.icons)-1)/p.cols {
				p.move(p.cols)
			}
			return iconPickerOpen, nil
		case "pgup":
			p.move(-p.cols * p.rows)
			return iconPickerOpen, nil
		case "pgdown":
			p.move(p.cols * p.rows)
			return iconPickerOpen, nil
		case "home":
			p.move(-len(p.icons))
			return iconPickerOpen, nil
		case "end":
			p.move(len(p.icons))
			return iconPickerOpen, nil
		}

	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelUp:
			return p.update(tea.KeyPressMsg{Code: tea.KeyUp})
		case tea.MouseWheelDown:
			return p.update(tea.KeyPressMsg{Code: tea.KeyDown})
		}
		return iconPickerOpen, nil

	case tea.MouseClickMsg:
		return p.click(msg), nil
	}

	before := p.search.Value()
	var cmd tea.Cmd
	p.search, cmd = p.search.Update(msg)
	if p.search.Value() != before {
		p.updateSearch()
	}
	return iconPickerOpen, cmd
}

// click selects the icon under the pointer, or chooses it if it is selected.
func (p *iconPicker) click(msg tea.MouseClickMsg) iconPickerResult {
	if msg.Button != tea.MouseLeft {
		return iconPickerOpen
	}
	x, y := p.model.panelOrigin(ScreenSettings, p.view().Content)
	at := image.Pt(msg.X-x, msg.Y-y).Sub(p.gridOrigin())
	for i := p.top * p.cols; i < min((p.top+p.rows)*p.cols, len(p.icons)); i++ {
		tile := p.tileAt(i%p.cols, i/p.cols-p.top)
		tile.Max.Y -= iconTileGapY // the row shared with the tile below
		if !at.In(tile) {
			continue
		}
		if i == p.selected {
			return iconPickerChosen
		}
		p.selected = i
		return iconPickerOpen
	}
	return iconPickerOpen
}

// gridOrigin is where the grid starts in the picker's panel: inside the
// border and padding, below the search line.
func (p *iconPicker) gridOrigin() image.Point {
	frame := style.SubScreenStyle
	return image.Pt(
		frame.GetBorderLeftSize()+frame.GetPaddingLeft(),
		frame.GetBorderTopSize()+frame.GetPaddingTop()+1,
	)
}

// renderGrid draws the frame of the selected tile; the icons go over the
// blanks.
func (p *iconPicker) renderGrid() string {
	size := p.gridSize()
	if len(p.icons) == 0 {
		message := ansi.Truncate(fmt.Sprintf("No icons match “%s”", p.search.Value()), size.X, "…")
		return lipgloss.Place(size.X, size.Y, lipgloss.Center, lipgloss.Center, style.SystemMessageStyle.Render(message))
	}
	lines := make([]string, size.Y)
	for i := range lines {
		lines[i] = strings.Repeat(" ", size.X)
	}
	box := p.tileAt(p.selected%p.cols, p.selected/p.cols-p.top)
	frame := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(style.CurrentTheme.Highlight).
		Render(strings.TrimSuffix(strings.Repeat(strings.Repeat(" ", p.tile.X)+"\n", p.tile.Y), "\n"))
	for i, line := range strings.Split(frame, "\n") {
		lines[box.Min.Y+i] = strings.Repeat(" ", box.Min.X) + line + strings.Repeat(" ", size.X-box.Max.X)
	}
	return strings.Join(lines, "\n")
}

// caption names the selected icon, with how many there are on the right.
func (p *iconPicker) caption() string {
	muted := lipgloss.NewStyle().Foreground(style.CurrentTheme.TextMuted)
	width := p.gridSize().X
	count := ""
	name := ""
	if icon, ok := p.selectedIcon(); ok {
		count = muted.Render(fmt.Sprintf("%d of %d", p.selected+1, len(p.icons)))
		id := ""
		if icon.Name != "" {
			id = muted.Render(fmt.Sprintf("  ID %d", icon.ID))
		}
		label := ansi.Truncate(icon.Label(), max(width-lipgloss.Width(count)-lipgloss.Width(id)-3, 1), "…")
		name = " " + lipgloss.NewStyle().Foreground(style.CurrentTheme.TextColor).Bold(true).Render(label) + id
	}
	gap := max(width-lipgloss.Width(name)-lipgloss.Width(count)-1, 1)
	return ansi.Truncate(name+strings.Repeat(" ", gap)+count, width, "")
}

func (p *iconPicker) view() tea.View {
	content := lipgloss.JoinVertical(lipgloss.Left,
		p.search.View(),
		p.renderGrid(),
		p.caption(),
		"",
		p.help.View(p.keys),
	)
	view := tea.NewView(style.RenderSubscreen(p.width, p.height, "Choose an Icon", content))
	origin := p.gridOrigin()
	for i := p.top * p.cols; i < min((p.top+p.rows)*p.cols, len(p.icons)); i++ {
		img := p.model.iconImage(p.icons[i].ID, p.tile.X, p.tile.Y, 1)
		at := p.tileAt(i%p.cols, i/p.cols-p.top).Min.Add(origin)
		img.X, img.Y = at.X+1, at.Y+1 // inside the frame
		view.Images = append(view.Images, img)
	}
	return view
}

// restyle takes on the current theme after it changes.
func (p *iconPicker) restyle() {
	styleChatInput(&p.search)
	p.help.Styles = style.HelpStyles
}
