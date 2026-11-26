package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"orbit-console/internal/shared"
)

type CommandExecutor struct {
	files  *FileService
	tasks  *Executor
	hostID int64
}

func NewCommandExecutor(files *FileService, tasks *Executor, hostID int64) *CommandExecutor {
	return &CommandExecutor{files: files, tasks: tasks, hostID: hostID}
}

func (e *CommandExecutor) Execute(ctx context.Context, command shared.Command) (json.RawMessage, error) {
	return e.ExecuteWithRunID(ctx, command, "")
}

func (e *CommandExecutor) ExecuteWithRunID(ctx context.Context, command shared.Command, runID string) (json.RawMessage, error) {
	if command.HostID != 0 && command.HostID != e.hostID {
		return nil, errors.New("command belongs to a different host")
	}
	ctx = withCommandID(ctx, command.ID)
	switch command.Type {
	case "file_list", "file_read", "file_write", "file_mkdir", "file_rename", "file_delete", "file_download", "file_upload":
		return e.files.Execute(ctx, command.Type, command.Payload)
	case "run_task":
		var input struct {
			RunID   string            `json:"run_id"`
			Task    shared.ChangeTask `json:"task"`
			Trigger string            `json:"trigger"`
		}
		if err := decodePayload(command.Payload, &input); err != nil {
			return nil, err
		}
		if input.Task.HostID == 0 {
			input.Task.HostID = e.hostID
		}
		if input.Task.HostID != e.hostID {
			return nil, errors.New("task belongs to a different host")
		}
		if input.Trigger == "" {
			input.Trigger = "manual"
		}
		report := e.tasks.Run(ctx, input.Task, input.Trigger)
		if runID != "" {
			report.RunID = runID
		} else if input.RunID != "" {
			report.RunID = input.RunID
		}
		contents, err := json.Marshal(report)
		if err != nil {
			return nil, err
		}
		if report.Status != "success" {
			return contents, fmt.Errorf("task run failed: %s", report.Error)
		}
		return contents, nil
	default:
		return nil, fmt.Errorf("unsupported command type %q", command.Type)
	}
}
