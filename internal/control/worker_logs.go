package control

import (
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	workerLogDefaultLines = 200
	workerLogMinLines     = 10
	workerLogMaxLines     = 2000
	workerLogMaxBytes     = 1024 * 1024
)

// handleWorkerLogs 通过主机保存的 SSH 安装信息读取 Worker 的 systemd journal。
func (s *Server) handleWorkerLogs(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r, "admin"); !ok {
		return
	}
	lines := workerLogDefaultLines
	if raw := strings.TrimSpace(r.URL.Query().Get("lines")); raw != "" {
		value, convErr := strconv.Atoi(raw)
		if convErr != nil || value < workerLogMinLines || value > workerLogMaxLines {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("lines must be between %d and %d", workerLogMinLines, workerLogMaxLines))
			return
		}
		lines = value
	}
	worker, err := s.workerByID(pathID(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "worker not found")
		return
	}
	if worker.HostID <= 0 {
		writeError(w, http.StatusConflict, "worker is not associated with a host; logs require a host-deployed worker")
		return
	}
	var credentialID int64
	var port int
	var address, fingerprint string
	err = s.db.QueryRow(`SELECT provision_credential_id, provision_address, provision_port, provision_fingerprint FROM hosts WHERE id = ?`, worker.HostID).
		Scan(&credentialID, &address, &port, &fingerprint)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "host not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load host provision info")
		return
	}
	if credentialID <= 0 || strings.TrimSpace(address) == "" || strings.TrimSpace(fingerprint) == "" {
		writeError(w, http.StatusConflict, "host has no saved SSH install info; logs require SSH deployment")
		return
	}
	request := sshRequest{CredentialID: credentialID, Address: address, Port: port, Fingerprint: fingerprint}
	if err := s.applySSHCredential(&request); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	client, _, err := dialSSH(request, request.Fingerprint)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	defer client.Close()
	unit := fmt.Sprintf("orbit-console-worker@%d", worker.ID)
	baseCommand := fmt.Sprintf("journalctl -u %s -n %d --no-pager -o short-iso", shellQuote(unit), lines)
	command := baseCommand
	if request.SudoPassword != "" {
		encoded := base64.StdEncoding.EncodeToString([]byte(request.SudoPassword))
		command = fmt.Sprintf("printf '%%s' %s | base64 -d | sudo -S -p '' %s", shellQuote(encoded), baseCommand)
	} else {
		command = fmt.Sprintf(`if [ "$(id -u)" -eq 0 ]; then %s; else sudo -n %s; fi`, baseCommand, baseCommand)
	}
	output, err := runSSHCommand(r.Context(), client, command, 20*time.Second)
	if err != nil {
		message := strings.TrimSpace(string(output))
		if message == "" {
			message = err.Error()
		}
		writeError(w, http.StatusBadGateway, "failed to read worker logs: "+truncate(message, 1000))
		return
	}
	content := string(output)
	if len(content) > workerLogMaxBytes {
		content = content[len(content)-workerLogMaxBytes:]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"worker_id": worker.ID,
		"unit":      unit,
		"lines":     lines,
		"content":   content,
	})
}
