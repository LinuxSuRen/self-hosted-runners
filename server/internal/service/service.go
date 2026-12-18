// Package service orchestrates probes, batch actions, environment injection,
// auditing and the optional GitHub enrichment.
package service

import (
	"context"
	"log/slog"
	"time"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/config"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/github"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/realtime"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/store"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/transport"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/version"
)

// BatchConcurrency is the maximum number of concurrent remote operations.
const BatchConcurrency = 8

// probeTimeout bounds one node probe (dial + a few commands).
const probeTimeout = 45 * time.Second

// actionTimeout bounds one service action including its re-probe.
const actionTimeout = 90 * time.Second

// Deps wires the service with its collaborators.
type Deps struct {
	Store     *store.Store
	Transport transport.Transport
	GitHub    *github.Client
	Discovery transport.Discovery
	Config    *config.Config
	Logger    *slog.Logger
	// Hub receives realtime events; nil disables event publishing.
	Hub *realtime.Hub
}

// Service is the business layer shared by the HTTP handlers.
type Service struct {
	store     *store.Store
	transport transport.Transport
	github    *github.Client
	discovery transport.Discovery
	cfg       *config.Config
	logger    *slog.Logger
	hub       *realtime.Hub
}

// New creates the service.
func New(deps Deps) *Service {
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		store:     deps.Store,
		transport: deps.Transport,
		github:    deps.GitHub,
		discovery: deps.Discovery,
		cfg:       deps.Config,
		logger:    logger,
		hub:       deps.Hub,
	}
}

// ConfigView implements GET /config without exposing secrets.
func (s *Service) ConfigView() model.ConfigResponse {
	return model.ConfigResponse{
		Transport:             s.cfg.Transport,
		GitHubConfigured:      s.github != nil && s.github.Configured(),
		HypervisorConfigured:  s.discovery != nil,
		VMNamePrefix:          s.cfg.VMNamePrefix(),
		APIVersion:            "v1",
		StatusRefreshInterval: s.cfg.StatusRefreshInterval,
	}
}

// VersionView implements GET /version.
func (s *Service) VersionView() model.VersionResponse {
	return model.VersionResponse{
		Version: version.Version,
		Commit:  version.Commit,
		Date:    version.Date,
	}
}

// Summary implements GET /summary using the cached node status only.
func (s *Service) Summary() (model.Summary, error) {
	return s.store.NodeSummary()
}

// Bootstrap seeds the database when it is empty. Mock mode prefills the five
// documented demo nodes; ssh mode imports config seed_nodes.
func (s *Service) Bootstrap(ctx context.Context) (int, error) {
	count, err := s.store.CountNodes()
	if err != nil {
		return 0, err
	}
	if count > 0 {
		return 0, nil
	}
	if s.cfg.IsMock() {
		return s.seedMockNodes()
	}
	return s.importSeedNodes()
}

// now returns the current UTC time truncated to seconds.
func now() time.Time {
	return time.Now().UTC().Truncate(time.Second)
}

// logAudit writes one audit record; audit failures are logged but never fail
// the already executed operation.
func (s *Service) logAudit(action string, targets []string, status, detail string) {
	record := &model.Operation{
		Action:  action,
		Targets: targets,
		Status:  status,
		Detail:  detail,
	}
	if err := s.store.CreateOperation(record); err != nil {
		s.logger.Error("write audit record failed", "action", action, "error", err)
	}
}
