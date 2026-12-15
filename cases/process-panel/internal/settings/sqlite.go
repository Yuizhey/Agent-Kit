package settings

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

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
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS process_history (
		pid INTEGER NOT NULL, started_at INTEGER NOT NULL, name TEXT NOT NULL, project TEXT NOT NULL,
		launch_source TEXT NOT NULL, exited_at INTEGER, PRIMARY KEY(pid,started_at))`); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS resource_samples (at INTEGER PRIMARY KEY, data TEXT NOT NULL)`); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS process_history_events (
		id INTEGER PRIMARY KEY AUTOINCREMENT, pid INTEGER NOT NULL, started_at INTEGER NOT NULL,
		name TEXT NOT NULL, project TEXT NOT NULL, launch_source TEXT NOT NULL, kind TEXT NOT NULL, at INTEGER NOT NULL)`); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := db.Exec(`CREATE INDEX IF NOT EXISTS process_history_events_at ON process_history_events(at)`); err != nil {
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

func (s *SQLite) RecordObservation(ctx context.Context, now time.Time, processes []app.Process) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	observed := make(map[app.ProcessID]bool, len(processes))
	for _, process := range processes {
		id := app.ProcessID{PID: process.PID, StartedAt: process.StartedAt}
		observed[id] = true
		result, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO process_history(pid,started_at,name,project,launch_source,exited_at) VALUES(?,?,?,?,?,NULL)`, process.PID, process.StartedAt, process.Name, process.Project, process.LaunchSource)
		if err != nil {
			return err
		}
		inserted, _ := result.RowsAffected()
		if inserted > 0 {
			if _, err := tx.ExecContext(ctx, `INSERT INTO process_history_events(pid,started_at,name,project,launch_source,kind,at) VALUES(?,?,?,?,?,'started',?)`, process.PID, process.StartedAt, process.Name, process.Project, process.LaunchSource, now.UnixMilli()); err != nil {
				return err
			}
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT pid,started_at FROM process_history WHERE exited_at IS NULL`)
	if err != nil {
		return err
	}
	var stale []app.ProcessID
	for rows.Next() {
		var id app.ProcessID
		if err := rows.Scan(&id.PID, &id.StartedAt); err != nil {
			rows.Close()
			return err
		}
		if !observed[id] {
			stale = append(stale, id)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, id := range stale {
		if _, err := tx.ExecContext(ctx, `UPDATE process_history SET exited_at=? WHERE pid=? AND started_at=? AND exited_at IS NULL`, now.UnixMilli(), id.PID, id.StartedAt); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO process_history_events(pid,started_at,name,project,launch_source,kind,at) SELECT pid,started_at,name,project,launch_source,'exited',? FROM process_history WHERE pid=? AND started_at=?`, now.UnixMilli(), id.PID, id.StartedAt); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM process_history WHERE exited_at IS NOT NULL AND exited_at < ?`, now.Add(-7*24*time.Hour).UnixMilli()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM process_history_events WHERE at < ?`, now.Add(-7*24*time.Hour).UnixMilli()); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLite) SaveResourceSample(ctx context.Context, sample app.ResourceSample) error {
	data, err := json.Marshal(sample)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT OR REPLACE INTO resource_samples(at,data) VALUES(?,?)`, sample.At.UnixMilli(), string(data))
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM resource_samples WHERE at < ?`, sample.At.Add(-time.Hour).UnixMilli())
	return err
}

func (s *SQLite) History(ctx context.Context, from, to time.Time) ([]app.HistoryEvent, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT pid,started_at,name,project,launch_source,kind,at FROM process_history_events
		WHERE at BETWEEN ? AND ? ORDER BY at DESC`, from.UnixMilli(), to.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []app.HistoryEvent{}
	for rows.Next() {
		var event app.HistoryEvent
		var at int64
		if err := rows.Scan(&event.PID, &event.StartedAt, &event.Name, &event.Project, &event.LaunchSource, &event.Kind, &at); err != nil {
			return nil, err
		}
		event.At = time.UnixMilli(at)
		result = append(result, event)
	}
	return result, rows.Err()
}

func (s *SQLite) ResourceHistory(ctx context.Context, since time.Time) ([]app.ResourceSample, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT data FROM resource_samples WHERE at >= ? ORDER BY at`, since.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []app.ResourceSample{}
	for rows.Next() {
		var data string
		var sample app.ResourceSample
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(data), &sample); err != nil {
			return nil, err
		}
		result = append(result, sample)
	}
	return result, rows.Err()
}

func (s *SQLite) NotificationPreferences(ctx context.Context) (app.NotificationPreferences, error) {
	var preferences app.NotificationPreferences
	var data string
	err := s.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = 'notifications'").Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return preferences, nil
	}
	if err != nil {
		return preferences, err
	}
	err = json.Unmarshal([]byte(data), &preferences)
	return preferences, err
}

func (s *SQLite) SaveNotificationPreferences(ctx context.Context, preferences app.NotificationPreferences) error {
	data, err := json.Marshal(preferences)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES ('notifications', ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, string(data))
	return err
}
