package transport

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/apperr"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

// defaultDockerWaitTimeoutSeconds is the idle-wait default of Docker applies.
const defaultDockerWaitTimeoutSeconds = 1800

// dockerWaitTimeout resolves the idle-wait timeout for Docker restarts.
func dockerWaitTimeout(seconds int) time.Duration {
	if seconds <= 0 {
		seconds = defaultDockerWaitTimeoutSeconds
	}
	return time.Duration(seconds) * time.Second
}

// mockDockerHome returns the simulated home directory of a node.
func mockDockerHome(n *model.Node) string {
	user := n.SSHUser
	if user == "" {
		user = "ubuntu"
	}
	return "/home/" + user
}

// mockServiceName returns the simulated runner unit of a node.
func mockServiceName(n *model.Node) string {
	if service := normalizeServiceUnit(n.ServiceName); service != "" {
		return service
	}
	return fmt.Sprintf("actions.runner.LinuxSuRen-self-hosted-runners.%s", n.Name)
}

// ReadDockerConfig implements Transport.
func (m *Mock) ReadDockerConfig(_ context.Context, n *model.Node) (model.DockerConfig, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.state(n)
	service := mockServiceName(n)
	return model.DockerConfig{
		Docker: model.DockerInfo{
			Active:            state.dockerActive,
			Version:           state.dockerVersion,
			RunningContainers: state.dockerRunningCount,
		},
		DaemonProxy:   withDockerProxyPath(state.daemonProxy, daemonProxyFilePath(defaultDockerSystemdDir)),
		CLIProxy:      withDockerProxyPath(state.cliProxy, dockerCLIConfigPath(mockDockerHome(n))),
		RunnerProxy:   withDockerProxyPath(state.runnerProxy, runnerProxyFilePath(defaultDockerSystemdDir, service)),
		HasDaemonJSON: state.daemonJSON != "",
		DaemonJSON:    state.daemonJSON,
	}, nil
}

// mockDockerSnapshot captures the Docker part of a node for rollback.
type mockDockerSnapshot struct {
	daemonProxy   model.DockerProxy
	cliProxy      model.DockerProxy
	runnerProxy   model.DockerProxy
	daemonJSON    string
	dockerActive  bool
	dockerVersion string
}

// snapshotDocker copies the Docker state of a node.
func snapshotDocker(state *mockNodeState) mockDockerSnapshot {
	return mockDockerSnapshot{
		daemonProxy:   state.daemonProxy,
		cliProxy:      state.cliProxy,
		runnerProxy:   state.runnerProxy,
		daemonJSON:    state.daemonJSON,
		dockerActive:  state.dockerActive,
		dockerVersion: state.dockerVersion,
	}
}

// restoreDocker restores the Docker state captured by snapshotDocker.
func restoreDocker(state *mockNodeState, snapshot mockDockerSnapshot) {
	state.daemonProxy = snapshot.daemonProxy
	state.cliProxy = snapshot.cliProxy
	state.runnerProxy = snapshot.runnerProxy
	state.daemonJSON = snapshot.daemonJSON
	state.dockerActive = snapshot.dockerActive
	state.dockerVersion = snapshot.dockerVersion
}

// ApplyDockerConfig implements Transport.
func (m *Mock) ApplyDockerConfig(ctx context.Context, n *model.Node, change model.DockerChange) (model.DockerApplyResult, error) {
	result := model.DockerApplyResult{}

	if change.DaemonJSON != nil && *change.DaemonJSON != "" {
		if err := validateDaemonJSONObject(*change.DaemonJSON); err != nil {
			return result, apperr.DockerValidateFailed(err)
		}
	}

	m.mu.Lock()
	state := m.state(n)
	snapshot := snapshotDocker(state)

	if change.DaemonProxy != nil && !dockerProxyEqual(state.daemonProxy, *change.DaemonProxy) {
		result.Applied.DaemonProxy = true
		state.daemonProxy = *change.DaemonProxy
	}
	if change.CLIProxy != nil && !dockerProxyEqual(state.cliProxy, *change.CLIProxy) {
		result.Applied.CLIProxy = true
		state.cliProxy = *change.CLIProxy
	}
	if change.RunnerProxy != nil && !dockerProxyEqual(state.runnerProxy, *change.RunnerProxy) {
		result.Applied.RunnerProxy = true
		state.runnerProxy = *change.RunnerProxy
	}
	if change.DaemonJSON != nil && *change.DaemonJSON != state.daemonJSON {
		result.Applied.DaemonJSON = true
		state.daemonJSON = *change.DaemonJSON
	}
	daemonChanged := result.Applied.DaemonProxy || result.Applied.DaemonJSON
	runnerChanged := result.Applied.RunnerProxy
	if !daemonChanged && !runnerChanged {
		m.mu.Unlock()
		return result, nil
	}
	m.mu.Unlock()

	switch change.RestartMode {
	case model.DockerRestartNone:
		result.RestartRequired = true
		return result, nil
	case model.DockerRestartForce:
		// Restart immediately.
	default:
		timeout := dockerWaitTimeout(change.WaitTimeoutSeconds)
		if err := m.WaitIdle(ctx, n, timeout); err != nil {
			result.RestartRequired = true
			return result, err
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	state = m.state(n)
	if daemonChanged {
		if state.failDockerRestart {
			restoreDocker(state, snapshot)
			result.RolledBack = true
			return result, apperr.DockerUnhealthy(errors.New("mock docker restart unhealthy, configuration rolled back"))
		}
		state.dockerActive = true
		result.Restarted.Docker = true
	}
	if runnerChanged {
		result.Restarted.Runner = true
	}
	return result, nil
}
