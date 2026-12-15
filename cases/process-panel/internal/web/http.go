package web

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"strings"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/app"
)

type themeSetting struct {
	Theme app.Theme `json:"theme"`
}

func Handler(panel *app.Panel, assets fs.FS) http.Handler {
	api := http.NewServeMux()
	api.HandleFunc("GET /api/processes", func(w http.ResponseWriter, r *http.Request) {
		processes, err := panel.Processes(r.Context())
		if err != nil {
			serverError(w, "read processes", err)
			return
		}
		writeJSON(w, processes)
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
