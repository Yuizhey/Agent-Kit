package web

import (
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/app"
	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/control"
)

func projectRequest[T any](apply func(*http.Request, T) error, panel *app.Panel) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if media != "application/json" {
			http.Error(w, "Expected application/json", http.StatusUnsupportedMediaType)
			return
		}
		var payload T
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		if decoder.Decode(&payload) != nil || decoder.Decode(new(any)) != io.EOF {
			http.Error(w, "Invalid project request", http.StatusBadRequest)
			return
		}
		if err := apply(r, payload); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		snapshot, err := panel.Projects()
		if err != nil {
			serverError(w, "read projects", err)
			return
		}
		writeJSON(w, snapshot)
	}
}

func projectRoutes(api *http.ServeMux, panel *app.Panel) {
	type folder struct {
		Directory string           `json:"directory"`
		Identity  control.Identity `json:"identity"`
	}
	api.HandleFunc("GET /api/projects", func(w http.ResponseWriter, r *http.Request) {
		snapshot, err := panel.Projects()
		if err != nil {
			serverError(w, "read projects", err)
			return
		}
		writeJSON(w, snapshot)
	})
	api.HandleFunc("POST /api/projects", projectRequest(func(r *http.Request, value folder) error {
		return panel.AddProject(r.Context(), value.Directory, value.Identity)
	}, panel))
	api.HandleFunc("POST /api/projects/watch", projectRequest(func(r *http.Request, value folder) error {
		return panel.WatchProjects(r.Context(), value.Directory)
	}, panel))
	api.HandleFunc("PUT /api/projects/association", projectRequest(func(_ *http.Request, value app.Association) error {
		return panel.AssociateProject(value)
	}, panel))
	api.HandleFunc("PUT /api/projects/components", projectRequest(func(_ *http.Request, value struct {
		Directory  string          `json:"directory"`
		Components []app.Component `json:"components"`
	}) error {
		return panel.SaveComponents(value.Directory, value.Components)
	}, panel))
	api.HandleFunc("GET /api/projects/stop-preview", func(w http.ResponseWriter, r *http.Request) {
		preview, err := panel.StopPreview(r.Context(), r.URL.Query().Get("directory"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, preview)
	})
	api.HandleFunc("POST /api/projects/actions/{action}", projectRequest(func(r *http.Request, value app.ProjectAction) error {
		return panel.RunProject(r.Context(), r.PathValue("action"), value)
	}, panel))
	api.HandleFunc("GET /api/projects/events", func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "Streaming unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		var previous string
		for {
			snapshot, err := panel.Projects()
			if err != nil {
				return
			}
			data, err := json.Marshal(snapshot)
			if err != nil {
				return
			}
			if string(data) != previous {
				if _, err := fmt.Fprintf(w, "event: projects\ndata: %s\n\n", data); err != nil {
					return
				}
				previous = string(data)
				flusher.Flush()
			}
			select {
			case <-r.Context().Done():
				return
			case <-ticker.C:
			}
		}
	})
}
