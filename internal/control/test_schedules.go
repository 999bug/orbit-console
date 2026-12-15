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
	testScheduleScanInterval    = 5 * time.Second
	testScheduleDefaultInterval = 300
	testScheduleMinInterval     = 60
	testScheduleMaxInterval     = 86400
	testScheduleMaxRunsLimit    = 10000
	testScheduleMaxTargets      = 50
	testScheduleHistoryLimit    = 20
)

const kuduTestHistoryLimit = testScheduleHistoryLimit

const testScheduleColumns = `s.id, s.name, s.cluster_id, c.type, s.enabled, s.interval_seconds, s.max_runs, s.end_at_ms, s.targets, s.actions, s.run_count, s.next_run_at_ms, s.last_run_at_ms, s.last_state, s.last_message, s.created_at_ms, s.updated_at_ms`

type normalizedTestSchedule struct {
	Name            string
	Enabled         bool
	IntervalSeconds int
	MaxRuns         *int
	EndAtMs         *int64
	Targets         []string
	Actions         json.RawMessage
}

func clusterByIDTx(tx *sql.Tx, id int64) (shared.Cluster, error) {
	return scanCluster(tx.QueryRow(`SELECT `+clusterColumns+` FROM clusters WHERE id = ?`, id))
}

func scanTestSchedule(scanner rowScanner) (shared.TestSchedule, error) {
	var schedule shared.TestSchedule
	var enabled, runCount int
	var maxRuns, endAt, nextRunAt, lastRunAt sql.NullInt64
	var targets, actions string
	if err := scanner.Scan(
		&schedule.ID, &schedule.Name, &schedule.ClusterID, &schedule.ClusterType, &enabled, &schedule.IntervalSeconds,
		&maxRuns, &endAt, &targets, &actions, &runCount, &nextRunAt, &lastRunAt,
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
	if err := decodeJSON(targets, &schedule.Targets); err != nil {
		return schedule, err
	}
	if schedule.Targets == nil {
		schedule.Targets = make([]string, 0)
	}
	schedule.Actions = json.RawMessage(actions)
	if len(schedule.Actions) == 0 || string(schedule.Actions) == "null" {
		schedule.Actions = json.RawMessage(`{}`)
	}
	return schedule, nil
}

func (s *Server) testScheduleByID(id string) (shared.TestSchedule, error) {
	return scanTestSchedule(s.db.QueryRow(`SELECT `+testScheduleColumns+` FROM test_schedules s JOIN clusters c ON c.id = s.cluster_id WHERE s.id = ?`, id))
}

func testScheduleByIDTx(tx *sql.Tx, id string) (shared.TestSchedule, error) {
	return scanTestSchedule(tx.QueryRow(`SELECT `+testScheduleColumns+` FROM test_schedules s JOIN clusters c ON c.id = s.cluster_id WHERE s.id = ?`, id))
}

func (s *Server) listTestSchedules(clusterType string) ([]shared.TestSchedule, error) {
	query := `SELECT ` + testScheduleColumns + ` FROM test_schedules s JOIN clusters c ON c.id = s.cluster_id`
	args := make([]any, 0, 1)
	if clusterType != "" {
		query += ` WHERE c.type = ?`
		args = append(args, clusterType)
	}
	query += ` ORDER BY s.created_at_ms DESC, s.rowid DESC`
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	schedules := make([]shared.TestSchedule, 0)
	for rows.Next() {
		schedule, err := scanTestSchedule(rows)
		if err != nil {
			return nil, err
		}
		schedules = append(schedules, schedule)
	}
	return schedules, nil
}

func (s *Server) handleTestSchedules(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r, "admin"); !ok {
		return
	}
	clusterType := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("cluster_type")))
	schedules, err := s.listTestSchedules(clusterType)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load test schedules")
		return
	}
	writeJSON(w, http.StatusOK, schedules)
}

func (s *Server) handleCreateTestSchedule(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	var request shared.TestScheduleRequest
	if err := readJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	schedule, err := s.createTestScheduleRecord(request, "", user, r)
	if err != nil {
		writeWorkerJobError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, schedule)
}

func (s *Server) createTestScheduleRecord(request shared.TestScheduleRequest, forcedType string, user authUser, r *http.Request) (shared.TestSchedule, error) {
	now := time.Now().UnixMilli()
	cluster, err := s.clusterByID(request.ClusterID)
	if err != nil {
		return shared.TestSchedule{}, &workerJobError{status: http.StatusNotFound, message: "cluster not found"}
	}
	if forcedType != "" && cluster.Type != forcedType {
		return shared.TestSchedule{}, &workerJobError{status: http.StatusBadRequest, message: "cluster must be a " + strings.ToUpper(forcedType) + " cluster"}
	}
	if !cluster.Enabled {
		return shared.TestSchedule{}, &workerJobError{status: http.StatusBadRequest, message: "cluster must be an enabled " + strings.ToUpper(cluster.Type) + " cluster"}
	}
	normalized, err := normalizeTestScheduleRequest(cluster, request, nil, now)
	if err != nil {
		return shared.TestSchedule{}, &workerJobError{status: http.StatusBadRequest, message: err.Error()}
	}
	id, err := randomToken("ts_", 8)
	if err != nil {
		return shared.TestSchedule{}, &workerJobError{status: http.StatusInternalServerError, message: "failed to create schedule id"}
	}
	targets, _ := json.Marshal(normalized.Targets)
	actions := string(normalized.Actions)
	var nextRunAt any
	if normalized.Enabled {
		nextRunAt = now + int64(normalized.IntervalSeconds)*1000
	}
	tx, err := s.db.Begin()
	if err != nil {
		return shared.TestSchedule{}, &workerJobError{status: http.StatusInternalServerError, message: "failed to create test schedule"}
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO test_schedules(id, name, cluster_id, enabled, interval_seconds, max_runs, end_at_ms, targets, actions, next_run_at_ms, created_at_ms, updated_at_ms) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, normalized.Name, cluster.ID, boolInt(normalized.Enabled), normalized.IntervalSeconds, nullableInt(normalized.MaxRuns), nullableInt64(normalized.EndAtMs), string(targets), actions, nextRunAt, now, now); err != nil {
		return shared.TestSchedule{}, &workerJobError{status: http.StatusInternalServerError, message: "failed to create test schedule"}
	}
	schedule, err := testScheduleByIDTx(tx, id)
	if err != nil {
		return shared.TestSchedule{}, &workerJobError{status: http.StatusInternalServerError, message: "failed to load test schedule"}
	}
	if err := tx.Commit(); err != nil {
		return shared.TestSchedule{}, &workerJobError{status: http.StatusInternalServerError, message: "failed to create test schedule"}
	}
	s.audit(user, r, scheduleAuditAction(cluster.Type, "create"), scheduleTargetType(cluster.Type), id, map[string]any{"cluster_id": cluster.ID, "interval_seconds": schedule.IntervalSeconds})
	return schedule, nil
}

func (s *Server) handleUpdateTestSchedule(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	var request shared.TestScheduleRequest
	if err := readJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	schedule, err := s.updateTestScheduleRecord(r.PathValue("id"), request, "", user, r)
	if err != nil {
		writeWorkerJobError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, schedule)
}

func (s *Server) updateTestScheduleRecord(id string, request shared.TestScheduleRequest, forcedType string, user authUser, r *http.Request) (shared.TestSchedule, error) {
	now := time.Now().UnixMilli()
	tx, err := s.db.Begin()
	if err != nil {
		return shared.TestSchedule{}, &workerJobError{status: http.StatusInternalServerError, message: "failed to update test schedule"}
	}
	defer tx.Rollback()
	existing, err := testScheduleByIDTx(tx, id)
	if err != nil || (forcedType != "" && existing.ClusterType != forcedType) {
		return shared.TestSchedule{}, &workerJobError{status: http.StatusNotFound, message: "test schedule not found"}
	}
	if request.ClusterID != 0 && request.ClusterID != existing.ClusterID {
		return shared.TestSchedule{}, &workerJobError{status: http.StatusBadRequest, message: "schedule cluster cannot be changed"}
	}
	if testScheduleRunningTx(tx, id) {
		return shared.TestSchedule{}, jobConflict("test schedule is running")
	}
	cluster, err := clusterByIDTx(tx, existing.ClusterID)
	if err != nil {
		return shared.TestSchedule{}, &workerJobError{status: http.StatusInternalServerError, message: "cluster not found"}
	}
	normalized, err := normalizeTestScheduleRequest(cluster, request, &existing, now)
	if err != nil {
		return shared.TestSchedule{}, &workerJobError{status: http.StatusBadRequest, message: err.Error()}
	}
	if normalized.Enabled {
		candidate := existing
		candidate.MaxRuns = normalized.MaxRuns
		candidate.EndAtMs = normalized.EndAtMs
		if reason := testScheduleLimitReason(candidate, now); reason != "" {
			return shared.TestSchedule{}, &workerJobError{status: http.StatusBadRequest, message: reason}
		}
	}
	targets, _ := json.Marshal(normalized.Targets)
	var nextRunAt any
	if normalized.Enabled {
		nextRunAt = now + int64(normalized.IntervalSeconds)*1000
	}
	_, err = tx.Exec(`UPDATE test_schedules SET name = ?, enabled = ?, interval_seconds = ?, max_runs = ?, end_at_ms = ?, targets = ?, actions = ?, next_run_at_ms = ?, updated_at_ms = ? WHERE id = ?`,
		normalized.Name, boolInt(normalized.Enabled), normalized.IntervalSeconds, nullableInt(normalized.MaxRuns), nullableInt64(normalized.EndAtMs), string(targets), string(normalized.Actions), nextRunAt, now, id)
	if err != nil {
		return shared.TestSchedule{}, &workerJobError{status: http.StatusInternalServerError, message: "failed to update test schedule"}
	}
	schedule, err := testScheduleByIDTx(tx, id)
	if err != nil {
		return shared.TestSchedule{}, &workerJobError{status: http.StatusInternalServerError, message: "failed to load test schedule"}
	}
	if err := tx.Commit(); err != nil {
		return shared.TestSchedule{}, &workerJobError{status: http.StatusInternalServerError, message: "failed to update test schedule"}
	}
	s.audit(user, r, scheduleAuditAction(cluster.Type, "update"), scheduleTargetType(cluster.Type), id, map[string]any{"cluster_id": schedule.ClusterID, "interval_seconds": schedule.IntervalSeconds})
	return schedule, nil
}

func (s *Server) handleDeleteTestSchedule(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	if err := s.deleteTestScheduleRecord(r.PathValue("id"), "", user, r); err != nil {
		writeWorkerJobError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) deleteTestScheduleRecord(id, forcedType string, user authUser, r *http.Request) error {
	tx, err := s.db.Begin()
	if err != nil {
		return &workerJobError{status: http.StatusInternalServerError, message: "failed to delete test schedule"}
	}
	defer tx.Rollback()
	existing, err := testScheduleByIDTx(tx, id)
	if err != nil || (forcedType != "" && existing.ClusterType != forcedType) {
		return &workerJobError{status: http.StatusNotFound, message: "test schedule not found"}
	}
	if testScheduleRunningTx(tx, id) {
		return jobConflict("test schedule is running")
	}
	if _, err := tx.Exec(`DELETE FROM test_schedules WHERE id = ?`, id); err != nil {
		return &workerJobError{status: http.StatusInternalServerError, message: "failed to delete test schedule"}
	}
	if err := tx.Commit(); err != nil {
		return &workerJobError{status: http.StatusInternalServerError, message: "failed to delete test schedule"}
	}
	s.audit(user, r, scheduleAuditAction(existing.ClusterType, "delete"), scheduleTargetType(existing.ClusterType), id, nil)
	return nil
}

func (s *Server) handleToggleTestSchedule(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	var request shared.TestScheduleToggleRequest
	if err := readJSON(r, &request); err != nil || request.Enabled == nil {
		writeError(w, http.StatusBadRequest, "enabled is required")
		return
	}
	schedule, err := s.toggleTestScheduleRecord(r.PathValue("id"), *request.Enabled, "", user, r)
	if err != nil {
		writeWorkerJobError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, schedule)
}

func (s *Server) toggleTestScheduleRecord(id string, enabled bool, forcedType string, user authUser, r *http.Request) (shared.TestSchedule, error) {
	now := time.Now().UnixMilli()
	tx, err := s.db.Begin()
	if err != nil {
		return shared.TestSchedule{}, &workerJobError{status: http.StatusInternalServerError, message: "failed to toggle test schedule"}
	}
	defer tx.Rollback()
	schedule, err := testScheduleByIDTx(tx, id)
	if err != nil || (forcedType != "" && schedule.ClusterType != forcedType) {
		return shared.TestSchedule{}, &workerJobError{status: http.StatusNotFound, message: "test schedule not found"}
	}
	if enabled {
		if reason := testScheduleLimitReason(schedule, now); reason != "" {
			return shared.TestSchedule{}, &workerJobError{status: http.StatusBadRequest, message: reason}
		}
	}
	var nextRunAt any
	if enabled {
		nextRunAt = now + int64(schedule.IntervalSeconds)*1000
	}
	if _, err := tx.Exec(`UPDATE test_schedules SET enabled = ?, next_run_at_ms = ?, updated_at_ms = ? WHERE id = ?`, boolInt(enabled), nextRunAt, now, id); err != nil {
		return shared.TestSchedule{}, &workerJobError{status: http.StatusInternalServerError, message: "failed to toggle test schedule"}
	}
	schedule, err = testScheduleByIDTx(tx, id)
	if err != nil {
		return shared.TestSchedule{}, &workerJobError{status: http.StatusInternalServerError, message: "failed to load test schedule"}
	}
	if err := tx.Commit(); err != nil {
		return shared.TestSchedule{}, &workerJobError{status: http.StatusInternalServerError, message: "failed to toggle test schedule"}
	}
	s.audit(user, r, scheduleAuditAction(schedule.ClusterType, "toggle"), scheduleTargetType(schedule.ClusterType), id, map[string]any{"enabled": schedule.Enabled})
	return schedule, nil
}

func (s *Server) handleRunTestSchedule(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	s.runTestSchedule(w, r, user, "")
}

func (s *Server) runTestSchedule(w http.ResponseWriter, r *http.Request, user authUser, forcedType string) {
	var request shared.TestScheduleRunRequest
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
	job, err := s.submitTestSchedule(r.PathValue("id"), "MANUAL", idempotencyKey, forcedType, user, r)
	if err != nil {
		writeWorkerJobError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, workerJobForBrowser(job))
}

func (s *Server) handleTestScheduleRuns(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r, "admin"); !ok {
		return
	}
	s.listTestScheduleRunsHandler(w, r, "")
}

func (s *Server) listTestScheduleRunsHandler(w http.ResponseWriter, r *http.Request, forcedType string) {
	id := r.PathValue("id")
	schedule, err := s.testScheduleByID(id)
	if err != nil || (forcedType != "" && schedule.ClusterType != forcedType) {
		writeError(w, http.StatusNotFound, "test schedule not found")
		return
	}
	runs, err := s.listTestScheduleRuns(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load schedule runs")
		return
	}
	writeJSON(w, http.StatusOK, runs)
}

func (s *Server) listTestScheduleRuns(scheduleID string) ([]shared.TestScheduleRun, error) {
	rows, err := s.db.Query(`SELECT id, schedule_id, job_id, trigger, started_at_ms, finished_at_ms, state, message, results FROM test_schedule_runs WHERE schedule_id = ? ORDER BY started_at_ms DESC LIMIT ?`, scheduleID, testScheduleHistoryLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	runs := make([]shared.TestScheduleRun, 0)
	for rows.Next() {
		run, err := scanTestScheduleRun(rows)
		if err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	return runs, nil
}

func scanTestScheduleRun(scanner rowScanner) (shared.TestScheduleRun, error) {
	var run shared.TestScheduleRun
	var finishedAt sql.NullInt64
	var results string
	if err := scanner.Scan(&run.ID, &run.ScheduleID, &run.JobID, &run.Trigger, &run.StartedAtMs, &finishedAt, &run.State, &run.Message, &results); err != nil {
		return run, err
	}
	if finishedAt.Valid {
		value := finishedAt.Int64
		run.FinishedAtMs = &value
	}
	if err := decodeJSON(results, &run.Results); err != nil {
		return run, err
	}
	if run.Results == nil {
		run.Results = make([]shared.TestTargetResult, 0)
	}
	return run, nil
}

func normalizeTestScheduleRequest(cluster shared.Cluster, request shared.TestScheduleRequest, existing *shared.TestSchedule, now int64) (normalizedTestSchedule, error) {
	var result normalizedTestSchedule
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
		result.IntervalSeconds = testScheduleDefaultInterval
	}
	if result.IntervalSeconds < testScheduleMinInterval || result.IntervalSeconds > testScheduleMaxInterval {
		return result, fmt.Errorf("interval_seconds must be between %d and %d", testScheduleMinInterval, testScheduleMaxInterval)
	}
	if request.ClearMaxRuns {
		result.MaxRuns = nil
	} else if request.MaxRuns != nil {
		value := *request.MaxRuns
		result.MaxRuns = &value
	} else if existing != nil {
		result.MaxRuns = existing.MaxRuns
	}
	if result.MaxRuns != nil && (*result.MaxRuns < 1 || *result.MaxRuns > testScheduleMaxRunsLimit) {
		return result, fmt.Errorf("max_runs must be between 1 and %d", testScheduleMaxRunsLimit)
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
	rawActions := request.Actions
	if len(rawActions) == 0 || string(rawActions) == "null" {
		if existing != nil && len(existing.Actions) > 0 {
			rawActions = existing.Actions
		} else {
			return result, fmt.Errorf("actions is required")
		}
	}
	actions, err := normalizeTestScheduleActions(cluster, rawActions)
	if err != nil {
		return result, err
	}
	result.Actions = actions
	// Kudu 自动建表动作不依赖已有表，允许只启用自动建表时目标列表为空。
	targetsOptional := false
	if cluster.Type == "kudu" {
		var kuduActions shared.KuduTestActions
		if json.Unmarshal(actions, &kuduActions) == nil {
			targetsOptional = kuduActions.CreateTables && !kuduActions.DeleteRows && !kuduActions.AddRows && !kuduActions.AddColumn
		}
	}
	if targetsOptional && len(request.Targets) == 0 {
		result.Targets = make([]string, 0)
	} else {
		targets, err := normalizeTestScheduleTargets(cluster, request.Targets)
		if err != nil {
			return result, err
		}
		result.Targets = targets
	}
	return result, nil
}

func normalizeTestScheduleTargets(cluster shared.Cluster, values []string) ([]string, error) {
	if len(values) == 0 {
		return nil, fmt.Errorf("at least one target is required")
	}
	seen := make(map[string]bool)
	targets := make([]string, 0, len(values))
	switch cluster.Type {
	case "kudu":
		return normalizeKuduTestTables(values)
	case "hdfs":
		if len(values) > 20 {
			return nil, fmt.Errorf("at most 20 targets can be tested")
		}
		for _, raw := range values {
			path, err := normalizeHdfsPath(raw, false)
			if err != nil {
				return nil, err
			}
			if err := checkClusterScope(cluster, path); err != nil {
				return nil, err
			}
			if !seen[path] {
				seen[path] = true
				targets = append(targets, path)
			}
		}
	case "hive":
		if len(values) > 20 {
			return nil, fmt.Errorf("at most 20 targets can be tested")
		}
		for _, raw := range values {
			target := strings.TrimSpace(raw)
			parts := strings.SplitN(target, ".", 2)
			if len(parts) != 2 || !jobIdentifierPattern.MatchString(parts[0]) || !jobIdentifierPattern.MatchString(parts[1]) {
				return nil, fmt.Errorf("Hive target must be db.table: %s", raw)
			}
			database := strings.ToLower(parts[0])
			if isHiveSystemDatabase(database) {
				return nil, fmt.Errorf("Hive system databases cannot be tested: %s", raw)
			}
			if err := checkClusterScope(cluster, database); err != nil {
				return nil, err
			}
			normalized := database + "." + parts[1]
			if !seen[normalized] {
				seen[normalized] = true
				targets = append(targets, normalized)
			}
		}
	case "hbase":
		if len(values) > 20 {
			return nil, fmt.Errorf("at most 20 targets can be tested")
		}
		for _, raw := range values {
			namespace := "default"
			table := strings.TrimSpace(raw)
			if strings.Contains(table, ":") {
				parts := strings.SplitN(table, ":", 2)
				namespace, table = parts[0], parts[1]
			}
			if !hbaseNamespacePattern.MatchString(namespace) || !jobNamePattern.MatchString(table) {
				return nil, fmt.Errorf("invalid HBase target: %s", raw)
			}
			allowed := stringListFromConfig(cluster.Config, "allowed_namespaces")
			if len(allowed) > 0 && !containsString(allowed, namespace) {
				return nil, fmt.Errorf("HBase namespace is out of the configured scope: %s", namespace)
			}
			normalized := namespace + ":" + table
			if !seen[normalized] {
				seen[normalized] = true
				targets = append(targets, normalized)
			}
		}
	default:
		return nil, fmt.Errorf("unsupported cluster type: %s", cluster.Type)
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("at least one target is required")
	}
	return targets, nil
}

func isHiveSystemDatabase(database string) bool {
	switch strings.ToLower(database) {
	case "default", "system", "sys", "information_schema":
		return true
	default:
		return false
	}
}

func normalizeTestScheduleActions(cluster shared.Cluster, raw json.RawMessage) (json.RawMessage, error) {
	switch cluster.Type {
	case "kudu":
		var request shared.KuduTestActionsRequest
		if err := json.Unmarshal(raw, &request); err != nil {
			return nil, fmt.Errorf("invalid Kudu test actions")
		}
		actions, err := normalizeKuduTestActions(&request)
		if err != nil {
			return nil, err
		}
		encoded, err := json.Marshal(actions)
		if err != nil {
			return nil, fmt.Errorf("invalid Kudu test actions")
		}
		return encoded, nil
	case "hdfs":
		var request shared.HdfsTestActionsRequest
		if err := json.Unmarshal(raw, &request); err != nil {
			return nil, fmt.Errorf("invalid HDFS test actions")
		}
		actions := shared.HdfsTestActions{CreateCount: 5, AppendCount: 5, DeleteCount: 5, RenameCount: 5, MinBytes: 16, MaxBytes: 256}
		if request.CreateFiles != nil {
			actions.CreateFiles = *request.CreateFiles
		}
		if request.CreateCount != nil {
			actions.CreateCount = *request.CreateCount
		}
		if request.AppendFiles != nil {
			actions.AppendFiles = *request.AppendFiles
		}
		if request.AppendCount != nil {
			actions.AppendCount = *request.AppendCount
		}
		if request.DeleteFiles != nil {
			actions.DeleteFiles = *request.DeleteFiles
		}
		if request.DeleteCount != nil {
			actions.DeleteCount = *request.DeleteCount
		}
		if request.RenameFiles != nil {
			actions.RenameFiles = *request.RenameFiles
		}
		if request.RenameCount != nil {
			actions.RenameCount = *request.RenameCount
		}
		if request.MinBytes != nil {
			actions.MinBytes = *request.MinBytes
		}
		if request.MaxBytes != nil {
			actions.MaxBytes = *request.MaxBytes
		}
		if !actions.CreateFiles && !actions.AppendFiles && !actions.DeleteFiles && !actions.RenameFiles {
			return nil, fmt.Errorf("at least one test action is required")
		}
		if actions.CreateFiles && (actions.CreateCount < 1 || actions.CreateCount > 100) {
			return nil, fmt.Errorf("create_count must be between 1 and 100")
		}
		if actions.AppendFiles && (actions.AppendCount < 1 || actions.AppendCount > 100) {
			return nil, fmt.Errorf("append_count must be between 1 and 100")
		}
		if actions.DeleteFiles && (actions.DeleteCount < 1 || actions.DeleteCount > 100) {
			return nil, fmt.Errorf("delete_count must be between 1 and 100")
		}
		if actions.RenameFiles && (actions.RenameCount < 1 || actions.RenameCount > 100) {
			return nil, fmt.Errorf("rename_count must be between 1 and 100")
		}
		if actions.MinBytes < 1 || actions.MaxBytes < actions.MinBytes || actions.MaxBytes > 16*1024*1024 {
			return nil, fmt.Errorf("invalid byte range")
		}
		encoded, err := json.Marshal(actions)
		if err != nil {
			return nil, fmt.Errorf("invalid HDFS test actions")
		}
		return encoded, nil
	case "hive":
		var request shared.HiveTestActionsRequest
		if err := json.Unmarshal(raw, &request); err != nil {
			return nil, fmt.Errorf("invalid Hive test actions")
		}
		actions := shared.HiveTestActions{InsertCount: 5, ColumnType: "string"}
		if request.InsertRows != nil {
			actions.InsertRows = *request.InsertRows
		}
		if request.InsertCount != nil {
			actions.InsertCount = *request.InsertCount
		}
		if request.AddColumn != nil {
			actions.AddColumn = *request.AddColumn
		}
		if request.AddPartition != nil {
			actions.AddPartition = *request.AddPartition
		}
		if request.DropPartition != nil {
			actions.DropPartition = *request.DropPartition
		}
		if request.Truncate != nil {
			actions.Truncate = *request.Truncate
		}
		if request.ColumnType != nil && strings.TrimSpace(*request.ColumnType) != "" {
			actions.ColumnType = strings.ToLower(strings.TrimSpace(*request.ColumnType))
		}
		if !actions.InsertRows && !actions.AddColumn && !actions.AddPartition && !actions.DropPartition && !actions.Truncate {
			return nil, fmt.Errorf("at least one test action is required")
		}
		if actions.InsertRows && (actions.InsertCount < 1 || actions.InsertCount > 100) {
			return nil, fmt.Errorf("insert_count must be between 1 and 100")
		}
		switch actions.ColumnType {
		case "string", "int", "bigint", "double", "boolean":
		default:
			return nil, fmt.Errorf("unsupported column_type: %s", actions.ColumnType)
		}
		encoded, err := json.Marshal(actions)
		if err != nil {
			return nil, fmt.Errorf("invalid Hive test actions")
		}
		return encoded, nil
	case "hbase":
		var request shared.HBaseTestActionsRequest
		if err := json.Unmarshal(raw, &request); err != nil {
			return nil, fmt.Errorf("invalid HBase test actions")
		}
		actions := shared.HBaseTestActions{PutCount: 5, DeleteCount: 5, ColumnFamily: "bk_test"}
		if request.PutRows != nil {
			actions.PutRows = *request.PutRows
		}
		if request.PutCount != nil {
			actions.PutCount = *request.PutCount
		}
		if request.DeleteRows != nil {
			actions.DeleteRows = *request.DeleteRows
		}
		if request.DeleteCount != nil {
			actions.DeleteCount = *request.DeleteCount
		}
		if request.AddColumnFamily != nil {
			actions.AddColumnFamily = *request.AddColumnFamily
		}
		if request.ColumnFamily != nil && strings.TrimSpace(*request.ColumnFamily) != "" {
			actions.ColumnFamily = strings.TrimSpace(*request.ColumnFamily)
		}
		if !actions.PutRows && !actions.DeleteRows && !actions.AddColumnFamily {
			return nil, fmt.Errorf("at least one test action is required")
		}
		if actions.PutRows && (actions.PutCount < 1 || actions.PutCount > 100) {
			return nil, fmt.Errorf("put_count must be between 1 and 100")
		}
		if actions.DeleteRows && (actions.DeleteCount < 1 || actions.DeleteCount > 100) {
			return nil, fmt.Errorf("delete_count must be between 1 and 100")
		}
		if !jobNamePattern.MatchString(actions.ColumnFamily) {
			return nil, fmt.Errorf("invalid column_family")
		}
		encoded, err := json.Marshal(actions)
		if err != nil {
			return nil, fmt.Errorf("invalid HBase test actions")
		}
		return encoded, nil
	default:
		return nil, fmt.Errorf("unsupported cluster type: %s", cluster.Type)
	}
}

func testScheduleRunningTx(tx *sql.Tx, scheduleID string) bool {
	var count int
	return tx.QueryRow(`SELECT COUNT(*) FROM test_schedule_runs WHERE schedule_id = ? AND finished_at_ms IS NULL`, scheduleID).Scan(&count) == nil && count > 0
}

func testScheduleLimitReason(schedule shared.TestSchedule, now int64) string {
	if schedule.MaxRuns != nil && schedule.RunCount >= *schedule.MaxRuns {
		return "maximum run count reached"
	}
	if schedule.EndAtMs != nil && now >= *schedule.EndAtMs {
		return "schedule end time reached"
	}
	return ""
}

func scheduleAuditAction(clusterType, action string) string {
	return clusterType + ".test_schedule." + action
}

func scheduleTargetType(clusterType string) string {
	return clusterType + "_test_schedule"
}

func (s *Server) submitTestSchedule(id, trigger, idempotencyKey, forcedType string, user authUser, r *http.Request) (shared.WorkerJob, error) {
	now := time.Now().UnixMilli()
	tx, err := s.db.Begin()
	if err != nil {
		return shared.WorkerJob{}, err
	}
	defer tx.Rollback()
	schedule, err := testScheduleByIDTx(tx, id)
	if err != nil || (forcedType != "" && schedule.ClusterType != forcedType) {
		return shared.WorkerJob{}, &workerJobError{status: http.StatusNotFound, message: "test schedule not found"}
	}
	runID := ""
	if idempotencyKey != "" {
		runID = "tsr_" + hashToken(id+"\x00"+idempotencyKey)
		jobKey := fmt.Sprintf("schedule:%s:%s:%s", schedule.ID, trigger, runID)
		existing, queryErr := scanWorkerJob(tx.QueryRow(`SELECT `+workerJobColumns+` FROM worker_jobs WHERE idempotency_key = ? ORDER BY created_at ASC LIMIT 1`, jobKey))
		if queryErr == nil {
			return existing, nil
		}
		if !errors.Is(queryErr, sql.ErrNoRows) {
			return shared.WorkerJob{}, queryErr
		}
	}
	if testScheduleRunningTx(tx, id) {
		return shared.WorkerJob{}, jobConflict("previous test schedule run has not finished")
	}
	if runID == "" {
		runID, err = randomToken("tsr_", 8)
		if err != nil {
			return shared.WorkerJob{}, err
		}
	}
	job, err := s.createTestScheduleJobTx(tx, schedule, trigger, runID)
	if err != nil {
		return shared.WorkerJob{}, err
	}
	if _, err := tx.Exec(`INSERT INTO test_schedule_runs(id, schedule_id, job_id, trigger, started_at_ms, state, results) VALUES(?, ?, ?, ?, ?, 'RUNNING', '[]')`, runID, schedule.ID, job.ID, trigger, now); err != nil {
		return shared.WorkerJob{}, err
	}
	if _, err := tx.Exec(`UPDATE test_schedules SET next_run_at_ms = NULL, updated_at_ms = ? WHERE id = ?`, now, schedule.ID); err != nil {
		return shared.WorkerJob{}, err
	}
	if err := trimTestScheduleRunsTx(tx, schedule.ID); err != nil {
		return shared.WorkerJob{}, err
	}
	if err := tx.Commit(); err != nil {
		return shared.WorkerJob{}, err
	}
	if trigger == "MANUAL" {
		s.audit(user, r, scheduleAuditAction(schedule.ClusterType, "run"), scheduleTargetType(schedule.ClusterType), schedule.ID, map[string]any{"run_id": runID, "job_id": job.ID, "trigger": trigger})
		s.audit(user, r, "worker.job.create", "worker_job", job.ID, map[string]any{"worker_id": job.WorkerID, "cluster_id": job.ClusterID, "operation": job.Operation, "schedule_id": schedule.ID})
	}
	return job, nil
}

func onlineWorkerForClusterTx(tx *sql.Tx, cluster shared.Cluster) (shared.Worker, error) {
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
		if workerMatchesCluster(worker, cluster) {
			return worker, nil
		}
	}
	return shared.Worker{}, sql.ErrNoRows
}

func (s *Server) createTestScheduleJobTx(tx *sql.Tx, schedule shared.TestSchedule, trigger, runID string) (shared.WorkerJob, error) {
	cluster, err := clusterByIDTx(tx, schedule.ClusterID)
	if err != nil {
		return shared.WorkerJob{}, fmt.Errorf("cluster not found")
	}
	worker, err := onlineWorkerForClusterTx(tx, cluster)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return shared.WorkerJob{}, jobConflict("no online worker supports this cluster type and platform")
		}
		return shared.WorkerJob{}, err
	}
	payload, err := testRunPayload(schedule)
	if err != nil {
		return shared.WorkerJob{}, err
	}
	idempotencyKey := fmt.Sprintf("schedule:%s:%s:%s", schedule.ID, trigger, runID)
	job, _, err := s.createWorkerJobTx(tx, worker.ID, cluster, cluster.Type+".test.run", payload, idempotencyKey)
	if err != nil {
		return shared.WorkerJob{}, err
	}
	return job, nil
}

func testRunPayload(schedule shared.TestSchedule) (json.RawMessage, error) {
	switch schedule.ClusterType {
	case "kudu":
		var actions shared.KuduTestActions
		if err := json.Unmarshal(schedule.Actions, &actions); err != nil {
			return nil, fmt.Errorf("invalid Kudu test actions")
		}
		return json.Marshal(struct {
			Tables  []string               `json:"tables"`
			Actions shared.KuduTestActions `json:"actions"`
		}{Tables: schedule.Targets, Actions: actions})
	case "hdfs":
		var actions shared.HdfsTestActions
		if err := json.Unmarshal(schedule.Actions, &actions); err != nil {
			return nil, fmt.Errorf("invalid HDFS test actions")
		}
		return json.Marshal(struct {
			Targets []string               `json:"targets"`
			Actions shared.HdfsTestActions `json:"actions"`
		}{Targets: schedule.Targets, Actions: actions})
	case "hive":
		var actions shared.HiveTestActions
		if err := json.Unmarshal(schedule.Actions, &actions); err != nil {
			return nil, fmt.Errorf("invalid Hive test actions")
		}
		return json.Marshal(struct {
			Targets []string               `json:"targets"`
			Actions shared.HiveTestActions `json:"actions"`
		}{Targets: schedule.Targets, Actions: actions})
	case "hbase":
		var actions shared.HBaseTestActions
		if err := json.Unmarshal(schedule.Actions, &actions); err != nil {
			return nil, fmt.Errorf("invalid HBase test actions")
		}
		return json.Marshal(struct {
			Targets []string                `json:"targets"`
			Actions shared.HBaseTestActions `json:"actions"`
		}{Targets: schedule.Targets, Actions: actions})
	default:
		return nil, fmt.Errorf("unsupported cluster type: %s", schedule.ClusterType)
	}
}

func (s *Server) runDueTestSchedules(now int64, clusterType string) error {
	query := `SELECT s.id FROM test_schedules s JOIN clusters c ON c.id = s.cluster_id WHERE s.enabled = 1`
	args := make([]any, 0, 1)
	if clusterType != "" {
		query += ` AND c.type = ?`
		args = append(args, clusterType)
	}
	query += ` ORDER BY s.created_at_ms`
	rows, err := s.db.Query(query, args...)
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
		if err := s.runDueTestSchedule(id, now); err != nil {
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func (s *Server) runDueTestSchedule(id string, now int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	schedule, err := testScheduleByIDTx(tx, id)
	if err != nil {
		return err
	}
	if reason := testScheduleLimitReason(schedule, now); reason != "" {
		message := reason
		if _, err := tx.Exec(`UPDATE test_schedules SET enabled = 0, next_run_at_ms = NULL, last_state = 'PAUSED', last_message = ?, updated_at_ms = ? WHERE id = ?`, message, now, id); err != nil {
			return err
		}
		if err := auditScheduleTx(tx, scheduleAuditAction(schedule.ClusterType, "auto_pause"), scheduleTargetType(schedule.ClusterType), id, map[string]any{"reason": reason}); err != nil {
			return err
		}
		return tx.Commit()
	}
	if !schedule.Enabled || schedule.NextRunAtMs == nil || *schedule.NextRunAtMs > now {
		return tx.Commit()
	}
	if testScheduleRunningTx(tx, id) {
		return tx.Commit()
	}
	runID, err := randomToken("tsr_", 8)
	if err != nil {
		return err
	}
	job, jobErr := s.createTestScheduleJobTx(tx, schedule, "SCHEDULE", runID)
	if jobErr != nil {
		message := jobErr.Error()
		if _, err := tx.Exec(`INSERT INTO test_schedule_runs(id, schedule_id, trigger, started_at_ms, finished_at_ms, state, message, results) VALUES(?, ?, 'SCHEDULE', ?, ?, 'SKIPPED', ?, '[]')`, runID, id, now, now, message); err != nil {
			return err
		}
		next := now + int64(schedule.IntervalSeconds)*1000
		if _, err := tx.Exec(`UPDATE test_schedules SET next_run_at_ms = ?, last_run_at_ms = ?, last_state = 'SKIPPED', last_message = ?, updated_at_ms = ? WHERE id = ?`, next, now, message, now, id); err != nil {
			return err
		}
		if err := trimTestScheduleRunsTx(tx, id); err != nil {
			return err
		}
		if err := auditScheduleTx(tx, scheduleAuditAction(schedule.ClusterType, "skip"), scheduleTargetType(schedule.ClusterType), id, map[string]any{"run_id": runID, "message": message}); err != nil {
			return err
		}
		return tx.Commit()
	}
	if _, err := tx.Exec(`INSERT INTO test_schedule_runs(id, schedule_id, job_id, trigger, started_at_ms, state, results) VALUES(?, ?, ?, 'SCHEDULE', ?, 'RUNNING', '[]')`, runID, id, job.ID, now); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE test_schedules SET next_run_at_ms = NULL, updated_at_ms = ? WHERE id = ?`, now, id); err != nil {
		return err
	}
	if err := trimTestScheduleRunsTx(tx, id); err != nil {
		return err
	}
	if err := auditScheduleTx(tx, scheduleAuditAction(schedule.ClusterType, "submit"), scheduleTargetType(schedule.ClusterType), id, map[string]any{"run_id": runID, "job_id": job.ID, "trigger": "SCHEDULE"}); err != nil {
		return err
	}
	return tx.Commit()
}

func finishScheduleRunForJobTx(tx *sql.Tx, jobID, status, message string, result json.RawMessage, finishedAt int64) error {
	var runID string
	err := tx.QueryRow(`SELECT id FROM test_schedule_runs WHERE job_id = ? AND finished_at_ms IS NULL`, jobID).Scan(&runID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return finishTestScheduleRunTx(tx, runID, status, message, result, finishedAt)
}

func finishTestScheduleRunTx(tx *sql.Tx, runID, status, message string, result json.RawMessage, finishedAt int64) error {
	var scheduleID string
	err := tx.QueryRow(`SELECT schedule_id FROM test_schedule_runs WHERE id = ? AND finished_at_ms IS NULL`, runID).Scan(&scheduleID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	state := strings.ToUpper(status)
	results := scheduleResultResults(result)
	resultsJSON, _ := json.Marshal(results)
	if _, err := tx.Exec(`UPDATE test_schedule_runs SET finished_at_ms = ?, state = ?, message = ?, results = ? WHERE id = ?`, finishedAt, state, message, string(resultsJSON), runID); err != nil {
		return err
	}
	schedule, err := testScheduleByIDTx(tx, scheduleID)
	if err != nil {
		return err
	}
	runCount := schedule.RunCount + 1
	enabled := schedule.Enabled && testScheduleLimitReason(shared.TestSchedule{RunCount: runCount, MaxRuns: schedule.MaxRuns, EndAtMs: schedule.EndAtMs}, finishedAt) == ""
	var nextRunAt any
	if enabled {
		nextRunAt = finishedAt + int64(schedule.IntervalSeconds)*1000
	}
	if _, err := tx.Exec(`UPDATE test_schedules SET enabled = ?, run_count = ?, next_run_at_ms = ?, last_run_at_ms = ?, last_state = ?, last_message = ?, updated_at_ms = ? WHERE id = ?`, boolInt(enabled), runCount, nextRunAt, finishedAt, state, message, finishedAt, scheduleID); err != nil {
		return err
	}
	if err := trimTestScheduleRunsTx(tx, scheduleID); err != nil {
		return err
	}
	return auditScheduleTx(tx, scheduleAuditAction(schedule.ClusterType, "complete"), scheduleTargetType(schedule.ClusterType), scheduleID, map[string]any{"run_id": runID, "state": state})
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

func scheduleResultResults(result json.RawMessage) []shared.TestTargetResult {
	var generic struct {
		Results []shared.TestTargetResult `json:"results"`
	}
	if json.Unmarshal(result, &generic) == nil && generic.Results != nil {
		return generic.Results
	}
	var kudu struct {
		Tables []struct {
			Table   string `json:"table"`
			Deleted int    `json:"deleted"`
			Added   int    `json:"added"`
			Column  string `json:"column"`
			Failed  int    `json:"failed"`
			Message string `json:"message"`
		} `json:"tables"`
	}
	if json.Unmarshal(result, &kudu) != nil || kudu.Tables == nil {
		return make([]shared.TestTargetResult, 0)
	}
	results := make([]shared.TestTargetResult, 0, len(kudu.Tables))
	for _, item := range kudu.Tables {
		results = append(results, shared.TestTargetResult{
			Target: item.Table, Deleted: item.Deleted, Added: item.Added,
			Column: item.Column, Failed: item.Failed, Message: item.Message,
		})
	}
	return results
}

func trimTestScheduleRunsTx(tx *sql.Tx, scheduleID string) error {
	_, err := tx.Exec(`DELETE FROM test_schedule_runs WHERE schedule_id = ? AND id NOT IN (
		SELECT id FROM test_schedule_runs WHERE schedule_id = ? ORDER BY started_at_ms DESC, id DESC LIMIT ?
	)`, scheduleID, scheduleID, testScheduleHistoryLimit)
	return err
}

func auditScheduleTx(tx *sql.Tx, action, targetType, scheduleID string, detail any) error {
	payload, _ := json.Marshal(detail)
	_, err := tx.Exec(`INSERT INTO audit_logs(username, action, target_type, target_id, detail, ip) VALUES('scheduler', ?, ?, ?, ?, '')`, action, targetType, scheduleID, string(payload))
	return err
}

func reconcileScheduleRunsTx(tx *sql.Tx, now int64) error {
	rows, err := tx.Query(`SELECT r.id, r.job_id, j.status, j.error, j.result FROM test_schedule_runs r LEFT JOIN worker_jobs j ON j.id = r.job_id WHERE r.finished_at_ms IS NULL`)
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
			if err := finishTestScheduleRunTx(tx, run.id, "failed", "worker job no longer exists", nil, now); err != nil {
				return err
			}
			continue
		}
		if run.status.String != "success" && run.status.String != "failed" && run.status.String != "canceled" {
			continue
		}
		message := run.err.String
		var result json.RawMessage
		if run.result.Valid && run.result.String != "" {
			result = json.RawMessage(run.result.String)
		}
		if message == "" {
			message = scheduleResultMessage(run.status.String, result)
		}
		if err := finishScheduleRunForJobTx(tx, run.jobID, run.status.String, message, result, now); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) kuduMaintenanceLoop() {
	ticker := time.NewTicker(testScheduleScanInterval)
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
			if err := s.runDueTestSchedules(now.UnixMilli(), ""); err != nil {
				log.Printf("run due test schedules: %v", err)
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
