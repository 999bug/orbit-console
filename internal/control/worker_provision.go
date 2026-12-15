package control

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"orbit-console/internal/shared"
)

const (
	workerInstallScriptTimeout = 20 * time.Minute
	workerEnrollmentWait       = 60 * time.Second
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
	if err := s.applySSHCredential(&request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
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
	if worker.InstallState == "installing" {
		writeError(w, http.StatusConflict, "a worker installation is already running")
		return
	}
	if !s.workerJarSourceAvailable(platform) {
		writeError(w, http.StatusServiceUnavailable, "Worker JAR is unavailable; configure -worker-jar-dir or -worker-jar-base-url")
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
	client, _, err := dialSSH(request, request.Fingerprint)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	defer client.Close()

	s.beginWorkerInstall(workerID)
	token, err := s.rotateWorkerEnrollmentToken(workerID)
	if err != nil {
		s.failWorkerInstall(workerID, "failed to create enrollment token")
		writeError(w, http.StatusInternalServerError, "failed to create enrollment token")
		return
	}
	// 安装脚本固定写入四项能力；部署前同步记录，避免注册时因能力未授权被拒绝。
	if _, err := s.db.Exec(`UPDATE workers SET platform = ?, capabilities = ?, updated_at = ? WHERE id = ?`,
		platform, `["kudu","hdfs","hive","hbase"]`, time.Now().UTC(), workerID); err != nil {
		s.failWorkerInstall(workerID, "failed to update worker platform")
		writeError(w, http.StatusInternalServerError, "failed to update worker platform")
		return
	}
	s.setWorkerInstallProgress(workerID, 15, fmt.Sprintf("准备 Worker JAR（%s）", platform))
	jarPath, err := s.ensureWorkerJar(r.Context(), platform, s.workerJarDownloadProgress(workerID, platform))
	if err != nil {
		message := "Worker JAR is unavailable: " + err.Error()
		s.failWorkerInstall(workerID, message)
		writeError(w, http.StatusServiceUnavailable, message)
		return
	}
	expectedSHA, err := fileSHA256Hex(jarPath)
	if err != nil {
		message := "failed to read Worker JAR checksum: " + err.Error()
		s.failWorkerInstall(workerID, message)
		writeError(w, http.StatusInternalServerError, message)
		return
	}
	s.setWorkerInstallProgress(workerID, 35, "Worker JAR 已就绪；通过 SSH 执行安装脚本")
	server := strings.TrimRight(s.cfg.PublicURL, "/")
	args := fmt.Sprintf(`bash "$tmp" --confirm-changes --server %s --token %s --name %s --worker-id %d --install-root %s --platform %s --jar-sha256 %s%s`,
		shellQuote(server), shellQuote(token), shellQuote(worker.Name), workerID, shellQuote(installRoot), shellQuote(platform), shellQuote(expectedSHA), s.workerVersionArg())
	s.setWorkerInstallProgress(workerID, 40, "目标主机正在准备 JAR 并执行安装脚本")
	stopHeartbeat := s.startWorkerInstallHeartbeat(r.Context(), workerID, 45, "目标主机正在准备 JAR 并执行安装脚本")
	output, runErr := runRemoteAgentScript(r.Context(), client, server+"/install-worker.sh", args, request.SudoPassword, workerInstallScriptTimeout)
	stopHeartbeat()
	safeOutput := redactWorkerProvisionOutput(string(output), token, request.Password, request.PrivateKey,
		request.PrivateKeyPassphrase, request.SudoPassword, base64.StdEncoding.EncodeToString([]byte(request.SudoPassword)))
	if runErr != nil {
		// SSH 断开会话时远端安装可能已经完成并注册，先确认 Worker 是否已使用本次令牌注册。
		if _, enrollErr := s.waitForWorkerEnrollment(r.Context(), workerID, 3*time.Second); enrollErr != nil {
			safeMessage := strings.TrimSpace(safeOutput)
			message := "worker installation failed: " + runErr.Error()
			if safeMessage != "" {
				message = "worker installation failed: " + safeMessage
			}
			s.failWorkerInstall(workerID, message)
			writeError(w, http.StatusBadGateway, message)
			return
		}
	}
	s.setWorkerInstallProgress(workerID, 85, "安装脚本已完成，等待 Worker 注册")
	worker, err = s.waitForWorkerEnrollment(r.Context(), workerID, workerEnrollmentWait)
	if err != nil {
		message := fmt.Sprintf("worker service started but did not register: %v; output: %s", err, strings.TrimSpace(safeOutput))
		s.failWorkerInstall(workerID, message)
		writeError(w, http.StatusBadGateway, message)
		return
	}
	s.finishWorkerInstall(workerID, "部署完成，Worker 已上线")
	if updated, reloadErr := s.workerByID(workerID); reloadErr == nil {
		worker = updated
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
	s.beginWorkerInstall(worker.ID)
	applyWorkerInstallStart(&worker)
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
	fail := func(err error) {
		log.Printf("background worker install for worker %d failed: %v", workerID, err)
		s.failWorkerInstall(workerID, redact(err.Error()))
	}

	s.setWorkerInstallProgress(workerID, 15, fmt.Sprintf("准备 Worker JAR（%s）", platform))
	jarPath, ensureErr := s.ensureWorkerJar(ctx, platform, s.workerJarDownloadProgress(workerID, platform))
	if ensureErr != nil {
		fail(fmt.Errorf("Worker JAR is unavailable: %s", ensureErr.Error()))
		return
	}
	expectedSHA, shaErr := fileSHA256Hex(jarPath)
	if shaErr != nil {
		fail(fmt.Errorf("failed to read Worker JAR checksum: %w", shaErr))
		return
	}
	s.setWorkerInstallProgress(workerID, 35, "Worker JAR 已就绪；通过 SSH 连接目标主机")
	client, _, dialErr := dialSSH(request, request.Fingerprint)
	if dialErr != nil {
		fail(dialErr)
		return
	}
	defer client.Close()
	server := strings.TrimRight(s.cfg.PublicURL, "/")
	args := fmt.Sprintf(`bash "$tmp" --confirm-changes --server %s --token %s --name %s --worker-id %d --install-root %s --platform %s --jar-sha256 %s%s`,
		shellQuote(server), shellQuote(token), shellQuote(workerName), workerID, shellQuote(installRoot), shellQuote(platform), shellQuote(expectedSHA), s.workerVersionArg())
	s.setWorkerInstallProgress(workerID, 40, "目标主机正在准备 JAR 并执行安装脚本")
	stopHeartbeat := s.startWorkerInstallHeartbeat(ctx, workerID, 45, "目标主机正在准备 JAR 并执行安装脚本")
	output, runErr := runRemoteAgentScript(ctx, client, server+"/install-worker.sh", args, request.SudoPassword, workerInstallScriptTimeout)
	stopHeartbeat()
	if runErr != nil {
		// 远端脚本可能在 SSH 会话超时前后完成注册，先确认本次令牌是否已被消费。
		if _, enrollErr := s.waitForWorkerEnrollment(ctx, workerID, 3*time.Second); enrollErr != nil {
			message := strings.TrimSpace(redact(string(output)))
			if message == "" {
				message = runErr.Error()
			}
			fail(fmt.Errorf("%s", message))
			return
		}
	}
	s.setWorkerInstallProgress(workerID, 85, "安装脚本已完成，等待 Worker 注册")
	if _, enrollErr := s.waitForWorkerEnrollment(ctx, workerID, workerEnrollmentWait); enrollErr != nil {
		fail(fmt.Errorf("worker service started but did not register: %v", enrollErr))
		return
	}
	s.finishWorkerInstall(workerID, "部署完成，Worker 已上线")
}

func (s *Server) startWorkerInstallHeartbeat(parent context.Context, workerID int64, progress int, baseMessage string) func() {
	done := make(chan struct{})
	var once sync.Once
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		started := time.Now()
		for {
			select {
			case <-parent.Done():
				return
			case <-done:
				return
			case <-ticker.C:
				elapsed := int(time.Since(started).Seconds())
				s.setWorkerInstallProgress(workerID, progress, fmt.Sprintf("%s（已耗时 %d 秒）", baseMessage, elapsed))
			}
		}
	}()
	return func() {
		once.Do(func() { close(done) })
	}
}

const workerInstallStartMessage = "已提交部署，准备开始"

func applyWorkerInstallStart(worker *shared.Worker) {
	worker.InstallState = "installing"
	worker.InstallError = ""
	worker.InstallProgress = 5
	worker.InstallMessage = workerInstallStartMessage
}

func (s *Server) beginWorkerInstall(workerID int64) {
	s.setWorkerInstallProgress(workerID, 5, workerInstallStartMessage)
}

func (s *Server) setWorkerInstallProgress(workerID int64, progress int, message string) {
	if progress < 0 {
		progress = 0
	}
	if progress > 100 {
		progress = 100
	}
	if _, err := s.db.Exec(`UPDATE workers SET install_state = 'installing', install_error = '', install_progress = ?, install_message = ?, updated_at = ? WHERE id = ?`,
		progress, truncate(message, 500), time.Now().UTC(), workerID); err != nil {
		log.Printf("update worker %d install progress: %v", workerID, err)
	}
}

func (s *Server) finishWorkerInstall(workerID int64, message string) {
	if _, err := s.db.Exec(`UPDATE workers SET install_state = 'installed', install_error = '', install_progress = 100, install_message = ?, updated_at = ? WHERE id = ?`,
		truncate(message, 500), time.Now().UTC(), workerID); err != nil {
		log.Printf("finish worker %d install: %v", workerID, err)
	}
}

func (s *Server) failWorkerInstall(workerID int64, message string) {
	if _, err := s.db.Exec(`UPDATE workers SET install_state = 'failed', install_error = ?, updated_at = ? WHERE id = ?`,
		truncate(message, 1000), time.Now().UTC(), workerID); err != nil {
		log.Printf("mark worker %d install failed: %v", workerID, err)
	}
}

func (s *Server) workerJarDownloadProgress(workerID int64, platform string) func(downloaded, total int64) {
	return func(downloaded, total int64) {
		if total > 0 {
			ratio := float64(downloaded) / float64(total)
			if ratio < 0 {
				ratio = 0
			}
			if ratio > 1 {
				ratio = 1
			}
			progress := 15 + int(ratio*20)
			if progress > 35 {
				progress = 35
			}
			s.setWorkerInstallProgress(workerID, progress, fmt.Sprintf("下载 Worker JAR（%s）：%.1f / %.1f MB", platform, float64(downloaded)/1048576, float64(total)/1048576))
			return
		}
		s.setWorkerInstallProgress(workerID, 15, fmt.Sprintf("下载 Worker JAR（%s）：%.1f MB", platform, float64(downloaded)/1048576))
	}
}

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit]
}

// workerVersionArg 让 Worker 上报与控制服务一致的版本号。
func (s *Server) workerVersionArg() string {
	version := strings.TrimSpace(s.cfg.Version)
	if version == "" {
		version = "dev"
	}
	return " --worker-version " + shellQuote(version)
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

func (s *Server) workerEnrollmentConsumed(workerID int64) bool {
	var used sql.NullTime
	if err := s.db.QueryRow(`SELECT enrollment_used_at FROM workers WHERE id = ?`, workerID).Scan(&used); err != nil {
		return false
	}
	return used.Valid
}

func (s *Server) waitForWorkerEnrollment(parent context.Context, workerID int64, timeout time.Duration) (shared.Worker, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	attempts := 0
	for {
		worker, err := s.workerByID(workerID)
		if err == nil && worker.Enrolled && s.workerEnrollmentConsumed(workerID) && time.Since(worker.LastSeenAt) <= 45*time.Second {
			return worker, nil
		}
		select {
		case <-ctx.Done():
			return shared.Worker{}, ctx.Err()
		case <-ticker.C:
			attempts++
			if attempts%5 == 0 {
				progress := 85 + (attempts/5)*2
				if progress > 95 {
					progress = 95
				}
				s.setWorkerInstallProgress(workerID, progress, fmt.Sprintf("等待 Worker 注册（已等待 %d 秒）", attempts))
			}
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
