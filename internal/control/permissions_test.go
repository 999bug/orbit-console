package control

import (
	"crypto/rand"
	"crypto/rsa"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"orbit-console/internal/shared"

	"golang.org/x/crypto/ssh"
)

func TestInstallCommandIncludesAllowedRoots(t *testing.T) {
	_, base, admin := newOptimizationServer(t)
	var host shared.Host
	requestJSON(t, admin, http.MethodPost, base+"/api/hosts", map[string]any{
		"name":          "acl-host",
		"allowed_roots": []string{"/data/with space", "/srv/quote'root"},
	}, &host, nil)

	var install struct {
		Server  string `json:"server"`
		Token   string `json:"token"`
		Command string `json:"command"`
	}
	requestJSON(t, admin, http.MethodGet, fmt.Sprintf("%s/api/hosts/%d/install-command?changes_confirmed=true", base, host.ID), nil, &install, nil)
	for _, expected := range []string{
		"--confirm-changes",
		"--allowed-root '/data/with space'",
		"--allowed-root '/srv/quote'\"'\"'root'",
	} {
		if !strings.Contains(install.Command, expected) {
			t.Fatalf("install command missing %q: %s", expected, install.Command)
		}
	}
}

func TestInstallCommandIncludesWindowsRoots(t *testing.T) {
	_, base, admin := newOptimizationServer(t)
	var host shared.Host
	requestJSON(t, admin, http.MethodPost, base+"/api/hosts", map[string]any{
		"name":          "windows-host",
		"allowed_roots": []string{`D:\data`, `E:/backup`},
	}, &host, nil)

	var install struct {
		WindowsCommand string `json:"windows_command"`
	}
	requestJSON(t, admin, http.MethodGet, fmt.Sprintf("%s/api/hosts/%d/install-command?changes_confirmed=true", base, host.ID), nil, &install, nil)
	for _, expected := range []string{
		"install-agent.ps1",
		"-ConfirmChanges",
		`-AllowedRoot @('D:\data','E:\backup')`,
	} {
		if !strings.Contains(install.WindowsCommand, expected) {
			t.Fatalf("windows install command missing %q: %s", expected, install.WindowsCommand)
		}
	}
}

func TestInstallCommandRequiresChangeConfirmation(t *testing.T) {
	_, base, admin := newOptimizationServer(t)
	var host shared.Host
	requestJSON(t, admin, http.MethodPost, base+"/api/hosts", map[string]any{
		"name":          "consent-host",
		"allowed_roots": []string{"/data/orbit-console"},
	}, &host, nil)

	response, body := doJSON(t, admin, http.MethodGet, fmt.Sprintf("%s/api/hosts/%d/install-command", base, host.ID), nil, nil)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("install command without confirmation status = %d: %s", response.StatusCode, body)
	}
	if !strings.Contains(string(body), "explicit confirmation") {
		t.Fatalf("install command missing confirmation error: %s", body)
	}
}

func TestUpgradeRequiresSavedProvisionInfo(t *testing.T) {
	_, base, admin := newOptimizationServer(t)
	host := createPermissionTestHost(t, base, admin)

	response, body := doJSON(t, admin, http.MethodPost, fmt.Sprintf("%s/api/hosts/%d/upgrade", base, host.ID), nil, nil)
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("upgrade without provision info status = %d: %s", response.StatusCode, body)
	}
	if !strings.Contains(string(body), "no saved SSH install info") {
		t.Fatalf("upgrade missing guidance error: %s", body)
	}
}

func TestProvisionStoresUpgradeInfoAndUpgradeReusesIt(t *testing.T) {
	sshServer := newCommandSSHServer(t)
	server, base, admin := newOptimizationServer(t)
	credential := createPermissionTestCredential(t, base, admin, sshServer.port, "saved-sudo")
	host := createPermissionTestHost(t, base, admin)
	fingerprint := permissionTestFingerprint(t, base, admin, host.ID, credential.ID, sshServer)

	response, body := doJSON(t, admin, http.MethodPost, fmt.Sprintf("%s/api/hosts/%d/provision", base, host.ID), map[string]any{
		"credential_id":     credential.ID,
		"address":           "127.0.0.1",
		"fingerprint":       fingerprint,
		"install_root":      "/opt/orbit-console",
		"changes_confirmed": true,
	}, nil)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("provision status = %d: %s", response.StatusCode, body)
	}
	nextSSHCommand(t, sshServer)

	var stored shared.Host
	requestJSON(t, admin, http.MethodGet, fmt.Sprintf("%s/api/hosts/%d", base, host.ID), nil, &stored, nil)
	if !stored.UpgradeReady {
		t.Fatal("provision did not mark the host as upgrade ready")
	}
	var storedRoot string
	if err := server.db.QueryRow(`SELECT provision_install_root FROM hosts WHERE id = ?`, host.ID).Scan(&storedRoot); err != nil || storedRoot != "/opt/orbit-console" {
		t.Fatalf("stored install root = %q, %v", storedRoot, err)
	}

	response, body = doJSON(t, admin, http.MethodPost, fmt.Sprintf("%s/api/hosts/%d/upgrade", base, host.ID), nil, nil)
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("upgrade status = %d: %s", response.StatusCode, body)
	}
	command := nextSSHCommand(t, sshServer)
	for _, expected := range []string{
		`bash "$tmp" --confirm-changes --server`,
		"--token 'fc_enroll_",
		"--install-root '/opt/orbit-console'",
		"--allowed-root '/data/acl test'",
		"--allowed-root '/srv/acl'",
	} {
		if !strings.Contains(command, expected) {
			t.Fatalf("upgrade command missing %q: %s", expected, command)
		}
	}
	for _, forbidden := range []string{"saved-password", "saved-sudo"} {
		if strings.Contains(command, forbidden) {
			t.Fatalf("upgrade command exposed %q: %s", forbidden, command)
		}
	}
	var auditDetail string
	if err := server.db.QueryRow(`SELECT detail FROM audit_logs WHERE action = 'host.upgrade'`).Scan(&auditDetail); err != nil {
		t.Fatalf("upgrade was not audited: %v", err)
	}
	upgraded := waitHostUpgradeState(t, server, host.ID, "upgraded")
	if upgraded.UpgradeError != "" {
		t.Fatalf("upgrade error = %q, want empty", upgraded.UpgradeError)
	}
}

func TestUpgradeRejectsConcurrentRun(t *testing.T) {
	server, base, admin := newOptimizationServer(t)
	host := createPermissionTestHost(t, base, admin)
	if _, err := server.db.Exec(`UPDATE hosts SET upgrade_state = 'upgrading' WHERE id = ?`, host.ID); err != nil {
		t.Fatal(err)
	}
	response, body := doJSON(t, admin, http.MethodPost, fmt.Sprintf("%s/api/hosts/%d/upgrade", base, host.ID), nil, nil)
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("concurrent upgrade status = %d: %s", response.StatusCode, body)
	}
	if !strings.Contains(string(body), "already running") {
		t.Fatalf("concurrent upgrade missing error: %s", body)
	}
}

func waitHostUpgradeState(t *testing.T, server *Server, hostID int64, state string) shared.Host {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	var host shared.Host
	var err error
	for time.Now().Before(deadline) {
		host, err = server.hostByID(hostID)
		if err == nil && host.UpgradeState == state {
			return host
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("host %d upgrade state = %q (err %v), want %q", hostID, host.UpgradeState, err, state)
	return host
}

func TestInstallAgentScriptConfiguresACL(t *testing.T) {
	script := string(installAgentScript)
	for _, expected := range []string{
		"--confirm-changes",
		"CHANGES_CONFIRMED=true",
		"target machine changes require explicit confirmation; re-run with --confirm-changes",
		"--permissions-only",
		"--allowed-root",
		`if ! setfacl -R -P -m "u:${SERVICE_USER}:rwX" -- "$root"; then`,
		`if ! find -P "$root" -type d -exec setfacl -m "d:u:${SERVICE_USER}:rwx" -- {} +; then`,
		"warning: failed to update ACLs for one or more entries under",
		"warning: failed to set default ACLs for one or more directories under",
		"Agent directory permissions updated with warnings",
		"Configured ACL access for ${#ALLOWED_ROOTS[@]} allowed root(s) with warnings",
		"ensure_setfacl",
		"resolve_setfacl",
		"apt-get install -y -qq acl",
		"dnf install -y acl",
		"yum install -y acl",
		"microdnf install -y acl",
		"zypper --non-interactive install acl",
		"apk add --no-cache acl",
		"setfacl is required; install the acl package and retry",
		"User=$SERVICE_USER",
		"NoNewPrivileges=true",
	} {
		if !strings.Contains(script, expected) {
			t.Fatalf("installer missing %q", expected)
		}
	}
}

func TestProvisionPassesAllowedRoots(t *testing.T) {
	sshServer := newCommandSSHServer(t)
	server, base, admin := newOptimizationServer(t)
	credential := createPermissionTestCredential(t, base, admin, sshServer.port, "")
	host := createPermissionTestHost(t, base, admin)
	fingerprint := permissionTestFingerprint(t, base, admin, host.ID, credential.ID, sshServer)

	response, body := doJSON(t, admin, http.MethodPost, fmt.Sprintf("%s/api/hosts/%d/provision", base, host.ID), map[string]any{
		"credential_id":     credential.ID,
		"address":           "127.0.0.1",
		"fingerprint":       fingerprint,
		"install_root":      "/opt/orbit-console",
		"changes_confirmed": true,
	}, nil)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("provision status = %d: %s", response.StatusCode, body)
	}
	command := nextSSHCommand(t, sshServer)
	for _, expected := range []string{
		`bash "$tmp" --confirm-changes --server`,
		"--token 'fc_enroll_",
		"--install-root '/opt/orbit-console'",
		"--allowed-root '/data/acl test'",
		"--allowed-root '/srv/acl'",
	} {
		if !strings.Contains(command, expected) {
			t.Fatalf("provision command missing %q: %s", expected, command)
		}
	}
	var tokenHash string
	if err := server.db.QueryRow(`SELECT enrollment_token_hash FROM hosts WHERE id = ?`, host.ID).Scan(&tokenHash); err != nil || tokenHash == "" {
		t.Fatalf("provision did not store enrollment token hash: %q, %v", tokenHash, err)
	}
}

func TestProvisionRequiresChangeConfirmation(t *testing.T) {
	server, base, admin := newOptimizationServer(t)
	host := createPermissionTestHost(t, base, admin)
	var tokenBefore string
	if err := server.db.QueryRow(`SELECT enrollment_token_hash FROM hosts WHERE id = ?`, host.ID).Scan(&tokenBefore); err != nil {
		t.Fatal(err)
	}

	response, body := doJSON(t, admin, http.MethodPost, fmt.Sprintf("%s/api/hosts/%d/provision", base, host.ID), map[string]any{
		"address":     "127.0.0.1",
		"fingerprint": "confirmed",
	}, nil)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("provision without confirmation status = %d: %s", response.StatusCode, body)
	}
	if !strings.Contains(string(body), "explicit confirmation") {
		t.Fatalf("provision missing confirmation error: %s", body)
	}
	var tokenAfter string
	if err := server.db.QueryRow(`SELECT enrollment_token_hash FROM hosts WHERE id = ?`, host.ID).Scan(&tokenAfter); err != nil {
		t.Fatal(err)
	}
	if tokenAfter != tokenBefore {
		t.Fatal("unconfirmed provision rotated the enrollment token")
	}
}

func TestRepairPermissionsRequiresFingerprintAndPreservesEnrollmentToken(t *testing.T) {
	sshServer := newCommandSSHServer(t)
	server, base, admin := newOptimizationServer(t)
	credential := createPermissionTestCredential(t, base, admin, sshServer.port, "saved-sudo")
	host := createPermissionTestHost(t, base, admin)
	fingerprint := permissionTestFingerprint(t, base, admin, host.ID, credential.ID, sshServer)

	var tokenBefore string
	if err := server.db.QueryRow(`SELECT enrollment_token_hash FROM hosts WHERE id = ?`, host.ID).Scan(&tokenBefore); err != nil {
		t.Fatal(err)
	}
	viewer := optimizationViewerClient(t, server)
	response, body := doJSON(t, viewer, http.MethodPost, fmt.Sprintf("%s/api/hosts/%d/repair-permissions", base, host.ID), map[string]any{
		"credential_id": credential.ID,
		"address":       "127.0.0.1",
		"fingerprint":   fingerprint,
	}, nil)
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer repair status = %d, want 403: %s", response.StatusCode, body)
	}

	response, body = doJSON(t, admin, http.MethodPost, fmt.Sprintf("%s/api/hosts/%d/repair-permissions", base, host.ID), map[string]any{
		"credential_id": credential.ID,
		"address":       "127.0.0.1",
	}, nil)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("repair without fingerprint status = %d, want 400: %s", response.StatusCode, body)
	}

	response, body = doJSON(t, admin, http.MethodPost, fmt.Sprintf("%s/api/hosts/%d/repair-permissions", base, host.ID), map[string]any{
		"credential_id": credential.ID,
		"address":       "127.0.0.1",
		"fingerprint":   fingerprint,
	}, nil)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("repair without confirmation status = %d: %s", response.StatusCode, body)
	}
	if !strings.Contains(string(body), "explicit confirmation") {
		t.Fatalf("repair missing confirmation error: %s", body)
	}

	response, body = doJSON(t, admin, http.MethodPost, fmt.Sprintf("%s/api/hosts/%d/repair-permissions", base, host.ID), map[string]any{
		"credential_id":     credential.ID,
		"address":           "127.0.0.1",
		"fingerprint":       fingerprint,
		"changes_confirmed": true,
	}, nil)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("repair status = %d: %s", response.StatusCode, body)
	}
	command := nextSSHCommand(t, sshServer)
	for _, expected := range []string{
		`bash "$tmp" --confirm-changes --permissions-only`,
		"--allowed-root '/data/acl test'",
		"--allowed-root '/srv/acl'",
	} {
		if !strings.Contains(command, expected) {
			t.Fatalf("repair command missing %q: %s", expected, command)
		}
	}
	for _, forbidden := range []string{"--token", "--server", "saved-password", "saved-sudo"} {
		if strings.Contains(command, forbidden) {
			t.Fatalf("repair command exposed or included %q: %s", forbidden, command)
		}
	}

	var tokenAfter string
	if err := server.db.QueryRow(`SELECT enrollment_token_hash FROM hosts WHERE id = ?`, host.ID).Scan(&tokenAfter); err != nil {
		t.Fatal(err)
	}
	if tokenAfter != tokenBefore {
		t.Fatal("permission repair rotated the enrollment token")
	}
	var auditDetail string
	if err := server.db.QueryRow(`SELECT detail FROM audit_logs WHERE action = 'host.repair_permissions'`).Scan(&auditDetail); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(auditDetail, "saved-password") || strings.Contains(auditDetail, "saved-sudo") {
		t.Fatalf("permission repair audit exposed credentials: %s", auditDetail)
	}
	if !strings.Contains(auditDetail, "changes_confirmed") {
		t.Fatalf("permission repair audit missing confirmation: %s", auditDetail)
	}
}

func createPermissionTestCredential(t *testing.T, base string, admin *http.Client, port int, sudoPassword string) sshCredential {
	t.Helper()
	var credential sshCredential
	requestJSON(t, admin, http.MethodPost, base+"/api/ssh-credentials", map[string]any{
		"name":          "permission-test",
		"username":      "saved-user",
		"password":      "saved-password",
		"sudo_password": sudoPassword,
		"port":          port,
	}, &credential, nil)
	return credential
}

func createPermissionTestHost(t *testing.T, base string, admin *http.Client) shared.Host {
	t.Helper()
	var host shared.Host
	requestJSON(t, admin, http.MethodPost, base+"/api/hosts", map[string]any{
		"name":          "permission-host",
		"allowed_roots": []string{"/data/acl test", "/srv/acl"},
	}, &host, nil)
	return host
}

func permissionTestFingerprint(t *testing.T, base string, admin *http.Client, hostID, credentialID int64, sshServer *commandSSHServer) string {
	t.Helper()
	var result struct {
		Fingerprint string `json:"fingerprint"`
	}
	requestJSON(t, admin, http.MethodPost, fmt.Sprintf("%s/api/hosts/%d/ssh-test", base, hostID), map[string]any{
		"credential_id": credentialID,
		"address":       "127.0.0.1",
	}, &result, nil)
	if result.Fingerprint != sshServer.fingerprint {
		t.Fatalf("fingerprint = %q, want %q", result.Fingerprint, sshServer.fingerprint)
	}
	nextSSHCommand(t, sshServer)
	return result.Fingerprint
}

func nextSSHCommand(t *testing.T, server *commandSSHServer) string {
	t.Helper()
	select {
	case command := <-server.commands:
		return command
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for SSH command")
		return ""
	}
}

type commandSSHServer struct {
	port        int
	fingerprint string
	listener    net.Listener
	commands    chan string
	onCommand   func(string) error
	done        chan struct{}
}

func newCommandSSHServer(t *testing.T) *commandSSHServer {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	config := &ssh.ServerConfig{
		PasswordCallback: func(connection ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if connection.User() != "saved-user" || string(password) != "saved-password" {
				return nil, fmt.Errorf("invalid credentials")
			}
			return nil, nil
		},
	}
	config.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &commandSSHServer{
		port:        listener.Addr().(*net.TCPAddr).Port,
		fingerprint: ssh.FingerprintSHA256(signer.PublicKey()),
		listener:    listener,
		commands:    make(chan string, 8),
		done:        make(chan struct{}),
	}
	go server.serve(config)
	t.Cleanup(func() {
		server.listener.Close()
		select {
		case <-server.done:
		case <-time.After(3 * time.Second):
			t.Error("SSH test server did not stop")
		}
	})
	return server
}

func (server *commandSSHServer) serve(config *ssh.ServerConfig) {
	defer close(server.done)
	var connections sync.WaitGroup
	defer connections.Wait()
	for {
		connection, err := server.listener.Accept()
		if err != nil {
			return
		}
		connections.Add(1)
		go func() {
			defer connections.Done()
			server.handleConnection(connection, config)
		}()
	}
}

func (server *commandSSHServer) handleConnection(connection net.Conn, config *ssh.ServerConfig) {
	defer connection.Close()
	sshConnection, channels, requests, err := ssh.NewServerConn(connection, config)
	if err != nil {
		return
	}
	defer sshConnection.Close()
	go ssh.DiscardRequests(requests)
	for newChannel := range channels {
		if newChannel.ChannelType() != "session" {
			_ = newChannel.Reject(ssh.UnknownChannelType, "session channels only")
			continue
		}
		channel, requests, err := newChannel.Accept()
		if err != nil {
			return
		}
	requestLoop:
		for request := range requests {
			if request.Type != "exec" {
				_ = request.Reply(false, nil)
				continue
			}
			var payload struct {
				Command string
			}
			if err := ssh.Unmarshal(request.Payload, &payload); err != nil {
				_ = request.Reply(false, nil)
				_ = channel.Close()
				return
			}
			server.commands <- payload.Command
			_ = request.Reply(true, nil)
			if server.onCommand != nil {
				if err := server.onCommand(payload.Command); err != nil {
					_, _ = io.WriteString(channel, err.Error())
					_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{1}))
					_ = channel.Close()
					break requestLoop
				}
			}
			_, _ = io.WriteString(channel, "Linux\nx86_64\nquick-host\n")
			_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
			_ = channel.Close()
			break requestLoop
		}
	}
}
