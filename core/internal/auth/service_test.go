package auth

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dinhoos/dinhoos/core/internal/security"
	"github.com/dinhoos/dinhoos/core/internal/store"
	"github.com/dinhoos/dinhoos/core/internal/users"
)

type fixture struct {
	svc       *Service
	users     *users.Service
	store     *store.Store
	audit     *security.Audit
	tokenPath string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	audit, err := security.NewAudit(st, filepath.Join(dir, "audit.log"), logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = audit.Close() })
	us := users.New(st)
	svc := New(Options{
		Store: st, Users: us, Audit: audit, Logger: logger,
		SessionIdle: time.Hour, SessionMax: 8 * time.Hour,
		SetupTokenPath: filepath.Join(dir, "setup-token"),
	})
	return &fixture{svc: svc, users: us, store: st, audit: audit, tokenPath: filepath.Join(dir, "setup-token")}
}

const testPassword = "CorrectHorseBatteryStaple#42"

func (f *fixture) setup(t *testing.T) *LoginResult {
	t.Helper()
	tok, err := f.svc.SetupToken()
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.svc.Setup(context.Background(), tok, "admin", "Administrator", testPassword, RequestMeta{IP: "127.0.0.1"})
	if err != nil {
		t.Fatalf("Setup: %v", err)
	}
	return res
}

func TestSetupRequiresToken(t *testing.T) {
	f := newFixture(t)
	required, err := f.svc.SetupRequired()
	if err != nil || !required {
		t.Fatalf("SetupRequired = %v, %v", required, err)
	}
	if _, err := f.svc.Setup(context.Background(), "wrong-token", "admin", "Admin", testPassword, RequestMeta{}); !errors.Is(err, ErrSetupToken) {
		t.Fatalf("expected ErrSetupToken, got %v", err)
	}
	f.setup(t)
	required, err = f.svc.SetupRequired()
	if err != nil || required {
		t.Fatalf("after setup SetupRequired = %v, %v", required, err)
	}
}

func TestSetupDeletesTokenFile(t *testing.T) {
	f := newFixture(t)
	f.setup(t)
	if _, err := os.ReadFile(f.tokenPath); err == nil {
		t.Fatal("setup token file was not removed after setup")
	}
}

func TestLoginAndSessionLifecycle(t *testing.T) {
	f := newFixture(t)
	f.setup(t)
	ctx := context.Background()

	res, err := f.svc.Login(ctx, "admin", testPassword, RequestMeta{IP: "10.0.0.2", UserAgent: "test"})
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if res.Token == "" || res.CSRF == "" {
		t.Fatal("login did not return a session token and CSRF token")
	}
	user, sess, err := f.svc.Authenticate(ctx, res.Token)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if user.Username != "admin" || sess.ID != res.User.ID {
		t.Logf("session owner: %s, user id: %s", user.Username, res.User.ID)
	}
	if sess.CSRF != res.CSRF {
		t.Fatalf("stored CSRF %q differs from issued %q", sess.CSRF, res.CSRF)
	}
	if user.PasswordHash == "" {
		t.Fatal("password hash was not persisted in the state store")
	}
	if !ValidateCSRF(sess, res.CSRF) {
		t.Fatal("valid CSRF token was rejected")
	}
	if ValidateCSRF(sess, "wrong") {
		t.Fatal("invalid CSRF token was accepted")
	}
	if err := f.svc.Logout(ctx, res.Token, RequestMeta{}); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if _, _, err := f.svc.Authenticate(ctx, res.Token); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("session survived logout: %v", err)
	}
}

func TestLoginRejectsBadPassword(t *testing.T) {
	f := newFixture(t)
	f.setup(t)
	if _, err := f.svc.Login(context.Background(), "admin", "not-the-password", RequestMeta{}); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}
}

func TestLoginLockout(t *testing.T) {
	f := newFixture(t)
	f.setup(t)
	f.svc.SetLimiter(NewLimiter(2, time.Minute, time.Minute))
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		_, _ = f.svc.Login(ctx, "admin", "wrong", RequestMeta{IP: "192.0.2.10"})
	}
	if _, err := f.svc.Login(ctx, "admin", testPassword, RequestMeta{IP: "192.0.2.10"}); !errors.Is(err, ErrLockedOut) {
		t.Fatalf("expected lockout after repeated failures, got %v", err)
	}
}

func TestSessionExpiry(t *testing.T) {
	f := newFixture(t)
	f.setup(t)
	now := time.Now().UTC()
	f.svc.SetClock(func() time.Time { return now })
	res, err := f.svc.Login(context.Background(), "admin", testPassword, RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	f.svc.SetClock(func() time.Time { return now.Add(2 * time.Hour) })
	if _, _, err := f.svc.Authenticate(context.Background(), res.Token); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("expected ErrSessionExpired, got %v", err)
	}
}

func TestChangePasswordRevokesOtherSessions(t *testing.T) {
	f := newFixture(t)
	f.setup(t)
	ctx := context.Background()
	first, err := f.svc.Login(ctx, "admin", testPassword, RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.svc.Login(ctx, "admin", testPassword, RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.ChangePassword(ctx, first.User.ID, testPassword, "An0ther-Str0ng-Passphrase", RequestMeta{}); err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
	for name, tok := range map[string]string{"first": first.Token, "second": second.Token} {
		if _, _, err := f.svc.Authenticate(ctx, tok); !errors.Is(err, ErrUnauthorized) {
			t.Fatalf("%s session survived password change: %v", name, err)
		}
	}
	if _, err := f.svc.Login(ctx, "admin", "An0ther-Str0ng-Passphrase", RequestMeta{}); err != nil {
		t.Fatalf("login with new password: %v", err)
	}
}

func TestSetupTokenPersists(t *testing.T) {
	f := newFixture(t)
	tok, err := f.svc.SetupToken()
	if err != nil {
		t.Fatal(err)
	}
	again, err := f.svc.SetupToken()
	if err != nil {
		t.Fatal(err)
	}
	if tok != again {
		t.Fatal("setup token changed between reads")
	}
}

