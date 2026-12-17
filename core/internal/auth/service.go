// Package auth implements authentication, sessions, CSRF tokens and login
// throttling for the DinhoOS dashboard.
package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dinhoos/dinhoos/core/internal/security"
	"github.com/dinhoos/dinhoos/core/internal/store"
	"github.com/dinhoos/dinhoos/core/internal/users"
)

// Errors returned to API handlers.
var (
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrAccountDisabled    = errors.New("account is disabled")
	ErrSetupComplete      = errors.New("administrator account already exists")
	ErrSetupToken         = errors.New("invalid setup token")
	ErrUnauthorized       = errors.New("authentication required")
	ErrSessionExpired     = errors.New("session expired")
	ErrLockedOut          = errors.New("too many failed attempts")
	ErrCSRF               = errors.New("invalid CSRF token")
)

// Auditor receives security events. Implemented by security.Audit.
type Auditor interface {
	Record(ctx context.Context, e store.AuditEvent) error
}

// Service is the authentication service.
type Service struct {
	store     *store.Store
	users     *users.Service
	audit     Auditor
	logger    *slog.Logger
	idleTTL   time.Duration
	maxTTL    time.Duration
	setupPath string
	limiter   *Limiter
	now       func() time.Time
}

// Options configures the auth service.
type Options struct {
	Store          *store.Store
	Users          *users.Service
	Audit          Auditor
	Logger         *slog.Logger
	SessionIdle    time.Duration
	SessionMax     time.Duration
	SetupTokenPath string
}

// New creates an authentication service.
func New(o Options) *Service {
	if o.SessionIdle <= 0 {
		o.SessionIdle = 12 * time.Hour
	}
	if o.SessionMax <= 0 {
		o.SessionMax = 7 * 24 * time.Hour
	}
	return &Service{
		store:     o.Store,
		users:     o.Users,
		audit:     o.Audit,
		logger:    o.Logger,
		idleTTL:   o.SessionIdle,
		maxTTL:    o.SessionMax,
		setupPath: o.SetupTokenPath,
		limiter:   NewLimiter(5, 15*time.Minute, 15*time.Minute),
		now:       func() time.Time { return time.Now().UTC() },
	}
}

// SetClock overrides the clock for tests.
func (s *Service) SetClock(fn func() time.Time) { s.now = fn }

// SetLimiter overrides the limiter for tests.
func (s *Service) SetLimiter(l *Limiter) { s.limiter = l }

// SetupRequired reports whether no dashboard account exists yet.
func (s *Service) SetupRequired() (bool, error) {
	n, err := s.users.Count()
	return n == 0, err
}

// SetupToken returns the one-time setup token, generating it if necessary.
// The token file is mode 0600; display it to the local administrator only.
func (s *Service) SetupToken() (string, error) {
	data, err := os.ReadFile(s.setupPath)
	if err == nil {
		tok := strings.TrimSpace(string(data))
		if len(tok) >= 32 {
			return tok, nil
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("read setup token: %w", err)
	}
	tok, err := security.RandomToken(32)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(s.setupPath), 0o750); err != nil {
		return "", err
	}
	if err := os.WriteFile(s.setupPath, []byte(tok+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("write setup token: %w", err)
	}
	return tok, nil
}

// LoginResult is returned on successful setup or login.
type LoginResult struct {
	User      *store.User `json:"user"`
	Token     string      `json:"-"`
	CSRF      string      `json:"csrfToken"`
	ExpiresAt time.Time   `json:"expiresAt"`
}

// RequestMeta carries client context for auditing.
type RequestMeta struct {
	IP        string
	UserAgent string
	RequestID string
}

// Setup creates the first administrator. It requires the one-time token and
// deletes it on success.
func (s *Service) Setup(ctx context.Context, setupToken, username, displayName, password string, meta RequestMeta) (*LoginResult, error) {
	required, err := s.SetupRequired()
	if err != nil {
		return nil, err
	}
	if !required {
		return nil, ErrSetupComplete
	}
	expected, err := s.SetupToken()
	if err != nil {
		return nil, fmt.Errorf("setup token unavailable: %w", err)
	}
	if !security.ConstantTimeEqual(strings.TrimSpace(setupToken), expected) {
		s.record(ctx, "setup", "admin", "failure", meta, map[string]any{"reason": "invalid token"})
		return nil, ErrSetupToken
	}
	u, err := s.users.Create(username, displayName, store.RoleAdmin, password)
	if err != nil {
		s.record(ctx, "setup", username, "failure", meta, map[string]any{"reason": "invalid account data"})
		return nil, err
	}
	// The one-time token must not survive successful setup.
	if err := os.Remove(s.setupPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.logger.Warn("could not remove setup token", "error", err)
	}
	res, err := s.startSession(u, meta)
	if err != nil {
		return nil, err
	}
	s.record(ctx, "setup", u.Username, "success", meta, nil)
	return res, nil
}

// Login verifies credentials and creates a new session.
func (s *Service) Login(ctx context.Context, username, password string, meta RequestMeta) (*LoginResult, error) {
	username = strings.ToLower(strings.TrimSpace(username))
	ipKey := "ip:" + meta.IP
	userKey := "user:" + username
	if ok, retry := s.limiter.Allow(ipKey); !ok {
		s.record(ctx, "login", username, "failure", meta, map[string]any{"reason": "rate limited"})
		return nil, fmt.Errorf("%w after %s", ErrLockedOut, retry.Round(time.Second))
	}
	if ok, retry := s.limiter.Allow(userKey); !ok {
		s.record(ctx, "login", username, "failure", meta, map[string]any{"reason": "account temporarily locked"})
		return nil, fmt.Errorf("%w after %s", ErrLockedOut, retry.Round(time.Second))
	}

	u, err := s.users.GetByUsername(username)
	if err != nil {
		if errors.Is(err, users.ErrNotFound) {
			security.DummyVerify(password)
			s.limiter.Fail(ipKey)
			s.limiter.Fail(userKey)
			s.record(ctx, "login", username, "failure", meta, map[string]any{"reason": "unknown user"})
			return nil, ErrInvalidCredentials
		}
		return nil, err
	}
	ok, err := security.VerifyPassword(u.PasswordHash, password)
	if err != nil {
		s.logger.Error("stored password hash is invalid", "user", u.Username, "error", err)
		return nil, fmt.Errorf("password verification failed: %w", err)
	}
	if !ok {
		s.limiter.Fail(ipKey)
		s.limiter.Fail(userKey)
		s.record(ctx, "login", username, "failure", meta, map[string]any{"reason": "wrong password"})
		return nil, ErrInvalidCredentials
	}
	if u.Disabled {
		s.record(ctx, "login", username, "failure", meta, map[string]any{"reason": "disabled account"})
		return nil, ErrAccountDisabled
	}
	s.limiter.Success(ipKey)
	s.limiter.Success(userKey)
	if err := s.users.TouchLogin(u.ID); err != nil {
		s.logger.Warn("failed to update last login", "error", err)
	}
	res, err := s.startSession(u, meta)
	if err != nil {
		return nil, err
	}
	s.record(ctx, "login", username, "success", meta, nil)
	return res, nil
}

func (s *Service) startSession(u *store.User, meta RequestMeta) (*LoginResult, error) {
	token, err := security.RandomToken(32)
	if err != nil {
		return nil, err
	}
	csrf, err := security.RandomToken(24)
	if err != nil {
		return nil, err
	}
	now := s.now()
	sess := &store.Session{
		ID:        security.NewID(8),
		UserID:    u.ID,
		TokenHash: hashToken(token),
		CSRF:      csrf,
		CreatedAt: now,
		ExpiresAt: now.Add(s.idleTTL),
		LastSeen:  now,
		IP:        truncate(meta.IP, 64),
		UserAgent: truncate(meta.UserAgent, 256),
	}
	if err := s.store.Put(store.BucketSessions, sess.TokenHash, sess); err != nil {
		return nil, fmt.Errorf("store session: %w", err)
	}
	// Bound the number of sessions per user (keep the 20 newest).
	s.enforceSessionLimit(u.ID, 20)
	return &LoginResult{User: u, Token: token, CSRF: csrf, ExpiresAt: sess.ExpiresAt}, nil
}

// Authenticate validates a session token and returns the user and session.
func (s *Service) Authenticate(ctx context.Context, token string) (*store.User, *store.Session, error) {
	if token == "" {
		return nil, nil, ErrUnauthorized
	}
	key := hashToken(token)
	var sess store.Session
	found, err := s.store.Get(store.BucketSessions, key, &sess)
	if err != nil {
		return nil, nil, err
	}
	now := s.now()
	if !found {
		return nil, nil, ErrUnauthorized
	}
	if now.After(sess.ExpiresAt) || now.After(sess.CreatedAt.Add(s.maxTTL)) {
		_ = s.store.Delete(store.BucketSessions, key)
		return nil, nil, ErrSessionExpired
	}
	u, err := s.users.Get(sess.UserID)
	if err != nil {
		_ = s.store.Delete(store.BucketSessions, key)
		if errors.Is(err, users.ErrNotFound) {
			return nil, nil, ErrUnauthorized
		}
		return nil, nil, err
	}
	if u.Disabled {
		_ = s.store.Delete(store.BucketSessions, key)
		return nil, nil, ErrAccountDisabled
	}
	if now.Sub(sess.LastSeen) > time.Minute {
		sess.LastSeen = now
		// Slide idle expiry but never beyond the absolute maximum.
		newExpiry := now.Add(s.idleTTL)
		maxExpiry := sess.CreatedAt.Add(s.maxTTL)
		if newExpiry.After(maxExpiry) {
			newExpiry = maxExpiry
		}
		sess.ExpiresAt = newExpiry
		if err := s.store.Put(store.BucketSessions, key, &sess); err != nil {
			s.logger.Warn("failed to refresh session", "error", err)
		}
	}
	return u, &sess, nil
}

// Logout deletes a session.
func (s *Service) Logout(ctx context.Context, token string, meta RequestMeta) error {
	if token == "" {
		return nil
	}
	key := hashToken(token)
	_ = s.store.Delete(store.BucketSessions, key)
	s.record(ctx, "logout", "", "success", meta, nil)
	return nil
}

// ValidateCSRF compares the header value against the session token.
func ValidateCSRF(sess *store.Session, provided string) bool {
	if sess == nil || sess.CSRF == "" || provided == "" {
		return false
	}
	return security.ConstantTimeEqual(sess.CSRF, provided)
}

// ListSessions returns active sessions for a user, marking the current one.
func (s *Service) ListSessions(userID, currentID string) ([]store.Session, error) {
	var out []store.Session
	now := s.now()
	err := s.store.ForEach(store.BucketSessions, func(k string, raw []byte) error {
		var sess store.Session
		if err := decodeSession(raw, &sess); err != nil {
			return nil // skip corrupt records
		}
		if sess.UserID != userID {
			return nil
		}
		if now.After(sess.ExpiresAt) {
			_ = s.store.Delete(store.BucketSessions, k)
			return nil
		}
		out = append(out, sess)
		return nil
	})
	_ = currentID
	return out, err
}

// RevokeSession deletes one session belonging to userID.
func (s *Service) RevokeSession(userID, sessionID string) error {
	var target string
	err := s.store.ForEach(store.BucketSessions, func(k string, raw []byte) error {
		var sess store.Session
		if err := decodeSession(raw, &sess); err != nil {
			return nil
		}
		if sess.UserID == userID && sess.ID == sessionID {
			target = k
		}
		return nil
	})
	if err != nil {
		return err
	}
	if target == "" {
		return ErrUnauthorized
	}
	return s.store.Delete(store.BucketSessions, target)
}

// RevokeAllSessions removes every session for a user except exceptSessionID.
func (s *Service) RevokeAllSessions(userID, exceptSessionID string) error {
	var keys []string
	err := s.store.ForEach(store.BucketSessions, func(k string, raw []byte) error {
		var sess store.Session
		if err := decodeSession(raw, &sess); err != nil {
			return nil
		}
		if sess.UserID == userID && sess.ID != exceptSessionID {
			keys = append(keys, k)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, k := range keys {
		if err := s.store.Delete(store.BucketSessions, k); err != nil {
			return err
		}
	}
	return nil
}

// Prune removes expired sessions and stale limiter entries.
func (s *Service) Prune() {
	now := s.now()
	var keys []string
	_ = s.store.ForEach(store.BucketSessions, func(k string, raw []byte) error {
		var sess store.Session
		if err := decodeSession(raw, &sess); err != nil {
			keys = append(keys, k)
			return nil
		}
		if now.After(sess.ExpiresAt) || now.After(sess.CreatedAt.Add(s.maxTTL)) {
			keys = append(keys, k)
		}
		return nil
	})
	for _, k := range keys {
		_ = s.store.Delete(store.BucketSessions, k)
	}
	s.limiter.Cleanup()
}

func (s *Service) enforceSessionLimit(userID string, max int) {
	type item struct {
		key      string
		created  time.Time
	}
	var items []item
	_ = s.store.ForEach(store.BucketSessions, func(k string, raw []byte) error {
		var sess store.Session
		if err := decodeSession(raw, &sess); err != nil {
			return nil
		}
		if sess.UserID == userID {
			items = append(items, item{key: k, created: sess.CreatedAt})
		}
		return nil
	})
	if len(items) <= max {
		return
	}
	// Delete the oldest sessions.
	for i := 0; i < len(items)-max; i++ {
		oldest := i
		for j := i + 1; j < len(items); j++ {
			if items[j].created.Before(items[oldest].created) {
				oldest = j
			}
		}
		items[i], items[oldest] = items[oldest], items[i]
		_ = s.store.Delete(store.BucketSessions, items[i].key)
	}
}

func (s *Service) record(ctx context.Context, action, target, result string, meta RequestMeta, detail map[string]any) {
	if s.audit == nil {
		return
	}
	e := store.AuditEvent{
		Actor:     target,
		Action:    action,
		Target:    target,
		Result:    result,
		IP:        meta.IP,
		RequestID: meta.RequestID,
		Detail:    detail,
	}
	if err := s.audit.Record(ctx, e); err != nil {
		s.logger.Error("audit write failed", "action", action, "error", err)
	}
}

// ChangePassword verifies the current password, sets a new one and revokes
// every other session.
func (s *Service) ChangePassword(ctx context.Context, userID, current, newPassword string, meta RequestMeta) error {
	u, err := s.users.Get(userID)
	if err != nil {
		return err
	}
	ok, err := security.VerifyPassword(u.PasswordHash, current)
	if err != nil {
		return err
	}
	if !ok {
		s.record(ctx, "password.change", u.Username, "failure", meta, map[string]any{"reason": "wrong current password"})
		return ErrInvalidCredentials
	}
	if err := s.users.SetPassword(userID, newPassword); err != nil {
		return err
	}
	if err := s.RevokeAllSessions(userID, ""); err != nil {
		s.logger.Warn("failed to revoke sessions after password change", "error", err)
	}
	s.record(ctx, "password.change", u.Username, "success", meta, nil)
	return nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func decodeSession(raw []byte, dst *store.Session) error {
	return jsonUnmarshal(raw, dst)
}
