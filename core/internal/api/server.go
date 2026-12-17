// Package api exposes the DinhoOS Core REST and WebSocket interface.
package api

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"strings"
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
	"github.com/dinhoos/dinhoos/core/internal/privileged"
	"github.com/dinhoos/dinhoos/core/internal/security"
	"github.com/dinhoos/dinhoos/core/internal/storage"
	"github.com/dinhoos/dinhoos/core/internal/store"
	"github.com/dinhoos/dinhoos/core/internal/system"
	"github.com/dinhoos/dinhoos/core/internal/users"
	"github.com/gorilla/websocket"
)

// Options are all server dependencies.
type Options struct {
	Config    config.Config
	Store     *store.Store
	Auth      *auth.Service
	Users     *users.Service
	Audit     *security.Audit
	Collector *monitoring.Collector
	Docker    *docker.Manager
	Storage   *storage.Service
	Network   *network.Service
	Files     *files.Manager
	Apps      *apps.Manager
	Backups   *backups.Manager
	Logs      *logs.Service
	System    *system.Service
	Helper    *privileged.Client
	Logger    *slog.Logger
	Version   string
}

// Server is the DinhoOS API server.
type Server struct {
	cfg       config.Config
	store     *store.Store
	auth      *auth.Service
	users     *users.Service
	audit     *security.Audit
	collector *monitoring.Collector
	docker    *docker.Manager
	storage   *storage.Service
	network   *network.Service
	files     *files.Manager
	apps      *apps.Manager
	backups   *backups.Manager
	logs      *logs.Service
	system    *system.Service
	helper    *privileged.Client
	logger    *slog.Logger
	version   string
	startedAt time.Time
	mux       *http.ServeMux
	upgrader  *websocket.Upgrader
	trusted   []*net.IPNet
	static    http.Handler
}

// New constructs the API server and registers routes.
func New(o Options) *Server {
	s := &Server{
		cfg: o.Config, store: o.Store, auth: o.Auth, users: o.Users, audit: o.Audit,
		collector: o.Collector, docker: o.Docker, storage: o.Storage, network: o.Network,
		files: o.Files, apps: o.Apps, backups: o.Backups, logs: o.Logs, system: o.System,
		helper: o.Helper, logger: o.Logger, version: o.Version,
		startedAt: time.Now().UTC(), mux: http.NewServeMux(),
	}
	s.upgrader = &websocket.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 4096,
		CheckOrigin: func(r *http.Request) bool {
			return s.validOrigin(r)
		},
	}
	for _, cidr := range o.Config.TrustedProxies {
		if _, n, err := net.ParseCIDR(cidr); err == nil {
			s.trusted = append(s.trusted, n)
		}
	}
	s.routes()
	return s
}

// Handler returns the middleware-wrapped HTTP handler.
func (s *Server) Handler() http.Handler {
	return s.recoverer(s.requestID(s.accessLog(s.securityHeaders(s.mux))))
}

// SetStatic mounts the built dashboard at every path that is not part of the
// API. It must be called before Handler is used.
func (s *Server) SetStatic(h http.Handler) { s.static = h }

func (s *Server) routes() {
	// Public
	s.mux.HandleFunc("GET /healthz", s.handleHealthz)
	s.mux.HandleFunc("GET /api/v1/health", s.handleHealthz)
	s.mux.HandleFunc("GET /api/v1/auth/status", s.handleAuthStatus)
	s.mux.HandleFunc("POST /api/v1/auth/setup", s.handleSetup)
	s.mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)

	// Authenticated session management
	s.protected(store.RoleViewer, "GET /api/v1/auth/sessions", s.handleListSessions)
	s.protected(store.RoleViewer, "DELETE /api/v1/auth/sessions/{id}", s.handleRevokeSession)
	s.protected(store.RoleViewer, "POST /api/v1/auth/logout", s.handleLogout)
	s.protected(store.RoleViewer, "POST /api/v1/auth/password", s.handleChangePassword)

	// System
	s.protected(store.RoleViewer, "GET /api/v1/system/info", s.handleSystemInfo)
	s.protected(store.RoleViewer, "GET /api/v1/system/metrics", s.handleMetrics)
	s.protected(store.RoleViewer, "GET /api/v1/system/history", s.handleHistory)
	s.protected(store.RoleViewer, "GET /api/v1/system/processes", s.handleProcesses)
	s.protected(store.RoleViewer, "GET /api/v1/system/health", s.handleSystemHealth)
	s.protected(store.RoleAdmin, "POST /api/v1/system/reboot", s.handleReboot)
	s.protected(store.RoleAdmin, "POST /api/v1/system/shutdown", s.handleShutdown)

	// Services
	s.protected(store.RoleViewer, "GET /api/v1/services", s.handleServices)
	s.protected(store.RoleViewer, "GET /api/v1/services/{name}", s.handleService)
	s.protected(store.RoleOperator, "POST /api/v1/services/{name}/actions/{action}", s.handleServiceAction)

	// Updates
	s.protected(store.RoleViewer, "GET /api/v1/updates", s.handleUpdates)
	s.protected(store.RoleOperator, "POST /api/v1/updates/check", s.handleUpdateCheck)
	s.protected(store.RoleAdmin, "POST /api/v1/updates/apply", s.handleUpdateApply)
	s.protected(store.RoleViewer, "GET /api/v1/updates/jobs/{id}", s.handleUpdateJob)

	// Docker
	s.protected(store.RoleViewer, "GET /api/v1/docker/containers", s.handleContainers)
	s.protected(store.RoleViewer, "GET /api/v1/docker/containers/{id}", s.handleContainer)
	s.protected(store.RoleViewer, "GET /api/v1/docker/containers/{id}/logs", s.handleContainerLogs)
	s.protected(store.RoleViewer, "GET /api/v1/docker/containers/{id}/stats", s.handleContainerStats)
	s.protected(store.RoleOperator, "POST /api/v1/docker/containers/{id}/actions/{action}", s.handleContainerAction)

	// Applications
	s.protected(store.RoleViewer, "GET /api/v1/apps", s.handleApps)
	s.protected(store.RoleViewer, "GET /api/v1/apps/{id}", s.handleApp)
	s.protected(store.RoleOperator, "POST /api/v1/apps/{id}/install", s.handleAppInstall)
	s.protected(store.RoleOperator, "POST /api/v1/apps/{id}/actions/{action}", s.handleAppAction)
	s.protected(store.RoleOperator, "POST /api/v1/apps/{id}/update", s.handleAppUpdate)
	s.protected(store.RoleAdmin, "POST /api/v1/apps/{id}/uninstall", s.handleAppUninstall)
	s.protected(store.RoleViewer, "GET /api/v1/apps/{id}/logs", s.handleAppLogs)

	// Storage
	s.protected(store.RoleViewer, "GET /api/v1/storage/disks", s.handleDisks)
	s.protected(store.RoleViewer, "GET /api/v1/storage/mounts", s.handleMounts)
	s.protected(store.RoleViewer, "GET /api/v1/storage/smart", s.handleSmart)
	s.protected(store.RoleAdmin, "POST /api/v1/storage/mount", s.handleMount)
	s.protected(store.RoleAdmin, "POST /api/v1/storage/unmount", s.handleUnmount)

	// Network
	s.protected(store.RoleViewer, "GET /api/v1/network/status", s.handleNetworkStatus)
	s.protected(store.RoleAdmin, "PUT /api/v1/network/interfaces/{name}", s.handleNetworkApply)
	s.protected(store.RoleAdmin, "POST /api/v1/network/interfaces/{name}/confirm", s.handleNetworkConfirm)
	s.protected(store.RoleOperator, "POST /api/v1/network/diagnose", s.handleNetworkDiagnose)

	// Files
	s.protected(store.RoleViewer, "GET /api/v1/files/roots", s.handleFileRoots)
	s.protected(store.RoleViewer, "GET /api/v1/files", s.handleFileList)
	s.protected(store.RoleViewer, "GET /api/v1/files/stat", s.handleFileStat)
	s.protected(store.RoleViewer, "GET /api/v1/files/download", s.handleFileDownload)
	s.protected(store.RoleViewer, "GET /api/v1/files/content", s.handleFileContent)
	s.protected(store.RoleOperator, "PUT /api/v1/files/content", s.handleFileWrite)
	s.protected(store.RoleOperator, "POST /api/v1/files/upload", s.handleFileUpload)
	s.protected(store.RoleOperator, "POST /api/v1/files/mkdir", s.handleFileMkdir)
	s.protected(store.RoleOperator, "POST /api/v1/files/rename", s.handleFileRename)
	s.protected(store.RoleOperator, "DELETE /api/v1/files", s.handleFileDelete)

	// Backups
	s.protected(store.RoleViewer, "GET /api/v1/backups", s.handleBackups)
	s.protected(store.RoleOperator, "POST /api/v1/backups", s.handleBackupCreate)
	s.protected(store.RoleViewer, "GET /api/v1/backups/schedules", s.handleBackupSchedules)
	s.protected(store.RoleOperator, "POST /api/v1/backups/schedules", s.handleBackupScheduleCreate)
	s.protected(store.RoleAdmin, "DELETE /api/v1/backups/schedules/{id}", s.handleBackupScheduleDelete)
	s.protected(store.RoleViewer, "GET /api/v1/backups/{id}", s.handleBackup)
	s.protected(store.RoleOperator, "POST /api/v1/backups/{id}/verify", s.handleBackupVerify)
	s.protected(store.RoleAdmin, "POST /api/v1/backups/{id}/restore", s.handleBackupRestore)
	s.protected(store.RoleAdmin, "DELETE /api/v1/backups/{id}", s.handleBackupDelete)

	// Logs
	s.protected(store.RoleViewer, "GET /api/v1/logs/journal", s.handleJournal)
	s.protected(store.RoleViewer, "GET /api/v1/logs/activity", s.handleActivity)
	s.protected(store.RoleAdmin, "GET /api/v1/logs/audit", s.handleAudit)
	s.protected(store.RoleViewer, "GET /api/v1/logs/docker", s.handleDockerLogs)

	// Security
	s.protected(store.RoleViewer, "GET /api/v1/security/overview", s.handleSecurityOverview)

	// Users
	s.protected(store.RoleAdmin, "GET /api/v1/users", s.handleUsers)
	s.protected(store.RoleAdmin, "POST /api/v1/users", s.handleUserCreate)
	s.protected(store.RoleAdmin, "PATCH /api/v1/users/{id}", s.handleUserUpdate)
	s.protected(store.RoleAdmin, "PUT /api/v1/users/{id}/password", s.handleUserPassword)
	s.protected(store.RoleAdmin, "DELETE /api/v1/users/{id}", s.handleUserDelete)

	// Settings
	s.protected(store.RoleViewer, "GET /api/v1/settings", s.handleSettings)
	s.protected(store.RoleAdmin, "PUT /api/v1/settings", s.handleSettingsUpdate)

	// WebSocket
	s.protected(store.RoleViewer, "GET /api/v1/ws/metrics", s.handleMetricsWS)

	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if s.static != nil && (r.Method == http.MethodGet || r.Method == http.MethodHead) &&
			!strings.HasPrefix(r.URL.Path, "/api/") {
			s.static.ServeHTTP(w, r)
			return
		}
		writeError(w, r, http.StatusNotFound, "not_found", "endpoint not found", nil)
	})
}

// Shutdown is a hook for graceful shutdown logging.
func (s *Server) Shutdown(ctx context.Context) error {
	s.logger.Info("api server stopping")
	return nil
}

func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if s.isTrustedProxy(host) {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			candidate := strings.TrimSpace(parts[0])
			if net.ParseIP(candidate) != nil {
				return candidate
			}
		}
	}
	return host
}

func (s *Server) isTrustedProxy(host string) bool {
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	for _, n := range s.trusted {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func (s *Server) requestIsHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	if s.cfg.SecureCookies {
		return true
	}
	if s.isTrustedProxy(s.clientIP(r)) && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		return true
	}
	return false
}
