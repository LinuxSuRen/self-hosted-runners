// Package store is the single data source of the service: it owns the SQLite
// connection, schema migration and all persistence queries.
package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/LinuxSuRen/self-hosted-runners/server/internal/apperr"
	"github.com/LinuxSuRen/self-hosted-runners/server/internal/model"
)

// Store wraps the GORM database handle.
type Store struct {
	db *gorm.DB
}

// Open opens (and creates when needed) the SQLite database. SQLite is limited
// to a single writer connection to avoid "database is locked" errors.
func Open(path string) (*Store, error) {
	if path == "" {
		return nil, fmt.Errorf("empty database path")
	}
	if err := ensureParentDir(path); err != nil {
		return nil, err
	}
	gormDB, err := gorm.Open(sqlite.Open(path), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		return nil, fmt.Errorf("open sqlite %q: %w", path, err)
	}
	sqlDB, err := gormDB.DB()
	if err != nil {
		return nil, fmt.Errorf("sqlite handle: %w", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := gormDB.Exec("PRAGMA busy_timeout = 5000").Error; err != nil {
		return nil, fmt.Errorf("set sqlite busy_timeout: %w", err)
	}
	return &Store{db: gormDB}, nil
}

// ensureParentDir creates the directory that will hold the database file.
func ensureParentDir(path string) error {
	if path == ":memory:" || strings.Contains(path, "mode=memory") {
		return nil
	}
	dir := filepath.Dir(path)
	if dir == "" || dir == "." {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create database dir %q: %w", dir, err)
	}
	return nil
}

// Migrate creates or updates the schema. It is safe to call on every start.
func (s *Store) Migrate() error {
	if err := s.db.AutoMigrate(&model.Node{}, &model.Operation{}); err != nil {
		return fmt.Errorf("auto migrate: %w", err)
	}
	return nil
}

// Close closes the underlying database.
func (s *Store) Close() error {
	sqlDB, err := s.db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

// isUniqueViolation reports whether err is a SQLite unique constraint error.
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") || strings.Contains(msg, "constraint failed")
}

// IsNotFound reports whether err is the GORM missing-record error.
func IsNotFound(err error) bool { return errors.Is(err, gorm.ErrRecordNotFound) }

// notFound converts a raw lookup error into the canonical user-facing error.
func notFound(err error) error {
	if IsNotFound(err) || err == nil {
		return apperr.NotFound()
	}
	return apperr.Internal(err)
}
