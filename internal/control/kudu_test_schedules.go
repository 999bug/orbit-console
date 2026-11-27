package control

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode"

	"orbit-console/internal/shared"
)

const (
	kuduTestScheduleScanInterval = 5 * time.Second
	kuduTestDefaultInterval      = 300
	kuduTestMinInterval          = 60
	kuduTestMaxInterval          = 86400
	kuduTestMaxRunsLimit         = 10000
	kuduTestMaxTables            = 50
	kuduTestHistoryLimit         = 20
)

const kuduTestScheduleColumns = `id, name, cluster_id, enabled, interval_seconds, max_runs, end_at_ms, tables, actions, run_count, next_run_at_ms, last_run_at_ms, last_state, last_message, created_at_ms, updated_at_ms`

type normalizedKuduTestSchedule struct {
	Name            string
	Enabled         bool
	IntervalSeconds int
	MaxRuns         *int
	EndAtMs         *int64
	Tables          []string
	Actions         shared.KuduTestActions
}

func scanKuduTestSchedule(scanner rowScanner) (shared.KuduTestSchedule, error) {
	var schedule shared.KuduTestSchedule
	var enabled, runCount int
	var maxRuns, endAt, nextRunAt, lastRunAt sql.NullInt64
	var tables, actions string
	if err := scanner.Scan(
		&schedule.ID, &schedule.Name, &schedule.ClusterID, &enabled, &schedule.IntervalSeconds,
		&maxRuns, &endAt, &tables, &actions, &runCount, &nextRunAt, &lastRunAt,
		&schedule.LastState, &schedule.LastMessage, &schedule.CreatedAtMs, &schedule.UpdatedAtMs,
	); err != nil {
		return schedule, err
	}
	schedule.Enabled = enabled == 1
	schedule.RunCount = runCount
	if maxRuns.Valid {
		value := int(maxRuns.Int64)
		schedule.MaxRuns = &value
	}
	if endAt.Valid {
		value := endAt.Int64
		schedule.EndAtMs = &value
	}
	if nextRunAt.Valid {
		value := nextRunAt.Int64
		schedule.NextRunAtMs = &value
	}
	if lastRunAt.Valid {
		value := lastRunAt.Int64
		schedule.LastRunAtMs = &value
	}
	if err := decodeJSON(tables, &schedule.Tables); err != nil {
		return schedule, err
	}
	if schedule.Tables == nil {
		schedule.Tables = make([]string, 0)
	}
	if err := decodeJSON(actions, &schedule.Actions); err != nil {
		return schedule, err
	}
	return schedule, nil
}

func (s *Server) kuduTestScheduleByID(id string) (shared.KuduTestSchedule, error) {
	return scanKuduTestSchedule(s.db.QueryRow(`SELECT `+kuduTestScheduleColumns+` FROM kudu_test_schedules WHERE id = ?`, id))
}

func kuduTestScheduleByIDTx(tx *sql.Tx, id string) (shared.KuduTestSchedule, error) {
	return scanKuduTestSchedule(tx.QueryRow(`SELECT `+kuduTestScheduleColumns+` FROM kudu_test_schedules WHERE id = ?`, id))
}

func clusterByIDTx(tx *sql.Tx, id int64) (shared.Cluster, error) {
	return scanCluster(tx.QueryRow(`SELECT `+clusterColumns+` FROM clusters WHERE id = ?`, id))
}

func onlineWorkerForCapabilityTx(tx *sql.Tx, capability string) (shared.Worker, error) {
	rows, err := tx.Query(`SELECT ` + workerColumns + ` FROM workers ORDER BY id`)
	if err != nil {
		return shared.Worker{}, err
	}
	defer rows.Close()
	for rows.Next() {
		worker, err := scanWorker(rows)
		if err != nil {
			return shared.Worker{}, err
		}
		if workerOnline(worker) && workerHasCapability(worker, capability) {
			return worker, nil
		}
	}
	return shared.Worker{}, sql.ErrNoRows
}

func (s *Server) handleKuduTestSchedules(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r, "admin"); !ok {
		return
	}
	rows, err := s.db.Query(`SELECT ` + kuduTestScheduleColumns + ` FROM kudu_test_schedules ORDER BY created_at_ms DESC, rowid DESC`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load test schedules")
		return
	}
	defer rows.Close()
	schedules := make([]shared.KuduTestSchedule, 0)
	for rows.Next() {
		schedule, err := scanKuduTestSchedule(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to decode test schedule")
			return
		}
		schedules = append(schedules, schedule)
	}
	writeJSON(w, http.StatusOK, schedules)
}

func (s *Server) handleCreateKuduTestSchedule(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	var request shared.KuduTestScheduleRequest
	if err := readJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	now := time.Now().UnixMilli()
	normalized, err := normalizeKuduTestScheduleRequest(request, nil, now)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	id, err := randomToken("ts_", 8)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create schedule id")
		return
	}
	tables, _ := json.Marshal(normalized.Tables)
	actions, _ := json.Marshal(normalized.Actions)
	var nextRunAt any
	if normalized.Enabled {
		nextRunAt = now + int64(normalized.IntervalSeconds)*1000
	}
	tx, err := s.db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create test schedule")
		return
	}
	defer tx.Rollback()
	cluster, err := clusterByIDTx(tx, request.ClusterID)
	if err != nil {
		writeError(w, http.StatusNotFound, "cluster not found")
		return
	}
	if cluster.Type != "kudu" || !cluster.Enabled {
		writeError(w, http.StatusBadRequest, "cluster must be an enabled Kudu cluster")
		return
	}
	_, err = tx.Exec(`INSERT INTO kudu_test_schedules(id, name, cluster_id, enabled, interval_seconds, max_runs, end_at_ms, tables, actions, next_run_at_ms, created_at_ms, updated_at_ms) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, normalized.Name, cluster.ID, boolInt(normalized.Enabled), normalized.IntervalSeconds, nullableInt(normalized.MaxRuns), nullableInt64(normalized.EndAtMs), string(tables), string(actions), nextRunAt, now, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create test schedule")
		return
	}
	schedule, err := kuduTestScheduleByIDTx(tx, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load test schedule")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create test schedule")
		return
	}
	s.audit(user, r, "kudu.test_schedule.create", "kudu_test_schedule", id, map[string]any{"cluster_id": cluster.ID, "interval_seconds": schedule.IntervalSeconds})
	writeJSON(w, http.StatusCreated, schedule)
}

func (s *Server) handleUpdateKuduTestSchedule(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	var request shared.KuduTestScheduleRequest
	if err := readJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	id := r.PathValue("id")
	now := time.Now().UnixMilli()
	tx, err := s.db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update test schedule")
		return
	}
	defer tx.Rollback()
	existing, err := kuduTestScheduleByIDTx(tx, id)
	if err != nil {
		writeError(w, http.StatusNotFound, "test schedule not found")
		return
	}
	if request.ClusterID != 0 && request.ClusterID != existing.ClusterID {
		writeError(w, http.StatusBadRequest, "schedule cluster cannot be changed")
		return
	}
	if kuduTestScheduleRunningTx(tx, id) {
		writeWorkerJobError(w, jobConflict("test schedule is running"))
		return
	}
	normalized, err := normalizeKuduTestScheduleRequest(request, &existing, now)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if normalized.Enabled {
		candidate := existing
		candidate.MaxRuns = normalized.MaxRuns
		candidate.EndAtMs = normalized.EndAtMs
		if reason := kuduTestScheduleLimitReason(candidate, now); reason != "" {
			writeError(w, http.StatusBadRequest, reason)
			return
		}
	}
	tables, _ := json.Marshal(normalized.Tables)
	actions, _ := json.Marshal(normalized.Actions)
	var nextRunAt any
	if normalized.Enabled {
		nextRunAt = now + int64(normalized.IntervalSeconds)*1000
	}
	_, err = tx.Exec(`UPDATE kudu_test_schedules SET name = ?, enabled = ?, interval_seconds = ?, max_runs = ?, end_at_ms = ?, tables = ?, actions = ?, next_run_at_ms = ?, updated_at_ms = ? WHERE id = ?`,
		normalized.Name, boolInt(normalized.Enabled), normalized.IntervalSeconds, nullableInt(normalized.MaxRuns), nullableInt64(normalized.EndAtMs), string(tables), string(actions), nextRunAt, now, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update test schedule")
		return
	}
	schedule, err := kuduTestScheduleByIDTx(tx, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load test schedule")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update test schedule")
		return
	}
	s.audit(user, r, "kudu.test_schedule.update", "kudu_test_schedule", id, map[string]any{"cluster_id": schedule.ClusterID, "interval_seconds": schedule.IntervalSeconds})
	writeJSON(w, http.StatusOK, schedule)
}

func (s *Server) handleDeleteKuduTestSchedule(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	id := r.PathValue("id")
	tx, err := s.db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete test schedule")
		return
	}
	defer tx.Rollback()
	if _, err := kuduTestScheduleByIDTx(tx, id); err != nil {
		writeError(w, http.StatusNotFound, "test schedule not found")
		return
	}
	if kuduTestScheduleRunningTx(tx, id) {
		writeWorkerJobError(w, jobConflict("test schedule is running"))
		return
	}
	if _, err := tx.Exec(`DELETE FROM kudu_test_schedules WHERE id = ?`, id); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete test schedule")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete test schedule")
		return
	}
	s.audit(user, r, "kudu.test_schedule.delete", "kudu_test_schedule", id, nil)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleToggleKuduTestSchedule(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	var request shared.KuduTestToggleRequest
	if err := readJSON(r, &request); err != nil || request.Enabled == nil {
		writeError(w, http.StatusBadRequest, "enabled is required")
		return
	}
	id := r.PathValue("id")
	now := time.Now().UnixMilli()
	tx, err := s.db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to toggle test schedule")
		return
	}
	defer tx.Rollback()
	schedule, err := kuduTestScheduleByIDTx(tx, id)
	if err != nil {
		writeError(w, http.StatusNotFound, "test schedule not found")
		return
	}
	if *request.Enabled {
		if reason := kuduTestScheduleLimitReason(schedule, now); reason != "" {
			writeError(w, http.StatusBadRequest, reason)
			return
		}
	}
	var nextRunAt any
	if *request.Enabled {
		nextRunAt = now + int64(schedule.IntervalSeconds)*1000
	}
	if _, err := tx.Exec(`UPDATE kudu_test_schedules SET enabled = ?, next_run_at_ms = ?, updated_at_ms = ? WHERE id = ?`, boolInt(*request.Enabled), nextRunAt, now, id); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to toggle test schedule")
		return
	}
	schedule, err = kuduTestScheduleByIDTx(tx, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load test schedule")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to toggle test schedule")
		return
	}
	s.audit(user, r, "kudu.test_schedule.toggle", "kudu_test_schedule", id, map[string]any{"enabled": schedule.Enabled})
	writeJSON(w, http.StatusOK, schedule)
}

func (s *Server) handleRunKuduTestSchedule(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	var request shared.KuduTestScheduleRunRequest
	if r.Body != nil {
		if err := readJSON(r, &request); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid request")
			return
		}
	}
	idempotencyKey := strings.TrimSpace(request.IdempotencyKey)
	if len(idempotencyKey) > 200 || strings.IndexFunc(idempotencyKey, unicode.IsControl) >= 0 {
		writeWorkerJobError(w, invalidJob("invalid idempotency key"))
		return
	}
	job, err := s.submitKuduTestSchedule(r.PathValue("id"), "MANUAL", idempotencyKey, user, r)
	if err != nil {
		writeWorkerJobError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, workerJobForBrowser(job))
}

func (s *Server) handleKuduTestScheduleRuns(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r, "admin"); !ok {
		return
	}
	id := r.PathValue("id")
	if _, err := s.kuduTestScheduleByID(id); err != nil {
		writeError(w, http.StatusNotFound, "test schedule not found")
		return
	}
	rows, err := s.db.Query(`SELECT id, schedule_id, trigger, started_at_ms, finished_at_ms, state, message, tables FROM kudu_test_schedule_runs WHERE schedule_id = ? ORDER BY started_at_ms DESC LIMIT ?`, id, kuduTestHistoryLimit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load schedule runs")
		return
	}
	defer rows.Close()
	runs := make([]shared.KuduTestRun, 0)
	for rows.Next() {
		run, err := scanKuduTestRun(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to decode schedule run")
			return
		}
		runs = append(runs, run)
	}
	writeJSON(w, http.StatusOK, runs)
}

func scanKuduTestRun(scanner rowScanner) (shared.KuduTestRun, error) {
	var run shared.KuduTestRun
	var finishedAt sql.NullInt64
	var tables string
	if err := scanner.Scan(&run.ID, &run.ScheduleID, &run.Trigger, &run.StartedAtMs, &finishedAt, &run.State, &run.Message, &tables); err != nil {
		return run, err
	}
	if finishedAt.Valid {
		value := finishedAt.Int64
		run.FinishedAtMs = &value
	}
	if err := decodeJSON(tables, &run.Tables); err != nil {
		return run, err
	}
	if run.Tables == nil {
		run.Tables = make([]shared.KuduTestTableResult, 0)
	}
	return run, nil
}

func normalizeKuduTestScheduleRequest(request shared.KuduTestScheduleRequest, existing *shared.KuduTestSchedule, now int64) (normalizedKuduTestSchedule, error) {
	var result normalizedKuduTestSchedule
	result.Name = strings.TrimSpace(request.Name)
	if result.Name == "" {
		if existing != nil {
			result.Name = existing.Name
		} else {
			result.Name = "备份测试 " + time.UnixMilli(now).Format("01-02 15:04")
		}
	}
	if len(result.Name) > 64 || strings.IndexFunc(result.Name, func(r rune) bool { return r < 32 }) >= 0 {
		return result, fmt.Errorf("invalid schedule name")
	}
	if request.IntervalSeconds != nil {
		result.IntervalSeconds = *request.IntervalSeconds
	} else if existing != nil {
		result.IntervalSeconds = existing.IntervalSeconds
	} else {
		result.IntervalSeconds = kuduTestDefaultInterval
	}
	if result.IntervalSeconds < kuduTestMinInterval || result.IntervalSeconds > kuduTestMaxInterval {
		return result, fmt.Errorf("interval_seconds must be between %d and %d", kuduTestMinInterval, kuduTestMaxInterval)
	}
	if request.ClearMaxRuns {
		result.MaxRuns = nil
	} else if request.MaxRuns != nil {
		value := *request.MaxRuns
		result.MaxRuns = &value
	} else if existing != nil {
		result.MaxRuns = existing.MaxRuns
	}
	if result.MaxRuns != nil && (*result.MaxRuns < 1 || *result.MaxRuns > kuduTestMaxRunsLimit) {
		return result, fmt.Errorf("max_runs must be between 1 and %d", kuduTestMaxRunsLimit)
	}
	if request.ClearEndAtMs {
		result.EndAtMs = nil
	} else if request.EndAtMs != nil {
		value := *request.EndAtMs
		if value <= now {
			return result, fmt.Errorf("end_at_ms must be in the future")
		}
		result.EndAtMs = &value
	} else if existing != nil {
		result.EndAtMs = existing.EndAtMs
	}
	if request.Enabled != nil {
		result.Enabled = *request.Enabled
	} else if existing != nil {
		result.Enabled = existing.Enabled
	} else {
		result.Enabled = true
	}
	tables, err := normalizeKuduTestTables(request.Tables)
	if err != nil {
		return result, err
	}
	result.Tables = tables
	actions, err := normalizeKuduTestActions(request.Actions)
	if err != nil {
		return result, err
	}
	result.Actions = actions
	return result, nil
}

func normalizeKuduTestTables(values []string) ([]string, error) {
	if len(values) == 0 {
		return nil, fmt.Errorf("at least one table is required")
	}
	seen := make(map[string]bool)
	tables := make([]string, 0, len(values))
	for _, raw := range values {
		table := strings.TrimSpace(raw)
		if table == "" {
			continue
		}
		if _, err := kuduResourceName("t", table); err != nil {
			return nil, err
		}
		normalized := table
		if len(normalized) >= len("impala::") && strings.EqualFold(normalized[:len("impala::")], "impala::") {
			normalized = strings.TrimSpace(normalized[len("impala::"):])
		}
		database, _, _ := strings.Cut(normalized, ".")
		if strings.EqualFold(database, "sys") || strings.EqualFold(database, "kudu") {
			return nil, fmt.Errorf("Kudu system tables cannot be tested: %s", table)
		}
		if !seen[table] {
			seen[table] = true
			tables = append(tables, table)
		}
	}
	if len(tables) == 0 {
		return nil, fmt.Errorf("at least one table is required")
	}
	if len(tables) > kuduTestMaxTables {
		return nil, fmt.Errorf("at most %d tables can be tested", kuduTestMaxTables)
	}
	return tables, nil
}

func normalizeKuduTestActions(raw *shared.KuduTestActionsRequest) (shared.KuduTestActions, error) {
	var actions shared.KuduTestActions
	deleteCount, addCount := 5, 5
	columnType, columnMode := "STRING", "REPLACE"
	if raw != nil {
		if raw.DeleteRows != nil {
			actions.DeleteRows = *raw.DeleteRows
		}
		if raw.DeleteCount != nil {
			deleteCount = *raw.DeleteCount
		}
		if raw.AddRows != nil {
			actions.AddRows = *raw.AddRows
		}
		if raw.AddCount != nil {
			addCount = *raw.AddCount
		}
		if raw.AddColumn != nil {
			actions.AddColumn = *raw.AddColumn
		}
		if raw.ColumnType != nil && strings.TrimSpace(*raw.ColumnType) != "" {
			columnType = strings.ToUpper(strings.TrimSpace(*raw.ColumnType))
		}
		if raw.ColumnMode != nil && strings.TrimSpace(*raw.ColumnMode) != "" {
			columnMode = strings.ToUpper(strings.TrimSpace(*raw.ColumnMode))
		}
	}
	if !actions.DeleteRows && !actions.AddRows && !actions.AddColumn {
		return actions, fmt.Errorf("at least one test action is required")
	}
	if actions.DeleteRows && (deleteCount < 1 || deleteCount > 100) {
		return actions, fmt.Errorf("delete_count must be between 1 and 100")
	}
	if actions.AddRows && (addCount < 1 || addCount > 100) {
		return actions, fmt.Errorf("add_count must be between 1 and 100")
	}
	switch columnType {
	case "STRING", "INT32", "INT64", "DOUBLE", "BOOL":
	default:
		return actions, fmt.Errorf("unsupported column_type: %s", columnType)
	}
	switch columnMode {
	case "REPLACE", "ONCE":
	default:
		return actions, fmt.Errorf("unsupported column_mode: %s", columnMode)
	}
	actions.DeleteCount = deleteCount
	actions.AddCount = addCount
	actions.ColumnType = columnType
	actions.ColumnMode = columnMode
	return actions, nil
}

func kuduTestScheduleRunningTx(tx *sql.Tx, scheduleID string) bool {
	var count int
	return tx.QueryRow(`SELECT COUNT(*) FROM kudu_test_schedule_runs WHERE schedule_id = ? AND finished_at_ms IS NULL`, scheduleID).Scan(&count) == nil && count > 0
}

func kuduTestScheduleLimitReason(schedule shared.KuduTestSchedule, now int64) string {
	if schedule.MaxRuns != nil && schedule.RunCount >= *schedule.MaxRuns {
		return "maximum run count reached"
	}
	if schedule.EndAtMs != nil && now >= *schedule.EndAtMs {
		return "schedule end time reached"
	}
	return ""
}

func (s *Server) submitKuduTestSchedule(id, trigger, idempotencyKey string, user authUser, r *http.Request) (shared.WorkerJob, error) {
	now := time.Now().UnixMilli()
	tx, err := s.db.Begin()
	if err != nil {
		return shared.WorkerJob{}, err
	}
	defer tx.Rollback()
	schedule, err := kuduTestScheduleByIDTx(tx, id)
	if err != nil {
		return shared.WorkerJob{}, &workerJobError{status: http.StatusNotFound, message: "test schedule not found"}
	}
	runID := ""
	if idempotencyKey != "" {
		runID = "ktr_" + hashToken(id+"\x00"+idempotencyKey)
		jobKey := fmt.Sprintf("schedule:%s:%s:%s", schedule.ID, trigger, runID)
		existing, queryErr := scanWorkerJob(tx.QueryRow(`SELECT `+workerJobColumns+` FROM worker_jobs WHERE idempotency_key = ? ORDER BY created_at ASC LIMIT 1`, jobKey))
		if queryErr == nil {
			return existing, nil
		}
		if !errors.Is(queryErr, sql.ErrNoRows) {
			return shared.WorkerJob{}, queryErr
		}
	}
	if kuduTestScheduleRunningTx(tx, id) {
		return shared.WorkerJob{}, jobConflict("previous test schedule run has not finished")
	}
	if runID == "" {
		runID, err = randomToken("ktr_", 8)
		if err != nil {
			return shared.WorkerJob{}, err
		}
	}
	job, err := s.createKuduTestJobTx(tx, schedule, trigger, runID)
	if err != nil {
		return shared.WorkerJob{}, err
	}
	if _, err := tx.Exec(`INSERT INTO kudu_test_schedule_runs(id, schedule_id, job_id, trigger, started_at_ms, state, tables) VALUES(?, ?, ?, ?, ?, 'RUNNING', '[]')`, runID, schedule.ID, job.ID, trigger, now); err != nil {
		return shared.WorkerJob{}, err
	}
	if _, err := tx.Exec(`UPDATE kudu_test_schedules SET next_run_at_ms = NULL, updated_at_ms = ? WHERE id = ?`, now, schedule.ID); err != nil {
		return shared.WorkerJob{}, err
	}
	if err := trimKuduTestScheduleRunsTx(tx, schedule.ID); err != nil {
		return shared.WorkerJob{}, err
	}
	if err := tx.Commit(); err != nil {
		return shared.WorkerJob{}, err
	}
	if trigger == "MANUAL" {
		s.audit(user, r, "kudu.test_schedule.run", "kudu_test_schedule", schedule.ID, map[string]any{"run_id": runID, "job_id": job.ID, "trigger": trigger})
		s.audit(user, r, "worker.job.create", "worker_job", job.ID, map[string]any{"worker_id": job.WorkerID, "cluster_id": job.ClusterID, "operation": job.Operation, "schedule_id": schedule.ID})
	}
	return job, nil
}

func (s *Server) createKuduTestJobTx(tx *sql.Tx, schedule shared.KuduTestSchedule, trigger, runID string) (shared.WorkerJob, error) {
	worker, err := onlineWorkerForCapabilityTx(tx, "kudu")
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return shared.WorkerJob{}, jobConflict("no online Kudu worker is available")
		}
		return shared.WorkerJob{}, err
	}
	cluster, err := clusterByIDTx(tx, schedule.ClusterID)
	if err != nil {
		return shared.WorkerJob{}, fmt.Errorf("cluster not found")
	}
	payload, err := json.Marshal(struct {
		Tables  []string               `json:"tables"`
		Actions shared.KuduTestActions `json:"actions"`
	}{Tables: schedule.Tables, Actions: schedule.Actions})
	if err != nil {
		return shared.WorkerJob{}, err
	}
	idempotencyKey := fmt.Sprintf("schedule:%s:%s:%s", schedule.ID, trigger, runID)
	job, _, err := s.createWorkerJobTx(tx, worker.ID, cluster, "kudu.test.run", payload, idempotencyKey)
	if err != nil {
		return shared.WorkerJob{}, err
	}
	return job, nil
}

func (s *Server) runDueKuduTestSchedules(now int64) error {
	rows, err := s.db.Query(`SELECT id FROM kudu_test_schedules WHERE enabled = 1 ORDER BY created_at_ms`)
	if err != nil {
		return err
	}
	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	var firstErr error
	for _, id := range ids {
		if err := s.runDueKuduTestSchedule(id, now); err != nil {
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func (s *Server) runDueKuduTestSchedule(id string, now int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	schedule, err := kuduTestScheduleByIDTx(tx, id)
	if err != nil {
		return err
	}
	if reason := kuduTestScheduleLimitReason(schedule, now); reason != "" {
		message := reason
		if _, err := tx.Exec(`UPDATE kudu_test_schedules SET enabled = 0, next_run_at_ms = NULL, last_state = 'PAUSED', last_message = ?, updated_at_ms = ? WHERE id = ?`, message, now, id); err != nil {
			return err
		}
		if err := auditScheduleTx(tx, "kudu.test_schedule.auto_pause", id, map[string]any{"reason": reason}); err != nil {
			return err
		}
		return tx.Commit()
	}
	if !schedule.Enabled || schedule.NextRunAtMs == nil || *schedule.NextRunAtMs > now {
		return tx.Commit()
	}
	if kuduTestScheduleRunningTx(tx, id) {
		return tx.Commit()
	}
	runID, err := randomToken("ktr_", 8)
	if err != nil {
		return err
	}
	job, jobErr := s.createKuduTestJobTx(tx, schedule, "SCHEDULE", runID)
	if jobErr != nil {
		message := jobErr.Error()
		if _, err := tx.Exec(`INSERT INTO kudu_test_schedule_runs(id, schedule_id, trigger, started_at_ms, finished_at_ms, state, message, tables) VALUES(?, ?, 'SCHEDULE', ?, ?, 'SKIPPED', ?, '[]')`, runID, id, now, now, message); err != nil {
			return err
		}
		next := now + int64(schedule.IntervalSeconds)*1000
		if _, err := tx.Exec(`UPDATE kudu_test_schedules SET next_run_at_ms = ?, last_run_at_ms = ?, last_state = 'SKIPPED', last_message = ?, updated_at_ms = ? WHERE id = ?`, next, now, message, now, id); err != nil {
			return err
		}
		if err := trimKuduTestScheduleRunsTx(tx, id); err != nil {
			return err
		}
		if err := auditScheduleTx(tx, "kudu.test_schedule.skip", id, map[string]any{"run_id": runID, "message": message}); err != nil {
			return err
		}
		return tx.Commit()
	}
	if _, err := tx.Exec(`INSERT INTO kudu_test_schedule_runs(id, schedule_id, job_id, trigger, started_at_ms, state, tables) VALUES(?, ?, ?, 'SCHEDULE', ?, 'RUNNING', '[]')`, runID, id, job.ID, now); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE kudu_test_schedules SET next_run_at_ms = NULL, updated_at_ms = ? WHERE id = ?`, now, id); err != nil {
		return err
	}
	if err := trimKuduTestScheduleRunsTx(tx, id); err != nil {
		return err
	}
	if err := auditScheduleTx(tx, "kudu.test_schedule.submit", id, map[string]any{"run_id": runID, "job_id": job.ID, "trigger": "SCHEDULE"}); err != nil {
		return err
	}
	return tx.Commit()
}

func finishScheduleRunForJobTx(tx *sql.Tx, jobID, status, message string, result json.RawMessage, finishedAt int64) error {
	var runID string
	err := tx.QueryRow(`SELECT id FROM kudu_test_schedule_runs WHERE job_id = ? AND finished_at_ms IS NULL`, jobID).Scan(&runID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return finishScheduleRunTx(tx, runID, status, message, result, finishedAt)
}

func finishScheduleRunTx(tx *sql.Tx, runID, status, message string, result json.RawMessage, finishedAt int64) error {
	var scheduleID string
	err := tx.QueryRow(`SELECT schedule_id FROM kudu_test_schedule_runs WHERE id = ? AND finished_at_ms IS NULL`, runID).Scan(&scheduleID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	state := strings.ToUpper(status)
	tables := scheduleResultTables(result)
	tablesJSON, _ := json.Marshal(tables)
	if _, err := tx.Exec(`UPDATE kudu_test_schedule_runs SET finished_at_ms = ?, state = ?, message = ?, tables = ? WHERE id = ?`, finishedAt, state, message, string(tablesJSON), runID); err != nil {
		return err
	}
	schedule, err := kuduTestScheduleByIDTx(tx, scheduleID)
	if err != nil {
		return err
	}
	runCount := schedule.RunCount + 1
	enabled := schedule.Enabled && kuduTestScheduleLimitReason(shared.KuduTestSchedule{RunCount: runCount, MaxRuns: schedule.MaxRuns, EndAtMs: schedule.EndAtMs}, finishedAt) == ""
	var nextRunAt any
	if enabled {
		nextRunAt = finishedAt + int64(schedule.IntervalSeconds)*1000
	}
	if _, err := tx.Exec(`UPDATE kudu_test_schedules SET enabled = ?, run_count = ?, next_run_at_ms = ?, last_run_at_ms = ?, last_state = ?, last_message = ?, updated_at_ms = ? WHERE id = ?`, boolInt(enabled), runCount, nextRunAt, finishedAt, state, message, finishedAt, scheduleID); err != nil {
		return err
	}
	if err := trimKuduTestScheduleRunsTx(tx, scheduleID); err != nil {
		return err
	}
	return auditScheduleTx(tx, "kudu.test_schedule.complete", scheduleID, map[string]any{"run_id": runID, "state": state})
}

func scheduleResultMessage(status string, result json.RawMessage) string {
	if status == "canceled" {
		return "canceled"
	}
	if status == "failed" {
		return "job failed"
	}
	var payload struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(result, &payload) == nil {
		return payload.Message
	}
	return ""
}

func scheduleResultTables(result json.RawMessage) []shared.KuduTestTableResult {
	var payload struct {
		Tables []shared.KuduTestTableResult `json:"tables"`
	}
	if json.Unmarshal(result, &payload) != nil || payload.Tables == nil {
		return make([]shared.KuduTestTableResult, 0)
	}
	return payload.Tables
}

func trimKuduTestScheduleRunsTx(tx *sql.Tx, scheduleID string) error {
	_, err := tx.Exec(`DELETE FROM kudu_test_schedule_runs WHERE schedule_id = ? AND id NOT IN (
		SELECT id FROM kudu_test_schedule_runs WHERE schedule_id = ? ORDER BY started_at_ms DESC, id DESC LIMIT ?
	)`, scheduleID, scheduleID, kuduTestHistoryLimit)
	return err
}

func auditScheduleTx(tx *sql.Tx, action, scheduleID string, detail any) error {
	payload, _ := json.Marshal(detail)
	_, err := tx.Exec(`INSERT INTO audit_logs(username, action, target_type, target_id, detail, ip) VALUES('scheduler', ?, 'kudu_test_schedule', ?, ?, '')`, action, scheduleID, string(payload))
	return err
}

func reconcileScheduleRunsTx(tx *sql.Tx, now int64) error {
	rows, err := tx.Query(`SELECT r.id, r.job_id, j.status, j.error, j.result FROM kudu_test_schedule_runs r LEFT JOIN worker_jobs j ON j.id = r.job_id WHERE r.finished_at_ms IS NULL`)
	if err != nil {
		return err
	}
	type pendingRun struct {
		id     string
		jobID  string
		status sql.NullString
		err    sql.NullString
		result sql.NullString
	}
	pending := make([]pendingRun, 0)
	for rows.Next() {
		var run pendingRun
		if err := rows.Scan(&run.id, &run.jobID, &run.status, &run.err, &run.result); err != nil {
			rows.Close()
			return err
		}
		pending = append(pending, run)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, run := range pending {
		if !run.status.Valid {
			if err := finishScheduleRunTx(tx, run.id, "failed", "worker job no longer exists", nil, now); err != nil {
				return err
			}
			continue
		}
		if run.status.String != "success" && run.status.String != "failed" && run.status.String != "canceled" {
			continue
		}
		message := run.err.String
		if message == "" {
			message = scheduleResultMessage(run.status.String, json.RawMessage(run.result.String))
		}
		var result json.RawMessage
		if run.result.Valid && run.result.String != "" {
			result = json.RawMessage(run.result.String)
		}
		if err := finishScheduleRunForJobTx(tx, run.jobID, run.status.String, message, result, now); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) kuduMaintenanceLoop() {
	ticker := time.NewTicker(kuduTestScheduleScanInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-ticker.C:
			now := time.Now()
			if err := s.recoverExpiredWorkerJobs(); err != nil {
				log.Printf("recover expired worker jobs: %v", err)
			}
			if err := s.runDueKuduTestSchedules(now.UnixMilli()); err != nil {
				log.Printf("run due Kudu test schedules: %v", err)
			}
		}
	}
}

func nullableInt(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}

func nullableInt64(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}
