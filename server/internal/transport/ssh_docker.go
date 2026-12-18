package transport

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"strings"
	"time"

	"github.com/pkg/sftp"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/apperr"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

const (
	// dockerHealthTimeout bounds the docker restart health check.
	dockerHealthTimeout = 30 * time.Second
	// dockerHealthPollInterval is the health check cadence.
	dockerHealthPollInterval = time.Second
)

// remoteDockerFileSnapshot captures a remote file for backup/rollback.
type remoteDockerFileSnapshot struct {
	path    string
	exists  bool
	content []byte
	mode    os.FileMode
}

// ReadDockerConfig implements Transport. It never reads ~/.docker/config.json
// auths: only proxies.default is parsed.
func (t *SSH) ReadDockerConfig(ctx context.Context, n *model.Node) (model.DockerConfig, error) {
	client, err := t.dial(ctx, n)
	if err != nil {
		return model.DockerConfig{}, err
	}
	defer client.Close()

	config := model.DockerConfig{}
	if stdout, _, stateErr := runCommand(ctx, client, "systemctl is-active docker"); stateErr == nil || strings.TrimSpace(stdout) != "" {
		config.Docker.Active = strings.TrimSpace(stdout) == "active"
	}
	if stdout, _, versionErr := runCommand(ctx, client, "docker version --format "+shellQuote("{{.Server.Version}}")); versionErr == nil {
		config.Docker.Version = strings.TrimSpace(stdout)
	}
	if stdout, _, psErr := runCommand(ctx, client, "docker ps -q"); psErr == nil {
		config.Docker.RunningContainers = countNonEmptyLines(stdout)
	}

	service, serviceErr := t.resolveService(ctx, client, n)
	if serviceErr != nil {
		t.logger.Debug("docker config: runner service unresolved", "node", n.Name, "error", serviceErr)
		service = n.ServiceName
	}
	systemdDir := t.dockerSystemdDir()
	daemonPath := daemonProxyFilePath(systemdDir)
	runnerPath := runnerProxyFilePath(systemdDir, service)
	home := t.remoteHome(ctx, client, n)
	cliPath := dockerCLIConfigPath(home)
	daemonJSONPath := t.dockerDaemonJSONPath()

	config.DaemonProxy = withDockerProxyPath(model.DockerProxy{}, daemonPath)
	if content, exists, readErr := t.readRemoteFile(ctx, client, n, daemonPath); readErr != nil {
		return model.DockerConfig{}, readErr
	} else if exists {
		config.DaemonProxy = withDockerProxyPath(parseSystemdProxy(string(content)), daemonPath)
	}

	config.RunnerProxy = withDockerProxyPath(model.DockerProxy{}, runnerPath)
	if runnerPath != "" {
		if content, exists, readErr := t.readRemoteFile(ctx, client, n, runnerPath); readErr != nil {
			return model.DockerConfig{}, readErr
		} else if exists {
			config.RunnerProxy = withDockerProxyPath(parseSystemdProxy(string(content)), runnerPath)
		}
	}

	config.CLIProxy = withDockerProxyPath(model.DockerProxy{}, cliPath)
	if content, exists, readErr := t.readRemoteFile(ctx, client, n, cliPath); readErr != nil {
		return model.DockerConfig{}, readErr
	} else if exists {
		config.CLIProxy = withDockerProxyPath(parseDockerCLIProxies(content), cliPath)
	}

	if content, exists, readErr := t.readRemoteFile(ctx, client, n, daemonJSONPath); readErr != nil {
		return model.DockerConfig{}, readErr
	} else if exists {
		config.HasDaemonJSON = true
		config.DaemonJSON = string(content)
	}
	return config, nil
}

// countNonEmptyLines counts non-blank lines in command output.
func countNonEmptyLines(output string) int {
	count := 0
	for _, line := range strings.Split(output, "\n") {
		if strings.TrimSpace(line) != "" {
			count++
		}
	}
	return count
}

// remoteHome resolves the SSH user's home directory on the node.
func (t *SSH) remoteHome(ctx context.Context, client *sshConn, n *model.Node) string {
	if home := strings.TrimSpace(t.dockerPaths.HomeDir); home != "" {
		return home
	}
	if stdout, _, err := runCommand(ctx, client, `printf %s "$HOME"`); err == nil {
		if home := strings.TrimSpace(stdout); home != "" {
			return home
		}
	}
	user := strings.TrimSpace(n.SSHUser)
	if user == "" {
		user = t.defaults.User
	}
	if user == "" {
		user = "ubuntu"
	}
	return "/home/" + user
}

// ApplyDockerConfig implements Transport.
func (t *SSH) ApplyDockerConfig(ctx context.Context, n *model.Node, change model.DockerChange) (model.DockerApplyResult, error) {
	result := model.DockerApplyResult{}
	client, err := t.dial(ctx, n)
	if err != nil {
		return result, err
	}
	defer client.Close()

	systemdDir := t.dockerSystemdDir()
	daemonProxyPath := daemonProxyFilePath(systemdDir)
	daemonJSONPath := t.dockerDaemonJSONPath()
	service := normalizeServiceUnit(n.ServiceName)
	if change.RunnerProxy != nil && service == "" {
		resolved, resolveErr := t.resolveService(ctx, client, n)
		if resolveErr != nil {
			return result, resolveErr
		}
		service = normalizeServiceUnit(resolved)
	}
	runnerProxyPath := runnerProxyFilePath(systemdDir, service)
	home := t.remoteHome(ctx, client, n)
	cliPath := dockerCLIConfigPath(home)

	// 1. Validate daemon.json before touching any file.
	if change.DaemonJSON != nil && *change.DaemonJSON != "" {
		if validateErr := t.validateDaemonJSON(ctx, client, n, *change.DaemonJSON); validateErr != nil {
			return result, validateErr
		}
	}

	snapshots := make([]remoteDockerFileSnapshot, 0, 4)

	// 2. Docker daemon proxy drop-in.
	if change.DaemonProxy != nil {
		snapshot, snapErr := t.snapshotDockerFile(ctx, client, n, daemonProxyPath)
		if snapErr != nil {
			return result, snapErr
		}
		current := parseSystemdProxy(string(snapshot.content))
		if !dockerProxyEqual(current, *change.DaemonProxy) {
			if backupErr := t.backupDockerFile(ctx, client, n, snapshot); backupErr != nil {
				return result, backupErr
			}
			snapshots = append(snapshots, snapshot)
			if change.DaemonProxy.Empty() {
				if removeErr := t.removeDockerFile(ctx, client, n, daemonProxyPath); removeErr != nil {
					return result, removeErr
				}
			} else if writeErr := t.writeDockerFile(ctx, client, n, daemonProxyPath, renderSystemdProxy(*change.DaemonProxy), 0o644); writeErr != nil {
				return result, writeErr
			}
			result.Applied.DaemonProxy = true
		}
	}

	// 3. Runner service proxy drop-in.
	if change.RunnerProxy != nil {
		if runnerProxyPath == "" || service == "" {
			return result, apperr.ServiceNotFound(errors.New("runner service is unknown, cannot write runner proxy drop-in"))
		}
		snapshot, snapErr := t.snapshotDockerFile(ctx, client, n, runnerProxyPath)
		if snapErr != nil {
			return result, snapErr
		}
		current := parseSystemdProxy(string(snapshot.content))
		if !dockerProxyEqual(current, *change.RunnerProxy) {
			if backupErr := t.backupDockerFile(ctx, client, n, snapshot); backupErr != nil {
				return result, backupErr
			}
			snapshots = append(snapshots, snapshot)
			if change.RunnerProxy.Empty() {
				if removeErr := t.removeDockerFile(ctx, client, n, runnerProxyPath); removeErr != nil {
					return result, removeErr
				}
			} else if writeErr := t.writeDockerFile(ctx, client, n, runnerProxyPath, renderSystemdProxy(*change.RunnerProxy), 0o644); writeErr != nil {
				return result, writeErr
			}
			result.Applied.RunnerProxy = true
		}
	}

	// 4. Docker CLI proxies (~/.docker/config.json, auths preserved).
	if change.CLIProxy != nil {
		snapshot, snapErr := t.snapshotDockerFile(ctx, client, n, cliPath)
		if snapErr != nil {
			return result, snapErr
		}
		current := parseDockerCLIProxies(snapshot.content)
		if !dockerProxyEqual(current, *change.CLIProxy) {
			merged, mergeErr := mergeDockerCLIConfig(snapshot.content, change.CLIProxy)
			if mergeErr != nil {
				return result, apperr.CommandFailed(mergeErr)
			}
			if backupErr := t.backupDockerFile(ctx, client, n, snapshot); backupErr != nil {
				return result, backupErr
			}
			snapshots = append(snapshots, snapshot)
			if writeErr := t.writeDockerFile(ctx, client, n, cliPath, string(merged), 0o600); writeErr != nil {
				return result, writeErr
			}
			result.Applied.CLIProxy = true
		}
	}

	// 5. /etc/docker/daemon.json.
	if change.DaemonJSON != nil {
		snapshot, snapErr := t.snapshotDockerFile(ctx, client, n, daemonJSONPath)
		if snapErr != nil {
			return result, snapErr
		}
		raw := *change.DaemonJSON
		changed := false
		if strings.TrimSpace(raw) == "" {
			changed = snapshot.exists
		} else {
			normalized := strings.TrimRight(raw, "\r\n") + "\n"
			changed = !snapshot.exists || strings.TrimSpace(string(snapshot.content)) != strings.TrimSpace(normalized)
		}
		if changed {
			if backupErr := t.backupDockerFile(ctx, client, n, snapshot); backupErr != nil {
				return result, backupErr
			}
			snapshots = append(snapshots, snapshot)
			if strings.TrimSpace(raw) == "" {
				if removeErr := t.removeDockerFile(ctx, client, n, daemonJSONPath); removeErr != nil {
					return result, removeErr
				}
			} else if writeErr := t.writeDockerFile(ctx, client, n, daemonJSONPath,
				strings.TrimRight(raw, "\r\n")+"\n", 0o644); writeErr != nil {
				return result, writeErr
			}
			result.Applied.DaemonJSON = true
		}
	}

	daemonChanged := result.Applied.DaemonProxy || result.Applied.DaemonJSON
	runnerChanged := result.Applied.RunnerProxy
	if !daemonChanged && !runnerChanged {
		return result, nil
	}

	// 6. Restart policy.
	switch change.RestartMode {
	case model.DockerRestartNone:
		result.RestartRequired = true
		return result, nil
	case model.DockerRestartForce:
		// restart immediately
	default:
		if waitErr := t.WaitIdle(ctx, n, dockerWaitTimeout(change.WaitTimeoutSeconds)); waitErr != nil {
			result.RestartRequired = true
			return result, waitErr
		}
	}

	if daemonChanged {
		if restartErr := t.restartDocker(ctx, client, n); restartErr != nil {
			rolledBack := t.restoreDockerSnapshots(ctx, client, n, snapshots) == nil
			result.RolledBack = rolledBack
			if rolledBack {
				// Best effort: bring docker back with the restored configuration.
				if recoverErr := t.restartDocker(ctx, client, n); recoverErr != nil {
					t.logger.Warn("docker restart after rollback failed", "node", n.Name, "error", recoverErr)
				}
			}
			return result, apperr.DockerUnhealthy(restartErr)
		}
		result.Restarted.Docker = true
	}
	if runnerChanged {
		if restartErr := t.restartRunnerService(ctx, client, n, service); restartErr != nil {
			return result, restartErr
		}
		result.Restarted.Runner = true
	}
	return result, nil
}

// validateDaemonJSON validates daemon.json with dockerd, falling back to a JSON
// object check when the binary is unavailable.
func (t *SSH) validateDaemonJSON(ctx context.Context, client *sshConn, n *model.Node, content string) error {
	if err := validateDaemonJSONObject(content); err != nil {
		return apperr.DockerValidateFailed(err)
	}
	tmpPath := path.Join(t.dockerTempDir(), fmt.Sprintf(".runnerdeck-daemon-%d.json", time.Now().UnixNano()))
	if writeErr := t.writeDockerFile(ctx, client, n, tmpPath, content, 0o600); writeErr != nil {
		return apperr.CommandFailed(fmt.Errorf("upload daemon.json for validation: %w", writeErr))
	}
	defer func() {
		if removeErr := t.removeDockerFile(ctx, client, n, tmpPath); removeErr != nil {
			t.logger.Debug("remove daemon.json temp file failed", "path", tmpPath, "error", removeErr)
		}
	}()

	command := sudoPrefix(n.UseSudo) + "dockerd --validate --config-file " + shellQuote(tmpPath)
	stdout, stderr, err := runCommand(ctx, client, command)
	_ = stdout
	if err == nil {
		return nil
	}
	if commandExitStatusIs(err, 127) || strings.Contains(strings.ToLower(stderr), "command not found") ||
		strings.Contains(strings.ToLower(stderr), "no such file or directory") {
		// dockerd is unavailable: the JSON object check above is the fallback.
		t.logger.Debug("dockerd unavailable, falling back to JSON validation", "node", n.Name)
		return nil
	}
	return apperr.DockerValidateFailed(fmt.Errorf("dockerd --validate failed: %w (%s)", err, strings.TrimSpace(stderr)))
}

// commandExitStatusIs reports whether err is a remote exit status equal to want.
func commandExitStatusIs(err error, want int) bool {
	status, ok := commandExitStatus(err)
	return ok && status == want
}

// snapshotDockerFile reads a remote file and its mode for backup/rollback.
func (t *SSH) snapshotDockerFile(ctx context.Context, client *sshConn, n *model.Node, remotePath string) (remoteDockerFileSnapshot, error) {
	snapshot := remoteDockerFileSnapshot{path: remotePath, mode: 0o644}
	content, exists, err := t.readRemoteFile(ctx, client, n, remotePath)
	if err != nil {
		return snapshot, err
	}
	snapshot.exists = exists
	snapshot.content = content
	if exists {
		if mode, modeErr := remoteFileMode(client, remotePath); modeErr == nil {
			snapshot.mode = mode
		}
	}
	return snapshot, nil
}

// remoteFileMode reads a file mode over SFTP.
func remoteFileMode(client *sshConn, remotePath string) (os.FileMode, error) {
	sftpClient, err := sftp.NewClient(client.Client)
	if err != nil {
		return 0, err
	}
	defer sftpClient.Close()
	info, err := sftpClient.Stat(remotePath)
	if err != nil {
		return 0, err
	}
	return info.Mode().Perm(), nil
}

// backupDockerFile writes a .bak.<UTC timestamp> copy of an existing file.
func (t *SSH) backupDockerFile(ctx context.Context, client *sshConn, n *model.Node, snapshot remoteDockerFileSnapshot) error {
	if !snapshot.exists {
		return nil
	}
	backupPath := snapshot.path + ".bak." + time.Now().UTC().Format("20060102T150405Z")
	return t.writeDockerFile(ctx, client, n, backupPath, string(snapshot.content), snapshot.mode)
}

// restoreDockerSnapshots restores every modified file from its snapshot.
func (t *SSH) restoreDockerSnapshots(ctx context.Context, client *sshConn, n *model.Node, snapshots []remoteDockerFileSnapshot) error {
	var firstErr error
	for _, snapshot := range snapshots {
		var err error
		if snapshot.exists {
			err = t.writeDockerFile(ctx, client, n, snapshot.path, string(snapshot.content), snapshot.mode)
		} else {
			err = t.removeDockerFile(ctx, client, n, snapshot.path)
		}
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// writeDockerFile writes a remote file, preferring SFTP and falling back to
// passwordless sudo when the node needs it.
func (t *SSH) writeDockerFile(ctx context.Context, client *sshConn, n *model.Node, remotePath, content string, mode os.FileMode) error {
	directErr := t.writeDockerFileSFTP(client, remotePath, content, mode)
	if directErr == nil {
		return nil
	}
	if !n.UseSudo {
		return apperr.CommandFailed(fmt.Errorf("write %s: %w", remotePath, directErr))
	}
	return t.writeDockerFileSudo(ctx, client, remotePath, content, mode)
}

// writeDockerFileSFTP writes through the SFTP subsystem.
func (t *SSH) writeDockerFileSFTP(client *sshConn, remotePath, content string, mode os.FileMode) error {
	sftpClient, err := sftp.NewClient(client.Client)
	if err != nil {
		return fmt.Errorf("open sftp client: %w", err)
	}
	defer sftpClient.Close()
	dir := path.Dir(remotePath)
	if err := sftpClient.MkdirAll(dir); err != nil {
		return err
	}
	tmpPath := path.Join(dir, fmt.Sprintf(".runnerdeck-%d.tmp", time.Now().UnixNano()))
	file, err := sftpClient.Create(tmpPath)
	if err != nil {
		return err
	}
	cleanup := func() { _ = sftpClient.Remove(tmpPath) }
	if err := file.Chmod(mode); err != nil {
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
	if err := sftpClient.Rename(tmpPath, remotePath); err != nil {
		// Some SFTP servers refuse to replace an existing target.
		_ = sftpClient.Remove(remotePath)
		if err := sftpClient.Rename(tmpPath, remotePath); err != nil {
			cleanup()
			return err
		}
	}
	if err := sftpClient.Chmod(remotePath, mode); err != nil {
		return err
	}
	return nil
}

// writeDockerFileSudo uploads to /tmp and moves the file with passwordless
// sudo. File contents never appear on a command line.
func (t *SSH) writeDockerFileSudo(ctx context.Context, client *sshConn, remotePath, content string, mode os.FileMode) error {
	sftpClient, err := sftp.NewClient(client.Client)
	if err != nil {
		return apperr.CommandFailed(fmt.Errorf("open sftp client: %w", err))
	}
	defer sftpClient.Close()
	tmpPath := path.Join(t.dockerTempDir(), fmt.Sprintf(".runnerdeck-docker-%d", time.Now().UnixNano()))
	file, err := sftpClient.Create(tmpPath)
	if err != nil {
		return apperr.CommandFailed(fmt.Errorf("create remote temp file: %w", err))
	}
	if err := file.Chmod(mode); err != nil {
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

	commands := []string{
		"sudo -n mkdir -p " + shellQuote(path.Dir(remotePath)),
		"sudo -n mv -f " + shellQuote(tmpPath) + " " + shellQuote(remotePath),
		fmt.Sprintf("sudo -n chmod %04o %s", mode.Perm(), shellQuote(remotePath)),
	}
	for _, command := range commands {
		if _, stderr, cmdErr := runCommand(ctx, client, command); cmdErr != nil {
			_ = sftpClient.Remove(tmpPath)
			return mapCommandError("write docker file: "+stderr, cmdErr)
		}
	}
	return nil
}

// removeDockerFile removes a remote file, tolerating a missing file.
func (t *SSH) removeDockerFile(ctx context.Context, client *sshConn, n *model.Node, remotePath string) error {
	sftpClient, err := sftp.NewClient(client.Client)
	if err != nil {
		return apperr.CommandFailed(fmt.Errorf("open sftp client: %w", err))
	}
	err = sftpClient.Remove(remotePath)
	_ = sftpClient.Close()
	if err == nil || isMissingFileError(err) {
		return nil
	}
	if n.UseSudo && isPermissionError(err) {
		if _, stderr, cmdErr := runCommand(ctx, client, "sudo -n rm -f "+shellQuote(remotePath)); cmdErr != nil {
			return mapCommandError("remove docker file: "+stderr, cmdErr)
		}
		return nil
	}
	return apperr.CommandFailed(fmt.Errorf("remove %s: %w", remotePath, err))
}

// restartDocker reloads systemd units, restarts docker and waits for health.
func (t *SSH) restartDocker(ctx context.Context, client *sshConn, n *model.Node) error {
	prefix := sudoPrefix(n.UseSudo)
	if _, stderr, err := runCommand(ctx, client, prefix+"systemctl daemon-reload"); err != nil {
		return mapCommandError("systemctl daemon-reload: "+stderr, err)
	}
	if _, stderr, err := runCommand(ctx, client, prefix+"systemctl restart docker"); err != nil {
		return mapCommandError("systemctl restart docker: "+stderr, err)
	}

	deadline := time.Now().Add(dockerHealthTimeout)
	var lastErr error
	for {
		activeOutput, _, activeErr := runCommand(ctx, client, prefix+"systemctl is-active docker")
		active := strings.TrimSpace(activeOutput) == "active"
		_, infoStderr, infoErr := runCommand(ctx, client, prefix+"docker info")
		if activeErr != nil {
			active = strings.TrimSpace(activeOutput) == "active"
		}
		if active && infoErr == nil {
			return nil
		}
		lastErr = fmt.Errorf("docker health check failed (active=%v, info=%v %s)",
			active, infoErr, strings.TrimSpace(infoStderr))
		if time.Now().After(deadline) {
			return apperr.DockerUnhealthy(lastErr)
		}
		select {
		case <-ctx.Done():
			return apperr.Timeout(ctx.Err())
		case <-time.After(dockerHealthPollInterval):
		}
	}
}

// restartRunnerService restarts the runner systemd unit.
func (t *SSH) restartRunnerService(ctx context.Context, client *sshConn, n *model.Node, service string) error {
	if service == "" {
		return apperr.ServiceNotFound(errors.New("runner service is unknown"))
	}
	command := sudoPrefix(n.UseSudo) + "systemctl restart " + shellQuote(service)
	if _, stderr, err := runCommand(ctx, client, command); err != nil {
		return mapCommandError("systemctl restart runner: "+stderr, err)
	}
	return nil
}
