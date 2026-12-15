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
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS panel_launches (pid INTEGER NOT NULL, started_at INTEGER NOT NULL, PRIMARY KEY (pid,started_at))`); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS project_process_groups (pid INTEGER NOT NULL, started_at INTEGER NOT NULL, PRIMARY KEY (pid,started_at))`); err != nil {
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

func (s *SQLite) SaveProcess(ctx context.Context, id control.Identity, p control.StoredProcess) error {
	data, err := json.Marshal(p.Parameters)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO managed_processes (pid,started_at,parameters) VALUES (?,?,?) ON CONFLICT(pid,started_at) DO UPDATE SET parameters=excluded.parameters`, id.PID, id.StartedAt, string(data)); err != nil {
		return err
	}
	if p.PanelLaunched {
		if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO panel_launches (pid,started_at) VALUES (?,?)`, id.PID, id.StartedAt); err != nil {
			return err
		}
	}
	if p.ProjectGroup {
		if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO project_process_groups (pid,started_at) VALUES (?,?)`, id.PID, id.StartedAt); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s *SQLite) LoadProcesses(ctx context.Context) (map[control.Identity]control.StoredProcess, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT m.pid,m.started_at,m.parameters, l.pid IS NOT NULL, g.pid IS NOT NULL FROM managed_processes m LEFT JOIN panel_launches l ON l.pid=m.pid AND l.started_at=m.started_at LEFT JOIN project_process_groups g ON g.pid=m.pid AND g.started_at=m.started_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[control.Identity]control.StoredProcess{}
	for rows.Next() {
		var id control.Identity
		var data string
		var panelLaunched, projectGroup bool
		if err := rows.Scan(&id.PID, &id.StartedAt, &data, &panelLaunched, &projectGroup); err != nil {
			return nil, err
		}
		var p control.Parameters
		if err := json.Unmarshal([]byte(data), &p); err != nil {
			return nil, err
		}
		result[id] = control.StoredProcess{Parameters: p, PanelLaunched: panelLaunched, ProjectGroup: projectGroup}
	}
	return result, rows.Err()
}

func (s *SQLite) LoadProjects(ctx context.Context) ([]byte, error) {
	var data string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = 'projects'").Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return []byte(data), err
}

func (s *SQLite) SaveProjects(ctx context.Context, data []byte) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('projects', ?)
  ON CONFLICT (key) DO UPDATE SET value = excluded.value`, string(data))
	return err
}
