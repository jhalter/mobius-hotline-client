package internal

import (
	"fmt"
	"sync"
	"testing"
)

func TestTaskManagerFiltersAndOrdersTasks(t *testing.T) {
	tm := NewTaskManager()
	tm.Add(&Task{ID: "active", Status: TaskActive})
	tm.Add(&Task{ID: "complete", Status: TaskCompleted})
	tm.Add(&Task{ID: "failed", Status: TaskFailed})
	tm.Add(&Task{ID: "pending", Status: TaskPending})

	active := tm.GetActive()
	if len(active) != 2 || active[0].ID != "active" || active[1].ID != "pending" {
		t.Fatalf("GetActive() = %#v, want active then pending", active)
	}

	completed := tm.GetCompleted(2)
	if len(completed) != 2 || completed[0].ID != "failed" || completed[1].ID != "complete" {
		t.Fatalf("GetCompleted(2) = %#v, want failed then complete", completed)
	}
	if got := tm.Get("missing"); got != nil {
		t.Fatalf("Get(missing) = %#v, want nil", got)
	}
}

func TestTaskManagerSupportsConcurrentAddsAndReads(t *testing.T) {
	tm := NewTaskManager()
	var wg sync.WaitGroup

	for i := 0; i < 20; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			id := fmt.Sprintf("task-%d", i)
			tm.Add(&Task{ID: id, Status: TaskPending})
			_ = tm.Get(id)
			_ = tm.GetActive()
		}()
	}
	wg.Wait()

	if got := len(tm.GetActive()); got != 20 {
		t.Fatalf("active task count = %d, want 20", got)
	}
}
