package web

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/docker"
)

func dockerRoutes(api *http.ServeMux, service *docker.Service) {
	api.HandleFunc("GET /api/docker", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, service.Snapshot(r.Context()))
	})
	api.HandleFunc("GET /api/docker/events", func(w http.ResponseWriter, r *http.Request) {
		stream := openEvents(w)
		if stream == nil {
			return
		}
		ticker := time.NewTicker(4 * time.Second)
		defer ticker.Stop()
		for {
			if err := stream.send("docker", service.Snapshot(r.Context())); err != nil {
				return
			}
			select {
			case <-r.Context().Done():
				return
			case <-ticker.C:
			}
		}
	})
	api.HandleFunc("GET /api/docker/containers/{id}/logs", func(w http.ResponseWriter, r *http.Request) {
		stream := openEvents(w)
		if stream == nil {
			return
		}
		err := service.StreamLogs(r.Context(), r.PathValue("id"), func() error {
			return stream.send("ready", struct{}{})
		}, func(line docker.LogLine) error {
			return stream.send("line", line)
		})
		if r.Context().Err() != nil {
			return
		}
		message := ""
		if err != nil {
			message = err.Error()
		}
		_ = stream.send("end", struct {
			Error string `json:"error,omitempty"`
		}{message})
	})
	api.HandleFunc("POST /api/docker/{kind}/{target}/{action}", func(w http.ResponseWriter, r *http.Request) {
		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if media != "application/json" {
			http.Error(w, "Expected application/json", http.StatusUnsupportedMediaType)
			return
		}
		var payload struct {
			Confirmed bool   `json:"confirmed"`
			Revision  string `json:"revision"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		if decoder.Decode(&payload) != nil || decoder.Decode(new(any)) != io.EOF {
			http.Error(w, "Invalid Docker action request", http.StatusBadRequest)
			return
		}
		var err error
		target, action := r.PathValue("target"), r.PathValue("action")
		switch r.PathValue("kind") {
		case "containers":
			err = service.ContainerAction(r.Context(), target, action, payload.Confirmed)
		case "groups":
			err = service.GroupAction(r.Context(), target, payload.Revision, action, payload.Confirmed)
		default:
			http.NotFound(w, r)
			return
		}
		if errors.Is(err, docker.ErrConfirmationRequired) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		writeJSON(w, struct{}{})
	})
}
