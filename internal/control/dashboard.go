package control

import (
	"net/http"
	"strconv"
	"time"

	"orbit-console/internal/shared"
)

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r); !ok {
		return
	}
	stats := shared.DashboardStats{RecentRuns: []shared.TaskRun{}}
	rows, err := s.db.Query(`SELECT ` + hostColumns + ` FROM hosts`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load host statistics")
		return
	}
	for rows.Next() {
		host, err := scanHost(rows)
		if err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "failed to decode host statistics")
			return
		}
		stats.HostsTotal++
		switch host.Status {
		case "online":
			stats.HostsOnline++
		case "pending":
			stats.HostsPending++
		default:
			stats.HostsOffline++
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		writeError(w, http.StatusInternalServerError, "failed to load host statistics")
		return
	}
	rows.Close()
	now := time.Now()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).UTC()
	// Run timestamps are UTC RFC3339; fixed-width fractions preserve lexical ordering at midnight.
	dayStartText := dayStart.Format("2006-01-02T15:04:05.000000000Z")
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM change_tasks`).Scan(&stats.TasksTotal); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to count tasks")
		return
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM change_tasks WHERE enabled = 1`).Scan(&stats.TasksEnabled); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to count enabled tasks")
		return
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM task_runs WHERE created_at >= ?`, dayStartText).Scan(&stats.RunsToday); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to count today's runs")
		return
	}
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM task_runs WHERE created_at >= ? AND status = 'failed'`, dayStartText).Scan(&stats.RunsFailed); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to count failed runs")
		return
	}
	rows, err = s.db.Query(`SELECT id, host_id, task_id, task_name, trigger, status, started_at, finished_at, stats, step_logs, error, created_at FROM task_runs ORDER BY created_at DESC LIMIT 8`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load recent runs")
		return
	}
	defer rows.Close()
	for rows.Next() {
		run, err := scanRun(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to decode recent runs")
			return
		}
		stats.RecentRuns = append(stats.RecentRuns, run)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load recent runs")
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func intQuery(r *http.Request, key string, fallback int) int {
	value, err := strconv.Atoi(r.URL.Query().Get(key))
	if err != nil || value <= 0 {
		return fallback
	}
	return value
}

func int64Query(r *http.Request, key string, fallback int64) int64 {
	value, err := strconv.ParseInt(r.URL.Query().Get(key), 10, 64)
	if err != nil || value <= 0 {
		return fallback
	}
	return value
}
