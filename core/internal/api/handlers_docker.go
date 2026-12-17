package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/dinhoos/dinhoos/core/internal/docker"
	"github.com/dinhoos/dinhoos/core/internal/store"
)

func (s *Server) handleContainers(w http.ResponseWriter, r *http.Request, a *authContext) {
	all := r.URL.Query().Get("all") != "false"
	containers, err := s.docker.List(r.Context(), all)
	if err != nil {
		if errors.Is(err, docker.ErrUnavailable) {
			writeError(w, r, http.StatusServiceUnavailable, "docker_unavailable", "Docker Engine is not available", nil)
			return
		}
		s.mapError(w, r, err)
		return
	}
	writeOK(w, r, containers)
}

func (s *Server) handleContainer(w http.ResponseWriter, r *http.Request, a *authContext) {
	detail, err := s.docker.Inspect(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, r, http.StatusNotFound, "container_not_found", "container not found", nil)
		return
	}
	writeOK(w, r, detail)
}

func (s *Server) handleContainerLogs(w http.ResponseWriter, r *http.Request, a *authContext) {
	tail := 200
	if v := r.URL.Query().Get("tail"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 2000 {
			tail = n
		}
	}
	logs, err := s.docker.Logs(r.Context(), r.PathValue("id"), tail)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "logs_failed", err.Error(), nil)
		return
	}
	writeOK(w, r, map[string]any{"logs": logs})
}

func (s *Server) handleContainerStats(w http.ResponseWriter, r *http.Request, a *authContext) {
	st, err := s.docker.Stats(r.Context(), r.PathValue("id"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "stats_failed", err.Error(), nil)
		return
	}
	writeOK(w, r, st)
}

func (s *Server) handleContainerAction(w http.ResponseWriter, r *http.Request, a *authContext) {
	id := r.PathValue("id")
	action := r.PathValue("action")
	switch action {
	case "start", "stop", "restart":
	case "remove":
		if !a.User.Role.AtLeast(store.RoleAdmin) {
			writeError(w, r, http.StatusForbidden, "forbidden", "removing containers requires the administrator role", nil)
			return
		}
	default:
		writeError(w, r, http.StatusBadRequest, "invalid_action", "supported actions: start, stop, restart, remove", nil)
		return
	}
	if err := s.docker.Action(r.Context(), id, action); err != nil {
		s.recordAudit(r, a.User.Username, "container."+action, id, "failure", map[string]any{"error": err.Error()})
		writeError(w, r, http.StatusBadRequest, "container_action_failed", err.Error(), nil)
		return
	}
	s.recordAudit(r, a.User.Username, "container."+action, id, "success", nil)
	writeOK(w, r, map[string]any{"id": id, "action": action, "status": "ok"})
}
