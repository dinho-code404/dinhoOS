package api

import (
	"errors"
	"net/http"

	"github.com/dinhoos/dinhoos/core/internal/auth"
	"github.com/dinhoos/dinhoos/core/internal/httpx"
	"github.com/dinhoos/dinhoos/core/internal/users"
)

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeOK(w, r, map[string]any{
		"status": "ok", "version": s.version, "product": "DinhoOS",
		"uptimeSeconds": int(timeSince(s.startedAt).Seconds()),
	})
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	required, err := s.auth.SetupRequired()
	if err != nil {
		s.mapError(w, r, err)
		return
	}
	resp := map[string]any{
		"setupRequired": required,
		"authenticated": false,
		"product":       "DinhoOS",
		"version":       s.version,
	}
	if !required {
		u, sess, err := s.currentSession(r)
		if err == nil {
			resp["authenticated"] = true
			resp["user"] = u.Public()
			resp["csrfToken"] = sess.CSRF
			resp["expiresAt"] = sess.ExpiresAt
		} else if !errors.Is(err, auth.ErrUnauthorized) && !errors.Is(err, auth.ErrSessionExpired) {
			s.logger.Warn("auth status session lookup failed", "error", err)
		}
	}
	writeOK(w, r, resp)
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SetupToken  string `json:"setupToken"`
		Username    string `json:"username"`
		DisplayName string `json:"displayName"`
		Password    string `json:"password"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	res, err := s.auth.Setup(r.Context(), req.SetupToken, req.Username, req.DisplayName, req.Password,
		auth.RequestMeta{IP: s.clientIP(r), UserAgent: r.UserAgent(), RequestID: httpx.RequestID(r)})
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrSetupComplete):
			writeError(w, r, http.StatusConflict, "setup_complete", "an administrator account already exists", nil)
		case errors.Is(err, auth.ErrSetupToken):
			writeError(w, r, http.StatusForbidden, "invalid_setup_token",
				"the setup token is invalid; read it from the setup token file on the server", nil)
		case errors.Is(err, users.ErrInvalid):
			writeError(w, r, http.StatusBadRequest, "invalid_account", err.Error(), nil)
		case errors.Is(err, users.ErrConflict):
			writeError(w, r, http.StatusConflict, "user_exists", "that username already exists", nil)
		default:
			s.mapError(w, r, err)
		}
		return
	}
	s.setSessionCookie(w, r, res.Token, res.ExpiresAt)
	writeOK(w, r, map[string]any{
		"user": res.User.Public(), "csrfToken": res.CSRF, "expiresAt": res.ExpiresAt,
	})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if req.Username == "" || req.Password == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "username and password are required", nil)
		return
	}
	res, err := s.auth.Login(r.Context(), req.Username, req.Password,
		auth.RequestMeta{IP: s.clientIP(r), UserAgent: r.UserAgent(), RequestID: httpx.RequestID(r)})
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrInvalidCredentials):
			writeError(w, r, http.StatusUnauthorized, "invalid_credentials", "invalid username or password", nil)
		case errors.Is(err, auth.ErrAccountDisabled):
			writeError(w, r, http.StatusForbidden, "account_disabled", "this account is disabled", nil)
		case errors.Is(err, auth.ErrLockedOut):
			writeError(w, r, http.StatusTooManyRequests, "rate_limited", err.Error(), nil)
		default:
			s.mapError(w, r, err)
		}
		return
	}
	s.setSessionCookie(w, r, res.Token, res.ExpiresAt)
	writeOK(w, r, map[string]any{
		"user": res.User.Public(), "csrfToken": res.CSRF, "expiresAt": res.ExpiresAt,
	})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request, a *authContext) {
	c, _ := r.Cookie(sessionCookie)
	if c != nil {
		_ = s.auth.Logout(r.Context(), c.Value, auth.RequestMeta{
			IP: s.clientIP(r), UserAgent: r.UserAgent(), RequestID: httpx.RequestID(r),
		})
	}
	s.clearSessionCookie(w)
	writeOK(w, r, map[string]any{"loggedOut": true})
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request, a *authContext) {
	sessions, err := s.auth.ListSessions(a.User.ID, a.Session.ID)
	if err != nil {
		s.mapError(w, r, err)
		return
	}
	type sessionView struct {
		ID        string `json:"id"`
		Current   bool   `json:"current"`
		CreatedAt any    `json:"createdAt"`
		ExpiresAt any    `json:"expiresAt"`
		LastSeen  any    `json:"lastSeen"`
		IP        string `json:"ip"`
		UserAgent string `json:"userAgent"`
	}
	out := make([]sessionView, 0, len(sessions))
	for _, sess := range sessions {
		out = append(out, sessionView{
			ID: sess.ID, Current: sess.ID == a.Session.ID,
			CreatedAt: sess.CreatedAt, ExpiresAt: sess.ExpiresAt, LastSeen: sess.LastSeen,
			IP: sess.IP, UserAgent: sess.UserAgent,
		})
	}
	writeOK(w, r, out)
}

func (s *Server) handleRevokeSession(w http.ResponseWriter, r *http.Request, a *authContext) {
	id := r.PathValue("id")
	if id == a.Session.ID {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "use logout to end the current session", nil)
		return
	}
	if err := s.auth.RevokeSession(a.User.ID, id); err != nil {
		writeError(w, r, http.StatusNotFound, "session_not_found", "session not found", nil)
		return
	}
	s.recordAudit(r, a.User.Username, "session.revoke", id, "success", nil)
	writeOK(w, r, map[string]any{"revoked": true})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request, a *authContext) {
	var req struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	err := s.auth.ChangePassword(r.Context(), a.User.ID, req.CurrentPassword, req.NewPassword,
		auth.RequestMeta{IP: s.clientIP(r), UserAgent: r.UserAgent(), RequestID: httpx.RequestID(r)})
	if err != nil {
		switch {
		case errors.Is(err, auth.ErrInvalidCredentials):
			writeError(w, r, http.StatusForbidden, "invalid_credentials", "current password is incorrect", nil)
		case errors.Is(err, users.ErrInvalid):
			writeError(w, r, http.StatusBadRequest, "weak_password", err.Error(), nil)
		default:
			s.mapError(w, r, err)
		}
		return
	}
	s.recordAudit(r, a.User.Username, "password.change", a.User.Username, "success", nil)
	// Refresh the CSRF token for the current session by returning it.
	_, sess, _ := s.currentSession(r)
	resp := map[string]any{"changed": true}
	if sess != nil {
		resp["csrfToken"] = sess.CSRF
	}
	writeOK(w, r, resp)
}
