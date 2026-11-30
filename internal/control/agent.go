package control

import (
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"orbit-console/internal/shared"
)

func (s *Server) requireAgent(w http.ResponseWriter, r *http.Request) (shared.Host, bool) {
	token := r.Header.Get("X-Agent-Token")
	hostID, err := strconv.ParseInt(r.Header.Get("X-Host-ID"), 10, 64)
	if token == "" || err != nil || hostID <= 0 {
		writeError(w, http.StatusUnauthorized, "agent authentication required")
		return shared.Host{}, false
	}
	var tokenHash string
	if err := s.db.QueryRow(`SELECT agent_token_hash FROM hosts WHERE id = ?`, hostID).Scan(&tokenHash); err != nil || tokenHash == "" {
		writeError(w, http.StatusUnauthorized, "invalid agent credentials")
		return shared.Host{}, false
	}
	if subtle.ConstantTimeCompare([]byte(hashToken(token)), []byte(tokenHash)) != 1 {
		writeError(w, http.StatusUnauthorized, "invalid agent credentials")
		return shared.Host{}, false
	}
	host, err := s.hostByID(hostID)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "host not found")
		return shared.Host{}, false
	}
	return host, true
}

func (s *Server) handleAgentEnroll(w http.ResponseWriter, r *http.Request) {
	var request shared.EnrollRequest
	if err := readJSON(r, &request); err != nil || request.EnrollmentToken == "" {
		writeError(w, http.StatusBadRequest, "invalid enrollment request")
		return
	}
	var hostID int64
	tokenHash := hashToken(request.EnrollmentToken)
	if err := s.db.QueryRow(`SELECT id FROM hosts WHERE enrollment_token_hash = ?`, tokenHash).Scan(&hostID); err != nil {
		writeError(w, http.StatusUnauthorized, "invalid or expired enrollment token")
		return
	}
	agentToken, err := randomToken("fc_agent_", 32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create agent token")
		return
	}
	now := time.Now().UTC()
	result, err := s.db.Exec(`UPDATE hosts SET agent_token_hash = ?, enrollment_used_at = ?, agent_version = ?, os = ?, arch = ?, hostname = ?, last_seen_at = ?, status = 'online', updated_at = ? WHERE id = ? AND enrollment_token_hash = ? AND enrollment_used_at IS NULL AND enrollment_expires_at > ?`,
		hashToken(agentToken), now, request.Info.AgentVersion, request.Info.OS, request.Info.Arch, request.Info.Hostname, now, now, hostID, tokenHash, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to enroll agent")
		return
	}
	affected, err := result.RowsAffected()
	if err != nil || affected != 1 {
		writeError(w, http.StatusUnauthorized, "invalid or expired enrollment token")
		return
	}
	host, err := s.hostByID(hostID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load host")
		return
	}
	tasks, err := s.tasksForHost(hostID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load tasks")
		return
	}
	_, _ = s.db.Exec(`INSERT INTO audit_logs(username, action, target_type, target_id, detail, ip) VALUES('agent', 'agent.enroll', 'host', ?, ?, ?)`, fmt.Sprint(hostID), fmt.Sprintf(`{"hostname":%q}`, request.Info.Hostname), clientIP(r))
	writeJSON(w, http.StatusOK, shared.EnrollResponse{HostID: hostID, AgentToken: agentToken, AllowedRoots: host.AllowedRoots, Tasks: tasks, ServerTime: now})
}

func (s *Server) handleAgentHeartbeat(w http.ResponseWriter, r *http.Request) {
	host, ok := s.requireAgent(w, r)
	if !ok {
		return
	}
	var request shared.HeartbeatRequest
	if err := readJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid heartbeat")
		return
	}
	now := time.Now().UTC()
	_, _ = s.db.Exec(`UPDATE hosts SET last_seen_at = ?, status = 'online', agent_version = ?, os = ?, arch = ?, hostname = ?, updated_at = ? WHERE id = ?`,
		now, request.Info.AgentVersion, request.Info.OS, request.Info.Arch, request.Info.Hostname, now, host.ID)
	tasks, err := s.tasksForHost(host.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load tasks")
		return
	}
	writeJSON(w, http.StatusOK, shared.HeartbeatResponse{AllowedRoots: host.AllowedRoots, Tasks: tasks, ServerTime: now})
}

func (s *Server) tasksForHost(hostID int64) ([]shared.ChangeTask, error) {
	rows, err := s.db.Query(`SELECT `+taskColumns+` FROM change_tasks WHERE host_id = ? ORDER BY id`, hostID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tasks := make([]shared.ChangeTask, 0)
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}

func (s *Server) handleAgentNextCommand(w http.ResponseWriter, r *http.Request) {
	host, ok := s.requireAgent(w, r)
	if !ok {
		return
	}
	wait := time.Duration(intQuery(r, "wait", 20)) * time.Second
	if wait < time.Second {
		wait = time.Second
	}
	if wait > 25*time.Second {
		wait = 25 * time.Second
	}
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		command, err := s.nextPendingCommand(host.ID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to load command")
			return
		}
		if command != nil {
			writeJSON(w, http.StatusOK, command)
			return
		}
		select {
		case <-r.Context().Done():
			w.WriteHeader(http.StatusNoContent)
			return
		case <-deadline.C:
			w.WriteHeader(http.StatusNoContent)
			return
		case <-ticker.C:
		}
	}
}

func (s *Server) nextPendingCommand(hostID int64) (*shared.Command, error) {
	var command shared.Command
	var payload string
	now := time.Now().UTC()
	dispatchToken, err := randomToken("dispatch_", 16)
	if err != nil {
		return nil, err
	}
	err = s.db.QueryRow(`UPDATE commands SET status = 'dispatched', dispatched_at = ?, lease_expires_at = ?, dispatch_token = ?, updated_at = ? WHERE id = (
		SELECT id FROM commands
		WHERE host_id = ? AND expires_at > ? AND (status = 'pending' OR (status = 'dispatched' AND lease_expires_at <= ?))
		ORDER BY created_at LIMIT 1
	) RETURNING id, host_id, type, payload, status, dispatch_token, created_at`, now, now.Add(2*time.Minute), dispatchToken, now, hostID, now, now).Scan(&command.ID, &command.HostID, &command.Type, &payload, &command.Status, &command.DispatchToken, &command.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	command.Payload = json.RawMessage(payload)
	return &command, nil
}

func (s *Server) handleAgentCommandResult(w http.ResponseWriter, r *http.Request) {
	host, ok := s.requireAgent(w, r)
	if !ok {
		return
	}
	var result shared.CommandResult
	if err := readJSON(r, &result); err != nil {
		writeError(w, http.StatusBadRequest, "invalid command result")
		return
	}
	if result.Status != "success" && result.Status != "failed" {
		writeError(w, http.StatusBadRequest, "invalid result status")
		return
	}
	if result.DispatchToken == "" {
		writeError(w, http.StatusBadRequest, "dispatch token is required")
		return
	}
	commandID := r.PathValue("id")
	var commandHost int64
	if err := s.db.QueryRow(`SELECT host_id FROM commands WHERE id = ?`, commandID).Scan(&commandHost); err != nil || commandHost != host.ID {
		writeError(w, http.StatusNotFound, "command not found")
		return
	}
	resultJSON := "null"
	if len(result.Result) > 0 {
		resultJSON = string(result.Result)
	}
	updated, err := s.db.Exec(`UPDATE commands SET status = ?, result = ?, error = ?, updated_at = ? WHERE id = ? AND dispatch_token = ?`, result.Status, resultJSON, result.Error, time.Now().UTC(), commandID, result.DispatchToken)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to store command result")
		return
	}
	affected, err := updated.RowsAffected()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to verify command result")
		return
	}
	if affected != 1 {
		writeError(w, http.StatusConflict, "command dispatch is no longer current")
		return
	}
	s.completeCommand(commandID, result)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAgentRunReport(w http.ResponseWriter, r *http.Request) {
	host, ok := s.requireAgent(w, r)
	if !ok {
		return
	}
	var report shared.RunReport
	if err := readJSON(r, &report); err != nil {
		writeError(w, http.StatusBadRequest, "invalid run report")
		return
	}
	if report.HostID != host.ID {
		writeError(w, http.StatusForbidden, "run belongs to another host")
		return
	}
	if err := s.upsertRun(report); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to store run")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAgentDownload(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	var expires sql.NullTime
	var used sql.NullTime
	err := s.db.QueryRow(`SELECT enrollment_expires_at, enrollment_used_at FROM hosts WHERE enrollment_token_hash = ?`, hashToken(token)).Scan(&expires, &used)
	if err != nil || !expires.Valid || time.Now().After(expires.Time) || used.Valid {
		writeError(w, http.StatusUnauthorized, "invalid or expired enrollment token")
		return
	}
	targetOS := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("os")))
	if targetOS == "" {
		targetOS = "linux"
	}
	if targetOS != "linux" && targetOS != "windows" {
		writeError(w, http.StatusBadRequest, "unsupported operating system")
		return
	}
	arch := strings.TrimSpace(r.URL.Query().Get("arch"))
	if arch != "amd64" && arch != "arm64" {
		writeError(w, http.StatusBadRequest, "unsupported architecture")
		return
	}
	if targetOS == "windows" && arch != "amd64" {
		writeError(w, http.StatusBadRequest, "unsupported architecture for Windows")
		return
	}
	filename := "orbit-console-agent-" + targetOS + "-" + arch
	dispositionName := "orbit-console-agent"
	if targetOS == "windows" {
		filename += ".exe"
		dispositionName = "orbit-console-agent.exe"
	}
	binaryPath := filepath.Join(s.cfg.AgentBinDir, filename)
	file, err := os.Open(binaryPath)
	if err != nil {
		writeError(w, http.StatusNotFound, "agent binary is not available on the control server")
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read agent binary")
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", fmt.Sprint(info.Size()))
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", dispositionName))
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, file)
}
