package control

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"orbit-console/internal/shared"
)

func TestValidateDatasourceClusterConfigs(t *testing.T) {
	valid := []shared.Cluster{
		{Name: "hdfs-a", Type: "hdfs", Enabled: true, Config: map[string]any{
			"platform": "apache", "default_fs": "hdfs://nn:8020", "allowed_paths": []any{"/backup-test", "/backup-test/"},
		}},
		{Name: "hdfs-b", Type: "hdfs", Enabled: true, Config: map[string]any{
			"platform": "cdh6", "config_path": "/etc/hadoop/conf",
		}},
		{Name: "hive-direct", Type: "hive", Enabled: true, Config: map[string]any{
			"platform": "apache", "address": "127.0.0.1", "port": 10000,
			"allowed_database_prefixes": []any{"orbit_test"},
		}},
		{Name: "hive-ha", Type: "hive", Enabled: true, Config: map[string]any{
			"platform": "fi6.5.1", "ha": true, "zk_quorum": "127.0.0.1, 127.0.0.2",
			"kerberos_enabled": true, "kerberos_principal": "orbit@EXAMPLE.COM",
			"kerberos_keytab_path": "/etc/orbit.keytab",
		}},
		{Name: "hbase-config", Type: "hbase", Enabled: true, Config: map[string]any{
			"platform": "cdp7", "config_dir": "/etc/hbase/conf", "allowed_namespaces": []any{"orbit_test"},
		}},
		{Name: "hbase-quorum", Type: "hbase", Enabled: true, Config: map[string]any{
			"platform": "cdh6", "zookeeper_quorum": "127.0.0.1",
		}},
	}
	for index := range valid {
		if err := validateCluster(&valid[index]); err != nil {
			t.Fatalf("%s rejected: %v", valid[index].Name, err)
		}
	}
	if valid[3].Config["zk_port"] != 24002 || valid[3].Config["zk_namespace"] != "hiveserver2" {
		t.Fatalf("FI defaults not applied: %+v", valid[3].Config)
	}
	if valid[4].Config["zookeeper_port"] != 2181 || valid[4].Config["znode_parent"] != "/hbase" {
		t.Fatalf("HBase defaults not applied: %+v", valid[4].Config)
	}

	invalid := []shared.Cluster{
		{Name: "bad-hdfs", Type: "hdfs", Config: map[string]any{"platform": "apache"}},
		{Name: "bad-hdfs", Type: "hdfs", Config: map[string]any{"platform": "unknown", "default_fs": "hdfs://nn:8020"}},
		{Name: "bad-hdfs", Type: "hdfs", Config: map[string]any{"platform": "apache", "default_fs": "hdfs://nn:8020", "allowed_paths": []any{"/data/../etc"}}},
		{Name: "bad-hdfs", Type: "hdfs", Config: map[string]any{"platform": "apache", "default_fs": "hdfs://nn:8020", "allowed_paths": []any{"/"}}},
		{Name: "bad-hdfs", Type: "hdfs", Config: map[string]any{"platform": "apache", "default_fs": "http://nn:8020"}},
		{Name: "bad-hive", Type: "hive", Config: map[string]any{"platform": "apache"}},
		{Name: "bad-hive", Type: "hive", Config: map[string]any{"platform": "apache", "address": "127.0.0.1", "port": 70000}},
		{Name: "bad-hive", Type: "hive", Config: map[string]any{"platform": "apache", "ha": true}},
		{Name: "bad-hive", Type: "hive", Config: map[string]any{"platform": "apache", "address": "127.0.0.1", "allowed_database_prefixes": []any{"bad-db"}}},
		{Name: "bad-hive", Type: "hive", Config: map[string]any{"platform": "apache", "address": "127.0.0.1", "password": 123}},
		{Name: "bad-hbase", Type: "hbase", Config: map[string]any{"platform": "apache"}},
		{Name: "bad-hbase", Type: "hbase", Config: map[string]any{"platform": "apache", "config_dir": "relative"}},
		{Name: "bad-hbase", Type: "hbase", Config: map[string]any{"platform": "apache", "zookeeper_quorum": "127.0.0.1", "znode_parent": "hbase"}},
		{Name: "bad-hbase", Type: "hbase", Config: map[string]any{"platform": "apache", "zookeeper_quorum": "127.0.0.1", "allowed_namespaces": []any{"bad/ns"}}},
		{Name: "bad-kerberos", Type: "hdfs", Config: map[string]any{
			"platform": "apache", "default_fs": "hdfs://nn:8020", "kerberos_enabled": true,
		}},
	}
	for _, candidate := range invalid {
		if err := validateCluster(&candidate); err == nil {
			t.Fatalf("expected validation error for %+v", candidate.Config)
		}
	}
}

func TestHivePasswordEncryptedRedactedAndInjectedOnDispatch(t *testing.T) {
	server, base, admin := newOptimizationServer(t)
	var cluster shared.Cluster
	requestJSON(t, admin, http.MethodPost, base+"/api/clusters", map[string]any{
		"name": "hive-secret", "type": "hive", "enabled": true,
		"config": map[string]any{
			"platform": "fi6.5.1", "address": "127.0.0.1", "port": 10000,
			"username": "hive", "password": "super-secret-password",
		},
	}, &cluster, nil)
	if cluster.Config["password_configured"] != true {
		t.Fatalf("password_configured = %v, want true; config=%+v", cluster.Config["password_configured"], cluster.Config)
	}
	if _, exists := cluster.Config["password"]; exists {
		t.Fatal("create response exposed plaintext password")
	}
	if _, exists := cluster.Config["password_ciphertext"]; exists {
		t.Fatal("create response exposed password ciphertext")
	}
	var storedConfig string
	if err := server.db.QueryRow(`SELECT config FROM clusters WHERE id = ?`, cluster.ID).Scan(&storedConfig); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(storedConfig, "password_ciphertext") || strings.Contains(storedConfig, "super-secret-password") {
		t.Fatalf("stored hive config is not encrypted: %s", storedConfig)
	}

	var worker shared.Worker
	requestJSON(t, admin, http.MethodPost, base+"/api/workers", map[string]any{
		"name": "fi-worker", "platform": "fi6.5.1", "capabilities": []string{"kudu", "hdfs", "hive", "hbase"},
	}, &worker, nil)
	var enrollment shared.WorkerEnrollResponse
	requestJSON(t, &http.Client{}, http.MethodPost, base+"/api/worker/enroll", shared.WorkerEnrollRequest{
		EnrollmentToken: worker.EnrollmentToken, Name: worker.Name,
		Capabilities: []string{"kudu", "hdfs", "hive", "hbase"},
		WorkerInfo:   shared.WorkerInfo{Version: "test", Hostname: "fi-host", OS: "linux", Arch: "amd64", Platform: "fi6.5.1"},
	}, &enrollment, nil)
	headers := map[string]string{"X-Worker-Token": enrollment.WorkerToken}
	requestJSON(t, &http.Client{}, http.MethodPost, base+"/api/worker/heartbeat", shared.WorkerHeartbeatRequest{
		WorkerInfo: shared.WorkerInfo{Version: "test", Hostname: "fi-host", OS: "linux", Arch: "amd64", Platform: "fi6.5.1"},
	}, nil, headers)

	var job shared.WorkerJob
	requestJSON(t, admin, http.MethodPost, base+"/api/workers/"+strconv.FormatInt(worker.ID, 10)+"/jobs", shared.WorkerJobRequest{
		ClusterID: cluster.ID, Operation: "hive.databases.list", Payload: json.RawMessage(`{}`),
	}, &job, nil)
	var storedPayload string
	if err := server.db.QueryRow(`SELECT payload FROM worker_jobs WHERE id = ?`, job.ID).Scan(&storedPayload); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(storedPayload, "super-secret-password") || !strings.Contains(storedPayload, "password_ciphertext") {
		t.Fatalf("stored job payload leaked or lost credentials: %s", storedPayload)
	}
	response, body := doJSON(t, admin, http.MethodGet, base+"/api/jobs/"+job.ID, nil, nil)
	if response.StatusCode != http.StatusOK || strings.Contains(string(body), "super-secret-password") || strings.Contains(string(body), "password_ciphertext") {
		t.Fatalf("browser job view leaked credentials: %d %s", response.StatusCode, body)
	}

	var dispatched shared.WorkerJob
	requestJSON(t, &http.Client{}, http.MethodGet, base+"/api/worker/jobs/next", nil, &dispatched, headers)
	var envelope struct {
		Cluster shared.Cluster `json:"cluster"`
	}
	if err := json.Unmarshal(dispatched.Payload, &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Cluster.Config["password"] != "super-secret-password" {
		t.Fatalf("worker did not receive decrypted password: %+v", envelope.Cluster.Config)
	}
	if _, exists := envelope.Cluster.Config["password_ciphertext"]; exists {
		t.Fatal("worker envelope exposed password ciphertext")
	}

	// 更新时留空密码应保留原密码；clear_password 才能清除。
	var updated shared.Cluster
	requestJSON(t, admin, http.MethodPut, base+"/api/clusters/"+strconv.FormatInt(cluster.ID, 10), map[string]any{
		"name": "hive-secret", "enabled": true,
		"config": map[string]any{"platform": "fi6.5.1", "address": "127.0.0.2", "port": 10000, "password_configured": true},
	}, &updated, nil)
	if updated.Config["password_configured"] != true {
		t.Fatalf("password was not preserved on update: %+v", updated.Config)
	}
	requestJSON(t, admin, http.MethodPut, base+"/api/clusters/"+strconv.FormatInt(cluster.ID, 10), map[string]any{
		"name": "hive-secret", "enabled": true,
		"config": map[string]any{"platform": "fi6.5.1", "address": "127.0.0.2", "port": 10000, "clear_password": true},
	}, &updated, nil)
	if updated.Config["password_configured"] != false {
		t.Fatalf("clear_password did not clear password: %+v", updated.Config)
	}
}

func TestDatasourceClusterTestAndPlatformMatching(t *testing.T) {
	_, base, admin := newOptimizationServer(t)
	var worker shared.Worker
	requestJSON(t, admin, http.MethodPost, base+"/api/workers", map[string]any{
		"name": "apache-worker", "platform": "apache", "capabilities": []string{"kudu", "hdfs", "hive", "hbase"},
	}, &worker, nil)
	var enrollment shared.WorkerEnrollResponse
	requestJSON(t, &http.Client{}, http.MethodPost, base+"/api/worker/enroll", shared.WorkerEnrollRequest{
		EnrollmentToken: worker.EnrollmentToken, Name: worker.Name,
		Capabilities: []string{"kudu", "hdfs", "hive", "hbase"},
		WorkerInfo:   shared.WorkerInfo{Version: "test", Hostname: "w", OS: "linux", Arch: "amd64", Platform: "apache"},
	}, &enrollment, nil)
	headers := map[string]string{"X-Worker-Token": enrollment.WorkerToken}
	requestJSON(t, &http.Client{}, http.MethodPost, base+"/api/worker/heartbeat", shared.WorkerHeartbeatRequest{
		WorkerInfo: shared.WorkerInfo{Version: "test", Hostname: "w", OS: "linux", Arch: "amd64", Platform: "apache"},
	}, nil, headers)

	var apacheCluster, cdhCluster shared.Cluster
	requestJSON(t, admin, http.MethodPost, base+"/api/clusters", map[string]any{
		"name": "hdfs-apache", "type": "hdfs", "enabled": true,
		"config": map[string]any{"platform": "apache", "default_fs": "hdfs://nn:8020", "allowed_paths": []any{"/backup-test"}},
	}, &apacheCluster, nil)
	requestJSON(t, admin, http.MethodPost, base+"/api/clusters", map[string]any{
		"name": "hdfs-cdh6", "type": "hdfs", "enabled": true,
		"config": map[string]any{"platform": "cdh6", "default_fs": "hdfs://nn:8020"},
	}, &cdhCluster, nil)

	response, body := doJSON(t, admin, http.MethodPost, base+"/api/clusters/"+strconv.FormatInt(apacheCluster.ID, 10)+"/test", nil, nil)
	var tested shared.WorkerJob
	if response.StatusCode != http.StatusAccepted || json.Unmarshal(body, &tested) != nil || tested.Operation != "hdfs.cluster.test" {
		t.Fatalf("cluster test job = %d %+v: %s", response.StatusCode, tested, body)
	}
	response, body = doJSON(t, admin, http.MethodPost, base+"/api/clusters/"+strconv.FormatInt(cdhCluster.ID, 10)+"/test", nil, nil)
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("platform mismatch cluster test = %d, want 409: %s", response.StatusCode, body)
	}
	_, status, body := postJobOnWorker(t, admin, base, worker.ID, cdhCluster.ID, "hdfs.fs.mkdir", map[string]any{"path": "/a"})
	if status != http.StatusBadRequest || !strings.Contains(string(body), "platform") {
		t.Fatalf("platform mismatch job = %d: %s", status, body)
	}

	// 范围限制与确认校验
	_, status, body = postJobOnWorker(t, admin, base, worker.ID, apacheCluster.ID, "hdfs.fs.mkdir", map[string]any{"path": "/outside/a"})
	if status != http.StatusBadRequest || !strings.Contains(string(body), "scope") {
		t.Fatalf("out-of-scope path = %d: %s", status, body)
	}
	_, status, body = postJobOnWorker(t, admin, base, worker.ID, apacheCluster.ID, "hdfs.fs.delete", map[string]any{"path": "/backup-test/a", "confirm": "wrong"})
	if status != http.StatusBadRequest {
		t.Fatalf("bad confirm = %d: %s", status, body)
	}
	job, status, body := postJobOnWorker(t, admin, base, worker.ID, apacheCluster.ID, "hdfs.fs.delete", map[string]any{"path": "/backup-test/a", "recursive": true, "confirm": "/backup-test/a"})
	if status != http.StatusAccepted {
		t.Fatalf("valid hdfs delete = %d: %s", status, body)
	}
	_, status, body = postJobOnWorker(t, admin, base, worker.ID, apacheCluster.ID, "hdfs.fs.write", map[string]any{"path": "/backup-test/a/file.txt", "confirm": "/backup-test/a/file.txt"})
	if status != http.StatusConflict || !strings.Contains(string(body), "JOB_CONFLICT") {
		t.Fatalf("overlapping hdfs path lock = %d: %s", status, body)
	}
	if job.ID == "" {
		t.Fatal("missing job id")
	}
}

func postJobOnWorker(t *testing.T, client *http.Client, base string, workerID, clusterID int64, operation string, payload any) (shared.WorkerJob, int, []byte) {
	t.Helper()
	response, body := doJSON(t, client, http.MethodPost, base+"/api/workers/"+strconv.FormatInt(workerID, 10)+"/jobs", map[string]any{
		"cluster_id": clusterID, "operation": operation, "payload": payload,
	}, nil)
	var job shared.WorkerJob
	if response.StatusCode == http.StatusAccepted {
		if err := json.Unmarshal(body, &job); err != nil {
			t.Fatal(err)
		}
	}
	return job, response.StatusCode, body
}

func TestDatasourceResourceKeyOverlap(t *testing.T) {
	tests := []struct {
		left, right string
		overlap     bool
	}{
		{"hdfs:p:/backup/a", "hdfs:p:/backup/a/b", true},
		{"hdfs:p:/backup/a", "hdfs:p:/backup/a", true},
		{"hdfs:p:/backup/a", "hdfs:p:/backup/ab", false},
		{"hive:d:db", "hive:t:db.tbl", true},
		{"hive:d:db", "hive:t:db2.tbl", false},
		{"hive:t:db.tbl", "hive:t:db.tbl", true},
		{"hive:t:db.tbl", "hive:t:db.other", false},
		{"hbase:d:ns", "hbase:t:ns:tbl", true},
		{"hbase:d:ns", "hbase:t:other:tbl", false},
		{"hbase:t:ns:tbl", "hbase:t:ns:tbl", true},
		{"hbase:t:ns:tbl", "hbase:t:ns:other", false},
		{"hdfs:p:/a", "hive:t:db.tbl", false},
	}
	for _, test := range tests {
		if got := resourceKeysOverlap(test.left, test.right); got != test.overlap {
			t.Errorf("overlap(%q, %q) = %v, want %v", test.left, test.right, got, test.overlap)
		}
		if got := resourceKeysOverlap(test.right, test.left); got != test.overlap {
			t.Errorf("overlap(%q, %q) = %v, want %v", test.right, test.left, got, test.overlap)
		}
	}
}

func TestGenericTestScheduleHdfsLifecycle(t *testing.T) {
	server, base, admin := newOptimizationServer(t)
	var worker shared.Worker
	requestJSON(t, admin, http.MethodPost, base+"/api/workers", map[string]any{
		"name": "sched-worker", "platform": "apache", "capabilities": []string{"kudu", "hdfs", "hive", "hbase"},
	}, &worker, nil)
	var enrollment shared.WorkerEnrollResponse
	requestJSON(t, &http.Client{}, http.MethodPost, base+"/api/worker/enroll", shared.WorkerEnrollRequest{
		EnrollmentToken: worker.EnrollmentToken, Name: worker.Name,
		Capabilities: []string{"kudu", "hdfs", "hive", "hbase"},
		WorkerInfo:   shared.WorkerInfo{Version: "test", Hostname: "w", OS: "linux", Arch: "amd64", Platform: "apache"},
	}, &enrollment, nil)
	headers := map[string]string{"X-Worker-Token": enrollment.WorkerToken}
	requestJSON(t, &http.Client{}, http.MethodPost, base+"/api/worker/heartbeat", shared.WorkerHeartbeatRequest{
		WorkerInfo: shared.WorkerInfo{Version: "test", Hostname: "w", OS: "linux", Arch: "amd64", Platform: "apache"},
	}, nil, headers)

	var cluster shared.Cluster
	requestJSON(t, admin, http.MethodPost, base+"/api/clusters", map[string]any{
		"name": "hdfs-sched", "type": "hdfs", "enabled": true,
		"config": map[string]any{"platform": "apache", "default_fs": "hdfs://nn:8020", "allowed_paths": []any{"/backup-test"}},
	}, &cluster, nil)

	var schedule shared.TestSchedule
	requestJSON(t, admin, http.MethodPost, base+"/api/test-schedules", map[string]any{
		"cluster_id": cluster.ID, "name": "hdfs-backup-test", "interval_seconds": 60,
		"targets": []string{"/backup-test/data"},
		"actions": map[string]any{"create_files": true, "create_count": 2, "min_bytes": 16, "max_bytes": 64},
	}, &schedule, nil)
	if schedule.ID == "" || schedule.ClusterType != "hdfs" || len(schedule.Targets) != 1 {
		t.Fatalf("unexpected schedule: %+v", schedule)
	}

	response, body := doJSON(t, admin, http.MethodPost, base+"/api/test-schedules", map[string]any{
		"cluster_id": cluster.ID, "targets": []string{"/outside/data"},
		"actions": map[string]any{"create_files": true},
	}, nil)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("out-of-scope schedule target = %d: %s", response.StatusCode, body)
	}

	now := time.Now().UnixMilli()
	if _, err := server.db.Exec(`UPDATE test_schedules SET next_run_at_ms = ? WHERE id = ?`, now-1000, schedule.ID); err != nil {
		t.Fatal(err)
	}
	if err := server.runDueTestSchedules(now, ""); err != nil {
		t.Fatal(err)
	}
	var job shared.WorkerJob
	requestJSON(t, &http.Client{}, http.MethodGet, base+"/api/worker/jobs/next", nil, &job, headers)
	if job.Operation != "hdfs.test.run" {
		t.Fatalf("scheduled job operation = %q, want hdfs.test.run", job.Operation)
	}
	var workerEnvelope struct {
		Cluster shared.Cluster            `json:"cluster"`
		Request shared.HdfsTestRunRequest `json:"request"`
	}
	if err := json.Unmarshal(job.Payload, &workerEnvelope); err != nil {
		t.Fatal(err)
	}
	if len(workerEnvelope.Request.Targets) != 1 || workerEnvelope.Request.Targets[0] != "/backup-test/data" || !workerEnvelope.Request.Actions.CreateFiles {
		t.Fatalf("unexpected hdfs test payload: %+v", workerEnvelope.Request)
	}
	result, _ := json.Marshal(map[string]any{
		"message": "done",
		"results": []map[string]any{{"target": "/backup-test/data", "added": 2, "failed": 0}},
	})
	requestJSON(t, &http.Client{}, http.MethodPost, base+"/api/worker/jobs/"+job.ID+"/result", shared.CommandResult{
		Status: "success", Result: result, DispatchToken: job.DispatchToken,
	}, nil, headers)
	var runs []shared.TestScheduleRun
	requestJSON(t, admin, http.MethodGet, base+"/api/test-schedules/"+schedule.ID+"/runs", nil, &runs, nil)
	if len(runs) != 1 || runs[0].State != "SUCCESS" || len(runs[0].Results) != 1 || runs[0].Results[0].Target != "/backup-test/data" || runs[0].Results[0].Added != 2 {
		t.Fatalf("unexpected schedule runs: %+v", runs)
	}
	if count := countKuduTestRows(t, server, `SELECT COUNT(*) FROM audit_logs WHERE action = 'hdfs.test_schedule.complete'`); count != 1 {
		t.Fatalf("complete audit count = %d", count)
	}
}

func TestWorkerDownloadSelectsPlatformJar(t *testing.T) {
	server, base, admin := newOptimizationServer(t)
	jarDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(jarDir, "hadoop-worker-apache.jar"), []byte("apache-jar-content"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(jarDir, "hadoop-worker-cdh6.jar"), []byte("cdh6-jar-content"), 0o600); err != nil {
		t.Fatal(err)
	}
	server.cfg.WorkerJarDir = jarDir
	server.cfg.WorkerJarPath = filepath.Join(jarDir, "missing-legacy.jar")
	for _, tc := range []struct {
		name     string
		platform string
		want     string
	}{
		{"apache-download", "apache", "apache-jar-content"},
		{"cdh6-download", "cdh6", "cdh6-jar-content"},
	} {
		var worker shared.Worker
		requestJSON(t, admin, http.MethodPost, base+"/api/workers", map[string]any{
			"name": tc.name, "platform": tc.platform, "capabilities": []string{"kudu", "hdfs", "hive", "hbase"},
		}, &worker, nil)
		if worker.Platform != tc.platform || worker.EnrollmentToken == "" {
			t.Fatalf("unexpected worker: %+v", worker)
		}
		response, body := doJSON(t, &http.Client{}, http.MethodGet, base+"/api/worker/download?token="+url.QueryEscape(worker.EnrollmentToken), nil, nil)
		if response.StatusCode != http.StatusOK || string(body) != tc.want {
			t.Fatalf("%s download = %d %q, want %q", tc.platform, response.StatusCode, body, tc.want)
		}
	}
}

func TestWorkerInstallerSupportsPlatformAndAllCapabilities(t *testing.T) {
	script := string(installWorkerScript)
	for _, expected := range []string{
		"--platform", "--capabilities", "apache|cdh6|cdp7|fi6.5.1",
		"ORBIT_WORKER_PLATFORM", "ORBIT_WORKER_CAPABILITIES",
		"PLATFORM=\"apache\"", "CAPABILITIES=\"kudu,hdfs,hive,hbase\"",
		"unsupported worker platform",
	} {
		if !strings.Contains(script, expected) {
			t.Fatalf("worker installer missing %q", expected)
		}
	}
}
