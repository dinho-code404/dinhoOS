package api

import (
	"bufio"
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"runtime/debug"
	"strings"
	"time"

	"github.com/dinhoos/dinhoos/core/internal/auth"
	"github.com/dinhoos/dinhoos/core/internal/httpx"
	"github.com/dinhoos/dinhoos/core/internal/privileged"
	"github.com/dinhoos/dinhoos/core/internal/security"
	"github.com/dinhoos/dinhoos/core/internal/store"
)

const (
	sessionCookie = "dinhoos_session"
	csrfHeader    = "X-CSRF-Token"
)

type ctxKey int

const (
	ctxUser ctxKey = iota + 1
	ctxSession
)

type authContext struct {
	User    *store.User
	Session *store.Session
}

type authedHandler func(http.ResponseWriter, *http.Request, *authContext)

// protected wraps a route with session authentication, CSRF and role checks.
func (s *Server) protected(role store.Role, pattern string, fn authedHandler) {
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		user, sess, err := s.currentSession(r)
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrSessionExpired):
				writeError(w, r, http.StatusUnauthorized, "session_expired", err.Error(), nil)
			default:
				writeError(w, r, http.StatusUnauthorized, "authentication_required", "sign in to continue", nil)
			}
			return
		}
		if !user.Role.AtLeast(role) {
			writeError(w, r, http.StatusForbidden, "forbidden", "your role does not permit this action", nil)
			return
		}
		if isMutating(r.Method) && !auth.ValidateCSRF(sess, r.Header.Get(csrfHeader)) {
			writeError(w, r, http.StatusForbidden, "csrf_failed", "missing or invalid CSRF token", nil)
			return
		}
		if isMutating(r.Method) && !s.validOrigin(r) {
			writeError(w, r, http.StatusForbidden, "invalid_origin", "request origin is not allowed", nil)
			return
		}
		ctx := context.WithValue(r.Context(), ctxUser, user)
		ctx = context.WithValue(ctx, ctxSession, sess)
		fn(w, r.WithContext(ctx), &authContext{User: user, Session: sess})
	})
}

func isMutating(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	}
	return false
}

func (s *Server) currentSession(r *http.Request) (*store.User, *store.Session, error) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return nil, nil, auth.ErrUnauthorized
	}
	return s.auth.Authenticate(r.Context(), c.Value)
}

func (s *Server) validOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // non-browser client or same-origin GET without Origin
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	if s.cfg.Dev {
		// The Vite dev server proxies API requests.
		if u.Host == "127.0.0.1:5173" || u.Host == "localhost:5173" {
			return true
		}
	}
	return false
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.requestIsHTTPS(r),
		SameSite: http.SameSiteStrictMode,
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", HttpOnly: true,
		Secure: true, SameSite: http.SameSiteStrictMode, MaxAge: -1, Expires: time.Unix(1, 0),
	})
}

func (s *Server) requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.Header.Get("X-Request-ID"))
		if id == "" || len(id) > 64 || !validRequestID(id) {
			id = newRequestID()
		}
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(httpx.WithRequestID(r.Context(), id)))
	})
}

func validRequestID(s string) bool {
	for _, r := range s {
		if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') &&
			!(r >= '0' && r <= '9') && r != '-' && r != '_' && r != '.' {
			return false
		}
	}
	return true
}

func newRequestID() string { return security.NewID(8) }

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				stack := debug.Stack()
				if len(stack) > 4096 {
					stack = stack[:4096]
				}
				s.logger.Error("panic recovered", "panic", rec, "path", r.URL.Path, "stack", string(stack))
				writeError(w, r, http.StatusInternalServerError, "internal_error", "the server could not complete the request", nil)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(ww, r)
		user := ""
		if u, ok := r.Context().Value(ctxUser).(*store.User); ok {
			user = u.Username
		}
		s.logger.Info("request",
			"method", r.Method, "path", r.URL.Path, "status", ww.status,
			"durationMs", time.Since(start).Milliseconds(),
			"ip", s.clientIP(r), "user", user, "requestId", httpx.RequestID(r))
	})
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/healthz" {
			h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
			h.Set("Cache-Control", "no-store")
		} else {
			// The dashboard is a self-hosted SPA: no third-party origins.
			h.Set("Content-Security-Policy",
				"default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; "+
					"img-src 'self' data:; font-src 'self'; connect-src 'self'; "+
					"frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		}
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (w *statusWriter) WriteHeader(code int) {
	if w.wrote {
		return
	}
	w.status = code
	w.wrote = true
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("response writer does not support hijacking")
	}
	return hj.Hijack()
}

// unwrapWriter exposes the original writer when needed.
func unwrapWriter(w http.ResponseWriter) http.ResponseWriter {
	if sw, ok := w.(*statusWriter); ok {
		return sw.ResponseWriter
	}
	return w
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// mapError converts domain errors into safe HTTP responses.
func (s *Server) mapError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, privileged.ErrUnavailable):
		writeError(w, r, http.StatusServiceUnavailable, "helper_unavailable",
			"the privileged helper is unavailable; check dinhoos-helper.service", nil)
	case errors.Is(err, context.DeadlineExceeded):
		writeError(w, r, http.StatusGatewayTimeout, "timeout", "the operation timed out", nil)
	default:
		s.logger.Error("request failed", "path", r.URL.Path, "error", err, "requestId", httpx.RequestID(r))
		writeError(w, r, http.StatusInternalServerError, "internal_error", "the operation could not be completed", nil)
	}
}
