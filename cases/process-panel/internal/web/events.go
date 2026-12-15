package web

import (
	"encoding/json"
	"fmt"
	"net/http"
)

type eventStream struct {
	writer  http.ResponseWriter
	flusher http.Flusher
}

func openEvents(w http.ResponseWriter) *eventStream {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming unavailable", http.StatusInternalServerError)
		return nil
	}
	w.Header().Set("Content-Type", "text/event-stream")
	return &eventStream{writer: w, flusher: flusher}
}

func (stream *eventStream) send(event string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return stream.sendJSON(event, data)
}

func (stream *eventStream) sendJSON(event string, data []byte) error {
	if event != "" {
		if _, err := fmt.Fprintf(stream.writer, "event: %s\n", event); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(stream.writer, "data: %s\n\n", data); err != nil {
		return err
	}
	stream.flusher.Flush()
	return nil
}
