package control

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"orbit-console/internal/shared"
)

type sshRequest struct {
	CredentialID         int64  `json:"credential_id,omitempty"`
	Address              string `json:"address"`
	Port                 int    `json:"port"`
	Username             string `json:"username"`
	Password             string `json:"password"`
	PrivateKey           string `json:"private_key"`
	PrivateKeyPassphrase string `json:"private_key_passphrase"`
	Fingerprint          string `json:"fingerprint"`
	SudoPassword         string `json:"sudo_password"`
	InstallRoot          string `json:"install_root"`
	Platform             string `json:"platform,omitempty"`
	ChangesConfirmed     bool   `json:"changes_confirmed"`
}

func (s *Server) handleSSHTest(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r, "admin"); !ok {
		return
	}
	if _, err := s.hostByID(pathID(r, "id")); err != nil {
		writeError(w, http.StatusNotFound, "host not found")
		return
	}
	s.testSSHConnection(w, r)
}

func (s *Server) handleGenericSSHTest(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r, "admin"); !ok {
		return
	}
	s.testSSHConnection(w, r)
}

func (s *Server) testSSHConnection(w http.ResponseWriter, r *http.Request) {
	var request sshRequest
	if err := readJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if err := s.applySSHCredential(&request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	response, err := inspectSSH(r.Context(), request)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) handleProvision(w http.ResponseWriter, r *http.Request) {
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
	client, _, err := dialSSH(request, request.Fingerprint)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	defer client.Close()
	roots, err := normalizeRoots(host.AllowedRoots)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "host has invalid allowed roots")
		return
	}
	if err := ensureLinuxRoots(roots); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	token, err := s.rotateEnrollmentToken(hostID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create enrollment token")
		return
	}
	server := strings.TrimRight(s.cfg.PublicURL, "/")
	scriptURL := server + "/install-agent.sh"
	installRoot := request.InstallRoot
	if installRoot == "" {
		installRoot = "/usr/local"
	}
	args := fmt.Sprintf(`bash "$tmp" --confirm-changes --server %s --token %s --install-root %s`, shellQuote(server), shellQuote(token), shellQuote(installRoot)) + allowedRootArgs(roots)
	output, runErr := runRemoteAgentScript(r.Context(), client, scriptURL, args, request.SudoPassword, 5*time.Minute)
	if runErr != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("agent installation failed: %s", strings.TrimSpace(string(output))))
		return
	}
	s.rememberProvision(hostID, request, installRoot)
	s.audit(user, r, "host.provision", "host", fmt.Sprint(hostID), map[string]string{"name": host.Name, "address": request.Address, "changes_confirmed": "true"})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "output": string(output), "enrollment_token": token})
}

func (s *Server) rememberProvision(hostID int64, request sshRequest, installRoot string) {
	port := request.Port
	if port <= 0 {
		port = 22
	}
	now := time.Now().UTC()
	var err error
	if installRoot == "" {
		if request.CredentialID > 0 {
			_, err = s.db.Exec(`UPDATE hosts SET provision_credential_id = ?, provision_address = ?, provision_port = ?, provision_fingerprint = ?, updated_at = ? WHERE id = ?`,
				request.CredentialID, request.Address, port, request.Fingerprint, now, hostID)
		} else {
			_, err = s.db.Exec(`UPDATE hosts SET provision_address = ?, provision_port = ?, provision_fingerprint = ?, updated_at = ? WHERE id = ?`,
				request.Address, port, request.Fingerprint, now, hostID)
		}
	} else {
		_, err = s.db.Exec(`UPDATE hosts SET provision_credential_id = ?, provision_address = ?, provision_port = ?, provision_fingerprint = ?, provision_install_root = ?, updated_at = ? WHERE id = ?`,
			request.CredentialID, request.Address, port, request.Fingerprint, installRoot, now, hostID)
	}
	if err != nil {
		log.Printf("remember provision info for host %d: %v", hostID, err)
	}
}

func (s *Server) handleUpgrade(w http.ResponseWriter, r *http.Request) {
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
	if host.UpgradeState == "upgrading" {
		writeError(w, http.StatusConflict, "an agent upgrade is already running for this host")
		return
	}
	var credentialID int64
	var port int
	var address, fingerprint, installRoot string
	err = s.db.QueryRow(`SELECT provision_credential_id, provision_address, provision_port, provision_fingerprint, provision_install_root FROM hosts WHERE id = ?`, hostID).
		Scan(&credentialID, &address, &port, &fingerprint, &installRoot)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load provision info")
		return
	}
	if credentialID <= 0 || address == "" || installRoot == "" {
		writeError(w, http.StatusConflict, "host has no saved SSH install info; run a SSH install from the enrollment drawer first")
		return
	}
	roots, err := normalizeRoots(host.AllowedRoots)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "host has invalid allowed roots")
		return
	}
	if err := ensureLinuxRoots(roots); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	request := sshRequest{CredentialID: credentialID, Address: address, Port: port, Fingerprint: fingerprint}
	if err := s.applySSHCredential(&request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	token, err := s.rotateEnrollmentToken(hostID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create enrollment token")
		return
	}
	s.setHostUpgradeState(hostID, "upgrading", "")
	host.UpgradeState = "upgrading"
	host.UpgradeError = ""
	s.audit(user, r, "host.upgrade", "host", fmt.Sprint(hostID), map[string]string{"name": host.Name, "address": address, "install_root": installRoot})
	go s.upgradeHostAgent(host, request, token, installRoot)
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "host": host})
}

func (s *Server) upgradeHostAgent(host shared.Host, request sshRequest, token, installRoot string) {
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
		roots, rootsErr := normalizeRoots(host.AllowedRoots)
		if rootsErr != nil {
			err = rootsErr
		} else {
			args := fmt.Sprintf(`bash "$tmp" --confirm-changes --server %s --token %s --install-root %s`, shellQuote(server), shellQuote(token), shellQuote(installRoot)) + allowedRootArgs(roots)
			output, runErr := runRemoteAgentScript(ctx, client, server+"/install-agent.sh", args, request.SudoPassword, 5*time.Minute)
			if runErr != nil {
				err = fmt.Errorf("%s", strings.TrimSpace(redact(string(output))))
				if err.Error() == "" {
					err = runErr
				}
			}
		}
	}
	if err != nil {
		log.Printf("background agent upgrade for host %d failed: %v", host.ID, err)
		s.setHostUpgradeState(host.ID, "failed", truncate(redact(err.Error()), 1000))
		return
	}
	s.setHostUpgradeState(host.ID, "upgraded", "")
}

func (s *Server) setHostUpgradeState(hostID int64, state, message string) {
	if _, err := s.db.Exec(`UPDATE hosts SET upgrade_state = ?, upgrade_error = ?, updated_at = ? WHERE id = ?`,
		state, message, time.Now().UTC(), hostID); err != nil {
		log.Printf("update host %d upgrade state: %v", hostID, err)
	}
}

func (s *Server) handleRepairPermissions(w http.ResponseWriter, r *http.Request) {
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
	roots, err := normalizeRoots(host.AllowedRoots)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "host has invalid allowed roots")
		return
	}
	if err := ensureLinuxRoots(roots); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	client, _, err := dialSSH(request, request.Fingerprint)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	defer client.Close()
	server := strings.TrimRight(s.cfg.PublicURL, "/")
	args := `bash "$tmp" --confirm-changes --permissions-only` + allowedRootArgs(roots)
	output, runErr := runRemoteAgentScript(r.Context(), client, server+"/install-agent.sh", args, request.SudoPassword, 5*time.Minute)
	if runErr != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("permission repair failed: %s", strings.TrimSpace(string(output))))
		return
	}
	s.rememberProvision(hostID, request, "")
	s.audit(user, r, "host.repair_permissions", "host", fmt.Sprint(hostID), map[string]string{"name": host.Name, "address": request.Address, "changes_confirmed": "true"})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "output": string(output)})
}

func allowedRootArgs(roots []string) string {
	var args strings.Builder
	for _, root := range roots {
		args.WriteString(" --allowed-root ")
		args.WriteString(shellQuote(root))
	}
	return args.String()
}

func ensureLinuxRoots(roots []string) error {
	for _, root := range roots {
		if isWindowsRootPath(root) {
			return fmt.Errorf("SSH installation supports Linux targets only; use the Windows install command instead")
		}
	}
	return nil
}

func runRemoteAgentScript(parent context.Context, client *ssh.Client, scriptURL, args, sudoPassword string, timeout time.Duration) ([]byte, error) {
	remoteCommand := fmt.Sprintf(`set -e
tmp="$(mktemp)"
trap 'rm -f "$tmp"' EXIT
curl --fail --location --silent --show-error %s -o "$tmp"
chmod 0700 "$tmp"
`, shellQuote(scriptURL))
	if sudoPassword != "" {
		encoded := base64.StdEncoding.EncodeToString([]byte(sudoPassword))
		remoteCommand += fmt.Sprintf(`printf '%%s' %s | base64 -d | sudo -S -p '' %s`, shellQuote(encoded), args)
	} else {
		remoteCommand += fmt.Sprintf(`if [ "$(id -u)" -eq 0 ]; then %s; else sudo -n %s; fi`, args, args)
	}
	return runSSHCommand(parent, client, remoteCommand, timeout)
}

func (s *Server) applySSHCredential(request *sshRequest) error {
	if request.CredentialID <= 0 {
		return nil
	}
	credential, err := s.credentialByID(request.CredentialID)
	if err != nil {
		return fmt.Errorf("failed to load SSH credential")
	}
	request.Username = credential.Username
	request.Password = credential.Password
	request.SudoPassword = credential.SudoPassword
	request.PrivateKey = ""
	request.PrivateKeyPassphrase = ""
	if request.Port <= 0 {
		request.Port = credential.Port
	}
	return nil
}

func inspectSSH(parent context.Context, request sshRequest) (map[string]string, error) {
	client, fingerprint, err := dialSSH(request, "")
	if err != nil {
		return nil, err
	}
	defer client.Close()
	output, err := runSSHCommand(parent, client, "printf '%s\\n' \"$(uname -s)\" \"$(uname -m)\" \"$(hostname)\"", 30*time.Second)
	if err != nil {
		return nil, fmt.Errorf("SSH connected but remote command failed")
	}
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	response := map[string]string{"fingerprint": fingerprint, "os": "linux", "arch": "unknown", "hostname": ""}
	if len(lines) > 0 {
		response["os"] = strings.ToLower(lines[0])
	}
	if len(lines) > 1 {
		response["arch"] = lines[1]
	}
	if len(lines) > 2 {
		response["hostname"] = lines[2]
	}
	return response, nil
}

func runSSHCommand(parent context.Context, client *ssh.Client, command string, timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	session, err := client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("failed to create SSH session: %w", err)
	}
	// Stdout and Stderr are copied concurrently and must not share a bytes.Buffer.
	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr
	if err := session.Start(command); err != nil {
		session.Close()
		return nil, fmt.Errorf("failed to start SSH command: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- session.Wait() }()
	select {
	case err := <-done:
		output := make([]byte, 0, stdout.Len()+stderr.Len())
		output = append(output, stdout.Bytes()...)
		output = append(output, stderr.Bytes()...)
		return output, err
	case <-ctx.Done():
		_ = session.Close()
		<-done
		return nil, fmt.Errorf("SSH command timed out: %w", ctx.Err())
	}
}

func dialSSH(request sshRequest, expectedFingerprint string) (*ssh.Client, string, error) {
	if strings.TrimSpace(request.Address) == "" || strings.TrimSpace(request.Username) == "" {
		return nil, "", fmt.Errorf("address and username are required")
	}
	if request.Port <= 0 {
		request.Port = 22
	}
	auth := make([]ssh.AuthMethod, 0, 2)
	if request.Password != "" {
		auth = append(auth, ssh.Password(request.Password))
	}
	if strings.TrimSpace(request.PrivateKey) != "" {
		var signer ssh.Signer
		var err error
		if request.PrivateKeyPassphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(request.PrivateKey), []byte(request.PrivateKeyPassphrase))
		} else {
			signer, err = ssh.ParsePrivateKey([]byte(request.PrivateKey))
		}
		if err != nil {
			return nil, "", fmt.Errorf("invalid private key")
		}
		auth = append(auth, ssh.PublicKeys(signer))
	}
	if len(auth) == 0 {
		return nil, "", fmt.Errorf("password or private key is required")
	}
	fingerprint := ""
	config := &ssh.ClientConfig{
		User:    request.Username,
		Auth:    auth,
		Timeout: 10 * time.Second,
		HostKeyCallback: func(hostname string, remote net.Addr, key ssh.PublicKey) error {
			sum := sha256.Sum256(key.Marshal())
			fingerprint = "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:])
			if expectedFingerprint != "" && fingerprint != expectedFingerprint {
				return fmt.Errorf("host key fingerprint mismatch")
			}
			return nil
		},
	}
	address := net.JoinHostPort(strings.Trim(request.Address, "[]"), fmt.Sprint(request.Port))
	client, err := ssh.Dial("tcp", address, config)
	if err != nil {
		return nil, "", fmt.Errorf("SSH connection failed: %w", err)
	}
	return client, fingerprint, nil
}
