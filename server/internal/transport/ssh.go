package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/apperr"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/config"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

// serviceListPattern lists every GitHub Actions runner unit.
const serviceListPattern = "actions.runner.*"

// workerCheckCommand reports whether a Runner.Worker process is running. The
// command always exits 0 so a missing pgrep binary is treated as "no worker".
const workerCheckCommand = "if pgrep -x Runner.Worker >/dev/null 2>&1; then echo busy; else echo idle; fi"

// waitIdlePollInterval is the WaitIdle probe cadence mandated by the contract.
const waitIdlePollInterval = 5 * time.Second

// SSH is the real transport: one short-lived SSH connection per operation.
type SSH struct {
	defaults    config.SSHDefaults
	logger      *slog.Logger
	dockerPaths DockerPaths
}

// DockerPaths overrides the remote locations of Docker configuration files.
// Empty fields use the production defaults. It exists so the in-process SSH
// integration tests can run against a temporary root; production never sets it.
type DockerPaths struct {
	SystemdDir     string
	DaemonJSONPath string
	HomeDir        string
	TempDir        string
}

// SetDockerPaths overrides the Docker configuration locations (test hook).
func (t *SSH) SetDockerPaths(paths DockerPaths) { t.dockerPaths = paths }

// dockerSystemdDir returns the effective systemd unit directory.
func (t *SSH) dockerSystemdDir() string {
	if dir := strings.TrimSpace(t.dockerPaths.SystemdDir); dir != "" {
		return dir
	}
	return defaultDockerSystemdDir
}

// dockerTempDir returns the remote temp directory for uploads.
func (t *SSH) dockerTempDir() string {
	if dir := strings.TrimSpace(t.dockerPaths.TempDir); dir != "" {
		return dir
	}
	return "/tmp"
}

// dockerDaemonJSONPath returns the effective /etc/docker/daemon.json path.
func (t *SSH) dockerDaemonJSONPath() string {
	if path := strings.TrimSpace(t.dockerPaths.DaemonJSONPath); path != "" {
		return path
	}
	return defaultDockerDaemonJSON
}

// NewSSH creates the SSH transport.
func NewSSH(defaults config.SSHDefaults, logger *slog.Logger) *SSH {
	if logger == nil {
		logger = slog.Default()
	}
	return &SSH{defaults: defaults, logger: logger}
}

// dialParamsForNode merges node fields with the configured SSH defaults.
func (t *SSH) dialParamsForNode(n *model.Node) dialParams {
	port := n.SSHPort
	if port <= 0 {
		port = t.defaults.Port
	}
	if port <= 0 {
		port = 22
	}
	user := strings.TrimSpace(n.SSHUser)
	if user == "" {
		user = t.defaults.User
	}
	passwordEnv := strings.TrimSpace(n.PasswordEnv)
	if passwordEnv == "" {
		passwordEnv = strings.TrimSpace(t.defaults.PasswordEnv)
	}
	return dialParams{
		Address:     n.Address,
		Port:        port,
		User:        user,
		KeyPath:     t.defaults.KeyPath,
		KnownHosts:  t.defaults.KnownHosts,
		Insecure:    t.defaults.InsecureIgnoreHostKey,
		PasswordEnv: passwordEnv,
	}
}

// dial opens a connection to the node.
func (t *SSH) dial(ctx context.Context, n *model.Node) (*sshConn, error) {
	return dialSSH(ctx, t.dialParamsForNode(n), t.jumpDialParams(), t.logger)
}

// jumpDialParams builds the connection parameters of the optional jump host.
// It reuses the normal authentication chain with the jump's own settings.
func (t *SSH) jumpDialParams() *dialParams {
	jump := t.defaults.Jump
	if jump == nil || strings.TrimSpace(jump.Address) == "" {
		return nil
	}
	port := jump.Port
	if port <= 0 {
		port = 22
	}
	user := strings.TrimSpace(jump.User)
	if user == "" {
		user = t.defaults.User
	}
	keyPath := strings.TrimSpace(jump.KeyPath)
	if keyPath == "" {
		keyPath = t.defaults.KeyPath
	}
	return &dialParams{
		Address:     jump.Address,
		Port:        port,
		User:        user,
		KeyPath:     keyPath,
		KnownHosts:  jump.KnownHosts,
		Insecure:    jump.InsecureIgnoreHostKey,
		PasswordEnv: jump.PasswordEnv,
	}
}

// sudoPrefix returns "sudo -n " when the node needs privilege escalation.
func sudoPrefix(useSudo bool) string {
	if useSudo {
		return "sudo -n "
	}
	return ""
}

// resolveService returns the node's configured unit or discovers the first
// actions.runner.* unit on the host.
func (t *SSH) resolveService(ctx context.Context, client *sshConn, n *model.Node) (string, error) {
	if service := strings.TrimSpace(n.ServiceName); service != "" {
		return service, nil
	}
	command := fmt.Sprintf("systemctl list-units --type=service --all --no-legend --no-pager %s",
		shellQuote(serviceListPattern))
	stdout, stderr, err := runCommand(ctx, client, command)
	if err != nil {
		return "", apperr.ServiceNotFound(fmt.Errorf("list runner services: %w (%s)", err, stderr))
	}
	for _, line := range strings.Split(stdout, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		unit := fields[0]
		if strings.HasPrefix(unit, "actions.runner.") {
			return strings.TrimSuffix(unit, ".service"), nil
		}
	}
	return "", apperr.ServiceNotFound(errors.New("no actions.runner.* service found on host"))
}

// mapActiveState maps systemd ActiveState to the API enum.
func mapActiveState(state string) string {
	switch strings.TrimSpace(strings.ToLower(state)) {
	case model.ServiceStateActive:
		return model.ServiceStateActive
	case model.ServiceStateInactive:
		return model.ServiceStateInactive
	case model.ServiceStateFailed:
		return model.ServiceStateFailed
	case model.ServiceStateActivating:
		return model.ServiceStateActivating
	default:
		return model.ServiceStateUnknown
	}
}

// probeServiceState reads ActiveState/SubState via systemctl show.
func (t *SSH) probeServiceState(ctx context.Context, client *sshConn, service string) (string, error) {
	command := "systemctl show -p ActiveState,SubState --value " + shellQuote(service)
	stdout, stderr, err := runCommand(ctx, client, command)
	if err != nil {
		if unitIsMissing(stderr) {
			return "", apperr.ServiceNotFound(fmt.Errorf("service %q missing: %w", service, err))
		}
		return "", mapCommandError("show service state", err)
	}
	for _, line := range strings.Split(stdout, "\n") {
		value := strings.TrimSpace(line)
		if value != "" {
			return mapActiveState(value), nil
		}
	}
	return model.ServiceStateUnknown, nil
}

// hasWorkerProcess reports whether a Runner.Worker process is currently
// running on the node.
func (t *SSH) hasWorkerProcess(ctx context.Context, client *sshConn) bool {
	stdout, stderr, err := runCommand(ctx, client, workerCheckCommand)
	if err != nil {
		t.logger.Debug("runner worker check failed", "stderr", stderr, "error", err)
		return false
	}
	return strings.TrimSpace(stdout) == "busy"
}

// probeRunnerStatus derives online/busy/offline from the service state and the
// presence of a Runner.Worker process.
func (t *SSH) probeRunnerStatus(ctx context.Context, client *sshConn, state string) string {
	switch state {
	case model.ServiceStateActive:
		if t.hasWorkerProcess(ctx, client) {
			return model.RunnerStatusBusy
		}
		return model.RunnerStatusOnline
	case model.ServiceStateInactive, model.ServiceStateFailed:
		return model.RunnerStatusOffline
	default:
		return model.RunnerStatusUnknown
	}
}

// nodeIdle reports whether the runner can be restarted without interrupting a
// job: a non-active service or an active service without Runner.Worker.
func (t *SSH) nodeIdle(ctx context.Context, client *sshConn, service string) (bool, error) {
	state, err := t.probeServiceState(ctx, client, service)
	if err != nil {
		return false, err
	}
	if state != model.ServiceStateActive {
		return true, nil
	}
	return !t.hasWorkerProcess(ctx, client), nil
}

// WaitIdle implements Transport: it keeps one SSH connection and polls every
// five seconds until the runner is idle or timeout expires.
func (t *SSH) WaitIdle(ctx context.Context, n *model.Node, timeout time.Duration) error {
	client, err := t.dial(ctx, n)
	if err != nil {
		return err
	}
	defer client.Close()

	service, err := t.resolveService(ctx, client, n)
	if err != nil {
		return err
	}
	if timeout < 0 {
		timeout = 0
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	for {
		idle, err := t.nodeIdle(ctx, client, service)
		if err != nil {
			return err
		}
		if idle {
			return nil
		}
		timer := time.NewTimer(waitIdlePollInterval)
		select {
		case <-waitCtx.Done():
			timer.Stop()
			return apperr.StillBusy()
		case <-timer.C:
		}
	}
}

// probeRunnerVersion reads the runner version; failures are ignored because the
// version is informational only.
func (t *SSH) probeRunnerVersion(ctx context.Context, client *sshConn, n *model.Node) string {
	runnerDir := strings.TrimSpace(n.RunnerDir)
	if runnerDir == "" {
		runnerDir = model.DefaultRunnerDir
	}
	command := shellQuote(path.Join(runnerDir, "bin", "Runner.Listener")) + " --version"
	stdout, _, err := runCommand(ctx, client, command)
	if err != nil {
		t.logger.Debug("runner version unavailable", "node", n.Name, "error", err)
		return ""
	}
	if match := versionPattern.FindString(stdout); match != "" {
		return match
	}
	return strings.TrimSpace(stdout)
}

// probeRunnerName reads agentName from <runner_dir>/.runner; failures are
// ignored because the name is informational only.
func (t *SSH) probeRunnerName(ctx context.Context, client *sshConn, n *model.Node) string {
	runnerDir := strings.TrimSpace(n.RunnerDir)
	if runnerDir == "" {
		runnerDir = model.DefaultRunnerDir
	}
	data, exists, err := t.readRemoteFile(ctx, client, n, path.Join(runnerDir, ".runner"))
	if err != nil || !exists {
		return ""
	}
	// Some runner installs write the config file with a UTF-8 BOM.
	data = bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	var settings struct {
		AgentName string `json:"agentName"`
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		return ""
	}
	return strings.TrimSpace(settings.AgentName)
}

// Probe implements Transport.
func (t *SSH) Probe(ctx context.Context, n *model.Node) (Status, error) {
	client, err := t.dial(ctx, n)
	if err != nil {
		return Status{}, err
	}
	defer client.Close()

	service, err := t.resolveService(ctx, client, n)
	if err != nil {
		return Status{}, err
	}
	state, err := t.probeServiceState(ctx, client, service)
	if err != nil {
		return Status{}, err
	}
	return Status{
		ServiceState:  state,
		RunnerStatus:  t.probeRunnerStatus(ctx, client, state),
		RunnerName:    t.probeRunnerName(ctx, client, n),
		RunnerVersion: t.probeRunnerVersion(ctx, client, n),
		CheckedAt:     time.Now().UTC(),
		ServiceName:   service,
	}, nil
}

// ServiceAction implements Transport.
func (t *SSH) ServiceAction(ctx context.Context, n *model.Node, action string) error {
	switch action {
	case model.ActionStart, model.ActionStop, model.ActionRestart:
	default:
		return apperr.InvalidArgument("不支持的操作，请选择启动、停止或重启")
	}
	client, err := t.dial(ctx, n)
	if err != nil {
		return err
	}
	defer client.Close()

	service, err := t.resolveService(ctx, client, n)
	if err != nil {
		return err
	}
	command := fmt.Sprintf("%ssystemctl %s %s", sudoPrefix(n.UseSudo), action, shellQuote(service))
	stdout, stderr, err := runCommand(ctx, client, command)
	_ = stdout
	if err != nil {
		if unitIsMissing(stderr) {
			return apperr.ServiceNotFound(fmt.Errorf("service %q missing: %w", service, err))
		}
		return mapCommandError("systemctl "+action, err)
	}
	return nil
}

// readRemoteFile reads a remote file over SFTP, falling back to
// "sudo -n cat" when the file is not readable by the SSH user.
func (t *SSH) readRemoteFile(ctx context.Context, client *sshConn, n *model.Node, remotePath string) ([]byte, bool, error) {
	data, err := sftpReadFile(client.Client, remotePath)
	if err == nil {
		return data, true, nil
	}
	if isMissingFileError(err) && !isSudoFallbackAllowed(n) {
		return nil, false, nil
	}
	if isSudoFallbackAllowed(n) || isPermissionError(err) {
		stdout, stderr, cmdErr := runCommand(ctx, client, "sudo -n cat "+shellQuote(remotePath))
		if cmdErr == nil {
			return []byte(stdout), true, nil
		}
		if isMissingFileError(errors.New(stderr)) || unitIsMissing(stderr) {
			return nil, false, nil
		}
		t.logger.Debug("sudo fallback read failed", "node", n.Name, "path", remotePath, "error", cmdErr)
	}
	if isMissingFileError(err) {
		return nil, false, nil
	}
	return nil, false, apperr.CommandFailed(fmt.Errorf("read remote file %q: %w", remotePath, err))
}

// isSudoFallbackAllowed reports whether sudo fallback should be attempted.
func isSudoFallbackAllowed(n *model.Node) bool { return n != nil && n.UseSudo }

// sftpReadFile reads a file over SFTP.
func sftpReadFile(client *ssh.Client, remotePath string) ([]byte, error) {
	sftpClient, err := sftp.NewClient(client)
	if err != nil {
		return nil, fmt.Errorf("open sftp client: %w", err)
	}
	defer sftpClient.Close()
	file, err := sftpClient.Open(remotePath)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(file)
}

// ListEnv implements Transport; plain-text values are returned to the
// caller for the local management API (never logged or audited).
func (t *SSH) ListEnv(ctx context.Context, n *model.Node) ([]model.EnvVar, error) {
	client, err := t.dial(ctx, n)
	if err != nil {
		return nil, err
	}
	defer client.Close()
	content, exists, err := t.readRemoteFile(ctx, client, n, EnvPath(n.RunnerDir))
	if err != nil {
		return nil, err
	}
	if !exists {
		return []model.EnvVar{}, nil
	}
	return ParseEnvKeys(string(content)), nil
}

// ApplyEnv implements Transport: merge, write 0600, backup, atomically replace
// and verify by reading back.
func (t *SSH) ApplyEnv(ctx context.Context, n *model.Node, set map[string]string, unset []string) error {
	client, err := t.dial(ctx, n)
	if err != nil {
		return err
	}
	defer client.Close()

	envPath := EnvPath(n.RunnerDir)
	existing, exists, err := t.readRemoteFile(ctx, client, n, envPath)
	if err != nil {
		return err
	}
	if !exists {
		existing = nil
	}
	merged := MergeEnv(string(existing), set, unset)

	if writeErr := t.writeEnvDirect(client, envPath, merged); writeErr != nil {
		if n.UseSudo && (isPermissionError(writeErr) || isReadOnlyError(writeErr)) {
			if sudoErr := t.writeEnvSudo(ctx, client, envPath, merged); sudoErr != nil {
				return sudoErr
			}
		} else {
			return apperr.CommandFailed(fmt.Errorf("write %s: %w", envPath, writeErr))
		}
	}

	verified, verifyExists, err := t.readRemoteFile(ctx, client, n, envPath)
	if err != nil {
		return err
	}
	if !verifyExists || !MergeEnvVerified(string(verified), set, unset) {
		return apperr.CommandFailed(fmt.Errorf("verify %s failed", envPath))
	}
	return nil
}

// isReadOnlyError reports whether err looks like a read-only filesystem issue.
func isReadOnlyError(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "read-only")
}

// writeEnvDirect writes the new .env through SFTP, then renames it into place.
func (t *SSH) writeEnvDirect(client *sshConn, envPath, content string) error {
	sftpClient, err := sftp.NewClient(client.Client)
	if err != nil {
		return fmt.Errorf("open sftp client: %w", err)
	}
	defer sftpClient.Close()

	timestamp := time.Now().UTC().Format("20060102T150405Z")
	tmpPath := path.Join(path.Dir(envPath), fmt.Sprintf(".env.tmp-%d", time.Now().UnixNano()))
	file, err := sftpClient.Create(tmpPath)
	if err != nil {
		return err
	}
	cleanup := func() { _ = sftpClient.Remove(tmpPath) }
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		cleanup()
		return err
	}
	if _, err := file.Write([]byte(content)); err != nil {
		_ = file.Close()
		cleanup()
		return err
	}
	if err := file.Close(); err != nil {
		cleanup()
		return err
	}

	if _, statErr := sftpClient.Stat(envPath); statErr == nil {
		if err := sftpClient.Rename(envPath, envPath+".bak."+timestamp); err != nil {
			cleanup()
			return err
		}
	}
	if err := sftpClient.Rename(tmpPath, envPath); err != nil {
		cleanup()
		return err
	}
	if err := sftpClient.Chmod(envPath, 0o600); err != nil {
		return err
	}
	return nil
}

// writeEnvSudo writes through /tmp and moves the file with passwordless sudo.
// Values are carried in the uploaded file, never in the command line.
func (t *SSH) writeEnvSudo(ctx context.Context, client *sshConn, envPath, content string) error {
	sftpClient, err := sftp.NewClient(client.Client)
	if err != nil {
		return apperr.CommandFailed(fmt.Errorf("open sftp client: %w", err))
	}
	defer sftpClient.Close()

	tmpPath := path.Join("/tmp", fmt.Sprintf(".runnerdeck-env-%d", time.Now().UnixNano()))
	file, err := sftpClient.Create(tmpPath)
	if err != nil {
		return apperr.CommandFailed(fmt.Errorf("create remote temp file: %w", err))
	}
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		_ = sftpClient.Remove(tmpPath)
		return apperr.CommandFailed(fmt.Errorf("chmod remote temp file: %w", err))
	}
	if _, err := file.Write([]byte(content)); err != nil {
		_ = file.Close()
		_ = sftpClient.Remove(tmpPath)
		return apperr.CommandFailed(fmt.Errorf("write remote temp file: %w", err))
	}
	if err := file.Close(); err != nil {
		_ = sftpClient.Remove(tmpPath)
		return apperr.CommandFailed(fmt.Errorf("close remote temp file: %w", err))
	}

	timestamp := time.Now().UTC().Format("20060102T150405Z")
	if _, _, testErr := runCommand(ctx, client, "sudo -n test -e "+shellQuote(envPath)); testErr == nil {
		backup := envPath + ".bak." + timestamp
		if _, stderr, err := runCommand(ctx, client, "sudo -n cp -p "+shellQuote(envPath)+" "+shellQuote(backup)); err != nil {
			_ = sftpClient.Remove(tmpPath)
			return mapCommandError("backup .env", fmt.Errorf("%w (%s)", err, stderr))
		}
	}
	if _, stderr, err := runCommand(ctx, client, "sudo -n mv -f "+shellQuote(tmpPath)+" "+shellQuote(envPath)); err != nil {
		_ = sftpClient.Remove(tmpPath)
		return mapCommandError("replace .env", fmt.Errorf("%w (%s)", err, stderr))
	}
	if _, stderr, err := runCommand(ctx, client, "sudo -n chmod 600 "+shellQuote(envPath)); err != nil {
		t.logger.Warn("chmod .env after sudo write failed", "path", envPath, "stderr", stderr, "error", err)
	}
	return nil
}

// Logs implements Transport using journalctl.
func (t *SSH) Logs(ctx context.Context, n *model.Node, lines int) ([]string, error) {
	client, err := t.dial(ctx, n)
	if err != nil {
		return nil, err
	}
	defer client.Close()
	service, err := t.resolveService(ctx, client, n)
	if err != nil {
		return nil, err
	}
	command := fmt.Sprintf("%sjournalctl -u %s -n %d --no-pager -o short-iso",
		sudoPrefix(n.UseSudo), shellQuote(service), lines)
	stdout, stderr, err := runCommand(ctx, client, command)
	if err != nil {
		return nil, mapCommandError("read journal logs: "+stderr, err)
	}
	out := make([]string, 0)
	for _, line := range strings.Split(stdout, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		out = append(out, strings.TrimRight(line, "\r"))
	}
	return out, nil
}
