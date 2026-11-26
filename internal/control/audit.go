package control

import (
	"net/http"

	"orbit-console/internal/shared"
)

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	limit := intQuery(r, "limit", 100)
	if limit > 500 {
		limit = 500
	}
	rows, err := s.db.Query(`SELECT id, username, action, target_type, target_id, detail, ip, created_at FROM audit_logs ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load audit logs")
		return
	}
	defer rows.Close()
	logs := make([]shared.AuditLog, 0)
	for rows.Next() {
		var entry shared.AuditLog
		var detail string
		if err := rows.Scan(&entry.ID, &entry.Username, &entry.Action, &entry.TargetType, &entry.TargetID, &detail, &entry.IP, &entry.CreatedAt); err != nil {
			continue
		}
		entry.Detail = []byte(detail)
		logs = append(logs, entry)
	}
	writeJSON(w, http.StatusOK, logs)
}
