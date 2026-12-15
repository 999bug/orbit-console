package control

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"orbit-console/internal/shared"
)

func TestKuduAutoCreateActionNormalization(t *testing.T) {
	enabled := true
	actions, err := normalizeKuduTestActions(&shared.KuduTestActionsRequest{CreateTables: &enabled})
	if err != nil {
		t.Fatalf("normalize auto create actions: %v", err)
	}
	if !actions.CreateTables || actions.CreateTableCount != 1 || actions.CreateTableRows != 5 {
		t.Fatalf("unexpected auto create defaults: %+v", actions)
	}
	if actions.CreateTableDatabase != "" || actions.CreateTablePrefix != "" {
		t.Fatalf("auto settings should stay empty for worker defaults: %+v", actions)
	}
	zero := 0
	if _, err := normalizeKuduTestActions(&shared.KuduTestActionsRequest{
		CreateTables: &enabled, CreateTableCount: &zero,
	}); err == nil {
		t.Fatal("expected zero create_table_count to be rejected")
	}
	badPrefix := "bad.prefix"
	if _, err := normalizeKuduTestActions(&shared.KuduTestActionsRequest{
		CreateTables: &enabled, CreateTablePrefix: &badPrefix,
	}); err == nil {
		t.Fatal("expected invalid prefix to be rejected")
	}
	disabled := false
	actions, err = normalizeKuduTestActions(&shared.KuduTestActionsRequest{
		DeleteRows: boolPointer(true), DeleteCount: intPointer(2),
		CreateTables: &disabled, CreateTablePrefix: &badPrefix, CreateTableCount: intPointer(3),
	})
	if err != nil {
		t.Fatalf("disabled auto create should be ignored: %v", err)
	}
	if actions.CreateTablePrefix != "" || actions.CreateTableCount != 0 {
		t.Fatalf("disabled auto create settings should be cleared: %+v", actions)
	}
}

func TestKuduAutoCreateOnlyScheduleAllowsEmptyTargets(t *testing.T) {
	fixture := newKuduProtocolFixture(t)
	enabled := true
	interval := 60
	schedule := createKuduSchedule(t, fixture, shared.KuduTestScheduleRequest{
		ClusterID:       fixture.cluster.ID,
		Name:            "auto-create-only",
		Enabled:         &enabled,
		IntervalSeconds: &interval,
		Tables:          []string{},
		Actions:         &shared.KuduTestActionsRequest{CreateTables: &enabled},
	})
	if len(schedule.Tables) != 0 || !schedule.Actions.CreateTables || schedule.Actions.CreateTableCount != 1 || schedule.Actions.CreateTableRows != 5 {
		t.Fatalf("unexpected auto-create schedule: %+v", schedule)
	}
	payload := json.RawMessage(`{"tables":[],"actions":{"create_tables":true,"create_table_count":1,"create_table_rows":5}}`)
	locks, err := workerJobResourceRequirements(shared.Cluster{ID: fixture.cluster.ID, Type: "kudu"}, "kudu.test.run", payload)
	if err != nil || len(locks) != 0 {
		t.Fatalf("auto-create test payload locks = %v, err = %v", locks, err)
	}
	invalid := json.RawMessage(`{"tables":[],"actions":{"delete_rows":true}}`)
	if _, err := workerJobResourceRequirements(shared.Cluster{ID: fixture.cluster.ID, Type: "kudu"}, "kudu.test.run", invalid); err == nil {
		t.Fatal("expected table action without targets to be rejected")
	}
}

func TestKuduAutoCreateManualRequestValidation(t *testing.T) {
	normalized, err := normalizeKuduAutoCreateRequest(shared.KuduAutoCreateRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if normalized.Database != "default" || normalized.Prefix != "orbit_auto_" || normalized.Count != 1 || normalized.Rows != 5 || normalized.NumReplicas != 1 {
		t.Fatalf("unexpected auto create defaults: %+v", normalized)
	}
	if _, err := normalizeKuduAutoCreateRequest(shared.KuduAutoCreateRequest{Count: 21}); err == nil {
		t.Fatal("expected count > 20 to be rejected")
	}
	if _, err := normalizeKuduAutoCreateRequest(shared.KuduAutoCreateRequest{Rows: 101}); err == nil {
		t.Fatal("expected rows > 100 to be rejected")
	}
	if _, err := normalizeKuduAutoCreateRequest(shared.KuduAutoCreateRequest{NumReplicas: 2}); err == nil {
		t.Fatal("expected even replicas to be rejected")
	}
}

func TestWorkerLogsRequiresHostDeploymentAndAdmin(t *testing.T) {
	server, base, admin := newOptimizationServer(t)
	viewer := optimizationViewerClient(t, server)
	var worker shared.Worker
	requestJSON(t, admin, http.MethodPost, base+"/api/workers", map[string]any{
		"name": "logs-worker", "capabilities": []string{"kudu"},
	}, &worker, nil)

	response, _ := doJSON(t, viewer, http.MethodGet, fmt.Sprintf("%s/api/workers/%d/logs", base, worker.ID), nil, nil)
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer logs status = %d, want 403", response.StatusCode)
	}
	response, body := doJSON(t, admin, http.MethodGet, fmt.Sprintf("%s/api/workers/%d/logs", base, worker.ID), nil, nil)
	if response.StatusCode != http.StatusConflict || !strings.Contains(string(body), "not associated with a host") {
		t.Fatalf("manual worker logs = %d: %s", response.StatusCode, body)
	}
	response, _ = doJSON(t, admin, http.MethodGet, fmt.Sprintf("%s/api/workers/%d/logs?lines=5", base, worker.ID), nil, nil)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid lines status = %d, want 400", response.StatusCode)
	}
}

func TestInstallWorkerScriptCreatesKeytabDirectory(t *testing.T) {
	if !strings.Contains(string(installWorkerScript), `"$ENV_DIR/keytabs"`) {
		t.Fatal("worker installer must create the standard keytab directory")
	}
}

func TestWorkerDownloadFetchesJarOnDemandAndCaches(t *testing.T) {
	var requests int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/hadoop-worker_0.3.1_cdh6.jar" {
			http.NotFound(w, r)
			return
		}
		atomic.AddInt32(&requests, 1)
		_, _ = w.Write([]byte("cdh6-on-demand-jar"))
	}))
	defer upstream.Close()
	server, base, admin := newOptimizationServer(t)
	server.cfg.Version = "v0.3.1"
	server.cfg.WorkerJarBaseURL = upstream.URL

	var worker shared.Worker
	requestJSON(t, admin, http.MethodPost, base+"/api/workers", map[string]any{
		"name": "on-demand-cdh6", "platform": "cdh6", "capabilities": []string{"kudu"},
	}, &worker, nil)
	for attempt := 0; attempt < 2; attempt++ {
		response, body := doJSON(t, &http.Client{}, http.MethodGet, base+"/api/worker/download?token="+url.QueryEscape(worker.EnrollmentToken), nil, nil)
		if response.StatusCode != http.StatusOK || string(body) != "cdh6-on-demand-jar" {
			t.Fatalf("download attempt %d = %d %q", attempt, response.StatusCode, body)
		}
	}
	if got := atomic.LoadInt32(&requests); got != 1 {
		t.Fatalf("upstream downloads = %d, want 1 (second request should use cache)", got)
	}
	cached := filepath.Join(server.cfg.DataDir, "worker-jars", "hadoop-worker_0.3.1_cdh6.jar")
	data, err := os.ReadFile(cached)
	if err != nil || string(data) != "cdh6-on-demand-jar" {
		t.Fatalf("cached jar = %q, err=%v", data, err)
	}
}

func TestWorkerInstallProgressPersistedAndJarDownloadCallback(t *testing.T) {
	payload := bytes.Repeat([]byte("0123456789abcdef"), 4096)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/hadoop-worker_0.3.1_cdh6.jar" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
		_, _ = w.Write(payload)
	}))
	defer upstream.Close()
	server, base, admin := newOptimizationServer(t)
	server.cfg.Version = "v0.3.1"
	server.cfg.WorkerJarBaseURL = upstream.URL
	var worker shared.Worker
	requestJSON(t, admin, http.MethodPost, base+"/api/workers", map[string]any{
		"name": "progress-worker", "platform": "cdh6", "capabilities": []string{"kudu"},
	}, &worker, nil)

	server.beginWorkerInstall(worker.ID)
	current, err := server.workerByID(worker.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.InstallState != "installing" || current.InstallProgress != 5 || current.InstallMessage != workerInstallStartMessage {
		t.Fatalf("unexpected initial progress: %+v", current)
	}
	var calls int
	var lastDownloaded, lastTotal int64
	if _, err := server.ensureWorkerJar(context.Background(), "cdh6", func(downloaded, total int64) {
		calls++
		lastDownloaded = downloaded
		lastTotal = total
	}); err != nil {
		t.Fatal(err)
	}
	if calls == 0 || lastDownloaded != int64(len(payload)) || lastTotal != int64(len(payload)) {
		t.Fatalf("jar download progress calls=%d downloaded=%d total=%d", calls, lastDownloaded, lastTotal)
	}

	server.setWorkerInstallProgress(worker.ID, 45, "通过 SSH 执行安装脚本（下载 JAR、配置 systemd 服务）")
	server.failWorkerInstall(worker.ID, "simulated failure")
	failed, err := server.workerByID(worker.ID)
	if err != nil {
		t.Fatal(err)
	}
	if failed.InstallState != "failed" || failed.InstallProgress != 45 || !strings.Contains(failed.InstallMessage, "SSH") || failed.InstallError != "simulated failure" {
		t.Fatalf("unexpected failed progress: %+v", failed)
	}

	server.setWorkerInstallProgress(worker.ID, 95, "等待 Worker 注册")
	server.finishWorkerInstall(worker.ID, "部署完成，Worker 已上线")
	done, err := server.workerByID(worker.ID)
	if err != nil {
		t.Fatal(err)
	}
	if done.InstallState != "installed" || done.InstallProgress != 100 || done.InstallError != "" || !strings.Contains(done.InstallMessage, "部署完成") {
		t.Fatalf("unexpected finished progress: %+v", done)
	}
}

func TestNormalizeHdfsPathAcceptsUriForms(t *testing.T) {
	for raw, want := range map[string]string{
		"hdfs://10.1.135.135:8020/hbase": "/hbase",
		"hdfs://nn:8020/":                "/",
		"webhdfs://host:50070/hbase/a/":  "/hbase/a",
		"/hbase/":                        "/hbase",
	} {
		got, err := normalizeHdfsPath(raw, true)
		if err != nil || got != want {
			t.Fatalf("normalizeHdfsPath(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	for _, bad := range []string{"http://host/hbase", "hdfs://host", "hdfs:///hbase", "/hbase/../etc"} {
		if _, err := normalizeHdfsPath(bad, true); err == nil {
			t.Fatalf("expected normalizeHdfsPath(%q) to be rejected", bad)
		}
	}
	cluster := shared.Cluster{ID: 4, Name: "hdfs", Type: "hdfs", Enabled: true, Config: map[string]any{
		"platform": "cdh6", "default_fs": "hdfs://10.1.135.135:8020", "allowed_paths": []any{"/hbase"},
	}}
	if err := validateHdfsJob(cluster, "hdfs.fs.list", json.RawMessage(`{"path":"hdfs://10.1.135.135:8020/hbase"}`)); err != nil {
		t.Fatalf("full HDFS URI should pass validation and scope check: %v", err)
	}
}

func TestWorkerJarChecksumHelper(t *testing.T) {
	path := filepath.Join(t.TempDir(), "worker.jar")
	content := []byte("orbit-worker-checksum-test")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(content)
	want := hex.EncodeToString(sum[:])
	got, err := fileSHA256Hex(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("checksum = %s, want %s", got, want)
	}
}

func TestWaitForWorkerEnrollmentRequiresEnrollmentAfterTokenRotation(t *testing.T) {
	server, base, admin := newOptimizationServer(t)
	worker := createProvisionTestWorker(t, base, admin, "redeploy-worker")
	requestJSON(t, admin, http.MethodPost, base+"/api/worker/enroll", shared.WorkerEnrollRequest{
		EnrollmentToken: worker.EnrollmentToken,
		Name:            worker.Name,
		Capabilities:    []string{"kudu"},
		WorkerInfo:      shared.WorkerInfo{Version: "test", Hostname: "old-host", OS: "linux", Arch: "amd64"},
	}, nil, nil)
	if _, err := server.waitForWorkerEnrollment(context.Background(), worker.ID, time.Second); err != nil {
		t.Fatalf("expected initial enrollment to be ready: %v", err)
	}
	if _, err := server.rotateWorkerEnrollmentToken(worker.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := server.waitForWorkerEnrollment(context.Background(), worker.ID, 300*time.Millisecond); err == nil {
		t.Fatal("waitForWorkerEnrollment accepted a stale enrollment after token rotation")
	}
}

func TestWorkerJarOnDemandDownloadFailureAndTemplateURL(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream unavailable", http.StatusBadGateway)
	}))
	defer upstream.Close()
	server, base, admin := newOptimizationServer(t)
	server.cfg.Version = "v0.3.1"
	server.cfg.WorkerJarBaseURL = upstream.URL
	var worker shared.Worker
	requestJSON(t, admin, http.MethodPost, base+"/api/workers", map[string]any{
		"name": "on-demand-fail", "platform": "cdh6", "capabilities": []string{"kudu"},
	}, &worker, nil)
	response, body := doJSON(t, &http.Client{}, http.MethodGet, base+"/api/worker/download?token="+url.QueryEscape(worker.EnrollmentToken), nil, nil)
	if response.StatusCode != http.StatusServiceUnavailable || !strings.Contains(string(body), "Worker JAR is unavailable") {
		t.Fatalf("failed download = %d: %s", response.StatusCode, body)
	}

	templateServer := &Server{cfg: Config{Version: "v0.3.1", WorkerJarBaseURL: "https://mirror.example/workers/{platform}/{version_no_v}/{filename}"}}
	downloadURL, err := templateServer.workerJarDownloadURL("cdh6")
	if err != nil {
		t.Fatal(err)
	}
	if downloadURL != "https://mirror.example/workers/cdh6/0.3.1/hadoop-worker_0.3.1_cdh6.jar" {
		t.Fatalf("template download URL = %q", downloadURL)
	}
}

func TestQuickAddHostRequiresConfirmationAndAvailableJarForWorker(t *testing.T) {
	server, base, admin := newOptimizationServer(t)
	response, body := doJSON(t, admin, http.MethodPost, base+"/api/hosts/quick-add", map[string]any{
		"address": "127.0.0.1", "username": "root", "password": "secret",
		"allowed_roots": []string{"/data"}, "install_agent": true,
	}, nil)
	if response.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), "explicit confirmation") {
		t.Fatalf("missing confirmation status = %d: %s", response.StatusCode, body)
	}
	response, body = doJSON(t, admin, http.MethodPost, base+"/api/hosts/quick-add", map[string]any{
		"address": "127.0.0.1", "username": "root", "password": "secret",
		"allowed_roots": []string{"/data"}, "install_agent": true, "changes_confirmed": true,
		"deploy_worker": true, "platform": "cdh6",
	}, nil)
	if response.StatusCode != http.StatusServiceUnavailable || !strings.Contains(string(body), "Worker JAR is unavailable") {
		t.Fatalf("missing worker jar status = %d: %s", response.StatusCode, body)
	}
	var hostCount int
	if err := server.db.QueryRow(`SELECT COUNT(*) FROM hosts`).Scan(&hostCount); err != nil || hostCount != 0 {
		t.Fatalf("failed quick add created host: count=%d err=%v", hostCount, err)
	}
}

func TestQuickAddHostInstallFailureRollsBackHostRecord(t *testing.T) {
	sshServer := newCommandSSHServer(t)
	server, base, admin := newOptimizationServer(t)
	credential := createPermissionTestCredential(t, base, admin, sshServer.port, "saved-sudo")
	sshServer.onCommand = func(command string) error {
		if strings.Contains(command, "/install-agent.sh") {
			return fmt.Errorf("setfacl is required; install the acl package and retry")
		}
		return nil
	}
	response, body := doJSON(t, admin, http.MethodPost, base+"/api/hosts/quick-add", map[string]any{
		"credential_id":     credential.ID,
		"address":           "127.0.0.1",
		"allowed_roots":     []string{"/data/quick-add"},
		"install_agent":     true,
		"install_root":      "/opt/orbit-console",
		"changes_confirmed": true,
	}, nil)
	if response.StatusCode != http.StatusBadGateway || !strings.Contains(string(body), "agent installation failed") {
		t.Fatalf("failed quick add = %d: %s", response.StatusCode, body)
	}
	var hostCount int
	if err := server.db.QueryRow(`SELECT COUNT(*) FROM hosts`).Scan(&hostCount); err != nil || hostCount != 0 {
		t.Fatalf("failed quick add left host record behind: count=%d err=%v", hostCount, err)
	}
}

func TestQuickAddHostAutomaticallyInstallsAgentAndWorker(t *testing.T) {
	sshServer := newCommandSSHServer(t)
	server, base, admin := newOptimizationServer(t)
	credential := createPermissionTestCredential(t, base, admin, sshServer.port, "saved-sudo")
	jar := filepath.Join(t.TempDir(), "hadoop-worker.jar")
	if err := os.WriteFile(jar, []byte("worker-jar-content"), 0o600); err != nil {
		t.Fatal(err)
	}
	server.cfg.WorkerJarPath = jar

	sshServer.onCommand = func(command string) error {
		if !strings.Contains(command, "/install-worker.sh") {
			return nil
		}
		match := regexp.MustCompile(`--token '([^']+)'`).FindStringSubmatch(command)
		if len(match) != 2 {
			return fmt.Errorf("worker provision command missing enrollment token")
		}
		response, err := http.Get(base + "/api/worker/download?token=" + url.QueryEscape(match[1]))
		if err != nil {
			return err
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return fmt.Errorf("worker JAR download failed: %d", response.StatusCode)
		}
		_, _ = io.Copy(io.Discard, response.Body)
		payload, err := json.Marshal(shared.WorkerEnrollRequest{
			EnrollmentToken: match[1],
			Name:            "quick-host",
			Capabilities:    []string{"kudu", "hdfs", "hive", "hbase"},
			WorkerInfo:      shared.WorkerInfo{Version: "test", Hostname: "quick-host", OS: "linux", Arch: "amd64"},
		})
		if err != nil {
			return err
		}
		enrollResponse, err := http.Post(base+"/api/worker/enroll", "application/json", bytes.NewReader(payload))
		if err != nil {
			return err
		}
		defer enrollResponse.Body.Close()
		if enrollResponse.StatusCode != http.StatusOK {
			return fmt.Errorf("worker enrollment failed: %d", enrollResponse.StatusCode)
		}
		return nil
	}

	var result struct {
		Host           shared.Host   `json:"host"`
		AgentInstalled bool          `json:"agent_installed"`
		Worker         shared.Worker `json:"worker"`
	}
	requestJSON(t, admin, http.MethodPost, base+"/api/hosts/quick-add", map[string]any{
		"credential_id":     credential.ID,
		"address":           "127.0.0.1",
		"allowed_roots":     []string{"/data/quick-add"},
		"install_agent":     true,
		"install_root":      "/opt/orbit-console",
		"deploy_worker":     true,
		"platform":          "cdh6",
		"changes_confirmed": true,
	}, &result, nil)
	if result.Host.ID == 0 || !result.AgentInstalled || result.Worker.ID == 0 {
		t.Fatalf("unexpected quick-add result: %+v", result)
	}
	if result.Worker.HostID != result.Host.ID || result.Worker.InstallState != "installing" {
		t.Fatalf("unexpected automated worker: %+v", result.Worker)
	}
	var credentialID int64
	var address, fingerprint string
	if err := server.db.QueryRow(`SELECT provision_credential_id, provision_address, provision_fingerprint FROM hosts WHERE id = ?`, result.Host.ID).
		Scan(&credentialID, &address, &fingerprint); err != nil {
		t.Fatal(err)
	}
	if credentialID != credential.ID || address != "127.0.0.1" || fingerprint != sshServer.fingerprint {
		t.Fatalf("host provision info not remembered: credential=%d address=%q fingerprint=%q", credentialID, address, fingerprint)
	}
	installed := waitHostWorkerInstallState(t, server, result.Worker.ID, "installed")
	if !installed.Enrolled || installed.Status != "online" || installed.InstallError != "" {
		t.Fatalf("unexpected installed worker: %+v", installed)
	}
	if len(installed.Capabilities) != 4 {
		t.Fatalf("worker capabilities = %v, want all four", installed.Capabilities)
	}
}
