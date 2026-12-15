package control

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"orbit-console/internal/shared"
)

func TestInstallWorkerScriptCreatesIsolatedSystemdService(t *testing.T) {
	script := string(installWorkerScript)
	for _, expected := range []string{
		"Java 17 or 21 is required",
		"Java 24+ is not supported by the Kudu client",
		"java_candidates=()",
		"/usr/lib/jvm/*/bin/java /usr/java/*/bin/java /opt/*/bin/java",
		"major > 21",
		"major == 17 || major == 21",
		"Using Java",
		"--confirm-changes",
		"target machine changes require explicit confirmation; re-run with --confirm-changes",
		`SERVICE_USER="orbit-worker"`,
		"orbit-console-worker@.service",
		"ORBIT_WORKER_STATE_FILE",
		"ORBIT_WORKER_VERSION",
		"--worker-version",
		"--jar-sha256",
		"--prebuilt-jar",
		"file_sha256",
		"jar_matches_expected",
		"Pre-staged Worker JAR verified",
		"downloaded Worker JAR checksum mismatch",
		"chmod 0600 \"$ENV_FILE\"",
		"User=$SERVICE_USER",
		"NoNewPrivileges=true",
		"ProtectSystem=strict",
		"rm -f \"$STATE_FILE\"",
		"systemctl restart \"$SERVICE\"",
	} {
		if !strings.Contains(script, expected) {
			t.Fatalf("worker installer missing %q", expected)
		}
	}
	for _, forbidden := range []string{"apt-get install", "yum install", "dnf install"} {
		if strings.Contains(script, forbidden) {
			t.Fatalf("worker installer must not automatically install packages: %q", forbidden)
		}
	}
	for _, forbidden := range []string{"Java 17 or newer is required", "if (( major > JAVA_MAJOR ))"} {
		if strings.Contains(script, forbidden) {
			t.Fatalf("worker installer still contains unsupported Java selection logic: %q", forbidden)
		}
	}
	// systemd does not strip quotes from WorkingDirectory, so a quoted value is
	// treated as a relative path and the service refuses to start.
	if strings.Contains(script, `WorkingDirectory="$(escape_unit "$INSTANCE_DIR")"`) {
		t.Fatal("WorkingDirectory must not be quoted: systemd treats the quotes as part of the path")
	}
	if !strings.Contains(script, `WorkingDirectory=$(escape_unit "$INSTANCE_DIR")`) {
		t.Fatal("worker installer missing unquoted WorkingDirectory")
	}
}

func TestWorkerDownloadRequiresUnusedEnrollmentToken(t *testing.T) {
	server, base, admin := newOptimizationServer(t)
	jar := filepath.Join(t.TempDir(), "hadoop-worker.jar")
	if err := os.WriteFile(jar, []byte("worker-jar-content"), 0o600); err != nil {
		t.Fatal(err)
	}
	server.cfg.WorkerJarPath = jar
	worker := createProvisionTestWorker(t, base, admin, "download-worker")

	response, body := doJSON(t, &http.Client{}, http.MethodGet, base+"/api/worker/download?token="+url.QueryEscape(worker.EnrollmentToken), nil, nil)
	if response.StatusCode != http.StatusOK || string(body) != "worker-jar-content" {
		t.Fatalf("download = %d %q", response.StatusCode, body)
	}
	if response.Header.Get("Content-Type") != "application/java-archive" || response.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected download headers: %+v", response.Header)
	}

	response, _ = doJSON(t, &http.Client{}, http.MethodGet, base+"/api/worker/download?token=invalid", nil, nil)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid token status = %d", response.StatusCode)
	}
	if _, err := server.db.Exec(`UPDATE workers SET enrollment_expires_at = ? WHERE id = ?`, time.Now().Add(-time.Hour), worker.ID); err != nil {
		t.Fatal(err)
	}
	response, _ = doJSON(t, &http.Client{}, http.MethodGet, base+"/api/worker/download?token="+url.QueryEscape(worker.EnrollmentToken), nil, nil)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expired token status = %d", response.StatusCode)
	}
	if _, err := server.db.Exec(`UPDATE workers SET enrollment_expires_at = ? WHERE id = ?`, time.Now().Add(time.Hour), worker.ID); err != nil {
		t.Fatal(err)
	}

	var enrollment shared.WorkerEnrollResponse
	requestJSON(t, &http.Client{}, http.MethodPost, base+"/api/worker/enroll", shared.WorkerEnrollRequest{
		EnrollmentToken: worker.EnrollmentToken,
		Name:            worker.Name,
		Capabilities:    []string{"kudu"},
		WorkerInfo:      shared.WorkerInfo{Version: "test", Hostname: "worker-host", OS: "linux", Arch: "amd64"},
	}, &enrollment, nil)
	response, _ = doJSON(t, &http.Client{}, http.MethodGet, base+"/api/worker/download?token="+url.QueryEscape(worker.EnrollmentToken), nil, nil)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("used token status = %d", response.StatusCode)
	}
}

func TestGenericSSHTestRequiresAdminAndReturnsFingerprint(t *testing.T) {
	sshServer := newCommandSSHServer(t)
	server, base, admin := newOptimizationServer(t)
	credential := createPermissionTestCredential(t, base, admin, sshServer.port, "")
	viewer := optimizationViewerClient(t, server)

	response, body := doJSON(t, viewer, http.MethodPost, base+"/api/ssh-test", map[string]any{
		"credential_id": credential.ID,
		"address":       "127.0.0.1",
	}, nil)
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer SSH test status = %d: %s", response.StatusCode, body)
	}

	var result struct {
		Fingerprint string `json:"fingerprint"`
		OS          string `json:"os"`
		Arch        string `json:"arch"`
	}
	requestJSON(t, admin, http.MethodPost, base+"/api/ssh-test", map[string]any{
		"credential_id": credential.ID,
		"address":       "127.0.0.1",
	}, &result, nil)
	if result.Fingerprint != sshServer.fingerprint || result.OS != "linux" || result.Arch != "x86_64" {
		t.Fatalf("unexpected SSH test result: %+v", result)
	}
	nextSSHCommand(t, sshServer)
}

func TestProvisionWorkerDeploysRegistersAndAuditsWithoutSecrets(t *testing.T) {
	sshServer := newCommandSSHServer(t)
	server, base, admin := newOptimizationServer(t)
	server.cfg.Version = "v0.3.2"
	credential := createPermissionTestCredential(t, base, admin, sshServer.port, "saved-sudo")
	worker := createProvisionTestWorker(t, base, admin, "auto-worker")
	jar := filepath.Join(t.TempDir(), "hadoop-worker.jar")
	if err := os.WriteFile(jar, []byte("worker-jar-content"), 0o600); err != nil {
		t.Fatal(err)
	}
	server.cfg.WorkerJarPath = jar

	onCommand := func(command string) error {
		match := regexp.MustCompile(`--token '([^']+)'`).FindStringSubmatch(command)
		if len(match) != 2 {
			return fmt.Errorf("provision command did not contain an enrollment token")
		}
		token := match[1]
		response, err := http.Get(base + "/api/worker/download?token=" + url.QueryEscape(token))
		if err != nil {
			return err
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil {
			return err
		}
		if response.StatusCode != http.StatusOK || !bytes.Equal(body, []byte("worker-jar-content")) {
			return fmt.Errorf("worker JAR download failed: %d", response.StatusCode)
		}
		payload, err := json.Marshal(shared.WorkerEnrollRequest{
			EnrollmentToken: token,
			Name:            worker.Name,
			Capabilities:    []string{"kudu", "hdfs", "hive", "hbase"},
			WorkerInfo:      shared.WorkerInfo{Version: "test", Hostname: "worker-host", OS: "linux", Arch: "amd64"},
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

	var inspection struct {
		Fingerprint string `json:"fingerprint"`
	}
	requestJSON(t, admin, http.MethodPost, base+"/api/ssh-test", map[string]any{
		"credential_id": credential.ID,
		"address":       "127.0.0.1",
	}, &inspection, nil)
	nextSSHCommand(t, sshServer)
	sshServer.onCommand = onCommand

	response, body := doJSON(t, admin, http.MethodPost, fmt.Sprintf("%s/api/workers/%d/provision", base, worker.ID), map[string]any{
		"credential_id":     credential.ID,
		"address":           "127.0.0.1",
		"fingerprint":       inspection.Fingerprint,
		"install_root":      "/opt/orbit workers",
		"changes_confirmed": true,
	}, nil)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("provision status = %d: %s", response.StatusCode, body)
	}
	command := nextSSHCommand(t, sshServer)
	for _, expected := range []string{
		"/install-worker.sh",
		`bash "$tmp" --confirm-changes --server`,
		"--token 'orbit_enroll_",
		"--name 'auto-worker'",
		fmt.Sprintf("--worker-id %d", worker.ID),
		"--install-root '/opt/orbit workers'",
		"--worker-version 'v0.3.2'",
	} {
		if !strings.Contains(command, expected) {
			t.Fatalf("provision command missing %q: %s", expected, command)
		}
	}
	if regexp.MustCompile(`--worker-version '\d{8}\.\d{4}-[0-9a-f]{8}'`).MatchString(command) {
		t.Fatalf("worker command still uses timestamp version: %s", command)
	}
	if !regexp.MustCompile(`--jar-sha256 '[0-9a-f]{64}'`).MatchString(command) {
		t.Fatalf("worker command missing JAR checksum: %s", command)
	}
	for _, forbidden := range []string{"saved-password", "saved-sudo"} {
		if strings.Contains(command, forbidden) {
			t.Fatalf("provision command exposed %q", forbidden)
		}
	}
	var provisioned shared.Worker
	var result struct {
		OK     bool          `json:"ok"`
		Output string        `json:"output"`
		Worker shared.Worker `json:"worker"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	provisioned = result.Worker
	if !result.OK || !provisioned.Enrolled || provisioned.Status != "online" {
		t.Fatalf("unexpected provision result: %s", body)
	}
	if provisioned.InstallState != "installed" || provisioned.InstallProgress != 100 || !strings.Contains(provisioned.InstallMessage, "部署完成") {
		t.Fatalf("unexpected provision progress: state=%q progress=%d message=%q", provisioned.InstallState, provisioned.InstallProgress, provisioned.InstallMessage)
	}
	if len(provisioned.Capabilities) != 4 || !workerHasCapability(provisioned, "hdfs") || !workerHasCapability(provisioned, "hbase") {
		t.Fatalf("provision must synchronize all worker capabilities: %+v", provisioned.Capabilities)
	}
	var usedAt time.Time
	if err := server.db.QueryRow(`SELECT enrollment_used_at FROM workers WHERE id = ?`, worker.ID).Scan(&usedAt); err != nil || usedAt.IsZero() {
		t.Fatalf("enrollment token was not consumed: %v", err)
	}
	var auditDetail string
	if err := server.db.QueryRow(`SELECT detail FROM audit_logs WHERE action = 'worker.provision'`).Scan(&auditDetail); err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"saved-password", "saved-sudo", "orbit_enroll_", "orbit_worker_"} {
		if strings.Contains(auditDetail, forbidden) {
			t.Fatalf("provision audit exposed %q: %s", forbidden, auditDetail)
		}
	}
	if !strings.Contains(auditDetail, `"changes_confirmed":"true"`) {
		t.Fatalf("provision audit missing change confirmation: %s", auditDetail)
	}
}

func TestProvisionWorkerEnforcesFingerprintAdminAndArtifact(t *testing.T) {
	server, base, admin := newOptimizationServer(t)
	worker := createProvisionTestWorker(t, base, admin, "guarded-worker")
	viewer := optimizationViewerClient(t, server)

	response, body := doJSON(t, viewer, http.MethodPost, fmt.Sprintf("%s/api/workers/%d/provision", base, worker.ID), map[string]any{
		"address": "127.0.0.1", "username": "root", "password": "secret", "fingerprint": "SHA256:test",
	}, nil)
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer provision status = %d: %s", response.StatusCode, body)
	}

	response, body = doJSON(t, admin, http.MethodPost, fmt.Sprintf("%s/api/workers/%d/provision", base, worker.ID), map[string]any{
		"address": "127.0.0.1", "username": "root", "password": "secret",
	}, nil)
	if response.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("missing artifact status = %d, want 503: %s", response.StatusCode, body)
	}
	server.cfg.WorkerJarPath = filepath.Join(t.TempDir(), "hadoop-worker.jar")
	if err := os.WriteFile(server.cfg.WorkerJarPath, []byte("jar"), 0o600); err != nil {
		t.Fatal(err)
	}
	var tokenHashBefore string
	if err := server.db.QueryRow(`SELECT enrollment_token_hash FROM workers WHERE id = ?`, worker.ID).Scan(&tokenHashBefore); err != nil {
		t.Fatal(err)
	}
	response, body = doJSON(t, admin, http.MethodPost, fmt.Sprintf("%s/api/workers/%d/provision", base, worker.ID), map[string]any{
		"address": "127.0.0.1", "username": "root", "password": "secret",
	}, nil)
	if response.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), "fingerprint") {
		t.Fatalf("missing fingerprint status = %d: %s", response.StatusCode, body)
	}
	response, body = doJSON(t, admin, http.MethodPost, fmt.Sprintf("%s/api/workers/%d/provision", base, worker.ID), map[string]any{
		"address": "127.0.0.1", "username": "root", "password": "secret", "fingerprint": "SHA256:test",
	}, nil)
	if response.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), "explicit confirmation") {
		t.Fatalf("missing change confirmation status = %d: %s", response.StatusCode, body)
	}
	var tokenHashAfter string
	if err := server.db.QueryRow(`SELECT enrollment_token_hash FROM workers WHERE id = ?`, worker.ID).Scan(&tokenHashAfter); err != nil {
		t.Fatal(err)
	}
	if tokenHashAfter != tokenHashBefore {
		t.Fatal("rejected provision rotated the enrollment token")
	}
}

func TestProvisionWorkerRedactsSecretsFromInstallationFailure(t *testing.T) {
	sshServer := newCommandSSHServer(t)
	server, base, admin := newOptimizationServer(t)
	credential := createPermissionTestCredential(t, base, admin, sshServer.port, "saved-sudo")
	worker := createProvisionTestWorker(t, base, admin, "redacted-worker")
	jar := filepath.Join(t.TempDir(), "hadoop-worker.jar")
	if err := os.WriteFile(jar, []byte("jar"), 0o600); err != nil {
		t.Fatal(err)
	}
	server.cfg.WorkerJarPath = jar
	sshServer.onCommand = func(command string) error {
		match := regexp.MustCompile(`--token '([^']+)'`).FindStringSubmatch(command)
		if len(match) != 2 {
			return fmt.Errorf("provision command did not contain an enrollment token")
		}
		return fmt.Errorf("remote failure echoed %s and saved-sudo", match[1])
	}

	response, body := doJSON(t, admin, http.MethodPost, fmt.Sprintf("%s/api/workers/%d/provision", base, worker.ID), map[string]any{
		"credential_id":     credential.ID,
		"address":           "127.0.0.1",
		"fingerprint":       sshServer.fingerprint,
		"changes_confirmed": true,
	}, nil)
	if response.StatusCode != http.StatusBadGateway {
		t.Fatalf("provision status = %d: %s", response.StatusCode, body)
	}
	if !strings.Contains(string(body), "[redacted]") {
		t.Fatalf("failure output was not redacted: %s", body)
	}
	for _, forbidden := range []string{"orbit_enroll_", "saved-password", "saved-sudo"} {
		if strings.Contains(string(body), forbidden) {
			t.Fatalf("provision failure exposed %q: %s", forbidden, body)
		}
	}
}

func createProvisionTestWorker(t *testing.T, base string, admin *http.Client, name string) shared.Worker {
	t.Helper()
	var worker shared.Worker
	requestJSON(t, admin, http.MethodPost, base+"/api/workers", map[string]any{
		"name": name, "capabilities": []string{"kudu"},
	}, &worker, nil)
	return worker
}

func TestProvisionHostWorkerUsesSavedSSHInfoAndLinksWorker(t *testing.T) {
	sshServer := newCommandSSHServer(t)
	server, base, admin := newOptimizationServer(t)
	server.cfg.Version = "v0.3.2"
	host := createPermissionTestHost(t, base, admin)
	credential := createPermissionTestCredential(t, base, admin, sshServer.port, "saved-sudo")
	jar := filepath.Join(t.TempDir(), "hadoop-worker.jar")
	if err := os.WriteFile(jar, []byte("worker-jar-content"), 0o600); err != nil {
		t.Fatal(err)
	}
	server.cfg.WorkerJarPath = jar
	if _, err := server.db.Exec(`UPDATE hosts SET provision_credential_id = ?, provision_address = ?, provision_port = ?, provision_fingerprint = ?, provision_install_root = ? WHERE id = ?`,
		credential.ID, "127.0.0.1", sshServer.port, sshServer.fingerprint, "/usr/local", host.ID); err != nil {
		t.Fatal(err)
	}

	sshServer.onCommand = func(command string) error {
		match := regexp.MustCompile(`--token '([^']+)'`).FindStringSubmatch(command)
		if len(match) != 2 {
			return fmt.Errorf("host worker command did not contain an enrollment token")
		}
		response, err := http.Get(base + "/api/worker/download?token=" + url.QueryEscape(match[1]))
		if err != nil {
			return err
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return fmt.Errorf("worker JAR download failed: %d", response.StatusCode)
		}
		payload, err := json.Marshal(shared.WorkerEnrollRequest{
			EnrollmentToken: match[1],
			Name:            host.Name,
			Capabilities:    []string{"kudu"},
			WorkerInfo:      shared.WorkerInfo{Version: "test", Hostname: "permission-host", OS: "linux", Arch: "amd64"},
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
		OK     bool          `json:"ok"`
		Worker shared.Worker `json:"worker"`
	}
	response, body := doJSON(t, admin, http.MethodPost, fmt.Sprintf("%s/api/hosts/%d/worker", base, host.ID), nil, nil)
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("host worker provision status = %d: %s", response.StatusCode, body)
	}
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	if !result.OK || result.Worker.HostID != host.ID || result.Worker.InstallState != "installing" {
		t.Fatalf("unexpected host worker result: %s", body)
	}
	if result.Worker.Name != host.Name {
		t.Fatalf("worker name = %q, want %q", result.Worker.Name, host.Name)
	}
	command := nextSSHCommand(t, sshServer)
	for _, expected := range []string{
		"/install-worker.sh",
		`bash "$tmp" --confirm-changes --server`,
		fmt.Sprintf("--worker-id %d", result.Worker.ID),
		`--name 'permission-host'`,
		"--install-root '/opt/orbit-console'",
		"--worker-version 'v0.3.2'",
	} {
		if !strings.Contains(command, expected) {
			t.Fatalf("host worker command missing %q: %s", expected, command)
		}
	}
	if !regexp.MustCompile(`--jar-sha256 '[0-9a-f]{64}'`).MatchString(command) {
		t.Fatalf("host worker command missing JAR checksum: %s", command)
	}
	for _, forbidden := range []string{"saved-password", "saved-sudo"} {
		if strings.Contains(command, forbidden) {
			t.Fatalf("host worker provision exposed %q", forbidden)
		}
	}
	installed := waitHostWorkerInstallState(t, server, result.Worker.ID, "installed")
	if !installed.Enrolled || installed.Status != "online" || installed.InstallError != "" || installed.InstallProgress != 100 || !strings.Contains(installed.InstallMessage, "部署完成") {
		t.Fatalf("unexpected installed worker: %+v", installed)
	}
	var auditDetail string
	if err := server.db.QueryRow(`SELECT detail FROM audit_logs WHERE action = 'worker.provision_from_host'`).Scan(&auditDetail); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(auditDetail, fmt.Sprintf(`"host_id":"%d"`, host.ID)) {
		t.Fatalf("host worker audit missing host link: %s", auditDetail)
	}
	for _, forbidden := range []string{"saved-password", "saved-sudo", "orbit_enroll_"} {
		if strings.Contains(auditDetail, forbidden) {
			t.Fatalf("host worker audit exposed %q: %s", forbidden, auditDetail)
		}
	}

	response, body = doJSON(t, admin, http.MethodPost, fmt.Sprintf("%s/api/hosts/%d/worker", base, host.ID), nil, nil)
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("host worker redeploy status = %d: %s", response.StatusCode, body)
	}
	var redeployed struct {
		Worker shared.Worker `json:"worker"`
	}
	if err := json.Unmarshal(body, &redeployed); err != nil {
		t.Fatal(err)
	}
	if redeployed.Worker.ID != result.Worker.ID {
		t.Fatalf("redeploy created a new worker %d, want %d", redeployed.Worker.ID, result.Worker.ID)
	}
	waitHostWorkerInstallState(t, server, result.Worker.ID, "installed")
	var workerCount int
	if err := server.db.QueryRow(`SELECT COUNT(*) FROM workers WHERE host_id = ?`, host.ID).Scan(&workerCount); err != nil {
		t.Fatal(err)
	}
	if workerCount != 1 {
		t.Fatalf("worker rows for host = %d, want 1", workerCount)
	}
}

func waitHostWorkerInstallState(t *testing.T, server *Server, workerID int64, state string) shared.Worker {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	var worker shared.Worker
	var err error
	for time.Now().Before(deadline) {
		worker, err = server.workerByID(workerID)
		if err == nil && worker.InstallState == state {
			return worker
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("worker %d install state = %q (err %v), want %q", workerID, worker.InstallState, err, state)
	return worker
}

func TestProvisionHostWorkerRequiresSavedSSHInfoAndLinuxHost(t *testing.T) {
	server, base, admin := newOptimizationServer(t)
	host := createPermissionTestHost(t, base, admin)
	jar := filepath.Join(t.TempDir(), "hadoop-worker.jar")
	if err := os.WriteFile(jar, []byte("jar"), 0o600); err != nil {
		t.Fatal(err)
	}
	server.cfg.WorkerJarPath = jar

	response, body := doJSON(t, admin, http.MethodPost, fmt.Sprintf("%s/api/hosts/%d/worker", base, host.ID), nil, nil)
	if response.StatusCode != http.StatusConflict || !strings.Contains(string(body), "saved SSH install info") {
		t.Fatalf("missing provision info status = %d: %s", response.StatusCode, body)
	}

	if _, err := server.db.Exec(`UPDATE hosts SET os = 'windows', provision_credential_id = 1, provision_address = '127.0.0.1', provision_port = 22, provision_fingerprint = 'SHA256:test' WHERE id = ?`, host.ID); err != nil {
		t.Fatal(err)
	}
	response, body = doJSON(t, admin, http.MethodPost, fmt.Sprintf("%s/api/hosts/%d/worker", base, host.ID), nil, nil)
	if response.StatusCode != http.StatusBadRequest || !strings.Contains(string(body), "Linux") {
		t.Fatalf("windows host worker status = %d: %s", response.StatusCode, body)
	}
}
