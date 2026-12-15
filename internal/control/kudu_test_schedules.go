package control

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"orbit-console/internal/shared"
)

// 旧的 Kudu 测试调度 API 保持兼容，实际存储与执行已泛化为通用测试调度（test_schedules / test_schedule_runs）。
const kuduTestMaxTables = 50

var kuduAutoTableNamePart = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func kuduScheduleToGenericRequest(request shared.KuduTestScheduleRequest) (shared.TestScheduleRequest, error) {
	var actions json.RawMessage
	if request.Actions != nil {
		encoded, err := json.Marshal(request.Actions)
		if err != nil {
			return shared.TestScheduleRequest{}, fmt.Errorf("invalid Kudu test actions")
		}
		actions = encoded
	} else {
		actions = json.RawMessage(`{}`)
	}
	return shared.TestScheduleRequest{
		ClusterID:       request.ClusterID,
		Name:            request.Name,
		Enabled:         request.Enabled,
		IntervalSeconds: request.IntervalSeconds,
		MaxRuns:         request.MaxRuns,
		ClearMaxRuns:    request.ClearMaxRuns,
		EndAtMs:         request.EndAtMs,
		ClearEndAtMs:    request.ClearEndAtMs,
		Targets:         request.Tables,
		Actions:         actions,
	}, nil
}

func testScheduleToKudu(schedule shared.TestSchedule) shared.KuduTestSchedule {
	var actions shared.KuduTestActions
	_ = json.Unmarshal(schedule.Actions, &actions)
	return shared.KuduTestSchedule{
		ID:              schedule.ID,
		Name:            schedule.Name,
		ClusterID:       schedule.ClusterID,
		Enabled:         schedule.Enabled,
		IntervalSeconds: schedule.IntervalSeconds,
		MaxRuns:         schedule.MaxRuns,
		EndAtMs:         schedule.EndAtMs,
		Tables:          schedule.Targets,
		Actions:         actions,
		RunCount:        schedule.RunCount,
		NextRunAtMs:     schedule.NextRunAtMs,
		LastRunAtMs:     schedule.LastRunAtMs,
		LastState:       schedule.LastState,
		LastMessage:     schedule.LastMessage,
		CreatedAtMs:     schedule.CreatedAtMs,
		UpdatedAtMs:     schedule.UpdatedAtMs,
	}
}

func testScheduleRunToKudu(run shared.TestScheduleRun) shared.KuduTestRun {
	tables := make([]shared.KuduTestTableResult, 0, len(run.Results))
	for _, result := range run.Results {
		tables = append(tables, shared.KuduTestTableResult{
			Table:   result.Target,
			Deleted: result.Deleted,
			Added:   result.Added,
			Column:  result.Column,
			Failed:  result.Failed,
			Message: result.Message,
		})
	}
	return shared.KuduTestRun{
		ID:           run.ID,
		ScheduleID:   run.ScheduleID,
		Trigger:      run.Trigger,
		StartedAtMs:  run.StartedAtMs,
		FinishedAtMs: run.FinishedAtMs,
		State:        run.State,
		Message:      run.Message,
		Tables:       tables,
	}
}

func (s *Server) handleKuduTestSchedules(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r, "admin"); !ok {
		return
	}
	schedules, err := s.listTestSchedules("kudu")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load test schedules")
		return
	}
	result := make([]shared.KuduTestSchedule, 0, len(schedules))
	for _, schedule := range schedules {
		result = append(result, testScheduleToKudu(schedule))
	}
	writeJSON(w, http.StatusOK, result)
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
	generic, err := kuduScheduleToGenericRequest(request)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	schedule, err := s.createTestScheduleRecord(generic, "kudu", user, r)
	if err != nil {
		writeWorkerJobError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, testScheduleToKudu(schedule))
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
	generic, err := kuduScheduleToGenericRequest(request)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	schedule, err := s.updateTestScheduleRecord(r.PathValue("id"), generic, "kudu", user, r)
	if err != nil {
		writeWorkerJobError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, testScheduleToKudu(schedule))
}

func (s *Server) handleDeleteKuduTestSchedule(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	if err := s.deleteTestScheduleRecord(r.PathValue("id"), "kudu", user, r); err != nil {
		writeWorkerJobError(w, err)
		return
	}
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
	schedule, err := s.toggleTestScheduleRecord(r.PathValue("id"), *request.Enabled, "kudu", user, r)
	if err != nil {
		writeWorkerJobError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, testScheduleToKudu(schedule))
}

func (s *Server) handleRunKuduTestSchedule(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	s.runTestSchedule(w, r, user, "kudu")
}

func (s *Server) handleKuduTestScheduleRuns(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r, "admin"); !ok {
		return
	}
	schedule, err := s.testScheduleByID(r.PathValue("id"))
	if err != nil || schedule.ClusterType != "kudu" {
		writeError(w, http.StatusNotFound, "test schedule not found")
		return
	}
	runs, err := s.listTestScheduleRuns(schedule.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load schedule runs")
		return
	}
	result := make([]shared.KuduTestRun, 0, len(runs))
	for _, run := range runs {
		result = append(result, testScheduleRunToKudu(run))
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) runDueKuduTestSchedules(now int64) error {
	return s.runDueTestSchedules(now, "kudu")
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

func normalizeKuduAutoCreateRequest(request shared.KuduAutoCreateRequest) (shared.KuduAutoCreateRequest, error) {
	request.Database = strings.TrimSpace(request.Database)
	if request.Database == "" {
		request.Database = "default"
	}
	if len(request.Database) > 100 || !kuduAutoTableNamePart.MatchString(request.Database) {
		return request, fmt.Errorf("invalid database")
	}
	request.Prefix = strings.TrimSpace(request.Prefix)
	if request.Prefix == "" {
		request.Prefix = "orbit_auto_"
	}
	if len(request.Prefix) > 100 || !kuduAutoTableNamePart.MatchString(request.Prefix) {
		return request, fmt.Errorf("invalid prefix")
	}
	if request.Count == 0 {
		request.Count = 1
	}
	if request.Count < 1 || request.Count > 20 {
		return request, fmt.Errorf("count must be between 1 and 20")
	}
	if request.Rows == 0 {
		request.Rows = 5
	}
	if request.Rows < 1 || request.Rows > 100 {
		return request, fmt.Errorf("rows must be between 1 and 100")
	}
	if request.NumReplicas == 0 {
		request.NumReplicas = 1
	}
	if request.NumReplicas < 1 || request.NumReplicas > 7 || request.NumReplicas%2 == 0 {
		return request, fmt.Errorf("num_replicas must be one of 1/3/5/7")
	}
	return request, nil
}

func normalizeKuduTestActions(raw *shared.KuduTestActionsRequest) (shared.KuduTestActions, error) {
	var actions shared.KuduTestActions
	deleteCount, addCount := 5, 5
	columnType, columnMode := "STRING", "REPLACE"
	createTableCount, createTableRows := 1, 5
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
		if raw.CreateTables != nil {
			actions.CreateTables = *raw.CreateTables
		}
		if raw.CreateTableDatabase != nil {
			actions.CreateTableDatabase = strings.TrimSpace(*raw.CreateTableDatabase)
		}
		if raw.CreateTablePrefix != nil {
			actions.CreateTablePrefix = strings.TrimSpace(*raw.CreateTablePrefix)
		}
		if raw.CreateTableCount != nil {
			createTableCount = *raw.CreateTableCount
		}
		if raw.CreateTableRows != nil {
			createTableRows = *raw.CreateTableRows
		}
	}
	if !actions.DeleteRows && !actions.AddRows && !actions.AddColumn && !actions.CreateTables {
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
	if actions.CreateTables {
		if actions.CreateTableDatabase != "" && (len(actions.CreateTableDatabase) > 100 || !kuduAutoTableNamePart.MatchString(actions.CreateTableDatabase)) {
			return actions, fmt.Errorf("invalid create_table_database")
		}
		if actions.CreateTablePrefix != "" && (len(actions.CreateTablePrefix) > 100 || !kuduAutoTableNamePart.MatchString(actions.CreateTablePrefix)) {
			return actions, fmt.Errorf("invalid create_table_prefix")
		}
		if createTableCount < 1 || createTableCount > 20 {
			return actions, fmt.Errorf("create_table_count must be between 1 and 20")
		}
		if createTableRows < 1 || createTableRows > 100 {
			return actions, fmt.Errorf("create_table_rows must be between 1 and 100")
		}
		actions.CreateTableCount = createTableCount
		actions.CreateTableRows = createTableRows
	} else {
		actions.CreateTableDatabase = ""
		actions.CreateTablePrefix = ""
		actions.CreateTableCount = 0
		actions.CreateTableRows = 0
	}
	actions.DeleteCount = deleteCount
	actions.AddCount = addCount
	actions.ColumnType = columnType
	actions.ColumnMode = columnMode
	return actions, nil
}

// 兼容旧测试与调用方对 kudu 调度运行表的引用。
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
