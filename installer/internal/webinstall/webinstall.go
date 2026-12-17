// Package webinstall serves the browser-based DinhoOS installer wizard.
//
// The server binds to the address given by the operator (loopback by
// default) and talks to the same installer core as the CLI: every value
// shown in the wizard is either read from the running system (hardware,
// disks, network interfaces, locales, timezones) or turned into a real
// installer.Config. There is no simulated detection and no installation
// without the explicit ERASE confirmation phrase.
package webinstall

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/dinhoos/dinhoos/installer/internal/installer"
)

// Options configures the web installer server.
type Options struct {
	Addr    string
	WebRoot string
	Payload string
	// DryRun runs the installer with DryRunner: commands are printed to the
	// progress log but no disk is touched.
	DryRun bool
	// Defaults supplies payload directory, mount root and swap size from
	// the CLI flags; the wizard overrides the per-install choices.
	Defaults installer.Config
	// Reboot, when nil, executes "systemctl reboot". Tests inject a stub.
	Reboot func(ctx context.Context) error
}

// Server is the web installer HTTP server.
type Server struct {
	opts    Options
	mux     *http.ServeMux
	mu      sync.Mutex
	state   string // idle | running | done | error
	lines   []string
	errText string
}

const maxLogLines = 600

// New builds a Server. WebRoot must contain the built web UI.
func New(opts Options) (*Server, error) {
	if opts.WebRoot == "" {
		return nil, errors.New("web root directory is required")
	}
	info, err := os.Stat(opts.WebRoot)
	if err != nil {
		return nil, fmt.Errorf("web root %s: %w (build the frontend first, or pass --web-root)", opts.WebRoot, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("web root %s is not a directory", opts.WebRoot)
	}
	if _, err := os.Stat(filepath.Join(opts.WebRoot, "index.html")); err != nil {
		return nil, fmt.Errorf("web root %s has no index.html: %w", opts.WebRoot, err)
	}
	if opts.Payload == "" {
		opts.Payload = "/usr/share/dinhoos/install/payload"
	}
	s := &Server{opts: opts, state: "idle"}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/hardware", s.handleHardware)
	mux.HandleFunc("GET /api/disks", s.handleDisks)
	mux.HandleFunc("GET /api/network", s.handleNetwork)
	mux.HandleFunc("GET /api/locales", s.handleLocales)
	mux.HandleFunc("GET /api/timezones", s.handleTimezones)
	mux.HandleFunc("GET /api/options", s.handleOptions)
	mux.HandleFunc("POST /api/validate", s.handleValidate)
	mux.HandleFunc("POST /api/install", s.handleInstall)
	mux.HandleFunc("GET /api/install/status", s.handleStatus)
	mux.HandleFunc("POST /api/reboot", s.handleReboot)
	mux.HandleFunc("/", s.handleStatic)
	s.mux = mux
	return s, nil
}

// Serve blocks serving the wizard until the process is killed.
func (s *Server) Serve() error {
	addr := s.opts.Addr
	if addr == "" {
		addr = "127.0.0.1:8081"
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           s.cors(s.mux),
		ReadHeaderTimeout: 10 * time.Second,
	}
	return srv.ListenAndServe()
}

// Handler returns the HTTP handler (used by tests).
func (s *Server) Handler() http.Handler { return s.cors(s.mux) }

func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if strings.HasPrefix(origin, "http://localhost:") || strings.HasPrefix(origin, "http://127.0.0.1:") {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		http.NotFound(w, r)
		return
	}
	clean := filepath.Clean("/" + r.URL.Path)
	full := filepath.Join(s.opts.WebRoot, clean)
	// Stay inside the web root, then fall back to index.html for SPA routes
	// such as /install.
	if rel, err := filepath.Rel(s.opts.WebRoot, full); err == nil && !strings.HasPrefix(rel, "..") {
		if info, err := os.Stat(full); err == nil && !info.IsDir() {
			http.ServeFile(w, r, full)
			return
		}
	}
	http.ServeFile(w, r, filepath.Join(s.opts.WebRoot, "index.html"))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func decodeRequest(w http.ResponseWriter, r *http.Request) (Request, bool) {
	var req Request
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, fmt.Errorf("invalid request body: %w", err))
		return req, false
	}
	return req, true
}

func (s *Server) handleHardware(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, detectHardware())
}

func (s *Server) handleDisks(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"disks": detectDisks()})
}

func (s *Server) handleNetwork(w http.ResponseWriter, _ *http.Request) {
	ifaces, defRoute := detectNetwork()
	writeJSON(w, http.StatusOK, map[string]any{
		"interfaces":           ifaces,
		"defaultRoute":         defRoute,
		"defaultRouteHasRoute": defRoute != "",
	})
}

func (s *Server) handleLocales(w http.ResponseWriter, _ *http.Request) {
	locales, source := detectLocales()
	writeJSON(w, http.StatusOK, map[string]any{"locales": locales, "source": source})
}

func (s *Server) handleTimezones(w http.ResponseWriter, _ *http.Request) {
	zones, source := detectTimezones()
	writeJSON(w, http.StatusOK, map[string]any{"timezones": zones, "source": source})
}

func (s *Server) handleOptions(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, optionsCatalog())
}

func (s *Server) handleValidate(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeRequest(w, r)
	if !ok {
		return
	}
	cfg, cleanup, err := s.mapRequest(req)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"valid": false, "problems": []string{err.Error()}, "plan": []string{}})
		return
	}
	defer cleanup()
	problems := validateProblems(cfg)
	writeJSON(w, http.StatusOK, map[string]any{
		"valid":    len(problems) == 0,
		"problems": problems,
		"plan":     installer.Plan(cfg),
	})
}

// validateProblems runs the installer core validation. The error text is
// split into individual problems for the wizard; passwords are never part
// of the output.
func validateProblems(cfg installer.Config) []string {
	err := installer.ValidateConfig(cfg, installer.RealProbe{})
	if err == nil {
		return []string{}
	}
	var out []string
	for _, line := range strings.Split(err.Error(), "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "-"))
		if line != "" && line != "refusing to install:" {
			out = append(out, line)
		}
	}
	if len(out) == 0 {
		out = []string{err.Error()}
	}
	return out
}

func (s *Server) handleInstall(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeRequest(w, r)
	if !ok {
		return
	}
	cfg, cleanup, err := s.mapRequest(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if req.Confirmation != installer.ConfirmationPhrase(cfg.TargetDisk) {
		cleanup()
		writeError(w, http.StatusBadRequest, fmt.Errorf("type %q to confirm erasing %s", installer.ConfirmationPhrase(cfg.TargetDisk), cfg.TargetDisk))
		return
	}
	if problems := validateProblems(cfg); len(problems) > 0 {
		cleanup()
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"valid": false, "problems": problems})
		return
	}
	if !s.tryStart() {
		cleanup()
		writeError(w, http.StatusConflict, errors.New("an installation is already running"))
		return
	}
	cfg.AssumeYes = true // the exact phrase was verified above
	go s.runInstall(cfg, cleanup)
	writeJSON(w, http.StatusAccepted, map[string]any{"started": true, "disk": cfg.TargetDisk, "dryRun": s.opts.DryRun})
}

func (s *Server) tryStart() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == "running" {
		return false
	}
	s.state = "running"
	s.lines = nil
	s.errText = ""
	return true
}

func (s *Server) runInstall(cfg installer.Config, cleanup func()) {
	defer cleanup()
	writer := &lineWriter{s: s}
	var runner installer.Runner = installer.ExecRunner{Log: writer}
	if s.opts.DryRun {
		runner = installer.DryRunner{Log: writer}
		fmt.Fprintf(writer, "DRY RUN: commands will be printed, no disk will be modified.\n")
	}
	err := installer.Install(context.Background(), cfg, installer.RealProbe{}, runner, writer, nil)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.state = "error"
		s.errText = err.Error()
		s.appendLineLocked("ERROR: " + err.Error())
	} else {
		s.state = "done"
		s.appendLineLocked("Installation finished successfully.")
	}
}

func (s *Server) appendLineLocked(line string) {
	s.lines = append(s.lines, line)
	if len(s.lines) > maxLogLines {
		s.lines = s.lines[len(s.lines)-maxLogLines:]
	}
}

type lineWriter struct {
	s   *Server
	buf strings.Builder
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.buf.Write(p)
	for {
		line, ok := cutLine(&w.buf)
		if !ok {
			break
		}
		w.s.mu.Lock()
		w.s.appendLineLocked(line)
		w.s.mu.Unlock()
	}
	return len(p), nil
}

func cutLine(b *strings.Builder) (string, bool) {
	s := b.String()
	idx := strings.IndexByte(s, '\n')
	if idx < 0 {
		return "", false
	}
	line := strings.TrimRight(s[:idx], "\r")
	b.Reset()
	b.WriteString(s[idx+1:])
	return line, true
}

func (s *Server) handleStatus(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	lines := append([]string(nil), s.lines...)
	// Flush a partial final line so the last line is visible too.
	writeJSON(w, http.StatusOK, map[string]any{
		"state":  s.state,
		"lines":  lines,
		"error":  s.errText,
		"dryRun": s.opts.DryRun,
	})
}

func (s *Server) handleReboot(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	state := s.state
	s.mu.Unlock()
	if state != "done" {
		writeError(w, http.StatusConflict, fmt.Errorf("reboot is available only after a successful installation (state: %s)", state))
		return
	}
	if s.opts.DryRun {
		writeJSON(w, http.StatusOK, map[string]any{"rebooting": false, "dryRun": true})
		return
	}
	reboot := s.opts.Reboot
	if reboot == nil {
		reboot = func(ctx context.Context) error {
			return exec.CommandContext(ctx, "systemctl", "reboot").Run()
		}
	}
	if err := reboot(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Errorf("reboot: %w", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rebooting": true})
}
