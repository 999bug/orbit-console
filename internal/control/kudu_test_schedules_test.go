package control

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"orbit-console/internal/shared"
)

func createTestScheduleRequest(t *testing.T, fixture kuduProtocolFixture, name string) shared.KuduTestScheduleRequest {
	t.Helper()
	enabled := true
	interval := 60
	maxRuns := 5
	return shared.KuduTestScheduleRequest{
		ClusterID: fixture.cluster.ID, Name: name, Enabled: &enabled, IntervalSeconds: &interval, MaxRuns: &maxRuns,
		Tables:  []string{"db.demo"},
		Actions: &shared.KuduTestActionsRequest{DeleteRows: boolPointer(true), DeleteCount: intPointer(2)},
	}
}

func boolPointer(value bool) *bool       { return &value }
func intPointer(value int) *int          { return &value }
func int64Pointer(value int64) *int64    { return &value }
func stringPointer(value string) *string { return &value }

func createKuduSchedule(t *testing.T, fixture kuduProtocolFixture, request shared.KuduTestScheduleRequest) shared.KuduTestSchedule {
	t.Helper()
	var schedule shared.KuduTestSchedule
	requestJSON(t, fixture.admin, http.MethodPost, fixture.base+"/api/kudu/test-schedules", request, &schedule, nil)
	return schedule
}

func listKuduSchedules(t *testing.T, fixture kuduProtocolFixture) []shared.KuduTestSchedule {
	t.Helper()
	var schedules []shared.KuduTestSchedule
	requestJSON(t, fixture.admin, http.MethodGet, fixture.base+"/api/kudu/test-schedules", nil, &schedules, nil)
	return schedules
}

func listKuduScheduleRuns(t *testing.T, fixture kuduProtocolFixture, scheduleID string) []shared.KuduTestRun {
	t.Helper()
	var runs []shared.KuduTestRun
	requestJSON(t, fixture.admin, http.MethodGet, fixture.base+"/api/kudu/test-schedules/"+scheduleID+"/runs", nil, &runs, nil)
	return runs
}

func completeKuduScheduleJob(t *testing.T, fixture kuduProtocolFixture, job shared.WorkerJob, message string) shared.WorkerJob {
	t.Helper()
	dispatched := dispatchProtocolJob(t, fixture)
	if dispatched.ID != job.ID {
		t.Fatalf("dispatched %s, want %s", dispatched.ID, job.ID)
	}
	result, _ := json.Marshal(map[string]any{
		"message": message,
		"tables":  []map[string]any{{"table": "db.demo", "deleted": 2, "added": 0, "failed": 0, "message": "done"}},
	})
	requestJSON(t, &http.Client{}, http.MethodPost, fixture.base+"/api/worker/jobs/"+job.ID+"/result", shared.CommandResult{
		Status: "success", Result: result, DispatchToken: dispatched.DispatchToken,
	}, nil, fixture.workerHeaders())
	var completed shared.WorkerJob
	requestJSON(t, fixture.admin, http.MethodGet, fixture.base+"/api/jobs/"+job.ID, nil, &completed, nil)
	return completed
}

func TestKuduTestScheduleCRUDAndAudit(t *testing.T) {
	fixture := newKuduProtocolFixture(t)
	request := createTestScheduleRequest(t, fixture, "nightly-test")
	schedule := createKuduSchedule(t, fixture, request)
	if schedule.ID == "" || schedule.ClusterID != fixture.cluster.ID || !schedule.Enabled || schedule.IntervalSeconds != 60 || schedule.RunCount != 0 {
		t.Fatalf("unexpected created schedule: %+v", schedule)
	}
	if schedule.NextRunAtMs == nil || *schedule.NextRunAtMs != schedule.CreatedAtMs+60000 {
		t.Fatalf("unexpected initial next run: %+v", schedule)
	}
	if len(schedule.Tables) != 1 || !schedule.Actions.DeleteRows || schedule.Actions.DeleteCount != 2 {
		t.Fatalf("unexpected schedule payload: %+v", schedule)
	}
	if listed := listKuduSchedules(t, fixture); len(listed) != 1 || listed[0].ID != schedule.ID {
		t.Fatalf("unexpected schedule list: %+v", listed)
	}
	if runs := listKuduScheduleRuns(t, fixture, schedule.ID); len(runs) != 0 {
		t.Fatalf("new schedule has runs: %+v", runs)
	}

	disabled := false
	interval := 120
	request.Enabled = &disabled
	request.IntervalSeconds = &interval
	request.Name = "updated-test"
	request.Actions = &shared.KuduTestActionsRequest{AddRows: boolPointer(true), AddCount: intPointer(3), AddColumn: boolPointer(true), ColumnType: stringPointer("INT64"), ColumnMode: stringPointer("ONCE")}
	var updated shared.KuduTestSchedule
	requestJSON(t, fixture.admin, http.MethodPut, fixture.base+"/api/kudu/test-schedules/"+schedule.ID, request, &updated, nil)
	if updated.Name != "updated-test" || updated.Enabled || updated.IntervalSeconds != 120 || updated.NextRunAtMs != nil || updated.CreatedAtMs != schedule.CreatedAtMs {
		t.Fatalf("unexpected updated schedule: %+v", updated)
	}
	if !updated.Actions.AddRows || updated.Actions.AddCount != 3 || !updated.Actions.AddColumn || updated.Actions.ColumnType != "INT64" || updated.Actions.ColumnMode != "ONCE" {
		t.Fatalf("unexpected updated actions: %+v", updated.Actions)
	}

	requestJSON(t, fixture.admin, http.MethodPost, fixture.base+"/api/kudu/test-schedules/"+schedule.ID+"/toggle", map[string]any{"enabled": true}, &updated, nil)
	if !updated.Enabled || updated.NextRunAtMs == nil || *updated.NextRunAtMs != updated.UpdatedAtMs+120000 {
		t.Fatalf("unexpected toggled schedule: %+v", updated)
	}
	requestJSON(t, fixture.admin, http.MethodDelete, fixture.base+"/api/kudu/test-schedules/"+schedule.ID, nil, nil, nil)
	if listed := listKuduSchedules(t, fixture); len(listed) != 0 {
		t.Fatalf("deleted schedule still listed: %+v", listed)
	}
	for _, action := range []string{"kudu.test_schedule.create", "kudu.test_schedule.update", "kudu.test_schedule.toggle", "kudu.test_schedule.delete"} {
		if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM audit_logs WHERE action = ?`, action); count != 1 {
			t.Errorf("audit count for %s = %d, want 1", action, count)
		}
	}
	viewer := optimizationViewerClient(t, fixture.server)
	response, _ := doJSON(t, viewer, http.MethodGet, fixture.base+"/api/kudu/test-schedules", nil, nil)
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer schedule list status = %d, want 403", response.StatusCode)
	}
}

func TestKuduTestScheduleManualRunLifecycleAndHistoryLimit(t *testing.T) {
	fixture := newKuduProtocolFixture(t)
	maxRuns := 2
	request := createTestScheduleRequest(t, fixture, "manual-test")
	request.MaxRuns = &maxRuns
	schedule := createKuduSchedule(t, fixture, request)
	var job shared.WorkerJob
	requestJSON(t, fixture.admin, http.MethodPost, fixture.base+"/api/kudu/test-schedules/"+schedule.ID+"/run", nil, &job, nil)
	if job.Operation != "kudu.test.run" || job.Status != "pending" {
		t.Fatalf("unexpected manual job: %+v", job)
	}
	runs := listKuduScheduleRuns(t, fixture, schedule.ID)
	if len(runs) != 1 || runs[0].Trigger != "MANUAL" || runs[0].State != "RUNNING" || runs[0].FinishedAtMs != nil {
		t.Fatalf("unexpected active run: %+v", runs)
	}
	response, body := doJSON(t, fixture.admin, http.MethodPut, fixture.base+"/api/kudu/test-schedules/"+schedule.ID, request, nil)
	if response.StatusCode != http.StatusConflict || !strings.Contains(string(body), "JOB_CONFLICT") {
		t.Fatalf("update running schedule = %d: %s", response.StatusCode, body)
	}
	response, body = doJSON(t, fixture.admin, http.MethodDelete, fixture.base+"/api/kudu/test-schedules/"+schedule.ID, nil, nil)
	if response.StatusCode != http.StatusConflict || !strings.Contains(string(body), "JOB_CONFLICT") {
		t.Fatalf("delete running schedule = %d: %s", response.StatusCode, body)
	}

	completed := completeKuduScheduleJob(t, fixture, job, "manual success")
	schedules := listKuduSchedules(t, fixture)
	if len(schedules) != 1 {
		t.Fatalf("schedule count = %d", len(schedules))
	}
	schedule = schedules[0]
	finishedAt := completed.UpdatedAt.UnixMilli()
	if schedule.RunCount != 1 || schedule.LastState != "SUCCESS" || schedule.LastMessage != "manual success" || schedule.LastRunAtMs == nil || *schedule.LastRunAtMs != finishedAt {
		t.Fatalf("unexpected completed schedule: %+v", schedule)
	}
	if schedule.NextRunAtMs == nil || *schedule.NextRunAtMs != finishedAt+60000 {
		t.Fatalf("next run is not completion time plus interval: %+v", schedule)
	}
	runs = listKuduScheduleRuns(t, fixture, schedule.ID)
	if len(runs) != 1 || runs[0].FinishedAtMs == nil || *runs[0].FinishedAtMs != finishedAt || len(runs[0].Tables) != 1 || runs[0].Tables[0].Deleted != 2 {
		t.Fatalf("unexpected finished run: %+v", runs)
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM kudu_resource_locks WHERE job_id = ?`, job.ID); count != 0 {
		t.Fatal("scheduled job did not release table locks")
	}
	for _, action := range []string{"kudu.test_schedule.run", "kudu.test_schedule.complete"} {
		if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM audit_logs WHERE action = ?`, action); count != 1 {
			t.Errorf("audit count for %s = %d, want 1", action, count)
		}
	}

	historicalStart := finishedAt - 2000
	for index := 0; index < 25; index++ {
		id := "historical-" + strconv.Itoa(index)
		started := historicalStart + int64(index)
		if _, err := fixture.server.db.Exec(`INSERT INTO kudu_test_schedule_runs(id, schedule_id, trigger, started_at_ms, finished_at_ms, state, message, tables) VALUES(?, ?, 'SCHEDULE', ?, ?, 'SUCCESS', 'old', '[]')`, id, schedule.ID, started, started); err != nil {
			t.Fatal(err)
		}
	}
	requestJSON(t, fixture.admin, http.MethodPost, fixture.base+"/api/kudu/test-schedules/"+schedule.ID+"/run", nil, &job, nil)
	completeKuduScheduleJob(t, fixture, job, "second success")
	schedule = listKuduSchedules(t, fixture)[0]
	if schedule.RunCount != 2 || schedule.Enabled || schedule.NextRunAtMs != nil {
		t.Fatalf("max_runs did not stop schedule: %+v", schedule)
	}
	runs = listKuduScheduleRuns(t, fixture, schedule.ID)
	if len(runs) != kuduTestHistoryLimit {
		t.Fatalf("history length = %d, want %d", len(runs), kuduTestHistoryLimit)
	}
	if runs[0].Message != "second success" {
		t.Fatalf("newest run was trimmed: %+v", runs[0])
	}
	response, body = doJSON(t, fixture.admin, http.MethodPost, fixture.base+"/api/kudu/test-schedules/"+schedule.ID+"/toggle", map[string]any{"enabled": true}, nil)
	if response.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), "maximum") {
		t.Fatalf("toggle beyond max_runs = %d: %s", response.StatusCode, body)
	}
}

func TestKuduTestScheduleDueSubmissionIsOnceAndUsesCompletionDelay(t *testing.T) {
	fixture := newKuduProtocolFixture(t)
	schedule := createKuduSchedule(t, fixture, createTestScheduleRequest(t, fixture, "due-test"))
	now := time.Now().UnixMilli()
	if _, err := fixture.server.db.Exec(`UPDATE kudu_test_schedules SET next_run_at_ms = ? WHERE id = ?`, now-1000, schedule.ID); err != nil {
		t.Fatal(err)
	}
	if err := fixture.server.runDueKuduTestSchedules(now); err != nil {
		t.Fatal(err)
	}
	if err := fixture.server.runDueKuduTestSchedules(now); err != nil {
		t.Fatal(err)
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM worker_jobs WHERE operation = 'kudu.test.run'`); count != 1 {
		t.Fatalf("due scan submitted %d jobs, want 1", count)
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM audit_logs WHERE action = 'kudu.test_schedule.submit'`); count != 1 {
		t.Fatalf("due submission audit count = %d, want 1", count)
	}
	runs := listKuduScheduleRuns(t, fixture, schedule.ID)
	if len(runs) != 1 || runs[0].Trigger != "SCHEDULE" {
		t.Fatalf("unexpected due runs: %+v", runs)
	}
	// Run ids and job ids are deliberately distinct; load the linked job from SQLite.
	var jobID string
	if err := fixture.server.db.QueryRow(`SELECT job_id FROM kudu_test_schedule_runs WHERE id = ?`, runs[0].ID).Scan(&jobID); err != nil {
		t.Fatal(err)
	}
	var job shared.WorkerJob
	requestJSON(t, fixture.admin, http.MethodGet, fixture.base+"/api/jobs/"+jobID, nil, &job, nil)
	completed := completeKuduScheduleJob(t, fixture, job, "scheduled success")
	schedule = listKuduSchedules(t, fixture)[0]
	next := completed.UpdatedAt.UnixMilli() + 60000
	if schedule.NextRunAtMs == nil || *schedule.NextRunAtMs != next {
		t.Fatalf("unexpected completion-based next run: %+v", schedule)
	}
	if err := fixture.server.runDueKuduTestSchedules(next - 1); err != nil {
		t.Fatal(err)
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM worker_jobs WHERE operation = 'kudu.test.run'`); count != 1 {
		t.Fatal("schedule ran before completion delay elapsed")
	}
	if _, err := fixture.server.db.Exec(`UPDATE kudu_test_schedules SET next_run_at_ms = ? WHERE id = ?`, next-1000, schedule.ID); err != nil {
		t.Fatal(err)
	}
	if err := fixture.server.runDueKuduTestSchedules(next); err != nil {
		t.Fatal(err)
	}
	if err := fixture.server.runDueKuduTestSchedules(next); err != nil {
		t.Fatal(err)
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM worker_jobs WHERE operation = 'kudu.test.run'`); count != 2 {
		t.Fatalf("missed schedule submitted %d jobs, want one additional job", count)
	}
}

func TestKuduTestScheduleEndTimeAndOfflineWorker(t *testing.T) {
	fixture := newKuduProtocolFixture(t)
	request := createTestScheduleRequest(t, fixture, "ending-test")
	request.MaxRuns = nil
	request.EndAtMs = int64Pointer(time.Now().Add(time.Minute).UnixMilli())
	schedule := createKuduSchedule(t, fixture, request)
	now := *request.EndAtMs + 1
	if _, err := fixture.server.db.Exec(`UPDATE kudu_test_schedules SET next_run_at_ms = ? WHERE id = ?`, now-1000, schedule.ID); err != nil {
		t.Fatal(err)
	}
	if err := fixture.server.runDueKuduTestSchedules(now); err != nil {
		t.Fatal(err)
	}
	schedule = listKuduSchedules(t, fixture)[0]
	if schedule.Enabled || schedule.NextRunAtMs != nil || schedule.LastState != "PAUSED" || !strings.Contains(schedule.LastMessage, "end time") {
		t.Fatalf("end time did not pause schedule: %+v", schedule)
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM worker_jobs WHERE operation = 'kudu.test.run'`); count != 0 {
		t.Fatal("schedule submitted a job after end time")
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM audit_logs WHERE action = 'kudu.test_schedule.auto_pause'`); count != 1 {
		t.Fatalf("auto-pause audit count = %d, want 1", count)
	}

	offline := createKuduSchedule(t, fixture, createTestScheduleRequest(t, fixture, "offline-test"))
	if _, err := fixture.server.db.Exec(`UPDATE workers SET last_seen_at = ?, status = 'offline' WHERE id = ?`, time.Now().Add(-2*time.Minute), fixture.worker.ID); err != nil {
		t.Fatal(err)
	}
	now = time.Now().UnixMilli()
	if _, err := fixture.server.db.Exec(`UPDATE kudu_test_schedules SET next_run_at_ms = ? WHERE id = ?`, now-1000, offline.ID); err != nil {
		t.Fatal(err)
	}
	if err := fixture.server.runDueKuduTestSchedules(now); err != nil {
		t.Fatal(err)
	}
	runs := listKuduScheduleRuns(t, fixture, offline.ID)
	if len(runs) != 1 || runs[0].State != "SKIPPED" || runs[0].FinishedAtMs == nil {
		t.Fatalf("offline run was not skipped: %+v", runs)
	}
	offline = listKuduSchedules(t, fixture)[0]
	if offline.RunCount != 0 || offline.LastState != "SKIPPED" || offline.NextRunAtMs == nil || *offline.NextRunAtMs != now+60000 {
		t.Fatalf("unexpected skipped schedule: %+v", offline)
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM audit_logs WHERE action = 'kudu.test_schedule.skip'`); count != 1 {
		t.Fatalf("skip audit count = %d, want 1", count)
	}
}

func TestKuduTestScheduleValidation(t *testing.T) {
	fixture := newKuduProtocolFixture(t)
	tests := []struct {
		name   string
		mutate func(*shared.KuduTestScheduleRequest)
	}{
		{"interval", func(request *shared.KuduTestScheduleRequest) { request.IntervalSeconds = intPointer(1) }},
		{"actions", func(request *shared.KuduTestScheduleRequest) { request.Actions = &shared.KuduTestActionsRequest{} }},
		{"system-table", func(request *shared.KuduTestScheduleRequest) { request.Tables = []string{"sys.schema"} }},
		{"impala-system-table", func(request *shared.KuduTestScheduleRequest) { request.Tables = []string{"IMPALA::sys.schema"} }},
		{"delete-count", func(request *shared.KuduTestScheduleRequest) { request.Actions.DeleteCount = intPointer(0) }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := createTestScheduleRequest(t, fixture, "invalid-"+test.name)
			test.mutate(&request)
			response, body := doJSON(t, fixture.admin, http.MethodPost, fixture.base+"/api/kudu/test-schedules", request, nil)
			if response.StatusCode != http.StatusBadRequest {
				t.Fatalf("invalid schedule status = %d: %s", response.StatusCode, body)
			}
		})
	}
}

func TestKuduTestScheduleCanClearOrRaiseExhaustedLimits(t *testing.T) {
	fixture := newKuduProtocolFixture(t)
	request := createTestScheduleRequest(t, fixture, "limit-update")
	request.MaxRuns = intPointer(1)
	request.EndAtMs = int64Pointer(time.Now().Add(time.Minute).UnixMilli())
	schedule := createKuduSchedule(t, fixture, request)
	if _, err := fixture.server.db.Exec(`UPDATE kudu_test_schedules SET enabled = 0, run_count = 1, end_at_ms = ? WHERE id = ?`, time.Now().Add(-time.Minute).UnixMilli(), schedule.ID); err != nil {
		t.Fatal(err)
	}

	request.MaxRuns = nil
	request.EndAtMs = nil
	request.ClearMaxRuns = true
	request.ClearEndAtMs = true
	var cleared shared.KuduTestSchedule
	requestJSON(t, fixture.admin, http.MethodPut, fixture.base+"/api/kudu/test-schedules/"+schedule.ID, request, &cleared, nil)
	if cleared.MaxRuns != nil || cleared.EndAtMs != nil || !cleared.Enabled || cleared.NextRunAtMs == nil {
		t.Fatalf("limits were not cleared: %+v", cleared)
	}

	if _, err := fixture.server.db.Exec(`UPDATE kudu_test_schedules SET enabled = 0, max_runs = 1, end_at_ms = ? WHERE id = ?`, time.Now().Add(-time.Minute).UnixMilli(), schedule.ID); err != nil {
		t.Fatal(err)
	}
	request.ClearMaxRuns = false
	request.ClearEndAtMs = false
	request.MaxRuns = intPointer(2)
	request.EndAtMs = int64Pointer(time.Now().Add(time.Hour).UnixMilli())
	var extended shared.KuduTestSchedule
	requestJSON(t, fixture.admin, http.MethodPut, fixture.base+"/api/kudu/test-schedules/"+schedule.ID, request, &extended, nil)
	if extended.MaxRuns == nil || *extended.MaxRuns != 2 || extended.EndAtMs == nil || *extended.EndAtMs != *request.EndAtMs || !extended.Enabled {
		t.Fatalf("limits were not extended: %+v", extended)
	}
}

func TestKuduTestScheduleManualRunIdempotency(t *testing.T) {
	fixture := newKuduProtocolFixture(t)
	schedule := createKuduSchedule(t, fixture, createTestScheduleRequest(t, fixture, "idempotent-manual"))
	body := map[string]string{"idempotency_key": "manual-retry-key"}
	var first, replay shared.WorkerJob
	requestJSON(t, fixture.admin, http.MethodPost, fixture.base+"/api/kudu/test-schedules/"+schedule.ID+"/run", body, &first, nil)
	requestJSON(t, fixture.admin, http.MethodPost, fixture.base+"/api/kudu/test-schedules/"+schedule.ID+"/run", body, &replay, nil)
	if replay.ID != first.ID {
		t.Fatalf("retry created job %s, want %s", replay.ID, first.ID)
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM worker_jobs WHERE operation = 'kudu.test.run'`); count != 1 {
		t.Fatalf("retry created %d jobs, want 1", count)
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM kudu_test_schedule_runs WHERE schedule_id = ?`, schedule.ID); count != 1 {
		t.Fatalf("retry created %d runs, want 1", count)
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM audit_logs WHERE action = 'kudu.test_schedule.run'`); count != 1 {
		t.Fatalf("retry created %d run audits, want 1", count)
	}

	completeKuduScheduleJob(t, fixture, first, "done")
	requestJSON(t, fixture.admin, http.MethodPost, fixture.base+"/api/kudu/test-schedules/"+schedule.ID+"/run", body, &replay, nil)
	if replay.ID != first.ID || replay.Status != "success" {
		t.Fatalf("terminal replay = %+v, want completed %s", replay, first.ID)
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM worker_jobs WHERE operation = 'kudu.test.run'`); count != 1 {
		t.Fatalf("terminal retry created %d jobs, want 1", count)
	}

	response, responseBody := doJSON(t, fixture.admin, http.MethodPost, fixture.base+"/api/kudu/test-schedules/"+schedule.ID+"/run", map[string]string{"idempotency_key": strings.Repeat("x", 201)}, nil)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid idempotency key status = %d: %s", response.StatusCode, responseBody)
	}
}

func TestKuduTestScheduleManualRunIdempotencyConcurrent(t *testing.T) {
	fixture := newKuduProtocolFixture(t)
	schedule := createKuduSchedule(t, fixture, createTestScheduleRequest(t, fixture, "concurrent-manual"))
	body := map[string]string{"idempotency_key": "concurrent-manual-key"}
	const creators = 8
	var wait sync.WaitGroup
	results := make(chan struct {
		status int
		job    shared.WorkerJob
		body   []byte
	}, creators)
	for index := 0; index < creators; index++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			response, responseBody := doJSON(t, fixture.admin, http.MethodPost, fixture.base+"/api/kudu/test-schedules/"+schedule.ID+"/run", body, nil)
			var job shared.WorkerJob
			_ = json.Unmarshal(responseBody, &job)
			results <- struct {
				status int
				job    shared.WorkerJob
				body   []byte
			}{status: response.StatusCode, job: job, body: responseBody}
		}()
	}
	wait.Wait()
	close(results)
	var jobID string
	for result := range results {
		if result.status != http.StatusAccepted {
			t.Fatalf("concurrent schedule run = %d: %s", result.status, result.body)
		}
		if jobID == "" {
			jobID = result.job.ID
		}
		if result.job.ID != jobID {
			t.Fatalf("concurrent schedule runs returned different jobs: %s and %s", jobID, result.job.ID)
		}
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM worker_jobs WHERE operation = 'kudu.test.run'`); count != 1 {
		t.Fatalf("concurrent retries created %d jobs, want 1", count)
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM kudu_test_schedule_runs WHERE schedule_id = ?`, schedule.ID); count != 1 {
		t.Fatalf("concurrent retries created %d runs, want 1", count)
	}
}
