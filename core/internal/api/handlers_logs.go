package api

import (
	"net/http"
	"strconv"

	"github.com/dinhoos/dinhoos/core/internal/docker"
)

func (s *Server) handleJournal(w http.ResponseWriter, r *http.Request, a *authContext) {
	lines := 200
	if v := r.URL.Query().Get("lines"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 2000 {
			lines = n
		}
	}
	entries, err := s.logs.Journal(r.Context(), r.URL.Query().Get("unit"), r.URL.Query().Get("priority"), lines)
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "journal_unavailable", err.Error(), nil)
		return
	}
	writeOK(w, r, entries)
}

func (s *Server) handleActivity(w http.ResponseWriter, r *http.Request, a *authContext) {
	limit := 20
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	events, err := s.logs.Activity(limit)
	if err != nil {
		s.mapError(w, r, err)
		return
	}
	writeOK(w, r, events)
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request, a *authContext) {
	limit := 100
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 1000 {
			limit = n
		}
	}
	events, err := s.logs.AuditEvents(limit)
	if err != nil {
		s.mapError(w, r, err)
		return
	}
	writeOK(w, r, events)
}

func (s *Server) handleDockerLogs(w http.ResponseWriter, r *http.Request, a *authContext) {
	id := r.URL.Query().Get("container")
	if id == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "container query parameter is required", nil)
		return
	}
	tail := 200
	if v := r.URL.Query().Get("tail"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 2000 {
			tail = n
		}
	}
	logs, err := s.docker.Logs(r.Context(), id, tail)
	if err != nil {
		if err == docker.ErrUnavailable {
			writeError(w, r, http.StatusServiceUnavailable, "docker_unavailable", "Docker Engine is not available", nil)
			return
		}
		writeError(w, r, http.StatusBadRequest, "logs_failed", err.Error(), nil)
		return
	}
	writeOK(w, r, map[string]any{"logs": logs})
}
