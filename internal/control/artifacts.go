package control

import (
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

type artifact struct {
	ID           string
	HostID       int64
	CommandID    string
	OriginalName string
	Path         string
	Size         int64
	ContentType  string
	ExpiresAt    time.Time
}

func (s *Server) createArtifact(hostID int64, reader io.Reader, originalName, commandID string, maxBytes int64) (*artifact, error) {
	id, err := randomToken("art_", 16)
	if err != nil {
		return nil, err
	}
	name := sanitizeFilename(originalName)
	dir := filepath.Join(s.cfg.DataDir, "artifacts")
	finalPath := filepath.Join(dir, id+"_"+name)
	tempPath := finalPath + ".tmp"
	file, err := os.Create(tempPath)
	if err != nil {
		return nil, err
	}
	limited := io.LimitReader(reader, maxBytes+1)
	size, copyErr := io.Copy(file, limited)
	if copyErr != nil {
		file.Close()
		_ = os.Remove(tempPath)
		return nil, copyErr
	}
	if size > maxBytes {
		file.Close()
		_ = os.Remove(tempPath)
		return nil, fmt.Errorf("artifact is too large")
	}
	if err := file.Sync(); err != nil {
		file.Close()
		_ = os.Remove(tempPath)
		return nil, err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(tempPath)
		return nil, err
	}
	if err := os.Rename(tempPath, finalPath); err != nil {
		_ = os.Remove(tempPath)
		return nil, err
	}
	contentType := mime.TypeByExtension(filepath.Ext(name))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	expires := time.Now().Add(24 * time.Hour).UTC()
	_, err = s.db.Exec(`INSERT INTO artifacts(id, host_id, command_id, original_name, path, size, content_type, expires_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?)`, id, hostID, commandID, name, finalPath, size, contentType, expires)
	if err != nil {
		_ = os.Remove(finalPath)
		return nil, err
	}
	return &artifact{ID: id, HostID: hostID, CommandID: commandID, OriginalName: name, Path: finalPath, Size: size, ContentType: contentType, ExpiresAt: expires}, nil
}

func (s *Server) artifactByID(id string) (artifact, error) {
	var item artifact
	err := s.db.QueryRow(`SELECT id, host_id, command_id, original_name, path, size, content_type, expires_at FROM artifacts WHERE id = ?`, id).Scan(&item.ID, &item.HostID, &item.CommandID, &item.OriginalName, &item.Path, &item.Size, &item.ContentType, &item.ExpiresAt)
	return item, err
}

func (s *Server) deleteArtifact(id string) {
	item, err := s.artifactByID(id)
	if err == nil {
		if err := os.Remove(item.Path); err != nil && !os.IsNotExist(err) {
			return
		}
	}
	_, _ = s.db.Exec(`DELETE FROM artifacts WHERE id = ?`, id)
}

func (s *Server) streamArtifact(w http.ResponseWriter, id string) {
	item, err := s.artifactByID(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "artifact not found")
		return
	}
	if time.Now().After(item.ExpiresAt) {
		s.deleteArtifact(id)
		writeError(w, http.StatusGone, "artifact expired")
		return
	}
	file, err := os.Open(item.Path)
	if err != nil {
		writeError(w, http.StatusNotFound, "artifact not found")
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", item.ContentType)
	w.Header().Set("Content-Length", fmt.Sprint(item.Size))
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": item.OriginalName}))
	_, _ = io.Copy(w, file)
}

func (s *Server) handleArtifactContent(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	s.streamArtifact(w, r.PathValue("id"))
}

func (s *Server) handleAgentArtifactContent(w http.ResponseWriter, r *http.Request) {
	host, ok := s.requireAgent(w, r)
	if !ok {
		return
	}
	item, err := s.artifactByID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "artifact not found")
		return
	}
	if item.HostID != host.ID {
		writeError(w, http.StatusForbidden, "artifact belongs to another host")
		return
	}
	s.streamArtifact(w, item.ID)
}

func (s *Server) handleAgentArtifactUpload(w http.ResponseWriter, r *http.Request) {
	host, ok := s.requireAgent(w, r)
	if !ok {
		return
	}
	commandID := r.URL.Query().Get("command_id")
	r.Body = http.MaxBytesReader(w, r.Body, 2<<30)
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart upload")
		return
	}
	if commandID == "" {
		commandID = r.FormValue("command_id")
	}
	if commandID == "" {
		writeError(w, http.StatusBadRequest, "command_id is required")
		return
	}
	var commandHost int64
	if err := s.db.QueryRow(`SELECT host_id FROM commands WHERE id = ?`, commandID).Scan(&commandHost); err != nil || commandHost != host.ID {
		writeError(w, http.StatusForbidden, "invalid command")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "file is required")
		return
	}
	defer file.Close()
	item, err := s.createArtifact(host.ID, file, header.Filename, commandID, 2<<30)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to store artifact")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"artifact_id": item.ID})
}
