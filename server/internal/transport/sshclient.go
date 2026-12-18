package transport

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/apperr"
)

// SSH timeouts mandated by the design document.
const (
	sshDialTimeout    = 10 * time.Second
	sshCommandTimeout = 20 * time.Second
)

// dialParams carries everything needed to open one SSH connection.
type dialParams struct {
	Address     string
	Port        int
	User        string
	KeyPath     string
	KnownHosts  string
	Insecure    bool
	PasswordEnv string
}

// remoteCommandError keeps the remote stderr available to callers without
// exposing it to API clients.
type remoteCommandError struct {
	command string
	stderr  string
	err     error
}

// Error implements the error interface.
func (e *remoteCommandError) Error() string {
	if e.stderr != "" {
		return fmt.Sprintf("remote command %q failed: %v: %s", e.command, e.err, e.stderr)
	}
	return fmt.Sprintf("remote command %q failed: %v", e.command, e.err)
}

// Unwrap exposes the exit error.
func (e *remoteCommandError) Unwrap() error { return e.err }

// commandExitStatus extracts the remote exit status from a command error.
func commandExitStatus(err error) (int, bool) {
	var re *remoteCommandError
	if !errors.As(err, &re) {
		return 0, false
	}
	var exitErr *ssh.ExitError
	if errors.As(re.err, &exitErr) {
		return exitErr.ExitStatus(), true
	}
	return 0, false
}

// stderrOf extracts remote stderr from a command error.
func stderrOf(err error) string {
	var re *remoteCommandError
	if errors.As(err, &re) {
		return re.stderr
	}
	return ""
}

// buildAuthMethods assembles the authentication chain: SSH agent -> private
// key file -> password from an environment variable. Agent and key file
// signers are combined into a single publickey method on purpose: the SSH
// client only tries one method per authentication type, so registering two
// separate publickey methods would silently drop the key-file fallback when an
// agent is present. The returned cleanup must be called after the handshake.
func buildAuthMethods(p dialParams, log *slog.Logger) ([]ssh.AuthMethod, func(), error) {
	methods := make([]ssh.AuthMethod, 0, 3)
	closers := make([]io.Closer, 0, 1)
	signers := make([]ssh.Signer, 0, 3)
	cleanup := func() {
		for _, closer := range closers {
			_ = closer.Close()
		}
	}

	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
		conn, err := net.DialTimeout("unix", sock, 2*time.Second)
		if err == nil {
			agentClient := agent.NewClient(conn)
			agentSigners, signerErr := agentClient.Signers()
			if signerErr == nil {
				closers = append(closers, conn)
				signers = append(signers, agentSigners...)
			} else {
				_ = conn.Close()
				log.Debug("ssh agent signers unavailable", "sock", sock, "error", signerErr)
			}
		} else {
			log.Debug("ssh agent unavailable", "sock", sock, "error", err)
		}
	}

	if keyPath := strings.TrimSpace(p.KeyPath); keyPath != "" {
		data, err := os.ReadFile(keyPath)
		if err == nil {
			signer, signerErr := ssh.ParsePrivateKey(data)
			if signerErr == nil {
				signers = append(signers, signer)
			} else {
				// Passphrase-protected keys are intentionally unsupported.
				log.Debug("ssh private key not usable", "path", keyPath, "error", signerErr)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			log.Debug("ssh private key unreadable", "path", keyPath, "error", err)
		}
	}

	if len(signers) > 0 {
		methods = append(methods, ssh.PublicKeysCallback(func() ([]ssh.Signer, error) {
			return signers, nil
		}))
	}
	if p.PasswordEnv != "" {
		if password := os.Getenv(p.PasswordEnv); password != "" {
			methods = append(methods, ssh.Password(password))
		}
	}

	if len(methods) == 0 {
		cleanup()
		return nil, func() {}, apperr.SSHAuthFailed(errors.New("no ssh authentication method available"))
	}
	return methods, cleanup, nil
}

// hostKeyCallback builds the host key verifier.
func hostKeyCallback(p dialParams) (ssh.HostKeyCallback, error) {
	if p.Insecure {
		return ssh.InsecureIgnoreHostKey(), nil
	}
	knownHostsPath := strings.TrimSpace(p.KnownHosts)
	if knownHostsPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("resolve home dir: %w", err)
		}
		knownHostsPath = filepath.Join(home, ".ssh", "known_hosts")
	}
	callback, err := knownhosts.New(knownHostsPath)
	if err != nil {
		return nil, fmt.Errorf("read known_hosts %q: %w", knownHostsPath, err)
	}
	return callback, nil
}

// classifyDialError maps low level dial/handshake failures to user-facing
// error codes while preserving the technical cause.
func classifyDialError(err error) error {
	if err == nil {
		return nil
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return apperr.Timeout(err)
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "unable to authenticate"),
		strings.Contains(msg, "no supported methods"),
		strings.Contains(msg, "permission denied"):
		return apperr.SSHAuthFailed(err)
	case strings.Contains(msg, "i/o timeout"), strings.Contains(msg, "deadline exceeded"):
		return apperr.Timeout(err)
	default:
		return apperr.SSHUnreachable(err)
	}
}

// sshConn owns the target SSH client and, when a jump host is configured, the
// jump connection it rides on. Closing the target also closes the jump.
type sshConn struct {
	*ssh.Client
	jump *ssh.Client
}

// Close closes the target connection and then the jump connection.
func (c *sshConn) Close() error {
	var firstErr error
	if c.Client != nil {
		firstErr = c.Client.Close()
	}
	if c.jump != nil {
		if err := c.jump.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// sessionOpener is the subset of *ssh.Client needed to run commands. Both
// *ssh.Client and *sshConn satisfy it.
type sessionOpener interface {
	NewSession() (*ssh.Session, error)
}

// sshPort normalizes a configured port.
func sshPort(p dialParams) int {
	if p.Port <= 0 {
		return 22
	}
	return p.Port
}

// dialSSH opens an SSH connection to the target, optionally through a jump
// host using a direct-tcpip channel. Both hops keep the same 10s connect
// timeout, context cancellation and error code classification.
func dialSSH(ctx context.Context, p dialParams, jump *dialParams, log *slog.Logger) (*sshConn, error) {
	if jump == nil {
		client, err := dialEndpoint(ctx, p, log)
		if err != nil {
			return nil, err
		}
		return &sshConn{Client: client}, nil
	}

	jumpClient, err := dialEndpoint(ctx, *jump, log)
	if err != nil {
		return nil, err
	}
	targetClient, err := dialThroughJump(ctx, jumpClient, p, log)
	if err != nil {
		_ = jumpClient.Close()
		return nil, err
	}
	return &sshConn{Client: targetClient, jump: jumpClient}, nil
}

// dialEndpoint connects TCP and completes the SSH handshake for one endpoint.
func dialEndpoint(ctx context.Context, p dialParams, log *slog.Logger) (*ssh.Client, error) {
	address := net.JoinHostPort(p.Address, strconv.Itoa(sshPort(p)))
	dialer := net.Dialer{Timeout: sshDialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		if ctx.Err() != nil {
			return nil, apperr.Timeout(ctx.Err())
		}
		return nil, classifyDialError(err)
	}
	client, err := handshake(ctx, conn, address, p, log)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return client, nil
}

// dialThroughJump opens a direct-tcpip channel from the jump host to the
// target and runs the target SSH handshake on it. Target host key verification
// still uses the target's known_hosts/insecure settings.
func dialThroughJump(ctx context.Context, jumpClient *ssh.Client, p dialParams, log *slog.Logger) (*ssh.Client, error) {
	address := net.JoinHostPort(p.Address, strconv.Itoa(sshPort(p)))
	// Keep the same 10s connect budget as a direct dial.
	dialCtx, cancel := context.WithTimeout(ctx, sshDialTimeout)
	defer cancel()
	conn, err := jumpClient.DialContext(dialCtx, "tcp", address)
	if err != nil {
		if ctx.Err() != nil {
			return nil, apperr.Timeout(ctx.Err())
		}
		if errors.Is(dialCtx.Err(), context.DeadlineExceeded) {
			return nil, apperr.Timeout(dialCtx.Err())
		}
		return nil, classifyDialError(fmt.Errorf("connect target %s through jump host: %w", address, err))
	}
	client, err := handshake(ctx, conn, address, p, log)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return client, nil
}

// handshake performs the SSH handshake over an established stream connection.
func handshake(ctx context.Context, conn net.Conn, address string, p dialParams, log *slog.Logger) (*ssh.Client, error) {
	methods, cleanup, err := buildAuthMethods(p, log)
	if err != nil {
		return nil, err
	}
	defer cleanup()

	hostKey, err := hostKeyCallback(p)
	if err != nil {
		return nil, apperr.SSHUnreachable(err)
	}
	cfg := &ssh.ClientConfig{
		User:            p.User,
		Auth:            methods,
		HostKeyCallback: hostKey,
		Timeout:         sshDialTimeout,
	}

	type handshakeResult struct {
		conn  ssh.Conn
		chans <-chan ssh.NewChannel
		reqs  <-chan *ssh.Request
		err   error
	}
	resultCh := make(chan handshakeResult, 1)
	go func() {
		c, chans, reqs, hsErr := ssh.NewClientConn(conn, address, cfg)
		resultCh <- handshakeResult{conn: c, chans: chans, reqs: reqs, err: hsErr}
	}()

	select {
	case <-ctx.Done():
		_ = conn.Close()
		return nil, apperr.Timeout(ctx.Err())
	case result := <-resultCh:
		if result.err != nil {
			return nil, classifyDialError(result.err)
		}
		return ssh.NewClient(result.conn, result.chans, result.reqs), nil
	}
}

// runCommand executes one command with the 20s command timeout. stdout and
// stderr are returned separately; timeouts are already typed as apperr.
func runCommand(ctx context.Context, client sessionOpener, command string) (string, string, error) {
	cmdCtx, cancel := context.WithTimeout(ctx, sshCommandTimeout)
	defer cancel()

	session, err := client.NewSession()
	if err != nil {
		return "", "", apperr.SSHUnreachable(fmt.Errorf("open ssh session: %w", err))
	}
	var stdout, stderr bytes.Buffer
	session.Stdout = &stdout
	session.Stderr = &stderr
	if err := session.Start(command); err != nil {
		_ = session.Close()
		return "", "", apperr.CommandFailed(fmt.Errorf("start remote command: %w", err))
	}

	done := make(chan error, 1)
	go func() { done <- session.Wait() }()
	select {
	case <-cmdCtx.Done():
		_ = session.Signal(ssh.SIGKILL)
		_ = session.Close()
		return stdout.String(), stderr.String(), apperr.Timeout(cmdCtx.Err())
	case waitErr := <-done:
		_ = session.Close()
		if waitErr != nil {
			return stdout.String(), stderr.String(), &remoteCommandError{
				command: command,
				stderr:  strings.TrimSpace(stderr.String()),
				err:     waitErr,
			}
		}
		return stdout.String(), stderr.String(), nil
	}
}

// mapCommandError converts a raw remote command failure into the canonical
// command error code unless it is already a typed application error.
func mapCommandError(action string, err error) error {
	if err == nil {
		return nil
	}
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae
	}
	return apperr.CommandFailed(fmt.Errorf("%s: %w", action, err))
}

// isPermissionError reports whether err is a remote permission failure.
func isPermissionError(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "permission denied")
}

// isMissingFileError reports whether err means the remote file does not exist.
func isMissingFileError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return errors.Is(err, os.ErrNotExist) ||
		strings.Contains(msg, "no such file") ||
		strings.Contains(msg, "does not exist")
}

// unitIsMissing reports whether remote stderr means the systemd unit is absent.
func unitIsMissing(stderr string) bool {
	msg := strings.ToLower(stderr)
	return strings.Contains(msg, "could not be found") ||
		strings.Contains(msg, "not found") ||
		strings.Contains(msg, "no such file")
}

// shellQuote single-quotes an argument for safe interpolation in a remote
// shell command. Callers must still prefer fixed command shapes.
func shellQuote(arg string) string {
	return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
}

// versionPattern extracts the semantic runner version from command output.
var versionPattern = regexp.MustCompile(`\d+\.\d+\.\d+`)
