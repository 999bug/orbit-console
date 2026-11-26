package control

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (s *Server) fileCommand(hostID int64, commandType string, payload any, timeout time.Duration) (json.RawMessage, error) {
	if _, err := s.hostByID(hostID); err != nil {
		return nil, fmt.Errorf("host not found")
	}
	if !s.hostOnline(hostID) {
		return nil, fmt.Errorf("host is offline")
	}
	return s.executeCommand(hostID, commandType, payload, timeout)
}

func (s *Server) handleFileList(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	hostID := pathID(r, "id")
	payload := map[string]string{"path": r.URL.Query().Get("path")}
	result, err := s.fileCommand(hostID, "file_list", payload, 30*time.Second)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(result)
}

func (s *Server) handleFileMkdir(w http.ResponseWriter, r *http.Request) {
	s.fileMutation(w, r, "file_mkdir", "file.mkdir")
}

func (s *Server) handleFileRename(w http.ResponseWriter, r *http.Request) {
	s.fileMutation(w, r, "file_rename", "file.rename")
}

func (s *Server) handleFileDelete(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	hostID := pathID(r, "id")
	path := r.URL.Query().Get("path")
	if path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	result, err := s.fileCommand(hostID, "file_delete", map[string]string{"path": path}, 30*time.Second)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	s.audit(user, r, "file.delete", "host", fmt.Sprint(hostID), map[string]string{"path": path})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(result)
}

func (s *Server) fileMutation(w http.ResponseWriter, r *http.Request, commandType, action string) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	var payload map[string]string
	if err := readJSON(r, &payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	hostID := pathID(r, "id")
	result, err := s.fileCommand(hostID, commandType, payload, 30*time.Second)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	s.audit(user, r, action, "host", fmt.Sprint(hostID), payload)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(result)
}

func (s *Server) handleFileContent(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	hostID := pathID(r, "id")
	payload := map[string]any{"path": r.URL.Query().Get("path"), "max_bytes": int64(1 << 20)}
	result, err := s.fileCommand(hostID, "file_read", payload, 30*time.Second)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(result)
}

func (s *Server) handleFileWrite(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	var request struct {
		Path          string `json:"path"`
		ContentBase64 string `json:"content_base64"`
		ExpectedHash  string `json:"expected_hash"`
	}
	if err := readJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if request.Path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	content, err := base64.StdEncoding.DecodeString(request.ContentBase64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "content is not valid base64")
		return
	}
	if len(content) > 2<<20 {
		writeError(w, http.StatusRequestEntityTooLarge, "text file is too large")
		return
	}
	hostID := pathID(r, "id")
	payload := map[string]string{"path": request.Path, "content_base64": request.ContentBase64, "expected_hash": request.ExpectedHash}
	result, err := s.fileCommand(hostID, "file_write", payload, 30*time.Second)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	s.audit(user, r, "file.write", "host", fmt.Sprint(hostID), map[string]any{"path": request.Path, "size": len(content)})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(result)
}

func (s *Server) handleFileUpload(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2<<30)
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart upload")
		return
	}
	path := r.FormValue("path")
	if path == "" {
		writeError(w, http.StatusBadRequest, "path is required")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "file is required")
		return
	}
	defer file.Close()
	hostID := pathID(r, "id")
	artifact, err := s.createArtifact(hostID, file, header.Filename, "", 2<<30)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to store upload")
		return
	}
	defer s.deleteArtifact(artifact.ID)
	payload := map[string]string{"path": path, "artifact_id": artifact.ID}
	result, err := s.fileCommand(hostID, "file_upload", payload, 5*time.Minute)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	s.audit(user, r, "file.upload", "host", fmt.Sprint(hostID), map[string]any{"path": path, "name": header.Filename, "size": artifact.Size})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(result)
}

func (s *Server) handleFileDownload(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	hostID := pathID(r, "id")
	payload := map[string]string{"path": r.URL.Query().Get("path")}
	result, err := s.fileCommand(hostID, "file_download", payload, 5*time.Minute)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	var response struct {
		ArtifactID string `json:"artifact_id"`
	}
	if err := json.Unmarshal(result, &response); err != nil || response.ArtifactID == "" {
		writeError(w, http.StatusInternalServerError, "agent returned an invalid artifact")
		return
	}
	s.streamArtifact(w, response.ArtifactID)
}

func sanitizeFilename(name string) string {
	name = strings.ReplaceAll(name, "\\", "_")
	name = strings.ReplaceAll(name, "/", "_")
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		return "download.bin"
	}
	return name
}
