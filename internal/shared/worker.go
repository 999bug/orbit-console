package shared

import (
	"encoding/json"
	"time"
)

type WorkerInfo struct {
	Version  string `json:"version"`
	Hostname string `json:"hostname"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`
	Platform string `json:"platform,omitempty"`
}

type Worker struct {
	ID              int64     `json:"id"`
	Name            string    `json:"name"`
	HostID          int64     `json:"host_id,omitempty"`
	Platform        string    `json:"platform,omitempty"`
	InstallState    string    `json:"install_state,omitempty"`
	InstallError    string    `json:"install_error,omitempty"`
	InstallProgress int       `json:"install_progress,omitempty"`
	InstallMessage  string    `json:"install_message,omitempty"`
	Capabilities    []string  `json:"capabilities"`
	Status          string    `json:"status"`
	LastSeenAt      time.Time `json:"last_seen_at"`
	Version         string    `json:"version,omitempty"`
	OS              string    `json:"os,omitempty"`
	Arch            string    `json:"arch,omitempty"`
	Hostname        string    `json:"hostname,omitempty"`
	Enrolled        bool      `json:"enrolled"`
	EnrollmentToken string    `json:"enrollment_token,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type WorkerEnrollRequest struct {
	EnrollmentToken string   `json:"enrollment_token"`
	Name            string   `json:"name"`
	Capabilities    []string `json:"capabilities"`
	WorkerInfo
}

type WorkerEnrollResponse struct {
	WorkerID    int64     `json:"worker_id"`
	WorkerToken string    `json:"worker_token"`
	ServerTime  time.Time `json:"server_time"`
}

type WorkerHeartbeatRequest struct {
	WorkerInfo
}

type Cluster struct {
	ID        int64          `json:"id"`
	Name      string         `json:"name"`
	Type      string         `json:"type"`
	Config    map[string]any `json:"config"`
	Enabled   bool           `json:"enabled"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}

type WorkerJobProgress struct {
	Processed     int64  `json:"processed"`
	Deleted       int64  `json:"deleted"`
	Failed        int64  `json:"failed"`
	TotalEstimate int64  `json:"total_estimate"`
	Message       string `json:"message"`
}

type WorkerJobTargetCluster struct {
	ID      int64          `json:"id"`
	Name    string         `json:"name"`
	Type    string         `json:"type"`
	Config  map[string]any `json:"config,omitempty"`
	Enabled bool           `json:"enabled"`
}

type WorkerJob struct {
	ID              string                  `json:"id"`
	WorkerID        int64                   `json:"worker_id"`
	ClusterID       int64                   `json:"cluster_id"`
	Operation       string                  `json:"operation"`
	Payload         json.RawMessage         `json:"payload"`
	Status          string                  `json:"status"`
	Progress        WorkerJobProgress       `json:"progress"`
	Result          json.RawMessage         `json:"result,omitempty"`
	Error           string                  `json:"error,omitempty"`
	DispatchToken   string                  `json:"dispatch_token,omitempty"`
	CancelRequested bool                    `json:"cancel_requested"`
	IdempotencyKey  string                  `json:"idempotency_key,omitempty"`
	Attempt         int                     `json:"attempt"`
	TargetCluster   *WorkerJobTargetCluster `json:"target_cluster,omitempty"`
	ExpiresAt       *time.Time              `json:"expires_at,omitempty"`
	CreatedAt       time.Time               `json:"created_at"`
	UpdatedAt       time.Time               `json:"updated_at"`
}

type WorkerJobRequest struct {
	ClusterID      int64           `json:"cluster_id"`
	Operation      string          `json:"operation"`
	Payload        json.RawMessage `json:"payload"`
	IdempotencyKey string          `json:"idempotency_key,omitempty"`
}

type WorkerJobProgressRequest struct {
	DispatchToken string `json:"dispatch_token"`
	Processed     int64  `json:"processed"`
	Deleted       int64  `json:"deleted"`
	Failed        int64  `json:"failed"`
	TotalEstimate int64  `json:"total_estimate"`
	Message       string `json:"message"`
}

type WorkerJobProgressResponse struct {
	CancelRequested bool `json:"cancel_requested"`
}
