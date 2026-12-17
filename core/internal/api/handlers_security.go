package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/dinhoos/dinhoos/core/internal/privileged"
	"github.com/dinhoos/dinhoos/core/internal/store"
	"github.com/dinhoos/dinhoos/core/internal/users"
)

func (s *Server) handleSecurityOverview(w http.ResponseWriter, r *http.Request, a *authContext) {
	var firewall privileged.FirewallStatus
	var ssh privileged.SSHStatus
	helperOK := false
	if s.helper != nil {
		helperOK = s.helper.Available(r.Context())
		if helperOK {
			_ = s.helper.Call(r.Context(), privileged.OpFirewallStatus, nil, &firewall)
			_ = s.helper.Call(r.Context(), privileged.OpSSHStatus, nil, &ssh)
		}
	}
	failed, _ := s.audit.CountFailures("login", time.Now().UTC().Add(-24*time.Hour))
	sessions, _ := s.auth.ListSessions(a.User.ID, a.Session.ID)
	userList, _ := s.users.List()
	activeUsers := 0
	for _, u := range userList {
		if !u.Disabled {
			activeUsers++
		}
	}
	var warnings []string
	if !firewall.Available {
		warnings = append(warnings, "nftables was not detected; firewall status is unknown")
	} else if !firewall.Enabled {
		warnings = append(warnings, "the nftables service is not active")
	}
	if ssh.Installed && ssh.PasswordAuth {
		warnings = append(warnings, "SSH password authentication is enabled; prefer key-based authentication")
	}
	if ssh.Installed && ssh.PermitRootLogin {
		warnings = append(warnings, "SSH root login is permitted")
	}
	if !s.requestIsHTTPS(r) {
		warnings = append(warnings, "this dashboard session is using plain HTTP; use HTTPS through Caddy for remote access")
	}
	if !helperOK {
		warnings = append(warnings, "the privileged helper is unreachable; system controls are limited")
	}
	if failed > 0 {
		warnings = append(warnings, "failed login attempts were recorded in the last 24 hours")
	}
	writeOK(w, r, map[string]any{
		"firewall": firewall,
		"ssh": ssh,
		"helperAvailable": helperOK,
		"tls": s.requestIsHTTPS(r),
		"failedLogins24h": failed,
		"activeSessions": len(sessions) + 1,
		"activeUsers": activeUsers,
		"warnings": warnings,
		"user": a.User.Username,
		"role": a.User.Role,
		"sessionExpiresAt": a.Session.ExpiresAt,
	})
}

func (s *Server) handleUsers(w http.ResponseWriter, r *http.Request, a *authContext) {
	list, err := s.users.List()
	if err != nil {
		s.mapError(w, r, err)
		return
	}
	public := make([]store.User, 0, len(list))
	for _, u := range list {
		public = append(public, u.Public())
	}
	writeOK(w, r, public)
}

func (s *Server) handleUserCreate(w http.ResponseWriter, r *http.Request, a *authContext) {
	var req struct {
		Username    string     `json:"username"`
		DisplayName string     `json:"displayName"`
		Role        store.Role `json:"role"`
		Password    string     `json:"password"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	u, err := s.users.Create(req.Username, req.DisplayName, req.Role, req.Password)
	if err != nil {
		s.writeUserError(w, r, err)
		return
	}
	s.recordAudit(r, a.User.Username, "user.create", u.Username, "success", map[string]any{"role": u.Role})
	writeCreated(w, r, u.Public())
}

func (s *Server) handleUserUpdate(w http.ResponseWriter, r *http.Request, a *authContext) {
	id := r.PathValue("id")
	var req struct {
		DisplayName string      `json:"displayName"`
		Role        *store.Role `json:"role"`
		Disabled    *bool       `json:"disabled"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if id == a.User.ID && req.Disabled != nil && *req.Disabled {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "you cannot disable your own account", nil)
		return
	}
	u, err := s.users.Update(id, req.DisplayName, req.Role, req.Disabled)
	if err != nil {
		s.writeUserError(w, r, err)
		return
	}
	if req.Disabled != nil && *req.Disabled {
		_ = s.auth.RevokeAllSessions(id, "")
	}
	s.recordAudit(r, a.User.Username, "user.update", u.Username, "success", nil)
	writeOK(w, r, u.Public())
}

func (s *Server) handleUserPassword(w http.ResponseWriter, r *http.Request, a *authContext) {
	var req struct {
		Password string `json:"password"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	if err := s.users.SetPassword(id, req.Password); err != nil {
		s.writeUserError(w, r, err)
		return
	}
	_ = s.auth.RevokeAllSessions(id, "")
	s.recordAudit(r, a.User.Username, "user.password", id, "success", nil)
	writeOK(w, r, map[string]any{"updated": true})
}

func (s *Server) handleUserDelete(w http.ResponseWriter, r *http.Request, a *authContext) {
	id := r.PathValue("id")
	if id == a.User.ID {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "you cannot delete your own account", nil)
		return
	}
	target, _ := s.users.Get(id)
	if err := s.users.Delete(id); err != nil {
		s.writeUserError(w, r, err)
		return
	}
	_ = s.auth.RevokeAllSessions(id, "")
	name := id
	if target != nil {
		name = target.Username
	}
	s.recordAudit(r, a.User.Username, "user.delete", name, "success", nil)
	writeOK(w, r, map[string]any{"deleted": true})
}

func (s *Server) writeUserError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, users.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "user_not_found", "user not found", nil)
	case errors.Is(err, users.ErrConflict):
		writeError(w, r, http.StatusConflict, "user_exists", "that username already exists", nil)
	case errors.Is(err, users.ErrLastAdmin):
		writeError(w, r, http.StatusConflict, "last_admin", "at least one enabled administrator must remain", nil)
	case errors.Is(err, users.ErrInvalid):
		writeError(w, r, http.StatusBadRequest, "invalid_user", err.Error(), nil)
	default:
		s.mapError(w, r, err)
	}
}
