// Package helper implements the restricted DinhoOS privileged helper.
//
// The helper runs as root but exposes only a fixed set of validated
// operations over a root:dinhoos unix socket. It never executes a shell and
// never accepts an executable path or arbitrary command from clients.
package helper

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/dinhoos/dinhoos/core/internal/platform"
	"github.com/dinhoos/dinhoos/core/internal/privileged"
	"github.com/dinhoos/dinhoos/core/internal/security"
)

// Config configures the helper.
type Config struct {
	SocketPath string
	AuditLog   string
	JobsDir    string
	UpdateDir  string
	RunDir     string
	CoreUID    int
	CoreGID    int
	Logger     *slog.Logger
	// Version is reported by ping.
	Version string
}

// Server is the helper HTTP-over-unix server.
type Server struct {
	cfg     Config
	runner  *platform.ExecRunner
	logger  *slog.Logger
	jobs    *JobManager
	auditMu sync.Mutex
	audit   *os.File
	nm      *NetworkManager
	limiter *rateLimiter
}

type connKeyType struct{}

// New creates a helper server and opens its audit log. Failure to open the
// audit log is fatal: privileged actions must never run unaudited.
func New(cfg Config) (*Server, error) {
	if cfg.SocketPath == "" || cfg.AuditLog == "" || cfg.JobsDir == "" {
		return nil, errors.New("helper: socket path, audit log and jobs directory are required")
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if err := os.MkdirAll(filepath.Dir(cfg.AuditLog), 0o750); err != nil {
		return nil, fmt.Errorf("create audit directory: %w", err)
	}
	f, err := os.OpenFile(cfg.AuditLog, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return nil, fmt.Errorf("open helper audit log: %w", err)
	}
	if err := os.MkdirAll(cfg.JobsDir, 0o750); err != nil {
		return nil, fmt.Errorf("create jobs directory: %w", err)
	}
	if cfg.UpdateDir != "" {
		if err := os.MkdirAll(cfg.UpdateDir, 0o750); err != nil {
			return nil, fmt.Errorf("create update directory: %w", err)
		}
	}
	runner := platform.NewExecRunner(
		"systemctl", "shutdown", "nmcli", "mount", "umount",
		"smartctl", "pacman", "checkupdates", "nft", "sshd", "ping", "lsblk",
	)
	runner.Timeout = 60 * time.Second

	s := &Server{
		cfg:     cfg,
		runner:  runner,
		logger:  cfg.Logger,
		audit:   f,
		jobs:    NewJobManager(cfg.JobsDir, cfg.UpdateDir, runner, cfg.Logger),
		limiter: newRateLimiter(120, time.Minute),
	}
	s.nm = NewNetworkManager(runner, cfg.Logger)
	return s, nil
}

// Close releases resources.
func (s *Server) Close() error {
	s.nm.Close()
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	if s.audit != nil {
		return s.audit.Close()
	}
	return nil
}

// ListenAndServe binds the unix socket and serves until ctx is cancelled.
func (s *Server) ListenAndServe(ctx context.Context) error {
	path := s.cfg.SocketPath
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create socket directory: %w", err)
	}
	// Remove a stale socket only if nothing is listening on it.
	if _, err := os.Stat(path); err == nil {
		conn, dialErr := net.DialTimeout("unix", path, 250*time.Millisecond)
		if dialErr == nil {
			_ = conn.Close()
			return fmt.Errorf("another helper is already listening on %s", path)
		}
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("remove stale socket: %w", err)
		}
	}
	// Restrict permissions at creation time.
	oldMask := unix.Umask(0o117) // results in 0660
	ln, err := net.Listen("unix", path)
	unix.Umask(oldMask)
	if err != nil {
		return fmt.Errorf("listen on helper socket: %w", err)
	}
	defer ln.Close()
	if os.Geteuid() == 0 {
		if err := os.Chown(path, 0, s.cfg.CoreGID); err != nil {
			return fmt.Errorf("chown helper socket: %w", err)
		}
		if err := os.Chmod(path, 0o660); err != nil {
			return fmt.Errorf("chmod helper socket: %w", err)
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/call", s.handleCall)
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      90 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			return context.WithValue(ctx, connKeyType{}, c)
		},
	}
	errCh := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()
	s.logger.Info("privileged helper listening", "socket", path, "version", s.cfg.Version)
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	case err := <-errCh:
		return err
	}
}

func (s *Server) handleCall(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		writeHelperError(w, http.StatusMethodNotAllowed, "method_not_allowed", "POST required")
		return
	}
	if !s.authorized(r) {
		writeHelperError(w, http.StatusForbidden, "forbidden", "peer is not authorized")
		return
	}
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		writeHelperError(w, http.StatusUnsupportedMediaType, "invalid_content_type", "application/json required")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var req privileged.Request
	if err := dec.Decode(&req); err != nil {
		writeHelperError(w, http.StatusBadRequest, "invalid_request", "malformed request")
		return
	}
	if req.Op == "" || len(req.Op) > 64 {
		writeHelperError(w, http.StatusBadRequest, "invalid_request", "missing operation")
		return
	}
	if !s.limiter.Allow() {
		writeHelperError(w, http.StatusTooManyRequests, "rate_limited", "too many requests")
		return
	}
	// Ping is unprivileged and used for health checks; everything else is
	// audited before execution.
	if req.Op == privileged.OpPing {
		data, _ := json.Marshal(map[string]any{"status": "ok", "version": s.cfg.Version})
		writeHelperOK(w, data)
		return
	}
	if err := s.auditRequest(r, req); err != nil {
		s.logger.Error("audit write failed; refusing privileged operation", "op", req.Op, "error", err)
		writeHelperError(w, http.StatusInternalServerError, "audit_unavailable", "audit logging failed")
		return
	}
	data, err := s.dispatch(r.Context(), r, req)
	if err != nil {
		var oe *privileged.OpError
		if errors.As(err, &oe) {
			writeHelperError(w, http.StatusBadRequest, oe.Code, oe.Message)
			return
		}
		s.logger.Error("helper operation failed", "op", req.Op, "error", err)
		writeHelperError(w, http.StatusInternalServerError, "operation_failed", err.Error())
		return
	}
	writeHelperOK(w, data)
}

func (s *Server) authorized(r *http.Request) bool {
	conn, ok := r.Context().Value(connKeyType{}).(net.Conn)
	if !ok {
		return false
	}
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return false
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return false
	}
	var cred *unix.Ucred
	var credErr error
	if err := raw.Control(func(fd uintptr) {
		cred, credErr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil {
		return false
	}
	if credErr != nil || cred == nil {
		return false
	}
	// Allow the root account (equivalent privilege) and the DinhoOS core user
	// by UID or primary/secondary group where the effective GID matches.
	return cred.Uid == 0 || int(cred.Uid) == s.cfg.CoreUID || int(cred.Gid) == s.cfg.CoreGID
}

func (s *Server) auditRequest(r *http.Request, req privileged.Request) error {
	entry := map[string]any{
		"time":      time.Now().UTC().Format(time.RFC3339Nano),
		"kind":      "helper",
		"op":        req.Op,
		"requestId": req.RequestID,
		"args":      summarizeArgs(req.Op, req.Args),
	}
	line, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	s.auditMu.Lock()
	defer s.auditMu.Unlock()
	if s.audit == nil {
		return errors.New("audit log closed")
	}
	if _, err := s.audit.Write(append(line, '\n')); err != nil {
		return err
	}
	return s.audit.Sync()
}

// summarizeArgs avoids writing secrets (there are none in the protocol) and
// bounds audit line size.
func summarizeArgs(op string, raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || len(raw) > 4096 {
		return json.RawMessage(`{"truncated":true}`)
	}
	return raw
}

func (s *Server) dispatch(ctx context.Context, r *http.Request, req privileged.Request) (json.RawMessage, error) {
	switch req.Op {
	case privileged.OpServiceList:
		return s.opServiceList(ctx)
	case privileged.OpServiceStatus:
		return s.opServiceStatus(ctx, req.Args)
	case privileged.OpServiceAction:
		return s.opServiceAction(ctx, req.Args)
	case privileged.OpPower:
		return s.opPower(ctx, req.Args, r.Header.Get("X-DinhoOS-Actor"))
	case privileged.OpNetworkStatus:
		return s.opNetworkStatus(ctx, req.Args)
	case privileged.OpNetworkApply:
		return s.opNetworkApply(ctx, req.Args)
	case privileged.OpNetworkConfirm:
		return s.opNetworkConfirm(req.Args)
	case privileged.OpDiagnose:
		return s.opDiagnose(ctx, req.Args)
	case privileged.OpStorageSmart:
		return s.opSmart(ctx, req.Args)
	case privileged.OpStorageMount:
		return s.opMount(ctx, req.Args)
	case privileged.OpStorageUnmount:
		return s.opUnmount(ctx, req.Args)
	case privileged.OpUpdateCheck:
		return s.opUpdateCheck(ctx)
	case privileged.OpUpdateApply:
		return s.opUpdateApply(ctx, req.Args)
	case privileged.OpJobGet:
		return s.opJobGet(req.Args)
	case privileged.OpJobList:
		return s.jobs.ListJSON()
	case privileged.OpFirewallStatus:
		return s.opFirewallStatus(ctx)
	case privileged.OpSSHStatus:
		return s.opSSHStatus(ctx)
	default:
		return nil, &privileged.OpError{Code: "unsupported_operation", Message: "operation is not permitted"}
	}
}

func writeHelperOK(w http.ResponseWriter, data json.RawMessage) {
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(privileged.Response{OK: true, Data: data})
}

func writeHelperError(w http.ResponseWriter, status int, code, msg string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(privileged.Response{
		OK: false, Error: &privileged.Error{Code: code, Message: msg},
	})
}

// rateLimiter is a simple per-process token bucket.
type rateLimiter struct {
	mu      sync.Mutex
	tokens  float64
	max     float64
	refill  float64
	last    time.Time
}

func newRateLimiter(perMinute int, window time.Duration) *rateLimiter {
	perSec := float64(perMinute) / window.Seconds()
	return &rateLimiter{max: float64(perMinute), tokens: float64(perMinute), refill: perSec, last: time.Now()}
}

func (l *rateLimiter) Allow() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.tokens += now.Sub(l.last).Seconds() * l.refill
	if l.tokens > l.max {
		l.tokens = l.max
	}
	l.last = now
	if l.tokens < 1 {
		return false
	}
	l.tokens--
	return true
}

// decodeArgs strictly decodes operation arguments.
func decodeArgs(raw json.RawMessage, dst any) error {
	if len(raw) == 0 {
		return errors.New("missing arguments")
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return &privileged.OpError{Code: "invalid_arguments", Message: "invalid operation arguments"}
	}
	return nil
}

// newID returns a helper-local identifier.
func newID() string { return security.NewID(8) }

// ensure io is referenced in this file's build on all platforms.
var _ = io.Discard
