package transport

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/apperr"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

func testNode() *model.Node {
	return &model.Node{
		ID:        1,
		Name:      "gh-runner-01",
		Address:   "192.168.110.21",
		SSHPort:   22,
		SSHUser:   "ubuntu",
		RunnerDir: "/opt/actions-runner",
		Enabled:   true,
	}
}

func TestMockProbeAndActions(t *testing.T) {
	ctx := context.Background()
	mock := NewMock()
	node := testNode()

	status, err := mock.Probe(ctx, node)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if status.ServiceState != model.ServiceStateActive || status.RunnerStatus != model.RunnerStatusOnline {
		t.Fatalf("unexpected initial status: %+v", status)
	}
	if status.RunnerVersion != mockRunnerVersion || status.RunnerName != node.Name {
		t.Fatalf("unexpected runner info: %+v", status)
	}
	if status.CheckedAt.IsZero() {
		t.Fatal("expected checked_at to be set")
	}

	if err := mock.ServiceAction(ctx, node, model.ActionStop); err != nil {
		t.Fatalf("stop: %v", err)
	}
	status, _ = mock.Probe(ctx, node)
	if status.ServiceState != model.ServiceStateInactive || status.RunnerStatus != model.RunnerStatusOffline {
		t.Fatalf("stop did not change state: %+v", status)
	}

	if err := mock.ServiceAction(ctx, node, model.ActionStart); err != nil {
		t.Fatalf("start: %v", err)
	}
	status, _ = mock.Probe(ctx, node)
	if status.ServiceState != model.ServiceStateActive || status.RunnerStatus != model.RunnerStatusOnline {
		t.Fatalf("start did not change state: %+v", status)
	}

	if err := mock.ServiceAction(ctx, node, model.ActionRestart); err != nil {
		t.Fatalf("restart: %v", err)
	}
	status, _ = mock.Probe(ctx, node)
	if status.ServiceState != model.ServiceStateActive {
		t.Fatalf("restart did not activate service: %+v", status)
	}

	if err := mock.ServiceAction(ctx, node, "reboot"); !apperr.Is(err, apperr.CodeInvalidArgument) {
		t.Fatalf("expected invalid_argument for unknown action, got %v", err)
	}
}

func TestMockKeepsSeededStatus(t *testing.T) {
	node := testNode()
	node.StatusServiceState = model.ServiceStateFailed
	node.StatusRunnerStatus = model.RunnerStatusOffline
	mock := NewMock()
	status, err := mock.Probe(context.Background(), node)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if status.ServiceState != model.ServiceStateFailed || status.RunnerStatus != model.RunnerStatusOffline {
		t.Fatalf("mock did not preserve seeded status: %+v", status)
	}
}

func TestMockEnv(t *testing.T) {
	ctx := context.Background()
	mock := NewMock()
	node := testNode()

	if err := mock.ApplyEnv(ctx, node, map[string]string{"MY_KEY": "value", "EMPTY": ""}, []string{"HTTP_PROXY"}); err != nil {
		t.Fatalf("apply env: %v", err)
	}
	keys, err := mock.ListEnv(ctx, node)
	if err != nil {
		t.Fatalf("list env: %v", err)
	}
	got := make(map[string]model.EnvVar, len(keys))
	for _, key := range keys {
		got[key.Key] = key
	}
	if key, ok := got["MY_KEY"]; !ok || key.Value != "value" || !key.HasValue {
		t.Fatalf("MY_KEY missing or wrong value: %+v", keys)
	}
	if key, ok := got["EMPTY"]; !ok || key.Value != "" || key.HasValue {
		t.Fatalf("EMPTY should exist without value: %+v", keys)
	}
	if _, ok := got["HTTP_PROXY"]; ok {
		t.Fatalf("HTTP_PROXY should have been removed: %+v", keys)
	}
}

func TestMockLogs(t *testing.T) {
	mock := NewMock()
	node := testNode()
	logs, err := mock.Logs(context.Background(), node, 200)
	if err != nil {
		t.Fatalf("logs: %v", err)
	}
	if len(logs) < 30 {
		t.Fatalf("expected about 40 log lines, got %d", len(logs))
	}
	joined := strings.Join(logs, "\n")
	if !strings.Contains(joined, "Listening for Jobs") || !strings.Contains(joined, "Running job") {
		t.Fatalf("mock logs missing expected content: %s", joined)
	}
	limited, err := mock.Logs(context.Background(), node, 10)
	if err != nil {
		t.Fatalf("logs: %v", err)
	}
	if len(limited) != 10 {
		t.Fatalf("expected 10 lines, got %d", len(limited))
	}
}

func TestMockConcurrency(t *testing.T) {
	ctx := context.Background()
	mock := NewMock()
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		node := testNode()
		node.ID = uint(i + 1)
		node.Name = "gh-runner-concurrent-" + string(rune('a'+i))
		wg.Add(1)
		go func(node *model.Node) {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				if _, err := mock.Probe(ctx, node); err != nil {
					t.Errorf("probe: %v", err)
					return
				}
				if err := mock.ServiceAction(ctx, node, model.ActionStart); err != nil {
					t.Errorf("start: %v", err)
					return
				}
				if err := mock.ApplyEnv(ctx, node, map[string]string{"KEY": "v"}, nil); err != nil {
					t.Errorf("apply env: %v", err)
					return
				}
				if _, err := mock.ListEnv(ctx, node); err != nil {
					t.Errorf("list env: %v", err)
					return
				}
			}
		}(node)
	}
	wg.Wait()
}

func TestMockWaitIdle(t *testing.T) {
	ctx := context.Background()
	mock := NewMock()
	node := testNode()
	node.StatusRunnerStatus = model.RunnerStatusBusy

	start := time.Now()
	if err := mock.WaitIdle(ctx, node, 200*time.Millisecond); !apperr.Is(err, apperr.CodeStillBusy) {
		t.Fatalf("expected still_busy for a short timeout, got %v", err)
	}
	if elapsed := time.Since(start); elapsed < 150*time.Millisecond {
		t.Fatalf("short wait returned too early: %v", elapsed)
	}

	// The simulated job finishes after about two seconds.
	if err := mock.WaitIdle(ctx, node, 3*time.Second); err != nil {
		t.Fatalf("wait idle: %v", err)
	}
	status, err := mock.Probe(ctx, node)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if status.RunnerStatus != model.RunnerStatusOnline {
		t.Fatalf("runner should be online after the simulated job: %+v", status)
	}

	// An idle runner returns immediately.
	onlineNode := testNode()
	onlineNode.Name = "gh-runner-idle"
	if err := mock.WaitIdle(ctx, onlineNode, time.Second); err != nil {
		t.Fatalf("idle wait should return nil: %v", err)
	}
}

func TestMockDiscovery(t *testing.T) {
	candidates, err := NewMockDiscovery().Discover(context.Background())
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	if len(candidates) != 2 {
		t.Fatalf("expected 2 candidates, got %d", len(candidates))
	}
	if candidates[0].Name != "gh-runner-06" || candidates[0].Address != "192.168.110.26" ||
		candidates[0].VMState != "running" {
		t.Fatalf("unexpected candidate 0: %+v", candidates[0])
	}
	if candidates[1].Name != "gh-runner-04" || candidates[1].Address != "192.168.110.24" ||
		candidates[1].VMState != "shut off" {
		t.Fatalf("unexpected candidate 1: %+v", candidates[1])
	}
	// The transport never decides inventory membership.
	if candidates[0].AlreadyManaged || candidates[1].AlreadyManaged {
		t.Fatalf("transport must not assume inventory state: %+v", candidates)
	}
}
