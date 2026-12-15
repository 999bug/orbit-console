package control

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"orbit-console/internal/shared"
)

func normalizeWorkerPlatform(raw string) (string, error) {
	platform := strings.ToLower(strings.TrimSpace(raw))
	if platform == "" {
		return "apache", nil
	}
	if !clusterPlatforms[platform] {
		return "", fmt.Errorf("unsupported worker platform: %s", platform)
	}
	return platform, nil
}

func (s *Server) workerJarForPlatform(platform string) string {
	platform = strings.ToLower(strings.TrimSpace(platform))
	if platform != "" {
		dir := s.cfg.WorkerJarDir
		if dir == "" {
			dir = filepath.Dir(s.cfg.WorkerJarPath)
		}
		candidate := filepath.Join(dir, "hadoop-worker-"+platform+".jar")
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			return candidate
		}
	}
	return s.cfg.WorkerJarPath
}

func workerJarAvailable(path string) bool {
	artifact, err := os.Stat(path)
	return err == nil && artifact.Mode().IsRegular() && artifact.Size() > 0
}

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
	if !workerHasCapability(worker, "kudu") && !workerHasCapability(worker, "hdfs") && !workerHasCapability(worker, "hive") && !workerHasCapability(worker, "hbase") {
		writeError(w, http.StatusBadRequest, "the Java Worker requires at least one data source capability")
		return
	}
	var request sshRequest
	if err := readJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	platform, err := normalizeWorkerPlatform(request.Platform)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if worker.Platform != "" && worker.Platform != platform && request.Platform == "" {
		platform = worker.Platform
	}
	jarPath, err := s.ensureWorkerJar(r.Context(), platform)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "Worker JAR is unavailable: "+err.Error())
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
	// 安装脚本固定写入四项能力；部署前同步记录，避免注册时因能力未授权被拒绝。
	if _, err := s.db.Exec(`UPDATE workers SET platform = ?, capabilities = ?, updated_at = ? WHERE id = ?`,
		platform, `["kudu","hdfs","hive","hbase"]`, time.Now().UTC(), workerID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update worker platform")
		return
	}
	server := strings.TrimRight(s.cfg.PublicURL, "/")
	args := fmt.Sprintf(`bash "$tmp" --confirm-changes --server %s --token %s --name %s --worker-id %d --install-root %s --platform %s%s`,
		shellQuote(server), shellQuote(token), shellQuote(worker.Name), workerID, shellQuote(installRoot), shellQuote(platform), workerVersionArg(jarPath))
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
	s.audit(user, r, "worker.provision", "worker", fmt.Sprint(workerID), map[string]string{"name": worker.Name, "address": request.Address, "platform": platform, "changes_confirmed": "true"})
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
	platform, err := normalizeWorkerPlatform("")
	if r.Body != nil {
		var request struct {
			Platform string `json:"platform"`
		}
		if err := readJSON(r, &request); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid request")
			return
		}
		platform, err = normalizeWorkerPlatform(request.Platform)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if !s.workerJarSourceAvailable(platform) {
		writeError(w, http.StatusServiceUnavailable, "Worker JAR is unavailable; configure -worker-jar-dir or -worker-jar-base-url")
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

	worker, err := s.ensureHostWorker(hostID, host.Name, platform)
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
	s.audit(user, r, "worker.provision_from_host", "worker", fmt.Sprint(worker.ID), map[string]string{"name": worker.Name, "host_id": fmt.Sprint(hostID), "address": address, "platform": platform})
	go s.installHostWorker(worker.ID, worker.Name, request, token, "/opt/orbit-console", platform)
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "worker": worker})
}

func (s *Server) installHostWorker(workerID int64, workerName string, request sshRequest, token, installRoot, platform string) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	redact := func(message string) string {
		return redactWorkerProvisionOutput(message, token, request.Password, request.PrivateKey,
			request.PrivateKeyPassphrase, request.SudoPassword, base64.StdEncoding.EncodeToString([]byte(request.SudoPassword)))
	}

	var err error
	jarPath, ensureErr := s.ensureWorkerJar(ctx, platform)
	if ensureErr != nil {
		err = fmt.Errorf("Worker JAR is unavailable: %s", ensureErr.Error())
	} else {
		client, _, dialErr := dialSSH(request, request.Fingerprint)
		if dialErr != nil {
			err = dialErr
		} else {
			defer client.Close()
			server := strings.TrimRight(s.cfg.PublicURL, "/")
			args := fmt.Sprintf(`bash "$tmp" --confirm-changes --server %s --token %s --name %s --worker-id %d --install-root %s --platform %s%s`,
				shellQuote(server), shellQuote(token), shellQuote(workerName), workerID, shellQuote(installRoot), shellQuote(platform), workerVersionArg(jarPath))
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
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return ""
	}
	return " --worker-version " + shellQuote(fmt.Sprintf("%s-%s", info.ModTime().Format("20060102.1504"), hex.EncodeToString(hash.Sum(nil)[:4])))
}

func (s *Server) ensureHostWorker(hostID int64, hostName, platform string) (shared.Worker, error) {
	allCapabilities := []string{"kudu", "hdfs", "hive", "hbase"}
	capabilitiesJSON, err := json.Marshal(allCapabilities)
	if err != nil {
		return shared.Worker{}, err
	}
	if worker, err := s.workerByHostID(hostID); err == nil {
		if _, err := s.db.Exec(`UPDATE workers SET platform = ?, capabilities = ?, updated_at = ? WHERE id = ?`, platform, string(capabilitiesJSON), time.Now().UTC(), worker.ID); err != nil {
			return shared.Worker{}, err
		}
		return s.workerByID(worker.ID)
	} else if err != sql.ErrNoRows {
		return shared.Worker{}, err
	}
	name := strings.TrimSpace(hostName)
	if !validWorkerName(name) {
		name = fmt.Sprintf("worker-%d", hostID)
	}
	now := time.Now().UTC()
	for attempt := 0; attempt < 2; attempt++ {
		candidate := name
		if attempt == 1 {
			candidate = fmt.Sprintf("%s-%d", name, hostID)
		}
		result, err := s.db.Exec(`INSERT INTO workers(name, platform, capabilities, host_id, created_at, updated_at) VALUES(?, ?, ?, ?, ?, ?)`,
			candidate, platform, string(capabilitiesJSON), hostID, now, now)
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
	var platform string
	if err := s.db.QueryRow(`SELECT platform, enrollment_expires_at, enrollment_used_at FROM workers WHERE enrollment_token_hash = ?`, hashToken(token)).Scan(&platform, &expires, &used); err != nil || !expires.Valid || used.Valid || !time.Now().UTC().Before(expires.Time) {
		writeError(w, http.StatusUnauthorized, "invalid or expired enrollment token")
		return
	}
	effectivePlatform, err := normalizeWorkerPlatform(platform)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "Worker JAR is unavailable: "+err.Error())
		return
	}
	jarPath, err := s.ensureWorkerJar(r.Context(), effectivePlatform)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "Worker JAR is unavailable: "+err.Error())
		return
	}
	file, err := os.Open(jarPath)
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "Worker JAR is unavailable: "+err.Error())
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		writeError(w, http.StatusServiceUnavailable, "Worker JAR is unavailable")
		return
	}
	filename := filepath.Base(jarPath)
	w.Header().Set("Content-Type", "application/java-archive")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, filename, info.ModTime(), file)
}
