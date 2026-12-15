package app

import (
	"context"
	"errors"
)

type Process struct {
	PID  int32  `json:"pid"`
	Name string `json:"name"`
}

type Theme string

const (
	Light Theme = "light"
	Dark  Theme = "dark"
)

var ErrInvalidTheme = errors.New("theme must be light or dark")

type ProcessSource interface {
	List(context.Context) ([]Process, error)
}

type ThemeStore interface {
	Theme(context.Context) (Theme, error)
	SaveTheme(context.Context, Theme) error
}

type Panel struct {
	processes ProcessSource
	settings  ThemeStore
}

func New(processes ProcessSource, settings ThemeStore) *Panel {
	return &Panel{processes: processes, settings: settings}
}

func (p *Panel) Processes(ctx context.Context) ([]Process, error) {
	return p.processes.List(ctx)
}

func (p *Panel) Theme(ctx context.Context) (Theme, error) {
	return p.settings.Theme(ctx)
}

func (p *Panel) SaveTheme(ctx context.Context, theme Theme) error {
	if theme != Light && theme != Dark {
		return ErrInvalidTheme
	}
	return p.settings.SaveTheme(ctx, theme)
}
