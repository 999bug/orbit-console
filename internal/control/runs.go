package control

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"orbit-console/internal/shared"
)

const runColumns = `id, host_id, task_id, task_name, trigger, status, started_at, finished_at, stats, step_logs, error, created_at`

func scanRun(scanner rowScanner) (shared.TaskRun, error) {
	var run shared.TaskRun
	var stats, logs string
	var finished sql.NullTime
	err := scanner.Scan(&run.ID, &run.HostID, &run.TaskID, &run.TaskName, &run.Trigger, &run.Status, &run.StartedAt, &finished, &stats, &logs, &run.Error, &run.CreatedAt)
	if err != nil {
		return run, err
	}
	if finished.Valid {
		value := finished.Time
		run.FinishedAt = &value
	}
	if err := decodeJSON(stats, &run.Stats); err != nil {
		return run, err
	}
	if err := decodeJSON(logs, &run.StepLogs); err != nil {
		return run, err
	}
	if run.StepLogs == nil {
		run.StepLogs = []shared.StepLog{}
	}
	return run, nil
}

func (s *Server) handleRuns(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	query := `SELECT ` + runColumns + ` FROM task_runs`
	conditions := make([]string, 0)
	args := make([]any, 0)
	if hostID := int64Query(r, "host_id", 0); hostID > 0 {
		conditions = append(conditions, "host_id = ?")
		args = append(args, hostID)
	}
	if taskID := int64Query(r, "task_id", 0); taskID > 0 {
		conditions = append(conditions, "task_id = ?")
		args = append(args, taskID)
	}
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	limit := intQuery(r, "limit", 100)
	if limit > 500 {
		limit = 500
	}
	query += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load runs")
		return
	}
	defer rows.Close()
	runs := make([]shared.TaskRun, 0)
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to decode run")
			return
		}
		runs = append(runs, run)
	}
	writeJSON(w, http.StatusOK, runs)
}

func (s *Server) handleGetRun(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	run, err := scanRun(s.db.QueryRow(`SELECT `+runColumns+` FROM task_runs WHERE id = ?`, r.PathValue("id")))
	if err != nil {
		writeError(w, http.StatusNotFound, "run not found")
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (s *Server) upsertRun(report shared.RunReport) error {
	if report.RunID == "" || report.HostID <= 0 {
		return http.ErrAbortHandler
	}
	if report.StartedAt.IsZero() {
		report.StartedAt = time.Now().UTC()
	}
	if report.Status == "" {
		report.Status = "running"
	}
	stats, _ := json.Marshal(report.Stats)
	logs, _ := json.Marshal(report.StepLogs)
	var finished any
	if report.FinishedAt != nil {
		finished = report.FinishedAt.UTC()
	}
	_, err := s.db.Exec(`INSERT INTO task_runs(id, host_id, task_id, task_name, trigger, status, started_at, finished_at, stats, step_logs, error, created_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET status = excluded.status, finished_at = excluded.finished_at, stats = excluded.stats, step_logs = excluded.step_logs, error = excluded.error
		WHERE excluded.finished_at IS NOT NULL OR task_runs.finished_at IS NULL`,
		report.RunID, report.HostID, report.TaskID, report.TaskName, report.Trigger, report.Status, report.StartedAt.UTC(), finished, string(stats), string(logs), report.Error, time.Now().UTC())
	return err
}
