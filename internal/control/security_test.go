package control

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
	"time"

	"orbit-console/internal/shared"
)

func TestEnrollmentCommandAndSessionSecurity(t *testing.T) {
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
	defer server.Close()
	httpServer := httptest.NewServer(server.routes())
	defer httpServer.Close()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 15 * time.Second}
	base := httpServer.URL
	var user authUser
	requestJSON(t, client, http.MethodPost, base+"/api/auth/login", map[string]string{"username": "admin", "password": "test-password"}, &user, nil)
	var sessionToken string
	baseURL, _ := url.Parse(base)
	for _, cookie := range jar.Cookies(baseURL) {
		if cookie.Name == "orbit_session" {
			sessionToken = cookie.Value
		}
	}
	if sessionToken == "" {
		t.Fatal("missing session cookie")
	}

	var host shared.Host
	requestJSON(t, client, http.MethodPost, base+"/api/hosts", map[string]any{
		"name": "security-host", "allowed_roots": []string{"/first"},
	}, &host, nil)
	enrollment := shared.EnrollRequest{
		EnrollmentToken: host.EnrollmentToken,
		Info:            shared.AgentInfo{Hostname: "security-host", OS: "linux", Arch: "amd64", AgentVersion: "test"},
	}
	var enrolled shared.EnrollResponse
	requestJSON(t, client, http.MethodPost, base+"/api/agent/enroll", enrollment, &enrolled, nil)
	replayBody, _ := json.Marshal(enrollment)
	replayResponse, err := client.Post(base+"/api/agent/enroll", "application/json", bytes.NewReader(replayBody))
	if err != nil {
		t.Fatal(err)
	}
	replayResponse.Body.Close()
	if replayResponse.StatusCode != http.StatusUnauthorized {
		t.Fatalf("enrollment token replay status = %d, want 401", replayResponse.StatusCode)
	}

	agentHeaders := map[string]string{"X-Agent-Token": enrolled.AgentToken, "X-Host-ID": strconv.FormatInt(host.ID, 10)}
	requestJSON(t, client, http.MethodPut, fmt.Sprintf("%s/api/hosts/%d", base, host.ID), map[string]any{
		"name": "security-host", "description": "", "allowed_roots": []string{"/second"},
	}, nil, nil)
	var heartbeat shared.HeartbeatResponse
	requestJSON(t, client, http.MethodPost, base+"/api/agent/heartbeat", shared.HeartbeatRequest{}, &heartbeat, agentHeaders)
	if len(heartbeat.AllowedRoots) != 1 || heartbeat.AllowedRoots[0] != "/second" {
		t.Fatalf("heartbeat roots = %v, want [/second]", heartbeat.AllowedRoots)
	}

	now := time.Now().UTC()
	if _, err := server.db.Exec(`INSERT INTO commands(id, host_id, type, payload, expires_at) VALUES(?, ?, 'file_list', '{}', ?)`, "cmd-security", host.ID, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	command, err := server.nextPendingCommand(host.ID)
	if err != nil || command == nil || command.Status != "dispatched" {
		t.Fatalf("first dispatch = %+v, %v", command, err)
	}
	duplicate, err := server.nextPendingCommand(host.ID)
	if err != nil || duplicate != nil {
		t.Fatalf("dispatched command was redelivered: %+v, %v", duplicate, err)
	}
	if command.DispatchToken == "" {
		t.Fatal("dispatched command is missing a dispatch token")
	}
	if _, err := server.db.Exec(`UPDATE commands SET lease_expires_at = ? WHERE id = ?`, now.Add(-time.Minute), command.ID); err != nil {
		t.Fatal(err)
	}
	reclaimed, err := server.nextPendingCommand(host.ID)
	if err != nil || reclaimed == nil || reclaimed.DispatchToken == command.DispatchToken {
		t.Fatalf("expired dispatch was not reclaimed with a new token: %+v, %v", reclaimed, err)
	}
	staleBody, _ := json.Marshal(shared.CommandResult{Status: "failed", Error: "stale", DispatchToken: command.DispatchToken})
	staleRequest, _ := http.NewRequest(http.MethodPost, base+"/api/agent/commands/"+command.ID+"/result", bytes.NewReader(staleBody))
	staleRequest.Header.Set("Content-Type", "application/json")
	for key, value := range agentHeaders {
		staleRequest.Header.Set(key, value)
	}
	staleResponse, err := client.Do(staleRequest)
	if err != nil {
		t.Fatal(err)
	}
	staleResponse.Body.Close()
	if staleResponse.StatusCode != http.StatusConflict {
		t.Fatalf("stale dispatch result status = %d, want 409", staleResponse.StatusCode)
	}
	requestJSON(t, client, http.MethodPost, base+"/api/agent/commands/"+reclaimed.ID+"/result", shared.CommandResult{Status: "success", Result: json.RawMessage(`{}`), DispatchToken: reclaimed.DispatchToken}, nil, agentHeaders)

	requestJSON(t, client, http.MethodPost, base+"/api/auth/logout", nil, nil, nil)
	req, _ := http.NewRequest(http.MethodGet, base+"/api/auth/me", nil)
	req.Header.Set("Authorization", "Bearer "+sessionToken)
	response, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked session status = %d, body=%s", response.StatusCode, body)
	}
}
