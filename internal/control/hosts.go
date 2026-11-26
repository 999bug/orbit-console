package control

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"strings"
	"time"

	"orbit-console/internal/shared"
)

func scanHost(scanner rowScanner) (shared.Host, error) {
	var host shared.Host
	var roots string
	var agentTokenHash string
	err := scanner.Scan(
		&host.ID, &host.Name, &host.Description, &roots, &host.Status,
		&host.LastSeenAt, &host.AgentVersion, &host.OS, &host.Arch, &host.Hostname,
		&agentTokenHash, &host.CreatedAt, &host.UpdatedAt,
	)
	if err != nil {
		return host, err
	}
	if err := decodeJSON(roots, &host.AllowedRoots); err != nil {
		return host, err
	}
	host.AgentEnrolled = agentTokenHash != ""
	if host.AgentEnrolled && time.Since(host.LastSeenAt) > 45*time.Second {
		host.Status = "offline"
	} else if host.AgentEnrolled {
		host.Status = "online"
	} else {
		host.Status = "pending"
	}
	return host, nil
}

const hostColumns = `id, name, description, allowed_roots, status, last_seen_at, agent_version, os, arch, hostname, agent_token_hash, created_at, updated_at`

func (s *Server) hostByID(id int64) (shared.Host, error) {
	return scanHost(s.db.QueryRow(`SELECT `+hostColumns+` FROM hosts WHERE id = ?`, id))
}

func (s *Server) handleHosts(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	rows, err := s.db.Query(`SELECT ` + hostColumns + ` FROM hosts ORDER BY created_at DESC`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load hosts")
		return
	}
	defer rows.Close()
	hosts := make([]shared.Host, 0)
	for rows.Next() {
		host, err := scanHost(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to decode host")
			return
		}
		hosts = append(hosts, host)
	}
	writeJSON(w, http.StatusOK, hosts)
}

func (s *Server) handleCreateHost(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	var request struct {
		Name         string   `json:"name"`
		Description  string   `json:"description"`
		AllowedRoots []string `json:"allowed_roots"`
	}
	if err := readJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	request.Name = strings.TrimSpace(request.Name)
	roots, err := normalizeRoots(request.AllowedRoots)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if request.Name == "" || len(roots) == 0 {
		writeError(w, http.StatusBadRequest, "name and at least one allowed root are required")
		return
	}
	host, token, err := s.createHostRecord(request.Name, strings.TrimSpace(request.Description), roots)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create host")
		return
	}
	host.EnrollmentToken = token
	s.audit(user, r, "host.create", "host", fmt.Sprint(host.ID), map[string]any{"name": host.Name, "allowed_roots": roots})
	writeJSON(w, http.StatusCreated, host)
}

func (s *Server) createHostRecord(name, description string, roots []string) (shared.Host, string, error) {
	rootsJSON, err := json.Marshal(roots)
	if err != nil {
		return shared.Host{}, "", err
	}
	now := time.Now().UTC()
	result, err := s.db.Exec(`INSERT INTO hosts(name, description, allowed_roots, created_at, updated_at) VALUES(?, ?, ?, ?, ?)`, name, description, string(rootsJSON), now, now)
	if err != nil {
		return shared.Host{}, "", err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return shared.Host{}, "", err
	}
	token, err := s.rotateEnrollmentToken(id)
	if err != nil {
		return shared.Host{}, "", err
	}
	host, err := s.hostByID(id)
	if err != nil {
		return shared.Host{}, "", err
	}
	return host, token, nil
}

func (s *Server) handleQuickAddHost(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	var request struct {
		Name         string   `json:"name"`
		Description  string   `json:"description"`
		AllowedRoots []string `json:"allowed_roots"`
		CredentialID int64    `json:"credential_id"`
		Address      string   `json:"address"`
		Port         int      `json:"port"`
	}
	if err := readJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	request.Address = strings.TrimSpace(request.Address)
	if request.CredentialID <= 0 || request.Address == "" {
		writeError(w, http.StatusBadRequest, "credential and SSH address are required")
		return
	}
	roots, err := normalizeRoots(request.AllowedRoots)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	sshConnection := sshRequest{CredentialID: request.CredentialID, Address: request.Address, Port: request.Port}
	if err := s.applySSHCredential(&sshConnection); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	inspection, err := inspectSSH(r.Context(), sshConnection)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	name := strings.TrimSpace(request.Name)
	if name == "" {
		name = inspection["hostname"]
	}
	if name == "" {
		name = request.Address
	}
	if len(name) > 100 {
		writeError(w, http.StatusBadRequest, "host name is too long")
		return
	}
	host, token, err := s.createHostRecord(name, strings.TrimSpace(request.Description), roots)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create host")
		return
	}
	host.EnrollmentToken = token
	s.audit(user, r, "host.quick_add", "host", fmt.Sprint(host.ID), map[string]any{"name": host.Name, "address": request.Address, "credential_id": request.CredentialID, "allowed_roots": roots})
	writeJSON(w, http.StatusCreated, map[string]any{"host": host, "ssh_test": inspection})
}

func (s *Server) handleGetHost(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	host, err := s.hostByID(pathID(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "host not found")
		return
	}
	writeJSON(w, http.StatusOK, host)
}

func (s *Server) handleUpdateHost(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	id := pathID(r, "id")
	var request struct {
		Name         string   `json:"name"`
		Description  string   `json:"description"`
		AllowedRoots []string `json:"allowed_roots"`
	}
	if err := readJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	roots, err := normalizeRoots(request.AllowedRoots)
	if err != nil || strings.TrimSpace(request.Name) == "" || len(roots) == 0 {
		writeError(w, http.StatusBadRequest, "invalid host settings")
		return
	}
	rootsJSON, _ := json.Marshal(roots)
	result, err := s.db.Exec(`UPDATE hosts SET name = ?, description = ?, allowed_roots = ?, updated_at = ? WHERE id = ?`, strings.TrimSpace(request.Name), strings.TrimSpace(request.Description), string(rootsJSON), time.Now().UTC(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update host")
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		writeError(w, http.StatusNotFound, "host not found")
		return
	}
	s.audit(user, r, "host.update", "host", fmt.Sprint(id), request)
	updated, err := s.hostByID(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load updated host")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteHost(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	id := pathID(r, "id")
	result, err := s.db.Exec(`DELETE FROM hosts WHERE id = ?`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete host")
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		writeError(w, http.StatusNotFound, "host not found")
		return
	}
	s.audit(user, r, "host.delete", "host", fmt.Sprint(id), nil)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) rotateEnrollmentToken(hostID int64) (string, error) {
	token, err := randomToken("fc_enroll_", 24)
	if err != nil {
		return "", err
	}
	_, err = s.db.Exec(`UPDATE hosts SET enrollment_token_hash = ?, enrollment_expires_at = ?, enrollment_used_at = NULL, updated_at = ? WHERE id = ?`, hashToken(token), time.Now().Add(24*time.Hour).UTC(), time.Now().UTC(), hostID)
	return token, err
}

func (s *Server) handleInstallCommand(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r, "admin"); !ok {
		return
	}
	if r.URL.Query().Get("changes_confirmed") != "true" {
		writeError(w, http.StatusBadRequest, "target machine changes require explicit confirmation")
		return
	}
	id := pathID(r, "id")
	host, err := s.hostByID(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "host not found")
		return
	}
	roots, err := normalizeRoots(host.AllowedRoots)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "host has invalid allowed roots")
		return
	}
	token, err := s.rotateEnrollmentToken(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create enrollment token")
		return
	}
	server := strings.TrimRight(s.cfg.PublicURL, "/")
	command := fmt.Sprintf("curl -fsSL %s/install-agent.sh | sudo bash -s -- --confirm-changes --server %s --token %s", shellQuote(server+"/install-agent.sh"), shellQuote(server), shellQuote(token)) + allowedRootArgs(roots)
	writeJSON(w, http.StatusOK, map[string]string{"server": server, "token": token, "command": command})
}

func normalizeRoots(roots []string) ([]string, error) {
	if len(roots) == 0 {
		return nil, fmt.Errorf("allowed_roots is required")
	}
	seen := make(map[string]bool)
	result := make([]string, 0, len(roots))
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		if !strings.HasPrefix(root, "/") {
			return nil, fmt.Errorf("allowed roots must be absolute Linux paths")
		}
		root = path.Clean(root)
		if root == "/" {
			return nil, fmt.Errorf("using the filesystem root is not allowed")
		}
		if !seen[root] {
			seen[root] = true
			result = append(result, root)
		}
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("allowed_roots is required")
	}
	return result, nil
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}
