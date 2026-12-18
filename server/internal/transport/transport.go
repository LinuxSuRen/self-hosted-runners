// Package transport abstracts the interaction with managed Runner machines.
// The mock implementation backs demos and tests; the ssh implementation talks
// to real virtual machines.
package transport

import (
	"context"
	"time"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

// Status is the result of probing a node. ServiceName is the resolved systemd
// unit, which the service backfills into the node record.
type Status struct {
	ServiceState  string
	RunnerStatus  string
	RunnerName    string
	RunnerVersion string
	CheckedAt     time.Time
	ErrorCode     string
	ServiceName   string
}

// ModelStatus converts a probe result into the persisted status shape.
func (s Status) ModelStatus() model.Status {
	checkedAt := s.CheckedAt.UTC().Truncate(time.Second)
	return model.Status{
		ServiceState:  s.ServiceState,
		RunnerStatus:  s.RunnerStatus,
		RunnerName:    s.RunnerName,
		RunnerVersion: s.RunnerVersion,
		CheckedAt:     &checkedAt,
		ErrorCode:     s.ErrorCode,
	}
}

// EmptyStatus is the status of a node that was never probed.
func EmptyStatus() model.Status {
	return model.EmptyStatus()
}

// Transport covers every remote operation the control plane needs.
type Transport interface {
	Probe(ctx context.Context, n *model.Node) (Status, error)
	ServiceAction(ctx context.Context, n *model.Node, action string) error
	ListEnv(ctx context.Context, n *model.Node) ([]model.EnvVar, error)
	ApplyEnv(ctx context.Context, n *model.Node, set map[string]string, unset []string) error
	Logs(ctx context.Context, n *model.Node, lines int) ([]string, error)
	// WaitIdle blocks until the runner is idle or timeout expires. An expired
	// wait returns apperr.StillBusy; the caller decides whether to restart.
	WaitIdle(ctx context.Context, n *model.Node, timeout time.Duration) error
	// ReadDockerConfig reads the Docker daemon/CLI/runner proxy layers, daemon
	// info and /etc/docker/daemon.json. CLI auths are never read or returned.
	ReadDockerConfig(ctx context.Context, n *model.Node) (model.DockerConfig, error)
	// ApplyDockerConfig writes the requested layers (backing up first) and
	// applies the configured restart policy.
	ApplyDockerConfig(ctx context.Context, n *model.Node, change model.DockerChange) (model.DockerApplyResult, error)
}

// Discovery lists Runner VMs on the hypervisor host.
type Discovery interface {
	Discover(ctx context.Context) ([]model.DiscoverCandidate, error)
}
