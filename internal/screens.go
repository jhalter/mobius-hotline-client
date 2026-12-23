package internal

import (
	"encoding/binary"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// renderTaskWidget renders the transfers box, width columns wide with its
// border, or nothing when there are no transfers to show.
func (m *Model) renderTaskWidget(width int) string {
	// Get active tasks first, then completed to fill remaining slots
	activeTasks := m.taskManager.GetActive()
	completedTasks := m.taskManager.GetCompleted(3)

	// Combine: active tasks first, then completed
	var displayTasks []*Task
	displayTasks = append(displayTasks, activeTasks...)

	// Fill remaining slots with completed tasks
	remaining := 3 - len(activeTasks)
	if remaining > 0 && len(completedTasks) > 0 {
		for i := 0; i < remaining && i < len(completedTasks); i++ {
			displayTasks = append(displayTasks, completedTasks[i])
		}
	}

	// Limit to 3 tasks maximum
	if len(displayTasks) > 3 {
		displayTasks = displayTasks[:3]
	}

	if len(displayTasks) == 0 {
		return ""
	}

	// The border and padding take four columns.
	inner := max(width-4, 8)
	var content strings.Builder
	content.WriteString(style.GradientTitle("Transfers"))
	for _, task := range displayTasks {
		content.WriteString("\n")
		content.WriteString(m.renderCompactTask(task, inner))
	}

	return style.TaskWidgetStyle.Width(width).Render(content.String())
}

// renderCompactTask renders a task for the transfers box, width columns wide.
func (m *Model) renderCompactTask(task *Task, width int) string {
	var lines []string

	// Line 1: Filename (truncated) + status/percentage: the name, a space,
	// then a four-column status.
	fileName := ansi.Truncate(task.DisplayName(), width-5, "…")

	var statusStr string
	switch task.Status {
	case TaskActive:
		percent := 0
		if task.TotalBytes > 0 {
			percent = int((float64(task.TransferredBytes) / float64(task.TotalBytes)) * 100)
		}
		statusStr = style.TaskActiveStyle.Render(fmt.Sprintf("%3d%%", percent))
	case TaskCompleted:
		statusStr = style.TaskCompleteStyle.Render("   ✓")
	case TaskFailed:
		statusStr = style.TaskFailedStyle.Render("   ✗")
	case TaskCancelled:
		statusStr = lipgloss.NewStyle().Foreground(style.CurrentTheme.TextMuted).Render("   –")
	case TaskPending:
		waiting := "…"
		if task.QueuePosition > 0 && task.QueuePosition < 1000 {
			waiting = fmt.Sprintf("#%d", task.QueuePosition)
		}
		statusStr = lipgloss.NewStyle().Foreground(style.CurrentTheme.TextMuted).Render(fmt.Sprintf("%4s", waiting))
	}

	line1 := lipgloss.NewStyle().Width(width-4).Render(fileName) + statusStr
	lines = append(lines, line1)

	// Line 2: Progress bar (only for active tasks)
	if task.Status == TaskActive {
		if prog, ok := m.taskProgress[task.ID]; ok {
			prog.SetWidth(width) // a copy, sized to this box
			lines = append(lines, prog.View())
		}
	}

	// Line 3: Speed (only for active tasks). The line stays while the
	// speed is unknown, so the box keeps its height.
	if task.Status == TaskActive {
		speedStr := "…"
		if task.Speed > 0 {
			speedStr = formatSpeed(task.Speed)
		}
		lines = append(lines, lipgloss.NewStyle().
			Foreground(style.CurrentTheme.TextMuted).
			Render(speedStr))
	}

	return strings.Join(lines, "\n")
}

// encodeNewsPath encodes a news path into bytes for the FieldNewsPath field
func encodeNewsPath(path []string) []byte {
	if len(path) == 0 {
		return []byte{}
	}

	// Format: [2 bytes count][1 byte len][name]...
	var buf []byte
	countBytes := make([]byte, 2)
	binary.BigEndian.PutUint16(countBytes, uint16(len(path)))
	buf = append(buf, countBytes...)

	for _, name := range path {
		buf = append(buf, 0, 0)
		// Add length byte
		buf = append(buf, byte(len(name)))
		// Add name
		buf = append(buf, []byte(name)...)
	}

	return buf
}

func formatBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

func formatDuration(d time.Duration) string {
	d = d.Round(time.Second)
	h := d / time.Hour
	d -= h * time.Hour
	m := d / time.Minute
	d -= m * time.Minute
	s := d / time.Second

	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

// Rows a subscreen's frame takes around its content: the border, with the
// title set into it, the padding, and the margin around the panel.
const subscreenChromeRows = 4 + style.SubscreenMarginRows

// subscreenSideMargin is the columns a subscreen keeps clear of the window's
// edges: its border and padding, and a margin outside them.
const subscreenSideMargin = 8

// formFit keeps a huh form inside the screen that shows it: no wider than the
// screen allows, and, when the screen is too short for its fields, only as
// tall as the screen allows, scrolling to the focused field.
type formFit struct {
	maxWidth   int // the form's width when the screen has room
	height     int // the form's own height, measured when it was built
	chromeRows int // rows the screen draws around the form
}

// newFormFit measures form, built maxWidth wide, for a screen that draws
// chromeRows rows around it.
func newFormFit(form *huh.Form, maxWidth, chromeRows int) formFit {
	return formFit{maxWidth: maxWidth, height: formHeight(form), chromeRows: chromeRows}
}

// formHeight is the height form needs to show all of its fields: the least
// height at which it shows every line it shows when given plenty of room.
// The form's own height can't be trusted for this. Huh measures a group when
// the group is made, before the form's width wraps its fields' text, so the
// form can come out a row or two short and cut off its last field.
func formHeight(form *huh.Form) int {
	natural := lipgloss.Height(form.View())
	const slack = 20
	all := visibleLines(form.WithHeight(natural + slack).View())
	for h := max(natural-2, 1); h < natural+slack; h++ {
		if visibleLines(form.WithHeight(h).View()) == all {
			return h
		}
	}
	return natural
}

// visibleLines is the text of a view's non-blank lines, without styling.
func visibleLines(view string) string {
	var lines []string
	for _, line := range strings.Split(ansi.Strip(view), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

// apply sizes form for a width × height screen.
func (f formFit) apply(form *huh.Form, width, height int) *huh.Form {
	target := max(min(f.height, height-f.chromeRows-style.SubscreenMarginRows), 3)
	form = form.
		WithWidth(max(min(f.maxWidth, width-subscreenSideMargin), 20)).
		WithHeight(target)
	// A form draws a little more than the height it is given, such as the
	// line for errors; take that from the fields too.
	if extra := lipgloss.Height(form.View()) - target; extra > 0 {
		form = form.WithHeight(max(target-extra, 1))
	}
	return form
}

// scrollingPanel lays out a subscreen that scrolls: the viewport, then a
// blank line and the help, with how far down the viewport is beside it.
func scrollingPanel(vp viewport.Model, help string) string {
	return lipgloss.JoinVertical(lipgloss.Left,
		vp.View(),
		"",
		help+"  "+fmt.Sprintf("%3.f%%", vp.ScrollPercent()*100),
	)
}

// layoutScrollingPanel sizes the viewport and help of a scrollingPanel for a
// width × height screen. The help takes more rows while it shows every key.
func layoutScrollingPanel(vp *viewport.Model, h *help.Model, keys help.KeyMap, width, height int) {
	contentWidth := max(width-10, 20)
	// The help shares its row with the scroll percentage.
	h.SetWidth(contentWidth - 6)
	helpRows := lipgloss.Height(h.View(keys))
	vp.SetWidth(contentWidth)
	vp.SetHeight(max(height-subscreenChromeRows-1-helpRows, 1))
}

// subscreenListSize is the size of a list drawn inside RenderSubscreen on a
// screen of the given size.
func subscreenListSize(width, height int) (int, int) {
	return max(width-10, 0), max(height-9, 0)
}

// newFormKeyMap is the keys every form starts from. Huh quits a form on
// ctrl+c, which leaves it blank and deaf on screen; here esc closes forms and
// ctrl+q quits.
func newFormKeyMap() *huh.KeyMap {
	km := huh.NewDefaultKeyMap()
	km.Quit.SetEnabled(false)
	return km
}

// newFormConfirm starts a confirm field for a form. Huh centers a confirm's
// buttons under its title and description, so a field with a long
// description would set its buttons apart from the others; keeping them on
// the left lines every field up.
func newFormConfirm() *huh.Confirm {
	return huh.NewConfirm().WithButtonAlignment(lipgloss.Left)
}

// listOwnsKey reports whether a key goes to the list rather than to its
// screen: every key while a filter is being typed, and esc while a filter is
// applied, which clears it.
func listOwnsKey(l list.Model, msg tea.KeyPressMsg) bool {
	switch l.FilterState() {
	case list.Filtering:
		return true
	case list.FilterApplied:
		return msg.String() == "esc"
	}
	return false
}

// setListItems replaces a list's items. A filter that is on is applied to
// them at once; left to a command, it would show nothing until that ran.
func setListItems(l *list.Model, items []list.Item) {
	if filter := l.SetItems(items); filter != nil {
		*l, _ = l.Update(filter())
	}
}
