package control

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"orbit-console/internal/shared"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

func openDatabase(path string) (*sql.DB, error) {
	dsn := path
	if !strings.Contains(dsn, "?") {
		dsn += "?_txlock=immediate"
	} else if !strings.Contains(dsn, "_txlock=") {
		dsn += "&_txlock=immediate"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, statement := range []string{
		`PRAGMA foreign_keys = ON`,
		`PRAGMA journal_mode = WAL`,
		`PRAGMA busy_timeout = 5000`,
	} {
		if _, err := db.Exec(statement); err != nil {
			db.Close()
			return nil, err
		}
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	_ = os.Chmod(path, 0o600)
	return db, nil
}

func migrate(db *sql.DB) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS users (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			username TEXT NOT NULL UNIQUE,
			password_hash TEXT NOT NULL,
			role TEXT NOT NULL DEFAULT 'admin',
			session_version INTEGER NOT NULL DEFAULT 0,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS hosts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '',
			allowed_roots TEXT NOT NULL DEFAULT '[]',
			status TEXT NOT NULL DEFAULT 'offline',
			last_seen_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			agent_version TEXT NOT NULL DEFAULT '',
			os TEXT NOT NULL DEFAULT '',
			arch TEXT NOT NULL DEFAULT '',
			hostname TEXT NOT NULL DEFAULT '',
			enrollment_token_hash TEXT NOT NULL DEFAULT '',
			enrollment_expires_at DATETIME,
			enrollment_used_at DATETIME,
			agent_token_hash TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS change_tasks (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			host_id INTEGER NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
			name TEXT NOT NULL,
			schedule TEXT NOT NULL DEFAULT 'cron',
			cron TEXT NOT NULL,
			timezone TEXT NOT NULL,
			root TEXT NOT NULL,
			steps TEXT NOT NULL DEFAULT '[]',
			enabled INTEGER NOT NULL DEFAULT 1,
			dry_run INTEGER NOT NULL DEFAULT 0,
			stop_on_error INTEGER NOT NULL DEFAULT 1,
			timeout_seconds INTEGER NOT NULL DEFAULT 300,
			max_files INTEGER NOT NULL DEFAULT 100,
			max_bytes INTEGER NOT NULL DEFAULT 1073741824,
			version INTEGER NOT NULL DEFAULT 1,
			next_run_at DATETIME,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS commands (
			id TEXT PRIMARY KEY,
			host_id INTEGER NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
			type TEXT NOT NULL,
			payload TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			dispatched_at DATETIME,
			lease_expires_at DATETIME,
			dispatch_token TEXT NOT NULL DEFAULT '',
			result TEXT,
			error TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			expires_at DATETIME NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS task_runs (
			id TEXT PRIMARY KEY,
			host_id INTEGER NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
			task_id INTEGER NOT NULL,
			task_name TEXT NOT NULL,
			trigger TEXT NOT NULL,
			status TEXT NOT NULL,
			started_at DATETIME NOT NULL,
			finished_at DATETIME,
			stats TEXT NOT NULL DEFAULT '{}',
			step_logs TEXT NOT NULL DEFAULT '[]',
			error TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS artifacts (
			id TEXT PRIMARY KEY,
			host_id INTEGER NOT NULL DEFAULT 0,
			command_id TEXT NOT NULL DEFAULT '',
			original_name TEXT NOT NULL,
			path TEXT NOT NULL,
			size INTEGER NOT NULL,
			content_type TEXT NOT NULL DEFAULT 'application/octet-stream',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			expires_at DATETIME NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS audit_logs (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			user_id INTEGER,
			username TEXT NOT NULL,
			action TEXT NOT NULL,
			target_type TEXT NOT NULL,
			target_id TEXT NOT NULL,
			detail TEXT NOT NULL DEFAULT '{}',
			ip TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS ssh_credentials (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL UNIQUE,
			username TEXT NOT NULL,
			password_ciphertext BLOB NOT NULL,
			sudo_password_ciphertext BLOB NOT NULL,
			port INTEGER NOT NULL DEFAULT 22,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS workers (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL UNIQUE,
			platform TEXT NOT NULL DEFAULT '',
			capabilities TEXT NOT NULL DEFAULT '[]',
			status TEXT NOT NULL DEFAULT 'offline',
			last_seen_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			version TEXT NOT NULL DEFAULT '',
			os TEXT NOT NULL DEFAULT '',
			arch TEXT NOT NULL DEFAULT '',
			hostname TEXT NOT NULL DEFAULT '',
			enrollment_token_hash TEXT NOT NULL DEFAULT '',
			enrollment_expires_at DATETIME,
			enrollment_used_at DATETIME,
			worker_token_hash TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS clusters (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL UNIQUE,
			type TEXT NOT NULL,
			config TEXT NOT NULL DEFAULT '{}',
			enabled INTEGER NOT NULL DEFAULT 1,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS worker_jobs (
			id TEXT PRIMARY KEY,
			worker_id INTEGER NOT NULL REFERENCES workers(id) ON DELETE CASCADE,
			cluster_id INTEGER NOT NULL REFERENCES clusters(id) ON DELETE CASCADE,
			operation TEXT NOT NULL,
			payload TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending', 'dispatched', 'running', 'success', 'failed', 'canceled')),
			dispatch_token TEXT NOT NULL DEFAULT '',
			result TEXT,
			error TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			lease_expires_at DATETIME,
			progress_processed INTEGER NOT NULL DEFAULT 0,
			progress_deleted INTEGER NOT NULL DEFAULT 0,
			progress_failed INTEGER NOT NULL DEFAULT 0,
			progress_total_estimate INTEGER NOT NULL DEFAULT 0,
			progress_message TEXT NOT NULL DEFAULT '',
			cancel_requested INTEGER NOT NULL DEFAULT 0,
			idempotency_key TEXT NOT NULL DEFAULT '',
			attempt INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE IF NOT EXISTS kudu_resource_locks (
			cluster_id INTEGER NOT NULL,
			resource_key TEXT NOT NULL,
			job_id TEXT NOT NULL REFERENCES worker_jobs(id) ON DELETE CASCADE,
			acquired_at DATETIME NOT NULL,
			lease_expires_at DATETIME,
			PRIMARY KEY(cluster_id, resource_key)
		)`,
		`CREATE TABLE IF NOT EXISTS kudu_test_schedules (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			cluster_id INTEGER NOT NULL REFERENCES clusters(id) ON DELETE CASCADE,
			enabled INTEGER NOT NULL DEFAULT 1,
			interval_seconds INTEGER NOT NULL,
			max_runs INTEGER,
			end_at_ms INTEGER,
			tables TEXT NOT NULL DEFAULT '[]',
			actions TEXT NOT NULL DEFAULT '{}',
			run_count INTEGER NOT NULL DEFAULT 0,
			next_run_at_ms INTEGER,
			last_run_at_ms INTEGER,
			last_state TEXT NOT NULL DEFAULT '',
			last_message TEXT NOT NULL DEFAULT '',
			created_at_ms INTEGER NOT NULL,
			updated_at_ms INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS kudu_test_schedule_runs (
			id TEXT PRIMARY KEY,
			schedule_id TEXT NOT NULL REFERENCES kudu_test_schedules(id) ON DELETE CASCADE,
			job_id TEXT NOT NULL DEFAULT '',
			trigger TEXT NOT NULL,
			started_at_ms INTEGER NOT NULL,
			finished_at_ms INTEGER,
			state TEXT NOT NULL,
			message TEXT NOT NULL DEFAULT '',
			tables TEXT NOT NULL DEFAULT '[]'
		)`,
		`CREATE INDEX IF NOT EXISTS idx_tasks_host ON change_tasks(host_id)`,
		`CREATE INDEX IF NOT EXISTS idx_commands_host_status ON commands(host_id, status, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_runs_host_created ON task_runs(host_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_runs_task_created ON task_runs(task_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_created ON audit_logs(created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_worker_jobs_pending ON worker_jobs(worker_id, status, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_worker_jobs_cluster ON worker_jobs(cluster_id, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_kudu_locks_job ON kudu_resource_locks(job_id)`,
		`CREATE INDEX IF NOT EXISTS idx_kudu_schedules_due ON kudu_test_schedules(enabled, next_run_at_ms)`,
		`CREATE INDEX IF NOT EXISTS idx_kudu_schedule_runs_schedule ON kudu_test_schedule_runs(schedule_id, started_at_ms DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_kudu_schedule_runs_job ON kudu_test_schedule_runs(job_id)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_kudu_schedule_runs_unique_job ON kudu_test_schedule_runs(job_id) WHERE job_id <> ''`,
		`CREATE TABLE IF NOT EXISTS test_schedules (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			cluster_id INTEGER NOT NULL REFERENCES clusters(id) ON DELETE CASCADE,
			enabled INTEGER NOT NULL DEFAULT 1,
			interval_seconds INTEGER NOT NULL,
			max_runs INTEGER,
			end_at_ms INTEGER,
			targets TEXT NOT NULL DEFAULT '[]',
			actions TEXT NOT NULL DEFAULT '{}',
			run_count INTEGER NOT NULL DEFAULT 0,
			next_run_at_ms INTEGER,
			last_run_at_ms INTEGER,
			last_state TEXT NOT NULL DEFAULT '',
			last_message TEXT NOT NULL DEFAULT '',
			created_at_ms INTEGER NOT NULL,
			updated_at_ms INTEGER NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS test_schedule_runs (
			id TEXT PRIMARY KEY,
			schedule_id TEXT NOT NULL REFERENCES test_schedules(id) ON DELETE CASCADE,
			job_id TEXT NOT NULL DEFAULT '',
			trigger TEXT NOT NULL,
			started_at_ms INTEGER NOT NULL,
			finished_at_ms INTEGER,
			state TEXT NOT NULL,
			message TEXT NOT NULL DEFAULT '',
			results TEXT NOT NULL DEFAULT '[]'
		)`,
		`CREATE INDEX IF NOT EXISTS idx_test_schedules_due ON test_schedules(enabled, next_run_at_ms)`,
		`CREATE INDEX IF NOT EXISTS idx_test_schedule_runs_schedule ON test_schedule_runs(schedule_id, started_at_ms DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_test_schedule_runs_job ON test_schedule_runs(job_id)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_test_schedule_runs_unique_job ON test_schedule_runs(job_id) WHERE job_id <> ''`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}
	for _, column := range []struct {
		table      string
		name       string
		definition string
	}{
		{table: "users", name: "session_version", definition: "INTEGER NOT NULL DEFAULT 0"},
		{table: "commands", name: "dispatched_at", definition: "DATETIME"},
		{table: "commands", name: "lease_expires_at", definition: "DATETIME"},
		{table: "commands", name: "dispatch_token", definition: "TEXT NOT NULL DEFAULT ''"},
		{table: "worker_jobs", name: "progress_processed", definition: "INTEGER NOT NULL DEFAULT 0"},
		{table: "worker_jobs", name: "progress_deleted", definition: "INTEGER NOT NULL DEFAULT 0"},
		{table: "worker_jobs", name: "progress_failed", definition: "INTEGER NOT NULL DEFAULT 0"},
		{table: "worker_jobs", name: "progress_total_estimate", definition: "INTEGER NOT NULL DEFAULT 0"},
		{table: "worker_jobs", name: "progress_message", definition: "TEXT NOT NULL DEFAULT ''"},
		{table: "worker_jobs", name: "cancel_requested", definition: "INTEGER NOT NULL DEFAULT 0"},
		{table: "worker_jobs", name: "idempotency_key", definition: "TEXT NOT NULL DEFAULT ''"},
		{table: "worker_jobs", name: "attempt", definition: "INTEGER NOT NULL DEFAULT 0"},
		{table: "change_tasks", name: "schedule", definition: "TEXT NOT NULL DEFAULT 'cron'"},
		{table: "hosts", name: "provision_credential_id", definition: "INTEGER NOT NULL DEFAULT 0"},
		{table: "hosts", name: "provision_address", definition: "TEXT NOT NULL DEFAULT ''"},
		{table: "hosts", name: "provision_port", definition: "INTEGER NOT NULL DEFAULT 0"},
		{table: "hosts", name: "provision_fingerprint", definition: "TEXT NOT NULL DEFAULT ''"},
		{table: "hosts", name: "provision_install_root", definition: "TEXT NOT NULL DEFAULT ''"},
		{table: "hosts", name: "upgrade_state", definition: "TEXT NOT NULL DEFAULT ''"},
		{table: "hosts", name: "upgrade_error", definition: "TEXT NOT NULL DEFAULT ''"},
		{table: "workers", name: "host_id", definition: "INTEGER NOT NULL DEFAULT 0"},
		{table: "workers", name: "platform", definition: "TEXT NOT NULL DEFAULT ''"},
		{table: "workers", name: "install_state", definition: "TEXT NOT NULL DEFAULT ''"},
		{table: "workers", name: "install_error", definition: "TEXT NOT NULL DEFAULT ''"},
		{table: "workers", name: "install_progress", definition: "INTEGER NOT NULL DEFAULT 0"},
		{table: "workers", name: "install_message", definition: "TEXT NOT NULL DEFAULT ''"},
	} {
		if err := addColumnIfMissing(db, column.table, column.name, column.definition); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}
	if _, err := db.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_worker_jobs_idempotency ON worker_jobs(worker_id, idempotency_key) WHERE idempotency_key <> ''`); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	if _, err := db.Exec(`UPDATE worker_jobs SET attempt = 1 WHERE attempt = 0 AND status IN ('dispatched', 'running')`); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	if err := migrateLegacyKuduSchedules(db); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}

// 把旧 kudu_test_schedules / kudu_test_schedule_runs 幂等迁入通用调度表，旧表保留作为只读备份。
func migrateLegacyKuduSchedules(db *sql.DB) error {
	if _, err := db.Exec(`INSERT OR IGNORE INTO test_schedules(
		id, name, cluster_id, enabled, interval_seconds, max_runs, end_at_ms, targets, actions,
		run_count, next_run_at_ms, last_run_at_ms, last_state, last_message, created_at_ms, updated_at_ms
	)
	SELECT id, name, cluster_id, enabled, interval_seconds, max_runs, end_at_ms, tables, actions,
		run_count, next_run_at_ms, last_run_at_ms, last_state, last_message, created_at_ms, updated_at_ms
	FROM kudu_test_schedules`); err != nil {
		return err
	}
	rows, err := db.Query(`SELECT id, schedule_id, job_id, trigger, started_at_ms, finished_at_ms, state, message, tables FROM kudu_test_schedule_runs`)
	if err != nil {
		return err
	}
	type legacyRun struct {
		id, scheduleID, jobID, trigger, state, message string
		startedAtMs                                    int64
		finishedAtMs                                   sql.NullInt64
		results                                        string
	}
	runs := make([]legacyRun, 0)
	for rows.Next() {
		var run legacyRun
		if err := rows.Scan(&run.id, &run.scheduleID, &run.jobID, &run.trigger, &run.startedAtMs,
			&run.finishedAtMs, &run.state, &run.message, &run.results); err != nil {
			rows.Close()
			return err
		}
		runs = append(runs, run)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, run := range runs {
		results := convertLegacyKuduRunResults(run.results)
		if _, err := db.Exec(`INSERT OR IGNORE INTO test_schedule_runs(id, schedule_id, job_id, trigger, started_at_ms, finished_at_ms, state, message, results) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			run.id, run.scheduleID, run.jobID, run.trigger, run.startedAtMs, nullableInt64Value(run.finishedAtMs), run.state, run.message, results); err != nil {
			return err
		}
	}
	return nil
}

func nullableInt64Value(value sql.NullInt64) any {
	if !value.Valid {
		return nil
	}
	return value.Int64
}

func convertLegacyKuduRunResults(raw string) string {
	var legacy []struct {
		Table   string `json:"table"`
		Deleted int    `json:"deleted"`
		Added   int    `json:"added"`
		Column  string `json:"column"`
		Failed  int    `json:"failed"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(raw), &legacy); err != nil {
		return "[]"
	}
	results := make([]shared.TestTargetResult, 0, len(legacy))
	for _, item := range legacy {
		results = append(results, shared.TestTargetResult{
			Target: item.Table, Deleted: item.Deleted, Added: item.Added,
			Column: item.Column, Failed: item.Failed, Message: item.Message,
		})
	}
	encoded, err := json.Marshal(results)
	if err != nil {
		return "[]"
	}
	return string(encoded)
}

func addColumnIfMissing(db *sql.DB, table, name, definition string) error {
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return err
	}
	exists := false
	for rows.Next() {
		var cid int
		var columnName, columnType string
		var notNull, primaryKey int
		var defaultValue any
		if err := rows.Scan(&cid, &columnName, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			return err
		}
		if columnName == name {
			exists = true
		}
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if exists {
		return nil
	}
	_, err = db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + name + ` ` + definition)
	return err
}

func randomToken(prefix string, bytes int) (string, error) {
	buf := make([]byte, bytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(buf), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func ensureAdmin(db *sql.DB, username, password string) (string, error) {
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return "", err
	}
	if count > 0 {
		return "", nil
	}
	if username == "" {
		username = "admin"
	}
	generated := false
	if password == "" {
		var err error
		password, err = randomToken("", 12)
		if err != nil {
			return "", err
		}
		generated = true
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	if _, err := db.Exec(`INSERT INTO users(username, password_hash, role) VALUES(?, ?, 'admin')`, username, string(hash)); err != nil {
		return "", err
	}
	if generated {
		return password, nil
	}
	return "", nil
}

func getOrCreateSecret(db *sql.DB) (string, error) {
	var value string
	err := db.QueryRow(`SELECT value FROM settings WHERE key = 'jwt_secret'`).Scan(&value)
	if err == nil && value != "" {
		return value, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	value, err = randomToken("", 32)
	if err != nil {
		return "", err
	}
	if _, err := db.Exec(`INSERT INTO settings(key, value) VALUES('jwt_secret', ?)`, value); err != nil {
		return "", err
	}
	return value, nil
}

func marshalJSON(value any) (string, error) {
	data, err := json.Marshal(value)
	return string(data), err
}

func decodeJSON(data string, target any) error {
	if strings.TrimSpace(data) == "" {
		return nil
	}
	return json.Unmarshal([]byte(data), target)
}
