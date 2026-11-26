package agent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"orbit-console/internal/shared"
)

func TestFileServiceOperations(t *testing.T) {
	root := t.TempDir()
	guard, err := NewPathGuard([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	service := NewFileService(guard, nil)
	payload := func(value any) json.RawMessage {
		contents, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		return contents
	}

	writeResult, err := service.Execute(context.Background(), "file_write", payload(map[string]any{
		"path": "nested/file.txt", "content_base64": base64.StdEncoding.EncodeToString([]byte("hello")),
	}))
	if err != nil {
		t.Fatal(err)
	}
	var written FileOperationResult
	if err := json.Unmarshal(writeResult, &written); err != nil {
		t.Fatal(err)
	}
	if written.Size != 5 || written.Hash != sha256Hex([]byte("hello")) {
		t.Fatalf("unexpected write result: %+v", written)
	}

	if _, err := service.Execute(context.Background(), "file_write", payload(map[string]any{
		"path": "nested/file.txt", "content": "changed", "expected_hash": "wrong",
	})); err == nil {
		t.Fatal("expected_hash mismatch should fail")
	}
	assertFileContents(t, filepath.Join(root, "nested", "file.txt"), "hello")

	readResult, err := service.Execute(context.Background(), "file_read", payload(map[string]any{"path": "nested/file.txt"}))
	if err != nil {
		t.Fatal(err)
	}
	var read shared.FileContentResult
	if err := json.Unmarshal(readResult, &read); err != nil {
		t.Fatal(err)
	}
	if read.Content != base64.StdEncoding.EncodeToString([]byte("hello")) || read.Hash != written.Hash || read.Size != 5 {
		t.Fatalf("unexpected read result: %+v", read)
	}
	if _, err := service.Execute(context.Background(), "file_read", payload(map[string]any{"path": "nested/file.txt", "max_bytes": 4})); err == nil {
		t.Fatal("file_read max_bytes should be enforced")
	}

	listResult, err := service.Execute(context.Background(), "file_list", payload(map[string]any{"path": "."}))
	if err != nil {
		t.Fatal(err)
	}
	var listed shared.FileListResult
	if err := json.Unmarshal(listResult, &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Entries) != 1 || listed.Entries[0].Name != "nested" || !listed.Entries[0].IsDir {
		t.Fatalf("unexpected list result: %+v", listed)
	}

	if _, err := service.Execute(context.Background(), "file_mkdir", payload(map[string]any{"path": "other"})); err != nil {
		t.Fatal(err)
	}
	renameResult, err := service.Execute(context.Background(), "file_rename", payload(map[string]any{
		"source": "nested/file.txt", "destination": "other/moved.txt",
	}))
	if err != nil {
		t.Fatal(err)
	}
	var renamed FileOperationResult
	if err := json.Unmarshal(renameResult, &renamed); err != nil {
		t.Fatal(err)
	}
	if renamed.Hash != written.Hash || renamed.Size != 5 {
		t.Fatalf("unexpected rename result: %+v", renamed)
	}
	assertFileContents(t, filepath.Join(root, "other", "moved.txt"), "hello")

	deleteResult, err := service.Execute(context.Background(), "file_delete", payload(map[string]any{"path": "other/moved.txt"}))
	if err != nil {
		t.Fatal(err)
	}
	var deleted FileOperationResult
	if err := json.Unmarshal(deleteResult, &deleted); err != nil {
		t.Fatal(err)
	}
	if deleted.Hash != written.Hash || deleted.Size != 5 {
		t.Fatalf("unexpected delete result: %+v", deleted)
	}
	if _, err := os.Stat(filepath.Join(root, "other", "moved.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file was not deleted: %v", err)
	}
	if _, err := service.Execute(context.Background(), "file_write", payload(map[string]any{
		"path": "other/nested/file.txt", "content": "nested",
	})); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Execute(context.Background(), "file_delete", payload(map[string]any{"path": "other"})); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "other")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("directory was not deleted recursively: %v", err)
	}
}

func TestFileServiceArtifactUploadAndDownload(t *testing.T) {
	root := t.TempDir()
	guard, err := NewPathGuard([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	remoteContents := []byte("remote artifact contents")
	uploadedChannel := make(chan []byte, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Agent-Token") != "agent-token" || r.Header.Get("X-Host-ID") != "9" {
			t.Errorf("artifact request is missing agent credentials")
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/agent/artifacts/art_remote/content":
			_, _ = w.Write(remoteContents)
		case r.Method == http.MethodPost && r.URL.Path == "/api/agent/artifacts":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("parse upload: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if r.FormValue("command_id") != "cmd_local" || r.URL.Query().Get("command_id") != "cmd_local" {
				t.Errorf("upload command_id was not preserved")
			}
			file, _, err := r.FormFile("file")
			if err != nil {
				t.Errorf("read uploaded file: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			defer file.Close()
			contents, _ := io.ReadAll(file)
			uploadedChannel <- contents
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"artifact_id":"art_local"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := NewAPIClient(server.URL, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	client.SetCredentials(9, "agent-token")
	service := NewFileService(guard, client)

	uploadPayload, _ := json.Marshal(map[string]any{"path": "downloaded/file.bin", "artifact_id": "art_remote"})
	uploadResult, err := service.Execute(context.Background(), "file_upload", uploadPayload)
	if err != nil {
		t.Fatal(err)
	}
	var upload FileOperationResult
	if err := json.Unmarshal(uploadResult, &upload); err != nil {
		t.Fatal(err)
	}
	if upload.Size != int64(len(remoteContents)) || upload.Hash != sha256Hex(remoteContents) {
		t.Fatalf("unexpected upload result: %+v", upload)
	}
	contents, err := os.ReadFile(filepath.Join(root, "downloaded", "file.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if string(contents) != string(remoteContents) {
		t.Fatalf("downloaded contents = %q", contents)
	}

	downloadPayload, _ := json.Marshal(map[string]any{"path": "downloaded/file.bin"})
	ctx := withCommandID(context.Background(), "cmd_local")
	downloadResult, err := service.Execute(ctx, "file_download", downloadPayload)
	if err != nil {
		t.Fatal(err)
	}
	var download FileOperationResult
	if err := json.Unmarshal(downloadResult, &download); err != nil {
		t.Fatal(err)
	}
	uploaded := <-uploadedChannel
	if download.ArtifactID != "art_local" || download.Hash != upload.Hash || string(uploaded) != string(remoteContents) {
		t.Fatalf("unexpected download result: %+v; uploaded %q", download, uploaded)
	}
}

func TestFileServiceRejectsEscape(t *testing.T) {
	root := t.TempDir()
	guard, err := NewPathGuard([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	service := NewFileService(guard, nil)
	payload, _ := json.Marshal(map[string]any{"path": "../outside", "content": "bad"})
	if _, err := service.Execute(context.Background(), "file_write", payload); !errors.Is(err, ErrPathOutsideRoot) {
		t.Fatalf("write escape error = %v, want ErrPathOutsideRoot", err)
	}
}

func TestCommandExecutorRunTaskAndShellRejection(t *testing.T) {
	executor, root := newTestExecutor(t)
	guard, err := NewPathGuard([]string{root})
	if err != nil {
		t.Fatal(err)
	}
	commands := NewCommandExecutor(NewFileService(guard, nil), executor, 7)
	payload, _ := json.Marshal(map[string]any{
		"run_id": "run-manual",
		"task": shared.ChangeTask{ID: 3, HostID: 7, Root: root, Steps: []shared.TaskStep{
			{Type: "create_file", Path: "manual.txt", Content: "ok"},
		}},
	})
	result, err := commands.Execute(context.Background(), shared.Command{ID: "cmd", HostID: 7, Type: "run_task", Payload: payload})
	if err != nil {
		t.Fatal(err)
	}
	var report shared.RunReport
	if err := json.Unmarshal(result, &report); err != nil {
		t.Fatal(err)
	}
	if report.RunID != "run-manual" || report.HostID != 7 || report.Status != "success" {
		t.Fatalf("unexpected manual report: %+v", report)
	}
	assertFileContents(t, filepath.Join(root, "manual.txt"), "ok")

	shellPayload, _ := json.Marshal(map[string]any{"command": "rm -rf /"})
	if _, err := commands.Execute(context.Background(), shared.Command{ID: "shell", HostID: 7, Type: "shell", Payload: shellPayload}); err == nil {
		t.Fatal("arbitrary shell command should be rejected")
	}
}
