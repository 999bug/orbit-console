package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"orbit-console/internal/shared"
)

func TestReportOutboxPersistsAndRetries(t *testing.T) {
	var fail atomic.Bool
	fail.Store(true)
	var runRequests atomic.Int32
	var commandRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Agent-Token") != "token" || r.Header.Get("X-Host-ID") != "1" {
			t.Errorf("outbox request is missing credentials")
		}
		if fail.Load() {
			http.Error(w, "offline", http.StatusServiceUnavailable)
			return
		}
		switch r.URL.Path {
		case "/api/agent/runs":
			runRequests.Add(1)
		case "/api/agent/commands/cmd-pending/result":
			commandRequests.Add(1)
		default:
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer server.Close()

	state, _, err := LoadState(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := state.Enroll(server.URL, shared.EnrollResponse{HostID: 1, AgentToken: "token", AllowedRoots: []string{t.TempDir()}}); err != nil {
		t.Fatal(err)
	}
	client, err := NewAPIClient(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	client.SetCredentials(1, "token")
	agent := &Agent{ctx: context.Background(), state: state, client: client, hostID: 1}
	report := shared.RunReport{RunID: "run-pending", HostID: 1, TaskID: 2, Status: "success"}
	if err := agent.enqueueRun(report); err != nil {
		t.Fatal(err)
	}
	agent.reportCommand("cmd-pending", shared.CommandResult{Status: "success", Result: json.RawMessage(`{"ok":true}`)})
	if len(state.PendingRuns()) != 1 || len(state.PendingCommands()) != 1 {
		t.Fatal("failed reports were not persisted")
	}

	fail.Store(false)
	agent.flushOutbox()
	if len(state.PendingRuns()) != 0 || len(state.PendingCommands()) != 0 {
		t.Fatal("outbox was not acknowledged after retry")
	}
	if runRequests.Load() != 1 || commandRequests.Load() != 1 {
		t.Fatalf("unexpected retry counts: runs=%d commands=%d", runRequests.Load(), commandRequests.Load())
	}
}

func TestScheduledRunReportsRunningThenFinalInOrder(t *testing.T) {
	root := t.TempDir()
	reports := make(chan shared.RunReport, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/agent/runs" {
			http.NotFound(w, r)
			return
		}
		var report shared.RunReport
		if err := json.NewDecoder(r.Body).Decode(&report); err != nil {
			t.Errorf("decode run report: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		reports <- report
		writeTestJSON(w, map[string]bool{"ok": true})
	}))
	defer server.Close()

	state, _, err := LoadState(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := state.Enroll(server.URL, shared.EnrollResponse{HostID: 1, AgentToken: "token", AllowedRoots: []string{root}}); err != nil {
		t.Fatal(err)
	}
	client, err := NewAPIClient(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	client.SetCredentials(1, "token")
	executor, _ := newTestExecutor(t, root)
	guard, err := NewPathGuard([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	agent := &Agent{
		ctx: context.Background(), state: state, client: client, hostID: 1,
		semaphore: make(chan struct{}, 1), commands: NewCommandExecutor(NewFileService(guard, client), executor, 1),
	}
	task := shared.ChangeTask{ID: 8, HostID: 1, Name: "scheduled", Root: root, Steps: []shared.TaskStep{
		{Type: "create_file", Path: "scheduled.txt", Content: "done"},
	}}
	agent.runScheduled(task)
	pending := state.PendingRuns()
	if len(pending) != 2 || pending[0].Status != "running" || pending[1].Status != "success" {
		t.Fatalf("unexpected lifecycle outbox: %+v", pending)
	}
	if pending[0].RunID != pending[1].RunID || !pending[0].StartedAt.Equal(pending[1].StartedAt) {
		t.Fatalf("lifecycle reports do not share run id/start time: %+v", pending)
	}
	agent.flushOutbox()
	var first shared.RunReport
	select {
	case first = <-reports:
	case <-time.After(2 * time.Second):
		t.Fatal("running report was not sent")
	}
	var second shared.RunReport
	select {
	case second = <-reports:
	case <-time.After(2 * time.Second):
		t.Fatal("final report was not sent")
	}
	if first.Status != "running" || second.Status != "success" || first.RunID != second.RunID {
		t.Fatalf("unexpected report order: %s then %s", first.Status, second.Status)
	}
	if len(state.PendingRuns()) != 0 {
		t.Fatal("lifecycle outbox was not fully acknowledged")
	}
	assertFileContents(t, filepath.Join(root, "scheduled.txt"), "done")
}

func TestRunAgentEnrollHeartbeatAndCommand(t *testing.T) {
	root := t.TempDir()
	statePath := filepath.Join(t.TempDir(), "agent-state.json")
	var enrollRequests atomic.Int32
	var nextRequests atomic.Int32
	resultChannel := make(chan shared.CommandResult, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/agent/enroll" {
			if r.Header.Get("X-Agent-Token") != "agent-secret" || r.Header.Get("X-Host-ID") != "12" {
				t.Errorf("authenticated request is missing credentials: %s", r.URL.Path)
			}
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/agent/enroll":
			enrollRequests.Add(1)
			var request shared.EnrollRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Errorf("decode enrollment: %v", err)
			}
			if request.EnrollmentToken != "enroll-token" || request.Info.AgentVersion != "test-version" {
				t.Errorf("unexpected enrollment request: %+v", request)
			}
			writeTestJSON(w, shared.EnrollResponse{
				HostID: 12, AgentToken: "agent-secret", AllowedRoots: []string{root},
				Tasks: []shared.ChangeTask{{ID: 5, HostID: 12, Enabled: false}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/agent/heartbeat":
			writeTestJSON(w, shared.HeartbeatResponse{AllowedRoots: []string{root}, Tasks: []shared.ChangeTask{{ID: 5, HostID: 12, Enabled: false}}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/agent/commands/next":
			if r.URL.Query().Get("wait") != "20" {
				t.Errorf("next command wait = %q, want 20", r.URL.Query().Get("wait"))
			}
			if nextRequests.Add(1) == 1 {
				payload, _ := json.Marshal(map[string]any{"path": "hello.txt", "content": "from-agent"})
				writeTestJSON(w, shared.Command{ID: "cmd-write", HostID: 12, Type: "file_write", Payload: payload})
			} else {
				w.WriteHeader(http.StatusNoContent)
			}
		case r.Method == http.MethodPost && r.URL.Path == "/api/agent/commands/cmd-write/result":
			var result shared.CommandResult
			if err := json.NewDecoder(r.Body).Decode(&result); err != nil {
				t.Errorf("decode command result: %v", err)
			}
			resultChannel <- result
			writeTestJSON(w, map[string]bool{"ok": true})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- RunAgent(ctx, Config{
			Server: server.URL, Token: "enroll-token", StatePath: statePath,
			HeartbeatInterval: 20 * time.Millisecond, PollInterval: 10 * time.Millisecond, Version: "test-version",
		})
	}()

	select {
	case result := <-resultChannel:
		if result.Status != "success" || result.Error != "" {
			t.Fatalf("unexpected command result: %+v", result)
		}
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("agent did not execute the command")
	}
	assertFileContents(t, filepath.Join(root, "hello.txt"), "from-agent")
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("agent did not stop after cancellation")
	}

	state, enrolled, err := LoadState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := state.Snapshot()
	if !enrolled || enrollRequests.Load() != 1 || snapshot.HostID != 12 || snapshot.AgentToken != "agent-secret" {
		t.Fatalf("unexpected persisted enrollment: %+v", snapshot)
	}
	if snapshot.Server != server.URL || len(snapshot.Tasks) != 1 || snapshot.Tasks[0].ID != 5 {
		t.Fatalf("tasks/server were not persisted: %+v", snapshot)
	}
}

func writeTestJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}
