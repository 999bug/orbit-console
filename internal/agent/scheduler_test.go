package agent

import (
	"testing"
	"time"

	"orbit-console/internal/shared"
)

func TestSchedulerReplaceKeepsUnchangedEntries(t *testing.T) {
	task := shared.ChangeTask{ID: 1, HostID: 7, Enabled: true, Cron: "@every 1s", Timezone: "UTC"}
	scheduler := NewScheduler(func(shared.ChangeTask) {})
	defer scheduler.Close()
	if err := scheduler.Replace([]shared.ChangeTask{task}); err != nil {
		t.Fatal(err)
	}
	scheduler.mu.Lock()
	first := scheduler.entries[task.ID].instance
	scheduler.mu.Unlock()
	if err := scheduler.Replace([]shared.ChangeTask{task}); err != nil {
		t.Fatal(err)
	}
	scheduler.mu.Lock()
	second := scheduler.entries[task.ID].instance
	scheduler.mu.Unlock()
	if first != second {
		t.Fatal("unchanged task schedule was recreated")
	}

	task.Cron = "@every 2s"
	if err := scheduler.Replace([]shared.ChangeTask{task}); err != nil {
		t.Fatal(err)
	}
	scheduler.mu.Lock()
	third := scheduler.entries[task.ID].instance
	scheduler.mu.Unlock()
	if third == second {
		t.Fatal("changed task schedule was not recreated")
	}
}

func TestSchedulerRunsAndDoesNotReplayOnReplace(t *testing.T) {
	task := shared.ChangeTask{ID: 1, HostID: 7, Enabled: true, Cron: "@every 1s", Timezone: "UTC"}
	firstRuns := make(chan shared.ChangeTask, 1)
	first := NewScheduler(func(task shared.ChangeTask) { firstRuns <- task })
	err := first.Replace([]shared.ChangeTask{
		task,
		{ID: 2, HostID: 7, Enabled: true, Cron: "not a cron", Timezone: "UTC"},
		{ID: 3, HostID: 7, Enabled: true, Cron: "* * * * *", Timezone: "Invalid/Zone"},
		{ID: 4, HostID: 7, Enabled: false, Cron: "@every 1s", Timezone: "UTC"},
	})
	if err == nil {
		t.Fatal("invalid schedules should be reported")
	}
	select {
	case got := <-firstRuns:
		if got.ID != task.ID {
			t.Fatalf("ran task %d, want %d", got.ID, task.ID)
		}
	case <-time.After(3 * time.Second):
		first.Close()
		t.Fatal("enabled task did not run")
	}
	first.Close()

	secondRuns := make(chan shared.ChangeTask, 1)
	second := NewScheduler(func(task shared.ChangeTask) { secondRuns <- task })
	defer second.Close()
	if err := second.Replace([]shared.ChangeTask{task}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-secondRuns:
		t.Fatal("scheduler replayed a missed run immediately after replacement")
	case <-time.After(100 * time.Millisecond):
	}
}
