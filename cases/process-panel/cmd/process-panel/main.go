package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/app"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/desktop"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/host"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/settings"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/web"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/ui"
)

func main() {
	port := flag.Int("port", 8732, "loopback port (0 selects a free port)")
	dataDir := flag.String("data-dir", "", "directory for local settings")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *port, *dataDir); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, port int, dataDir string) error {
	if dataDir == "" {
		configDir, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		dataDir = filepath.Join(configDir, "Process Panel")
	}
	dataDir, err := filepath.Abs(dataDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return err
	}
	dataDir, err = filepath.EvalSymlinks(dataDir)
	if err != nil {
		return err
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	db, err := settings.Open(filepath.Join(dataDir, "settings.sqlite"))
	if err != nil {
		return err
	}
	defer db.Close()

	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return err
	}
	panel := app.New(&host.Processes{}, db)
	panel.ConfigureBackground(desktop.NewStartup(executable, dataDir, port), desktop.Notify)
	monitorCtx, cancelMonitor := context.WithCancel(ctx)
	monitorDone := make(chan struct{})
	go func() {
		defer close(monitorDone)
		panel.MonitorProjects(monitorCtx)
	}()
	resourcesDone := make(chan struct{})
	go func() { defer close(resourcesDone); panel.Monitor(monitorCtx) }()
	defer func() { cancelMonitor(); <-monitorDone; <-resourcesDone }()

	server := &http.Server{
		Handler:           web.Handler(panel, ui.Assets()),
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      0, // SSE connections remain open until the client disconnects.
		IdleTimeout:       60 * time.Second,
	}

	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	fmt.Printf("Process Panel is listening at http://%s\n", listener.Addr())
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := server.Shutdown(shutdown)
		if err != nil {
			_ = server.Close()
		}
		if serveErr := <-served; !errors.Is(serveErr, http.ErrServerClosed) {
			return serveErr
		}
		return err
	}
}
