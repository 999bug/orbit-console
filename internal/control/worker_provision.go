package control

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"orbit-console/internal/shared"
)

func (s *Server) handleProvisionWorker(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	workerID := pathID(r, "id")
	worker, err := s.workerByID(workerID)
	if err != nil {
		writeError(w, http.StatusNotFound, "worker not found")
		return
	}
	if !validWorkerName(worker.Name) {
		writeError(w, http.StatusBadRequest, "worker name contains unsupported characters")
		return
	}
	if !workerHasCapability(worker, "kudu") {
		writeError(w, http.StatusBadRequest, "the Java Worker requires the kudu capability")
		return
	}
	artifact, err := os.Stat(s.cfg.WorkerJarPath)
	if err != nil || !artifact.Mode().IsRegular() || artifact.Size() == 0 {
		writeError(w, http.StatusServiceUnavailable, "Worker JAR is unavailable; run make build-worker and configure -worker-jar")
		return
	}
	var request sshRequest
	if err := readJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if err := s.applySSHCredential(&request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if request.Fingerprint == "" {
		writeError(w, http.StatusBadRequest, "fingerprint confirmation is required")
		return
	}
	if !request.ChangesConfirmed {
		writeError(w, http.StatusBadRequest, "target machine changes require explicit confirmation")
		return
	}
	installRoot := request.InstallRoot
	if installRoot == "" {
		installRoot = "/opt/orbit-console"
	}
	if !strings.HasPrefix(installRoot, "/") || strings.ContainsAny(installRoot, "\r\n") {
		writeError(w, http.StatusBadRequest, "install root must be an absolute Linux path without newlines")
		return
	}
	client, _, err := dialSSH(request, request.Fingerprint)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	defer client.Close()

	token, err := s.rotateWorkerEnrollmentToken(workerID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create enrollment token")
		return
	}
	server := strings.TrimRight(s.cfg.PublicURL, "/")
	args := fmt.Sprintf(`bash "$tmp" --confirm-changes --server %s --token %s --name %s --worker-id %d --install-root %s%s`,
		shellQuote(server), shellQuote(token), shellQuote(worker.Name), workerID, shellQuote(installRoot), workerVersionArg(s.cfg.WorkerJarPath))
	output, runErr := runRemoteAgentScript(r.Context(), client, server+"/install-worker.sh", args, request.SudoPassword, 5*time.Minute)
	safeOutput := redactWorkerProvisionOutput(string(output), token, request.Password, request.PrivateKey,
		request.PrivateKeyPassphrase, request.SudoPassword, base64.StdEncoding.EncodeToString([]byte(request.SudoPassword)))
	if runErr != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("worker installation failed: %s", strings.TrimSpace(safeOutput)))
		return
	}
	worker, err = s.waitForWorkerEnrollment(r.Context(), workerID, 60*time.Second)
	if err != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("worker service started but did not register: %v; output: %s", err, strings.TrimSpace(safeOutput)))
		return
	}
	s.audit(user, r, "worker.provision", "worker", fmt.Sprint(workerID), map[string]string{"name": worker.Name, "address": request.Address, "changes_confirmed": "true"})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "output": safeOutput, "worker": worker})
}

func (s *Server) handleProvisionHostWorker(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	hostID := pathID(r, "id")
	host, err := s.hostByID(hostID)
	if err != nil {
		writeError(w, http.StatusNotFound, "host not found")
		return
	}
	artifact, err := os.Stat(s.cfg.WorkerJarPath)
	if err != nil || !artifact.Mode().IsRegular() || artifact.Size() == 0 {
		writeError(w, http.StatusServiceUnavailable, "Worker JAR is unavailable; run make build-worker and configure -worker-jar")
		return
	}
	roots, err := normalizeRoots(host.AllowedRoots)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "host has invalid allowed roots")
		return
	}
	if host.OS == "windows" {
		writeError(w, http.StatusBadRequest, "Kudu Worker only supports Linux hosts")
		return
	}
	if err := ensureLinuxRoots(roots); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var credentialID int64
	var port int
	var address, fingerprint string
	err = s.db.QueryRow(`SELECT provision_credential_id, provision_address, provision_port, provision_fingerprint FROM hosts WHERE id = ?`, hostID).
		Scan(&credentialID, &address, &port, &fingerprint)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load provision info")
		return
	}
	if credentialID <= 0 || address == "" || fingerprint == "" {
		writeError(w, http.StatusConflict, "host has no saved SSH install info; install the agent over SSH from the enrollment drawer first")
		return
	}
	request := sshRequest{CredentialID: credentialID, Address: address, Port: port, Fingerprint: fingerprint}
	if err := s.applySSHCredential(&request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	worker, err := s.ensureHostWorker(hostID, host.Name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to prepare worker record")
		return
	}
	if worker.InstallState == "installing" {
		writeError(w, http.StatusConflict, "a worker installation is already running for this host")
		return
	}
	token, err := s.rotateWorkerEnrollmentToken(worker.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create enrollment token")
		return
	}
	s.setWorkerInstallState(worker.ID, "installing", "")
	worker.InstallState = "installing"
	worker.InstallError = ""
	s.audit(user, r, "worker.provision_from_host", "worker", fmt.Sprint(worker.ID), map[string]string{"name": worker.Name, "host_id": fmt.Sprint(hostID), "address": address})
	go s.installHostWorker(worker.ID, worker.Name, request, token, "/opt/orbit-console")
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "worker": worker})
}

func (s *Server) installHostWorker(workerID int64, workerName string, request sshRequest, token, installRoot string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	redact := func(message string) string {
		return redactWorkerProvisionOutput(message, token, request.Password, request.PrivateKey,
			request.PrivateKeyPassphrase, request.SudoPassword, base64.StdEncoding.EncodeToString([]byte(request.SudoPassword)))
	}

	client, _, err := dialSSH(request, request.Fingerprint)
	if err == nil {
		defer client.Close()
		server := strings.TrimRight(s.cfg.PublicURL, "/")
		args := fmt.Sprintf(`bash "$tmp" --confirm-changes --server %s --token %s --name %s --worker-id %d --install-root %s%s`,
			shellQuote(server), shellQuote(token), shellQuote(workerName), workerID, shellQuote(installRoot), workerVersionArg(s.cfg.WorkerJarPath))
		output, runErr := runRemoteAgentScript(ctx, client, server+"/install-worker.sh", args, request.SudoPassword, 5*time.Minute)
		if runErr != nil {
			err = fmt.Errorf("%s", strings.TrimSpace(redact(string(output))))
			if err.Error() == "" {
				err = runErr
			}
		} else if _, enrollErr := s.waitForWorkerEnrollment(ctx, workerID, 60*time.Second); enrollErr != nil {
			err = fmt.Errorf("worker service started but did not register: %v", enrollErr)
		}
	}
	if err != nil {
		log.Printf("background worker install for worker %d failed: %v", workerID, err)
		s.setWorkerInstallState(workerID, "failed", truncate(redact(err.Error()), 1000))
		return
	}
	s.setWorkerInstallState(workerID, "installed", "")
}

func (s *Server) setWorkerInstallState(workerID int64, state, message string) {
	if _, err := s.db.Exec(`UPDATE workers SET install_state = ?, install_error = ?, updated_at = ? WHERE id = ?`,
		state, message, time.Now().UTC(), workerID); err != nil {
		log.Printf("update worker %d install state: %v", workerID, err)
	}
}

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit]
}

// workerVersionArg stamps the deployed JAR so the worker can report which artifact it runs.
func workerVersionArg(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return " --worker-version " + shellQuote(fmt.Sprintf("%s-%s", info.ModTime().Format("20060102.1504"), hex.EncodeToString(sum[:4])))
}

func (s *Server) ensureHostWorker(hostID int64, hostName string) (shared.Worker, error) {
	if worker, err := s.workerByHostID(hostID); err == nil {
		return worker, nil
	} else if err != sql.ErrNoRows {
		return shared.Worker{}, err
	}
	name := strings.TrimSpace(hostName)
	if !validWorkerName(name) {
		name = fmt.Sprintf("kudu-worker-%d", hostID)
	}
	capabilitiesJSON, err := json.Marshal([]string{"kudu"})
	if err != nil {
		return shared.Worker{}, err
	}
	now := time.Now().UTC()
	for attempt := 0; attempt < 2; attempt++ {
		candidate := name
		if attempt == 1 {
			candidate = fmt.Sprintf("%s-%d", name, hostID)
		}
		result, err := s.db.Exec(`INSERT INTO workers(name, capabilities, host_id, created_at, updated_at) VALUES(?, ?, ?, ?, ?)`,
			candidate, string(capabilitiesJSON), hostID, now, now)
		if err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "unique") {
				continue
			}
			return shared.Worker{}, err
		}
		id, err := result.LastInsertId()
		if err != nil {
			return shared.Worker{}, err
		}
		return s.workerByID(id)
	}
	return shared.Worker{}, fmt.Errorf("worker name %q already exists", name)
}

func redactWorkerProvisionOutput(output string, secrets ...string) string {
	for _, secret := range secrets {
		if secret != "" {
			output = strings.ReplaceAll(output, secret, "[redacted]")
		}
	}
	return output
}

func (s *Server) waitForWorkerEnrollment(parent context.Context, workerID int64, timeout time.Duration) (shared.Worker, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		worker, err := s.workerByID(workerID)
		if err == nil && worker.Enrolled && time.Since(worker.LastSeenAt) <= 45*time.Second {
			return worker, nil
		}
		select {
		case <-ctx.Done():
			return shared.Worker{}, ctx.Err()
		case <-ticker.C:
		}
	}
}

func (s *Server) handleWorkerDownload(w http.ResponseWriter, r *http.Request) {
	token := r.URL.Query().Get("token")
	if token == "" {
		writeError(w, http.StatusUnauthorized, "valid enrollment token is required")
		return
	}
	var expires sql.NullTime
	var used sql.NullTime
	if err := s.db.QueryRow(`SELECT enrollment_expires_at, enrollment_used_at FROM workers WHERE enrollment_token_hash = ?`, hashToken(token)).Scan(&expires, &used); err != nil || !expires.Valid || used.Valid || !time.Now().UTC().Before(expires.Time) {
		writeError(w, http.StatusUnauthorized, "invalid or expired enrollment token")
		return
	}
	file, err := os.Open(s.cfg.WorkerJarPath)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "Worker JAR is unavailable; run make build-worker and configure -worker-jar")
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		writeError(w, http.StatusServiceUnavailable, "Worker JAR is unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/java-archive")
	w.Header().Set("Content-Disposition", `attachment; filename="hadoop-worker.jar"`)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "hadoop-worker.jar", info.ModTime(), file)
}
