package web

import (
	"encoding/json"
	"fmt"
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
		send := dockerEvents(w)
		if send == nil {
			return
		}
		ticker := time.NewTicker(4 * time.Second)
		defer ticker.Stop()
		for {
			if err := send("docker", service.Snapshot(r.Context())); err != nil {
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
		var send func(string, any) error
		err := service.StreamLogs(r.Context(), r.PathValue("id"), func() error {
			send = dockerEvents(w)
			if send == nil {
				return io.ErrClosedPipe
			}
			return send("ready", struct{}{})
		}, func(line docker.LogLine) error {
			return send("line", line)
		})
		if r.Context().Err() != nil {
			return
		}
		if send == nil {
			send = dockerEvents(w)
			if send == nil {
				return
			}
		}
		message := ""
		if err != nil {
			message = err.Error()
		}
		_ = send("end", struct {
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
		if decoder.Decode(&payload) != nil || decoder.Decode(new(any)) != io.EOF || !payload.Confirmed {
			http.Error(w, "Confirm the Docker action", http.StatusBadRequest)
			return
		}
		var err error
		target, action := r.PathValue("target"), r.PathValue("action")
		switch r.PathValue("kind") {
		case "containers":
			err = service.ContainerAction(r.Context(), target, action)
		case "groups":
			err = service.GroupAction(r.Context(), target, payload.Revision, action)
		default:
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		writeJSON(w, struct{}{})
	})
}

func dockerEvents(w http.ResponseWriter) func(string, any) error {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unavailable", http.StatusInternalServerError)
		return nil
	}
	w.Header().Set("Content-Type", "text/event-stream")
	return func(event string, value any) error {
		data, err := json.Marshal(value)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}
}
