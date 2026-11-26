package control

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"orbit-console/internal/shared"
)

var supportedWorkerOperations = map[string]bool{
	"kudu.cluster.test":       true,
	"kudu.cluster.status":     true,
	"kudu.tables.list":        true,
	"kudu.table.describe":     true,
	"kudu.table.query":        true,
	"kudu.table.create":       true,
	"kudu.table.drop":         true,
	"kudu.table.rename":       true,
	"kudu.table.columns.add":  true,
	"kudu.table.columns.drop": true,
	"kudu.rows.mutate":        true,
}

const workerJobColumns = `id, worker_id, cluster_id, operation, payload, status, result, error, dispatch_token, created_at, updated_at, lease_expires_at`

func scanWorkerJob(scanner rowScanner) (shared.WorkerJob, error) {
	var job shared.WorkerJob
	var payload, result sql.NullString
	var lease sql.NullTime
	if err := scanner.Scan(
		&job.ID, &job.WorkerID, &job.ClusterID, &job.Operation, &payload, &job.Status,
		&result, &job.Error, &job.DispatchToken, &job.CreatedAt, &job.UpdatedAt, &lease,
	); err != nil {
		return job, err
	}
	job.Payload = json.RawMessage(payload.String)
	if result.Valid && result.String != "" {
		job.Result = json.RawMessage(result.String)
	}
	if lease.Valid {
		value := lease.Time
		job.ExpiresAt = &value
	}
	return job, nil
}

func (s *Server) workerJobByID(id string) (shared.WorkerJob, error) {
	return scanWorkerJob(s.db.QueryRow(`SELECT `+workerJobColumns+` FROM worker_jobs WHERE id = ?`, id))
}

func (s *Server) handleWorkerJobs(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	workerID := pathID(r, "id")
	if _, err := s.workerByID(workerID); err != nil {
		writeError(w, http.StatusNotFound, "worker not found")
		return
	}
	if r.Method == http.MethodGet {
		rows, err := s.db.Query(`SELECT `+workerJobColumns+` FROM worker_jobs WHERE worker_id = ? ORDER BY created_at DESC LIMIT 200`, workerID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to load jobs")
			return
		}
		defer rows.Close()
		jobs := make([]shared.WorkerJob, 0)
		for rows.Next() {
			job, err := scanWorkerJob(rows)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "failed to decode job")
				return
			}
			jobs = append(jobs, job)
		}
		writeJSON(w, http.StatusOK, jobs)
		return
	}
	var request shared.WorkerJobRequest
	if err := readJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	cluster, err := s.clusterByID(request.ClusterID)
	if err != nil {
		writeError(w, http.StatusNotFound, "cluster not found")
		return
	}
	job, err := s.createWorkerJob(user, r, workerID, cluster, request.Operation, request.Payload)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (s *Server) handleJobs(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r, "admin"); !ok {
		return
	}
	query := `SELECT ` + workerJobColumns + ` FROM worker_jobs`
	conditions := make([]string, 0, 3)
	args := make([]any, 0, 3)
	if workerID := int64Query(r, "worker_id", 0); workerID > 0 {
		conditions = append(conditions, "worker_id = ?")
		args = append(args, workerID)
	}
	if clusterID := int64Query(r, "cluster_id", 0); clusterID > 0 {
		conditions = append(conditions, "cluster_id = ?")
		args = append(args, clusterID)
	}
	if operation := strings.TrimSpace(r.URL.Query().Get("operation")); operation != "" {
		conditions = append(conditions, "operation = ?")
		args = append(args, operation)
	}
	if len(conditions) > 0 {
		query += " WHERE " + strings.Join(conditions, " AND ")
	}
	limit := intQuery(r, "limit", 100)
	if limit > 500 {
		limit = 500
	}
	query += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load jobs")
		return
	}
	defer rows.Close()
	jobs := make([]shared.WorkerJob, 0)
	for rows.Next() {
		job, err := scanWorkerJob(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to decode job")
			return
		}
		jobs = append(jobs, job)
	}
	writeJSON(w, http.StatusOK, jobs)
}

func (s *Server) handleGetJob(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r, "admin"); !ok {
		return
	}
	job, err := s.workerJobByID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "job not found")
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) createWorkerJob(user authUser, r *http.Request, workerID int64, cluster shared.Cluster, operation string, payload json.RawMessage) (shared.WorkerJob, error) {
	worker, err := s.workerByID(workerID)
	if err != nil {
		return shared.WorkerJob{}, fmt.Errorf("worker not found")
	}
	operation = strings.TrimSpace(operation)
	if !supportedWorkerOperations[operation] || !strings.HasPrefix(operation, cluster.Type+".") {
		return shared.WorkerJob{}, fmt.Errorf("unsupported operation for %s cluster", cluster.Type)
	}
	if !cluster.Enabled {
		return shared.WorkerJob{}, fmt.Errorf("cluster is disabled")
	}
	if !workerHasCapability(worker, cluster.Type) {
		return shared.WorkerJob{}, fmt.Errorf("worker does not support %s", cluster.Type)
	}
	if !workerOnline(worker) {
		return shared.WorkerJob{}, fmt.Errorf("worker is offline")
	}
	if len(payload) == 0 || string(payload) == "null" {
		payload = json.RawMessage(`{}`)
	}
	if !json.Valid(payload) {
		return shared.WorkerJob{}, fmt.Errorf("invalid job payload")
	}
	envelope, err := json.Marshal(struct {
		Cluster shared.Cluster  `json:"cluster"`
		Request json.RawMessage `json:"request"`
	}{Cluster: cluster, Request: payload})
	if err != nil {
		return shared.WorkerJob{}, fmt.Errorf("failed to encode job payload")
	}
	id, err := randomToken("job_", 16)
	if err != nil {
		return shared.WorkerJob{}, fmt.Errorf("failed to create job id")
	}
	now := time.Now().UTC()
	_, err = s.db.Exec(`INSERT INTO worker_jobs(id, worker_id, cluster_id, operation, payload, status, created_at, updated_at) VALUES(?, ?, ?, ?, ?, 'pending', ?, ?)`, id, workerID, cluster.ID, operation, string(envelope), now, now)
	if err != nil {
		return shared.WorkerJob{}, fmt.Errorf("failed to queue job")
	}
	s.audit(user, r, "worker.job.create", "worker_job", id, map[string]any{"worker_id": workerID, "cluster_id": cluster.ID, "operation": operation})
	job, err := s.workerJobByID(id)
	if err != nil {
		return shared.WorkerJob{}, fmt.Errorf("failed to load job")
	}
	return job, nil
}

func (s *Server) handleWorkerNextJob(w http.ResponseWriter, r *http.Request) {
	worker, ok := s.requireWorker(w, r)
	if !ok {
		return
	}
	job, err := s.nextPendingWorkerJob(worker.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load job")
		return
	}
	if job == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) nextPendingWorkerJob(workerID int64) (*shared.WorkerJob, error) {
	now := time.Now().UTC()
	dispatchToken, err := randomToken("dispatch_", 16)
	if err != nil {
		return nil, err
	}
	job, err := scanWorkerJob(s.db.QueryRow(`UPDATE worker_jobs SET status = 'dispatched', dispatch_token = ?, lease_expires_at = ?, updated_at = ? WHERE id = (
		SELECT id FROM worker_jobs
		WHERE worker_id = ? AND (status = 'pending' OR (status = 'dispatched' AND lease_expires_at <= ?))
		ORDER BY created_at LIMIT 1
	) RETURNING `+workerJobColumns, dispatchToken, now.Add(30*time.Minute), now, workerID, now))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &job, nil
}

func (s *Server) handleWorkerJobResult(w http.ResponseWriter, r *http.Request) {
	worker, ok := s.requireWorker(w, r)
	if !ok {
		return
	}
	var result shared.CommandResult
	if err := readJSON(r, &result); err != nil {
		writeError(w, http.StatusBadRequest, "invalid job result")
		return
	}
	if result.Status != "success" && result.Status != "failed" {
		writeError(w, http.StatusBadRequest, "invalid result status")
		return
	}
	if result.DispatchToken == "" {
		writeError(w, http.StatusBadRequest, "dispatch token is required")
		return
	}
	jobID := r.PathValue("id")
	var jobWorker int64
	if err := s.db.QueryRow(`SELECT worker_id FROM worker_jobs WHERE id = ?`, jobID).Scan(&jobWorker); err != nil || jobWorker != worker.ID {
		writeError(w, http.StatusNotFound, "job not found")
		return
	}
	resultJSON := "null"
	if len(result.Result) > 0 {
		resultJSON = string(result.Result)
	}
	updated, err := s.db.Exec(`UPDATE worker_jobs SET status = ?, result = ?, error = ?, lease_expires_at = NULL, updated_at = ? WHERE id = ? AND worker_id = ? AND dispatch_token = ? AND status = 'dispatched'`, result.Status, resultJSON, result.Error, time.Now().UTC(), jobID, worker.ID, result.DispatchToken)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to store job result")
		return
	}
	affected, err := updated.RowsAffected()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to verify job result")
		return
	}
	if affected != 1 {
		writeError(w, http.StatusConflict, "job dispatch is no longer current")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
