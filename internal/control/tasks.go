package control

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"strings"
	"time"
	_ "time/tzdata"

	"orbit-console/internal/shared"

	"github.com/robfig/cron/v3"
)

const taskColumns = `id, host_id, name, schedule, cron, timezone, root, steps, enabled, dry_run, stop_on_error, timeout_seconds, max_files, max_bytes, version, next_run_at, created_at, updated_at`

func scanTask(scanner rowScanner) (shared.ChangeTask, error) {
	var task shared.ChangeTask
	var steps string
	var enabled, dryRun, stopOnError int
	var nextRun sql.NullTime
	err := scanner.Scan(
		&task.ID, &task.HostID, &task.Name, &task.Schedule, &task.Cron, &task.Timezone, &task.Root,
		&steps, &enabled, &dryRun, &stopOnError, &task.TimeoutSeconds, &task.MaxFiles,
		&task.MaxBytes, &task.Version, &nextRun, &task.CreatedAt, &task.UpdatedAt,
	)
	if err != nil {
		return task, err
	}
	task.Enabled = enabled == 1
	task.DryRun = dryRun == 1
	task.StopOnError = stopOnError == 1
	if nextRun.Valid {
		value := nextRun.Time
		task.NextRunAt = &value
	}
	if err := decodeJSON(steps, &task.Steps); err != nil {
		return task, err
	}
	return task, nil
}

func (s *Server) taskByID(id int64) (shared.ChangeTask, error) {
	return scanTask(s.db.QueryRow(`SELECT `+taskColumns+` FROM change_tasks WHERE id = ?`, id))
}

func (s *Server) handleTasks(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	query := `SELECT ` + taskColumns + ` FROM change_tasks`
	args := make([]any, 0)
	if hostID := int64Query(r, "host_id", 0); hostID > 0 {
		query += ` WHERE host_id = ?`
		args = append(args, hostID)
	}
	query += ` ORDER BY updated_at DESC`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load tasks")
		return
	}
	defer rows.Close()
	tasks := make([]shared.ChangeTask, 0)
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to decode task")
			return
		}
		tasks = append(tasks, task)
	}
	writeJSON(w, http.StatusOK, tasks)
}

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	var task shared.ChangeTask
	if err := readJSON(r, &task); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if err := s.validateTask(&task); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	task.Name = strings.TrimSpace(task.Name)
	if task.Name == "" {
		writeError(w, http.StatusBadRequest, "task name is required")
		return
	}
	if task.Schedule == "once" && !s.hostOnline(task.HostID) {
		writeError(w, http.StatusConflict, "host is offline; a one-time task must run immediately")
		return
	}
	applyTaskDefaults(&task)
	steps, _ := json.Marshal(task.Steps)
	now := time.Now().UTC()
	var next *time.Time
	if task.Schedule == "cron" {
		next = nextTaskRun(task.Cron, task.Timezone, now)
	}
	result, err := s.db.Exec(`INSERT INTO change_tasks(host_id, name, schedule, cron, timezone, root, steps, enabled, dry_run, stop_on_error, timeout_seconds, max_files, max_bytes, version, next_run_at, created_at, updated_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?)`,
		task.HostID, task.Name, task.Schedule, task.Cron, task.Timezone, task.Root, string(steps), boolInt(task.Enabled), boolInt(task.DryRun), boolInt(task.StopOnError), task.TimeoutSeconds, task.MaxFiles, task.MaxBytes, next, now, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create task")
		return
	}
	id, _ := result.LastInsertId()
	created, err := s.taskByID(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load task")
		return
	}
	if task.Schedule == "once" {
		if _, err := s.enqueueTaskRun(created, "once"); err != nil {
			_, _ = s.db.Exec(`DELETE FROM change_tasks WHERE id = ?`, id)
			writeError(w, http.StatusInternalServerError, "failed to start one-time task; task was not created")
			return
		}
	}
	s.audit(user, r, "task.create", "task", fmt.Sprint(id), map[string]any{"name": task.Name, "host_id": task.HostID, "schedule": task.Schedule})
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	task, err := s.taskByID(pathID(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (s *Server) handleUpdateTask(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	id := pathID(r, "id")
	existing, err := s.taskByID(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}
	var task shared.ChangeTask
	if err := readJSON(r, &task); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	task.ID = id
	task.HostID = existing.HostID
	if err := s.validateTask(&task); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	task.Name = strings.TrimSpace(task.Name)
	if task.Name == "" {
		writeError(w, http.StatusBadRequest, "task name is required")
		return
	}
	applyTaskDefaults(&task)
	steps, _ := json.Marshal(task.Steps)
	now := time.Now().UTC()
	var next *time.Time
	if task.Schedule == "cron" {
		next = nextTaskRun(task.Cron, task.Timezone, now)
	}
	_, err = s.db.Exec(`UPDATE change_tasks SET name = ?, schedule = ?, cron = ?, timezone = ?, root = ?, steps = ?, enabled = ?, dry_run = ?, stop_on_error = ?, timeout_seconds = ?, max_files = ?, max_bytes = ?, version = version + 1, next_run_at = ?, updated_at = ? WHERE id = ?`,
		task.Name, task.Schedule, task.Cron, task.Timezone, task.Root, string(steps), boolInt(task.Enabled), boolInt(task.DryRun), boolInt(task.StopOnError), task.TimeoutSeconds, task.MaxFiles, task.MaxBytes, next, now, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update task")
		return
	}
	s.audit(user, r, "task.update", "task", fmt.Sprint(id), map[string]any{"name": task.Name, "version": existing.Version + 1})
	updated, err := s.taskByID(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load updated task")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteTask(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	id := pathID(r, "id")
	result, err := s.db.Exec(`DELETE FROM change_tasks WHERE id = ?`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete task")
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}
	s.audit(user, r, "task.delete", "task", fmt.Sprint(id), nil)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleRunTask(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	task, err := s.taskByID(pathID(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "task not found")
		return
	}
	if !s.hostOnline(task.HostID) {
		writeError(w, http.StatusConflict, "host is offline")
		return
	}
	runID, err := s.enqueueTaskRun(task, "manual")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to run task")
		return
	}
	s.audit(user, r, "task.run", "task", fmt.Sprint(task.ID), map[string]string{"run_id": runID})
	writeJSON(w, http.StatusAccepted, map[string]string{"run_id": runID, "status": "pending"})
}

// enqueueTaskRun records a pending run and queues the run_task command for the host.
func (s *Server) enqueueTaskRun(task shared.ChangeTask, trigger string) (string, error) {
	if trigger == "" {
		trigger = "manual"
	}
	runID, err := randomToken("run_", 16)
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	_, err = s.db.Exec(`INSERT INTO task_runs(id, host_id, task_id, task_name, trigger, status, started_at, stats, step_logs, created_at) VALUES(?, ?, ?, ?, ?, 'pending', ?, '{}', '[]', ?)`, runID, task.HostID, task.ID, task.Name, trigger, now, now)
	if err != nil {
		return "", err
	}
	payload, _ := json.Marshal(map[string]any{"run_id": runID, "task": task, "trigger": trigger})
	commandID, err := randomToken("cmd_", 16)
	if err != nil {
		return "", err
	}
	expiresAt := now.Add(10 * time.Minute)
	if taskTimeout := time.Duration(task.TimeoutSeconds)*time.Second + 5*time.Minute; taskTimeout > 10*time.Minute {
		expiresAt = now.Add(taskTimeout)
	}
	_, err = s.db.Exec(`INSERT INTO commands(id, host_id, type, payload, expires_at) VALUES(?, ?, 'run_task', ?, ?)`, commandID, task.HostID, string(payload), expiresAt)
	if err != nil {
		return "", err
	}
	return runID, nil
}

func (s *Server) validateTask(task *shared.ChangeTask) error {
	if task.HostID <= 0 {
		return fmt.Errorf("host_id is required")
	}
	host, err := s.hostByID(task.HostID)
	if err != nil {
		return fmt.Errorf("host not found")
	}
	schedule := strings.TrimSpace(task.Schedule)
	if schedule == "" {
		schedule = "cron"
	}
	if schedule != "cron" && schedule != "once" {
		return fmt.Errorf("schedule must be cron or once")
	}
	task.Schedule = schedule
	if schedule == "once" {
		task.Cron = ""
	} else {
		if task.Cron == "" {
			return fmt.Errorf("cron is required")
		}
		if _, err := cron.ParseStandard(task.Cron); err != nil {
			return fmt.Errorf("invalid cron expression")
		}
	}
	if task.Timezone == "" {
		task.Timezone = "UTC"
	}
	if _, err := time.LoadLocation(task.Timezone); err != nil {
		return fmt.Errorf("invalid timezone")
	}
	task.Root = strings.TrimSpace(task.Root)
	if task.Root == "" {
		return fmt.Errorf("root is required")
	}
	if strings.HasPrefix(task.Root, "/") {
		valid := false
		for _, allowed := range host.AllowedRoots {
			if task.Root == allowed || strings.HasPrefix(task.Root, strings.TrimRight(allowed, "/")+"/") {
				valid = true
				break
			}
		}
		if !valid {
			return fmt.Errorf("task root is outside allowed roots")
		}
	} else {
		clean := path.Clean(task.Root)
		if clean == ".." || strings.HasPrefix(clean, "../") {
			return fmt.Errorf("task root escapes allowed root")
		}
		task.Root = clean
	}
	if len(task.Steps) == 0 {
		return fmt.Errorf("at least one step is required")
	}
	allowed := map[string]bool{"create_file": true, "append_file": true, "overwrite_file": true, "create_dir": true, "rename_file": true, "delete_files": true, "generate_tree": true}
	for _, step := range task.Steps {
		if !allowed[step.Type] {
			return fmt.Errorf("unsupported step type: %s", step.Type)
		}
		if step.Type == "generate_tree" {
			if step.Levels < 0 || step.DirsPerLevel < 0 || step.FilesPerDir < 0 {
				return fmt.Errorf("generate_tree counts must not be negative")
			}
			if step.Levels > 10 || step.DirsPerLevel > 1000 || step.FilesPerDir > 1000 {
				return fmt.Errorf("generate_tree values are too large")
			}
			if step.DirsPerLevel == 0 && step.FilesPerDir == 0 {
				return fmt.Errorf("generate_tree requires dirs_per_level or files_per_dir")
			}
		}
	}
	return nil
}

func applyTaskDefaults(task *shared.ChangeTask) {
	if task.TimeoutSeconds <= 0 {
		task.TimeoutSeconds = 300
	}
	if task.MaxFiles <= 0 {
		task.MaxFiles = 100
	}
	if task.MaxBytes <= 0 {
		task.MaxBytes = 1 << 30
	}
}

func nextTaskRun(spec, timezone string, after time.Time) *time.Time {
	if spec == "" {
		return nil
	}
	schedule, err := cron.ParseStandard(spec)
	if err != nil {
		return nil
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		location = time.UTC
	}
	next := schedule.Next(after.In(location))
	return &next
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
