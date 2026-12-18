package model

// Docker restart modes used by POST /nodes/docker.
const (
	DockerRestartNone     = "none"
	DockerRestartWhenIdle = "when_idle"
	DockerRestartForce    = "force"
)

// DockerInfo is the live daemon information reported by GET /nodes/:id/docker.
type DockerInfo struct {
	Active            bool   `json:"active"`
	Version           string `json:"version"`
	RunningContainers int    `json:"running_containers"`
}

// DockerProxy describes one proxy layer. Path is only meaningful for responses
// (the remote file managed by the layer).
type DockerProxy struct {
	HTTPProxy  string `json:"http_proxy"`
	HTTPSProxy string `json:"https_proxy"`
	NoProxy    string `json:"no_proxy"`
	Path       string `json:"path"`
}

// Empty reports whether the layer has no proxy values configured.
func (p DockerProxy) Empty() bool {
	return p.HTTPProxy == "" && p.HTTPSProxy == "" && p.NoProxy == ""
}

// DockerConfig is the snapshot returned by the transport layer.
type DockerConfig struct {
	Docker        DockerInfo  `json:"docker"`
	DaemonProxy   DockerProxy `json:"daemon_proxy"`
	CLIProxy      DockerProxy `json:"cli_proxy"`
	RunnerProxy   DockerProxy `json:"runner_proxy"`
	HasDaemonJSON bool        `json:"has_daemon_json"`
	DaemonJSON    string      `json:"daemon_json"`
}

// DockerConfigResponse is the API representation of GET /nodes/:id/docker.
type DockerConfigResponse struct {
	Docker        DockerInfo  `json:"docker"`
	DaemonProxy   DockerProxy `json:"daemon_proxy"`
	CLIProxy      DockerProxy `json:"cli_proxy"`
	RunnerProxy   DockerProxy `json:"runner_proxy"`
	HasDaemonJSON bool        `json:"has_daemon_json"`
	DaemonJSON    string      `json:"daemon_json"`
}

// Response converts the transport snapshot to the API view.
func (c DockerConfig) Response() DockerConfigResponse {
	return DockerConfigResponse(c)
}

// DockerChange is a validated set of optional layer changes passed to the
// transport. A nil layer means "do not modify"; a non-nil empty layer means
// "remove this layer".
type DockerChange struct {
	DaemonProxy *DockerProxy
	CLIProxy    *DockerProxy
	RunnerProxy *DockerProxy
	// DaemonJSON nil = unchanged, pointer to "" = delete, otherwise replace.
	DaemonJSON         *string
	RestartMode        string
	WaitTimeoutSeconds int
}

// DockerApplied reports which layers were changed.
type DockerApplied struct {
	DaemonProxy bool `json:"daemon_proxy"`
	CLIProxy    bool `json:"cli_proxy"`
	RunnerProxy bool `json:"runner_proxy"`
	DaemonJSON  bool `json:"daemon_json"`
}

// DockerRestarted reports which services were restarted.
type DockerRestarted struct {
	Docker bool `json:"docker"`
	Runner bool `json:"runner"`
}

// DockerApplyResult is the transport result of one Docker apply operation.
type DockerApplyResult struct {
	Applied         DockerApplied   `json:"applied"`
	Restarted       DockerRestarted `json:"restarted"`
	RestartRequired bool            `json:"restart_required"`
	RolledBack      bool            `json:"rolled_back"`
}

// DockerApplyRequest is the POST /nodes/docker payload.
type DockerApplyRequest struct {
	NodeIDs            []uint       `json:"node_ids"`
	DaemonProxy        *DockerProxy `json:"daemon_proxy"`
	CLIProxy           *DockerProxy `json:"cli_proxy"`
	RunnerProxy        *DockerProxy `json:"runner_proxy"`
	DaemonJSON         *string      `json:"daemon_json"`
	RestartMode        string       `json:"restart_mode"`
	WaitTimeoutSeconds int          `json:"wait_timeout_seconds"`
}

// DockerApplyResultItem is one node result of POST /nodes/docker.
type DockerApplyResultItem struct {
	NodeID    uint   `json:"node_id"`
	Name      string `json:"name"`
	OK        bool   `json:"ok"`
	ErrorCode string `json:"error_code"`
	DockerApplyResult
	Status Status `json:"status"`
}

// DockerApplyResponse is the POST /nodes/docker response.
type DockerApplyResponse struct {
	Results []DockerApplyResultItem `json:"results"`
}

// ActionDockerApply is the audit action written by POST /nodes/docker.
const ActionDockerApply = "docker_apply"
