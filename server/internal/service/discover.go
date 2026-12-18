package service

import (
	"context"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/apperr"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

// Discover implements POST /discover. Candidates are not imported
// automatically; already_managed is derived from the current node inventory.
func (s *Service) Discover(ctx context.Context) (model.DiscoverResponse, error) {
	if s.discovery == nil {
		return model.DiscoverResponse{}, apperr.HypervisorNotConfigured()
	}
	candidates, err := s.discovery.Discover(ctx)
	if err != nil {
		return model.DiscoverResponse{}, err
	}
	if candidates == nil {
		candidates = []model.DiscoverCandidate{}
	}
	nodes, err := s.store.ListAllNodes()
	if err != nil {
		return model.DiscoverResponse{}, err
	}
	managedNames := make(map[string]struct{}, len(nodes))
	managedAddresses := make(map[string]struct{}, len(nodes))
	for _, node := range nodes {
		managedNames[node.Name] = struct{}{}
		if node.Address != "" {
			managedAddresses[node.Address] = struct{}{}
		}
	}
	for i := range candidates {
		managed := false
		if _, ok := managedNames[candidates[i].Name]; ok {
			managed = true
		}
		if candidates[i].Address != "" {
			if _, ok := managedAddresses[candidates[i].Address]; ok {
				managed = true
			}
		}
		// Always recompute: the transport must never assume inventory state.
		candidates[i].AlreadyManaged = managed
	}
	return model.DiscoverResponse{Candidates: candidates, ErrorCode: ""}, nil
}
