package transport

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"regexp"
	"strings"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/config"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

// virshBase is the libvirt connection used for every discovery command.
const virshBase = "virsh -c qemu:///system"

// vmNamePattern restricts VM names before they are interpolated into commands.
var vmNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// Hypervisor discovers Runner VMs through the optional KVM host.
type Hypervisor struct {
	cfg      config.Hypervisor
	defaults config.SSHDefaults
	logger   *slog.Logger
}

// NewHypervisor creates the SSH based discovery source.
func NewHypervisor(cfg config.Hypervisor, defaults config.SSHDefaults, logger *slog.Logger) *Hypervisor {
	if logger == nil {
		logger = slog.Default()
	}
	if strings.TrimSpace(cfg.KeyPath) == "" {
		cfg.KeyPath = defaults.KeyPath
	}
	return &Hypervisor{cfg: cfg, defaults: defaults, logger: logger}
}

// dial opens a connection to the hypervisor host.
func (h *Hypervisor) dial(ctx context.Context) (*sshConn, error) {
	port := h.cfg.Port
	if port <= 0 {
		port = h.defaults.Port
	}
	if port <= 0 {
		port = 22
	}
	return dialSSH(ctx, dialParams{
		Address:     h.cfg.Address,
		Port:        port,
		User:        h.cfg.User,
		KeyPath:     h.cfg.KeyPath,
		KnownHosts:  h.defaults.KnownHosts,
		Insecure:    h.defaults.InsecureIgnoreHostKey,
		PasswordEnv: h.defaults.PasswordEnv,
	}, nil, h.logger)
}

// virshCommand builds one virsh invocation, adding sudo when configured.
func (h *Hypervisor) virshCommand(args string) string {
	prefix := ""
	if h.cfg.UseSudo {
		prefix = "sudo -n "
	}
	return prefix + virshBase + " " + args
}

// Discover implements Discovery.
func (h *Hypervisor) Discover(ctx context.Context) ([]model.DiscoverCandidate, error) {
	client, err := h.dial(ctx)
	if err != nil {
		return nil, err
	}
	defer client.Close()

	stdout, stderr, err := runCommand(ctx, client, h.virshCommand("list --all --name"))
	if err != nil {
		return nil, mapCommandError("list virsh domains: "+stderr, err)
	}
	prefix := h.cfg.VMNamePrefix
	if prefix == "" {
		prefix = config.DefaultVMNamePrefix
	}

	candidates := make([]model.DiscoverCandidate, 0)
	for _, line := range strings.Split(stdout, "\n") {
		name := strings.TrimSpace(line)
		if name == "" || !strings.HasPrefix(name, prefix) {
			continue
		}
		if !vmNamePattern.MatchString(name) {
			h.logger.Warn("skip vm with unsupported name", "name", name)
			continue
		}
		candidate := model.DiscoverCandidate{Name: name}
		candidate.VMState = h.domainState(ctx, client, name)
		candidate.Address = h.domainAddress(ctx, client, name)
		candidates = append(candidates, candidate)
	}
	return candidates, nil
}

// domainState returns the raw output of "virsh domstate".
func (h *Hypervisor) domainState(ctx context.Context, client *sshConn, name string) string {
	stdout, stderr, err := runCommand(ctx, client, h.virshCommand("domstate "+shellQuote(name)))
	if err != nil {
		h.logger.Warn("virsh domstate failed", "vm", name, "stderr", stderr, "error", err)
		return string(model.ServiceStateUnknown)
	}
	state := strings.TrimSpace(stdout)
	if state == "" {
		state = "unknown"
	}
	return firstLine(state)
}

// domainAddress resolves the VM IPv4 from DHCP leases, then from ARP.
func (h *Hypervisor) domainAddress(ctx context.Context, client *sshConn, name string) string {
	for _, source := range []string{"lease", "arp"} {
		args := fmt.Sprintf("domifaddr %s --source %s", shellQuote(name), source)
		stdout, _, err := runCommand(ctx, client, h.virshCommand(args))
		if err != nil {
			continue
		}
		if address := parseDomIfAddr(stdout); address != "" {
			return address
		}
	}
	return ""
}

// firstLine returns the first non-empty line of s.
func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// parseDomIfAddr extracts the first IPv4 address from virsh domifaddr output.
func parseDomIfAddr(output string) string {
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		for i, field := range fields {
			if field != "ipv4" || i+1 >= len(fields) {
				continue
			}
			address := strings.SplitN(fields[i+1], "/", 2)[0]
			if ip := net.ParseIP(address); ip != nil && strings.Contains(address, ".") {
				return address
			}
		}
	}
	return ""
}

// Interface assertion: Hypervisor implements Discovery.
var _ Discovery = (*Hypervisor)(nil)
