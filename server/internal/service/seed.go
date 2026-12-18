package service

import (
	"fmt"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

// mockSeedStatus is the documented status combination of the demo nodes.
type mockSeedStatus struct {
	serviceState string
	runnerStatus string
}

// seedMockNodes creates gh-runner-01..05 with the documented status mix and
// addresses 192.168.110.21..25.
func (s *Service) seedMockNodes() (int, error) {
	defaults := s.nodeDefaults()
	statuses := []mockSeedStatus{
		{model.ServiceStateActive, model.RunnerStatusOnline},
		{model.ServiceStateActive, model.RunnerStatusBusy},
		{model.ServiceStateActive, model.RunnerStatusOnline},
		{model.ServiceStateFailed, model.RunnerStatusOffline},
		{model.ServiceStateInactive, model.RunnerStatusOffline},
	}
	checkedAt := now()
	created := 0
	for i, state := range statuses {
		name := fmt.Sprintf("gh-runner-%02d", i+1)
		node := &model.Node{
			Name:                name,
			Address:             fmt.Sprintf("192.168.110.%d", 21+i),
			SSHPort:             defaults.port,
			SSHUser:             defaults.user,
			UseSudo:             true,
			RunnerDir:           defaults.runnerDir,
			ServiceName:         fmt.Sprintf("actions.runner.LinuxSuRen-self-hosted-runners.%s", name),
			Labels:              []string{"self-hosted", "linux", "x64"},
			Enabled:             true,
			StatusServiceState:  state.serviceState,
			StatusRunnerStatus:  state.runnerStatus,
			StatusRunnerName:    name,
			StatusRunnerVersion: "2.319.1",
			StatusCheckedAt:     &checkedAt,
		}
		if err := s.store.CreateNode(node); err != nil {
			return created, err
		}
		created++
	}
	s.logger.Info("seeded mock nodes", "count", created)
	return created, nil
}

// importSeedNodes imports config seed_nodes when the ssh transport is active.
func (s *Service) importSeedNodes() (int, error) {
	created := 0
	for _, seed := range s.cfg.SeedNodes {
		request := model.CreateNodeRequest{
			Name:        seed.Name,
			Address:     seed.Address,
			SSHPort:     intPointer(seed.SSHPort),
			SSHUser:     seed.SSHUser,
			UseSudo:     seed.UseSudo,
			RunnerDir:   seed.RunnerDir,
			ServiceName: seed.ServiceName,
			Labels:      seed.Labels,
			Note:        seed.Note,
			Enabled:     seed.Enabled,
			PasswordEnv: seed.PasswordEnv,
		}
		if _, err := s.CreateNode(request); err != nil {
			s.logger.Warn("skip invalid seed node", "name", seed.Name, "error", err)
			continue
		}
		created++
	}
	if created > 0 {
		s.logger.Info("imported seed nodes", "count", created)
	}
	return created, nil
}

// intPointer returns a pointer to v, or nil when v is zero.
func intPointer(v int) *int {
	if v == 0 {
		return nil
	}
	return &v
}
