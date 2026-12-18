package transport

import (
	"context"
	"fmt"
	"math/rand"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/apperr"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

// mockRunnerVersion is the runner version simulated by mock mode.
const mockRunnerVersion = "2.319.1"

// mockJobDuration simulates how long a busy runner keeps running its job.
const mockJobDuration = 2 * time.Second

// mockDockerVersion is the Docker server version reported in mock mode.
const mockDockerVersion = "29.1.3"

// mockNodeState is the in-memory state of one simulated node.
type mockNodeState struct {
	serviceState  string
	runnerStatus  string
	runnerName    string
	runnerVersion string
	env           map[string]string

	// Simulated Docker configuration.
	dockerActive       bool
	dockerVersion      string
	dockerRunningCount int
	daemonProxy        model.DockerProxy
	cliProxy           model.DockerProxy
	runnerProxy        model.DockerProxy
	daemonJSON         string
	// failDockerRestart lets tests simulate an unhealthy docker restart and
	// therefore the rollback path.
	failDockerRestart bool
}

// Mock is the in-memory transport used for development, demos and tests. It
// simulates probe latency and really mutates its state on actions so the UI
// behaves like the real thing without touching any machine.
type Mock struct {
	mu    sync.Mutex
	nodes map[string]*mockNodeState
	rnd   *rand.Rand
}

// NewMock creates an empty mock transport.
func NewMock() *Mock {
	return &Mock{
		nodes: make(map[string]*mockNodeState),
		rnd:   rand.New(rand.NewSource(time.Now().UnixNano())),
	}
}

// stateKey identifies the in-memory state of a node. The unique node name is
// used instead of the database id so a deleted/re-created node starts clean.
func stateKey(n *model.Node) string {
	if n.Name != "" {
		return n.Name
	}
	return fmt.Sprintf("#%d", n.ID)
}

// initialState builds the simulated state from the node's cached status so a
// seeded cluster keeps its documented status combination across probes.
func (m *Mock) initialState(n *model.Node) *mockNodeState {
	state := &mockNodeState{
		serviceState:  n.StatusServiceState,
		runnerStatus:  n.StatusRunnerStatus,
		runnerName:    n.StatusRunnerName,
		runnerVersion: n.StatusRunnerVersion,
		env: map[string]string{
			"HTTP_PROXY":  "http://192.168.110.1:7890",
			"HTTPS_PROXY": "http://192.168.110.1:7890",
			"NO_PROXY":    "localhost,127.0.0.1,.local",
			"EMPTY_ONE":   "",
		},
		dockerActive:  true,
		dockerVersion: mockDockerVersion,
	}
	if state.serviceState == "" || state.serviceState == model.ServiceStateUnknown {
		state.serviceState = model.ServiceStateActive
	}
	if state.runnerStatus == "" || state.runnerStatus == model.RunnerStatusUnknown {
		state.runnerStatus = model.RunnerStatusOnline
	}
	if state.runnerName == "" {
		state.runnerName = n.Name
	}
	if state.runnerVersion == "" {
		state.runnerVersion = mockRunnerVersion
	}
	return state
}

// state returns the simulated state of a node, creating it lazily.
func (m *Mock) state(n *model.Node) *mockNodeState {
	key := stateKey(n)
	state, ok := m.nodes[key]
	if !ok {
		state = m.initialState(n)
		m.nodes[key] = state
	}
	return state
}

// sleep waits for the given duration unless the context is cancelled.
func (m *Mock) sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return apperr.Timeout(ctx.Err())
	case <-timer.C:
		return nil
	}
}

// randomDelay returns a duration in [min, max].
func (m *Mock) randomDelay(min, max int) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	if max <= min {
		return time.Duration(min) * time.Millisecond
	}
	return time.Duration(min+m.rnd.Intn(max-min+1)) * time.Millisecond
}

// Probe simulates a 100-500ms status probe.
func (m *Mock) Probe(ctx context.Context, n *model.Node) (Status, error) {
	if err := m.sleep(ctx, m.randomDelay(100, 500)); err != nil {
		return Status{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.state(n)
	serviceName := n.ServiceName
	if serviceName == "" {
		serviceName = fmt.Sprintf("actions.runner.LinuxSuRen-self-hosted-runners.%s", n.Name)
	}
	return Status{
		ServiceState:  state.serviceState,
		RunnerStatus:  state.runnerStatus,
		RunnerName:    state.runnerName,
		RunnerVersion: state.runnerVersion,
		CheckedAt:     time.Now().UTC(),
		ServiceName:   serviceName,
	}, nil
}

// ServiceAction simulates start/stop/restart by mutating the in-memory state.
func (m *Mock) ServiceAction(ctx context.Context, n *model.Node, action string) error {
	delay := 100
	if action == model.ActionRestart {
		delay += 300
	}
	if err := m.sleep(ctx, m.randomDelay(delay, 300)); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.state(n)
	switch action {
	case model.ActionStart, model.ActionRestart:
		state.serviceState = model.ServiceStateActive
		state.runnerStatus = model.RunnerStatusOnline
	case model.ActionStop:
		state.serviceState = model.ServiceStateInactive
		state.runnerStatus = model.RunnerStatusOffline
	default:
		return apperr.InvalidArgument("不支持的操作，请选择启动、停止或重启")
	}
	return nil
}

// ListEnv returns the simulated env keys and values.
func (m *Mock) ListEnv(_ context.Context, n *model.Node) ([]model.EnvVar, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.state(n)
	keys := make([]string, 0, len(state.env))
	for key := range state.env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]model.EnvVar, 0, len(keys))
	for _, key := range keys {
		value := state.env[key]
		out = append(out, model.EnvVar{Key: key, Value: value, HasValue: value != ""})
	}
	return out, nil
}

// ApplyEnv mutates the simulated env map so GET env reflects the change.
func (m *Mock) ApplyEnv(_ context.Context, n *model.Node, set map[string]string, unset []string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.state(n)
	for key, value := range set {
		state.env[key] = value
	}
	for _, key := range unset {
		delete(state.env, key)
	}
	return nil
}

// Logs returns about 40 lines of representative Runner logs.
func (m *Mock) Logs(_ context.Context, n *model.Node, lines int) ([]string, error) {
	serviceName := n.ServiceName
	if serviceName == "" {
		serviceName = fmt.Sprintf("actions.runner.LinuxSuRen-self-hosted-runners.%s", n.Name)
	}
	host := n.Name
	if n.Address != "" {
		host = n.Address
	}
	now := time.Now()
	templates := []string{
		"Starting GitHub Actions Runner: " + mockRunnerVersion,
		"Runner listener is starting",
		"Runner name: " + n.Name,
		"Runner group: Default",
		"Settings File: /opt/actions-runner/.runner",
		"Loaded .env file",
		"Connecting to GitHub",
		"GitHub Actions Runner version " + mockRunnerVersion,
		"Listening for Jobs",
		"Job 'build' started",
		"Running job: build",
		"Workspace prepared",
		"Evaluating job build",
		"Downloading action actions/checkout@v4",
		"Download complete",
		"Job message queue: waiting for next message",
		"Running step: Checkout repository",
		"Step result: success",
		"Running step: Setup Go",
		"Step result: success",
		"Running step: Run tests",
		"Test suite started",
		"ok github.com/LinuxSuRen/self-hosted-runners/server 0.128s",
		"Step result: success",
		"Job build completed with result: Succeeded",
		"Cleaning up job resources",
		"Listening for Jobs",
		"Job 'release' started",
		"Running job: release",
		"Running step: Build binaries",
		"Step result: success",
		"Running step: Upload artifacts",
		"Step result: success",
		"Job release completed with result: Succeeded",
		"Listening for Jobs",
		"Handling SIGTERM",
		"Runner listener stopped",
		"Runner diagnostics: nothing to report",
		"Runner request accepted",
	}
	out := make([]string, 0, len(templates))
	for i, text := range templates {
		ts := now.Add(-time.Duration(len(templates)-i) * time.Second).Format("2006-01-02T15:04:05-0700")
		out = append(out, fmt.Sprintf("%s %s %s[%d]: %s", ts, host, strings.TrimSuffix(serviceName, ".service"), 4200+i, text))
	}
	if lines <= 0 || lines > len(out) {
		return out, nil
	}
	return out[len(out)-lines:], nil
}

// WaitIdle simulates a busy runner finishing its job after about two seconds.
// A timeout shorter than that reports still_busy without changing state.
func (m *Mock) WaitIdle(ctx context.Context, n *model.Node, timeout time.Duration) error {
	m.mu.Lock()
	busy := m.state(n).runnerStatus == model.RunnerStatusBusy
	m.mu.Unlock()
	if !busy {
		return nil
	}
	if timeout < mockJobDuration {
		if timeout > 0 {
			if err := m.sleep(ctx, timeout); err != nil {
				return err
			}
		}
		return apperr.StillBusy()
	}
	if err := m.sleep(ctx, mockJobDuration); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.state(n)
	if state.runnerStatus == model.RunnerStatusBusy {
		state.runnerStatus = model.RunnerStatusOnline
	}
	return nil
}

// MockDiscovery is the simulated hypervisor discovery source.
type MockDiscovery struct{}

// NewMockDiscovery creates the mock discovery source.
func NewMockDiscovery() *MockDiscovery { return &MockDiscovery{} }

// Discover returns two simulated candidates. The transport must not assume
// knowledge of the node inventory: whether a candidate is already managed is
// decided by the service layer from the database.
func (d *MockDiscovery) Discover(_ context.Context) ([]model.DiscoverCandidate, error) {
	return []model.DiscoverCandidate{
		{Name: "gh-runner-06", Address: "192.168.110.26", VMState: "running"},
		{Name: "gh-runner-04", Address: "192.168.110.24", VMState: "shut off"},
	}, nil
}
