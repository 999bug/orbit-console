package control

import (
	"path/filepath"
	"testing"

	"orbit-console/internal/shared"
)

func newTaskValidationServer(t *testing.T) *Server {
	t.Helper()
	db, err := openDatabase(filepath.Join(t.TempDir(), "control.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`INSERT INTO hosts(id, name, allowed_roots) VALUES(1, 'host', '["/data"]')`); err != nil {
		t.Fatal(err)
	}
	return &Server{db: db}
}

func baseValidationTask() shared.ChangeTask {
	return shared.ChangeTask{
		HostID: 1,
		Name:   "task",
		Root:   "/data/test",
		Cron:   "* * * * *",
		Steps:  []shared.TaskStep{{Type: "create_dir", Path: "a"}},
	}
}

func TestValidateTaskScheduleModes(t *testing.T) {
	server := newTaskValidationServer(t)

	task := baseValidationTask()
	if err := server.validateTask(&task); err != nil {
		t.Fatalf("default schedule rejected: %v", err)
	}
	if task.Schedule != "cron" {
		t.Fatalf("schedule = %q, want cron", task.Schedule)
	}

	task = baseValidationTask()
	task.Schedule = "once"
	task.Cron = "* * * * *"
	if err := server.validateTask(&task); err != nil {
		t.Fatalf("one-time task rejected: %v", err)
	}
	if task.Cron != "" {
		t.Fatalf("one-time task kept cron %q", task.Cron)
	}

	task = baseValidationTask()
	task.Schedule = "weekly"
	if err := server.validateTask(&task); err == nil {
		t.Fatal("expected invalid schedule error")
	}

	task = baseValidationTask()
	task.Cron = "not a cron"
	if err := server.validateTask(&task); err == nil {
		t.Fatal("expected invalid cron error")
	}
}

func TestValidateTaskGenerateTreeBounds(t *testing.T) {
	server := newTaskValidationServer(t)
	generator := shared.TaskStep{
		Type:         "generate_tree",
		Path:         "tree",
		Levels:       2,
		DirsPerLevel: 10,
		FilesPerDir:  5,
		MinSize:      "1KB",
		MaxSize:      "2KB",
	}
	task := baseValidationTask()
	task.Steps = []shared.TaskStep{generator}
	if err := server.validateTask(&task); err != nil {
		t.Fatalf("valid generator rejected: %v", err)
	}

	for name, mutate := range map[string]func(*shared.TaskStep){
		"negative levels":      func(step *shared.TaskStep) { step.Levels = -1 },
		"negative dirs":        func(step *shared.TaskStep) { step.DirsPerLevel = -1 },
		"negative files":       func(step *shared.TaskStep) { step.FilesPerDir = -1 },
		"too many levels":      func(step *shared.TaskStep) { step.Levels = 11 },
		"too many dirs":        func(step *shared.TaskStep) { step.DirsPerLevel = 1001 },
		"too many files":       func(step *shared.TaskStep) { step.FilesPerDir = 1001 },
		"no dirs and no files": func(step *shared.TaskStep) { step.DirsPerLevel = 0; step.FilesPerDir = 0 },
	} {
		step := generator
		mutate(&step)
		task := baseValidationTask()
		task.Steps = []shared.TaskStep{step}
		if err := server.validateTask(&task); err == nil {
			t.Fatalf("expected error for %s", name)
		}
	}
}
