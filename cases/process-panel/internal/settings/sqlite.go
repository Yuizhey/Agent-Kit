package settings

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/app"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/control"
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
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS managed_processes (pid INTEGER NOT NULL, started_at INTEGER NOT NULL, parameters TEXT NOT NULL, PRIMARY KEY (pid, started_at))`); err != nil {
		db.Close()
		return nil, err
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

func (s *SQLite) SaveProcess(ctx context.Context, id control.Identity, p control.Parameters) error {
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO managed_processes (pid,started_at,parameters) VALUES (?,?,?) ON CONFLICT(pid,started_at) DO UPDATE SET parameters=excluded.parameters`, id.PID, id.StartedAt, string(data))
	return err
}
func (s *SQLite) LoadProcesses(ctx context.Context) (map[control.Identity]control.Parameters, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT pid,started_at,parameters FROM managed_processes`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[control.Identity]control.Parameters{}
	for rows.Next() {
		var id control.Identity
		var data string
		if err := rows.Scan(&id.PID, &id.StartedAt, &data); err != nil {
			return nil, err
		}
		var p control.Parameters
		if err := json.Unmarshal([]byte(data), &p); err != nil {
			return nil, err
		}
		result[id] = p
	}
	return result, rows.Err()
}
