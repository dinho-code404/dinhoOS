package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/dinhoos/dinhoos/core/internal/httpx"
	"github.com/dinhoos/dinhoos/core/internal/store"
)

func timeSince(t time.Time) time.Duration { return time.Since(t) }

// writeOK writes a standard success envelope.
func writeOK(w http.ResponseWriter, r *http.Request, data any) {
	httpx.JSON(w, http.StatusOK, data)
}

func writeCreated(w http.ResponseWriter, r *http.Request, data any) {
	httpx.JSON(w, http.StatusCreated, data)
}

// writeError writes the standard error envelope.
func writeError(w http.ResponseWriter, r *http.Request, status int, code, message string, details any) {
	httpx.Error(w, r, status, code, message, details)
}

// decodeBody decodes JSON strictly and writes a 400 on failure.
func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := httpx.DecodeJSON(w, r, dst, httpx.MaxBodyBytes); err != nil {
		httpx.BadRequest(w, r, err.Error(), nil)
		return false
	}
	return true
}

func query(r *http.Request, key, def string) string {
	if v := strings.TrimSpace(r.URL.Query().Get(key)); v != "" {
		return v
	}
	return def
}

// requestID returns the current request identifier.
func requestID(r *http.Request) string { return httpx.RequestID(r) }

// audit records an administrative action.
func (s *Server) recordAudit(r *http.Request, actor, action, target, result string, detail map[string]any) {
	if s.audit == nil {
		return
	}
	event := store.AuditEvent{
		Actor: actor, Action: action, Target: target, Result: result,
		IP: s.clientIP(r), RequestID: httpx.RequestID(r), Detail: detail,
	}
	if err := s.audit.Record(r.Context(), event); err != nil {
		s.logger.Error("audit write failed", "action", action, "error", err)
	}
}
