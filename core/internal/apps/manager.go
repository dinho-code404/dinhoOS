package apps

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dinhoos/dinhoos/core/internal/config"
	"github.com/dinhoos/dinhoos/core/internal/docker"
	"github.com/dinhoos/dinhoos/core/internal/security"
	"github.com/dinhoos/dinhoos/core/internal/store"
)

// Errors.
var (
	ErrNotFound        = errors.New("application not found")
	ErrAlreadyInstalled = errors.New("application is already installed")
	ErrNotInstalled    = errors.New("application is not installed")
	ErrDockerUnavailable = errors.New("Docker is not available")
	ErrConfirmation    = errors.New("explicit confirmation is required")
	ErrPortInUse       = errors.New("a required port is already in use")
	ErrNoUpdate        = errors.New("application is already up to date")
)

// Manager manages catalog applications.
type Manager struct {
	catalog *Catalog
	store   *store.Store
	cfg     config.Config
	docker  *docker.Manager
	audit   *security.Audit
	logger  *slog.Logger
	now     func() time.Time
}

// Options constructs a Manager.
type Options struct {
	Catalog *Catalog
	Store   *store.Store
	Config  config.Config
	Docker  *docker.Manager
	Audit   *security.Audit
	Logger  *slog.Logger
}

// New creates an application manager.
func New(o Options) *Manager {
	if o.Catalog == nil {
		// Keep the rest of the product functional when the catalog is missing.
		o.Catalog = &Catalog{manifests: map[string]*Manifest{}, hashes: map[string]string{}}
	}
	return &Manager{
		catalog: o.Catalog, store: o.Store, cfg: o.Config, docker: o.Docker,
		audit: o.Audit, logger: o.Logger, now: func() time.Time { return time.Now().UTC() },
	}
}

// EnvStatus describes a configured environment variable without revealing it.
type EnvStatus struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required"`
	Secret      bool   `json:"secret"`
	Configured  bool   `json:"configured"`
	HasDefault  bool   `json:"hasDefault"`
}

// View combines catalog data with installation state.
type View struct {
	Manifest        *Manifest          `json:"manifest"`
	Installed       bool               `json:"installed"`
	Install         *store.AppInstall  `json:"install,omitempty"`
	Status          string             `json:"status"` // available | running | stopped | error
	Env             []EnvStatus        `json:"env"`
	UpdateAvailable bool               `json:"updateAvailable"`
	ContainerNames  []string           `json:"containers,omitempty"`
}

// CatalogErrors reports skipped manifests.
func (m *Manager) CatalogErrors() []string {
	out := make([]string, 0)
	for _, err := range m.catalog.LoadErrors() {
		out = append(out, err.Error())
	}
	return out
}

// List returns all applications with live container state.
func (m *Manager) List(ctx context.Context) ([]View, error) {
	installs := map[string]*store.AppInstall{}
	if err := m.store.ForEach(store.BucketApps, func(k string, raw []byte) error {
		var rec store.AppInstall
		if err := json.Unmarshal(raw, &rec); err != nil {
			return nil
		}
		installs[k] = &rec
		return nil
	}); err != nil {
		return nil, err
	}
	containers, _ := m.docker.List(ctx, true)
	byProject := map[string][]docker.Container{}
	for _, c := range containers {
		if c.Project != "" {
			byProject[c.Project] = append(byProject[c.Project], c)
		}
	}
	var out []View
	for _, man := range m.catalog.List() {
		v := View{Manifest: man, Status: "available"}
		if rec, ok := installs[man.ID]; ok {
			v.Installed = true
			v.Install = rec
			v.Status = "stopped"
			running := false
			for _, c := range byProject["dinhoos-"+man.ID] {
				v.ContainerNames = append(v.ContainerNames, c.Name)
				if c.State == "running" {
					running = true
				}
			}
			if running {
				v.Status = "running"
			}
			if rec.LastError != "" && !running {
				v.Status = "error"
			}
			if rec.Version != man.Version {
				v.UpdateAvailable = true
			}
			v.Env = m.envStatus(man, rec)
		} else {
			for _, e := range man.UniqueEnv() {
				v.Env = append(v.Env, EnvStatus{
					Name: e.Name, Description: e.Description, Required: e.Required,
					Secret: e.Secret || e.Generate != "", HasDefault: e.Default != "",
					Configured: e.Default != "" || e.Generate != "",
				})
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// Get returns one application view.
func (m *Manager) Get(ctx context.Context, id string) (View, error) {
	list, err := m.List(ctx)
	if err != nil {
		return View{}, err
	}
	for _, v := range list {
		if v.Manifest.ID == id {
			return v, nil
		}
	}
	return View{}, ErrNotFound
}

func (m *Manager) envStatus(man *Manifest, rec *store.AppInstall) []EnvStatus {
	configured := map[string]bool{}
	for _, name := range recEnvKeys(man, rec) {
		configured[name] = true
	}
	// Values live in the app's .env file; presence is enough for the UI.
	envPath := filepath.Join(rec.DataDir, ".env")
	if data, err := os.ReadFile(envPath); err == nil {
		for _, line := range strings.Split(string(data), "\n") {
			k, _, ok := strings.Cut(line, "=")
			if ok {
				configured[k] = true
			}
		}
	}
	var out []EnvStatus
	for _, e := range man.UniqueEnv() {
		out = append(out, EnvStatus{
			Name: e.Name, Description: e.Description, Required: e.Required,
			Secret: e.Secret || e.Generate != "",
			Configured: configured[e.Name] || e.Default != "" || e.Generate != "",
			HasDefault: e.Default != "",
		})
	}
	return out
}

func recEnvKeys(_ *Manifest, _ *store.AppInstall) []string { return nil }

// Install validates and starts an application.
func (m *Manager) Install(ctx context.Context, id string, provided map[string]string, actor, requestID string) (*store.AppInstall, error) {
	man, ok := m.catalog.Get(id)
	if !ok {
		return nil, ErrNotFound
	}
	var existing store.AppInstall
	if found, err := m.store.Get(store.BucketApps, id, &existing); err != nil {
		return nil, err
	} else if found {
		return nil, ErrAlreadyInstalled
	}
	if _, ok := m.docker.Available(ctx); !ok {
		return nil, ErrDockerUnavailable
	}
	if err := m.checkPorts(man); err != nil {
		return nil, err
	}
	values, err := resolveEnv(man, provided)
	if err != nil {
		return nil, err
	}

	appDir := filepath.Join(m.cfg.AppsDir, man.ID)
	if err := os.MkdirAll(appDir, 0o750); err != nil {
		return nil, fmt.Errorf("create application directory: %w", err)
	}
	for _, svc := range man.Services {
		for _, v := range svc.Volumes {
			if v.Socket != "" {
				continue
			}
			dir := filepath.Join(appDir, "data", svc.Name, v.Name)
			if err := os.MkdirAll(dir, 0o750); err != nil {
				return nil, fmt.Errorf("create volume directory: %w", err)
			}
		}
	}
	compose, err := GenerateCompose(man, appDir)
	if err != nil {
		return nil, err
	}
	composePath := filepath.Join(appDir, "compose.yaml")
	if err := os.WriteFile(composePath, compose, 0o640); err != nil {
		return nil, fmt.Errorf("write compose file: %w", err)
	}
	if err := os.WriteFile(filepath.Join(appDir, ".env"), []byte(renderEnvFile(man, values)), 0o600); err != nil {
		return nil, fmt.Errorf("write environment file: %w", err)
	}
	manifestCopy, _ := json.MarshalIndent(man, "", "  ")
	_ = os.WriteFile(filepath.Join(appDir, "manifest.json"), manifestCopy, 0o640)

	rec := &store.AppInstall{
		ID: man.ID, ManifestHash: m.catalog.Hash(man.ID),
		InstalledAt: m.now(), UpdatedAt: m.now(), Version: man.Version,
		Status: "installing", DataDir: appDir, Project: "dinhoos-" + man.ID,
		AutoStart: true,
	}
	if err := m.store.Put(store.BucketApps, man.ID, rec); err != nil {
		return nil, err
	}

	out, upErr := m.docker.Compose(ctx, rec.Project, composePath, "up", "-d", "--remove-orphans")
	if upErr != nil {
		rec.Status = "error"
		rec.LastError = upErr.Error()
		_ = m.store.Put(store.BucketApps, man.ID, rec)
		m.recordAudit(ctx, actor, "app.install", id, "failure", requestID, map[string]any{"error": upErr.Error()})
		return rec, fmt.Errorf("application failed to start: %w\n%s", upErr, truncate(out, 3000))
	}
	rec.Status = "running"
	rec.LastError = ""
	rec.UpdatedAt = m.now()
	if err := m.store.Put(store.BucketApps, man.ID, rec); err != nil {
		return rec, err
	}
	m.recordAudit(ctx, actor, "app.install", id, "success", requestID, map[string]any{"version": man.Version})
	return rec, nil
}

// Action starts, stops or restarts an installed application.
func (m *Manager) Action(ctx context.Context, id, action, actor, requestID string) error {
	man, ok := m.catalog.Get(id)
	if !ok {
		return ErrNotFound
	}
	var rec store.AppInstall
	found, err := m.store.Get(store.BucketApps, id, &rec)
	if err != nil {
		return err
	}
	if !found {
		return ErrNotInstalled
	}
	composePath := filepath.Join(rec.DataDir, "compose.yaml")
	if _, err := os.Stat(composePath); err != nil {
		return fmt.Errorf("application compose file is missing: %w", err)
	}
	var out string
	switch action {
	case "start":
		out, err = m.docker.Compose(ctx, rec.Project, composePath, "up", "-d")
	case "stop":
		out, err = m.docker.Compose(ctx, rec.Project, composePath, "stop")
	case "restart":
		out, err = m.docker.Compose(ctx, rec.Project, composePath, "restart")
	default:
		return errors.New("unsupported application action")
	}
	if err != nil {
		rec.LastError = err.Error()
		rec.Status = "error"
		_ = m.store.Put(store.BucketApps, id, &rec)
		m.recordAudit(ctx, actor, "app."+action, id, "failure", requestID, map[string]any{"error": truncate(err.Error(), 500)})
		return fmt.Errorf("%s failed: %w\n%s", action, err, truncate(out, 2000))
	}
	rec.LastError = ""
	if action == "stop" {
		rec.Status = "stopped"
	} else {
		rec.Status = "running"
	}
	rec.UpdatedAt = m.now()
	if err := m.store.Put(store.BucketApps, id, &rec); err != nil {
		return err
	}
	m.recordAudit(ctx, actor, "app."+action, id, "success", requestID, nil)
	_ = man
	return nil
}

// Uninstall removes containers. Persistent data is kept unless explicitly
// requested with a separate confirmation string.
func (m *Manager) Uninstall(ctx context.Context, id, confirm string, removeData bool, actor, requestID string) (string, error) {
	if _, ok := m.catalog.Get(id); !ok {
		return "", ErrNotFound
	}
	var rec store.AppInstall
	found, err := m.store.Get(store.BucketApps, id, &rec)
	if err != nil {
		return "", err
	}
	if !found {
		return "", ErrNotInstalled
	}
	expected := id
	if removeData {
		expected = "DELETE " + id + " DATA"
	}
	if confirm != expected {
		return "", fmt.Errorf("%w: type %q to continue", ErrConfirmation, expected)
	}
	composePath := filepath.Join(rec.DataDir, "compose.yaml")
	out, downErr := m.docker.Compose(ctx, rec.Project, composePath, "down", "--remove-orphans")
	if downErr != nil {
		m.recordAudit(ctx, actor, "app.uninstall", id, "failure", requestID, map[string]any{"error": truncate(downErr.Error(), 500)})
		return rec.DataDir, fmt.Errorf("could not stop application: %w\n%s", downErr, truncate(out, 2000))
	}
	appRoot := filepath.Clean(m.cfg.AppsDir)
	appDir := filepath.Clean(rec.DataDir)
	if removeData {
		if !strings.HasPrefix(appDir, appRoot+string(filepath.Separator)) {
			return appDir, errors.New("refusing to delete an application directory outside the managed root")
		}
		if err := os.RemoveAll(appDir); err != nil {
			return appDir, fmt.Errorf("remove application data: %w", err)
		}
	}
	if err := m.store.Delete(store.BucketApps, id); err != nil {
		return appDir, err
	}
	m.recordAudit(ctx, actor, "app.uninstall", id, "success", requestID, map[string]any{"dataRemoved": removeData})
	return appDir, nil
}

// Logs returns compose logs.
func (m *Manager) Logs(ctx context.Context, id string, tail int) (string, error) {
	var rec store.AppInstall
	found, err := m.store.Get(store.BucketApps, id, &rec)
	if err != nil || !found {
		return "", ErrNotInstalled
	}
	composePath := filepath.Join(rec.DataDir, "compose.yaml")
	if tail <= 0 || tail > 1000 {
		tail = 200
	}
	return m.docker.Compose(ctx, rec.Project, composePath, "logs", "--tail", strconv.Itoa(tail), "--no-color")
}

// Update pulls a new catalog version, preserving configuration and data.
func (m *Manager) Update(ctx context.Context, id, actor, requestID string) (*store.AppInstall, error) {
	man, ok := m.catalog.Get(id)
	if !ok {
		return nil, ErrNotFound
	}
	var rec store.AppInstall
	found, err := m.store.Get(store.BucketApps, id, &rec)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrNotInstalled
	}
	if rec.Version == man.Version && rec.ManifestHash == m.catalog.Hash(id) {
		return nil, ErrNoUpdate
	}
	// Preserve existing environment values.
	values := parseEnvFile(filepath.Join(rec.DataDir, ".env"))
	merged := map[string]string{}
	for _, e := range man.UniqueEnv() {
		if v, ok := values[e.Name]; ok {
			merged[e.Name] = v
		}
	}
	resolved, err := resolveEnv(man, merged)
	if err != nil {
		return nil, err
	}
	compose, err := GenerateCompose(man, rec.DataDir)
	if err != nil {
		return nil, err
	}
	composePath := filepath.Join(rec.DataDir, "compose.yaml")
	if err := os.WriteFile(composePath, compose, 0o640); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(rec.DataDir, ".env"), []byte(renderEnvFile(man, resolved)), 0o600); err != nil {
		return nil, err
	}
	if _, err := m.docker.Compose(ctx, rec.Project, composePath, "pull"); err != nil {
		return nil, fmt.Errorf("image pull failed: %w", err)
	}
	out, err := m.docker.Compose(ctx, rec.Project, composePath, "up", "-d", "--remove-orphans")
	if err != nil {
		rec.LastError = err.Error()
		_ = m.store.Put(store.BucketApps, id, &rec)
		return nil, fmt.Errorf("update failed: %w\n%s", err, truncate(out, 2000))
	}
	rec.Version = man.Version
	rec.ManifestHash = m.catalog.Hash(id)
	rec.UpdatedAt = m.now()
	rec.Status = "running"
	rec.LastError = ""
	if err := m.store.Put(store.BucketApps, id, &rec); err != nil {
		return nil, err
	}
	m.recordAudit(ctx, actor, "app.update", id, "success", requestID, map[string]any{"version": man.Version})
	return &rec, nil
}

func (m *Manager) checkPorts(man *Manifest) error {
	var conflicts []string
	for _, svc := range man.Services {
		for _, p := range svc.Ports {
			proto := p.Protocol
			if proto == "" {
				proto = "tcp"
			}
			if PortInUse(p.Host, proto) {
				conflicts = append(conflicts, fmt.Sprintf("%d/%s", p.Host, proto))
			}
		}
	}
	if len(conflicts) > 0 {
		return fmt.Errorf("%w: %s", ErrPortInUse, strings.Join(conflicts, ", "))
	}
	return nil
}

// resolveEnv merges user input with defaults and generated secrets.
func resolveEnv(man *Manifest, provided map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for _, e := range man.UniqueEnv() {
		v := provided[e.Name]
		if v == "" {
			v = e.Default
		}
		if v == "" && e.Generate != "" {
			tok, err := security.RandomToken(24)
			if err != nil {
				return nil, err
			}
			v = tok
		}
		if v == "" && e.Required {
			return nil, fmt.Errorf("environment variable %s is required", e.Name)
		}
		if len(v) > 4096 {
			return nil, fmt.Errorf("environment variable %s is too long", e.Name)
		}
		if strings.ContainsAny(v, "\n\r\x00") {
			return nil, fmt.Errorf("environment variable %s contains invalid characters", e.Name)
		}
		out[e.Name] = v
	}
	return out, nil
}

func renderEnvFile(man *Manifest, values map[string]string) string {
	var b strings.Builder
	b.WriteString("# Generated by DinhoOS. Contains application secrets; mode 0600.\n")
	names := make([]string, 0, len(values))
	for n := range values {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		b.WriteString(n)
		b.WriteString("=")
		b.WriteString(quoteEnv(values[n]))
		b.WriteString("\n")
	}
	return b.String()
}

var safeEnvValue = regexp.MustCompile(`^[A-Za-z0-9._:/@+,=-]+$`)

func quoteEnv(v string) string {
	if safeEnvValue.MatchString(v) {
		return v
	}
	// Compose dotenv supports double-quoted values with backslash escapes.
	replacer := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `$$`)
	return `"` + replacer.Replace(v) + `"`
}

func parseEnvFile(path string) map[string]string {
	out := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && strings.HasPrefix(v, `"`) && strings.HasSuffix(v, `"`) {
			v = strings.TrimSuffix(strings.TrimPrefix(v, `"`), `"`)
			v = strings.NewReplacer(`\"`, `"`, `\\`, `\`, `$$`, `$`).Replace(v)
		}
		out[k] = v
	}
	return out
}

// PortInUse reports whether a TCP or UDP port is already bound.
func PortInUse(port int, proto string) bool {
	files := []string{"/proc/net/tcp", "/proc/net/tcp6"}
	if proto == "udp" {
		files = []string{"/proc/net/udp", "/proc/net/udp6"}
	}
	for _, path := range files {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		first := true
		for sc.Scan() {
			if first {
				first = false
				continue
			}
			fields := strings.Fields(sc.Text())
			if len(fields) < 4 {
				continue
			}
			parts := strings.Split(fields[1], ":")
			if len(parts) != 2 {
				continue
			}
			p, err := strconv.ParseInt(parts[1], 16, 32)
			if err != nil || int(p) != port {
				continue
			}
			state := fields[3]
			if (proto == "udp" && state == "07") || (proto != "udp" && state == "0A") {
				_ = f.Close()
				return true
			}
		}
		_ = f.Close()
	}
	return false
}

func (m *Manager) recordAudit(ctx context.Context, actor, action, target, result, requestID string, detail map[string]any) {
	if m.audit == nil {
		return
	}
	if err := m.audit.Record(ctx, store.AuditEvent{
		Actor: actor, Action: action, Target: target, Result: result,
		RequestID: requestID, Detail: detail,
	}); err != nil {
		m.logger.Error("audit write failed", "action", action, "error", err)
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n... (truncated)"
}
