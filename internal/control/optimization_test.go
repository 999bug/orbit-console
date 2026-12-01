package control

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"orbit-console/internal/shared"

	"golang.org/x/crypto/ssh"
)

func TestCredentialEncryptionRoundTripAndTamperRejection(t *testing.T) {
	server := &Server{jwtSecret: "credential-test-secret"}
	for _, plaintext := range []string{"", "saved-password", "密码-with-symbols-!@#"} {
		ciphertext, err := server.encryptCredentialSecret(plaintext)
		if err != nil {
			t.Fatal(err)
		}
		if plaintext != "" && bytes.Contains(ciphertext, []byte(plaintext)) {
			t.Fatal("credential ciphertext contains plaintext")
		}
		decrypted, err := server.decryptCredentialSecret(ciphertext)
		if err != nil || decrypted != plaintext {
			t.Fatalf("round trip = %q, %v; want %q", decrypted, err, plaintext)
		}
		tampered := append([]byte(nil), ciphertext...)
		tampered[len(tampered)-1] ^= 0xff
		if _, err := server.decryptCredentialSecret(tampered); err == nil {
			t.Fatal("tampered ciphertext was accepted")
		}
	}
	if _, err := server.decryptCredentialSecret([]byte{1, 2, 3}); err == nil {
		t.Fatal("short ciphertext was accepted")
	}
	wrongKey := &Server{jwtSecret: "different-secret"}
	ciphertext, err := server.encryptCredentialSecret("secret")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wrongKey.decryptCredentialSecret(ciphertext); err == nil {
		t.Fatal("ciphertext decrypted with a different key")
	}
}

func TestSSHCredentialAPIProtectsSecretsAndRequiresAdmin(t *testing.T) {
	server, base, admin := newOptimizationServer(t)
	_ = admin
	requestJSON(t, admin, http.MethodPost, base+"/api/ssh-credentials", map[string]any{
		"name": "saved-host", "username": "saved-user", "password": "saved-password", "sudo_password": "saved-sudo", "port": 2222,
	}, nil, nil)

	response, body := doJSON(t, admin, http.MethodGet, base+"/api/ssh-credentials", nil, nil)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("list credentials status = %d: %s", response.StatusCode, body)
	}
	var credentials []map[string]any
	if err := json.Unmarshal(body, &credentials); err != nil {
		t.Fatal(err)
	}
	if len(credentials) != 1 || credentials[0]["username"] != "saved-user" || credentials[0]["port"] != float64(2222) {
		t.Fatalf("unexpected credential metadata: %s", body)
	}
	for _, forbidden := range []string{"password", "sudo_password", "password_ciphertext", "sudo_password_ciphertext"} {
		if _, exists := credentials[0][forbidden]; exists {
			t.Fatalf("credential response exposed %s: %s", forbidden, body)
		}
	}
	if bytes.Contains(body, []byte("saved-password")) || bytes.Contains(body, []byte("saved-sudo")) {
		t.Fatalf("credential response exposed plaintext: %s", body)
	}

	credential, err := server.credentialByID(1)
	if err != nil || credential.Password != "saved-password" || credential.SudoPassword != "saved-sudo" {
		t.Fatalf("credential decryption failed: %+v, %v", credential, err)
	}
	var auditDetail string
	if err := server.db.QueryRow(`SELECT detail FROM audit_logs WHERE action = 'ssh_credential.create'`).Scan(&auditDetail); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(auditDetail, "saved-password") || strings.Contains(auditDetail, "saved-sudo") {
		t.Fatalf("credential audit exposed plaintext: %s", auditDetail)
	}

	response, _ = doJSON(t, admin, http.MethodPost, base+"/api/ssh-credentials", map[string]any{
		"name": "saved-host", "username": "saved-user", "password": "another-password",
	}, nil)
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate credential status = %d, want 409", response.StatusCode)
	}

	response, _ = doJSON(t, &http.Client{}, http.MethodGet, base+"/api/ssh-credentials", nil, nil)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated credential status = %d, want 401", response.StatusCode)
	}

	viewer := optimizationViewerClient(t, server)
	for _, request := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, base + "/api/ssh-credentials", nil},
		{http.MethodPost, base + "/api/ssh-credentials", map[string]any{"name": "viewer", "username": "viewer", "password": "secret"}},
		{http.MethodPost, base + "/api/hosts/quick-add", map[string]any{"credential_id": 1, "address": "127.0.0.1", "allowed_roots": []string{"/data"}}},
	} {
		response, body := doJSON(t, viewer, request.method, request.path, request.body, nil)
		if response.StatusCode != http.StatusForbidden {
			t.Fatalf("viewer %s %s status = %d, want 403: %s", request.method, request.path, response.StatusCode, body)
		}
	}
}

func TestQuickAddWithSavedCredential(t *testing.T) {
	sshServer := newQuickAddSSHServer(t)
	server, base, admin := newOptimizationServer(t)

	var credential sshCredential
	requestJSON(t, admin, http.MethodPost, base+"/api/ssh-credentials", map[string]any{
		"name": "quick-add", "username": "saved-user", "password": "saved-password", "port": sshServer.port,
	}, &credential, nil)

	response, body := doJSON(t, admin, http.MethodPost, base+"/api/hosts/quick-add", map[string]any{
		"credential_id": credential.ID,
		"address":       "127.0.0.1",
		"allowed_roots": []string{"/data/quick-add/", "/data/quick-add", "/srv/test"},
	}, nil)
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("quick add status = %d: %s", response.StatusCode, body)
	}
	var result struct {
		Host    shared.Host       `json:"host"`
		SSHTest map[string]string `json:"ssh_test"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatal(err)
	}
	if result.Host.Name != "quick-host" || result.Host.EnrollmentToken == "" {
		t.Fatalf("unexpected quick-add host: %+v; response=%s", result.Host, body)
	}
	if len(result.Host.AllowedRoots) != 2 || result.Host.AllowedRoots[0] != "/data/quick-add" || result.Host.AllowedRoots[1] != "/srv/test" {
		t.Fatalf("unexpected roots: %v", result.Host.AllowedRoots)
	}
	if result.SSHTest["hostname"] != "quick-host" || result.SSHTest["os"] != "linux" || result.SSHTest["arch"] != "x86_64" || result.SSHTest["fingerprint"] != sshServer.fingerprint {
		t.Fatalf("unexpected SSH inspection: %+v", result.SSHTest)
	}

	var hostCount int
	if err := server.db.QueryRow(`SELECT COUNT(*) FROM hosts`).Scan(&hostCount); err != nil || hostCount != 1 {
		t.Fatalf("host count = %d, %v", hostCount, err)
	}

	response, body = doJSON(t, admin, http.MethodPost, base+"/api/hosts/quick-add", map[string]any{
		"credential_id": 99999,
		"address":       "127.0.0.1",
		"allowed_roots": []string{"/data"},
	}, nil)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing credential status = %d: %s", response.StatusCode, body)
	}
	if err := server.db.QueryRow(`SELECT COUNT(*) FROM hosts`).Scan(&hostCount); err != nil || hostCount != 1 {
		t.Fatalf("failed quick add created a host: count = %d, %v", hostCount, err)
	}

	response, _ = doJSON(t, admin, http.MethodPost, base+"/api/hosts/quick-add", map[string]any{
		"address": "127.0.0.1", "allowed_roots": []string{"/data"},
	}, nil)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("quick add without credential status = %d, want 400", response.StatusCode)
	}
}

func TestApplySavedSSHCredential(t *testing.T) {
	server, _, _ := newOptimizationServer(t)
	password, err := server.encryptCredentialSecret("saved-password")
	if err != nil {
		t.Fatal(err)
	}
	sudo, err := server.encryptCredentialSecret("saved-sudo")
	if err != nil {
		t.Fatal(err)
	}
	result, err := server.db.Exec(`INSERT INTO ssh_credentials(name, username, password_ciphertext, sudo_password_ciphertext, port) VALUES('saved', 'saved-user', ?, ?, 2222)`, password, sudo)
	if err != nil {
		t.Fatal(err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	request := sshRequest{
		CredentialID: id, Address: "127.0.0.1", Username: "wrong-user", Password: "wrong-password",
		PrivateKey: "raw-key", PrivateKeyPassphrase: "raw-passphrase", SudoPassword: "wrong-sudo",
	}
	if err := server.applySSHCredential(&request); err != nil {
		t.Fatal(err)
	}
	if request.Username != "saved-user" || request.Password != "saved-password" || request.SudoPassword != "saved-sudo" || request.Port != 2222 {
		t.Fatalf("saved credential was not applied: %+v", request)
	}
	if request.PrivateKey != "" || request.PrivateKeyPassphrase != "" {
		t.Fatalf("raw private key fields were not cleared: %+v", request)
	}
	request.Port = 2200
	if err := server.applySSHCredential(&request); err != nil {
		t.Fatal(err)
	}
	if request.Port != 2200 {
		t.Fatalf("explicit SSH port was overwritten: %d", request.Port)
	}
}

func TestDashboardUsesHostStatusAndCalendarDay(t *testing.T) {
	previousLocal := time.Local
	time.Local = time.UTC
	t.Cleanup(func() { time.Local = previousLocal })

	server, base, admin := newOptimizationServer(t)
	now := time.Now().UTC()
	localNow := time.Now()
	dayStart := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, localNow.Location()).UTC()

	hosts := make([]shared.Host, 0, 3)
	for _, name := range []string{"pending", "online", "offline"} {
		var host shared.Host
		requestJSON(t, admin, http.MethodPost, base+"/api/hosts", map[string]any{"name": name, "allowed_roots": []string{"/data"}}, &host, nil)
		hosts = append(hosts, host)
	}
	if _, err := server.db.Exec(`UPDATE hosts SET agent_token_hash = ?, last_seen_at = ?, status = 'pending' WHERE id = ?`, "online-hash", now, hosts[1].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := server.db.Exec(`UPDATE hosts SET agent_token_hash = ?, last_seen_at = ?, status = 'online' WHERE id = ?`, "offline-hash", now.Add(-2*time.Minute), hosts[2].ID); err != nil {
		t.Fatal(err)
	}
	for _, task := range []struct {
		name    string
		enabled int
	}{{"enabled", 1}, {"disabled", 0}} {
		if _, err := server.db.Exec(`INSERT INTO change_tasks(host_id, name, cron, timezone, root, steps, enabled) VALUES(?, ?, '* * * * *', 'UTC', '/data', '[]', ?)`, hosts[0].ID, task.name, task.enabled); err != nil {
			t.Fatal(err)
		}
	}
	for _, run := range []struct {
		id      string
		status  string
		created time.Time
	}{{"today-success", "success", now}, {"today-failed", "failed", now.Add(-time.Minute)}, {"yesterday-success", "success", dayStart.Add(-time.Second)}} {
		if _, err := server.db.Exec(`INSERT INTO task_runs(id, host_id, task_id, task_name, trigger, status, started_at, stats, step_logs, created_at) VALUES(?, ?, 1, 'test', 'manual', ?, ?, '{}', '[]', ?)`, run.id, hosts[0].ID, run.status, run.created, run.created); err != nil {
			t.Fatal(err)
		}
	}

	var listed []shared.Host
	requestJSON(t, admin, http.MethodGet, base+"/api/hosts", nil, &listed, nil)
	statusCounts := map[string]int64{}
	for _, host := range listed {
		statusCounts[host.Status]++
	}
	var stats shared.DashboardStats
	requestJSON(t, admin, http.MethodGet, base+"/api/dashboard", nil, &stats, nil)
	if stats.HostsTotal != 3 || stats.HostsOnline != statusCounts["online"] || stats.HostsPending != statusCounts["pending"] || stats.HostsOffline != statusCounts["offline"] {
		t.Fatalf("dashboard host counts do not match host list: stats=%+v list=%v", stats, statusCounts)
	}
	if stats.HostsOnline != 1 || stats.HostsPending != 1 || stats.HostsOffline != 1 {
		t.Fatalf("unexpected host counts: %+v", stats)
	}
	if stats.TasksTotal != 2 || stats.TasksEnabled != 1 || stats.RunsToday != 2 || stats.RunsFailed != 1 {
		t.Fatalf("unexpected dashboard statistics: %+v", stats)
	}
}

func TestHostUpdateRejectsInvalidRootsWithoutChangingHost(t *testing.T) {
	_, base, admin := newOptimizationServer(t)
	var host shared.Host
	requestJSON(t, admin, http.MethodPost, base+"/api/hosts", map[string]any{"name": "editable", "allowed_roots": []string{"/original"}}, &host, nil)
	response, _ := doJSON(t, admin, http.MethodPut, fmt.Sprintf("%s/api/hosts/%d", base, host.ID), map[string]any{
		"name": "editable", "description": "", "allowed_roots": []string{"/"},
	}, nil)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid root update status = %d, want 400", response.StatusCode)
	}
	var updated shared.Host
	requestJSON(t, admin, http.MethodGet, fmt.Sprintf("%s/api/hosts/%d", base, host.ID), nil, &updated, nil)
	if len(updated.AllowedRoots) != 1 || updated.AllowedRoots[0] != "/original" {
		t.Fatalf("invalid update changed roots: %v", updated.AllowedRoots)
	}
}

func newOptimizationServer(t *testing.T) (*Server, string, *http.Client) {
	t.Helper()
	server, err := NewServer(Config{
		Listen:        "127.0.0.1:0",
		DataDir:       t.TempDir(),
		PublicURL:     "http://example.test",
		AdminUsername: "admin",
		AdminPassword: "test-password",
		AgentBinDir:   t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(server.routes())
	t.Cleanup(func() {
		httpServer.Close()
		server.Close()
	})
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, Timeout: 15 * time.Second}
	requestJSON(t, client, http.MethodPost, httpServer.URL+"/api/auth/login", map[string]string{"username": "admin", "password": "test-password"}, nil, nil)
	return server, httpServer.URL, client
}

func optimizationViewerClient(t *testing.T, server *Server) *http.Client {
	t.Helper()
	result, err := server.db.Exec(`INSERT INTO users(username, password_hash, role) VALUES('viewer', 'unused', 'viewer')`)
	if err != nil {
		t.Fatal(err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	token := jwtToken(server.jwtSecret, authUser{ID: id, Username: "viewer", Role: "viewer"}, time.Now().Add(time.Hour))
	return &http.Client{Timeout: 15 * time.Second, Transport: &authorizationTransport{token: token}}
}

type authorizationTransport struct {
	token string
	base  http.RoundTripper
}

func (transport *authorizationTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.Header.Set("Authorization", "Bearer "+transport.token)
	base := transport.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(clone)
}

func doJSON(t *testing.T, client *http.Client, method, url string, body any, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	request, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response, data
}

type quickAddSSHServer struct {
	port        int
	fingerprint string
	listener    net.Listener
	done        chan struct{}
}

func newQuickAddSSHServer(t *testing.T) *quickAddSSHServer {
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
		PasswordCallback: func(conn ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if conn.User() != "saved-user" || string(password) != "saved-password" {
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
	server := &quickAddSSHServer{
		port:        listener.Addr().(*net.TCPAddr).Port,
		fingerprint: ssh.FingerprintSHA256(signer.PublicKey()),
		listener:    listener,
		done:        make(chan struct{}),
	}
	go server.serve(config)
	t.Cleanup(func() {
		listener.Close()
		select {
		case <-server.done:
		case <-time.After(3 * time.Second):
			t.Error("SSH test server did not stop")
		}
	})
	return server
}

func (server *quickAddSSHServer) serve(config *ssh.ServerConfig) {
	defer close(server.done)
	connection, err := server.listener.Accept()
	if err != nil {
		return
	}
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
			_ = request.Reply(true, nil)
			_, _ = io.WriteString(channel, "Linux\nx86_64\nquick-host\n")
			_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
			_ = channel.Close()
			break requestLoop
		}
	}
}
