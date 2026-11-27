package shared

type KuduTestActions struct {
	DeleteRows  bool   `json:"delete_rows"`
	DeleteCount int    `json:"delete_count"`
	AddRows     bool   `json:"add_rows"`
	AddCount    int    `json:"add_count"`
	AddColumn   bool   `json:"add_column"`
	ColumnType  string `json:"column_type"`
	ColumnMode  string `json:"column_mode"`
}

type KuduTestActionsRequest struct {
	DeleteRows  *bool   `json:"delete_rows"`
	DeleteCount *int    `json:"delete_count"`
	AddRows     *bool   `json:"add_rows"`
	AddCount    *int    `json:"add_count"`
	AddColumn   *bool   `json:"add_column"`
	ColumnType  *string `json:"column_type"`
	ColumnMode  *string `json:"column_mode"`
}

type KuduTestScheduleRequest struct {
	ClusterID       int64                   `json:"cluster_id"`
	Name            string                  `json:"name"`
	Enabled         *bool                   `json:"enabled"`
	IntervalSeconds *int                    `json:"interval_seconds"`
	MaxRuns         *int                    `json:"max_runs"`
	ClearMaxRuns    bool                    `json:"clear_max_runs"`
	EndAtMs         *int64                  `json:"end_at_ms"`
	ClearEndAtMs    bool                    `json:"clear_end_at_ms"`
	Tables          []string                `json:"tables"`
	Actions         *KuduTestActionsRequest `json:"actions"`
}

type KuduTestScheduleRunRequest struct {
	IdempotencyKey string `json:"idempotency_key"`
}

type KuduTestSchedule struct {
	ID              string          `json:"id"`
	Name            string          `json:"name"`
	ClusterID       int64           `json:"cluster_id"`
	Enabled         bool            `json:"enabled"`
	IntervalSeconds int             `json:"interval_seconds"`
	MaxRuns         *int            `json:"max_runs,omitempty"`
	EndAtMs         *int64          `json:"end_at_ms,omitempty"`
	Tables          []string        `json:"tables"`
	Actions         KuduTestActions `json:"actions"`
	RunCount        int             `json:"run_count"`
	NextRunAtMs     *int64          `json:"next_run_at_ms,omitempty"`
	LastRunAtMs     *int64          `json:"last_run_at_ms,omitempty"`
	LastState       string          `json:"last_state,omitempty"`
	LastMessage     string          `json:"last_message,omitempty"`
	CreatedAtMs     int64           `json:"created_at_ms"`
	UpdatedAtMs     int64           `json:"updated_at_ms"`
}

type KuduTestTableResult struct {
	Table   string `json:"table"`
	Deleted int    `json:"deleted"`
	Added   int    `json:"added"`
	Column  string `json:"column,omitempty"`
	Failed  int    `json:"failed"`
	Message string `json:"message,omitempty"`
}

type KuduTestRun struct {
	ID           string                `json:"id"`
	ScheduleID   string                `json:"schedule_id"`
	Trigger      string                `json:"trigger"`
	StartedAtMs  int64                 `json:"started_at_ms"`
	FinishedAtMs *int64                `json:"finished_at_ms,omitempty"`
	State        string                `json:"state"`
	Message      string                `json:"message,omitempty"`
	Tables       []KuduTestTableResult `json:"tables"`
}

type KuduTestToggleRequest struct {
	Enabled *bool `json:"enabled"`
}
