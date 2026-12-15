package web

import (
	"errors"
	"net/http"

	"github.com/Yuizhey/Agent-Kit/cases/process-panel/internal/app"
)

func backgroundRoutes(api *http.ServeMux, panel *app.Panel) {
	type startup struct {
		Enabled *bool `json:"enabled"`
	}
	api.HandleFunc("GET /api/settings/startup", func(w http.ResponseWriter, _ *http.Request) {
		enabled, err := panel.StartupEnabled()
		if err != nil {
			serverError(w, "read startup registration", err)
			return
		}
		writeJSON(w, startup{Enabled: &enabled})
	})
	api.HandleFunc("PUT /api/settings/startup", jsonCommand(func(_ *http.Request, request startup) error {
		if request.Enabled == nil {
			return errors.New("set enabled to true or false")
		}
		return panel.SetStartup(*request.Enabled)
	}, func() (startup, error) {
		enabled, err := panel.StartupEnabled()
		return startup{Enabled: &enabled}, err
	}))

	api.HandleFunc("GET /api/settings/notifications", func(w http.ResponseWriter, r *http.Request) {
		preferences, err := panel.NotificationPreferences(r.Context())
		if err != nil {
			serverError(w, "read notification preferences", err)
			return
		}
		writeJSON(w, preferences)
	})
	api.HandleFunc("PUT /api/settings/notifications", func(w http.ResponseWriter, r *http.Request) {
		jsonCommand(func(r *http.Request, preferences *app.NotificationPreferences) error {
			if preferences == nil {
				return errors.New("provide notification preferences")
			}
			return panel.SaveNotificationPreferences(r.Context(), *preferences)
		}, func() (app.NotificationPreferences, error) {
			return panel.NotificationPreferences(r.Context())
		})(w, r)
	})
}
