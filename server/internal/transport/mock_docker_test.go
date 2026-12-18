package transport

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/apperr"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

func TestMockDockerConfigReadApply(t *testing.T) {
	ctx := context.Background()
	mock := NewMock()
	node := testNode()

	config, err := mock.ReadDockerConfig(ctx, node)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if !config.Docker.Active || config.Docker.Version != mockDockerVersion || config.Docker.RunningContainers != 0 {
		t.Fatalf("unexpected docker info: %+v", config.Docker)
	}
	if config.DaemonProxy.Path != "/etc/systemd/system/docker.service.d/http-proxy.conf" {
		t.Fatalf("daemon path = %q", config.DaemonProxy.Path)
	}
	if !strings.HasSuffix(config.CLIProxy.Path, "/.docker/config.json") {
		t.Fatalf("cli path = %q", config.CLIProxy.Path)
	}
	if config.HasDaemonJSON || config.DaemonJSON != "" {
		t.Fatalf("unexpected daemon json: %+v", config)
	}

	daemonProxy := &model.DockerProxy{HTTPProxy: "http://192.168.110.40:7890", NoProxy: "localhost"}
	cliProxy := &model.DockerProxy{HTTPProxy: "http://192.168.110.40:7890"}
	runnerProxy := &model.DockerProxy{HTTPSProxy: "http://192.168.110.40:7890"}
	daemonJSON := `{"registry-mirrors":["https://mirror.example.com"]}`

	result, err := mock.ApplyDockerConfig(ctx, node, model.DockerChange{
		DaemonProxy: daemonProxy,
		CLIProxy:    cliProxy,
		RunnerProxy: runnerProxy,
		DaemonJSON:  &daemonJSON,
		RestartMode: model.DockerRestartForce,
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !result.Applied.DaemonProxy || !result.Applied.CLIProxy || !result.Applied.RunnerProxy || !result.Applied.DaemonJSON {
		t.Fatalf("applied flags = %+v", result.Applied)
	}
	if !result.Restarted.Docker || !result.Restarted.Runner || result.RestartRequired || result.RolledBack {
		t.Fatalf("restart flags = %+v", result)
	}

	config, err = mock.ReadDockerConfig(ctx, node)
	if err != nil {
		t.Fatalf("read after apply: %v", err)
	}
	if !dockerProxyEqual(config.DaemonProxy, *daemonProxy) || !dockerProxyEqual(config.CLIProxy, *cliProxy) ||
		!dockerProxyEqual(config.RunnerProxy, *runnerProxy) {
		t.Fatalf("read-back mismatch: %+v", config)
	}
	if !config.HasDaemonJSON || config.DaemonJSON != daemonJSON {
		t.Fatalf("daemon json read-back = %+v", config)
	}

	// restart_mode=none only writes and asks for a restart.
	result, err = mock.ApplyDockerConfig(ctx, node, model.DockerChange{
		DaemonProxy: &model.DockerProxy{HTTPProxy: "http://192.168.110.41:7890"},
		RestartMode: model.DockerRestartNone,
	})
	if err != nil {
		t.Fatalf("apply none: %v", err)
	}
	if !result.RestartRequired || result.Restarted.Docker || result.Restarted.Runner {
		t.Fatalf("none restart result = %+v", result)
	}

	// Clearing a layer removes it.
	result, err = mock.ApplyDockerConfig(ctx, node, model.DockerChange{
		DaemonProxy: &model.DockerProxy{},
		RestartMode: model.DockerRestartNone,
	})
	if err != nil {
		t.Fatalf("clear: %v", err)
	}
	config, _ = mock.ReadDockerConfig(ctx, node)
	if !config.DaemonProxy.Empty() {
		t.Fatalf("daemon proxy should be cleared: %+v", config.DaemonProxy)
	}
}

func TestMockDockerValidateFailed(t *testing.T) {
	ctx := context.Background()
	mock := NewMock()
	node := testNode()
	notObject := `["not-an-object"]`
	result, err := mock.ApplyDockerConfig(ctx, node, model.DockerChange{
		DaemonJSON:  &notObject,
		RestartMode: model.DockerRestartForce,
	})
	if !apperr.Is(err, apperr.CodeDockerValidateFailed) {
		t.Fatalf("expected docker_validate_failed, got %v (%+v)", err, result)
	}
	config, _ := mock.ReadDockerConfig(ctx, node)
	if config.HasDaemonJSON {
		t.Fatal("invalid daemon.json must not be written")
	}
}

func TestMockDockerRollback(t *testing.T) {
	ctx := context.Background()
	mock := NewMock()
	node := testNode()
	original := model.DockerProxy{HTTPProxy: "http://old:7890"}
	if _, err := mock.ApplyDockerConfig(ctx, node, model.DockerChange{
		DaemonProxy: &original,
		RestartMode: model.DockerRestartNone,
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	mock.mu.Lock()
	mock.state(node).failDockerRestart = true
	mock.mu.Unlock()

	next := model.DockerProxy{HTTPProxy: "http://new:7890"}
	result, err := mock.ApplyDockerConfig(ctx, node, model.DockerChange{
		DaemonProxy: &next,
		RestartMode: model.DockerRestartForce,
	})
	if !apperr.Is(err, apperr.CodeDockerUnhealthy) {
		t.Fatalf("expected docker_unhealthy, got %v", err)
	}
	if !result.RolledBack || result.Restarted.Docker {
		t.Fatalf("rollback result = %+v", result)
	}
	config, _ := mock.ReadDockerConfig(ctx, node)
	if !dockerProxyEqual(config.DaemonProxy, original) {
		t.Fatalf("rollback did not restore the original proxy: %+v", config.DaemonProxy)
	}
}

func TestMockDockerWaitIdleStillBusy(t *testing.T) {
	ctx := context.Background()
	mock := NewMock()
	node := testNode()
	node.StatusServiceState = model.ServiceStateActive
	node.StatusRunnerStatus = model.RunnerStatusBusy

	proxy := model.DockerProxy{HTTPProxy: "http://p:7890"}
	start := time.Now()
	result, err := mock.ApplyDockerConfig(ctx, node, model.DockerChange{
		DaemonProxy:        &proxy,
		RestartMode:        model.DockerRestartWhenIdle,
		WaitTimeoutSeconds: 1,
	})
	if !apperr.Is(err, apperr.CodeStillBusy) {
		t.Fatalf("expected still_busy, got %v", err)
	}
	if time.Since(start) < 900*time.Millisecond {
		t.Fatalf("wait returned too early: %v", time.Since(start))
	}
	if !result.RestartRequired || !result.Applied.DaemonProxy {
		t.Fatalf("env was written but restart skipped: %+v", result)
	}
	config, _ := mock.ReadDockerConfig(ctx, node)
	if !dockerProxyEqual(config.DaemonProxy, proxy) {
		t.Fatalf("proxy should be written before the idle wait: %+v", config.DaemonProxy)
	}
}

func TestMockDockerWaitIdleThenRestart(t *testing.T) {
	ctx := context.Background()
	mock := NewMock()
	node := testNode()
	node.StatusServiceState = model.ServiceStateActive
	node.StatusRunnerStatus = model.RunnerStatusBusy

	proxy := model.DockerProxy{HTTPProxy: "http://p:7890"}
	start := time.Now()
	result, err := mock.ApplyDockerConfig(ctx, node, model.DockerChange{
		DaemonProxy:        &proxy,
		RestartMode:        model.DockerRestartWhenIdle,
		WaitTimeoutSeconds: 10,
	})
	if err != nil {
		t.Fatalf("apply when_idle: %v", err)
	}
	if elapsed := time.Since(start); elapsed < 1900*time.Millisecond {
		t.Fatalf("when_idle restart did not wait for the simulated job: %v", elapsed)
	}
	if !result.Restarted.Docker || result.RestartRequired || result.RolledBack {
		t.Fatalf("when_idle result = %+v", result)
	}
}
