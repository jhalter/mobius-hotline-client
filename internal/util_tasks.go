package internal

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Task tracking for file downloads
type TaskStatus int

const (
	TaskPending TaskStatus = iota
	TaskActive
	TaskCompleted
	TaskFailed
	TaskCancelled // by the user
)

type Task struct {
	ID               string
	FileName         string
	FilePath         []string
	Status           TaskStatus
	TotalBytes       int64
	TransferredBytes int64
	StartTime        time.Time
	EndTime          time.Time
	Speed            float64 // bytes per second
	LastUpdate       time.Time
	LastBytes        int64
	Error            error
	LocalPath        string
	Upload           bool

	// Folder transfers
	IsFolder       bool
	TotalItems     int
	CompletedItems int
	uploadItems    []folderUploadItem

	// SessionID is the session whose server the transfer is with.
	SessionID string
	// refNum is the server's reference number for a download, once hasRefNum.
	refNum    [4]byte
	hasRefNum bool
	// QueuePosition is a download's place in the server's queue, from 1, or
	// 0 when it is not waiting there. start begins it when its turn comes.
	QueuePosition int
	start         tea.Cmd
	// stop interrupts a transfer that has started.
	stop context.CancelFunc
}

// DisplayName is the task's file name as it should be shown. FileName keeps
// the server's bytes, which may be Mac Roman, for requests and local paths.
func (t *Task) DisplayName() string {
	return hotlineText([]byte(t.FileName))
}

// savedIn is the folder a finished download is in, with the home folder as
// ~, or "" if there is none to name.
func (t *Task) savedIn() string {
	if t.Upload || t.LocalPath == "" {
		return ""
	}
	dir := filepath.Dir(t.LocalPath)
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if rest, ok := strings.CutPrefix(dir, home); ok && (rest == "" || rest[0] == filepath.Separator) {
			dir = "~" + rest
		}
	}
	return singleLineText(dir)
}

type TaskManager struct {
	mu    sync.RWMutex
	tasks map[string]*Task
	order []string // chronological order
}

func NewTaskManager() *TaskManager {
	return &TaskManager{
		tasks: make(map[string]*Task),
		order: make([]string, 0),
	}
}

func (tm *TaskManager) Add(task *Task) {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	tm.tasks[task.ID] = task
	tm.order = append(tm.order, task.ID)
}

func (tm *TaskManager) Get(id string) *Task {
	tm.mu.RLock()
	defer tm.mu.RUnlock()
	return tm.tasks[id]
}

func (tm *TaskManager) GetActive() []*Task {
	tm.mu.RLock()
	defer tm.mu.RUnlock()

	var active []*Task
	for _, id := range tm.order {
		task := tm.tasks[id]
		if task.Status == TaskActive || task.Status == TaskPending {
			active = append(active, task)
		}
	}
	return active
}

func (tm *TaskManager) GetCompleted(limit int) []*Task {
	tm.mu.RLock()
	defer tm.mu.RUnlock()

	var completed []*Task
	// Reverse chronological order
	for i := len(tm.order) - 1; i >= 0 && len(completed) < limit; i-- {
		task := tm.tasks[tm.order[i]]
		if task.Status == TaskCompleted || task.Status == TaskFailed || task.Status == TaskCancelled {
			completed = append(completed, task)
		}
	}
	return completed
}
