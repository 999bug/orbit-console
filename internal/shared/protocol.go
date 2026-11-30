package shared

import (
	"encoding/json"
	"time"
)

type Host struct {
	ID              int64     `json:"id"`
	Name            string    `json:"name"`
	Description     string    `json:"description,omitempty"`
	AllowedRoots    []string  `json:"allowed_roots"`
	Status          string    `json:"status"`
	LastSeenAt      time.Time `json:"last_seen_at"`
	AgentVersion    string    `json:"agent_version,omitempty"`
	OS              string    `json:"os,omitempty"`
	Arch            string    `json:"arch,omitempty"`
	Hostname        string    `json:"hostname,omitempty"`
	AgentEnrolled   bool      `json:"agent_enrolled"`
	UpgradeReady    bool      `json:"upgrade_ready"`
	UpgradeState    string    `json:"upgrade_state,omitempty"`
	UpgradeError    string    `json:"upgrade_error,omitempty"`
	EnrollmentToken string    `json:"enrollment_token,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type TaskStep struct {
	Type         string `json:"type"`
	Path         string `json:"path,omitempty"`
	Destination  string `json:"destination,omitempty"`
	Prefix       string `json:"prefix,omitempty"`
	Suffix       string `json:"suffix,omitempty"`
	Pattern      string `json:"pattern,omitempty"`
	Count        int    `json:"count,omitempty"`
	MinSize      string `json:"min_size,omitempty"`
	MaxSize      string `json:"max_size,omitempty"`
	Content      string `json:"content,omitempty"`
	Encoding     string `json:"encoding,omitempty"`
	Repeat       int    `json:"repeat,omitempty"`
	OlderThan    string `json:"older_than,omitempty"`
	Levels       int    `json:"levels,omitempty"`
	DirsPerLevel int    `json:"dirs_per_level,omitempty"`
	FilesPerDir  int    `json:"files_per_dir,omitempty"`
	DirName      string `json:"dir_name,omitempty"`
	FileName     string `json:"file_name,omitempty"`
}

type ChangeTask struct {
	ID             int64      `json:"id"`
	HostID         int64      `json:"host_id"`
	Name           string     `json:"name"`
	Schedule       string     `json:"schedule"`
	Cron           string     `json:"cron"`
	Timezone       string     `json:"timezone"`
	Root           string     `json:"root"`
	Steps          []TaskStep `json:"steps"`
	Enabled        bool       `json:"enabled"`
	DryRun         bool       `json:"dry_run"`
	StopOnError    bool       `json:"stop_on_error"`
	TimeoutSeconds int        `json:"timeout_seconds"`
	MaxFiles       int        `json:"max_files"`
	MaxBytes       int64      `json:"max_bytes"`
	Version        int64      `json:"version"`
	NextRunAt      *time.Time `json:"next_run_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type RunStats struct {
	FilesCreated  int64 `json:"files_created"`
	FilesModified int64 `json:"files_modified"`
	FilesDeleted  int64 `json:"files_deleted"`
	BytesWritten  int64 `json:"bytes_written"`
}

type StepLog struct {
	Step   int    `json:"step"`
	Type   string `json:"type"`
	Action string `json:"action"`
	Path   string `json:"path,omitempty"`
	Size   int64  `json:"size,omitempty"`
	DryRun bool   `json:"dry_run"`
	Error  string `json:"error,omitempty"`
}

type TaskRun struct {
	ID         string     `json:"id"`
	HostID     int64      `json:"host_id"`
	TaskID     int64      `json:"task_id"`
	TaskName   string     `json:"task_name"`
	Trigger    string     `json:"trigger"`
	Status     string     `json:"status"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Stats      RunStats   `json:"stats"`
	StepLogs   []StepLog  `json:"step_logs"`
	Error      string     `json:"error,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

type AgentInfo struct {
	Hostname      string `json:"hostname"`
	OS            string `json:"os"`
	Arch          string `json:"arch"`
	AgentVersion  string `json:"agent_version"`
	Kernel        string `json:"kernel,omitempty"`
	UptimeSeconds int64  `json:"uptime_seconds,omitempty"`
}

type EnrollRequest struct {
	EnrollmentToken string    `json:"enrollment_token"`
	Info            AgentInfo `json:"info"`
}

type EnrollResponse struct {
	HostID       int64        `json:"host_id"`
	AgentToken   string       `json:"agent_token"`
	AllowedRoots []string     `json:"allowed_roots"`
	Tasks        []ChangeTask `json:"tasks"`
	ServerTime   time.Time    `json:"server_time"`
}

type HeartbeatRequest struct {
	Info AgentInfo `json:"info"`
}

type HeartbeatResponse struct {
	AllowedRoots []string     `json:"allowed_roots"`
	Tasks        []ChangeTask `json:"tasks"`
	ServerTime   time.Time    `json:"server_time"`
}

type Command struct {
	ID            string          `json:"id"`
	HostID        int64           `json:"host_id"`
	Type          string          `json:"type"`
	Payload       json.RawMessage `json:"payload"`
	Status        string          `json:"status"`
	DispatchToken string          `json:"dispatch_token,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
}

type CommandResult struct {
	Status        string          `json:"status"`
	Result        json.RawMessage `json:"result,omitempty"`
	Error         string          `json:"error,omitempty"`
	DispatchToken string          `json:"dispatch_token,omitempty"`
}

type RunReport struct {
	RunID      string     `json:"run_id"`
	HostID     int64      `json:"host_id"`
	TaskID     int64      `json:"task_id"`
	TaskName   string     `json:"task_name"`
	Trigger    string     `json:"trigger"`
	Status     string     `json:"status"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Stats      RunStats   `json:"stats"`
	StepLogs   []StepLog  `json:"step_logs"`
	Error      string     `json:"error,omitempty"`
}

type FileEntry struct {
	Name     string    `json:"name"`
	Path     string    `json:"path"`
	IsDir    bool      `json:"is_dir"`
	Size     int64     `json:"size"`
	Mode     string    `json:"mode"`
	Modified time.Time `json:"modified"`
}

type FileListResult struct {
	Path    string      `json:"path"`
	Entries []FileEntry `json:"entries"`
}

type FileContentResult struct {
	Path    string `json:"path"`
	Content string `json:"content_base64"`
	Size    int64  `json:"size"`
	Hash    string `json:"hash"`
}

type DashboardStats struct {
	HostsTotal   int64     `json:"hosts_total"`
	HostsOnline  int64     `json:"hosts_online"`
	HostsPending int64     `json:"hosts_pending"`
	HostsOffline int64     `json:"hosts_offline"`
	TasksTotal   int64     `json:"tasks_total"`
	TasksEnabled int64     `json:"tasks_enabled"`
	RunsToday    int64     `json:"runs_today"`
	RunsFailed   int64     `json:"runs_failed"`
	RecentRuns   []TaskRun `json:"recent_runs"`
}

type AuditLog struct {
	ID         int64           `json:"id"`
	Username   string          `json:"username"`
	Action     string          `json:"action"`
	TargetType string          `json:"target_type"`
	TargetID   string          `json:"target_id"`
	Detail     json.RawMessage `json:"detail"`
	IP         string          `json:"ip"`
	CreatedAt  time.Time       `json:"created_at"`
}
