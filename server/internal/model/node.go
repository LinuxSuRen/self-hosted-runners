// Package model holds persistence models, API views and request/response DTOs.
package model

import "time"

// Service and runner state enums fixed by the API contract.
const (
	ServiceStateActive     = "active"
	ServiceStateInactive   = "inactive"
	ServiceStateFailed     = "failed"
	ServiceStateActivating = "activating"
	ServiceStateUnknown    = "unknown"

	RunnerStatusOnline  = "online"
	RunnerStatusBusy    = "busy"
	RunnerStatusOffline = "offline"
	RunnerStatusUnknown = "unknown"
)

// Batch actions accepted by the API.
const (
	ActionStart    = "start"
	ActionStop     = "stop"
	ActionRestart  = "restart"
	ActionEnvApply = "env_apply"
)

// Audit statuses for an operation record.
const (
	OperationSuccess = "success"
	OperationPartial = "partial"
	OperationFailed  = "failed"
)

// DefaultRunnerDir is the default actions-runner installation directory.
const DefaultRunnerDir = "/opt/actions-runner"

// Node is the persisted managed Runner node. Cached probe results are stored
// in separate columns; the API exposes them as a nested status object, hence
// the JSON tags on the cached columns are "-".
type Node struct {
	ID                  uint       `gorm:"primaryKey" json:"-"`
	Name                string     `gorm:"uniqueIndex;size:64;not null" json:"-"`
	Address             string     `gorm:"size:255;not null" json:"-"`
	SSHPort             int        `gorm:"not null;default:22" json:"-"`
	SSHUser             string     `gorm:"size:64;not null" json:"-"`
	UseSudo             bool       `gorm:"not null;default:false" json:"-"`
	RunnerDir           string     `gorm:"size:255;not null" json:"-"`
	ServiceName         string     `gorm:"size:255" json:"-"`
	Labels              []string   `gorm:"serializer:json;type:text" json:"-"`
	Note                string     `gorm:"size:1024" json:"-"`
	Enabled             bool       `gorm:"not null" json:"-"`
	PasswordEnv         string     `gorm:"size:128" json:"-"`
	StatusServiceState  string     `gorm:"size:32;default:unknown" json:"-"`
	StatusRunnerStatus  string     `gorm:"size:32;default:unknown" json:"-"`
	StatusRunnerName    string     `gorm:"size:128" json:"-"`
	StatusRunnerVersion string     `gorm:"size:64" json:"-"`
	StatusCheckedAt     *time.Time `json:"-"`
	StatusErrorCode     string     `gorm:"size:64" json:"-"`
	CreatedAt           time.Time  `json:"-"`
	UpdatedAt           time.Time  `json:"-"`
}

// TableName pins the table name.
func (Node) TableName() string { return "nodes" }

// Status is the nested status object of a node.
type Status struct {
	ServiceState  string     `json:"service_state"`
	RunnerStatus  string     `json:"runner_status"`
	RunnerName    string     `json:"runner_name"`
	RunnerVersion string     `json:"runner_version"`
	CheckedAt     *time.Time `json:"checked_at"`
	ErrorCode     string     `json:"error_code"`
}

// EmptyStatus returns the status object used for never-probed nodes.
func EmptyStatus() Status {
	return Status{ServiceState: ServiceStateUnknown, RunnerStatus: RunnerStatusUnknown}
}

// NodeView is the API representation of a node.
type NodeView struct {
	ID          uint      `json:"id"`
	Name        string    `json:"name"`
	Address     string    `json:"address"`
	SSHPort     int       `json:"ssh_port"`
	SSHUser     string    `json:"ssh_user"`
	UseSudo     bool      `json:"use_sudo"`
	RunnerDir   string    `json:"runner_dir"`
	ServiceName string    `json:"service_name"`
	Labels      []string  `json:"labels"`
	Note        string    `json:"note"`
	Enabled     bool      `json:"enabled"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	Status      Status    `json:"status"`
}

// View converts a persisted node into its API representation.
func (n *Node) View() NodeView {
	labels := n.Labels
	if labels == nil {
		labels = []string{}
	}
	status := Status{
		ServiceState:  n.StatusServiceState,
		RunnerStatus:  n.StatusRunnerStatus,
		RunnerName:    n.StatusRunnerName,
		RunnerVersion: n.StatusRunnerVersion,
		CheckedAt:     n.StatusCheckedAt,
		ErrorCode:     n.StatusErrorCode,
	}
	if status.ServiceState == "" {
		status.ServiceState = ServiceStateUnknown
	}
	if status.RunnerStatus == "" {
		status.RunnerStatus = RunnerStatusUnknown
	}
	return NodeView{
		ID:          n.ID,
		Name:        n.Name,
		Address:     n.Address,
		SSHPort:     n.SSHPort,
		SSHUser:     n.SSHUser,
		UseSudo:     n.UseSudo,
		RunnerDir:   n.RunnerDir,
		ServiceName: n.ServiceName,
		Labels:      labels,
		Note:        n.Note,
		Enabled:     n.Enabled,
		CreatedAt:   n.CreatedAt.UTC().Truncate(time.Second),
		UpdatedAt:   n.UpdatedAt.UTC().Truncate(time.Second),
		Status:      status,
	}
}

// ApplyStatus writes a probe status into the cached columns.
func (n *Node) ApplyStatus(s Status) {
	n.StatusServiceState = s.ServiceState
	n.StatusRunnerStatus = s.RunnerStatus
	n.StatusRunnerName = s.RunnerName
	n.StatusRunnerVersion = s.RunnerVersion
	n.StatusCheckedAt = s.CheckedAt
	n.StatusErrorCode = s.ErrorCode
}

// CreateNodeRequest is the POST /nodes payload.
type CreateNodeRequest struct {
	Name        string   `json:"name"`
	Address     string   `json:"address"`
	SSHPort     *int     `json:"ssh_port"`
	SSHUser     string   `json:"ssh_user"`
	UseSudo     *bool    `json:"use_sudo"`
	RunnerDir   string   `json:"runner_dir"`
	ServiceName string   `json:"service_name"`
	Labels      []string `json:"labels"`
	Note        string   `json:"note"`
	Enabled     *bool    `json:"enabled"`
	PasswordEnv string   `json:"password_env"`
}

// UpdateNodeRequest is the PUT /nodes/:id payload. Every field is optional and
// only fields present in the JSON body are applied.
type UpdateNodeRequest struct {
	Name        *string   `json:"name"`
	Address     *string   `json:"address"`
	SSHPort     *int      `json:"ssh_port"`
	SSHUser     *string   `json:"ssh_user"`
	UseSudo     *bool     `json:"use_sudo"`
	RunnerDir   *string   `json:"runner_dir"`
	ServiceName *string   `json:"service_name"`
	Labels      *[]string `json:"labels"`
	Note        *string   `json:"note"`
	Enabled     *bool     `json:"enabled"`
	PasswordEnv *string   `json:"password_env"`
}

// RefreshNodesRequest is the POST /nodes/refresh payload.
type RefreshNodesRequest struct {
	NodeIDs []uint `json:"node_ids"`
}

// ActionsRequest is the POST /nodes/actions payload.
type ActionsRequest struct {
	NodeIDs []uint `json:"node_ids"`
	Action  string `json:"action"`
}

// ApplyEnvRequest is the POST /nodes/env payload. Values are write-only.
type ApplyEnvRequest struct {
	NodeIDs []uint            `json:"node_ids"`
	Set     map[string]string `json:"set"`
	Unset   []string          `json:"unset"`
	Restart bool              `json:"restart"`
	// Force restarts immediately instead of waiting for the runner to become
	// idle. Only meaningful when Restart is true.
	Force bool `json:"force"`
	// WaitTimeoutSeconds bounds the idle wait; 0 means the default (1800s).
	// The accepted explicit range is 1..7200.
	WaitTimeoutSeconds int `json:"wait_timeout_seconds"`
}

// NodeActionResult is one entry of a batch response.
type NodeActionResult struct {
	NodeID    uint   `json:"node_id"`
	Name      string `json:"name"`
	OK        bool   `json:"ok"`
	ErrorCode string `json:"error_code"`
	Status    Status `json:"status"`
}

// RefreshNodesResponse is the POST /nodes/refresh response.
type RefreshNodesResponse struct {
	Results         []NodeActionResult `json:"results"`
	GitHubErrorCode string             `json:"github_error_code"`
}

// ActionsResponse is the POST /nodes/actions response.
type ActionsResponse struct {
	Results []NodeActionResult `json:"results"`
}

// EnvVar describes one key of a .env file. Values are returned in plain text
// by the local management API; they are never logged or written to audit
// records.
type EnvVar struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	HasValue bool   `json:"has_value"`
}

// NodeEnvResponse is the GET /nodes/:id/env response.
type NodeEnvResponse struct {
	Path string   `json:"path"`
	Keys []EnvVar `json:"keys"`
}

// LogsResponse is the GET /nodes/:id/logs response.
type LogsResponse struct {
	Lines []string `json:"lines"`
}

// DiscoverCandidate is one VM found on the hypervisor host.
type DiscoverCandidate struct {
	Name           string `json:"name"`
	Address        string `json:"address"`
	VMState        string `json:"vm_state"`
	AlreadyManaged bool   `json:"already_managed"`
}

// DiscoverResponse is the POST /discover response.
type DiscoverResponse struct {
	Candidates []DiscoverCandidate `json:"candidates"`
	ErrorCode  string              `json:"error_code"`
}

// Summary is the GET /summary response. Counts come from cached node status.
type Summary struct {
	Total           int64 `gorm:"column:total" json:"total"`
	Enabled         int64 `gorm:"column:enabled" json:"enabled"`
	ServiceActive   int64 `gorm:"column:service_active" json:"service_active"`
	ServiceInactive int64 `gorm:"column:service_inactive" json:"service_inactive"`
	ServiceFailed   int64 `gorm:"column:service_failed" json:"service_failed"`
	ServiceUnknown  int64 `gorm:"column:service_unknown" json:"service_unknown"`
	RunnerOnline    int64 `gorm:"column:runner_online" json:"runner_online"`
	RunnerBusy      int64 `gorm:"column:runner_busy" json:"runner_busy"`
	RunnerOffline   int64 `gorm:"column:runner_offline" json:"runner_offline"`
	RunnerUnknown   int64 `gorm:"column:runner_unknown" json:"runner_unknown"`
}

// ConfigResponse is the GET /config response.
type ConfigResponse struct {
	Transport             string `json:"transport"`
	GitHubConfigured      bool   `json:"github_configured"`
	HypervisorConfigured  bool   `json:"hypervisor_configured"`
	VMNamePrefix          string `json:"vm_name_prefix"`
	APIVersion            string `json:"api_version"`
	StatusRefreshInterval string `json:"status_refresh_interval"`
}

// Snapshot is the initial SSE payload: every node plus the summary counters.
type Snapshot struct {
	Nodes   []NodeView `json:"nodes"`
	Summary Summary    `json:"summary"`
}

// VersionResponse is the GET /version response.
type VersionResponse struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

// PageResponse is the shared pagination envelope.
type PageResponse[T any] struct {
	Data     []T   `json:"data"`
	Total    int64 `json:"total"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
}
