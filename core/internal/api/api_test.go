package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dinhoos/dinhoos/core/internal/apps"
	"github.com/dinhoos/dinhoos/core/internal/auth"
	"github.com/dinhoos/dinhoos/core/internal/backups"
	"github.com/dinhoos/dinhoos/core/internal/config"
	"github.com/dinhoos/dinhoos/core/internal/docker"
	"github.com/dinhoos/dinhoos/core/internal/files"
	"github.com/dinhoos/dinhoos/core/internal/logs"
	"github.com/dinhoos/dinhoos/core/internal/monitoring"
	"github.com/dinhoos/dinhoos/core/internal/network"
	"github.com/dinhoos/dinhoos/core/internal/platform"
	"github.com/dinhoos/dinhoos/core/internal/privileged"
	"github.com/dinhoos/dinhoos/core/internal/security"
	"github.com/dinhoos/dinhoos/core/internal/storage"
	"github.com/dinhoos/dinhoos/core/internal/store"
	"github.com/dinhoos/dinhoos/core/internal/system"
	"github.com/dinhoos/dinhoos/core/internal/users"
)

const (
	adminPassword  = "CorrectHorseBatteryStaple#42"
	viewerPassword = "Dashboard-View3r-Passw0rd"
)

type testServer struct {
	ts      *httptest.Server
	client  *http.Client
	authSvc *auth.Service
	cfg     config.Config
}

func newTestServer(t *testing.T) *testServer {
	t.Helper()
	base := t.TempDir()
	cfg := config.DevDefaults()
	cfg.DataDir = filepath.Join(base, "data")
	cfg.StateFile = filepath.Join(base, "data", "state.db")
	cfg.AppsDir = filepath.Join(base, "data", "apps")
	cfg.CatalogDir = filepath.Join(base, "catalog")
	cfg.WebRoot = filepath.Join(base, "web")
	cfg.HelperSocket = filepath.Join(base, "helper.sock")
	cfg.SetupTokenFile = filepath.Join(base, "setup-token")
	cfg.AuditLogFile = filepath.Join(base, "audit.log")
	cfg.FileRoots = []string{filepath.Join(base, "files")}
	cfg.BackupDestinations = []string{filepath.Join(base, "backups")}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(cfg.StateFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	audit, err := security.NewAudit(st, cfg.AuditLogFile, logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = audit.Close() })
	userSvc := users.New(st)
	authSvc := auth.New(auth.Options{
		Store: st, Users: userSvc, Audit: audit, Logger: logger,
		SessionIdle: time.Hour, SessionMax: 8 * time.Hour, SetupTokenPath: cfg.SetupTokenFile,
	})
	collector := monitoring.NewCollector(logger, time.Hour, nil)
	runner := platform.NewExecRunner("docker", "systemctl", "journalctl", "ip", "ss")
	helper := privileged.NewClient(cfg.HelperSocket)
	dockerMgr := docker.New(runner, logger)
	filesMgr, err := files.New(cfg.FileRoots)
	if err != nil {
		t.Fatal(err)
	}
	server := New(Options{
		Config: cfg, Store: st, Auth: authSvc, Users: userSvc, Audit: audit,
		Collector: collector,
		Docker:    dockerMgr,
		Storage:   storage.New(runner, helper, logger),
		Network:   network.New(runner, helper, logger),
		Files:     filesMgr,
		Apps:      apps.New(apps.Options{Store: st, Config: cfg, Docker: dockerMgr, Audit: audit, Logger: logger}),
		Backups:   backups.New(cfg, st, audit, logger),
		Logs:      logs.New(runner, audit, logger),
		System:    system.New(runner, helper, st, logger, "test", nil),
		Helper:    helper,
		Logger:    logger,
		Version:   "test",
	})
	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &testServer{ts: ts, client: &http.Client{Jar: jar, Timeout: 10 * time.Second}, authSvc: authSvc, cfg: cfg}
}

type envelope struct {
	Data json.RawMessage `json:"data"`
}

type apiError struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (ts *testServer) do(t *testing.T, method, path string, body any, headers map[string]string) (int, []byte, http.Header) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(method, ts.ts.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := ts.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, data, resp.Header
}

func (ts *testServer) setupAdmin(t *testing.T) {
	t.Helper()
	tok, err := ts.authSvc.SetupToken()
	if err != nil {
		t.Fatal(err)
	}
	status, body, _ := ts.do(t, http.MethodPost, "/api/v1/auth/setup", map[string]string{
		"setupToken": tok, "username": "admin", "displayName": "Administrator", "password": adminPassword,
	}, nil)
	if status != http.StatusOK {
		t.Fatalf("setup status = %d: %s", status, body)
	}
}

func TestHealthIsPublic(t *testing.T) {
	ts := newTestServer(t)
	status, body, header := ts.do(t, http.MethodGet, "/healthz", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("health status = %d: %s", status, body)
	}
	if header.Get("X-Request-ID") == "" {
		t.Fatal("response is missing X-Request-ID")
	}
	var env struct {
		Data struct {
			Status  string `json:"status"`
			Product string `json:"product"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatal(err)
	}
	if env.Data.Status != "ok" || env.Data.Product != "DinhoOS" {
		t.Fatalf("unexpected health payload: %s", body)
	}
	if !strings.HasPrefix(header.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Fatalf("API CSP = %q", header.Get("Content-Security-Policy"))
	}
}

func TestProtectedEndpointsRequireAuthentication(t *testing.T) {
	ts := newTestServer(t)
	for _, path := range []string{"/api/v1/apps", "/api/v1/system/info", "/api/v1/users", "/api/v1/settings"} {
		status, body, _ := ts.do(t, http.MethodGet, path, nil, nil)
		if status != http.StatusUnauthorized {
			t.Fatalf("%s status = %d: %s", path, status, body)
		}
		var e apiError
		if err := json.Unmarshal(body, &e); err != nil || e.Error.Code != "authentication_required" {
			t.Fatalf("%s error payload = %s", path, body)
		}
	}
}

func TestSetupLoginCSRFAndLogout(t *testing.T) {
	ts := newTestServer(t)
	tok, err := ts.authSvc.SetupToken()
	if err != nil {
		t.Fatal(err)
	}
	status, body, _ := ts.do(t, http.MethodPost, "/api/v1/auth/setup", map[string]string{
		"setupToken": "wrong-token", "username": "admin", "displayName": "Admin", "password": adminPassword,
	}, nil)
	if status != http.StatusForbidden {
		t.Fatalf("setup with wrong token status = %d: %s", status, body)
	}
	status, body, _ = ts.do(t, http.MethodPost, "/api/v1/auth/setup", map[string]string{
		"setupToken": tok, "username": "admin", "displayName": "Admin", "password": adminPassword,
	}, nil)
	if status != http.StatusOK {
		t.Fatalf("setup status = %d: %s", status, body)
	}
	var setupEnv struct {
		Data struct {
			CSRF string `json:"csrfToken"`
			User struct {
				Username     string `json:"username"`
				PasswordHash string `json:"passwordHash"`
			} `json:"user"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &setupEnv); err != nil {
		t.Fatal(err)
	}
	if setupEnv.Data.CSRF == "" {
		t.Fatal("setup did not return a CSRF token")
	}
	if setupEnv.Data.User.PasswordHash != "" {
		t.Fatal("setup response leaked a password hash")
	}

	// Second setup attempt must be rejected.
	status, _, _ = ts.do(t, http.MethodPost, "/api/v1/auth/setup", map[string]string{
		"setupToken": tok, "username": "other", "displayName": "Other", "password": adminPassword,
	}, nil)
	if status != http.StatusConflict {
		t.Fatalf("repeat setup status = %d", status)
	}

	status, body, _ = ts.do(t, http.MethodGet, "/api/v1/auth/status", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("status = %d: %s", status, body)
	}
	var authEnv struct {
		Data struct {
			Authenticated bool   `json:"authenticated"`
			CSRF          string `json:"csrfToken"`
			SetupRequired bool   `json:"setupRequired"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &authEnv); err != nil {
		t.Fatal(err)
	}
	if !authEnv.Data.Authenticated || authEnv.Data.SetupRequired || authEnv.Data.CSRF == "" {
		t.Fatalf("unexpected auth status: %s", body)
	}

	// Mutating calls without CSRF are rejected.
	status, body, _ = ts.do(t, http.MethodPut, "/api/v1/settings", map[string]any{"loginBanner": "x", "backupKeep": 5}, nil)
	if status != http.StatusForbidden {
		t.Fatalf("settings without CSRF status = %d: %s", status, body)
	}
	var e apiError
	if err := json.Unmarshal(body, &e); err != nil || e.Error.Code != "csrf_failed" {
		t.Fatalf("expected csrf_failed, got %s", body)
	}

	// Cross-origin mutation is rejected even with a valid CSRF token.
	status, body, _ = ts.do(t, http.MethodPut, "/api/v1/settings",
		map[string]any{"loginBanner": "x", "backupKeep": 5},
		map[string]string{csrfHeader: authEnv.Data.CSRF, "Origin": "https://evil.example"})
	if status != http.StatusForbidden {
		t.Fatalf("cross-origin mutation status = %d: %s", status, body)
	}

	status, body, _ = ts.do(t, http.MethodPut, "/api/v1/settings",
		map[string]any{"loginBanner": "Welcome", "backupKeep": 7},
		map[string]string{csrfHeader: authEnv.Data.CSRF})
	if status != http.StatusOK {
		t.Fatalf("settings with CSRF status = %d: %s", status, body)
	}

	status, body, _ = ts.do(t, http.MethodPost, "/api/v1/auth/logout", map[string]any{}, map[string]string{csrfHeader: authEnv.Data.CSRF})
	if status != http.StatusOK {
		t.Fatalf("logout status = %d: %s", status, body)
	}
	status, _, _ = ts.do(t, http.MethodGet, "/api/v1/system/info", nil, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("system info after logout status = %d", status)
	}

	// Login again with the stored credentials.
	status, body, _ = ts.do(t, http.MethodPost, "/api/v1/auth/login",
		map[string]string{"username": "admin", "password": adminPassword}, nil)
	if status != http.StatusOK {
		t.Fatalf("login status = %d: %s", status, body)
	}
	status, body, _ = ts.do(t, http.MethodPost, "/api/v1/auth/login",
		map[string]string{"username": "admin", "password": "wrong"}, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("bad login status = %d: %s", status, body)
	}
}

func TestRoleBasedAccessControl(t *testing.T) {
	ts := newTestServer(t)
	ts.setupAdmin(t)
	csrf := ts.getCSRF(t)
	status, body, _ := ts.do(t, http.MethodPost, "/api/v1/users", map[string]any{
		"username": "viewer", "displayName": "Viewer", "role": "viewer", "password": viewerPassword,
	}, map[string]string{csrfHeader: csrf})
	if status != http.StatusCreated {
		t.Fatalf("create viewer status = %d: %s", status, body)
	}
	if strings.Contains(string(body), "passwordHash") && strings.Contains(string(body), "$argon2id$") {
		t.Fatalf("user create response leaked a password hash: %s", body)
	}

	// Log in as the viewer in a fresh client.
	jar, _ := cookiejar.New(nil)
	viewer := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	login, err := json.Marshal(map[string]string{"username": "viewer", "password": viewerPassword})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := viewer.Post(ts.ts.URL+"/api/v1/auth/login", "application/json", bytes.NewReader(login))
	if err != nil {
		t.Fatal(err)
	}
	var loginEnv struct {
		Data struct {
			CSRF string `json:"csrfToken"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&loginEnv)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || loginEnv.Data.CSRF == "" {
		t.Fatalf("viewer login failed: %d", resp.StatusCode)
	}

	// Viewers can read.
	resp, err = viewer.Get(ts.ts.URL + "/api/v1/apps")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("viewer GET apps status = %d", resp.StatusCode)
	}

	// Viewers cannot install applications or manage users.
	req, _ := http.NewRequest(http.MethodPost, ts.ts.URL+"/api/v1/apps/demo/install", bytes.NewReader([]byte(`{}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(csrfHeader, loginEnv.Data.CSRF)
	resp, err = viewer.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer install status = %d", resp.StatusCode)
	}
	req, _ = http.NewRequest(http.MethodGet, ts.ts.URL+"/api/v1/users", nil)
	resp, err = viewer.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer users status = %d", resp.StatusCode)
	}
}

func TestFileTraversalRejected(t *testing.T) {
	ts := newTestServer(t)
	ts.setupAdmin(t)
	status, body, _ := ts.do(t, http.MethodGet, "/api/v1/files?path=/etc/passwd", nil, nil)
	if status != http.StatusForbidden {
		t.Fatalf("traversal status = %d: %s", status, body)
	}
}

func (ts *testServer) getCSRF(t *testing.T) string {
	t.Helper()
	status, body, _ := ts.do(t, http.MethodGet, "/api/v1/auth/status", nil, nil)
	if status != http.StatusOK {
		t.Fatalf("auth status = %d: %s", status, body)
	}
	var env struct {
		Data struct {
			CSRF string `json:"csrfToken"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatal(err)
	}
	if env.Data.CSRF == "" {
		t.Fatal("no CSRF token in auth status")
	}
	return env.Data.CSRF
}
