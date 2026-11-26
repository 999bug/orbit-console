package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"orbit-console/internal/shared"
)

// State is intentionally self-contained so an enrolled agent can resume with
// only its state file and the control service URL.
type State struct {
	HostID          int64                  `json:"host_id"`
	AgentToken      string                 `json:"agent_token"`
	AllowedRoots    []string               `json:"allowed_roots"`
	Server          string                 `json:"server"`
	Tasks           []shared.ChangeTask    `json:"tasks"`
	PendingRuns     []shared.RunReport     `json:"pending_runs,omitempty"`
	PendingCommands []PendingCommandResult `json:"pending_commands,omitempty"`
}

type PendingCommandResult struct {
	CommandID string               `json:"command_id"`
	Result    shared.CommandResult `json:"result"`
}

type StateStore struct {
	mu   sync.Mutex
	path string
	data State
}

func LoadState(path string) (*StateStore, bool, error) {
	store := &StateStore{path: path}
	contents, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return store, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read state: %w", err)
	}
	if err := json.Unmarshal(contents, &store.data); err != nil {
		return nil, false, fmt.Errorf("decode state: %w", err)
	}
	if store.data.HostID <= 0 || store.data.AgentToken == "" || len(store.data.AllowedRoots) == 0 {
		return nil, false, errors.New("state file is not a valid enrolled agent state")
	}
	return store, true, nil
}

func (s *StateStore) Snapshot() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneState(s.data)
}

func (s *StateStore) SetServer(server string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.data.Server == server {
		return nil
	}
	previous := s.data.Server
	s.data.Server = server
	if err := s.saveLocked(); err != nil {
		s.data.Server = previous
		return err
	}
	return nil
}

func (s *StateStore) Enroll(server string, response shared.EnrollResponse) error {
	if response.HostID <= 0 || response.AgentToken == "" || len(response.AllowedRoots) == 0 {
		return errors.New("enrollment response is missing host id, token, or allowed roots")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data = State{
		HostID:       response.HostID,
		AgentToken:   response.AgentToken,
		AllowedRoots: append([]string(nil), response.AllowedRoots...),
		Server:       server,
		Tasks:        cloneTasks(response.Tasks),
	}
	return s.saveLocked()
}

func (s *StateStore) UpdateTasks(tasks []shared.ChangeTask) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	previous := s.data.Tasks
	s.data.Tasks = cloneTasks(tasks)
	if err := s.saveLocked(); err != nil {
		s.data.Tasks = previous
		return err
	}
	return nil
}

func (s *StateStore) UpdateSync(roots []string, tasks []shared.ChangeTask) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	previousRoots := s.data.AllowedRoots
	previousTasks := s.data.Tasks
	s.data.AllowedRoots = append([]string(nil), roots...)
	s.data.Tasks = cloneTasks(tasks)
	if err := s.saveLocked(); err != nil {
		s.data.AllowedRoots = previousRoots
		s.data.Tasks = previousTasks
		return err
	}
	return nil
}

func (s *StateStore) EnqueueRun(report shared.RunReport) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	report.StepLogs = append([]shared.StepLog(nil), report.StepLogs...)
	s.data.PendingRuns = append(s.data.PendingRuns, report)
	return s.saveLocked()
}

func (s *StateStore) EnqueueCommand(commandID string, result shared.CommandResult) error {
	if commandID == "" {
		return errors.New("cannot persist a command result without an id")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	result.Result = append(json.RawMessage(nil), result.Result...)
	for i := range s.data.PendingCommands {
		if s.data.PendingCommands[i].CommandID == commandID {
			previous := s.data.PendingCommands[i]
			s.data.PendingCommands[i].Result = result
			if err := s.saveLocked(); err != nil {
				s.data.PendingCommands[i] = previous
				return err
			}
			return nil
		}
	}
	s.data.PendingCommands = append(s.data.PendingCommands, PendingCommandResult{
		CommandID: commandID,
		Result:    result,
	})
	return s.saveLocked()
}

func (s *StateStore) PendingRuns() []shared.RunReport {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]shared.RunReport, len(s.data.PendingRuns))
	for i, report := range s.data.PendingRuns {
		result[i] = report
		result[i].StepLogs = append([]shared.StepLog(nil), report.StepLogs...)
	}
	return result
}

func (s *StateStore) PendingCommands() []PendingCommandResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]PendingCommandResult, len(s.data.PendingCommands))
	for i, pending := range s.data.PendingCommands {
		result[i] = pending
		result[i].Result.Result = append(json.RawMessage(nil), pending.Result.Result...)
	}
	return result
}

func (s *StateStore) AckRun(runID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := make([]shared.RunReport, 0, len(s.data.PendingRuns))
	removed := false
	for _, report := range s.data.PendingRuns {
		if !removed && report.RunID == runID {
			removed = true
			continue
		}
		kept = append(kept, report)
	}
	previous := s.data.PendingRuns
	s.data.PendingRuns = kept
	if err := s.saveLocked(); err != nil {
		s.data.PendingRuns = previous
		return err
	}
	return nil
}

func (s *StateStore) AckCommand(commandID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := make([]PendingCommandResult, 0, len(s.data.PendingCommands))
	for _, pending := range s.data.PendingCommands {
		if pending.CommandID != commandID {
			kept = append(kept, pending)
		}
	}
	previous := s.data.PendingCommands
	s.data.PendingCommands = kept
	if err := s.saveLocked(); err != nil {
		s.data.PendingCommands = previous
		return err
	}
	return nil
}

func (s *StateStore) saveLocked() error {
	if s.path == "" {
		return errors.New("state path is empty")
	}
	parent := filepath.Dir(s.path)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("create state directory: %w", err)
	}
	contents, err := json.MarshalIndent(&s.data, "", "  ")
	if err != nil {
		return fmt.Errorf("encode state: %w", err)
	}
	contents = append(contents, '\n')
	if err := atomicWriteFile(s.path, contents, 0o600); err != nil {
		return fmt.Errorf("persist state: %w", err)
	}
	return nil
}

func cloneState(state State) State {
	state.AllowedRoots = append([]string(nil), state.AllowedRoots...)
	state.Tasks = cloneTasks(state.Tasks)
	state.PendingRuns = append([]shared.RunReport(nil), state.PendingRuns...)
	for i := range state.PendingRuns {
		state.PendingRuns[i].StepLogs = append([]shared.StepLog(nil), state.PendingRuns[i].StepLogs...)
	}
	state.PendingCommands = append([]PendingCommandResult(nil), state.PendingCommands...)
	for i := range state.PendingCommands {
		state.PendingCommands[i].Result.Result = append(json.RawMessage(nil), state.PendingCommands[i].Result.Result...)
	}
	return state
}

func cloneTasks(tasks []shared.ChangeTask) []shared.ChangeTask {
	if tasks == nil {
		return nil
	}
	cloned := make([]shared.ChangeTask, len(tasks))
	for i, task := range tasks {
		cloned[i] = task
		cloned[i].Steps = append([]shared.TaskStep(nil), task.Steps...)
		if task.NextRunAt != nil {
			next := *task.NextRunAt
			cloned[i].NextRunAt = &next
		}
	}
	return cloned
}
