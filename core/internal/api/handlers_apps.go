package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/dinhoos/dinhoos/core/internal/apps"
	"github.com/dinhoos/dinhoos/core/internal/store"
)

func (s *Server) handleApps(w http.ResponseWriter, r *http.Request, a *authContext) {
	list, err := s.apps.List(r.Context())
	if err != nil {
		s.mapError(w, r, err)
		return
	}
	if list == nil {
		list = []apps.View{}
	}
	writeOK(w, r, map[string]any{
		"apps": list, "catalogErrors": s.apps.CatalogErrors(),
	})
}

func (s *Server) handleApp(w http.ResponseWriter, r *http.Request, a *authContext) {
	view, err := s.apps.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, r, http.StatusNotFound, "app_not_found", "application not found", nil)
		return
	}
	writeOK(w, r, view)
}

func (s *Server) handleAppInstall(w http.ResponseWriter, r *http.Request, a *authContext) {
	var req struct {
		Env map[string]string `json:"env"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	rec, err := s.apps.Install(r.Context(), id, req.Env, a.User.Username, requestID(r))
	if err != nil {
		s.writeAppError(w, r, err)
		return
	}
	writeOK(w, r, rec)
}

func (s *Server) handleAppAction(w http.ResponseWriter, r *http.Request, a *authContext) {
	id := r.PathValue("id")
	action := r.PathValue("action")
	switch action {
	case "start", "stop", "restart":
	default:
		writeError(w, r, http.StatusBadRequest, "invalid_action", "supported actions: start, stop, restart", nil)
		return
	}
	if err := s.apps.Action(r.Context(), id, action, a.User.Username, requestID(r)); err != nil {
		s.writeAppError(w, r, err)
		return
	}
	writeOK(w, r, map[string]any{"id": id, "action": action, "status": "ok"})
}

func (s *Server) handleAppUpdate(w http.ResponseWriter, r *http.Request, a *authContext) {
	rec, err := s.apps.Update(r.Context(), r.PathValue("id"), a.User.Username, requestID(r))
	if err != nil {
		s.writeAppError(w, r, err)
		return
	}
	writeOK(w, r, rec)
}

func (s *Server) handleAppUninstall(w http.ResponseWriter, r *http.Request, a *authContext) {
	var req struct {
		Confirm    string `json:"confirm"`
		RemoveData bool   `json:"removeData"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	dataPath, err := s.apps.Uninstall(r.Context(), id, req.Confirm, req.RemoveData, a.User.Username, requestID(r))
	if err != nil {
		s.writeAppError(w, r, err)
		return
	}
	writeOK(w, r, map[string]any{
		"uninstalled": true, "dataRemoved": req.RemoveData, "dataPath": dataPath,
	})
}

func (s *Server) handleAppLogs(w http.ResponseWriter, r *http.Request, a *authContext) {
	tail := 200
	if v := r.URL.Query().Get("tail"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 1000 {
			tail = n
		}
	}
	logs, err := s.apps.Logs(r.Context(), r.PathValue("id"), tail)
	if err != nil {
		s.writeAppError(w, r, err)
		return
	}
	writeOK(w, r, map[string]any{"logs": logs})
}

func (s *Server) writeAppError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, apps.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "app_not_found", "application not found", nil)
	case errors.Is(err, apps.ErrAlreadyInstalled):
		writeError(w, r, http.StatusConflict, "already_installed", "application is already installed", nil)
	case errors.Is(err, apps.ErrNotInstalled):
		writeError(w, r, http.StatusConflict, "not_installed", "application is not installed", nil)
	case errors.Is(err, apps.ErrDockerUnavailable):
		writeError(w, r, http.StatusServiceUnavailable, "docker_unavailable", "Docker Engine is not available", nil)
	case errors.Is(err, apps.ErrPortInUse):
		writeError(w, r, http.StatusConflict, "port_in_use", err.Error(), nil)
	case errors.Is(err, apps.ErrConfirmation):
		writeError(w, r, http.StatusBadRequest, "confirmation_required", err.Error(), nil)
	case errors.Is(err, apps.ErrNoUpdate):
		writeError(w, r, http.StatusConflict, "no_update", err.Error(), nil)
	case errors.Is(err, store.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "not_found", "record not found", nil)
	default:
		s.mapError(w, r, err)
	}
}
