package control

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"orbit-console/internal/shared"
)

type kuduProtocolFixture struct {
	server  *Server
	base    string
	admin   *http.Client
	worker  shared.Worker
	token   string
	cluster shared.Cluster
}

func newKuduProtocolFixture(t *testing.T) kuduProtocolFixture {
	t.Helper()
	server, base, admin := newOptimizationServer(t)
	var worker shared.Worker
	requestJSON(t, admin, http.MethodPost, base+"/api/workers", map[string]any{
		"name": "protocol-kudu-worker", "capabilities": []string{"kudu"},
	}, &worker, nil)
	var enrollment shared.WorkerEnrollResponse
	requestJSON(t, &http.Client{}, http.MethodPost, base+"/api/worker/enroll", shared.WorkerEnrollRequest{
		EnrollmentToken: worker.EnrollmentToken,
		Name:            worker.Name,
		Capabilities:    []string{"kudu"},
		WorkerInfo:      shared.WorkerInfo{Version: "test", Hostname: "worker-host", OS: "linux", Arch: "amd64"},
	}, &enrollment, nil)
	var cluster shared.Cluster
	requestJSON(t, admin, http.MethodPost, base+"/api/clusters", map[string]any{
		"name": "protocol-kudu", "type": "kudu", "enabled": true,
		"config": map[string]any{"masters": "127.0.0.1:7051"},
	}, &cluster, nil)
	return kuduProtocolFixture{server: server, base: base, admin: admin, worker: worker, token: enrollment.WorkerToken, cluster: cluster}
}

func (fixture kuduProtocolFixture) workerHeaders() map[string]string {
	return map[string]string{"X-Worker-Token": fixture.token}
}

func (fixture kuduProtocolFixture) jobsURL() string {
	return fixture.base + "/api/workers/" + strconv.FormatInt(fixture.worker.ID, 10) + "/jobs"
}

func postProtocolJob(t *testing.T, fixture kuduProtocolFixture, operation string, payload any, idempotencyKey string) (shared.WorkerJob, int, []byte) {
	t.Helper()
	body := map[string]any{"cluster_id": fixture.cluster.ID, "operation": operation, "payload": payload}
	if idempotencyKey != "" {
		body["idempotency_key"] = idempotencyKey
	}
	response, data := doJSON(t, fixture.admin, http.MethodPost, fixture.jobsURL(), body, nil)
	var job shared.WorkerJob
	if response.StatusCode == http.StatusAccepted {
		if err := json.Unmarshal(data, &job); err != nil {
			t.Fatal(err)
		}
	}
	return job, response.StatusCode, data
}

func dispatchProtocolJob(t *testing.T, fixture kuduProtocolFixture) shared.WorkerJob {
	t.Helper()
	var job shared.WorkerJob
	requestJSON(t, &http.Client{}, http.MethodGet, fixture.base+"/api/worker/jobs/next", nil, &job, fixture.workerHeaders())
	return job
}

func TestWorkerJobCancelProgressAndLockRelease(t *testing.T) {
	fixture := newKuduProtocolFixture(t)
	job, status, body := postProtocolJob(t, fixture, "kudu.table.truncate", map[string]any{
		"table": "db.demo", "confirm": "DELETE", "acknowledge": true, "max_rows": 100,
	}, "")
	if status != http.StatusAccepted {
		t.Fatalf("create status = %d: %s", status, body)
	}
	if job.Status != "pending" || job.Attempt != 0 || job.CancelRequested {
		t.Fatalf("unexpected queued job: %+v", job)
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM kudu_resource_locks WHERE job_id = ?`, job.ID); count != 1 {
		t.Fatalf("lock count = %d, want 1", count)
	}

	dispatched := dispatchProtocolJob(t, fixture)
	if dispatched.ID != job.ID || dispatched.Status != "dispatched" || dispatched.Attempt != 1 || dispatched.DispatchToken == "" {
		t.Fatalf("unexpected dispatch: %+v", dispatched)
	}
	oldLease := *dispatched.ExpiresAt
	requestJSON(t, &http.Client{}, http.MethodPost, fixture.base+"/api/worker/heartbeat", shared.WorkerHeartbeatRequest{}, nil, fixture.workerHeaders())
	var renewed shared.WorkerJob
	requestJSON(t, fixture.admin, http.MethodGet, fixture.base+"/api/jobs/"+job.ID, nil, &renewed, nil)
	if renewed.ExpiresAt == nil || !renewed.ExpiresAt.After(oldLease) {
		t.Fatalf("heartbeat did not renew lease: old=%v new=%v", oldLease, renewed.ExpiresAt)
	}

	progress := shared.WorkerJobProgressRequest{
		DispatchToken: dispatched.DispatchToken, Processed: 10, Deleted: 7, Failed: 1, TotalEstimate: 20, Message: "working",
	}
	var progressResponse shared.WorkerJobProgressResponse
	requestJSON(t, &http.Client{}, http.MethodPatch, fixture.base+"/api/worker/jobs/"+job.ID+"/progress", progress, &progressResponse, fixture.workerHeaders())
	if progressResponse.CancelRequested {
		t.Fatal("unexpected cancellation state")
	}
	requestJSON(t, fixture.admin, http.MethodGet, fixture.base+"/api/jobs/"+job.ID, nil, &renewed, nil)
	if renewed.Status != "running" || renewed.Progress.Processed != 10 || renewed.Progress.Deleted != 7 || renewed.Progress.Failed != 1 || renewed.Progress.TotalEstimate != 20 || renewed.Progress.Message != "working" {
		t.Fatalf("unexpected progress: %+v", renewed)
	}

	requestJSON(t, fixture.admin, http.MethodPost, fixture.base+"/api/jobs/"+job.ID+"/cancel", nil, &renewed, nil)
	if renewed.Status != "running" || !renewed.CancelRequested {
		t.Fatalf("active cancellation should wait for worker: %+v", renewed)
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM kudu_resource_locks WHERE job_id = ?`, job.ID); count != 1 {
		t.Fatal("active canceled job released its lock before termination")
	}
	requestJSON(t, &http.Client{}, http.MethodPatch, fixture.base+"/api/worker/jobs/"+job.ID+"/progress", progress, &progressResponse, fixture.workerHeaders())
	if !progressResponse.CancelRequested {
		t.Fatal("progress response did not report cancel_requested")
	}
	requestJSON(t, &http.Client{}, http.MethodPost, fixture.base+"/api/worker/jobs/"+job.ID+"/result", shared.CommandResult{
		Status: "canceled", DispatchToken: dispatched.DispatchToken,
	}, nil, fixture.workerHeaders())
	renewed = shared.WorkerJob{}
	requestJSON(t, fixture.admin, http.MethodGet, fixture.base+"/api/jobs/"+job.ID, nil, &renewed, nil)
	if renewed.Status != "canceled" || renewed.ExpiresAt != nil {
		t.Fatalf("unexpected canceled job: %+v", renewed)
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM kudu_resource_locks WHERE job_id = ?`, job.ID); count != 0 {
		t.Fatal("terminal job did not release its lock")
	}

	pending, status, body := postProtocolJob(t, fixture, "kudu.tables.list", map[string]any{}, "")
	if status != http.StatusAccepted {
		t.Fatalf("create pending status = %d: %s", status, body)
	}
	requestJSON(t, fixture.admin, http.MethodPost, fixture.base+"/api/jobs/"+pending.ID+"/cancel", nil, &renewed, nil)
	if renewed.Status != "canceled" {
		t.Fatalf("pending cancellation status = %s", renewed.Status)
	}
	response, _ := doJSON(t, &http.Client{}, http.MethodPatch, fixture.base+"/api/worker/jobs/"+job.ID+"/progress", progress, nil)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated progress status = %d", response.StatusCode)
	}
}

func TestWorkerJobIdempotency(t *testing.T) {
	fixture := newKuduProtocolFixture(t)
	first, status, body := postProtocolJob(t, fixture, "kudu.tables.list", map[string]any{"prefix": "demo"}, "same-request")
	if status != http.StatusAccepted {
		t.Fatalf("first create = %d: %s", status, body)
	}
	second, status, body := postProtocolJob(t, fixture, "kudu.tables.list", map[string]any{"prefix": "demo"}, "same-request")
	if status != http.StatusAccepted || second.ID != first.ID {
		t.Fatalf("idempotent create = %d %+v: %s", status, second, body)
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM worker_jobs WHERE idempotency_key = ?`, "same-request"); count != 1 {
		t.Fatalf("idempotency created %d jobs", count)
	}
	_, status, body = postProtocolJob(t, fixture, "kudu.tables.list", map[string]any{"prefix": "different"}, "same-request")
	if status != http.StatusConflict || !strings.Contains(string(body), "IDEMPOTENCY_CONFLICT") {
		t.Fatalf("mismatched idempotency = %d: %s", status, body)
	}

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
			job, code, data := postProtocolJob(t, fixture, "kudu.tables.list", map[string]any{"prefix": "concurrent"}, "concurrent-key")
			results <- struct {
				status int
				job    shared.WorkerJob
				body   []byte
			}{status: code, job: job, body: data}
		}()
	}
	wait.Wait()
	close(results)
	var concurrentID string
	for result := range results {
		if result.status != http.StatusAccepted {
			t.Fatalf("concurrent create = %d: %s", result.status, result.body)
		}
		if concurrentID == "" {
			concurrentID = result.job.ID
		}
		if result.job.ID != concurrentID {
			t.Fatalf("concurrent idempotency returned different jobs: %s and %s", concurrentID, result.job.ID)
		}
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM worker_jobs WHERE idempotency_key = ?`, "concurrent-key"); count != 1 {
		t.Fatalf("concurrent idempotency created %d jobs", count)
	}

	for _, expectedID := range []string{first.ID, concurrentID} {
		dispatched := dispatchProtocolJob(t, fixture)
		if dispatched.ID != expectedID {
			t.Fatalf("dispatched %s, want %s", dispatched.ID, expectedID)
		}
		requestJSON(t, &http.Client{}, http.MethodPost, fixture.base+"/api/worker/jobs/"+dispatched.ID+"/result", shared.CommandResult{
			Status: "success", Result: json.RawMessage(`{"tables":[]}`), DispatchToken: dispatched.DispatchToken,
		}, nil, fixture.workerHeaders())
	}
	if _, err := fixture.server.db.Exec(`UPDATE workers SET last_seen_at = ?, status = 'offline' WHERE id = ?`, time.Now().Add(-2*time.Minute).UTC(), fixture.worker.ID); err != nil {
		t.Fatal(err)
	}
	replayed, status, body := postProtocolJob(t, fixture, "kudu.tables.list", map[string]any{"prefix": "concurrent"}, "concurrent-key")
	if status != http.StatusAccepted || replayed.ID != concurrentID || replayed.Status != "success" {
		t.Fatalf("terminal idempotency replay = %d %+v: %s", status, replayed, body)
	}
}

func TestWorkerJobLeaseRecoveryDoesNotReplayDestructiveWork(t *testing.T) {
	fixture := newKuduProtocolFixture(t)
	destructive, status, body := postProtocolJob(t, fixture, "kudu.table.truncate", map[string]any{
		"table": "db.demo", "confirm": "DELETE", "acknowledge": true,
	}, "")
	if status != http.StatusAccepted {
		t.Fatalf("create destructive = %d: %s", status, body)
	}
	dispatched := dispatchProtocolJob(t, fixture)
	if _, err := fixture.server.db.Exec(`UPDATE worker_jobs SET lease_expires_at = ? WHERE id = ?`, time.Now().Add(-time.Minute).UTC(), dispatched.ID); err != nil {
		t.Fatal(err)
	}
	response, _ := doJSON(t, &http.Client{}, http.MethodGet, fixture.base+"/api/worker/jobs/next", nil, fixture.workerHeaders())
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("destructive job was replayed: status %d", response.StatusCode)
	}
	var failed shared.WorkerJob
	requestJSON(t, fixture.admin, http.MethodGet, fixture.base+"/api/jobs/"+destructive.ID, nil, &failed, nil)
	if failed.Status != "failed" || failed.Attempt != 1 || !strings.Contains(failed.Error, "outcome is uncertain") || !strings.Contains(failed.Error, "not replayed") {
		t.Fatalf("unexpected expired destructive job: %+v", failed)
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM kudu_resource_locks WHERE job_id = ?`, failed.ID); count != 0 {
		t.Fatal("expired destructive job retained its lock")
	}

	readOnly, status, body := postProtocolJob(t, fixture, "kudu.tables.list", map[string]any{}, "")
	if status != http.StatusAccepted {
		t.Fatalf("create read-only = %d: %s", status, body)
	}
	firstDispatch := dispatchProtocolJob(t, fixture)
	if firstDispatch.ID != readOnly.ID {
		t.Fatalf("dispatched %s, want %s", firstDispatch.ID, readOnly.ID)
	}
	if _, err := fixture.server.db.Exec(`UPDATE worker_jobs SET lease_expires_at = ? WHERE id = ?`, time.Now().Add(-time.Minute).UTC(), firstDispatch.ID); err != nil {
		t.Fatal(err)
	}
	secondDispatch := dispatchProtocolJob(t, fixture)
	if secondDispatch.ID != readOnly.ID || secondDispatch.Attempt != 2 || secondDispatch.DispatchToken == firstDispatch.DispatchToken {
		t.Fatalf("read-only job was not safely redispatched: %+v", secondDispatch)
	}
	response, _ = doJSON(t, &http.Client{}, http.MethodPost, fixture.base+"/api/worker/jobs/"+readOnly.ID+"/result", shared.CommandResult{
		Status: "success", DispatchToken: firstDispatch.DispatchToken,
	}, fixture.workerHeaders())
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("stale result status = %d, want 409", response.StatusCode)
	}
	requestJSON(t, &http.Client{}, http.MethodPost, fixture.base+"/api/worker/jobs/"+readOnly.ID+"/result", shared.CommandResult{
		Status: "success", Result: json.RawMessage(`{"tables":[]}`), DispatchToken: secondDispatch.DispatchToken,
	}, nil, fixture.workerHeaders())

	canceled, status, body := postProtocolJob(t, fixture, "kudu.tables.list", map[string]any{}, "")
	if status != http.StatusAccepted {
		t.Fatalf("create cancelable read-only job = %d: %s", status, body)
	}
	cancelDispatch := dispatchProtocolJob(t, fixture)
	if cancelDispatch.ID != canceled.ID {
		t.Fatalf("dispatched %s, want %s", cancelDispatch.ID, canceled.ID)
	}
	requestJSON(t, fixture.admin, http.MethodPost, fixture.base+"/api/jobs/"+canceled.ID+"/cancel", nil, &canceled, nil)
	if _, err := fixture.server.db.Exec(`UPDATE worker_jobs SET lease_expires_at = ? WHERE id = ?`, time.Now().Add(-time.Minute).UTC(), canceled.ID); err != nil {
		t.Fatal(err)
	}
	response, _ = doJSON(t, &http.Client{}, http.MethodGet, fixture.base+"/api/worker/jobs/next", nil, fixture.workerHeaders())
	if response.StatusCode != http.StatusNoContent {
		t.Fatalf("canceled read-only job was replayed: status %d", response.StatusCode)
	}
	requestJSON(t, fixture.admin, http.MethodGet, fixture.base+"/api/jobs/"+canceled.ID, nil, &canceled, nil)
	if canceled.Status != "canceled" || canceled.Attempt != 1 {
		t.Fatalf("unexpected expired canceled job: %+v", canceled)
	}
}

func TestNonDestructiveLeaseRecoveryRetainsResourceLock(t *testing.T) {
	fixture := newKuduProtocolFixture(t)
	job, status, body := postProtocolJob(t, fixture, "kudu.table.create", map[string]any{
		"name": "db.retry_table", "columns": []any{}, "num_replicas": 1,
	}, "")
	if status != http.StatusAccepted {
		t.Fatalf("create-table job = %d: %s", status, body)
	}
	first := dispatchProtocolJob(t, fixture)
	if _, err := fixture.server.db.Exec(`UPDATE worker_jobs SET lease_expires_at = ? WHERE id = ?`, time.Now().Add(-time.Minute).UTC(), first.ID); err != nil {
		t.Fatal(err)
	}
	second := dispatchProtocolJob(t, fixture)
	if second.ID != job.ID || second.Attempt != 2 || second.DispatchToken == first.DispatchToken {
		t.Fatalf("non-destructive job was not retried safely: %+v", second)
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM kudu_resource_locks WHERE job_id = ?`, job.ID); count != 1 {
		t.Fatal("non-destructive retry lost its resource lock")
	}
	requestJSON(t, &http.Client{}, http.MethodPost, fixture.base+"/api/worker/jobs/"+job.ID+"/result", shared.CommandResult{
		Status: "success", DispatchToken: second.DispatchToken,
	}, nil, fixture.workerHeaders())
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM kudu_resource_locks WHERE job_id = ?`, job.ID); count != 0 {
		t.Fatal("completed retry did not release its resource lock")
	}
}

func TestKuduResourceLocksConflictBatchAndRelease(t *testing.T) {
	fixture := newKuduProtocolFixture(t)
	truncate, status, body := postProtocolJob(t, fixture, "kudu.table.truncate", map[string]any{
		"table": "db.alpha", "confirm": "DELETE", "acknowledge": true,
	}, "")
	if status != http.StatusAccepted {
		t.Fatalf("create truncate = %d: %s", status, body)
	}
	conflicts := []struct {
		operation string
		payload   any
	}{
		{"kudu.rows.mutate", map[string]any{"table": "db.alpha", "op": "DELETE", "rows": []any{}}},
		{"kudu.table.drop", map[string]any{"table": "db.alpha", "confirm": "DROP", "acknowledge": true}},
		{"kudu.tables.drop", map[string]any{"mode": "DB", "value": "db", "confirm": "DROP", "acknowledge": true}},
		{"kudu.db.drop", map[string]any{"db": "db", "confirm": "DROP", "acknowledge": true}},
		{"kudu.tables.drop", map[string]any{"mode": "PREFIX", "value": "db.al", "confirm": "DROP", "acknowledge": true}},
		{"kudu.tables.drop", map[string]any{"mode": "SUFFIX", "value": "alpha", "confirm": "DROP", "acknowledge": true}},
	}
	for _, conflict := range conflicts {
		_, code, data := postProtocolJob(t, fixture, conflict.operation, conflict.payload, "")
		if code != http.StatusConflict || !strings.Contains(string(data), "JOB_CONFLICT") {
			t.Fatalf("%s conflict = %d: %s", conflict.operation, code, data)
		}
	}

	other, status, body := postProtocolJob(t, fixture, "kudu.table.drop", map[string]any{
		"table": "db.beta", "confirm": "DROP", "acknowledge": true,
	}, "")
	if status != http.StatusAccepted {
		t.Fatalf("non-overlapping table = %d: %s", status, body)
	}
	batch, status, body := postProtocolJob(t, fixture, "kudu.test.run", map[string]any{
		"tables":  []string{"db.gamma", "db.delta"},
		"actions": map[string]any{"delete_rows": true, "delete_count": 1},
	}, "")
	if status != http.StatusAccepted {
		t.Fatalf("batch test = %d: %s", status, body)
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM kudu_resource_locks`); count != 4 {
		t.Fatalf("lock count after batch = %d, want 4", count)
	}
	before := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM worker_jobs`)
	_, status, body = postProtocolJob(t, fixture, "kudu.test.run", map[string]any{
		"tables":  []string{"db.delta", "db.epsilon"},
		"actions": map[string]any{"add_rows": true, "add_count": 1},
	}, "")
	if status != http.StatusConflict || !strings.Contains(string(body), "JOB_CONFLICT") {
		t.Fatalf("overlapping batch = %d: %s", status, body)
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM worker_jobs`); count != before {
		t.Fatal("rejected batch inserted a partial job")
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM kudu_resource_locks`); count != 4 {
		t.Fatal("rejected batch acquired partial locks")
	}

	dispatched := dispatchProtocolJob(t, fixture)
	if dispatched.ID != truncate.ID {
		t.Fatalf("dispatch order = %s, want %s", dispatched.ID, truncate.ID)
	}
	requestJSON(t, &http.Client{}, http.MethodPost, fixture.base+"/api/worker/jobs/"+truncate.ID+"/result", shared.CommandResult{
		Status: "success", DispatchToken: dispatched.DispatchToken,
	}, nil, fixture.workerHeaders())
	response, _ := doJSON(t, &http.Client{}, http.MethodPost, fixture.base+"/api/worker/jobs/"+other.ID+"/result", shared.CommandResult{
		Status: "success", DispatchToken: dispatched.DispatchToken,
	}, fixture.workerHeaders())
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("stale cross-job result status = %d, want 409", response.StatusCode)
	}
	// The second result uses a stale token and must not release beta's lock.
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM kudu_resource_locks WHERE job_id = ?`, other.ID); count != 1 {
		t.Fatal("stale result released another job's lock")
	}
	otherDispatch := dispatchProtocolJob(t, fixture)
	if otherDispatch.ID != other.ID {
		t.Fatalf("dispatch order after truncate = %s, want %s", otherDispatch.ID, other.ID)
	}
	requestJSON(t, &http.Client{}, http.MethodPost, fixture.base+"/api/worker/jobs/"+other.ID+"/result", shared.CommandResult{
		Status: "success", DispatchToken: otherDispatch.DispatchToken,
	}, nil, fixture.workerHeaders())
	replacement, status, body := postProtocolJob(t, fixture, "kudu.table.drop", map[string]any{
		"table": "db.beta", "confirm": "DROP", "acknowledge": true,
	}, "")
	if status != http.StatusAccepted || replacement.ID == other.ID {
		t.Fatalf("released resource could not be reused: %d %+v: %s", status, replacement, body)
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM kudu_resource_locks WHERE job_id = ?`, batch.ID); count != 2 {
		t.Fatalf("batch lock count = %d, want 2", count)
	}
}

func TestOrdinaryKuduDDLUsesTableLocks(t *testing.T) {
	fixture := newKuduProtocolFixture(t)
	create, status, body := postProtocolJob(t, fixture, "kudu.table.create", map[string]any{
		"name": "db.new_table", "columns": []any{}, "num_replicas": 1,
	}, "")
	if status != http.StatusAccepted {
		t.Fatalf("create-table job = %d: %s", status, body)
	}
	var key string
	if err := fixture.server.db.QueryRow(`SELECT resource_key FROM kudu_resource_locks WHERE job_id = ?`, create.ID).Scan(&key); err != nil || key != "t:db.new_table" {
		t.Fatalf("create-table lock = %q, %v", key, err)
	}
	_, status, body = postProtocolJob(t, fixture, "kudu.table.truncate", map[string]any{
		"table": "db.new_table", "confirm": "DELETE", "acknowledge": true,
	}, "")
	if status != http.StatusConflict || !strings.Contains(string(body), "JOB_CONFLICT") {
		t.Fatalf("DDL lock conflict = %d: %s", status, body)
	}
	dispatched := dispatchProtocolJob(t, fixture)
	requestJSON(t, &http.Client{}, http.MethodPost, fixture.base+"/api/worker/jobs/"+create.ID+"/result", shared.CommandResult{
		Status: "success", DispatchToken: dispatched.DispatchToken,
	}, nil, fixture.workerHeaders())
	_, status, body = postProtocolJob(t, fixture, "kudu.table.truncate", map[string]any{
		"table": "db.new_table", "confirm": "DELETE", "acknowledge": true,
	}, "")
	if status != http.StatusAccepted {
		t.Fatalf("table lock was not released after DDL: %d %s", status, body)
	}
}

func TestKuduResourceKeyOverlap(t *testing.T) {
	tests := []struct {
		left, right string
		overlap     bool
	}{
		{"t:db.alpha", "t:db.alpha", true},
		{"t:db.alpha", "t:db.beta", false},
		{"t:db.alpha", "d:db", true},
		{"t:other.alpha", "d:db", false},
		{"t:db.alpha", "p:db.a", true},
		{"t:db.alpha", "p:other", false},
		{"t:db.alpha", "s:alpha", true},
		{"t:db.alpha", "s:beta", false},
		{"d:db", "d:db.child", true},
		{"d:db", "d:db2", false},
		{"d:db", "p:db", true},
		{"d:db", "p:other", false},
		{"d:db", "s:anything", true},
		{"p:foo", "p:foobar", true},
		{"p:foo", "p:bar", false},
		{"s:bar", "s:foobar", true},
		{"s:bar", "s:baz", false},
		{"p:foo", "s:bar", true},
	}
	for _, test := range tests {
		if got := kuduResourceKeysOverlap(test.left, test.right); got != test.overlap {
			t.Errorf("overlap(%q, %q) = %v, want %v", test.left, test.right, got, test.overlap)
		}
		if got := kuduResourceKeysOverlap(test.right, test.left); got != test.overlap {
			t.Errorf("overlap(%q, %q) = %v, want %v", test.right, test.left, got, test.overlap)
		}
	}
}

func TestKuduCompareRunUsesTargetClusterAndRedactsBrowserView(t *testing.T) {
	fixture := newKuduProtocolFixture(t)
	var target shared.Cluster
	requestJSON(t, fixture.admin, http.MethodPost, fixture.base+"/api/clusters", map[string]any{
		"name": "compare-target", "type": "kudu", "enabled": true,
		"config": map[string]any{"masters": "127.0.0.2:7051", "password": "target-secret"},
	}, &target, nil)
	payload := map[string]any{
		"mode": "TABLE", "left_table": "db.left", "right_table": "db.right", "target_cluster_id": target.ID,
		"compare_data": true, "max_rows": 100, "sample_limit": 10,
	}
	job, status, body := postProtocolJob(t, fixture, "kudu.compare.run", payload, "")
	if status != http.StatusAccepted {
		t.Fatalf("create compare = %d: %s", status, body)
	}
	var browserEnvelope map[string]json.RawMessage
	if err := json.Unmarshal(job.Payload, &browserEnvelope); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(browserEnvelope["target_cluster"]), "config") || strings.Contains(string(body), "target-secret") {
		t.Fatalf("browser compare response exposed target config: %s", body)
	}
	dispatched := dispatchProtocolJob(t, fixture)
	var workerEnvelope struct {
		Cluster       shared.Cluster  `json:"cluster"`
		TargetCluster shared.Cluster  `json:"target_cluster"`
		Request       json.RawMessage `json:"request"`
	}
	if err := json.Unmarshal(dispatched.Payload, &workerEnvelope); err != nil {
		t.Fatal(err)
	}
	if workerEnvelope.TargetCluster.ID != target.ID || workerEnvelope.TargetCluster.Config["password"] != "target-secret" {
		t.Fatalf("worker did not receive target cluster config: %+v", workerEnvelope.TargetCluster)
	}
	if dispatched.TargetCluster == nil || dispatched.TargetCluster.ID != target.ID || dispatched.TargetCluster.Config["password"] != "target-secret" {
		t.Fatalf("worker top-level target cluster is missing: %+v", dispatched.TargetCluster)
	}
	if count := countKuduTestRows(t, fixture.server, `SELECT COUNT(*) FROM kudu_resource_locks WHERE job_id = ?`, job.ID); count != 2 {
		t.Fatalf("compare lock count = %d, want 2", count)
	}
	_, status, body = postProtocolJobOnCluster(t, fixture, target.ID, "kudu.table.drop", map[string]any{
		"table": "db.right", "confirm": "DROP", "acknowledge": true,
	}, "")
	if status != http.StatusConflict || !strings.Contains(string(body), "JOB_CONFLICT") {
		t.Fatalf("right-cluster lock conflict = %d: %s", status, body)
	}
	requestJSON(t, fixture.admin, http.MethodGet, fixture.base+"/api/jobs/"+job.ID, nil, &job, nil)
	if strings.Contains(string(job.Payload), "target-secret") || job.TargetCluster == nil || job.TargetCluster.Config != nil {
		t.Fatalf("GET job exposed target config: payload=%s target=%+v", job.Payload, job.TargetCluster)
	}

	requestJSON(t, fixture.admin, http.MethodPut, fixture.base+"/api/clusters/"+strconv.FormatInt(target.ID, 10), map[string]any{
		"name": target.Name, "type": "kudu", "enabled": false, "config": target.Config,
	}, &target, nil)
	_, status, body = postProtocolJob(t, fixture, "kudu.compare.run", payload, "")
	if status != http.StatusBadRequest || !strings.Contains(string(body), "disabled") {
		t.Fatalf("disabled target compare = %d: %s", status, body)
	}
	var hive shared.Cluster
	requestJSON(t, fixture.admin, http.MethodPost, fixture.base+"/api/clusters", map[string]any{
		"name": "not-kudu", "type": "hive", "enabled": true,
		"config": map[string]any{"platform": "apache", "address": "127.0.0.1", "port": 10000},
	}, &hive, nil)
	payload["target_cluster_id"] = hive.ID
	_, status, body = postProtocolJob(t, fixture, "kudu.compare.run", payload, "")
	if status != http.StatusBadRequest || !strings.Contains(string(body), "Kudu") {
		t.Fatalf("non-Kudu target compare = %d: %s", status, body)
	}
}

func postProtocolJobOnCluster(t *testing.T, fixture kuduProtocolFixture, clusterID int64, operation string, payload any, idempotencyKey string) (shared.WorkerJob, int, []byte) {
	t.Helper()
	body := map[string]any{"cluster_id": clusterID, "operation": operation, "payload": payload}
	if idempotencyKey != "" {
		body["idempotency_key"] = idempotencyKey
	}
	response, data := doJSON(t, fixture.admin, http.MethodPost, fixture.jobsURL(), body, nil)
	var job shared.WorkerJob
	if response.StatusCode == http.StatusAccepted {
		if err := json.Unmarshal(data, &job); err != nil {
			t.Fatal(err)
		}
	}
	return job, response.StatusCode, data
}

func TestKuduReplicaOperationIsQueuedAndWorkerCanReturnUnsupported(t *testing.T) {
	fixture := newKuduProtocolFixture(t)
	job, status, body := postProtocolJob(t, fixture, "kudu.table.replicas", map[string]any{"table": "db.demo", "replicas": 3}, "")
	if status != http.StatusAccepted {
		t.Fatalf("replicas create = %d: %s", status, body)
	}
	dispatched := dispatchProtocolJob(t, fixture)
	requestJSON(t, &http.Client{}, http.MethodPost, fixture.base+"/api/worker/jobs/"+dispatched.ID+"/result", shared.CommandResult{
		Status: "failed", Error: "UNSUPPORTED: replica management is not available", DispatchToken: dispatched.DispatchToken,
	}, nil, fixture.workerHeaders())
	var completed shared.WorkerJob
	requestJSON(t, fixture.admin, http.MethodGet, fixture.base+"/api/jobs/"+job.ID, nil, &completed, nil)
	if completed.Status != "failed" || !strings.Contains(completed.Error, "UNSUPPORTED") {
		t.Fatalf("unexpected replicas result: %+v", completed)
	}
}

func TestWorkerStateRecoveryReleasesExpiredDestructiveLocks(t *testing.T) {
	dataDir := t.TempDir()
	cfg := Config{Listen: "127.0.0.1:0", DataDir: dataDir, AdminUsername: "admin", AdminPassword: "test-password", AgentBinDir: t.TempDir()}
	server, err := NewServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	_, err = server.db.Exec(`INSERT INTO workers(id, name, capabilities, status, last_seen_at, worker_token_hash) VALUES(1, 'recovery-worker', '["kudu"]', 'online', ?, 'hash')`, now)
	if err != nil {
		t.Fatal(err)
	}
	_, err = server.db.Exec(`INSERT INTO clusters(id, name, type, config, enabled) VALUES(1, 'recovery-kudu', 'kudu', '{"masters":"127.0.0.1:7051"}', 1)`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = server.db.Exec(`INSERT INTO worker_jobs(id, worker_id, cluster_id, operation, payload, status, dispatch_token, attempt, lease_expires_at) VALUES('recovery-job', 1, 1, 'kudu.table.truncate', '{}', 'dispatched', 'dispatch-old', 1, ?)`, now.Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	_, err = server.db.Exec(`INSERT INTO kudu_resource_locks(cluster_id, resource_key, job_id, acquired_at) VALUES(1, 't:db.demo', 'recovery-job', ?)`, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := NewServer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	job, err := reopened.workerJobByID("recovery-job")
	if err != nil {
		t.Fatal(err)
	}
	if job.Status != "failed" || !strings.Contains(job.Error, "outcome is uncertain") {
		t.Fatalf("unexpected recovered job: %+v", job)
	}
	if count := countKuduTestRows(t, reopened, `SELECT COUNT(*) FROM kudu_resource_locks WHERE job_id = ?`, job.ID); count != 0 {
		t.Fatal("restart did not release expired destructive lock")
	}
}

func TestWorkerJobProtocolMigrationFromLegacySchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = legacy.Exec(`CREATE TABLE worker_jobs (
		id TEXT PRIMARY KEY,
		worker_id INTEGER NOT NULL,
		cluster_id INTEGER NOT NULL,
		operation TEXT NOT NULL,
		payload TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'pending',
		dispatch_token TEXT NOT NULL DEFAULT '',
		result TEXT,
		error TEXT NOT NULL DEFAULT '',
		created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
		lease_expires_at DATETIME
	)`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`INSERT INTO worker_jobs(id, worker_id, cluster_id, operation, payload, status, dispatch_token) VALUES('legacy-job', 1, 1, 'kudu.tables.list', '{}', 'dispatched', 'legacy-dispatch')`); err != nil {
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := openDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var processed, canceled, attempt int
	var idempotencyKey string
	if err := db.QueryRow(`SELECT progress_processed, cancel_requested, idempotency_key, attempt FROM worker_jobs WHERE id = 'legacy-job'`).Scan(&processed, &canceled, &idempotencyKey, &attempt); err != nil {
		t.Fatal(err)
	}
	if processed != 0 || canceled != 0 || idempotencyKey != "" || attempt != 1 {
		t.Fatalf("unexpected migrated values: processed=%d canceled=%d key=%q attempt=%d", processed, canceled, idempotencyKey, attempt)
	}
}

func TestKuduClusterKerberosConfigNormalizedAndForwarded(t *testing.T) {
	fixture := newKuduProtocolFixture(t)
	var cluster shared.Cluster
	requestJSON(t, fixture.admin, http.MethodPost, fixture.base+"/api/clusters", map[string]any{
		"name": "secure-kudu", "type": "kudu", "enabled": true,
		"config": map[string]any{
			"masters":                 " 127.0.0.3:7051 ",
			"kerberos_enabled":        true,
			"kerberos_principal":      " orbit@EXAMPLE.COM ",
			"kerberos_keytab_path":    " /etc/orbit-console/keytabs/orbit.keytab ",
			"kerberos_krb5_conf_path": " /etc/krb5.conf ",
		},
	}, &cluster, nil)
	if cluster.Config["kerberos_enabled"] != true ||
		cluster.Config["kerberos_principal"] != "orbit@EXAMPLE.COM" ||
		cluster.Config["kerberos_keytab_path"] != "/etc/orbit-console/keytabs/orbit.keytab" ||
		cluster.Config["kerberos_krb5_conf_path"] != "/etc/krb5.conf" {
		t.Fatalf("unexpected stored kerberos config: %+v", cluster.Config)
	}
	_, status, body := postProtocolJobOnCluster(t, fixture, cluster.ID, "kudu.cluster.test", map[string]any{}, "")
	if status != http.StatusAccepted {
		t.Fatalf("create kerberos cluster test job = %d: %s", status, body)
	}
	dispatched := dispatchProtocolJob(t, fixture)
	var envelope struct {
		Cluster shared.Cluster `json:"cluster"`
	}
	if err := json.Unmarshal(dispatched.Payload, &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Cluster.Config["kerberos_enabled"] != true ||
		envelope.Cluster.Config["kerberos_principal"] != "orbit@EXAMPLE.COM" ||
		envelope.Cluster.Config["kerberos_keytab_path"] != "/etc/orbit-console/keytabs/orbit.keytab" ||
		envelope.Cluster.Config["kerberos_krb5_conf_path"] != "/etc/krb5.conf" {
		t.Fatalf("worker did not receive kerberos config: %+v", envelope.Cluster.Config)
	}
}

func countKuduTestRows(t *testing.T, server *Server, query string, args ...any) int {
	t.Helper()
	var count int
	if err := server.db.QueryRow(query, args...).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}
