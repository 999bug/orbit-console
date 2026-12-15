package control

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode"

	"orbit-console/internal/shared"
)

var supportedWorkerOperations = map[string]bool{
	"hdfs.cluster.test":       true,
	"hdfs.fs.list":            true,
	"hdfs.fs.stat":            true,
	"hdfs.fs.mkdir":           true,
	"hdfs.fs.write":           true,
	"hdfs.fs.read":            true,
	"hdfs.fs.rename":          true,
	"hdfs.fs.delete":          true,
	"hdfs.test.run":           true,
	"hive.cluster.test":       true,
	"hive.databases.list":     true,
	"hive.database.create":    true,
	"hive.database.drop":      true,
	"hive.tables.list":        true,
	"hive.table.describe":     true,
	"hive.table.query":        true,
	"hive.sql.readonly":       true,
	"hive.table.create":       true,
	"hive.table.drop":         true,
	"hive.table.rename":       true,
	"hive.table.columns.add":  true,
	"hive.partitions.list":    true,
	"hive.partition.add":      true,
	"hive.partition.drop":     true,
	"hive.rows.insert":        true,
	"hive.table.truncate":     true,
	"hive.test.run":           true,
	"hbase.cluster.test":      true,
	"hbase.namespaces.list":   true,
	"hbase.namespace.create":  true,
	"hbase.namespace.delete":  true,
	"hbase.tables.list":       true,
	"hbase.table.describe":    true,
	"hbase.table.create":      true,
	"hbase.table.drop":        true,
	"hbase.table.truncate":    true,
	"hbase.rows.get":          true,
	"hbase.rows.scan":         true,
	"hbase.rows.put":          true,
	"hbase.rows.delete":       true,
	"hbase.test.run":          true,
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
	"kudu.table.truncate":     true,
	"kudu.tables.drop":        true,
	"kudu.db.drop":            true,
	"kudu.table.drop_prefix":  true,
	"kudu.table.drop_suffix":  true,
	"kudu.test.run":           true,
	"kudu.tables.autocreate":  true,
	"kudu.compare.run":        true,
	"kudu.table.replicas":     true,
}

const workerJobLease = 90 * time.Second
const uncertainDestructiveResult = "dispatch lease expired after a destructive operation started; outcome is uncertain and the job was not replayed"

const workerJobColumns = `id, worker_id, cluster_id, operation, payload, status, result, error, dispatch_token, created_at, updated_at, lease_expires_at, progress_processed, progress_deleted, progress_failed, progress_total_estimate, progress_message, cancel_requested, idempotency_key, attempt`

type workerJobError struct {
	status  int
	code    string
	message string
}

func (e *workerJobError) Error() string { return e.message }

func jobConflict(message string) error {
	return &workerJobError{status: http.StatusConflict, code: "JOB_CONFLICT", message: message}
}

func invalidJob(message string) error {
	return &workerJobError{status: http.StatusBadRequest, message: message}
}

func writeWorkerJobError(w http.ResponseWriter, err error) {
	var apiErr *workerJobError
	if errors.As(err, &apiErr) {
		if apiErr.code != "" {
			writeJSON(w, apiErr.status, map[string]string{"error": apiErr.message, "code": apiErr.code})
			return
		}
		writeError(w, apiErr.status, apiErr.message)
		return
	}
	writeError(w, http.StatusBadRequest, err.Error())
}

func scanWorkerJob(scanner rowScanner) (shared.WorkerJob, error) {
	var job shared.WorkerJob
	var payload, result sql.NullString
	var lease sql.NullTime
	var cancelRequested int
	if err := scanner.Scan(
		&job.ID, &job.WorkerID, &job.ClusterID, &job.Operation, &payload, &job.Status,
		&result, &job.Error, &job.DispatchToken, &job.CreatedAt, &job.UpdatedAt, &lease,
		&job.Progress.Processed, &job.Progress.Deleted, &job.Progress.Failed,
		&job.Progress.TotalEstimate, &job.Progress.Message, &cancelRequested,
		&job.IdempotencyKey, &job.Attempt,
	); err != nil {
		return job, err
	}
	job.Payload = json.RawMessage(payload.String)
	if job.Operation == "kudu.compare.run" {
		var envelope workerJobEnvelope
		if json.Unmarshal(job.Payload, &envelope) == nil && envelope.TargetCluster != nil {
			job.TargetCluster = &shared.WorkerJobTargetCluster{
				ID: envelope.TargetCluster.ID, Name: envelope.TargetCluster.Name, Type: envelope.TargetCluster.Type,
				Config: envelope.TargetCluster.Config, Enabled: envelope.TargetCluster.Enabled,
			}
		}
	}
	if result.Valid && result.String != "" {
		job.Result = json.RawMessage(result.String)
	}
	if lease.Valid {
		value := lease.Time
		job.ExpiresAt = &value
	}
	job.CancelRequested = cancelRequested == 1
	return job, nil
}

func (s *Server) workerJobByID(id string) (shared.WorkerJob, error) {
	return scanWorkerJob(s.db.QueryRow(`SELECT `+workerJobColumns+` FROM worker_jobs WHERE id = ?`, id))
}

func workerJobForBrowser(job shared.WorkerJob) shared.WorkerJob {
	if job.Operation == "kudu.compare.run" && job.TargetCluster != nil {
		job.TargetCluster = &shared.WorkerJobTargetCluster{
			ID: job.TargetCluster.ID, Name: job.TargetCluster.Name, Type: job.TargetCluster.Type, Enabled: job.TargetCluster.Enabled,
		}
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(job.Payload, &envelope); err != nil {
		return job
	}
	changed := false
	if rawCluster, ok := envelope["cluster"]; ok {
		var cluster shared.Cluster
		if json.Unmarshal(rawCluster, &cluster) == nil {
			cluster.Config = clusterConfigForBrowser(cluster.Type, cluster.Config)
			if encoded, err := json.Marshal(cluster); err == nil {
				envelope["cluster"] = encoded
				changed = true
			}
		}
	}
	if job.Operation == "kudu.compare.run" {
		if rawTarget, ok := envelope["target_cluster"]; ok {
			var target shared.Cluster
			if json.Unmarshal(rawTarget, &target) == nil {
				safeTarget, err := json.Marshal(shared.WorkerJobTargetCluster{
					ID: target.ID, Name: target.Name, Type: target.Type, Enabled: target.Enabled,
				})
				if err == nil {
					envelope["target_cluster"] = safeTarget
					changed = true
				}
			}
		}
	}
	if changed {
		if payload, err := json.Marshal(envelope); err == nil {
			job.Payload = payload
		}
	}
	return job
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
			jobs = append(jobs, workerJobForBrowser(job))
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
	job, err := s.createWorkerJobWithIdempotency(user, r, workerID, cluster, request.Operation, request.Payload, request.IdempotencyKey)
	if err != nil {
		writeWorkerJobError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, workerJobForBrowser(job))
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
		jobs = append(jobs, workerJobForBrowser(job))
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
	writeJSON(w, http.StatusOK, workerJobForBrowser(job))
}

func (s *Server) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	jobID := r.PathValue("id")
	now := time.Now().UTC()
	tx, err := s.db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to cancel job")
		return
	}
	defer tx.Rollback()
	job, err := scanWorkerJob(tx.QueryRow(`SELECT `+workerJobColumns+` FROM worker_jobs WHERE id = ?`, jobID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "job not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to load job")
		return
	}
	switch job.Status {
	case "pending":
		_, err = tx.Exec(`UPDATE worker_jobs SET status = 'canceled', cancel_requested = 1, dispatch_token = '', lease_expires_at = NULL, updated_at = ? WHERE id = ?`, now, jobID)
		if err == nil {
			err = releaseResourceLocksTx(tx, jobID)
		}
		if err == nil {
			err = finishScheduleRunForJobTx(tx, jobID, "canceled", "canceled", nil, now.UnixMilli())
		}
	case "dispatched", "running":
		_, err = tx.Exec(`UPDATE worker_jobs SET cancel_requested = 1, updated_at = ? WHERE id = ?`, now, jobID)
	default:
		err = nil
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to cancel job")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to cancel job")
		return
	}
	s.audit(user, r, "worker.job.cancel", "worker_job", jobID, map[string]any{"operation": job.Operation})
	job, err = s.workerJobByID(jobID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load job")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		shared.WorkerJob
		OK    bool   `json:"ok"`
		State string `json:"state"`
	}{WorkerJob: workerJobForBrowser(job), OK: true, State: job.Status})
}

func (s *Server) createWorkerJob(user authUser, r *http.Request, workerID int64, cluster shared.Cluster, operation string, payload json.RawMessage) (shared.WorkerJob, error) {
	return s.createWorkerJobWithIdempotency(user, r, workerID, cluster, operation, payload, "")
}

func (s *Server) createWorkerJobWithIdempotency(user authUser, r *http.Request, workerID int64, cluster shared.Cluster, operation string, payload json.RawMessage, idempotencyKey string) (shared.WorkerJob, error) {
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if len(idempotencyKey) > 200 || strings.IndexFunc(idempotencyKey, unicode.IsControl) >= 0 {
		return shared.WorkerJob{}, invalidJob("invalid idempotency key")
	}
	tx, err := s.db.Begin()
	if err != nil {
		return shared.WorkerJob{}, fmt.Errorf("failed to queue job: %w", err)
	}
	defer tx.Rollback()
	job, created, err := s.createWorkerJobTx(tx, workerID, cluster, operation, payload, idempotencyKey)
	if err != nil {
		return shared.WorkerJob{}, err
	}
	if err := tx.Commit(); err != nil {
		return shared.WorkerJob{}, fmt.Errorf("failed to queue job: %w", err)
	}
	if created {
		s.audit(user, r, "worker.job.create", "worker_job", job.ID, map[string]any{"worker_id": workerID, "cluster_id": cluster.ID, "operation": job.Operation})
	}
	return job, nil
}

func (s *Server) createWorkerJobTx(tx *sql.Tx, workerID int64, cluster shared.Cluster, operation string, payload json.RawMessage, idempotencyKey string) (shared.WorkerJob, bool, error) {
	operation = strings.ToLower(strings.TrimSpace(operation))
	if !supportedWorkerOperations[operation] {
		return shared.WorkerJob{}, false, invalidJob(fmt.Sprintf("unsupported operation for %s cluster", cluster.Type))
	}
	if len(payload) == 0 || string(payload) == "null" {
		payload = json.RawMessage(`{}`)
	}
	if !json.Valid(payload) {
		return shared.WorkerJob{}, false, invalidJob("invalid job payload")
	}
	var canonicalErr error
	operation, payload, canonicalErr = canonicalizeWorkerJobOperation(operation, payload)
	if canonicalErr != nil {
		return shared.WorkerJob{}, false, canonicalErr
	}
	currentCluster, err := clusterByIDTx(tx, cluster.ID)
	if err != nil {
		return shared.WorkerJob{}, false, invalidJob("cluster not found")
	}
	cluster = currentCluster
	if idempotencyKey != "" {
		existing, queryErr := scanWorkerJob(tx.QueryRow(`SELECT `+workerJobColumns+` FROM worker_jobs WHERE worker_id = ? AND idempotency_key = ?`, workerID, idempotencyKey))
		if queryErr == nil {
			if existing.Operation == operation && existing.ClusterID == cluster.ID && sameJobRequest(existing.Payload, payload) {
				return existing, false, nil
			}
			return shared.WorkerJob{}, false, &workerJobError{status: http.StatusConflict, code: "IDEMPOTENCY_CONFLICT", message: "idempotency key was already used for a different job"}
		}
		if !errors.Is(queryErr, sql.ErrNoRows) {
			return shared.WorkerJob{}, false, fmt.Errorf("failed to check idempotency key: %w", queryErr)
		}
	}
	if !strings.HasPrefix(operation, cluster.Type+".") {
		return shared.WorkerJob{}, false, invalidJob(fmt.Sprintf("unsupported operation for %s cluster", cluster.Type))
	}
	if !cluster.Enabled {
		return shared.WorkerJob{}, false, invalidJob("cluster is disabled")
	}
	worker, err := scanWorker(tx.QueryRow(`SELECT `+workerColumns+` FROM workers WHERE id = ?`, workerID))
	if err != nil {
		return shared.WorkerJob{}, false, invalidJob("worker not found")
	}
	if !workerHasCapability(worker, cluster.Type) {
		return shared.WorkerJob{}, false, invalidJob(fmt.Sprintf("worker does not support %s", cluster.Type))
	}
	if cluster.Type == "hdfs" || cluster.Type == "hive" || cluster.Type == "hbase" {
		if clusterPlatform(cluster) == "" || worker.Platform != clusterPlatform(cluster) {
			return shared.WorkerJob{}, false, invalidJob(fmt.Sprintf("worker platform %q does not match cluster platform %q", worker.Platform, clusterPlatform(cluster)))
		}
	}
	if !workerOnline(worker) {
		return shared.WorkerJob{}, false, invalidJob("worker is offline")
	}
	if err := validateDatasourceJob(cluster, operation, payload); err != nil {
		return shared.WorkerJob{}, false, err
	}
	envelope, locks, err := s.prepareWorkerJobPayloadTx(tx, cluster, operation, payload)
	if err != nil {
		return shared.WorkerJob{}, false, err
	}
	id, err := randomToken("job_", 16)
	if err != nil {
		return shared.WorkerJob{}, false, fmt.Errorf("failed to create job id")
	}
	now := time.Now().UTC()
	_, err = tx.Exec(`INSERT INTO worker_jobs(id, worker_id, cluster_id, operation, payload, status, idempotency_key, created_at, updated_at) VALUES(?, ?, ?, ?, ?, 'pending', ?, ?, ?)`, id, workerID, cluster.ID, operation, string(envelope), idempotencyKey, now, now)
	if err != nil {
		return shared.WorkerJob{}, false, fmt.Errorf("failed to queue job: %w", err)
	}
	if err := acquireResourceLocksTx(tx, id, locks, now); err != nil {
		return shared.WorkerJob{}, false, err
	}
	job, err := scanWorkerJob(tx.QueryRow(`SELECT `+workerJobColumns+` FROM worker_jobs WHERE id = ?`, id))
	if err != nil {
		return shared.WorkerJob{}, false, fmt.Errorf("failed to load job: %w", err)
	}
	return job, true, nil
}

func sameJobRequest(storedEnvelope, request json.RawMessage) bool {
	var envelope struct {
		Request json.RawMessage `json:"request"`
	}
	if err := json.Unmarshal(storedEnvelope, &envelope); err != nil {
		return false
	}
	left, err := canonicalJSON(envelope.Request)
	if err != nil {
		return false
	}
	right, err := canonicalJSON(request)
	return err == nil && string(left) == string(right)
}

func canonicalJSON(raw json.RawMessage) ([]byte, error) {
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	return json.Marshal(value)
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
	if err := s.injectWorkerJobSecrets(job); err != nil {
		log.Printf("worker job %s secret injection failed: %v", job.ID, err)
		writeError(w, http.StatusInternalServerError, "failed to prepare job credentials")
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
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := recoverExpiredWorkerJobsTx(tx, now); err != nil {
		return nil, err
	}
	job, err := scanWorkerJob(tx.QueryRow(`UPDATE worker_jobs SET status = 'dispatched', dispatch_token = ?, lease_expires_at = ?, attempt = attempt + 1, updated_at = ? WHERE id = (
		SELECT id FROM worker_jobs
		WHERE worker_id = ? AND status = 'pending'
		ORDER BY created_at LIMIT 1
	) RETURNING `+workerJobColumns, dispatchToken, now.Add(workerJobLease), now, workerID))
	if errors.Is(err, sql.ErrNoRows) {
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`UPDATE kudu_resource_locks SET lease_expires_at = ? WHERE job_id = ?`, now.Add(workerJobLease), job.ID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &job, nil
}

func (s *Server) handleWorkerJobProgress(w http.ResponseWriter, r *http.Request) {
	worker, ok := s.requireWorker(w, r)
	if !ok {
		return
	}
	var progress shared.WorkerJobProgressRequest
	if err := readJSON(r, &progress); err != nil {
		writeError(w, http.StatusBadRequest, "invalid job progress")
		return
	}
	if progress.DispatchToken == "" || progress.Processed < 0 || progress.Deleted < 0 || progress.Failed < 0 || progress.TotalEstimate < 0 || len(progress.Message) > 4000 {
		writeError(w, http.StatusBadRequest, "invalid job progress")
		return
	}
	now := time.Now().UTC()
	tx, err := s.db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to store job progress")
		return
	}
	defer tx.Rollback()
	updated, err := tx.Exec(`UPDATE worker_jobs SET status = 'running', progress_processed = MAX(progress_processed, ?), progress_deleted = MAX(progress_deleted, ?), progress_failed = MAX(progress_failed, ?), progress_total_estimate = MAX(progress_total_estimate, ?), progress_message = ?, lease_expires_at = ?, updated_at = ? WHERE id = ? AND worker_id = ? AND dispatch_token = ? AND status IN ('dispatched', 'running')`,
		progress.Processed, progress.Deleted, progress.Failed, progress.TotalEstimate, progress.Message, now.Add(workerJobLease), now, r.PathValue("id"), worker.ID, progress.DispatchToken)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to store job progress")
		return
	}
	affected, err := updated.RowsAffected()
	if err != nil || affected != 1 {
		writeError(w, http.StatusConflict, "job dispatch is no longer current")
		return
	}
	if _, err := tx.Exec(`UPDATE kudu_resource_locks SET lease_expires_at = ? WHERE job_id = ?`, now.Add(workerJobLease), r.PathValue("id")); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to renew job lease")
		return
	}
	var cancelRequested int
	if err := tx.QueryRow(`SELECT cancel_requested FROM worker_jobs WHERE id = ?`, r.PathValue("id")).Scan(&cancelRequested); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load cancellation state")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to store job progress")
		return
	}
	writeJSON(w, http.StatusOK, shared.WorkerJobProgressResponse{CancelRequested: cancelRequested == 1})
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
	if result.Status != "success" && result.Status != "failed" && result.Status != "canceled" {
		writeError(w, http.StatusBadRequest, "invalid result status")
	}
	if result.DispatchToken == "" {
		writeError(w, http.StatusBadRequest, "dispatch token is required")
	}
	if len(result.Result) > 0 && !json.Valid(result.Result) {
		writeError(w, http.StatusBadRequest, "invalid job result")
	}
	jobID := r.PathValue("id")
	now := time.Now().UTC()
	tx, err := s.db.Begin()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to store job result")
		return
	}
	defer tx.Rollback()
	resultJSON := "null"
	if len(result.Result) > 0 {
		resultJSON = string(result.Result)
	}
	updated, err := tx.Exec(`UPDATE worker_jobs SET status = ?, result = ?, error = ?, lease_expires_at = NULL, updated_at = ? WHERE id = ? AND worker_id = ? AND dispatch_token = ? AND status IN ('dispatched', 'running')`, result.Status, resultJSON, result.Error, now, jobID, worker.ID, result.DispatchToken)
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
	if err := releaseResourceLocksTx(tx, jobID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to release job resources")
		return
	}
	message := result.Error
	if message == "" {
		message = scheduleResultMessage(result.Status, result.Result)
	}
	if err := finishScheduleRunForJobTx(tx, jobID, result.Status, message, result.Result, now.UnixMilli()); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to finish scheduled run")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to store job result")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) recoverWorkerState() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := recoverExpiredWorkerJobsTx(tx, time.Now().UTC()); err != nil {
		return err
	}
	if err := reconcileScheduleRunsTx(tx, time.Now().UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Server) recoverExpiredWorkerJobs() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := recoverExpiredWorkerJobsTx(tx, time.Now().UTC()); err != nil {
		return err
	}
	return tx.Commit()
}

func recoverExpiredWorkerJobsTx(tx *sql.Tx, now time.Time) error {
	rows, err := tx.Query(`SELECT id, operation, cancel_requested, lease_expires_at FROM worker_jobs WHERE status IN ('dispatched', 'running') AND lease_expires_at IS NOT NULL`)
	if err != nil {
		return err
	}
	expired := make([]struct {
		id              string
		operation       string
		cancelRequested int
	}, 0)
	for rows.Next() {
		var item struct {
			id              string
			operation       string
			cancelRequested int
		}
		var lease time.Time
		if err := rows.Scan(&item.id, &item.operation, &item.cancelRequested, &lease); err != nil {
			rows.Close()
			return err
		}
		if !lease.After(now) {
			expired = append(expired, item)
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, item := range expired {
		if destructiveWorkerOperation(item.operation) {
			if _, err := tx.Exec(`UPDATE worker_jobs SET status = 'failed', error = ?, lease_expires_at = NULL, updated_at = ? WHERE id = ?`, uncertainDestructiveResult, now, item.id); err != nil {
				return err
			}
			if err := releaseResourceLocksTx(tx, item.id); err != nil {
				return err
			}
			if err := finishScheduleRunForJobTx(tx, item.id, "failed", uncertainDestructiveResult, nil, now.UnixMilli()); err != nil {
				return err
			}
			continue
		}
		if item.cancelRequested == 1 {
			if _, err := tx.Exec(`UPDATE worker_jobs SET status = 'canceled', error = 'canceled after dispatch lease expired', lease_expires_at = NULL, updated_at = ? WHERE id = ?`, now, item.id); err != nil {
				return err
			}
			if err := releaseResourceLocksTx(tx, item.id); err != nil {
				return err
			}
			if err := finishScheduleRunForJobTx(tx, item.id, "canceled", "canceled after dispatch lease expired", nil, now.UnixMilli()); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.Exec(`UPDATE worker_jobs SET status = 'pending', dispatch_token = '', lease_expires_at = NULL, updated_at = ? WHERE id = ?`, now, item.id); err != nil {
			return err
		}
	}
	rows, err = tx.Query(`SELECT id, operation FROM worker_jobs WHERE status = 'pending' AND attempt > 0`)
	if err != nil {
		return err
	}
	requeuedDestructive := make([]string, 0)
	for rows.Next() {
		var id, operation string
		if err := rows.Scan(&id, &operation); err != nil {
			rows.Close()
			return err
		}
		if destructiveWorkerOperation(operation) {
			requeuedDestructive = append(requeuedDestructive, id)
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, id := range requeuedDestructive {
		if _, err := tx.Exec(`UPDATE worker_jobs SET status = 'failed', error = ?, lease_expires_at = NULL, updated_at = ? WHERE id = ?`, uncertainDestructiveResult, now, id); err != nil {
			return err
		}
		if err := releaseResourceLocksTx(tx, id); err != nil {
			return err
		}
		if err := finishScheduleRunForJobTx(tx, id, "failed", uncertainDestructiveResult, nil, now.UnixMilli()); err != nil {
			return err
		}
	}
	_, err = tx.Exec(`DELETE FROM kudu_resource_locks WHERE NOT EXISTS (
		SELECT 1 FROM worker_jobs WHERE worker_jobs.id = kudu_resource_locks.job_id AND worker_jobs.status IN ('pending', 'dispatched', 'running')
	)`)
	return err
}

func (s *Server) injectWorkerJobSecrets(job *shared.WorkerJob) error {
	if job == nil || len(job.Payload) == 0 {
		return nil
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(job.Payload, &envelope); err != nil {
		return nil
	}
	rawCluster, ok := envelope["cluster"]
	if !ok {
		return nil
	}
	var cluster shared.Cluster
	if err := json.Unmarshal(rawCluster, &cluster); err != nil {
		return nil
	}
	if cluster.Type != "hive" {
		return nil
	}
	ciphertext, _ := cluster.Config["password_ciphertext"].(string)
	if ciphertext == "" && cluster.Config["password"] == nil {
		return nil
	}
	config := make(map[string]any, len(cluster.Config))
	for key, value := range cluster.Config {
		config[key] = value
	}
	delete(config, "password_ciphertext")
	delete(config, "password_configured")
	if ciphertext != "" {
		password, err := s.decryptClusterPassword(cluster)
		if err != nil {
			return err
		}
		if password != "" {
			config["password"] = password
		} else {
			delete(config, "password")
		}
	}
	cluster.Config = config
	encoded, err := json.Marshal(cluster)
	if err != nil {
		return err
	}
	envelope["cluster"] = encoded
	payload, err := json.Marshal(envelope)
	if err != nil {
		return err
	}
	job.Payload = payload
	return nil
}

func destructiveWorkerOperation(operation string) bool {
	switch strings.ToLower(strings.TrimSpace(operation)) {
	case "kudu.table.drop", "kudu.table.rename", "kudu.table.columns.add", "kudu.table.columns.drop", "kudu.rows.mutate", "kudu.table.truncate", "kudu.tables.drop", "kudu.test.run", "kudu.table.replicas":
		return true
	case "hdfs.fs.write", "hdfs.fs.rename", "hdfs.fs.delete", "hdfs.test.run",
		"hive.database.drop", "hive.table.drop", "hive.table.rename", "hive.table.columns.add",
		"hive.partition.add", "hive.partition.drop", "hive.rows.insert", "hive.table.truncate", "hive.test.run",
		"hbase.namespace.delete", "hbase.table.drop", "hbase.table.truncate", "hbase.rows.put", "hbase.rows.delete", "hbase.test.run":
		return true
	default:
		return false
	}
}
