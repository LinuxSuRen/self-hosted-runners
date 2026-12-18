package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// clearEnv removes every Runner Deck override from the test environment.
func clearEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{EnvConfig, EnvListen, EnvDB, EnvTransport, EnvStatusInterval, "WEB_DIST"} {
		t.Setenv(key, "")
	}
}

func TestLoadDefaults(t *testing.T) {
	clearEnv(t)
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Listen != DefaultListen || cfg.DBPath != DefaultDBPath || cfg.Transport != DefaultTransport {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.SSHDefaults.User != DefaultSSHUser || cfg.SSHDefaults.Port != DefaultSSHPort {
		t.Fatalf("unexpected ssh defaults: %+v", cfg.SSHDefaults)
	}
	if cfg.SSHDefaults.RunnerDir != "/opt/actions-runner" {
		t.Fatalf("runner_dir default = %q", cfg.SSHDefaults.RunnerDir)
	}
	if cfg.SSHDefaults.UseSudo != nil {
		t.Fatalf("use_sudo should stay nil when not configured: %v", *cfg.SSHDefaults.UseSudo)
	}
	if cfg.SSHDefaults.Jump != nil {
		t.Fatalf("jump should stay nil when not configured: %+v", cfg.SSHDefaults.Jump)
	}
	home, _ := os.UserHomeDir()
	wantKey := filepath.Join(home, ".ssh", "id_ed25519")
	if cfg.SSHDefaults.KeyPath != wantKey {
		t.Fatalf("key path = %q, want %q", cfg.SSHDefaults.KeyPath, wantKey)
	}
	if cfg.Hypervisor != nil || cfg.GitHub != nil || len(cfg.SeedNodes) != 0 {
		t.Fatalf("optional sections should be nil by default: %+v", cfg)
	}
	if cfg.SourcePath != "" {
		t.Fatalf("expected built-in defaults, got source %q", cfg.SourcePath)
	}
	if cfg.StatusRefreshInterval != "30s" || cfg.StatusInterval() != 30*time.Second {
		t.Fatalf("status refresh interval = %q (%v)", cfg.StatusRefreshInterval, cfg.StatusInterval())
	}
}

func TestLoadEnvOverrides(t *testing.T) {
	clearEnv(t)
	t.Setenv(EnvListen, "0.0.0.0:9000")
	t.Setenv(EnvDB, "/tmp/runnerdeck-test.db")
	t.Setenv(EnvTransport, "SSH")
	t.Setenv(EnvStatusInterval, "5s")
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Listen != "0.0.0.0:9000" {
		t.Fatalf("listen = %q", cfg.Listen)
	}
	if cfg.DBPath != "/tmp/runnerdeck-test.db" {
		t.Fatalf("db = %q", cfg.DBPath)
	}
	if cfg.Transport != TransportSSH {
		t.Fatalf("transport = %q", cfg.Transport)
	}
	if cfg.StatusRefreshInterval != "5s" || cfg.StatusInterval() != 5*time.Second {
		t.Fatalf("status refresh interval = %q", cfg.StatusRefreshInterval)
	}
}

func TestLoadFileAndUnknownFields(t *testing.T) {
	clearEnv(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `
listen: "127.0.0.1:9999"
db_path: "./data/custom.db"
transport: "ssh"
status_refresh_interval: "2m"
unknown_future_field: true
ssh_defaults:
  user: "rick"
  port: 2222
  key_path: "~/keys/id_ed25519"
  password_env: "SSH_PASSWORD"
  insecure_ignore_host_key: true
  runner_dir: "/srv/actions-runner"
  use_sudo: true
  jump:
    address: "192.168.110.11"
    user: "deploy"
    key_path: "~/keys/jump_ed25519"
    password_env: "JUMP_PASSWORD"
    known_hosts: "~/keys/jump_known_hosts"
    insecure_ignore_host_key: false
hypervisor:
  address: "192.168.110.11"
  use_sudo: true
github:
  scope: "org"
  owner: "LinuxSuRen"
  token_env: "MY_TOKEN"
seed_nodes:
  - name: "gh-runner-01"
    address: "192.168.110.21"
    ssh_port: 2222
    ssh_user: "ubuntu"
    use_sudo: true
    runner_dir: "/opt/actions-runner"
    labels: ["self-hosted", "linux"]
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.SourcePath != path {
		t.Fatalf("source = %q, want %q", cfg.SourcePath, path)
	}
	if cfg.Listen != "127.0.0.1:9999" || cfg.DBPath != "./data/custom.db" || cfg.Transport != TransportSSH {
		t.Fatalf("unexpected config: %+v", cfg)
	}
	if cfg.StatusRefreshInterval != "2m" || cfg.StatusInterval() != 2*time.Minute {
		t.Fatalf("status refresh interval = %q", cfg.StatusRefreshInterval)
	}
	home, _ := os.UserHomeDir()
	if cfg.SSHDefaults.KeyPath != filepath.Join(home, "keys", "id_ed25519") {
		t.Fatalf("key path not expanded: %q", cfg.SSHDefaults.KeyPath)
	}
	if cfg.SSHDefaults.User != "rick" || cfg.SSHDefaults.Port != 2222 || !cfg.SSHDefaults.InsecureIgnoreHostKey {
		t.Fatalf("unexpected ssh defaults: %+v", cfg.SSHDefaults)
	}
	if cfg.SSHDefaults.RunnerDir != "/srv/actions-runner" {
		t.Fatalf("runner_dir = %q", cfg.SSHDefaults.RunnerDir)
	}
	if cfg.SSHDefaults.UseSudo == nil || !*cfg.SSHDefaults.UseSudo {
		t.Fatalf("use_sudo should be an explicit true pointer: %+v", cfg.SSHDefaults.UseSudo)
	}
	if cfg.SSHDefaults.Jump == nil {
		t.Fatal("jump section expected")
	}
	if cfg.SSHDefaults.Jump.Address != "192.168.110.11" || cfg.SSHDefaults.Jump.User != "deploy" {
		t.Fatalf("unexpected jump config: %+v", cfg.SSHDefaults.Jump)
	}
	if cfg.SSHDefaults.Jump.Port != DefaultSSHPort {
		t.Fatalf("jump port default = %d", cfg.SSHDefaults.Jump.Port)
	}
	if cfg.SSHDefaults.Jump.KeyPath != filepath.Join(home, "keys", "jump_ed25519") {
		t.Fatalf("jump key path not expanded: %q", cfg.SSHDefaults.Jump.KeyPath)
	}
	if cfg.SSHDefaults.Jump.KnownHosts != filepath.Join(home, "keys", "jump_known_hosts") {
		t.Fatalf("jump known_hosts not expanded: %q", cfg.SSHDefaults.Jump.KnownHosts)
	}
	if cfg.SSHDefaults.Jump.PasswordEnv != "JUMP_PASSWORD" {
		t.Fatalf("jump password env = %q", cfg.SSHDefaults.Jump.PasswordEnv)
	}
	if cfg.Hypervisor == nil {
		t.Fatal("hypervisor section expected")
	}
	if cfg.Hypervisor.Port != DefaultSSHPort {
		t.Fatalf("hypervisor port = %d", cfg.Hypervisor.Port)
	}
	if cfg.Hypervisor.User != "rick" || cfg.Hypervisor.KeyPath != cfg.SSHDefaults.KeyPath {
		t.Fatalf("hypervisor defaults not derived: %+v", cfg.Hypervisor)
	}
	if cfg.Hypervisor.VMNamePrefix != DefaultVMNamePrefix || cfg.Hypervisor.GuestRunnerDir != "/srv/actions-runner" {
		t.Fatalf("unexpected hypervisor defaults: %+v", cfg.Hypervisor)
	}
	if cfg.GitHub == nil || cfg.GitHub.Scope != "org" || cfg.GitHub.TokenEnv != "MY_TOKEN" {
		t.Fatalf("unexpected github config: %+v", cfg.GitHub)
	}
	if len(cfg.SeedNodes) != 1 || cfg.SeedNodes[0].Name != "gh-runner-01" || cfg.SeedNodes[0].SSHPort != 2222 {
		t.Fatalf("unexpected seed nodes: %+v", cfg.SeedNodes)
	}
	if cfg.SeedNodes[0].Enabled != nil {
		t.Fatal("seed enabled should stay nil so the service applies its default")
	}
	if cfg.SeedNodes[0].UseSudo == nil || !*cfg.SeedNodes[0].UseSudo {
		t.Fatalf("seed use_sudo should parse as an explicit pointer: %+v", cfg.SeedNodes[0].UseSudo)
	}
}

func TestJumpWithoutAddressIsDisabled(t *testing.T) {
	clearEnv(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	content := `
ssh_defaults:
  jump:
    user: "deploy"
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.SSHDefaults.Jump != nil {
		t.Fatalf("jump without address should be treated as unconfigured: %+v", cfg.SSHDefaults.Jump)
	}
}

func TestLoadMissingExplicitPath(t *testing.T) {
	clearEnv(t)
	if _, err := Load(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Fatal("expected an error for an explicitly configured missing file")
	}
}

func TestLoadRejectsUnknownTransport(t *testing.T) {
	clearEnv(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("transport: telnet\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("expected unsupported transport to fail")
	}
}

func TestLoadSearchOrder(t *testing.T) {
	clearEnv(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("listen: \"127.0.0.1:7777\"\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	t.Chdir(dir)
	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Listen != "127.0.0.1:7777" {
		t.Fatalf("expected ./config.yaml to be picked up, got listen %q", cfg.Listen)
	}
}

func TestExpandPath(t *testing.T) {
	home, _ := os.UserHomeDir()
	if got := ExpandPath("~/x"); got != filepath.Join(home, "x") {
		t.Fatalf("ExpandPath = %q", got)
	}
	if got := ExpandPath("relative/path"); got != "relative/path" {
		t.Fatalf("ExpandPath = %q", got)
	}
	if got := ExpandPath(""); got != "" {
		t.Fatalf("ExpandPath empty = %q", got)
	}
}

func TestStatusRefreshIntervalValidation(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		want    time.Duration
		wantErr bool
	}{
		{name: "default", raw: "", want: 30 * time.Second},
		{name: "disabled", raw: "0s", want: 0},
		{name: "seconds", raw: "5s", want: 5 * time.Second},
		{name: "minutes", raw: "2m", want: 2 * time.Minute},
		{name: "max", raw: "1h", want: time.Hour},
		{name: "invalid", raw: "abc", wantErr: true},
		{name: "negative", raw: "-1s", wantErr: true},
		{name: "too small", raw: "500ms", wantErr: true},
		{name: "too large", raw: "2h", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearEnv(t)
			dir := t.TempDir()
			path := filepath.Join(dir, "config.yaml")
			content := "transport: mock\n"
			if tc.raw != "" {
				content += "status_refresh_interval: \"" + tc.raw + "\"\n"
			}
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatalf("write config: %v", err)
			}
			cfg, err := Load(path)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected an error for %q", tc.raw)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if got := cfg.StatusInterval(); got != tc.want {
				t.Fatalf("interval = %v, want %v", got, tc.want)
			}
			if tc.raw != "" && cfg.StatusRefreshInterval != tc.raw {
				t.Fatalf("raw interval = %q, want %q", cfg.StatusRefreshInterval, tc.raw)
			}
		})
	}
}
