package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/app"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/control"
)

type themeSetting struct {
	Theme app.Theme `json:"theme"`
}

func Handler(panel *app.Panel, assets fs.FS) http.Handler {
	api := http.NewServeMux()
	projectRoutes(api, panel)
	backgroundRoutes(api, panel)
	groupRoutes(api, panel)
	dockerRoutes(api, panel.Docker())
	api.HandleFunc("GET /api/processes", func(w http.ResponseWriter, r *http.Request) {
		processes, err := panel.Processes(r.Context())
		if err != nil {
			serverError(w, "read processes", err)
			return
		}
		writeJSON(w, processes)
	})
	api.HandleFunc("GET /api/overview", func(w http.ResponseWriter, r *http.Request) {
		snapshot, err := panel.Overview(r.Context())
		if err != nil {
			serverError(w, "read overview", err)
			return
		}
		writeJSON(w, snapshot)
	})
	api.HandleFunc("GET /api/history", func(w http.ResponseWriter, r *http.Request) {
		events, err := panel.History(r.Context())
		if err != nil {
			serverError(w, "read history", err)
			return
		}
		writeJSON(w, events)
	})
	api.HandleFunc("GET /api/processes/events", func(w http.ResponseWriter, r *http.Request) {
		stream := openEvents(w)
		if stream == nil {
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			processes, err := panel.Processes(r.Context())
			if err != nil {
				return
			}
			if err := stream.send("processes", processes); err != nil {
				return
			}
			select {
			case <-r.Context().Done():
				return
			case <-ticker.C:
			}
		}
	})
	api.HandleFunc("GET /api/overview/events", func(w http.ResponseWriter, r *http.Request) {
		stream := openEvents(w)
		if stream == nil {
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			snapshot, err := panel.LiveOverview(r.Context())
			if err != nil {
				return
			}
			if err := stream.send("overview", snapshot); err != nil {
				return
			}
			select {
			case <-r.Context().Done():
				return
			case <-ticker.C:
			}
		}
	})
	api.HandleFunc("GET /api/control", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, panel.Control().Entries()) })
	api.HandleFunc("GET /api/control/eligibility", func(w http.ResponseWriter, r *http.Request) {
		var id control.Identity
		if _, err := fmt.Sscan(r.URL.Query().Get("pid"), &id.PID); err != nil {
			http.Error(w, "Invalid PID", 400)
			return
		}
		if _, err := fmt.Sscan(r.URL.Query().Get("startedAt"), &id.StartedAt); err != nil {
			http.Error(w, "Invalid identity", 400)
			return
		}
		writeJSON(w, struct {
			Eligible bool `json:"eligible"`
		}{panel.Control().Eligible(id)})
	})
	api.HandleFunc("GET /api/logs", func(w http.ResponseWriter, r *http.Request) {
		var id control.Identity
		if _, err := fmt.Sscan(r.URL.Query().Get("pid"), &id.PID); err != nil {
			http.Error(w, "Invalid PID", 400)
			return
		}
		if _, err := fmt.Sscan(r.URL.Query().Get("startedAt"), &id.StartedAt); err != nil {
			http.Error(w, "Invalid identity", 400)
			return
		}
		output, available := panel.Control().Logs(id)
		writeJSON(w, struct {
			Output    string `json:"output"`
			Available bool   `json:"available"`
		}{output, available})
	})
	api.HandleFunc("GET /api/logs/events", func(w http.ResponseWriter, r *http.Request) {
		var id control.Identity
		if _, err := fmt.Sscan(r.URL.Query().Get("pid"), &id.PID); err != nil {
			http.Error(w, "Invalid PID", 400)
			return
		}
		if _, err := fmt.Sscan(r.URL.Query().Get("startedAt"), &id.StartedAt); err != nil {
			http.Error(w, "Invalid identity", 400)
			return
		}
		stream := openEvents(w)
		if stream == nil {
			return
		}
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			output, available := panel.Control().Logs(id)
			event := struct {
				Output    string `json:"output"`
				Available bool   `json:"available"`
			}{output, available}
			if err := stream.send("", event); err != nil {
				return
			}
			select {
			case <-r.Context().Done():
				return
			case <-ticker.C:
			}
		}
	})
	api.HandleFunc("POST /api/open-directory", func(w http.ResponseWriter, r *http.Request) {
		mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if mediaType != "application/json" {
			http.Error(w, "Expected application/json", 415)
			return
		}
		var req struct {
			Identity control.Identity `json:"identity"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		if decoder.Decode(&req) != nil || decoder.Decode(new(any)) != io.EOF {
			http.Error(w, "Invalid request", 400)
			return
		}
		snapshot, err := panel.Processes(r.Context())
		if err != nil {
			serverError(w, "read processes", err)
			return
		}
		directory := ""
		for _, p := range snapshot {
			if p.PID == req.Identity.PID && p.StartedAt == req.Identity.StartedAt {
				directory = p.WorkingDirectory
				break
			}
		}
		if directory == "" {
			http.Error(w, "Working directory unavailable", 404)
			return
		}
		program := "xdg-open"
		if runtime.GOOS == "darwin" {
			program = "open"
		}
		if runtime.GOOS == "windows" {
			program = "explorer"
		}
		command := exec.Command(program, directory)
		if err := command.Start(); err != nil {
			serverError(w, "open directory", err)
			return
		}
		go func() { _ = command.Wait() }()
		writeJSON(w, struct{}{})
	})
	api.HandleFunc("POST /api/control/{action}", func(w http.ResponseWriter, r *http.Request) {
		mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if mediaType != "application/json" {
			http.Error(w, "Expected application/json", 415)
			return
		}
		var request struct {
			Identity   control.Identity   `json:"identity"`
			Parameters control.Parameters `json:"parameters"`
			Confirmed  bool               `json:"confirmed"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF {
			http.Error(w, "Invalid request", 400)
			return
		}
		var id control.Identity
		var err error
		switch r.PathValue("action") {
		case "launch":
			id, err = panel.Control().Launch(request.Parameters)
		case "adopt":
			err = panel.Control().Adopt(request.Identity)
		case "save":
			err = panel.Control().Save(request.Identity, request.Parameters)
		case "stop":
			err = panel.Control().StopIndividual(request.Identity, false, request.Confirmed)
		case "force":
			err = panel.Control().StopIndividual(request.Identity, true, false)
		case "restart":
			id, err = panel.Control().Restart(request.Identity, request.Parameters)
		case "force-restart":
			if !request.Confirmed {
				err = control.ErrForbidden
			} else {
				id, err = panel.Control().ForceRestart(request.Identity, request.Parameters)
			}
		default:
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		writeJSON(w, struct {
			Identity control.Identity `json:"identity"`
		}{id})
	})
	api.HandleFunc("GET /api/settings/theme", func(w http.ResponseWriter, r *http.Request) {
		theme, err := panel.Theme(r.Context())
		if err != nil {
			serverError(w, "read theme", err)
			return
		}
		writeJSON(w, themeSetting{Theme: theme})
	})
	api.HandleFunc("PUT /api/settings/theme", func(w http.ResponseWriter, r *http.Request) {
		mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if mediaType != "application/json" {
			http.Error(w, "Expected application/json", http.StatusUnsupportedMediaType)
			return
		}
		var setting themeSetting
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		if err := decoder.Decode(&setting); err != nil || decoder.Decode(new(any)) != io.EOF {
			http.Error(w, "Invalid theme request", http.StatusBadRequest)
			return
		}
		if err := panel.SaveTheme(r.Context(), setting.Theme); err != nil {
			if errors.Is(err, app.ErrInvalidTheme) {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			serverError(w, "save theme", err)
			return
		}
		writeJSON(w, setting)
	})

	files := http.FileServerFS(assets)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Reject arbitrary hostnames, even if they resolve to loopback.
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if host != "127.0.0.1" && !strings.EqualFold(host, "localhost") {
			http.Error(w, "Expected a loopback host", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if origin := r.Header.Get("Origin"); origin != "" {
				u, err := url.Parse(origin)
				if err != nil || u.Scheme != "http" || !strings.EqualFold(u.Host, r.Host) {
					http.Error(w, "Invalid origin", http.StatusForbidden)
					return
				}
			}
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
			api.ServeHTTP(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Printf("write response: %v", err)
	}
}

func serverError(w http.ResponseWriter, operation string, err error) {
	log.Printf("%s: %v", operation, err)
	http.Error(w, "Could not "+operation, http.StatusInternalServerError)
}
