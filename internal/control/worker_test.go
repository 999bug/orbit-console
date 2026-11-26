package control

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"orbit-console/internal/shared"
)

func TestWorkerJobWorkflow(t *testing.T) {
	server, err := NewServer(Config{
		Listen:        "127.0.0.1:0",
		DataDir:       t.TempDir(),
		PublicURL:     "http://example.test",
		AdminUsername: "admin",
		AdminPassword: "test-password",
		AgentBinDir:   t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	httpServer := httptest.NewServer(server.routes())
	defer httpServer.Close()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 15 * time.Second}
	base := httpServer.URL
	var user authUser
	requestJSON(t, client, http.MethodPost, base+"/api/auth/login", map[string]string{"username": "admin", "password": "test-password"}, &user, nil)

	var worker shared.Worker
	requestJSON(t, client, http.MethodPost, base+"/api/workers", map[string]any{
		"name":         "kudu-worker",
		"capabilities": []string{"kudu"},
	}, &worker, nil)
	if worker.EnrollmentToken == "" {
		t.Fatal("missing worker enrollment token")
	}

	var cluster shared.Cluster
	requestJSON(t, client, http.MethodPost, base+"/api/clusters", map[string]any{
		"name":    "kudu-local",
		"type":    "kudu",
		"config":  map[string]any{"masters": "127.0.0.1:7051", "operation_timeout_ms": 30000, "admin_timeout_ms": 60000},
		"enabled": true,
	}, &cluster, nil)

	requestJSON(t, client, http.MethodPut, base+"/api/clusters/"+strconv.FormatInt(cluster.ID, 10), map[string]any{
		"name":   "kudu-updated",
		"config": map[string]any{"masters": "127.0.0.2:7051"},
	}, &cluster, nil)
	if cluster.Name != "kudu-updated" || cluster.Config["operation_timeout_ms"] != float64(30000) || cluster.Config["admin_timeout_ms"] != float64(60000) {
		t.Fatalf("cluster update did not preserve config: %+v", cluster)
	}
	response, body := doJSON(t, client, http.MethodPut, base+"/api/clusters/"+strconv.FormatInt(cluster.ID, 10), map[string]any{"type": "hive"}, nil)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("cluster type change status = %d: %s", response.StatusCode, body)
	}

	response, body = doJSON(t, client, http.MethodPost, base+"/api/worker/enroll", shared.WorkerEnrollRequest{
		EnrollmentToken: worker.EnrollmentToken,
		Name:            worker.Name,
		Capabilities:    []string{"kudu", "hive"},
	}, nil)
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("unauthorized capability status = %d, want 403: %s", response.StatusCode, body)
	}

	var enrollment shared.WorkerEnrollResponse
	requestJSON(t, client, http.MethodPost, base+"/api/worker/enroll", shared.WorkerEnrollRequest{
		EnrollmentToken: worker.EnrollmentToken,
		Name:            worker.Name,
		Capabilities:    []string{"kudu"},
		WorkerInfo: shared.WorkerInfo{
			Version:  "test",
			Hostname: "worker-host",
			OS:       "linux",
			Arch:     "amd64",
		},
	}, &enrollment, nil)
	if enrollment.WorkerToken == "" {
		t.Fatal("missing worker token")
	}
	workerHeaders := map[string]string{"X-Worker-Token": enrollment.WorkerToken}
	requestJSON(t, client, http.MethodPost, base+"/api/worker/heartbeat", shared.WorkerHeartbeatRequest{WorkerInfo: shared.WorkerInfo{Version: "test", Hostname: "worker-host", OS: "linux", Arch: "amd64"}}, nil, workerHeaders)

	var offlineWorker shared.Worker
	requestJSON(t, client, http.MethodPost, base+"/api/workers", map[string]any{
		"name":         "offline-worker",
		"capabilities": []string{"kudu"},
	}, &offlineWorker, nil)
	if _, err := server.createWorkerJob(user, httptest.NewRequest(http.MethodPost, "/", nil), offlineWorker.ID, cluster, "kudu.tables.list", json.RawMessage(`{}`)); err == nil {
		t.Fatal("expected offline worker job creation to fail")
	}

	var queued shared.WorkerJob
	requestJSON(t, client, http.MethodPost, base+"/api/workers/"+strconv.FormatInt(worker.ID, 10)+"/jobs", shared.WorkerJobRequest{
		ClusterID: cluster.ID,
		Operation: "kudu.tables.list",
		Payload:   json.RawMessage(`{"prefix":"demo"}`),
	}, &queued, nil)
	if queued.Status != "pending" {
		t.Fatalf("unexpected queued status: %s", queued.Status)
	}

	var dispatched shared.WorkerJob
	requestJSON(t, client, http.MethodGet, base+"/api/worker/jobs/next", nil, &dispatched, workerHeaders)
	if dispatched.ID != queued.ID || dispatched.Status != "dispatched" || dispatched.DispatchToken == "" {
		t.Fatalf("unexpected dispatched job: %+v", dispatched)
	}
	var envelope struct {
		Cluster shared.Cluster `json:"cluster"`
		Request map[string]any `json:"request"`
	}
	if err := json.Unmarshal(dispatched.Payload, &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Cluster.ID != cluster.ID || envelope.Request["prefix"] != "demo" {
		t.Fatalf("unexpected job envelope: %+v", envelope)
	}

	requestJSON(t, client, http.MethodPost, base+"/api/worker/jobs/"+dispatched.ID+"/result", shared.CommandResult{
		Status:        "success",
		Result:        json.RawMessage(`{"tables":["demo"]}`),
		DispatchToken: dispatched.DispatchToken,
	}, nil, workerHeaders)

	var completed shared.WorkerJob
	requestJSON(t, client, http.MethodGet, base+"/api/jobs/"+dispatched.ID, nil, &completed, nil)
	if completed.Status != "success" || string(completed.Result) != `{"tables":["demo"]}` {
		t.Fatalf("unexpected completed job: %+v", completed)
	}

	var filtered []shared.WorkerJob
	requestJSON(t, client, http.MethodGet, base+"/api/jobs?operation=kudu.tables.list&limit=1", nil, &filtered, nil)
	if len(filtered) != 1 || filtered[0].ID != completed.ID {
		t.Fatalf("unexpected filtered jobs: %+v", filtered)
	}
	viewer := optimizationViewerClient(t, server)
	for _, path := range []string{base + "/api/jobs", base + "/api/jobs/" + completed.ID} {
		response, body := doJSON(t, viewer, http.MethodGet, path, nil, nil)
		if response.StatusCode != http.StatusForbidden {
			t.Fatalf("viewer job read status = %d, want 403: %s", response.StatusCode, body)
		}
	}

	var tested shared.WorkerJob
	requestJSON(t, client, http.MethodPost, base+"/api/clusters/"+strconv.FormatInt(cluster.ID, 10)+"/test", nil, &tested, nil)
	if tested.Operation != "kudu.cluster.test" || tested.Status != "pending" {
		t.Fatalf("unexpected cluster test job: %+v", tested)
	}
}
