package internal

import (
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/progress"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// Messages sent from TasksScreen to parent

// TasksCancelledMsg signals user wants to close tasks screen
type TasksCancelledMsg struct{}

// TaskCancelRequestedMsg asks for a transfer to be cancelled.
type TaskCancelRequestedMsg struct {
	TaskID string
}

// tasksScreenKeyMap defines key bindings for the tasks screen help display
type tasksScreenKeyMap struct {
	Select key.Binding
	Cancel key.Binding
	Back   key.Binding
}

func (k tasksScreenKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Select, k.Cancel, k.Back}
}

func (k tasksScreenKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{{k.Select, k.Cancel, k.Back}}
}

// TasksScreen is a self-contained BubbleTea model for viewing download/upload tasks
type TasksScreen struct {
	width, height int
	model         *Model
	help          help.Model
	keys          tasksScreenKeyMap
	bar           progress.Model // renders each task's progress statically

	// The selected active transfer, and where it was in the list, which the
	// selection keeps to once that transfer finishes.
	selectedID    string
	selectedIndex int
}

// NewTasksScreen creates a new tasks screen
func NewTasksScreen(m *Model) *TasksScreen {
	keys := tasksScreenKeyMap{
		Select: key.NewBinding(
			key.WithKeys("up", "down", "k", "j"),
			key.WithHelp("↑/↓", "select"),
		),
		Cancel: key.NewBinding(
			key.WithKeys("x"),
			key.WithHelp("x", "cancel transfer"),
		),
		Back: key.NewBinding(
			key.WithKeys("esc"),
			key.WithHelp("esc", "close"),
		),
	}

	return &TasksScreen{
		width:  m.width,
		height: m.height,
		model:  m,
		help:   style.NewHelp(),
		keys:   keys,
		bar:    newTaskProgress(40),
	}
}

// Init implements tea.Model
func (s *TasksScreen) Init() tea.Cmd {
	return nil
}

// Update implements ScreenModel
func (s *TasksScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.SetSize(msg.Width, msg.Height)
		return s, nil

	case tea.KeyPressMsg:
		return s.handleKeys(msg)

	case progress.FrameMsg:
		// Handle progress animation updates
		var cmds []tea.Cmd
		for taskID, prog := range s.model.taskProgress {
			updatedModel, cmd := prog.Update(msg)
			s.model.taskProgress[taskID] = updatedModel
			if cmd != nil {
				cmds = append(cmds, cmd)
			}
		}
		return s, tea.Batch(cmds...)
	}

	return s, nil
}

// View implements ScreenModel
func (s *TasksScreen) View() tea.View {
	width := s.contentWidth()
	// Rows inside the frame, less the blank line and help at the bottom.
	rows := max(s.height-subscreenChromeRows-2, 1)
	section := lipgloss.NewStyle().Bold(true).Foreground(style.CurrentTheme.Highlight)
	muted := lipgloss.NewStyle().Foreground(style.CurrentTheme.TextMuted)

	var lines []string
	// add appends a block of lines if they fit, keeping a row free for the
	// note of what did not when reserve is set.
	add := func(block string, reserve bool) bool {
		blockLines := strings.Split(block, "\n")
		free := rows - len(lines)
		if reserve {
			free--
		}
		if len(blockLines) > free {
			return false
		}
		lines = append(lines, blockLines...)
		return true
	}
	// addTasks adds the tasks that fit, then a note of how many did not.
	addTasks := func(blocks []string) {
		for i, block := range blocks {
			if !add(block, i < len(blocks)-1) {
				add(muted.Render(fmt.Sprintf("+%d more", len(blocks)-i)), false)
				return
			}
		}
	}

	activeTasks := s.model.taskManager.GetActive()
	if len(activeTasks) > 0 {
		add(section.Render("Active Transfers")+"\n", false)
		selected := s.selection(activeTasks)
		blocks := make([]string, len(activeTasks))
		for i, task := range activeTasks {
			marker := "  "
			if i == selected {
				marker = lipgloss.NewStyle().Foreground(style.CurrentTheme.Accent).Render("❯ ")
			}
			blocks[i] = lipgloss.JoinHorizontal(lipgloss.Top, marker, s.renderTask(task, width-2)) + "\n"
		}
		first := firstVisibleBlock(blocks, selected, rows-len(lines))
		if first > 0 {
			add(muted.Render(fmt.Sprintf("↑ %d more", first)), false)
		}
		addTasks(blocks[first:])
	} else {
		add(muted.Render("No active transfers")+"\n", false)
	}

	if completedTasks := s.model.taskManager.GetCompleted(10); len(completedTasks) > 0 && add("\n"+section.Render("Recently Completed")+"\n", true) {
		blocks := make([]string, len(completedTasks))
		for i, task := range completedTasks {
			blocks[i] = s.renderCompletedTask(task, width)
		}
		addTasks(blocks)
	}

	keys := s.keys
	keys.Select.SetEnabled(len(activeTasks) > 1)
	keys.Cancel.SetEnabled(len(activeTasks) > 0)
	content := strings.Join(lines, "\n") + "\n\n" + s.help.View(keys)
	return tea.NewView(style.RenderSubscreen(s.width, s.height, "Transfers", content))
}

// selection is the index of the selected transfer in active.
func (s *TasksScreen) selection(active []*Task) int {
	for i, task := range active {
		if task.ID == s.selectedID {
			return i
		}
	}
	return max(min(s.selectedIndex, len(active)-1), 0)
}

// moveSelection selects the transfer delta places down the list.
func (s *TasksScreen) moveSelection(delta int) {
	active := s.model.taskManager.GetActive()
	if len(active) == 0 {
		return
	}
	s.selectedIndex = max(min(s.selection(active)+delta, len(active)-1), 0)
	s.selectedID = active[s.selectedIndex].ID
}

// firstVisibleBlock is the first block to show so that the selected one fits
// in rows, along with the notes of how many are left out above and below.
func firstVisibleBlock(blocks []string, selected, rows int) int {
	used := 0
	for i := selected; i >= 0; i-- {
		used += lipgloss.Height(blocks[i])
		notes := 0
		if i > 0 {
			notes++
		}
		if selected < len(blocks)-1 {
			notes++
		}
		if used+notes > rows {
			return min(i+1, selected)
		}
	}
	return 0
}

// contentWidth is the width of the transfer list.
func (s *TasksScreen) contentWidth() int {
	return max(min(s.width-subscreenSideMargin, 100), 20)
}

// SetSize updates dimensions
func (s *TasksScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
}

// handleKeys handles keyboard input
func (s *TasksScreen) handleKeys(msg tea.KeyPressMsg) (ScreenModel, tea.Cmd) {
	switch msg.String() {
	case "esc":
		return s, func() tea.Msg { return TasksCancelledMsg{} }
	case "up", "k":
		s.moveSelection(-1)
	case "down", "j":
		s.moveSelection(1)
	case "x":
		s.moveSelection(0) // hold the place of the transfer that is leaving
		if active := s.model.taskManager.GetActive(); len(active) > 0 {
			taskID := s.selectedID
			return s, func() tea.Msg { return TaskCancelRequestedMsg{TaskID: taskID} }
		}
	}
	return s, nil
}

// renderTask renders an active task with progress bar
func (s *TasksScreen) renderTask(task *Task, width int) string {
	var b strings.Builder

	// File name
	highlightStyle := lipgloss.NewStyle().Bold(true).Foreground(style.CurrentTheme.Highlight)
	b.WriteString(highlightStyle.Render(ansi.Truncate(task.DisplayName(), width, "…")))
	b.WriteString("\n")

	if task.QueuePosition > 0 {
		b.WriteString(lipgloss.NewStyle().Foreground(style.CurrentTheme.TextMuted).Render(
			ansi.Truncate(fmt.Sprintf("Waiting • number %d in the server's queue", task.QueuePosition), width, "…")))
		return b.String()
	}

	// Progress bar
	prog := 0.0
	if task.TotalBytes > 0 {
		prog = min(float64(task.TransferredBytes)/float64(task.TotalBytes), 1)
	}
	bar := s.bar // a copy, sized to the list
	bar.SetWidth(min(40, width))
	b.WriteString(bar.ViewAs(prog))
	b.WriteString("\n")

	// Stats
	pct := int(prog * 100)
	if pct > 100 {
		pct = 100
	}
	transferred := formatBytes(task.TransferredBytes)
	total := formatBytes(task.TotalBytes)

	// Speed is calculated when progress messages are applied in Model.Update.
	speed := formatBytes(int64(task.Speed)) + "/s"

	var eta string
	if task.Speed > 0 {
		remaining := task.TotalBytes - task.TransferredBytes
		if remaining < 0 {
			remaining = 0
		}
		etaSeconds := float64(remaining) / task.Speed
		eta = formatDuration(time.Duration(etaSeconds) * time.Second)
	} else {
		eta = "--:--"
	}

	mutedStyle := lipgloss.NewStyle().Foreground(style.CurrentTheme.TextMuted)
	stats := fmt.Sprintf("%d%% • %s / %s • %s • ETA: %s", pct, transferred, total, speed, eta)
	if task.IsFolder {
		stats += fmt.Sprintf(" • %d / %d items", task.CompletedItems, task.TotalItems)
	}
	b.WriteString(mutedStyle.Render(ansi.Truncate(stats, width, "…")))

	return b.String()
}

// renderCompletedTask renders a completed task on one line, width wide at
// most.
func (s *TasksScreen) renderCompletedTask(task *Task, width int) string {
	var icon, status string

	successStyle := lipgloss.NewStyle().Foreground(style.CurrentTheme.Success)
	errorStyle := lipgloss.NewStyle().Foreground(style.CurrentTheme.Error)
	mutedStyle := lipgloss.NewStyle().Foreground(style.CurrentTheme.TextMuted)

	switch task.Status {
	case TaskCompleted:
		icon = successStyle.Render("✓")
		duration := task.EndTime.Sub(task.StartTime)
		status = fmt.Sprintf("%s • %s", formatBytes(task.TotalBytes), formatDuration(duration))
		if task.IsFolder {
			status = fmt.Sprintf("%d items • %s", task.TotalItems, status)
		}
		if dir := task.savedIn(); dir != "" {
			status += " • " + dir
		}
	case TaskCancelled:
		icon, status = mutedStyle.Render("–"), "Cancelled"
	default:
		icon = errorStyle.Render("✗")
		if task.Error != nil {
			status = task.Error.Error()
		} else {
			status = "Failed"
		}
	}

	// The status keeps its room; a long name is cut short first.
	status = ansi.Truncate(status, max(width/2, width-2-lipgloss.Width(task.DisplayName())-2), "…")
	name := ansi.Truncate(task.DisplayName(), max(width-2-2-lipgloss.Width(status), 1), "…")
	return fmt.Sprintf("%s %s  %s", icon, name, mutedStyle.Render(status))
}

// restyle takes on the current theme after it changes.
func (s *TasksScreen) restyle() {
	s.help.Styles = style.HelpStyles
	s.bar = newTaskProgress(s.bar.Width())
}
