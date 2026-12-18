package service

import (
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

// Snapshot returns every node (id order) plus the current summary counters.
// It is used as the first SSE event so a fresh client can render immediately.
func (s *Service) Snapshot() (model.Snapshot, error) {
	nodes, err := s.store.ListAllNodes()
	if err != nil {
		return model.Snapshot{}, err
	}
	views := make([]model.NodeView, 0, len(nodes))
	for i := range nodes {
		views = append(views, nodes[i].View())
	}
	summary, err := s.store.NodeSummary()
	if err != nil {
		return model.Snapshot{}, err
	}
	return model.Snapshot{Nodes: views, Summary: summary}, nil
}

// publishNode broadcasts one changed node. Payload shape matches the API:
// {"node": Node}.
func (s *Service) publishNode(node *model.Node) {
	if s.hub == nil || node == nil {
		return
	}
	s.hub.Publish("node", map[string]any{"node": node.View()})
}

// publishNodes broadcasts several changed nodes, preserving order.
func (s *Service) publishNodes(nodes []*model.Node) {
	for _, node := range nodes {
		s.publishNode(node)
	}
}

// publishSummary broadcasts the current summary counters.
func (s *Service) publishSummary() {
	if s.hub == nil {
		return
	}
	summary, err := s.store.NodeSummary()
	if err != nil {
		s.logger.Warn("load summary for realtime event failed", "error", err)
		return
	}
	s.hub.Publish("summary", map[string]any{"summary": summary})
}

// publishSnapshot broadcasts the full node list plus summary. It is used after
// deletions, where a single node event cannot express the new state.
func (s *Service) publishSnapshot() {
	if s.hub == nil {
		return
	}
	snapshot, err := s.Snapshot()
	if err != nil {
		s.logger.Warn("load snapshot for realtime event failed", "error", err)
		return
	}
	s.hub.Publish("snapshot", snapshot)
}
