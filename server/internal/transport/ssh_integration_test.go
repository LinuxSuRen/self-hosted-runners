package transport_test

// This file proves the real SSH transport against an in-process SSH server.
// Nothing leaves the machine: the listener binds 127.0.0.1:0, keys are
// generated per test, remote commands run against fake systemctl/journalctl
// scripts, and the SFTP subsystem is restricted to the test's temporary root.

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/apperr"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/config"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/transport"
)

const (
	testServiceUnit   = "actions.runner.TestOrg-TestRepo.gh-runner-99"
	testRunnerName    = "ssh-runner-test"
	testRunnerVersion = "2.319.1"
)

// testSSHServer is an in-process SSH server with a jailed SFTP subsystem.
type testSSHServer struct {
	root          string
	fakeBin       string
	actionsLog    string
	forwardLog    string
	clientKeyPath string
	hostPublicKey ssh.PublicKey
	port          int
	forward       bool
}

// testSSHServerOptions configures the authentication and forwarding abilities
// of the in-process server.
type testSSHServerOptions struct {
	// keyAuth authorizes the generated client key.
	keyAuth bool
	// password enables password authentication with the given value.
	password string
	// forward accepts direct-tcpip channels (jump-host behaviour).
	forward bool
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// startTestSSHServer starts a key-authenticated server (the original
// behaviour used by the non-jump integration tests).
func startTestSSHServer(t *testing.T) *testSSHServer {
	t.Helper()
	return startTestSSHServerWithOptions(t, testSSHServerOptions{keyAuth: true})
}

// startTestSSHServerWithOptions starts the in-process server and registers
// cleanup.
func startTestSSHServerWithOptions(t *testing.T, opts testSSHServerOptions) *testSSHServer {
	t.Helper()
	root := t.TempDir()
	fakeBin := filepath.Join(root, "fake-bin")
	if err := os.MkdirAll(fakeBin, 0o755); err != nil {
		t.Fatalf("create fake bin dir: %v", err)
	}
	actionsLog := filepath.Join(root, "actions.log")
	forwardLog := filepath.Join(root, "forward.log")
	writeExecutable(t, filepath.Join(fakeBin, "systemctl"), fakeSystemctlScript())
	writeExecutable(t, filepath.Join(fakeBin, "journalctl"), fakeJournalctlScript())
	// A marker file controls whether a Runner.Worker process is "running".
	writeExecutable(t, filepath.Join(fakeBin, "pgrep"), fakePgrepScript())
	// Fake Docker CLI and daemon validator used by the Docker config tests.
	writeExecutable(t, filepath.Join(fakeBin, "docker"), fakeDockerScript())
	writeExecutable(t, filepath.Join(fakeBin, "dockerd"), fakeDockerdScript())

	clientKeyPath, clientSigner := writeClientKey(t, root)
	hostSigner := newSigner(t)

	serverConfig := &ssh.ServerConfig{}
	if opts.keyAuth {
		serverConfig.PublicKeyCallback = func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if bytes.Equal(key.Marshal(), clientSigner.PublicKey().Marshal()) {
				return nil, nil
			}
			return nil, fmt.Errorf("unauthorized key")
		}
	}
	if opts.password != "" {
		expected := opts.password
		serverConfig.PasswordCallback = func(_ ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if subtle.ConstantTimeCompare(password, []byte(expected)) == 1 {
				return nil, nil
			}
			return nil, fmt.Errorf("invalid password")
		}
	}
	serverConfig.AddHostKey(hostSigner)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	server := &testSSHServer{
		root:          root,
		fakeBin:       fakeBin,
		actionsLog:    actionsLog,
		forwardLog:    forwardLog,
		clientKeyPath: clientKeyPath,
		hostPublicKey: hostSigner.PublicKey(),
		port:          listener.Addr().(*net.TCPAddr).Port,
		forward:       opts.forward,
	}
	jailedSFTP := &jailedSFTPHandler{root: root}
	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			go serveTestSSHConn(conn, serverConfig, server, jailedSFTP)
		}
	}()

	return server
}

// serveTestSSHConn handles one SSH connection.
func serveTestSSHConn(raw net.Conn, cfg *ssh.ServerConfig, server *testSSHServer, sftpHandler *jailedSFTPHandler) {
	defer raw.Close()
	serverConn, channels, requests, err := ssh.NewServerConn(raw, cfg)
	if err != nil {
		return
	}
	defer serverConn.Close()
	go ssh.DiscardRequests(requests)

	for newChannel := range channels {
		switch newChannel.ChannelType() {
		case "session":
			channel, channelRequests, err := newChannel.Accept()
			if err != nil {
				continue
			}
			go serveTestSession(channel, channelRequests, server.root, server.fakeBin, server.actionsLog, sftpHandler)
		case "direct-tcpip":
			if !server.forward {
				_ = newChannel.Reject(ssh.UnknownChannelType, "direct-tcpip is not enabled")
				continue
			}
			go serveDirectTCPIP(newChannel, server.forwardLog)
		default:
			_ = newChannel.Reject(ssh.UnknownChannelType, "only session channels are supported")
		}
	}
}

// serveDirectTCPIP implements the jump-host forwarding used by
// ssh.Client.DialContext. Every forwarded connection is recorded so tests can
// prove the target was reached through the jump host.
func serveDirectTCPIP(newChannel ssh.NewChannel, forwardLog string) {
	var payload struct {
		Host       string
		Port       uint32
		OriginHost string
		OriginPort uint32
	}
	if err := ssh.Unmarshal(newChannel.ExtraData(), &payload); err != nil {
		_ = newChannel.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	address := net.JoinHostPort(payload.Host, strconv.Itoa(int(payload.Port)))
	target, err := net.DialTimeout("tcp", address, 5*time.Second)
	if err != nil {
		_ = newChannel.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	channel, requests, err := newChannel.Accept()
	if err != nil {
		_ = target.Close()
		return
	}
	go ssh.DiscardRequests(requests)
	if forwardLog != "" {
		if logFile, logErr := os.OpenFile(forwardLog, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600); logErr == nil {
			_, _ = logFile.WriteString(address + "\n")
			_ = logFile.Close()
		}
	}
	go func() {
		_, _ = io.Copy(target, channel)
		_ = target.Close()
	}()
	_, _ = io.Copy(channel, target)
	_ = channel.Close()
}

// serveTestSession handles exec and sftp subsystem requests of one channel.
func serveTestSession(channel ssh.Channel, requests <-chan *ssh.Request, root, fakeBin, actionsLog string, sftpHandler *jailedSFTPHandler) {
	defer channel.Close()
	for request := range requests {
		switch request.Type {
		case "exec":
			var payload struct{ Command string }
			if err := ssh.Unmarshal(request.Payload, &payload); err != nil {
				_ = request.Reply(false, nil)
				return
			}
			_ = request.Reply(true, nil)
			status := runTestCommand(channel, payload.Command, root, fakeBin, actionsLog)
			_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(&struct{ Status uint32 }{status}))
			return
		case "subsystem":
			var payload struct{ Name string }
			if err := ssh.Unmarshal(request.Payload, &payload); err != nil || payload.Name != "sftp" {
				_ = request.Reply(false, nil)
				continue
			}
			_ = request.Reply(true, nil)
			requestServer := sftp.NewRequestServer(channel, sftp.Handlers{
				FileGet:  sftpHandler,
				FilePut:  sftpHandler,
				FileCmd:  sftpHandler,
				FileList: sftpHandler,
			})
			_ = requestServer.Serve()
			_ = requestServer.Close()
			return
		default:
			_ = request.Reply(false, nil)
		}
	}
}

// runTestCommand executes a remote command against the fake bin directory.
func runTestCommand(channel ssh.Channel, command, root, fakeBin, actionsLog string) uint32 {
	cmd := exec.Command("/bin/sh", "-c", command)
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"PATH="+fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"HOME="+root,
		"TMPDIR="+root,
		"RUNNERDECK_TEST_ACTIONS_LOG="+actionsLog,
		"RUNNERDECK_TEST_WORKER_MARKER="+filepath.Join(root, "worker.marker"),
		"RUNNERDECK_TEST_DOCKER_UNHEALTHY="+filepath.Join(root, "docker-unhealthy.marker"),
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if stdout.Len() > 0 {
		_, _ = channel.Write(stdout.Bytes())
	}
	if stderr.Len() > 0 {
		_, _ = channel.Stderr().Write(stderr.Bytes())
	}
	if runErr != nil {
		return 1
	}
	return 0
}

// fakeSystemctlScript returns a script that answers the commands issued by the
// SSH transport and records service actions.
func fakeSystemctlScript() string {
	return `#!/bin/sh
# Fake systemctl for the in-process SSH integration test.
case "$1" in
  list-units)
    echo "` + testServiceUnit + `.service loaded active running GitHub Actions Runner"
    ;;
  show)
    echo active
    echo running
    ;;
  is-active)
    echo active
    ;;
  daemon-reload)
    echo "$@" >> "$RUNNERDECK_TEST_ACTIONS_LOG"
    ;;
  start|stop|restart)
    echo "$@" >> "$RUNNERDECK_TEST_ACTIONS_LOG"
    ;;
esac
exit 0
`
}

// fakePgrepScript returns a pgrep stand-in: exit 0 (a Runner.Worker exists)
// when the marker file is present, exit 1 otherwise.
func fakePgrepScript() string {
	return `#!/bin/sh
if [ -f "$RUNNERDECK_TEST_WORKER_MARKER" ]; then
  exit 0
fi
exit 1
`
}

// fakeDockerScript returns a Docker CLI stand-in with a controllable health
// check (docker info fails while the unhealthy marker exists).
func fakeDockerScript() string {
	return `#!/bin/sh
case "$1" in
  version)
    echo "29.1.3"
    ;;
  ps)
    echo "container-1"
    echo "container-2"
    ;;
  info)
    if [ -f "$RUNNERDECK_TEST_DOCKER_UNHEALTHY" ]; then
      echo "docker daemon is not responding" >&2
      exit 1
    fi
    ;;
esac
exit 0
`
}

// fakeDockerdScript validates daemon.json: a file containing INVALID_MARKER
// fails validation, everything else passes.
func fakeDockerdScript() string {
	return `#!/bin/sh
config=""
while [ $# -gt 0 ]; do
  case "$1" in
    --config-file)
      config="$2"
      shift
      ;;
  esac
  shift
done
if [ -n "$config" ] && grep -q "INVALID_MARKER" "$config" 2>/dev/null; then
  echo "invalid daemon configuration" >&2
  exit 1
fi
exit 0
`
}

// fakeJournalctlScript returns fixed journal lines.
func fakeJournalctlScript() string {
	return `#!/bin/sh
echo "2026-12-18T09:05:01+0800 host Runner.Listener[123]: Listening for Jobs"
echo "2026-12-18T09:05:02+0800 host Runner.Listener[123]: Running job build"
exit 0
`
}

// writeClientKey writes an ed25519 client key in OpenSSH format.
func writeClientKey(t *testing.T, dir string) (string, ssh.Signer) {
	t.Helper()
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate client key: %v", err)
	}
	block, err := ssh.MarshalPrivateKey(privateKey, "runnerdeck-test")
	if err != nil {
		t.Fatalf("marshal client key: %v", err)
	}
	keyPath := filepath.Join(dir, "id_ed25519")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatalf("write client key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatalf("client signer: %v", err)
	}
	return keyPath, signer
}

// newSigner generates an ed25519 host key signer.
func newSigner(t *testing.T) ssh.Signer {
	t.Helper()
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate host key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatalf("host signer: %v", err)
	}
	return signer
}

// writeExecutable writes a 0755 script.
func writeExecutable(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// writeTestFile writes a file with the given mode.
func writeTestFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// readTestFile reads a file or fails the test.
func readTestFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

// jailedSFTPHandler serves the real filesystem but refuses any path outside
// the test root, so SFTP operations can never touch the repository or host.
type jailedSFTPHandler struct {
	root string
}

// resolve maps a client SFTP path, rejecting anything outside root.
func (h *jailedSFTPHandler) resolve(name string) (string, error) {
	if !filepath.IsAbs(name) {
		return "", os.ErrPermission
	}
	clean := filepath.Clean(name)
	if clean == h.root || strings.HasPrefix(clean, h.root+string(os.PathSeparator)) {
		return clean, nil
	}
	return "", os.ErrPermission
}

// Fileread implements sftp.FileReader.
func (h *jailedSFTPHandler) Fileread(request *sftp.Request) (io.ReaderAt, error) {
	if !request.Pflags().Read {
		return nil, os.ErrInvalid
	}
	resolved, err := h.resolve(request.Filepath)
	if err != nil {
		return nil, err
	}
	return os.Open(resolved)
}

// Filewrite implements sftp.FileWriter.
func (h *jailedSFTPHandler) Filewrite(request *sftp.Request) (io.WriterAt, error) {
	flags := request.Pflags()
	if !flags.Write {
		return nil, os.ErrInvalid
	}
	resolved, err := h.resolve(request.Filepath)
	if err != nil {
		return nil, err
	}
	openFlags := os.O_WRONLY
	if flags.Creat {
		openFlags |= os.O_CREATE
	}
	if flags.Trunc {
		openFlags |= os.O_TRUNC
	}
	if flags.Excl {
		openFlags |= os.O_EXCL
	}
	return os.OpenFile(resolved, openFlags, 0o600)
}

// Filecmd implements sftp.FileCmder for the operations used by the transport.
func (h *jailedSFTPHandler) Filecmd(request *sftp.Request) error {
	resolved, err := h.resolve(request.Filepath)
	if err != nil {
		return err
	}
	switch request.Method {
	case "Setstat":
		flags := request.AttrFlags()
		attributes := request.Attributes()
		switch {
		case flags.Permissions:
			return os.Chmod(resolved, attributes.FileMode())
		case flags.Size:
			return os.Truncate(resolved, int64(attributes.Size))
		case flags.Acmodtime:
			return os.Chtimes(resolved, attributes.AccessTime(), attributes.ModTime())
		default:
			return nil
		}
	case "Rename":
		target, err := h.resolve(request.Target)
		if err != nil {
			return err
		}
		return os.Rename(resolved, target)
	case "Remove", "Rmdir":
		return os.Remove(resolved)
	case "Mkdir":
		return os.Mkdir(resolved, 0o755)
	default:
		return fmt.Errorf("unsupported sftp command %q", request.Method)
	}
}

// Filelist implements sftp.FileLister.
func (h *jailedSFTPHandler) Filelist(request *sftp.Request) (sftp.ListerAt, error) {
	resolved, err := h.resolve(request.Filepath)
	if err != nil {
		return nil, err
	}
	switch request.Method {
	case "Stat":
		info, statErr := os.Stat(resolved)
		if statErr != nil {
			return nil, statErr
		}
		return fileInfoLister{info}, nil
	case "List":
		entries, readErr := os.ReadDir(resolved)
		if readErr != nil {
			return nil, readErr
		}
		infos := make([]os.FileInfo, 0, len(entries))
		for _, entry := range entries {
			info, infoErr := entry.Info()
			if infoErr != nil {
				return nil, infoErr
			}
			infos = append(infos, info)
		}
		return fileInfoLister(infos), nil
	default:
		return nil, fmt.Errorf("unsupported sftp list command %q", request.Method)
	}
}

// fileInfoLister implements sftp.ListerAt over a fixed snapshot.
type fileInfoLister []os.FileInfo

// ListAt implements sftp.ListerAt.
func (l fileInfoLister) ListAt(target []os.FileInfo, offset int64) (int, error) {
	if offset >= int64(len(l)) {
		return 0, io.EOF
	}
	copied := copy(target, l[offset:])
	if offset+int64(copied) >= int64(len(l)) {
		return copied, io.EOF
	}
	return copied, nil
}

// compile-time interface assertions.
var (
	_ sftp.FileReader = (*jailedSFTPHandler)(nil)
	_ sftp.FileWriter = (*jailedSFTPHandler)(nil)
	_ sftp.FileCmder  = (*jailedSFTPHandler)(nil)
	_ sftp.FileLister = (*jailedSFTPHandler)(nil)
)

// TestSSHTransportInProcessServer exercises the real SSH transport end to end
// against a local SSH server.
func TestSSHTransportInProcessServer(t *testing.T) {
	server := startTestSSHServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	runnerDir := filepath.Join(server.root, "actions-runner")
	writeExecutable(t, filepath.Join(runnerDir, "bin", "Runner.Listener"),
		"#!/bin/sh\necho "+testRunnerVersion+"\n")
	writeTestFile(t, filepath.Join(runnerDir, ".runner"),
		"\ufeff"+`{"agentId":1,"agentName":"`+testRunnerName+`","poolId":1}`+"\n", 0o600)
	writeTestFile(t, filepath.Join(runnerDir, ".env"),
		"# managed by test\nEXISTING=keep\nDROP_ME=gone\nEMPTY=\n", 0o600)

	node := &model.Node{
		ID:        1,
		Name:      "gh-runner-99",
		Address:   "127.0.0.1",
		SSHPort:   server.port,
		SSHUser:   "tester",
		RunnerDir: runnerDir,
		Enabled:   true,
	}
	sshTransport := transport.NewSSH(config.SSHDefaults{
		User:                  "tester",
		Port:                  22,
		KeyPath:               server.clientKeyPath,
		InsecureIgnoreHostKey: true,
	}, discardLogger())

	t.Run("Probe", func(t *testing.T) {
		status, err := sshTransport.Probe(ctx, node)
		if err != nil {
			t.Fatalf("probe: %v", err)
		}
		if status.ServiceState != model.ServiceStateActive {
			t.Fatalf("service state = %q", status.ServiceState)
		}
		if status.RunnerStatus != model.RunnerStatusOnline {
			t.Fatalf("ssh probe should report online when no worker is running, got %q", status.RunnerStatus)
		}
		if status.RunnerName != testRunnerName {
			t.Fatalf("runner name = %q, want %q", status.RunnerName, testRunnerName)
		}
		if status.RunnerVersion != testRunnerVersion {
			t.Fatalf("runner version = %q, want %q", status.RunnerVersion, testRunnerVersion)
		}
		if status.ServiceName != testServiceUnit {
			t.Fatalf("auto-discovered service = %q, want %q", status.ServiceName, testServiceUnit)
		}
		if status.CheckedAt.IsZero() {
			t.Fatal("checked_at must be set")
		}
	})

	t.Run("ProbeBusyWhenWorkerRuns", func(t *testing.T) {
		marker := filepath.Join(server.root, "worker.marker")
		writeTestFile(t, marker, "", 0o600)
		defer func() { _ = os.Remove(marker) }()

		status, err := sshTransport.Probe(ctx, node)
		if err != nil {
			t.Fatalf("probe: %v", err)
		}
		if status.RunnerStatus != model.RunnerStatusBusy {
			t.Fatalf("runner status = %q, want busy", status.RunnerStatus)
		}
	})

	t.Run("WaitIdle", func(t *testing.T) {
		// Without a worker process the runner is already idle.
		if err := sshTransport.WaitIdle(ctx, node, 5*time.Second); err != nil {
			t.Fatalf("wait idle: %v", err)
		}
	})

	t.Run("WaitIdleStillBusy", func(t *testing.T) {
		marker := filepath.Join(server.root, "worker.marker")
		writeTestFile(t, marker, "", 0o600)
		defer func() { _ = os.Remove(marker) }()

		start := time.Now()
		err := sshTransport.WaitIdle(ctx, node, 1*time.Second)
		if !apperr.Is(err, apperr.CodeStillBusy) {
			t.Fatalf("expected still_busy, got %v", err)
		}
		if elapsed := time.Since(start); elapsed < 900*time.Millisecond {
			t.Fatalf("wait returned before the timeout: %v", elapsed)
		}
	})

	t.Run("AuthRejectsUnknownKey", func(t *testing.T) {
		wrongKeyPath, _ := writeClientKey(t, t.TempDir())
		wrongKeyTransport := transport.NewSSH(config.SSHDefaults{
			User:                  "tester",
			Port:                  22,
			KeyPath:               wrongKeyPath,
			InsecureIgnoreHostKey: true,
		}, discardLogger())
		_, err := wrongKeyTransport.Probe(ctx, node)
		if !apperr.Is(err, apperr.CodeSSHAuthFailed) {
			t.Fatalf("expected ssh_auth_failed, got %v", err)
		}
	})

	t.Run("ServiceAction", func(t *testing.T) {
		if err := sshTransport.ServiceAction(ctx, node, model.ActionRestart); err != nil {
			t.Fatalf("restart: %v", err)
		}
		recorded := readTestFile(t, server.actionsLog)
		if !strings.Contains(recorded, "restart") || !strings.Contains(recorded, testServiceUnit) {
			t.Fatalf("fake systemctl did not receive restart: %q", recorded)
		}
	})

	t.Run("ListEnv", func(t *testing.T) {
		keys, err := sshTransport.ListEnv(ctx, node)
		if err != nil {
			t.Fatalf("list env: %v", err)
		}
		got := make(map[string]bool, len(keys))
		for _, key := range keys {
			got[key.Key] = key.HasValue
		}
		if hasValue, ok := got["EXISTING"]; !ok || !hasValue {
			t.Fatalf("EXISTING missing or without value: %+v", keys)
		}
		if hasValue, ok := got["EMPTY"]; !ok || hasValue {
			t.Fatalf("EMPTY should exist without value: %+v", keys)
		}
		if _, ok := got["DROP_ME"]; !ok {
			t.Fatalf("DROP_ME missing before apply: %+v", keys)
		}
	})

	t.Run("ApplyEnv", func(t *testing.T) {
		set := map[string]string{"NEW_KEY": "secret-value", "EXISTING": "updated"}
		if err := sshTransport.ApplyEnv(ctx, node, set, []string{"DROP_ME"}); err != nil {
			t.Fatalf("apply env: %v", err)
		}
		envPath := filepath.Join(runnerDir, ".env")
		content := readTestFile(t, envPath)
		if !strings.Contains(content, "# managed by test") {
			t.Fatalf("comment lost after merge: %q", content)
		}
		if !strings.Contains(content, "NEW_KEY=secret-value") || !strings.Contains(content, "EXISTING=updated") {
			t.Fatalf("values not written: %q", content)
		}
		if strings.Contains(content, "DROP_ME") {
			t.Fatalf("unset key still present: %q", content)
		}
		info, err := os.Stat(envPath)
		if err != nil {
			t.Fatalf("stat .env: %v", err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf(".env mode = %o, want 600", info.Mode().Perm())
		}

		backups, err := filepath.Glob(filepath.Join(runnerDir, ".env.bak.*"))
		if err != nil {
			t.Fatalf("glob backup: %v", err)
		}
		if len(backups) != 1 {
			t.Fatalf("expected exactly one backup, got %d", len(backups))
		}
		backup := readTestFile(t, backups[0])
		if !strings.Contains(backup, "EXISTING=keep") || !strings.Contains(backup, "DROP_ME=gone") {
			t.Fatalf("backup does not hold the previous content: %q", backup)
		}
		temporaryFiles, err := filepath.Glob(filepath.Join(runnerDir, ".env.tmp-*"))
		if err != nil {
			t.Fatalf("glob temp: %v", err)
		}
		if len(temporaryFiles) != 0 {
			t.Fatalf("temporary files left behind: %v", temporaryFiles)
		}

		keys, err := sshTransport.ListEnv(ctx, node)
		if err != nil {
			t.Fatalf("list env after apply: %v", err)
		}
		got := make(map[string]bool, len(keys))
		for _, key := range keys {
			got[key.Key] = key.HasValue
		}
		if hasValue, ok := got["NEW_KEY"]; !ok || !hasValue {
			t.Fatalf("NEW_KEY not visible after apply: %+v", keys)
		}
		if _, ok := got["DROP_ME"]; ok {
			t.Fatalf("DROP_ME still visible after apply: %+v", keys)
		}
	})

	t.Run("Logs", func(t *testing.T) {
		lines, err := sshTransport.Logs(ctx, node, 200)
		if err != nil {
			t.Fatalf("logs: %v", err)
		}
		if len(lines) < 2 {
			t.Fatalf("expected journal lines, got %d", len(lines))
		}
		joined := strings.Join(lines, "\n")
		if !strings.Contains(joined, "Listening for Jobs") {
			t.Fatalf("unexpected logs: %q", joined)
		}
	})
}

// TestSSHTransportThroughJumpHost proves the jump path end to end: the client
// authenticates to the jump host with its key, opens a direct-tcpip channel to
// the target, then authenticates to the target with the password from the
// node's password_env and probes it.
func TestSSHTransportThroughJumpHost(t *testing.T) {
	const guestPassword = "guest-password"
	t.Setenv("RUNNER_SSH_PASSWORD", guestPassword)

	// Target guest accepts password authentication only.
	target := startTestSSHServerWithOptions(t, testSSHServerOptions{password: guestPassword})
	runnerDir := filepath.Join(target.root, "actions-runner")
	writeExecutable(t, filepath.Join(runnerDir, "bin", "Runner.Listener"),
		"#!/bin/sh\necho "+testRunnerVersion+"\n")
	writeTestFile(t, filepath.Join(runnerDir, ".runner"),
		`{"agentId":1,"agentName":"`+testRunnerName+`","poolId":1}`+"\n", 0o600)

	// Jump host accepts the generated key and forwards direct-tcpip channels.
	jump := startTestSSHServerWithOptions(t, testSSHServerOptions{keyAuth: true, forward: true})

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	sshTransport := transport.NewSSH(config.SSHDefaults{
		User:                  "jushen",
		Port:                  22,
		KeyPath:               target.clientKeyPath,
		InsecureIgnoreHostKey: true,
		Jump: &config.Jump{
			Address:               "127.0.0.1",
			Port:                  jump.port,
			User:                  "deploy",
			KeyPath:               jump.clientKeyPath,
			InsecureIgnoreHostKey: true,
		},
	}, discardLogger())

	node := &model.Node{
		ID:          1,
		Name:        "gh-runner-jump",
		Address:     "127.0.0.1",
		SSHPort:     target.port,
		SSHUser:     "jushen",
		RunnerDir:   runnerDir,
		Enabled:     true,
		PasswordEnv: "RUNNER_SSH_PASSWORD",
	}

	status, err := sshTransport.Probe(ctx, node)
	if err != nil {
		t.Fatalf("probe through jump host: %v", err)
	}
	if status.ServiceState != model.ServiceStateActive {
		t.Fatalf("service state = %q", status.ServiceState)
	}
	if status.RunnerStatus != model.RunnerStatusOnline {
		t.Fatalf("runner status = %q, want online", status.RunnerStatus)
	}
	if status.RunnerName != testRunnerName {
		t.Fatalf("runner name = %q, want %q", status.RunnerName, testRunnerName)
	}
	if status.RunnerVersion != testRunnerVersion {
		t.Fatalf("runner version = %q, want %q", status.RunnerVersion, testRunnerVersion)
	}
	if status.ServiceName != testServiceUnit {
		t.Fatalf("service name = %q, want %q", status.ServiceName, testServiceUnit)
	}

	// The jump host must have relayed the connection to the target address.
	forwarded := readTestFile(t, jump.forwardLog)
	targetAddress := net.JoinHostPort("127.0.0.1", strconv.Itoa(target.port))
	if !strings.Contains(forwarded, targetAddress) {
		t.Fatalf("jump host did not forward to %s, log: %q", targetAddress, forwarded)
	}

	// A wrong guest password must fail at the target, not at the jump host.
	t.Setenv("RUNNER_SSH_PASSWORD_WRONG", "not-the-password")
	wrongPasswordNode := *node
	wrongPasswordNode.PasswordEnv = "RUNNER_SSH_PASSWORD_WRONG"
	if _, err := sshTransport.Probe(ctx, &wrongPasswordNode); !apperr.Is(err, apperr.CodeSSHAuthFailed) {
		t.Fatalf("expected ssh_auth_failed for a wrong target password, got %v", err)
	}

	// Target host keys are verified against ssh_defaults.known_hosts even when
	// the connection is relayed by the jump host.
	knownHostsDir := t.TempDir()
	validKnownHosts := filepath.Join(knownHostsDir, "known_hosts")
	writeTestFile(t, validKnownHosts,
		knownhosts.Line([]string{targetAddress}, target.hostPublicKey)+"\n", 0o600)
	verifiedTransport := transport.NewSSH(config.SSHDefaults{
		User:                  "jushen",
		Port:                  22,
		KeyPath:               target.clientKeyPath,
		KnownHosts:            validKnownHosts,
		InsecureIgnoreHostKey: false,
		Jump: &config.Jump{
			Address:               "127.0.0.1",
			Port:                  jump.port,
			User:                  "deploy",
			KeyPath:               jump.clientKeyPath,
			InsecureIgnoreHostKey: true,
		},
	}, discardLogger())
	if _, err := verifiedTransport.Probe(ctx, node); err != nil {
		t.Fatalf("probe with a valid target known_hosts entry failed: %v", err)
	}

	wrongKnownHosts := filepath.Join(knownHostsDir, "wrong_known_hosts")
	writeTestFile(t, wrongKnownHosts,
		knownhosts.Line([]string{targetAddress}, jump.hostPublicKey)+"\n", 0o600)
	wrongHostKeyTransport := transport.NewSSH(config.SSHDefaults{
		User:                  "jushen",
		Port:                  22,
		KeyPath:               target.clientKeyPath,
		KnownHosts:            wrongKnownHosts,
		InsecureIgnoreHostKey: false,
		Jump: &config.Jump{
			Address:               "127.0.0.1",
			Port:                  jump.port,
			User:                  "deploy",
			KeyPath:               jump.clientKeyPath,
			InsecureIgnoreHostKey: true,
		},
	}, discardLogger())
	if _, err := wrongHostKeyTransport.Probe(ctx, node); !apperr.Is(err, apperr.CodeSSHUnreachable) {
		t.Fatalf("expected ssh_unreachable for a target host key mismatch, got %v", err)
	}
}

// TestSSHDockerConfigAgainstInProcessServer exercises Docker config read/write
// over the real SSH transport: drop-in files, CLI config merge that preserves
// auths, daemon.json validation, backups and the restart policy.
func TestSSHDockerConfigAgainstInProcessServer(t *testing.T) {
	server := startTestSSHServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	systemdDir := filepath.Join(server.root, "etc", "systemd", "system")
	daemonJSONPath := filepath.Join(server.root, "etc", "docker", "daemon.json")
	daemonProxyPath := filepath.Join(systemdDir, "docker.service.d", "http-proxy.conf")
	runnerProxyPath := filepath.Join(systemdDir, testServiceUnit+".service.d", "proxy.conf")
	cliPath := filepath.Join(server.root, ".docker", "config.json")

	const cliAuth = "c2VjcmV0LXRva2Vu"
	writeTestFile(t, cliPath,
		`{"auths":{"registry.example.com":{"auth":"`+cliAuth+`"}},"credsStore":"desktop"}`, 0o600)
	writeTestFile(t, daemonProxyPath,
		"[Service]\nEnvironment=\"HTTP_PROXY=http://old:7890\"\n", 0o644)
	writeTestFile(t, runnerProxyPath,
		"[Service]\nEnvironment=\"NO_PROXY=old\"\n", 0o644)
	writeTestFile(t, daemonJSONPath, `{"log-opts":{"max-size":"10m"}}`+"\n", 0o644)

	node := &model.Node{
		ID:          1,
		Name:        "gh-runner-docker",
		Address:     "127.0.0.1",
		SSHPort:     server.port,
		SSHUser:     "tester",
		RunnerDir:   filepath.Join(server.root, "actions-runner"),
		ServiceName: testServiceUnit,
		Enabled:     true,
	}
	sshTransport := transport.NewSSH(config.SSHDefaults{
		User:                  "tester",
		Port:                  22,
		KeyPath:               server.clientKeyPath,
		InsecureIgnoreHostKey: true,
	}, discardLogger())
	sshTransport.SetDockerPaths(transport.DockerPaths{
		SystemdDir:     systemdDir,
		DaemonJSONPath: daemonJSONPath,
		TempDir:        filepath.Join(server.root, "tmp"),
	})

	// 1. Read the existing configuration.
	initial, err := sshTransport.ReadDockerConfig(ctx, node)
	if err != nil {
		t.Fatalf("read docker config: %v", err)
	}
	if !initial.Docker.Active || initial.Docker.Version != "29.1.3" || initial.Docker.RunningContainers != 2 {
		t.Fatalf("docker info = %+v", initial.Docker)
	}
	if initial.DaemonProxy.HTTPProxy != "http://old:7890" || initial.DaemonProxy.Path != daemonProxyPath {
		t.Fatalf("daemon proxy = %+v", initial.DaemonProxy)
	}
	if initial.RunnerProxy.NoProxy != "old" || initial.RunnerProxy.Path != runnerProxyPath {
		t.Fatalf("runner proxy = %+v", initial.RunnerProxy)
	}
	if initial.CLIProxy.Path != cliPath || !initial.CLIProxy.Empty() {
		t.Fatalf("cli proxy = %+v", initial.CLIProxy)
	}
	if !initial.HasDaemonJSON || !strings.Contains(initial.DaemonJSON, "log-opts") {
		t.Fatalf("daemon json = %+v", initial)
	}
	encoded, err := json.Marshal(initial)
	if err != nil {
		t.Fatalf("marshal docker config: %v", err)
	}
	if strings.Contains(string(encoded), cliAuth) {
		t.Fatalf("auths leaked into the docker config response: %s", encoded)
	}

	// 2. Apply all layers with force restart.
	daemonProxy := model.DockerProxy{
		HTTPProxy:  "http://192.168.110.40:7890",
		HTTPSProxy: "http://192.168.110.40:7890",
		NoProxy:    "localhost,127.0.0.1",
	}
	cliProxy := model.DockerProxy{HTTPProxy: "http://192.168.110.40:7890", NoProxy: "localhost"}
	runnerProxy := model.DockerProxy{HTTPSProxy: "http://192.168.110.40:7890"}
	daemonJSON := `{"registry-mirrors":["https://mirror.example.com"]}`
	result, err := sshTransport.ApplyDockerConfig(ctx, node, model.DockerChange{
		DaemonProxy: &daemonProxy,
		CLIProxy:    &cliProxy,
		RunnerProxy: &runnerProxy,
		DaemonJSON:  &daemonJSON,
		RestartMode: model.DockerRestartForce,
	})
	if err != nil {
		t.Fatalf("apply docker config: %v", err)
	}
	if !result.Applied.DaemonProxy || !result.Applied.CLIProxy || !result.Applied.RunnerProxy || !result.Applied.DaemonJSON {
		t.Fatalf("applied flags = %+v", result.Applied)
	}
	if !result.Restarted.Docker || !result.Restarted.Runner || result.RestartRequired || result.RolledBack {
		t.Fatalf("restart flags = %+v", result)
	}

	daemonContent := readTestFile(t, daemonProxyPath)
	if !strings.Contains(daemonContent, `Environment="HTTP_PROXY=http://192.168.110.40:7890"`) {
		t.Fatalf("daemon proxy file = %q", daemonContent)
	}
	runnerContent := readTestFile(t, runnerProxyPath)
	if !strings.Contains(runnerContent, `Environment="HTTPS_PROXY=http://192.168.110.40:7890"`) {
		t.Fatalf("runner proxy file = %q", runnerContent)
	}
	cliContent := readTestFile(t, cliPath)
	if !strings.Contains(cliContent, cliAuth) || !strings.Contains(cliContent, "auths") {
		t.Fatalf("CLI auths were lost: %s", cliContent)
	}
	if !strings.Contains(cliContent, "httpProxy") {
		t.Fatalf("CLI proxies were not written: %s", cliContent)
	}
	if info, statErr := os.Stat(cliPath); statErr != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("CLI config mode = %v (err %v)", info.Mode().Perm(), statErr)
	}
	if content := readTestFile(t, daemonJSONPath); !strings.Contains(content, "mirror.example.com") {
		t.Fatalf("daemon.json = %q", content)
	}
	for _, target := range []string{daemonProxyPath, runnerProxyPath, cliPath, daemonJSONPath} {
		backups, globErr := filepath.Glob(target + ".bak.*")
		if globErr != nil {
			t.Fatalf("glob backups: %v", globErr)
		}
		if len(backups) != 1 {
			t.Fatalf("expected one backup for %s, got %d", target, len(backups))
		}
	}
	actions := readTestFile(t, server.actionsLog)
	if !strings.Contains(actions, "daemon-reload") || !strings.Contains(actions, "restart docker") {
		t.Fatalf("docker restart was not executed: %q", actions)
	}
	if !strings.Contains(actions, "restart "+testServiceUnit) {
		t.Fatalf("runner service restart was not executed: %q", actions)
	}

	readBack, err := sshTransport.ReadDockerConfig(ctx, node)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if readBack.CLIProxy.HTTPProxy != "http://192.168.110.40:7890" || readBack.CLIProxy.NoProxy != "localhost" {
		t.Fatalf("CLI proxy read-back = %+v", readBack.CLIProxy)
	}

	// 3. restart_mode=none only writes and reports restart_required.
	otherProxy := model.DockerProxy{HTTPProxy: "http://192.168.110.41:7890"}
	restartCountBefore := strings.Count(readTestFile(t, server.actionsLog), "restart docker")
	result, err = sshTransport.ApplyDockerConfig(ctx, node, model.DockerChange{
		DaemonProxy: &otherProxy,
		RestartMode: model.DockerRestartNone,
	})
	if err != nil {
		t.Fatalf("apply none: %v", err)
	}
	if !result.RestartRequired || result.Restarted.Docker || result.Restarted.Runner {
		t.Fatalf("none restart result = %+v", result)
	}
	restartCountAfter := strings.Count(readTestFile(t, server.actionsLog), "restart docker")
	if restartCountAfter != restartCountBefore {
		t.Fatalf("docker restarted despite restart_mode=none: %d -> %d", restartCountBefore, restartCountAfter)
	}

	// 4. Validation failure writes nothing.
	badJSON := `{"registry-mirrors":["INVALID_MARKER"]}`
	daemonBefore := readTestFile(t, daemonProxyPath)
	daemonJSONBefore := readTestFile(t, daemonJSONPath)
	_, err = sshTransport.ApplyDockerConfig(ctx, node, model.DockerChange{
		DaemonProxy: &daemonProxy,
		DaemonJSON:  &badJSON,
		RestartMode: model.DockerRestartNone,
	})
	if !apperr.Is(err, apperr.CodeDockerValidateFailed) {
		t.Fatalf("expected docker_validate_failed, got %v", err)
	}
	if readTestFile(t, daemonProxyPath) != daemonBefore {
		t.Fatal("daemon proxy was modified although validation failed")
	}
	if readTestFile(t, daemonJSONPath) != daemonJSONBefore {
		t.Fatal("daemon.json was modified although validation failed")
	}

	// 5. Clearing the CLI layer removes proxies but keeps auths.
	empty := model.DockerProxy{}
	result, err = sshTransport.ApplyDockerConfig(ctx, node, model.DockerChange{
		CLIProxy:    &empty,
		RestartMode: model.DockerRestartNone,
	})
	if err != nil {
		t.Fatalf("clear CLI proxy: %v", err)
	}
	if !result.Applied.CLIProxy || result.RestartRequired || result.Restarted.Docker || result.Restarted.Runner {
		t.Fatalf("clear result = %+v", result)
	}
	cliContent = readTestFile(t, cliPath)
	if strings.Contains(cliContent, "proxies") {
		t.Fatalf("proxies key should be removed: %s", cliContent)
	}
	if !strings.Contains(cliContent, cliAuth) {
		t.Fatalf("auths were lost while clearing CLI proxies: %s", cliContent)
	}
}
