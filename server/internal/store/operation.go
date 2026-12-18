package store

import (
	"fmt"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/apperr"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

// CreateOperation appends an audit record.
func (s *Store) CreateOperation(op *model.Operation) error {
	if err := s.db.Create(op).Error; err != nil {
		return apperr.Internal(fmt.Errorf("create operation: %w", err))
	}
	return nil
}

// ListOperations returns one page of audit records, newest first.
func (s *Store) ListOperations(page, pageSize int) ([]model.Operation, int64, error) {
	var total int64
	if err := s.db.Model(&model.Operation{}).Count(&total).Error; err != nil {
		return nil, 0, apperr.Internal(fmt.Errorf("count operations: %w", err))
	}
	var operations []model.Operation
	err := s.db.Order("id desc").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&operations).Error
	if err != nil {
		return nil, 0, apperr.Internal(fmt.Errorf("list operations: %w", err))
	}
	return operations, total, nil
}
