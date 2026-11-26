package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"orbit-console/internal/shared"
)

type Config struct {
	Server            string
	Token             string
	StatePath         string
	HeartbeatInterval time.Duration
	PollInterval      time.Duration
	Version           string
}

type Agent struct {
	ctx        context.Context
	config     Config
	state      *StateStore
	client     *APIClient
	guard      *PathGuard
	commands   *CommandExecutor
	scheduler  *Scheduler
	semaphore  chan struct{}
	outboxMu   sync.Mutex
	outboxWake chan struct{}
	hostID     int64
}

func RunAgent(parent context.Context, config Config) error {
	if parent == nil {
		parent = context.Background()
	}
	if config.StatePath == "" {
		return errors.New("state path is required")
	}
	if config.HeartbeatInterval <= 0 || config.PollInterval <= 0 {
		return errors.New("heartbeat and poll intervals must be positive")
	}
	if config.Version == "" {
		config.Version = "dev"
	}

	state, enrolled, err := LoadState(config.StatePath)
	if err != nil {
		return err
	}
	snapshot := state.Snapshot()
	server := config.Server
	if server == "" && enrolled {
		server = snapshot.Server
	}
	if server == "" {
		return errors.New("-server is required on first enrollment")
	}
	client, err := NewAPIClient(server, nil)
	if err != nil {
		return err
	}

	if !enrolled {
		if config.Token == "" {
			return errors.New("-token is required on first enrollment")
		}
		enrollCtx, cancel := context.WithTimeout(parent, 30*time.Second)
		response, enrollErr := client.Enroll(enrollCtx, shared.EnrollRequest{
			EnrollmentToken: config.Token,
			Info:            collectAgentInfo(config.Version),
		})
		cancel()
		if enrollErr != nil {
			return fmt.Errorf("enroll agent: %w", enrollErr)
		}
		if err := state.Enroll(server, response); err != nil {
			return err
		}
		snapshot = state.Snapshot()
		log.Printf("agent enrolled as host %d", snapshot.HostID)
	} else {
		if config.Server != "" && config.Server != snapshot.Server {
			if err := state.SetServer(config.Server); err != nil {
				return err
			}
			snapshot = state.Snapshot()
		}
		if config.Token != "" && config.Token != snapshot.AgentToken {
			log.Print("ignoring -token because this agent is already enrolled")
		}
	}

	guard, err := NewPathGuard(snapshot.AllowedRoots)
	if err != nil {
		return err
	}
	client.SetCredentials(snapshot.HostID, snapshot.AgentToken)
	executor := NewExecutor(guard)
	files := NewFileService(guard, client)
	agent := &Agent{
		ctx:        parent,
		config:     config,
		state:      state,
		client:     client,
		guard:      guard,
		commands:   NewCommandExecutor(files, executor, snapshot.HostID),
		semaphore:  make(chan struct{}, 1),
		outboxWake: make(chan struct{}, 1),
		hostID:     snapshot.HostID,
	}
	agent.scheduler = NewScheduler(agent.runScheduled)
	if err := agent.scheduler.Replace(snapshot.Tasks); err != nil {
		log.Printf("some local tasks were not scheduled: %v", err)
	}

	var workers sync.WaitGroup
	workers.Add(3)
	go func() {
		defer workers.Done()
		agent.heartbeatLoop()
	}()
	go func() {
		defer workers.Done()
		agent.commandLoop()
	}()
	go func() {
		defer workers.Done()
		agent.outboxLoop()
	}()
	log.Printf("agent %s started for host %d", config.Version, snapshot.HostID)

	<-parent.Done()
	workers.Wait()
	agent.scheduler.Close()
	log.Print("agent stopped")
	return nil
}

func (a *Agent) heartbeatLoop() {
	for {
		if a.ctx.Err() != nil {
			return
		}
		response, err := a.client.Heartbeat(a.ctx, shared.HeartbeatRequest{Info: collectAgentInfo(a.config.Version)})
		if err != nil {
			if a.ctx.Err() == nil {
				log.Printf("heartbeat failed: %v", err)
			}
		} else {
			updatedGuard, guardErr := NewPathGuard(response.AllowedRoots)
			if guardErr != nil {
				log.Printf("validate synchronized allowed roots: %v", guardErr)
			} else if err := a.state.UpdateSync(response.AllowedRoots, response.Tasks); err != nil {
				log.Printf("persist synchronized configuration: %v", err)
			} else {
				a.guard.replaceRoots(updatedGuard.roots)
				if err := a.scheduler.Replace(response.Tasks); err != nil {
					log.Printf("rebuild local schedule: %v", err)
				}
			}
		}
		if !waitFor(a.ctx, a.config.HeartbeatInterval) {
			return
		}
	}
}

func (a *Agent) commandLoop() {
	for {
		if a.ctx.Err() != nil {
			return
		}
		command, err := a.client.NextCommand(a.ctx, 20)
		if err != nil {
			if a.ctx.Err() == nil {
				log.Printf("fetch next command: %v", err)
			}
		} else if command != nil {
			a.executeCommand(*command)
		}
		if !waitFor(a.ctx, a.config.PollInterval) {
			return
		}
	}
}

func (a *Agent) executeCommand(command shared.Command) {
	var result json.RawMessage
	var executeErr error
	var runStartedAt time.Time
	func() {
		select {
		case a.semaphore <- struct{}{}:
			defer func() { <-a.semaphore }()
		case <-a.ctx.Done():
			return
		}
		runID := ""
		if command.Type == "run_task" && (command.HostID == 0 || command.HostID == a.hostID) {
			var input struct {
				RunID   string            `json:"run_id"`
				Task    shared.ChangeTask `json:"task"`
				Trigger string            `json:"trigger"`
			}
			if decodePayload(command.Payload, &input) == nil {
				runID = input.RunID
				if runID == "" {
					runID = newRunID()
				}
				input.Task.HostID = effectiveHostID(input.Task.HostID, a.hostID)
				if input.Task.HostID == a.hostID {
					trigger := input.Trigger
					if trigger == "" {
						trigger = "manual"
					}
					runStartedAt = time.Now().UTC()
					if err := a.queueRun(newRunningReport(runID, a.hostID, input.Task, trigger, runStartedAt)); err != nil {
						executeErr = fmt.Errorf("persist running report: %w", err)
						return
					}
				}
			}
		}
		result, executeErr = a.commands.ExecuteWithRunID(a.ctx, command, runID)
	}()
	if a.ctx.Err() != nil && result == nil && executeErr == nil {
		return
	}
	commandResult := shared.CommandResult{Status: "success", Result: result, DispatchToken: command.DispatchToken}
	if executeErr != nil {
		commandResult.Status = "failed"
		commandResult.Error = executeErr.Error()
		log.Printf("command %s (%s) failed: %v", command.ID, command.Type, executeErr)
	}
	if command.Type == "run_task" && len(result) > 0 {
		var report shared.RunReport
		if err := json.Unmarshal(result, &report); err == nil {
			if !runStartedAt.IsZero() {
				report.StartedAt = runStartedAt
			}
			if report.HostID == 0 {
				report.HostID = a.hostID
			}
			if err := a.queueRun(report); err != nil {
				log.Printf("persist final report %s: %v", report.RunID, err)
			}
		}
	}
	a.reportCommand(command.ID, commandResult)
}

func (a *Agent) runScheduled(task shared.ChangeTask) {
	if task.HostID != 0 && task.HostID != a.hostID {
		return
	}
	var report shared.RunReport
	func() {
		select {
		case a.semaphore <- struct{}{}:
			defer func() { <-a.semaphore }()
		case <-a.ctx.Done():
			return
		default:
			log.Printf("scheduled task %d skipped: agent is busy", task.ID)
			return
		}
		runID := newRunID()
		startedAt := time.Now().UTC()
		hostID := effectiveHostID(task.HostID, a.hostID)
		if err := a.queueRun(newRunningReport(runID, hostID, task, "scheduled", startedAt)); err != nil {
			log.Printf("persist running report %s: %v", runID, err)
			return
		}
		report = a.commands.tasks.RunWithID(a.ctx, task, "scheduled", runID, startedAt)
	}()
	if report.RunID == "" {
		return
	}
	if report.HostID == 0 {
		report.HostID = task.HostID
	}
	if report.HostID == 0 {
		report.HostID = a.hostID
	}
	if err := a.queueRun(report); err != nil {
		log.Printf("persist final report %s: %v", report.RunID, err)
	}
}

func (a *Agent) reportCommand(commandID string, result shared.CommandResult) {
	if err := a.state.EnqueueCommand(commandID, result); err != nil {
		log.Printf("persist pending command %s: %v", commandID, err)
	}
	ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
	err := a.client.CommandResult(ctx, commandID, result)
	cancel()
	if err == nil || isDispatchConflict(err) {
		if ackErr := a.state.AckCommand(commandID); ackErr != nil {
			log.Printf("acknowledge command %s: %v", commandID, ackErr)
		}
		return
	}
	if a.ctx.Err() == nil {
		log.Printf("report command %s: %v; queued for retry", commandID, err)
	}
	select {
	case a.outboxWake <- struct{}{}:
	default:
	}
}

func (a *Agent) enqueueRun(report shared.RunReport) error {
	return a.state.EnqueueRun(report)
}

func (a *Agent) queueRun(report shared.RunReport) error {
	if err := a.enqueueRun(report); err != nil {
		return err
	}
	if a.outboxWake != nil {
		select {
		case a.outboxWake <- struct{}{}:
		default:
		}
	}
	return nil
}

func newRunningReport(runID string, hostID int64, task shared.ChangeTask, trigger string, startedAt time.Time) shared.RunReport {
	return shared.RunReport{
		RunID:     runID,
		HostID:    hostID,
		TaskID:    task.ID,
		TaskName:  task.Name,
		Trigger:   trigger,
		Status:    "running",
		StartedAt: startedAt,
		StepLogs:  make([]shared.StepLog, 0),
	}
}

func effectiveHostID(hostID int64, fallback int64) int64 {
	if hostID == 0 {
		return fallback
	}
	return hostID
}

func (a *Agent) outboxLoop() {
	for {
		if a.ctx.Err() != nil {
			return
		}
		a.flushOutbox()
		timer := time.NewTimer(5 * time.Second)
		select {
		case <-a.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		case <-a.outboxWake:
			timer.Stop()
		}
	}
}

func (a *Agent) flushOutbox() {
	a.outboxMu.Lock()
	defer a.outboxMu.Unlock()
	for _, pending := range a.state.PendingCommands() {
		if a.ctx.Err() != nil {
			return
		}
		ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
		err := a.client.CommandResult(ctx, pending.CommandID, pending.Result)
		cancel()
		if err != nil && !isDispatchConflict(err) {
			return
		}
		if err := a.state.AckCommand(pending.CommandID); err != nil {
			log.Printf("acknowledge pending command %s: %v", pending.CommandID, err)
			return
		}
	}
	for _, report := range a.state.PendingRuns() {
		if a.ctx.Err() != nil {
			return
		}
		ctx, cancel := context.WithTimeout(a.ctx, 15*time.Second)
		err := a.client.RunReport(ctx, report)
		cancel()
		if err != nil {
			return
		}
		if err := a.state.AckRun(report.RunID); err != nil {
			log.Printf("acknowledge pending run %s: %v", report.RunID, err)
			return
		}
	}
}

func isDispatchConflict(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict
}

func waitFor(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func collectAgentInfo(version string) shared.AgentInfo {
	hostname, err := os.Hostname()
	if err != nil {
		hostname = ""
	}
	info := shared.AgentInfo{
		Hostname:     hostname,
		OS:           runtime.GOOS,
		Arch:         runtime.GOARCH,
		AgentVersion: version,
	}
	if runtime.GOOS == "linux" {
		if contents, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
			info.Kernel = strings.TrimSpace(string(contents))
		}
		if contents, err := os.ReadFile("/proc/uptime"); err == nil {
			fields := strings.Fields(string(contents))
			if len(fields) > 0 {
				if seconds, err := strconv.ParseFloat(fields[0], 64); err == nil && seconds >= 0 {
					info.UptimeSeconds = int64(seconds)
				}
			}
		}
	}
	return info
}
