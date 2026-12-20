package internal

import (
	"testing"
	"time"

	"charm.land/lipgloss/v2"
)

func TestTransfersBoxKeepsItsHeightWhileTheSpeedChanges(t *testing.T) {
	m := newTestModel(t)
	task := &Task{ID: "folder", FileName: "Katamari Wallpapers", IsFolder: true, Status: TaskActive, TotalBytes: 1000}
	m.taskManager.Add(task)
	m.taskProgress[task.ID] = newTaskProgress(20)

	task.Speed = 0
	unknown := lipgloss.Height(m.renderTaskWidget(40))
	task.Speed = 2048
	known := lipgloss.Height(m.renderTaskWidget(40))
	if unknown != known {
		t.Fatalf("transfers box is %d rows with no speed and %d with one", unknown, known)
	}
}

func TestFileBoundaryReportsDoNotZeroTheSpeed(t *testing.T) {
	m := newTestModel(t)
	task := &Task{ID: "folder", IsFolder: true, Status: TaskActive, TotalBytes: 10000,
		LastBytes: 0, LastUpdate: time.Now().Add(-time.Second)}
	m.taskManager.Add(task)

	_, _ = m.handleTaskProgressMsg(taskProgressMsg{taskID: task.ID, bytes: 4000, items: 1})
	if task.Speed <= 0 {
		t.Fatalf("speed after a second of transfer = %v", task.Speed)
	}
	speed := task.Speed
	// The next file starts straight away, with no new bytes.
	_, _ = m.handleTaskProgressMsg(taskProgressMsg{taskID: task.ID, bytes: 4000, items: 2})
	if task.Speed != speed {
		t.Fatalf("a file boundary moved the speed from %v to %v", speed, task.Speed)
	}
}
