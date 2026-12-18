// Package config loads the Runner Deck YAML configuration, applies built-in
// defaults and environment overrides.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Built-in defaults. The service must be runnable without any config file.
const (
	DefaultListen       = "127.0.0.1:8090"
	DefaultDBPath       = "./data/runnerdeck.db"
	DefaultTransport    = "mock"
	DefaultSSHUser      = "ubuntu"
	DefaultSSHPort      = 22
	DefaultKeyPath      = "~/.ssh/id_ed25519"
	DefaultVMNamePrefix = "gh-runner"

	// DefaultStatusRefreshInterval is the SSE background probe cadence.
	DefaultStatusRefreshInterval = "30s"
	// Status refresh bounds: 0 disables the monitor; otherwise 1s..1h.
	minStatusRefreshInterval = time.Second
	maxStatusRefreshInterval = time.Hour

	TransportMock = "mock"
	TransportSSH  = "ssh"
)

// Environment variables that override configuration values.
const (
	EnvConfig         = "RUNNERDECK_CONFIG"
	EnvListen         = "RUNNERDECK_LISTEN"
	EnvDB             = "RUNNERDECK_DB"
	EnvTransport      = "RUNNERDECK_TRANSPORT"
	EnvStatusInterval = "RUNNERDECK_STATUS_INTERVAL"
	EnvWebDist        = "WEB_DIST"
)

// SSHDefaults holds the shared SSH settings used when a node does not override
// them.
type SSHDefaults struct {
	User                  string `yaml:"user"`
	Port                  int    `yaml:"port"`
	KeyPath               string `yaml:"key_path"`
	PasswordEnv           string `yaml:"password_env"`
	KnownHosts            string `yaml:"known_hosts"`
	InsecureIgnoreHostKey bool   `yaml:"insecure_ignore_host_key"`
	// RunnerDir and UseSudo are defaults applied to new nodes that do not
	// specify their own values. UseSudo is a pointer so "omitted" can be
	// distinguished from an explicit false.
	RunnerDir string `yaml:"runner_dir"`
	UseSudo   *bool  `yaml:"use_sudo"`
	// Jump is the optional SSH jump host (for example the KVM hypervisor)
	// used to reach nodes on an internal NAT network.
	Jump *Jump `yaml:"jump"`
}

// Jump configures the optional SSH jump host. It reuses the normal
// authentication chain (agent -> key -> password) with its own settings.
type Jump struct {
	Address               string `yaml:"address"`
	Port                  int    `yaml:"port"`
	User                  string `yaml:"user"`
	KeyPath               string `yaml:"key_path"`
	PasswordEnv           string `yaml:"password_env"`
	KnownHosts            string `yaml:"known_hosts"`
	InsecureIgnoreHostKey bool   `yaml:"insecure_ignore_host_key"`
}

// Hypervisor configures the optional KVM host used by VM discovery.
type Hypervisor struct {
	Address        string `yaml:"address"`
	Port           int    `yaml:"port"`
	User           string `yaml:"user"`
	KeyPath        string `yaml:"key_path"`
	UseSudo        bool   `yaml:"use_sudo"`
	VMNamePrefix   string `yaml:"vm_name_prefix"`
	GuestUser      string `yaml:"guest_user"`
	GuestRunnerDir string `yaml:"guest_runner_dir"`
}

// GitHub configures the optional runner-status source.
type GitHub struct {
	Scope    string `yaml:"scope"`
	Owner    string `yaml:"owner"`
	Repo     string `yaml:"repo"`
	TokenEnv string `yaml:"token_env"`
}

// SeedNode describes a node imported when the database is empty and the
// transport is ssh.
type SeedNode struct {
	Name        string   `yaml:"name"`
	Address     string   `yaml:"address"`
	SSHPort     int      `yaml:"ssh_port"`
	SSHUser     string   `yaml:"ssh_user"`
	UseSudo     *bool    `yaml:"use_sudo"`
	RunnerDir   string   `yaml:"runner_dir"`
	ServiceName string   `yaml:"service_name"`
	Labels      []string `yaml:"labels"`
	Note        string   `yaml:"note"`
	Enabled     *bool    `yaml:"enabled"`
	PasswordEnv string   `yaml:"password_env"`
}

// Config is the effective configuration of the service.
type Config struct {
	Listen    string `yaml:"listen"`
	DBPath    string `yaml:"db_path"`
	Transport string `yaml:"transport"`
	// StatusRefreshInterval is the raw SSE background probe interval string,
	// for example "30s" or "0s" (disabled).
	StatusRefreshInterval string      `yaml:"status_refresh_interval"`
	SSHDefaults           SSHDefaults `yaml:"ssh_defaults"`
	Hypervisor            *Hypervisor `yaml:"hypervisor"`
	GitHub                *GitHub     `yaml:"github"`
	SeedNodes             []SeedNode  `yaml:"seed_nodes"`
	SourcePath            string      `yaml:"-"`
}

// Default returns the built-in configuration.
func Default() *Config {
	return &Config{
		Listen:                DefaultListen,
		DBPath:                DefaultDBPath,
		Transport:             DefaultTransport,
		StatusRefreshInterval: DefaultStatusRefreshInterval,
		SSHDefaults: SSHDefaults{
			User:      DefaultSSHUser,
			Port:      DefaultSSHPort,
			KeyPath:   DefaultKeyPath,
			RunnerDir: defaultRunnerDir(),
		},
	}
}

// DefaultPaths is the config lookup order used when no explicit path is given.
func DefaultPaths() []string {
	return []string{"config.yaml", "../config.yaml", "/etc/runnerdeck/config.yaml"}
}

// Load resolves, parses and normalizes the effective configuration.
//
// Resolution order: explicit path (flag) > RUNNERDECK_CONFIG > default paths.
// When no file exists the built-in defaults are used. Unknown YAML fields are
// ignored on purpose so newer/older configs keep loading.
func Load(explicitPath string) (*Config, error) {
	cfg := Default()

	path := strings.TrimSpace(explicitPath)
	if path == "" {
		path = strings.TrimSpace(os.Getenv(EnvConfig))
	}
	if path != "" {
		expanded := ExpandPath(path)
		data, err := os.ReadFile(expanded)
		if err != nil {
			// An explicitly requested config file must exist: silently falling
			// back to mock mode would hide deployment mistakes.
			return nil, fmt.Errorf("read config %q: %w", expanded, err)
		}
		if err := yaml.Unmarshal(data, cfg); err != nil {
			return nil, fmt.Errorf("parse config %q: %w", expanded, err)
		}
		cfg.SourcePath = expanded
	} else {
		for _, candidate := range DefaultPaths() {
			expanded := ExpandPath(candidate)
			data, err := os.ReadFile(expanded)
			if err != nil {
				continue
			}
			if err := yaml.Unmarshal(data, cfg); err != nil {
				return nil, fmt.Errorf("parse config %q: %w", expanded, err)
			}
			cfg.SourcePath = expanded
			break
		}
	}
	cfg.applyEnv()
	cfg.normalize()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// applyEnv applies RUNNERDECK_* overrides on top of file/default values.
func (c *Config) applyEnv() {
	if v := strings.TrimSpace(os.Getenv(EnvListen)); v != "" {
		c.Listen = v
	}
	if v := strings.TrimSpace(os.Getenv(EnvDB)); v != "" {
		c.DBPath = v
	}
	if v := strings.TrimSpace(os.Getenv(EnvTransport)); v != "" {
		c.Transport = v
	}
	if v := strings.TrimSpace(os.Getenv(EnvStatusInterval)); v != "" {
		c.StatusRefreshInterval = v
	}
}

// normalize fills missing values and expands home directories.
func (c *Config) normalize() {
	if strings.TrimSpace(c.Listen) == "" {
		c.Listen = DefaultListen
	}
	if strings.TrimSpace(c.DBPath) == "" {
		c.DBPath = DefaultDBPath
	}
	if strings.TrimSpace(c.Transport) == "" {
		c.Transport = DefaultTransport
	}
	c.Transport = strings.ToLower(strings.TrimSpace(c.Transport))
	if strings.TrimSpace(c.StatusRefreshInterval) == "" {
		c.StatusRefreshInterval = DefaultStatusRefreshInterval
	}
	c.StatusRefreshInterval = strings.TrimSpace(c.StatusRefreshInterval)

	if strings.TrimSpace(c.SSHDefaults.User) == "" {
		c.SSHDefaults.User = DefaultSSHUser
	}
	if c.SSHDefaults.Port <= 0 {
		c.SSHDefaults.Port = DefaultSSHPort
	}
	if strings.TrimSpace(c.SSHDefaults.KeyPath) == "" {
		c.SSHDefaults.KeyPath = DefaultKeyPath
	}
	if strings.TrimSpace(c.SSHDefaults.RunnerDir) == "" {
		c.SSHDefaults.RunnerDir = defaultRunnerDir()
	}

	c.DBPath = ExpandPath(c.DBPath)
	c.SSHDefaults.KeyPath = ExpandPath(c.SSHDefaults.KeyPath)
	c.SSHDefaults.KnownHosts = ExpandPath(c.SSHDefaults.KnownHosts)

	if c.SSHDefaults.Jump != nil {
		jump := c.SSHDefaults.Jump
		if jump.Port <= 0 {
			jump.Port = DefaultSSHPort
		}
		if strings.TrimSpace(jump.User) == "" {
			jump.User = c.SSHDefaults.User
		}
		if strings.TrimSpace(jump.KeyPath) == "" {
			jump.KeyPath = c.SSHDefaults.KeyPath
		}
		jump.KeyPath = ExpandPath(jump.KeyPath)
		jump.KnownHosts = ExpandPath(jump.KnownHosts)
		if strings.TrimSpace(jump.Address) == "" {
			// A section without an address is treated as "not configured".
			c.SSHDefaults.Jump = nil
		}
	}

	if c.Hypervisor != nil {
		h := c.Hypervisor
		if h.Port <= 0 {
			h.Port = DefaultSSHPort
		}
		if strings.TrimSpace(h.User) == "" {
			h.User = c.SSHDefaults.User
		}
		if strings.TrimSpace(h.KeyPath) == "" {
			h.KeyPath = c.SSHDefaults.KeyPath
		}
		h.KeyPath = ExpandPath(h.KeyPath)
		if strings.TrimSpace(h.VMNamePrefix) == "" {
			h.VMNamePrefix = DefaultVMNamePrefix
		}
		if strings.TrimSpace(h.GuestUser) == "" {
			h.GuestUser = c.SSHDefaults.User
		}
		if strings.TrimSpace(h.GuestRunnerDir) == "" {
			h.GuestRunnerDir = c.SSHDefaults.RunnerDir
		}
		if strings.TrimSpace(h.Address) == "" {
			// A section without an address is treated as "not configured".
			c.Hypervisor = nil
		}
	}

	if c.GitHub != nil {
		g := c.GitHub
		g.Scope = strings.ToLower(strings.TrimSpace(g.Scope))
		if g.Scope == "" {
			g.Scope = "repo"
		}
		if strings.TrimSpace(g.TokenEnv) == "" {
			g.TokenEnv = "GITHUB_TOKEN"
		}
		if strings.TrimSpace(g.Owner) == "" {
			c.GitHub = nil
		}
	}
}

func defaultRunnerDir() string { return "/opt/actions-runner" }

// Validate rejects unsupported transport values and invalid status refresh
// intervals early so misconfiguration fails at startup with a readable error.
func (c *Config) Validate() error {
	switch c.Transport {
	case TransportMock, TransportSSH:
	default:
		return fmt.Errorf("unsupported transport %q: want %q or %q", c.Transport, TransportMock, TransportSSH)
	}
	if _, err := parseStatusInterval(c.StatusRefreshInterval); err != nil {
		return err
	}
	return nil
}

// parseStatusInterval parses and bounds-checks the SSE refresh interval.
func parseStatusInterval(raw string) (time.Duration, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return 0, fmt.Errorf("status_refresh_interval 不能为空，例如 30s（0s 表示关闭）")
	}
	interval, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("status_refresh_interval %q 不是合法的时间间隔（例如 30s；0s 表示关闭）", value)
	}
	switch {
	case interval < 0:
		return 0, fmt.Errorf("status_refresh_interval %q 不能为负数（0s 表示关闭）", value)
	case interval == 0:
		return 0, nil
	case interval < minStatusRefreshInterval || interval > maxStatusRefreshInterval:
		return 0, fmt.Errorf("status_refresh_interval %q 超出范围，允许 0s（关闭）或 %s-%s",
			value, minStatusRefreshInterval, maxStatusRefreshInterval)
	}
	return interval, nil
}

// StatusInterval returns the parsed SSE background probe interval. 0 disables
// the monitor. The configuration is validated in Load, so this never fails
// for a Config created through it.
func (c *Config) StatusInterval() time.Duration {
	interval, err := parseStatusInterval(c.StatusRefreshInterval)
	if err != nil {
		return 0
	}
	return interval
}

// VMNamePrefix returns the discovery prefix, defaulting when unset.
func (c *Config) VMNamePrefix() string {
	if c.Hypervisor != nil && strings.TrimSpace(c.Hypervisor.VMNamePrefix) != "" {
		return c.Hypervisor.VMNamePrefix
	}
	return DefaultVMNamePrefix
}

// IsMock reports whether the in-memory transport is active.
func (c *Config) IsMock() bool { return c.Transport == TransportMock }

// ExpandPath expands a leading "~" using the current user's home directory.
func ExpandPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return path
		}
		if path == "~" {
			return home
		}
		return filepath.Join(home, path[2:])
	}
	return path
}
