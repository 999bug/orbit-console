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
		"Java 17 or newer is required",
		"java_candidates=()",
		"/usr/lib/jvm/*/bin/java /usr/java/*/bin/java /opt/*/bin/java",
		"if (( major > JAVA_MAJOR ))",
		"Using Java",
		"--confirm-changes",
		"target machine changes require explicit confirmation; re-run with --confirm-changes",
		`SERVICE_USER="orbit-worker"`,
		"orbit-console-worker@.service",
		"ORBIT_WORKER_STATE_FILE",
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
			Capabilities:    []string{"kudu"},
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
	} {
		if !strings.Contains(command, expected) {
			t.Fatalf("provision command missing %q: %s", expected, command)
		}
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
