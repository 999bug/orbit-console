package agent

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"orbit-console/internal/shared"
)

func TestStateStoreEnrollTasksAndOutbox(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "agent-state.json")
	store, enrolled, err := LoadState(path)
	if err != nil {
		t.Fatal(err)
	}
	if enrolled {
		t.Fatal("new state should not be enrolled")
	}
	tasks := []shared.ChangeTask{{ID: 1, HostID: 9, Name: "task", Steps: []shared.TaskStep{{Type: "create_file", Path: "file"}}}}
	if err := store.Enroll("http://127.0.0.1:8080", shared.EnrollResponse{
		HostID: 9, AgentToken: "secret", AllowedRoots: []string{"/allowed"}, Tasks: tasks,
	}); err != nil {
		t.Fatal(err)
	}
	tasks[0].Steps[0].Path = "mutated"
	snapshot := store.Snapshot()
	if snapshot.HostID != 9 || snapshot.AgentToken != "secret" || snapshot.Server != "http://127.0.0.1:8080" {
		t.Fatalf("unexpected enrolled state: %+v", snapshot)
	}
	if snapshot.Tasks[0].Steps[0].Path != "file" {
		t.Fatal("state retained an alias to the caller's task slice")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("state permissions = %o, want 600", info.Mode().Perm())
		}
	}

	report := shared.RunReport{RunID: "run-1", HostID: 9, TaskID: 1, Status: "success", StepLogs: []shared.StepLog{{Step: 1}}}
	if err := store.EnqueueRun(report); err != nil {
		t.Fatal(err)
	}
	commandResult := shared.CommandResult{Status: "success", Result: json.RawMessage(`{"ok":true}`)}
	if err := store.EnqueueCommand("cmd-1", commandResult); err != nil {
		t.Fatal(err)
	}

	reloaded, enrolled, err := LoadState(path)
	if err != nil {
		t.Fatal(err)
	}
	if !enrolled || len(reloaded.PendingRuns()) != 1 || len(reloaded.PendingCommands()) != 1 {
		t.Fatalf("outbox was not persisted: %+v", reloaded.Snapshot())
	}
	if err := reloaded.AckRun("run-1"); err != nil {
		t.Fatal(err)
	}
	if err := reloaded.AckCommand("cmd-1"); err != nil {
		t.Fatal(err)
	}
	if len(reloaded.PendingRuns()) != 0 || len(reloaded.PendingCommands()) != 0 {
		t.Fatal("acknowledged outbox entries remain")
	}
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".agent-write-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 0 {
		t.Fatalf("temporary state files remain: %v", matches)
	}
}

func TestStateStoreUpdateTasksAndServer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	store, _, err := LoadState(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Enroll("http://one", shared.EnrollResponse{HostID: 1, AgentToken: "token", AllowedRoots: []string{"/"}}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateTasks([]shared.ChangeTask{{ID: 4, HostID: 1}}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetServer("https://two"); err != nil {
		t.Fatal(err)
	}
	snapshot := store.Snapshot()
	if snapshot.Server != "https://two" || len(snapshot.Tasks) != 1 || snapshot.Tasks[0].ID != 4 {
		t.Fatalf("unexpected state: %+v", snapshot)
	}
}

func TestStateStoreUpdateSync(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	store, _, err := LoadState(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Enroll("http://one", shared.EnrollResponse{HostID: 1, AgentToken: "token", AllowedRoots: []string{"/first"}}); err != nil {
		t.Fatal(err)
	}
	tasks := []shared.ChangeTask{{ID: 4, HostID: 1}}
	if err := store.UpdateSync([]string{"/second"}, tasks); err != nil {
		t.Fatal(err)
	}
	tasks[0].ID = 99
	snapshot := store.Snapshot()
	if len(snapshot.AllowedRoots) != 1 || snapshot.AllowedRoots[0] != "/second" || len(snapshot.Tasks) != 1 || snapshot.Tasks[0].ID != 4 {
		t.Fatalf("unexpected synchronized state: %+v", snapshot)
	}
}

func TestLoadStateRejectsInvalidState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadState(path); err == nil {
		t.Fatal("expected malformed state to fail")
	}
	if err := os.WriteFile(path, []byte(`{"host_id":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadState(path); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected incomplete state to fail, got %v", err)
	}
}
