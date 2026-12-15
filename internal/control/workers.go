package control

import (
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"

	"orbit-console/internal/shared"
)

const workerColumns = `id, name, host_id, platform, capabilities, status, last_seen_at, version, os, arch, hostname, worker_token_hash, install_state, install_error, install_progress, install_message, created_at, updated_at`

func scanWorker(scanner rowScanner) (shared.Worker, error) {
	var worker shared.Worker
	var capabilities, tokenHash string
	if err := scanner.Scan(
		&worker.ID, &worker.Name, &worker.HostID, &worker.Platform, &capabilities, &worker.Status, &worker.LastSeenAt,
		&worker.Version, &worker.OS, &worker.Arch, &worker.Hostname, &tokenHash,
		&worker.InstallState, &worker.InstallError, &worker.InstallProgress, &worker.InstallMessage,
		&worker.CreatedAt, &worker.UpdatedAt,
	); err != nil {
		return worker, err
	}
	if err := decodeJSON(capabilities, &worker.Capabilities); err != nil {
		return worker, err
	}
	worker.Enrolled = tokenHash != ""
	if worker.Enrolled && time.Since(worker.LastSeenAt) > 45*time.Second {
		worker.Status = "offline"
	} else if worker.Enrolled {
		worker.Status = "online"
	} else {
		worker.Status = "pending"
	}
	return worker, nil
}

func (s *Server) workerByID(id int64) (shared.Worker, error) {
	return scanWorker(s.db.QueryRow(`SELECT `+workerColumns+` FROM workers WHERE id = ?`, id))
}

func (s *Server) workerByHostID(hostID int64) (shared.Worker, error) {
	return scanWorker(s.db.QueryRow(`SELECT `+workerColumns+` FROM workers WHERE host_id = ? ORDER BY id LIMIT 1`, hostID))
}

func (s *Server) handleWorkers(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	rows, err := s.db.Query(`SELECT ` + workerColumns + ` FROM workers ORDER BY created_at DESC`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load workers")
		return
	}
	defer rows.Close()
	workers := make([]shared.Worker, 0)
	for rows.Next() {
		worker, err := scanWorker(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to decode worker")
			return
		}
		workers = append(workers, worker)
	}
	writeJSON(w, http.StatusOK, workers)
}

func (s *Server) handleCreateWorker(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	var request struct {
		Name         string   `json:"name"`
		Platform     string   `json:"platform"`
		Capabilities []string `json:"capabilities"`
	}
	if err := readJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	request.Name = strings.TrimSpace(request.Name)
	request.Platform = strings.ToLower(strings.TrimSpace(request.Platform))
	capabilities, err := normalizeCapabilities(request.Capabilities)
	if err != nil || !validWorkerName(request.Name) || (request.Platform != "" && !clusterPlatforms[request.Platform]) {
		writeError(w, http.StatusBadRequest, "invalid worker settings")
		return
	}
	capabilitiesJSON, _ := json.Marshal(capabilities)
	now := time.Now().UTC()
	result, err := s.db.Exec(`INSERT INTO workers(name, platform, capabilities, created_at, updated_at) VALUES(?, ?, ?, ?, ?)`, request.Name, request.Platform, string(capabilitiesJSON), now, now)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			writeError(w, http.StatusConflict, "worker name already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to create worker")
		return
	}
	id, err := result.LastInsertId()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load worker")
		return
	}
	token, err := s.rotateWorkerEnrollmentToken(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create enrollment token")
		return
	}
	worker, err := s.workerByID(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load worker")
		return
	}
	worker.EnrollmentToken = token
	s.audit(user, r, "worker.create", "worker", fmt.Sprint(id), map[string]any{"name": worker.Name, "platform": worker.Platform, "capabilities": capabilities})
	writeJSON(w, http.StatusCreated, worker)
}

func (s *Server) handleGetWorker(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	worker, err := s.workerByID(pathID(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "worker not found")
		return
	}
	writeJSON(w, http.StatusOK, worker)
}

func (s *Server) handleDeleteWorker(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	id := pathID(r, "id")
	result, err := s.db.Exec(`DELETE FROM workers WHERE id = ?`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete worker")
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		writeError(w, http.StatusNotFound, "worker not found")
		return
	}
	s.audit(user, r, "worker.delete", "worker", fmt.Sprint(id), nil)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func validWorkerName(name string) bool {
	return name != "" && len(name) <= 100 && strings.IndexFunc(name, unicode.IsControl) < 0
}

func (s *Server) rotateWorkerEnrollmentToken(workerID int64) (string, error) {
	token, err := randomToken("orbit_enroll_", 24)
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	_, err = s.db.Exec(`UPDATE workers SET enrollment_token_hash = ?, enrollment_expires_at = ?, enrollment_used_at = NULL, updated_at = ? WHERE id = ?`, hashToken(token), now.Add(24*time.Hour), now, workerID)
	return token, err
}

func (s *Server) requireWorker(w http.ResponseWriter, r *http.Request) (shared.Worker, bool) {
	token := r.Header.Get("X-Worker-Token")
	if token == "" {
		writeError(w, http.StatusUnauthorized, "worker authentication required")
		return shared.Worker{}, false
	}
	var workerID int64
	if err := s.db.QueryRow(`SELECT id FROM workers WHERE worker_token_hash = ?`, hashToken(token)).Scan(&workerID); err != nil {
		writeError(w, http.StatusUnauthorized, "invalid worker credentials")
		return shared.Worker{}, false
	}
	worker, err := s.workerByID(workerID)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "worker not found")
		return shared.Worker{}, false
	}
	return worker, true
}

func (s *Server) handleWorkerEnroll(w http.ResponseWriter, r *http.Request) {
	var request shared.WorkerEnrollRequest
	if err := readJSON(r, &request); err != nil || request.EnrollmentToken == "" {
		writeError(w, http.StatusBadRequest, "invalid enrollment request")
		return
	}
	capabilities, err := normalizeCapabilities(request.Capabilities)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid worker capabilities")
		return
	}
	requestPlatform := strings.ToLower(strings.TrimSpace(request.Platform))
	if requestPlatform != "" && !clusterPlatforms[requestPlatform] {
		writeError(w, http.StatusBadRequest, "invalid worker platform")
		return
	}
	tokenHash := hashToken(request.EnrollmentToken)
	var workerID int64
	var expectedName string
	if err := s.db.QueryRow(`SELECT id, name FROM workers WHERE enrollment_token_hash = ?`, tokenHash).Scan(&workerID, &expectedName); err != nil {
		writeError(w, http.StatusUnauthorized, "invalid or expired enrollment token")
		return
	}
	if strings.TrimSpace(request.Name) != expectedName {
		writeError(w, http.StatusForbidden, "worker name does not match enrollment")
		return
	}
	worker, err := s.workerByID(workerID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load worker")
		return
	}
	for _, capability := range capabilities {
		if !workerHasCapability(worker, capability) {
			writeError(w, http.StatusForbidden, "worker capability was not authorized")
			return
		}
	}
	if worker.Platform != "" && requestPlatform != "" && worker.Platform != requestPlatform {
		writeError(w, http.StatusForbidden, "worker platform does not match enrollment")
		return
	}
	if requestPlatform == "" {
		requestPlatform = worker.Platform
	}
	workerToken, err := randomToken("orbit_worker_", 32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create worker token")
		return
	}
	capabilitiesJSON, _ := json.Marshal(capabilities)
	now := time.Now().UTC()
	result, err := s.db.Exec(`UPDATE workers SET platform = ?, capabilities = ?, worker_token_hash = ?, enrollment_used_at = ?, version = ?, os = ?, arch = ?, hostname = ?, last_seen_at = ?, status = 'online', updated_at = ? WHERE id = ? AND enrollment_token_hash = ? AND enrollment_used_at IS NULL AND enrollment_expires_at > ?`,
		requestPlatform, string(capabilitiesJSON), hashToken(workerToken), now, request.Version, request.OS, request.Arch, request.Hostname, now, now, workerID, tokenHash, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to enroll worker")
		return
	}
	affected, err := result.RowsAffected()
	if err != nil || affected != 1 {
		writeError(w, http.StatusUnauthorized, "invalid or expired enrollment token")
		return
	}
	_, _ = s.db.Exec(`INSERT INTO audit_logs(username, action, target_type, target_id, detail, ip) VALUES('worker', 'worker.enroll', 'worker', ?, ?, ?)`, fmt.Sprint(workerID), fmt.Sprintf(`{"hostname":%q}`, request.Hostname), clientIP(r))
	writeJSON(w, http.StatusOK, shared.WorkerEnrollResponse{WorkerID: workerID, WorkerToken: workerToken, ServerTime: now})
}

func (s *Server) handleWorkerHeartbeat(w http.ResponseWriter, r *http.Request) {
	worker, ok := s.requireWorker(w, r)
	if !ok {
		return
	}
	var request shared.WorkerHeartbeatRequest
	if err := readJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid heartbeat")
		return
	}
	now := time.Now().UTC()
	_, _ = s.db.Exec(`UPDATE workers SET last_seen_at = ?, status = 'online', version = ?, os = ?, arch = ?, hostname = ?, updated_at = ? WHERE id = ?`, now, request.Version, request.OS, request.Arch, request.Hostname, now, worker.ID)
	leaseExpiresAt := now.Add(workerJobLease)
	_, _ = s.db.Exec(`UPDATE worker_jobs SET lease_expires_at = ?, updated_at = ? WHERE worker_id = ? AND status IN ('dispatched', 'running')`, leaseExpiresAt, now, worker.ID)
	_, _ = s.db.Exec(`UPDATE kudu_resource_locks SET lease_expires_at = ? WHERE job_id IN (
		SELECT id FROM worker_jobs WHERE worker_id = ? AND status IN ('dispatched', 'running')
	)`, leaseExpiresAt, worker.ID)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "server_time": now, "heartbeat_interval_seconds": 2})
}

func normalizeCapabilities(values []string) ([]string, error) {
	allowed := map[string]bool{"file": true, "kudu": true, "hive": true, "hdfs": true, "hbase": true}
	seen := make(map[string]bool)
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.ToLower(strings.TrimSpace(value))
		if !allowed[value] {
			return nil, fmt.Errorf("unsupported capability: %s", value)
		}
		if !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("at least one capability is required")
	}
	return result, nil
}

func workerHasCapability(worker shared.Worker, capability string) bool {
	for _, value := range worker.Capabilities {
		if subtle.ConstantTimeCompare([]byte(value), []byte(capability)) == 1 {
			return true
		}
	}
	return false
}

func workerOnline(worker shared.Worker) bool {
	return worker.Enrolled && time.Since(worker.LastSeenAt) <= 45*time.Second
}

func (s *Server) onlineWorkerForCapability(capability string) (shared.Worker, error) {
	rows, err := s.db.Query(`SELECT ` + workerColumns + ` FROM workers ORDER BY id`)
	if err != nil {
		return shared.Worker{}, err
	}
	defer rows.Close()
	for rows.Next() {
		worker, err := scanWorker(rows)
		if err != nil {
			return shared.Worker{}, err
		}
		if workerOnline(worker) && workerHasCapability(worker, capability) {
			return worker, nil
		}
	}
	return shared.Worker{}, sql.ErrNoRows
}

func clusterPlatform(cluster shared.Cluster) string {
	if cluster.Config == nil {
		return ""
	}
	platform, _ := cluster.Config["platform"].(string)
	return strings.ToLower(strings.TrimSpace(platform))
}

func workerMatchesCluster(worker shared.Worker, cluster shared.Cluster) bool {
	if !workerOnline(worker) || !workerHasCapability(worker, cluster.Type) {
		return false
	}
	switch cluster.Type {
	case "hdfs", "hive", "hbase":
		platform := clusterPlatform(cluster)
		return platform != "" && worker.Platform == platform
	default:
		return true
	}
}

func (s *Server) onlineWorkerForCluster(cluster shared.Cluster) (shared.Worker, error) {
	rows, err := s.db.Query(`SELECT ` + workerColumns + ` FROM workers ORDER BY id`)
	if err != nil {
		return shared.Worker{}, err
	}
	defer rows.Close()
	for rows.Next() {
		worker, err := scanWorker(rows)
		if err != nil {
			return shared.Worker{}, err
		}
		if workerMatchesCluster(worker, cluster) {
			return worker, nil
		}
	}
	return shared.Worker{}, sql.ErrNoRows
}
