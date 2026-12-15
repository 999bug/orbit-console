package control

import (
	"encoding/json"
	"fmt"
	"log"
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
	var provisionCredentialID int64
	var provisionInstallRoot string
	err := scanner.Scan(
		&host.ID, &host.Name, &host.Description, &roots, &host.Status,
		&host.LastSeenAt, &host.AgentVersion, &host.OS, &host.Arch, &host.Hostname,
		&agentTokenHash, &host.CreatedAt, &host.UpdatedAt,
		&provisionCredentialID, &provisionInstallRoot,
		&host.UpgradeState, &host.UpgradeError,
	)
	if err != nil {
		return host, err
	}
	if err := decodeJSON(roots, &host.AllowedRoots); err != nil {
		return host, err
	}
	host.AgentEnrolled = agentTokenHash != ""
	host.UpgradeReady = provisionCredentialID > 0 && provisionInstallRoot != ""
	if host.AgentEnrolled && time.Since(host.LastSeenAt) > 45*time.Second {
		host.Status = "offline"
	} else if host.AgentEnrolled {
		host.Status = "online"
	} else {
		host.Status = "pending"
	}
	return host, nil
}

const hostColumns = `id, name, description, allowed_roots, status, last_seen_at, agent_version, os, arch, hostname, agent_token_hash, created_at, updated_at, provision_credential_id, provision_install_root, upgrade_state, upgrade_error`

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
		Name                 string   `json:"name"`
		Description          string   `json:"description"`
		AllowedRoots         []string `json:"allowed_roots"`
		CredentialID         int64    `json:"credential_id"`
		Address              string   `json:"address"`
		Port                 int      `json:"port"`
		Username             string   `json:"username"`
		Password             string   `json:"password"`
		SudoPassword         string   `json:"sudo_password"`
		PrivateKey           string   `json:"private_key"`
		PrivateKeyPassphrase string   `json:"private_key_passphrase"`
		InstallAgent         bool     `json:"install_agent"`
		InstallRoot          string   `json:"install_root"`
		DeployWorker         bool     `json:"deploy_worker"`
		Platform             string   `json:"platform"`
		ChangesConfirmed     bool     `json:"changes_confirmed"`
	}
	if err := readJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	request.Address = strings.TrimSpace(request.Address)
	if request.Address == "" {
		writeError(w, http.StatusBadRequest, "SSH address is required")
		return
	}
	if request.DeployWorker && !request.InstallAgent {
		writeError(w, http.StatusBadRequest, "deploy_worker requires install_agent")
		return
	}
	sshConnection := sshRequest{
		CredentialID:         request.CredentialID,
		Address:              request.Address,
		Port:                 request.Port,
		Username:             strings.TrimSpace(request.Username),
		Password:             request.Password,
		SudoPassword:         request.SudoPassword,
		PrivateKey:           request.PrivateKey,
		PrivateKeyPassphrase: request.PrivateKeyPassphrase,
	}
	if request.CredentialID > 0 {
		if err := s.applySSHCredential(&sshConnection); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	} else {
		if sshConnection.Username == "" || (sshConnection.Password == "" && strings.TrimSpace(sshConnection.PrivateKey) == "") {
			writeError(w, http.StatusBadRequest, "credential or SSH username and password are required")
			return
		}
		if sshConnection.Port <= 0 {
			sshConnection.Port = 22
		}
	}
	roots, err := normalizeRoots(request.AllowedRoots)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := ensureLinuxRoots(roots); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	workerPlatform := ""
	if request.DeployWorker {
		if request.CredentialID <= 0 && request.Password == "" {
			writeError(w, http.StatusBadRequest, "deploying a worker requires a saved credential or SSH password")
			return
		}
		workerPlatform, err = normalizeWorkerPlatform(request.Platform)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if !s.workerJarSourceAvailable(workerPlatform) {
			writeError(w, http.StatusServiceUnavailable, "Worker JAR is unavailable; configure -worker-jar-dir or -worker-jar-base-url")
			return
		}
	}
	if request.InstallAgent && !request.ChangesConfirmed {
		writeError(w, http.StatusBadRequest, "target machine changes require explicit confirmation")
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
	cleanupHost := func() {
		if _, cleanupErr := s.db.Exec(`DELETE FROM hosts WHERE id = ?`, host.ID); cleanupErr != nil {
			log.Printf("quick add host %d cleanup failed: %v", host.ID, cleanupErr)
		}
	}
	host.EnrollmentToken = token
	s.audit(user, r, "host.quick_add", "host", fmt.Sprint(host.ID), map[string]any{
		"name": host.Name, "address": request.Address, "credential_id": request.CredentialID, "allowed_roots": roots,
	})
	if !request.InstallAgent {
		writeJSON(w, http.StatusCreated, map[string]any{"host": host, "ssh_test": inspection})
		return
	}

	installRoot := strings.TrimSpace(request.InstallRoot)
	if installRoot == "" {
		installRoot = "/opt/orbit-console"
	}
	fingerprint := inspection["fingerprint"]
	sshConnection.Fingerprint = fingerprint
	client, _, err := dialSSH(sshConnection, fingerprint)
	if err != nil {
		cleanupHost()
		writeError(w, http.StatusBadGateway, "agent installation failed: "+err.Error())
		return
	}
	defer client.Close()
	agentToken, err := s.rotateEnrollmentToken(host.ID)
	if err != nil {
		cleanupHost()
		writeError(w, http.StatusInternalServerError, "failed to create enrollment token")
		return
	}
	server := strings.TrimRight(s.cfg.PublicURL, "/")
	args := fmt.Sprintf(`bash "$tmp" --confirm-changes --server %s --token %s --install-root %s`,
		shellQuote(server), shellQuote(agentToken), shellQuote(installRoot)) + allowedRootArgs(roots)
	output, runErr := runRemoteAgentScript(r.Context(), client, server+"/install-agent.sh", args, sshConnection.SudoPassword, 5*time.Minute)
	if runErr != nil {
		cleanupHost()
		message := strings.TrimSpace(string(output))
		if message == "" {
			message = runErr.Error()
		}
		writeError(w, http.StatusBadGateway, "agent installation failed: "+message)
		return
	}
	credentialID := request.CredentialID
	if credentialID <= 0 && request.Password != "" {
		credential, credentialErr := s.createAutoSSHCredential(
			fmt.Sprintf("auto-%s@%s", sshConnection.Username, request.Address),
			sshConnection.Username, request.Password, sshConnection.SudoPassword, sshConnection.Port)
		if credentialErr != nil {
			if request.DeployWorker {
				writeError(w, http.StatusInternalServerError, "failed to save SSH credential for worker deployment")
				return
			}
			log.Printf("quick add host %d: failed to save SSH credential: %v", host.ID, credentialErr)
		} else {
			credentialID = credential.ID
		}
	}
	provisionRequest := sshConnection
	provisionRequest.CredentialID = credentialID
	provisionRequest.Fingerprint = fingerprint
	s.rememberProvision(host.ID, provisionRequest, installRoot)
	s.audit(user, r, "host.provision", "host", fmt.Sprint(host.ID), map[string]string{
		"name": host.Name, "address": request.Address, "changes_confirmed": "true",
	})
	host.EnrollmentToken = ""
	response := map[string]any{"host": host, "ssh_test": inspection, "agent_installed": true}
	if request.DeployWorker {
		worker, err := s.ensureHostWorker(host.ID, host.Name, workerPlatform)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "agent installed but failed to prepare worker record")
			return
		}
		workerToken, err := s.rotateWorkerEnrollmentToken(worker.ID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "agent installed but failed to create worker enrollment token")
			return
		}
		s.beginWorkerInstall(worker.ID)
		applyWorkerInstallStart(&worker)
		workerRequest := sshRequest{CredentialID: credentialID, Address: request.Address, Port: sshConnection.Port, Fingerprint: fingerprint}
		if err := s.applySSHCredential(&workerRequest); err != nil {
			writeError(w, http.StatusInternalServerError, "agent installed but failed to load SSH credential for worker")
			return
		}
		s.audit(user, r, "worker.provision_from_host", "worker", fmt.Sprint(worker.ID), map[string]any{
			"name": worker.Name, "host_id": host.ID, "address": request.Address, "platform": workerPlatform,
		})
		go s.installHostWorker(worker.ID, worker.Name, workerRequest, workerToken, "/opt/orbit-console", workerPlatform)
		response["worker"] = worker
	}
	writeJSON(w, http.StatusCreated, response)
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
	windowsCommand := fmt.Sprintf(`powershell -NoProfile -ExecutionPolicy Bypass -Command "& ([scriptblock]::Create((Invoke-RestMethod -UseBasicParsing -Uri %s))) -ConfirmChanges -Server %s -Token %s%s"`,
		powershellQuote(server+"/install-agent.ps1"), powershellQuote(server), powershellQuote(token), windowsRootArgs(roots))
	writeJSON(w, http.StatusOK, map[string]string{"server": server, "token": token, "command": command, "windows_command": windowsCommand})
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
		if strings.ContainsAny(root, "\r\n") {
			return nil, fmt.Errorf("allowed roots must not contain line breaks")
		}
		var normalized string
		if strings.HasPrefix(root, "/") {
			normalized = path.Clean(root)
			if normalized == "/" {
				return nil, fmt.Errorf("using the filesystem root is not allowed")
			}
		} else if isWindowsRoot(root) {
			var err error
			normalized, err = cleanWindowsRoot(root)
			if err != nil {
				return nil, err
			}
		} else {
			return nil, fmt.Errorf("allowed roots must be absolute Linux (/data) or Windows (D:\\data) paths")
		}
		if !seen[normalized] {
			seen[normalized] = true
			result = append(result, normalized)
		}
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("allowed_roots is required")
	}
	return result, nil
}

func isWindowsRoot(root string) bool {
	return len(root) >= 3 && isASCIILetter(root[0]) && root[1] == ':' && (root[2] == '\\' || root[2] == '/')
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// cleanWindowsRoot normalizes a drive-letter path to backslash form and
// rejects drive roots such as "D:\" or paths escaping the drive via "..".
func cleanWindowsRoot(root string) (string, error) {
	parts := strings.Split(strings.ReplaceAll(root, "/", "\\"), "\\")
	drive := strings.ToUpper(parts[0])
	stack := make([]string, 0, len(parts))
	for _, part := range parts[1:] {
		switch part {
		case "", ".":
		case "..":
			if len(stack) == 0 {
				return "", fmt.Errorf("allowed root %q escapes the drive", root)
			}
			stack = stack[:len(stack)-1]
		default:
			stack = append(stack, part)
		}
	}
	if len(stack) == 0 {
		return "", fmt.Errorf("using a drive root is not allowed: %q", root)
	}
	return drive + "\\" + strings.Join(stack, "\\"), nil
}

func isWindowsRootPath(root string) bool {
	return isWindowsRoot(strings.TrimSpace(root))
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func powershellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

func windowsRootArgs(roots []string) string {
	quoted := make([]string, 0, len(roots))
	for _, root := range roots {
		quoted = append(quoted, powershellQuote(root))
	}
	return " -AllowedRoot @(" + strings.Join(quoted, ",") + ")"
}
