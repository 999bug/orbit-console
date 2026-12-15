package shared

import "encoding/json"

// 通用测试调度（按 cluster.type 决定 targets/actions 的结构）。
type TestSchedule struct {
	ID              string          `json:"id"`
	Name            string          `json:"name"`
	ClusterID       int64           `json:"cluster_id"`
	ClusterType     string          `json:"cluster_type"`
	Enabled         bool            `json:"enabled"`
	IntervalSeconds int             `json:"interval_seconds"`
	MaxRuns         *int            `json:"max_runs,omitempty"`
	EndAtMs         *int64          `json:"end_at_ms,omitempty"`
	Targets         []string        `json:"targets"`
	Actions         json.RawMessage `json:"actions"`
	RunCount        int             `json:"run_count"`
	NextRunAtMs     *int64          `json:"next_run_at_ms,omitempty"`
	LastRunAtMs     *int64          `json:"last_run_at_ms,omitempty"`
	LastState       string          `json:"last_state"`
	LastMessage     string          `json:"last_message"`
	CreatedAtMs     int64           `json:"created_at_ms"`
	UpdatedAtMs     int64           `json:"updated_at_ms"`
}

type TestScheduleRequest struct {
	ClusterID       int64           `json:"cluster_id"`
	Name            string          `json:"name"`
	Enabled         *bool           `json:"enabled,omitempty"`
	IntervalSeconds *int            `json:"interval_seconds,omitempty"`
	MaxRuns         *int            `json:"max_runs,omitempty"`
	ClearMaxRuns    bool            `json:"clear_max_runs,omitempty"`
	EndAtMs         *int64          `json:"end_at_ms,omitempty"`
	ClearEndAtMs    bool            `json:"clear_end_at_ms,omitempty"`
	Targets         []string        `json:"targets"`
	Actions         json.RawMessage `json:"actions,omitempty"`
}

type TestScheduleRun struct {
	ID           string             `json:"id"`
	ScheduleID   string             `json:"schedule_id"`
	JobID        string             `json:"job_id,omitempty"`
	Trigger      string             `json:"trigger"`
	StartedAtMs  int64              `json:"started_at_ms"`
	FinishedAtMs *int64             `json:"finished_at_ms,omitempty"`
	State        string             `json:"state"`
	Message      string             `json:"message,omitempty"`
	Results      []TestTargetResult `json:"results"`
}

type TestTargetResult struct {
	Target   string `json:"target"`
	Deleted  int    `json:"deleted,omitempty"`
	Added    int    `json:"added,omitempty"`
	Modified int    `json:"modified,omitempty"`
	Column   string `json:"column,omitempty"`
	Failed   int    `json:"failed,omitempty"`
	Message  string `json:"message,omitempty"`
}

type TestScheduleToggleRequest struct {
	Enabled *bool `json:"enabled"`
}

type TestScheduleRunRequest struct {
	IdempotencyKey string `json:"idempotency_key"`
}

type HdfsTestRunRequest struct {
	Targets []string        `json:"targets"`
	Actions HdfsTestActions `json:"actions"`
}

type HdfsTestActions struct {
	CreateFiles bool `json:"create_files"`
	CreateCount int  `json:"create_count"`
	AppendFiles bool `json:"append_files"`
	AppendCount int  `json:"append_count"`
	DeleteFiles bool `json:"delete_files"`
	DeleteCount int  `json:"delete_count"`
	RenameFiles bool `json:"rename_files"`
	RenameCount int  `json:"rename_count"`
	MinBytes    int  `json:"min_bytes"`
	MaxBytes    int  `json:"max_bytes"`
}

type HdfsTestActionsRequest struct {
	CreateFiles *bool `json:"create_files"`
	CreateCount *int  `json:"create_count"`
	AppendFiles *bool `json:"append_files"`
	AppendCount *int  `json:"append_count"`
	DeleteFiles *bool `json:"delete_files"`
	DeleteCount *int  `json:"delete_count"`
	RenameFiles *bool `json:"rename_files"`
	RenameCount *int  `json:"rename_count"`
	MinBytes    *int  `json:"min_bytes"`
	MaxBytes    *int  `json:"max_bytes"`
}

type HiveTestRunRequest struct {
	Targets []string        `json:"targets"`
	Actions HiveTestActions `json:"actions"`
}

type HiveTestActions struct {
	InsertRows    bool   `json:"insert_rows"`
	InsertCount   int    `json:"insert_count"`
	AddColumn     bool   `json:"add_column"`
	AddPartition  bool   `json:"add_partition"`
	DropPartition bool   `json:"drop_partition"`
	Truncate      bool   `json:"truncate"`
	ColumnType    string `json:"column_type"`
}

type HiveTestActionsRequest struct {
	InsertRows    *bool   `json:"insert_rows"`
	InsertCount   *int    `json:"insert_count"`
	AddColumn     *bool   `json:"add_column"`
	AddPartition  *bool   `json:"add_partition"`
	DropPartition *bool   `json:"drop_partition"`
	Truncate      *bool   `json:"truncate"`
	ColumnType    *string `json:"column_type"`
}

type HBaseTestRunRequest struct {
	Targets []string         `json:"targets"`
	Actions HBaseTestActions `json:"actions"`
}

type HBaseTestActions struct {
	PutRows         bool   `json:"put_rows"`
	PutCount        int    `json:"put_count"`
	DeleteRows      bool   `json:"delete_rows"`
	DeleteCount     int    `json:"delete_count"`
	AddColumnFamily bool   `json:"add_column_family"`
	ColumnFamily    string `json:"column_family"`
}

type HBaseTestActionsRequest struct {
	PutRows         *bool   `json:"put_rows"`
	PutCount        *int    `json:"put_count"`
	DeleteRows      *bool   `json:"delete_rows"`
	DeleteCount     *int    `json:"delete_count"`
	AddColumnFamily *bool   `json:"add_column_family"`
	ColumnFamily    *string `json:"column_family"`
}

// HDFS / Hive / HBase 作业请求与结果模型（与 Java Worker snake_case 序列化对齐）。

type HdfsStat struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	IsDir    bool   `json:"is_dir"`
	Size     int64  `json:"size"`
	Mode     string `json:"mode"`
	Owner    string `json:"owner,omitempty"`
	Group    string `json:"group,omitempty"`
	Modified string `json:"modified,omitempty"`
}

type HdfsListResponse struct {
	Path      string     `json:"path"`
	Entries   []HdfsStat `json:"entries"`
	Truncated bool       `json:"truncated"`
}

type HdfsReadResponse struct {
	Path          string `json:"path"`
	Size          int64  `json:"size"`
	Offset        int64  `json:"offset"`
	Length        int    `json:"length"`
	Truncated     bool   `json:"truncated"`
	ContentBase64 string `json:"content_base64"`
	Text          string `json:"text,omitempty"`
}

type HdfsProbeResult struct {
	Ok          bool   `json:"ok"`
	FsDefaultFs string `json:"fs_default_fs,omitempty"`
	ElapsedMs   int64  `json:"elapsed_ms"`
	Error       string `json:"error,omitempty"`
}

type HiveProbeResult struct {
	Ok            bool   `json:"ok"`
	Version       string `json:"version,omitempty"`
	DatabaseCount int    `json:"database_count"`
	ElapsedMs     int64  `json:"elapsed_ms"`
	Error         string `json:"error,omitempty"`
}

type HBaseProbeResult struct {
	Ok             bool   `json:"ok"`
	Version        string `json:"version,omitempty"`
	NamespaceCount int    `json:"namespace_count"`
	ElapsedMs      int64  `json:"elapsed_ms"`
	Error          string `json:"error,omitempty"`
}
