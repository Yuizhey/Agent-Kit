package settings

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/app"
	_ "modernc.org/sqlite"
)

type SQLite struct {
	db *sql.DB
}

func Open(path string) (*SQLite, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	)`); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize settings: %w", err)
	}
	return &SQLite{db: db}, nil
}

func (s *SQLite) Close() error {
	return s.db.Close()
}

func (s *SQLite) Theme(ctx context.Context) (app.Theme, error) {
	var theme app.Theme
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = 'theme'").Scan(&theme)
	if errors.Is(err, sql.ErrNoRows) {
		return app.Light, nil
	}
	return theme, err
}

func (s *SQLite) SaveTheme(ctx context.Context, theme app.Theme) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('theme', ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, theme)
	return err
}
