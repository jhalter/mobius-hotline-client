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
	activeTasks := s.model.taskManager.GetActive()
	completedTasks := s.model.taskManager.GetCompleted(10)

	var b strings.Builder

	// Active section
	if len(activeTasks) > 0 {
		sectionStyle := lipgloss.NewStyle().Bold(true).Foreground(style.CurrentTheme.Highlight)
		b.WriteString(sectionStyle.Render("Active Downloads"))
		b.WriteString("\n\n")

		for _, task := range activeTasks {
			b.WriteString(s.renderTask(task))
			b.WriteString("\n\n")
		}
	} else {
		mutedStyle := lipgloss.NewStyle().Foreground(style.CurrentTheme.TextMuted)
		b.WriteString(mutedStyle.Render("No active downloads"))
		b.WriteString("\n\n")
	}

	// Completed section
	if len(completedTasks) > 0 {
		b.WriteString("\n")
		sectionStyle := lipgloss.NewStyle().Bold(true).Foreground(style.CurrentTheme.Highlight)
		b.WriteString(sectionStyle.Render("Recent Completed"))
		b.WriteString("\n\n")

		for _, task := range completedTasks {
			b.WriteString(s.renderCompletedTask(task))
			b.WriteString("\n")
		}
	}

	// Help
	b.WriteString("\n")
	b.WriteString(s.help.View(s.keys))

	return tea.NewView(style.RenderSubscreen(s.width, s.height, "Tasks", b.String()))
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
func (s *TasksScreen) renderTask(task *Task) string {
	var b strings.Builder

	// File name
	highlightStyle := lipgloss.NewStyle().Bold(true).Foreground(style.CurrentTheme.Highlight)
	b.WriteString(highlightStyle.Render(task.DisplayName()))
	b.WriteString("\n")

	// Progress bar
	prog := 0.0
	if task.TotalBytes > 0 {
		prog = min(float64(task.TransferredBytes)/float64(task.TotalBytes), 1)
	}
	b.WriteString(s.bar.ViewAs(prog))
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
	b.WriteString(mutedStyle.Render(stats))

	return b.String()
}

// renderCompletedTask renders a completed task
func (s *TasksScreen) renderCompletedTask(task *Task) string {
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

	return fmt.Sprintf("%s %s  %s", icon, task.DisplayName(), mutedStyle.Render(status))
}

// restyle takes on the current theme after it changes.
func (s *TasksScreen) restyle() {
	s.help.Styles = style.HelpStyles
	s.bar = newTaskProgress(s.bar.Width())
}
