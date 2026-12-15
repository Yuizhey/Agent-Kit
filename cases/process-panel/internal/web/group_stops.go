package web

import (
	"net/http"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/app"
)

func groupRoutes(api *http.ServeMux, panel *app.Panel) {
	api.HandleFunc("GET /api/group-stop", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		preview, err := panel.GroupPreview(r.Context(), app.StopScope{Kind: query.Get("kind"), Value: query.Get("value"), Agent: query.Get("agent")})
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, preview)
	})
	empty := func() (struct{}, error) { return struct{}{}, nil }
	api.HandleFunc("POST /api/group-stop", jsonCommand(func(r *http.Request, request app.GroupStop) error {
		return panel.StopGroup(r.Context(), request)
	}, empty))
	api.HandleFunc("PUT /api/group-stop/pin", jsonCommand(func(r *http.Request, request struct {
		Key    string `json:"key"`
		Pinned bool   `json:"pinned"`
	}) error {
		return panel.Pin(r.Context(), request.Key, request.Pinned)
	}, empty))
}
