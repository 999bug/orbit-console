package control

import (
	"context"
	"database/sql"
	"encoding/base64"
	"fmt"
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
	args := fmt.Sprintf(`bash "$tmp" --confirm-changes --server %s --token %s --name %s --worker-id %d --install-root %s`,
		shellQuote(server), shellQuote(token), shellQuote(worker.Name), workerID, shellQuote(installRoot))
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
