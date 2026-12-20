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

// tasksScreenKeyMap defines key bindings for the tasks screen help display
type tasksScreenKeyMap struct {
	Back key.Binding
}

func (k tasksScreenKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.Back}
}

func (k tasksScreenKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{{k.Back}}
}

// TasksScreen is a self-contained BubbleTea model for viewing download/upload tasks
type TasksScreen struct {
	width, height int
	model         *Model
	help          help.Model
	keys          tasksScreenKeyMap
	bar           progress.Model // renders each task's progress statically
}

// NewTasksScreen creates a new tasks screen
func NewTasksScreen(m *Model) *TasksScreen {
	keys := tasksScreenKeyMap{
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
		blocks := make([]string, len(activeTasks))
		for i, task := range activeTasks {
			blocks[i] = s.renderTask(task, width) + "\n"
		}
		addTasks(blocks)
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

	content := strings.Join(lines, "\n") + "\n\n" + s.help.View(s.keys)
	return tea.NewView(style.RenderSubscreen(s.width, s.height, "Transfers", content))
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

	if task.Status == TaskCompleted {
		icon = successStyle.Render("✓")
		duration := task.EndTime.Sub(task.StartTime)
		status = fmt.Sprintf("%s • %s", formatBytes(task.TotalBytes), formatDuration(duration))
		if task.IsFolder {
			status = fmt.Sprintf("%d items • %s", task.TotalItems, status)
		}
	} else {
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
