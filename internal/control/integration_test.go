package control

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"testing"
	"time"

	"orbit-console/internal/shared"
)

func TestControlAgentWorkflow(t *testing.T) {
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
	if user.Role != "admin" {
		t.Fatalf("unexpected user: %+v", user)
	}

	var host shared.Host
	requestJSON(t, client, http.MethodPost, base+"/api/hosts", map[string]any{
		"name":          "test-host",
		"allowed_roots": []string{"/data/orbit-console-test"},
	}, &host, nil)
	if host.EnrollmentToken == "" {
		t.Fatal("missing enrollment token")
	}

	var task shared.ChangeTask
	requestJSON(t, client, http.MethodPost, base+"/api/tasks", map[string]any{
		"host_id":         host.ID,
		"name":            "create-files",
		"cron":            "*/5 * * * *",
		"timezone":        "UTC",
		"root":            "/data/orbit-console-test",
		"steps":           []shared.TaskStep{{Type: "create_file", Path: "/data/orbit-console-test", Count: 1, MinSize: "1KB", MaxSize: "1KB"}},
		"enabled":         true,
		"stop_on_error":   true,
		"timeout_seconds": 60,
		"max_files":       10,
		"max_bytes":       1048576,
	}, &task, nil)
	if task.ID == 0 {
		t.Fatal("missing task id")
	}

	var enrollment shared.EnrollResponse
	requestJSON(t, client, http.MethodPost, base+"/api/agent/enroll", shared.EnrollRequest{
		EnrollmentToken: host.EnrollmentToken,
		Info:            shared.AgentInfo{Hostname: "test-host", OS: "linux", Arch: "amd64", AgentVersion: "test"},
	}, &enrollment, nil)
	if enrollment.AgentToken == "" || len(enrollment.Tasks) != 1 {
		t.Fatalf("unexpected enrollment: %+v", enrollment)
	}
	agentHeaders := map[string]string{"X-Agent-Token": enrollment.AgentToken, "X-Host-ID": "1"}

	var heartbeat shared.HeartbeatResponse
	requestJSON(t, client, http.MethodPost, base+"/api/agent/heartbeat", shared.HeartbeatRequest{Info: shared.AgentInfo{Hostname: "test-host", OS: "linux", Arch: "amd64", AgentVersion: "test"}}, &heartbeat, agentHeaders)
	if len(heartbeat.Tasks) != 1 {
		t.Fatalf("expected one synced task, got %d", len(heartbeat.Tasks))
	}

	type fileResponse struct {
		status int
		body   []byte
		err    error
	}
	fileDone := make(chan fileResponse, 1)
	go func() {
		req, _ := http.NewRequest(http.MethodGet, base+"/api/hosts/1/files?path=/data/orbit-console-test", nil)
		resp, err := client.Do(req)
		if err != nil {
			fileDone <- fileResponse{err: err}
			return
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		fileDone <- fileResponse{status: resp.StatusCode, body: body}
	}()

	var command shared.Command
	requestJSON(t, client, http.MethodGet, base+"/api/agent/commands/next?wait=5", nil, &command, agentHeaders)
	if command.Type != "file_list" {
		t.Fatalf("unexpected command: %+v", command)
	}
	result, _ := json.Marshal(shared.FileListResult{Path: "/data/orbit-console-test", Entries: []shared.FileEntry{}})
	requestJSON(t, client, http.MethodPost, base+"/api/agent/commands/"+command.ID+"/result", shared.CommandResult{Status: "success", Result: result, DispatchToken: command.DispatchToken}, nil, agentHeaders)

	select {
	case response := <-fileDone:
		if response.err != nil {
			t.Fatal(response.err)
		}
		if response.status != http.StatusOK {
			t.Fatalf("file request failed: %s", response.body)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("file request timed out")
	}

	uploadBody, uploadType := multipartBody(t, map[string]string{"path": "/data/orbit-console-test/upload.txt"}, "upload.txt", []byte("uploaded content"))
	uploadDone := make(chan fileResponse, 1)
	go func() {
		req, _ := http.NewRequest(http.MethodPost, base+"/api/hosts/1/files/upload", uploadBody)
		req.Header.Set("Content-Type", uploadType)
		resp, err := client.Do(req)
		if err != nil {
			uploadDone <- fileResponse{err: err}
			return
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		uploadDone <- fileResponse{status: resp.StatusCode, body: body}
	}()
	var uploadCommand shared.Command
	requestJSON(t, client, http.MethodGet, base+"/api/agent/commands/next?wait=5", nil, &uploadCommand, agentHeaders)
	if uploadCommand.Type != "file_upload" {
		t.Fatalf("unexpected upload command: %+v", uploadCommand)
	}
	var uploadPayload struct {
		ArtifactID string `json:"artifact_id"`
	}
	if err := json.Unmarshal(uploadCommand.Payload, &uploadPayload); err != nil {
		t.Fatal(err)
	}
	artifactRequest, _ := http.NewRequest(http.MethodGet, base+"/api/agent/artifacts/"+uploadPayload.ArtifactID+"/content", nil)
	for key, value := range agentHeaders {
		artifactRequest.Header.Set(key, value)
	}
	artifactResponse, err := client.Do(artifactRequest)
	if err != nil {
		t.Fatal(err)
	}
	artifactData, _ := io.ReadAll(artifactResponse.Body)
	artifactResponse.Body.Close()
	if artifactResponse.StatusCode != http.StatusOK || string(artifactData) != "uploaded content" {
		t.Fatalf("unexpected artifact response: %d %s", artifactResponse.StatusCode, artifactData)
	}
	requestJSON(t, client, http.MethodPost, base+"/api/agent/commands/"+uploadCommand.ID+"/result", shared.CommandResult{Status: "success", Result: json.RawMessage(`{"path":"/data/orbit-console-test/upload.txt","size":16}`), DispatchToken: uploadCommand.DispatchToken}, nil, agentHeaders)
	select {
	case response := <-uploadDone:
		if response.err != nil {
			t.Fatal(response.err)
		}
		if response.status != http.StatusOK {
			t.Fatalf("upload failed: %s", response.body)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("upload timed out")
	}

	downloadDone := make(chan fileResponse, 1)
	go func() {
		resp, err := client.Get(base + "/api/hosts/1/files/download?path=/data/orbit-console-test/upload.txt")
		if err != nil {
			downloadDone <- fileResponse{err: err}
			return
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		downloadDone <- fileResponse{status: resp.StatusCode, body: body}
	}()
	var downloadCommand shared.Command
	requestJSON(t, client, http.MethodGet, base+"/api/agent/commands/next?wait=5", nil, &downloadCommand, agentHeaders)
	if downloadCommand.Type != "file_download" {
		t.Fatalf("unexpected download command: %+v", downloadCommand)
	}
	downloadBody, downloadType := multipartBody(t, map[string]string{"command_id": downloadCommand.ID}, "upload.txt", []byte("uploaded content"))
	artifactUploadRequest, _ := http.NewRequest(http.MethodPost, base+"/api/agent/artifacts", downloadBody)
	artifactUploadRequest.Header.Set("Content-Type", downloadType)
	for key, value := range agentHeaders {
		artifactUploadRequest.Header.Set(key, value)
	}
	artifactUploadResponse, err := client.Do(artifactUploadRequest)
	if err != nil {
		t.Fatal(err)
	}
	var uploadedArtifact struct {
		ArtifactID string `json:"artifact_id"`
	}
	if err := json.NewDecoder(artifactUploadResponse.Body).Decode(&uploadedArtifact); err != nil {
		artifactUploadResponse.Body.Close()
		t.Fatal(err)
	}
	artifactUploadResponse.Body.Close()
	if artifactUploadResponse.StatusCode != http.StatusCreated || uploadedArtifact.ArtifactID == "" {
		t.Fatalf("artifact upload failed: %d %+v", artifactUploadResponse.StatusCode, uploadedArtifact)
	}
	downloadResult, _ := json.Marshal(map[string]any{"artifact_id": uploadedArtifact.ArtifactID, "path": "/data/orbit-console-test/upload.txt", "size": 16})
	requestJSON(t, client, http.MethodPost, base+"/api/agent/commands/"+downloadCommand.ID+"/result", shared.CommandResult{Status: "success", Result: downloadResult, DispatchToken: downloadCommand.DispatchToken}, nil, agentHeaders)
	select {
	case response := <-downloadDone:
		if response.err != nil {
			t.Fatal(response.err)
		}
		if response.status != http.StatusOK || string(response.body) != "uploaded content" {
			t.Fatalf("unexpected download response: %d %s", response.status, response.body)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("download timed out")
	}

	finished := time.Now().UTC()
	report := shared.RunReport{
		RunID:      "run_test",
		HostID:     host.ID,
		TaskID:     task.ID,
		TaskName:   task.Name,
		Trigger:    "schedule",
		Status:     "success",
		StartedAt:  finished.Add(-time.Second),
		FinishedAt: &finished,
		Stats:      shared.RunStats{FilesCreated: 1, BytesWritten: 1024},
		StepLogs:   []shared.StepLog{{Step: 1, Type: "create_file", Action: "create", Path: "/data/orbit-console-test/test.txt", Size: 1024}},
	}
	requestJSON(t, client, http.MethodPost, base+"/api/agent/runs", report, nil, agentHeaders)
	var runs []shared.TaskRun
	requestJSON(t, client, http.MethodGet, base+"/api/runs?host_id=1", nil, &runs, nil)
	if len(runs) != 1 || runs[0].Stats.FilesCreated != 1 {
		t.Fatalf("unexpected runs: %+v", runs)
	}
}

func requestJSON(t *testing.T, client *http.Client, method, url string, body any, output any, headers map[string]string) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		t.Fatalf("%s %s returned %d: %s", method, url, resp.StatusCode, data)
	}
	if output != nil && len(data) > 0 {
		if err := json.Unmarshal(data, output); err != nil {
			t.Fatalf("decode response: %v; body=%s", err, data)
		}
	}
}

func multipartBody(t *testing.T, fields map[string]string, filename string, content []byte) (*bytes.Buffer, string) {
	t.Helper()
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return body, writer.FormDataContentType()
}
