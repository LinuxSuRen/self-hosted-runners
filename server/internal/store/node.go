package store

import (
	"fmt"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/apperr"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

// CreateNode inserts a node. A duplicate name is reported as a conflict.
func (s *Store) CreateNode(n *model.Node) error {
	if err := s.db.Create(n).Error; err != nil {
		if isUniqueViolation(err) {
			return apperr.Conflict()
		}
		return apperr.Internal(fmt.Errorf("create node: %w", err))
	}
	return nil
}

// GetNode loads a node by id.
func (s *Store) GetNode(id uint) (*model.Node, error) {
	var n model.Node
	if err := s.db.First(&n, id).Error; err != nil {
		return nil, notFound(err)
	}
	return &n, nil
}

// GetNodeByName loads a node by its unique name.
func (s *Store) GetNodeByName(name string) (*model.Node, error) {
	var n model.Node
	if err := s.db.Where("name = ?", name).First(&n).Error; err != nil {
		return nil, notFound(err)
	}
	return &n, nil
}

// ListNode returns one page of nodes ordered by id ascending.
func (s *Store) ListNode(page, pageSize int) ([]model.Node, int64, error) {
	var total int64
	if err := s.db.Model(&model.Node{}).Count(&total).Error; err != nil {
		return nil, 0, apperr.Internal(fmt.Errorf("count nodes: %w", err))
	}
	var nodes []model.Node
	err := s.db.Order("id asc").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&nodes).Error
	if err != nil {
		return nil, 0, apperr.Internal(fmt.Errorf("list nodes: %w", err))
	}
	return nodes, total, nil
}

// ListAllNodes returns every node ordered by id ascending.
func (s *Store) ListAllNodes() ([]model.Node, error) {
	var nodes []model.Node
	if err := s.db.Order("id asc").Find(&nodes).Error; err != nil {
		return nil, apperr.Internal(fmt.Errorf("list all nodes: %w", err))
	}
	return nodes, nil
}

// ListEnabledNodes returns enabled nodes ordered by id ascending.
func (s *Store) ListEnabledNodes() ([]model.Node, error) {
	var nodes []model.Node
	if err := s.db.Where("enabled = ?", true).Order("id asc").Find(&nodes).Error; err != nil {
		return nil, apperr.Internal(fmt.Errorf("list enabled nodes: %w", err))
	}
	return nodes, nil
}

// GetNodesByIDs loads the given nodes. Missing ids are simply absent from the
// result; callers keep the requested order.
func (s *Store) GetNodesByIDs(ids []uint) ([]model.Node, error) {
	if len(ids) == 0 {
		return []model.Node{}, nil
	}
	var nodes []model.Node
	if err := s.db.Where("id IN ?", ids).Find(&nodes).Error; err != nil {
		return nil, apperr.Internal(fmt.Errorf("get nodes by ids: %w", err))
	}
	return nodes, nil
}

// UpdateNode persists all mutable fields of a node.
func (s *Store) UpdateNode(n *model.Node) error {
	if err := s.db.Save(n).Error; err != nil {
		if isUniqueViolation(err) {
			return apperr.Conflict()
		}
		return apperr.Internal(fmt.Errorf("update node: %w", err))
	}
	return nil
}

// UpdateNodeFields updates only the given columns, leaving cached status and
// timestamps managed by the database untouched. It avoids clobbering a
// concurrent status refresh with a stale full-row write.
func (s *Store) UpdateNodeFields(id uint, fields map[string]any) error {
	if len(fields) == 0 {
		return nil
	}
	res := s.db.Model(&model.Node{}).Where("id = ?", id).Updates(fields)
	if res.Error != nil {
		if isUniqueViolation(res.Error) {
			return apperr.Conflict()
		}
		return apperr.Internal(fmt.Errorf("update node fields: %w", res.Error))
	}
	if res.RowsAffected == 0 {
		return apperr.NotFound()
	}
	return nil
}

// UpdateNodeStatus writes the cached probe status of a node.
func (s *Store) UpdateNodeStatus(id uint, status model.Status) error {
	updates := map[string]any{
		"status_service_state":  status.ServiceState,
		"status_runner_status":  status.RunnerStatus,
		"status_runner_name":    status.RunnerName,
		"status_runner_version": status.RunnerVersion,
		"status_checked_at":     status.CheckedAt,
		"status_error_code":     status.ErrorCode,
	}
	if err := s.db.Model(&model.Node{}).Where("id = ?", id).Updates(updates).Error; err != nil {
		return apperr.Internal(fmt.Errorf("update node status: %w", err))
	}
	return nil
}

// UpdateNodeServiceName backfills an auto-discovered systemd unit name.
func (s *Store) UpdateNodeServiceName(id uint, serviceName string) error {
	if err := s.db.Model(&model.Node{}).Where("id = ?", id).
		Update("service_name", serviceName).Error; err != nil {
		return apperr.Internal(fmt.Errorf("update node service name: %w", err))
	}
	return nil
}

// DeleteNode removes the management record only.
func (s *Store) DeleteNode(id uint) error {
	res := s.db.Delete(&model.Node{}, id)
	if res.Error != nil {
		return apperr.Internal(fmt.Errorf("delete node: %w", res.Error))
	}
	if res.RowsAffected == 0 {
		return apperr.NotFound()
	}
	return nil
}

// CountNodes returns the total number of managed nodes.
func (s *Store) CountNodes() (int64, error) {
	var total int64
	if err := s.db.Model(&model.Node{}).Count(&total).Error; err != nil {
		return 0, apperr.Internal(fmt.Errorf("count nodes: %w", err))
	}
	return total, nil
}

// NodeSummary aggregates cached node status counts with one query.
func (s *Store) NodeSummary() (model.Summary, error) {
	summary := model.Summary{}
	err := s.db.Raw(`
		SELECT
			COUNT(*) AS total,
			COALESCE(SUM(CASE WHEN enabled THEN 1 ELSE 0 END), 0) AS enabled,
			COALESCE(SUM(CASE WHEN status_service_state = 'active' THEN 1 ELSE 0 END), 0) AS service_active,
			COALESCE(SUM(CASE WHEN status_service_state = 'inactive' THEN 1 ELSE 0 END), 0) AS service_inactive,
			COALESCE(SUM(CASE WHEN status_service_state = 'failed' THEN 1 ELSE 0 END), 0) AS service_failed,
			COALESCE(SUM(CASE WHEN status_service_state NOT IN ('active','inactive','failed') OR status_service_state IS NULL OR status_service_state = '' THEN 1 ELSE 0 END), 0) AS service_unknown,
			COALESCE(SUM(CASE WHEN status_runner_status = 'online' THEN 1 ELSE 0 END), 0) AS runner_online,
			COALESCE(SUM(CASE WHEN status_runner_status = 'busy' THEN 1 ELSE 0 END), 0) AS runner_busy,
			COALESCE(SUM(CASE WHEN status_runner_status = 'offline' THEN 1 ELSE 0 END), 0) AS runner_offline,
			COALESCE(SUM(CASE WHEN status_runner_status NOT IN ('online','busy','offline') OR status_runner_status IS NULL OR status_runner_status = '' THEN 1 ELSE 0 END), 0) AS runner_unknown
		FROM nodes`).Scan(&summary).Error
	if err != nil {
		return model.Summary{}, apperr.Internal(fmt.Errorf("summarize nodes: %w", err))
	}
	return summary, nil
}
