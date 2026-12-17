// Package config loads DinhoOS Core configuration.
//
// Configuration is read from a YAML file, then selectively overridden by
// DINHOOS_* environment variables. Every value has a safe default so the
// service can start in development mode without a config file.
package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	prodConfigPath = "/etc/dinhoos/core.yaml"
	prodDataDir    = "/var/lib/dinhoos"
	prodAppsDir    = "/var/lib/dinhoos/apps"
	prodCatalogDir = "/usr/share/dinhoos/app-store"
	prodWebRoot    = "/usr/share/dinhoos/web"
	prodSocket     = "/run/dinhoos/helper.sock"
)

// Config is the complete runtime configuration for DinhoOS Core.
type Config struct {
	ListenAddr     string `yaml:"listen_addr"`
	DataDir        string `yaml:"data_dir"`
	StateFile      string `yaml:"state_file"`
	AppsDir        string `yaml:"apps_dir"`
	CatalogDir     string `yaml:"catalog_dir"`
	WebRoot        string `yaml:"web_root"`
	HelperSocket   string `yaml:"helper_socket"`
	SetupTokenFile string `yaml:"setup_token_file"`
	AuditLogFile   string `yaml:"audit_log_file"`
	LogLevel       string `yaml:"log_level"`

	// SessionIdleMinutes is the inactivity timeout for dashboard sessions.
	SessionIdleMinutes int `yaml:"session_idle_minutes"`
	// SessionMaxHours is the absolute lifetime of a session.
	SessionMaxHours int `yaml:"session_max_hours"`

	// TrustedProxies lists CIDRs allowed to set X-Forwarded-For. Only Caddy
	// on the loopback interface is trusted by default.
	TrustedProxies []string `yaml:"trusted_proxies"`

	// FileRoots are the only directories exposed by the file manager.
	FileRoots []string `yaml:"file_roots"`

	// BackupDestinations are the only directories accepted as backup targets.
	BackupDestinations []string `yaml:"backup_destinations"`

	// Dev enables local development defaults and relaxes production path checks.
	Dev bool `yaml:"dev"`

	// SecureCookies forces the Secure flag on session cookies. When false the
	// flag follows the request scheme (HTTP on a trusted LAN is supported).
	SecureCookies bool `yaml:"secure_cookies"`
}

// Defaults returns the production defaults.
func Defaults() Config {
	return Config{
		ListenAddr:        "127.0.0.1:8080",
		DataDir:           prodDataDir,
		StateFile:         filepath.Join(prodDataDir, "state.db"),
		AppsDir:           prodAppsDir,
		CatalogDir:        prodCatalogDir,
		WebRoot:           prodWebRoot,
		HelperSocket:      prodSocket,
		SetupTokenFile:    filepath.Join(prodDataDir, "setup-token"),
		AuditLogFile:      "/var/log/dinhoos/audit.log",
		LogLevel:          "info",
		SessionIdleMinutes: 720,
		SessionMaxHours:    24 * 7,
		TrustedProxies:     []string{"127.0.0.1/32", "::1/128"},
		FileRoots:          []string{"/srv/dinhoos/files", prodAppsDir},
		BackupDestinations: []string{"/var/backups/dinhoos"},
		SecureCookies:      false,
	}
}

// DevDefaults returns local development defaults that never touch system paths.
func DevDefaults() Config {
	c := Defaults()
	c.ListenAddr = "127.0.0.1:8080"
	c.DataDir = "./.devdata"
	c.StateFile = "./.devdata/state.db"
	c.AppsDir = "./.devdata/apps"
	c.CatalogDir = "./app-store"
	c.WebRoot = "./frontend/dist"
	c.HelperSocket = "./.devdata/helper.sock"
	c.SetupTokenFile = "./.devdata/setup-token"
	c.AuditLogFile = "./.devdata/audit.log"
	c.FileRoots = []string{"./.devdata/files", "./.devdata/apps"}
	c.BackupDestinations = []string{"./.devdata/backups"}
	c.Dev = true
	c.LogLevel = "debug"
	return c
}

// Load reads configuration from path (may be empty), applies environment
// overrides, validates, and returns the result.
func Load(path string) (Config, error) {
	var c Config
	dev := isDevEnv()
	if dev {
		c = DevDefaults()
	} else {
		c = Defaults()
	}

	if path == "" {
		path = prodConfigPath
	}
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		// Decode onto defaults so omitted keys keep their defaults.
		dec := yaml.NewDecoder(strings.NewReader(string(data)))
		dec.KnownFields(true)
		if err := dec.Decode(&c); err != nil {
			return c, fmt.Errorf("parse %s: %w", path, err)
		}
	case errors.Is(err, os.ErrNotExist):
		if !dev && !envBool("DINHOOS_ALLOW_MISSING_CONFIG") {
			// Production requires an explicit config file; this prevents an
			// accidentally unsafe default deployment.
			return c, fmt.Errorf("config file %s not found (set DINHOOS_CONFIG)", path)
		}
	default:
		return c, fmt.Errorf("read config: %w", err)
	}

	applyEnv(&c)
	if c.Dev {
		// Dev paths are relative to the repository root, detected by walking up
		// from the working directory to the directory containing go.work.
		if root := findRepoRoot(); root != "" {
			abs := func(p string) string {
				if filepath.IsAbs(p) {
					return p
				}
				return filepath.Join(root, p)
			}
			c.DataDir = abs(c.DataDir)
			c.StateFile = abs(c.StateFile)
			c.AppsDir = abs(c.AppsDir)
			c.CatalogDir = abs(c.CatalogDir)
			c.WebRoot = abs(c.WebRoot)
			c.HelperSocket = abs(c.HelperSocket)
			c.SetupTokenFile = abs(c.SetupTokenFile)
			c.AuditLogFile = abs(c.AuditLogFile)
			for i := range c.FileRoots {
				c.FileRoots[i] = abs(c.FileRoots[i])
			}
			for i := range c.BackupDestinations {
				c.BackupDestinations[i] = abs(c.BackupDestinations[i])
			}
		}
	}

	if err := c.Validate(); err != nil {
		return c, err
	}
	return c, nil
}

func isDevEnv() bool {
	return envBool("DINHOOS_DEV") || envBool("DINHOOS_DEV_MODE")
}

func envBool(key string) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	return v == "1" || v == "true" || v == "yes" || v == "on"
}

func applyEnv(c *Config) {
	set := func(key string, dst *string) {
		if v := os.Getenv(key); v != "" {
			*dst = v
		}
	}
	set("DINHOOS_LISTEN", &c.ListenAddr)
	set("DINHOOS_DATA_DIR", &c.DataDir)
	set("DINHOOS_STATE_FILE", &c.StateFile)
	set("DINHOOS_APPS_DIR", &c.AppsDir)
	set("DINHOOS_CATALOG_DIR", &c.CatalogDir)
	set("DINHOOS_WEB_ROOT", &c.WebRoot)
	set("DINHOOS_HELPER_SOCKET", &c.HelperSocket)
	set("DINHOOS_SETUP_TOKEN_FILE", &c.SetupTokenFile)
	set("DINHOOS_AUDIT_LOG", &c.AuditLogFile)
	set("DINHOOS_LOG_LEVEL", &c.LogLevel)
	if v := os.Getenv("DINHOOS_SESSION_IDLE_MINUTES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			c.SessionIdleMinutes = n
		}
	}
	if v := os.Getenv("DINHOOS_SECURE_COOKIES"); v != "" {
		c.SecureCookies = envBool("DINHOOS_SECURE_COOKIES")
	}
	if v := os.Getenv("DINHOOS_FILE_ROOTS"); v != "" {
		c.FileRoots = splitList(v)
	}
	if v := os.Getenv("DINHOOS_BACKUP_DESTINATIONS"); v != "" {
		c.BackupDestinations = splitList(v)
	}
	if v := os.Getenv("DINHOOS_TRUSTED_PROXIES"); v != "" {
		c.TrustedProxies = splitList(v)
	}
}

func splitList(v string) []string {
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Validate checks structural correctness. It does not require paths to exist.
func (c *Config) Validate() error {
	if c.ListenAddr == "" {
		return errors.New("listen_addr must not be empty")
	}
	if _, _, err := net.SplitHostPort(c.ListenAddr); err != nil {
		return fmt.Errorf("listen_addr %q: %w", c.ListenAddr, err)
	}
	if !c.Dev {
		if c.ListenAddr != "127.0.0.1:8080" && !strings.HasPrefix(c.ListenAddr, "127.0.0.1:") && !strings.HasPrefix(c.ListenAddr, "[::1]:") {
			return fmt.Errorf("listen_addr must bind loopback in production (got %q); expose the dashboard through Caddy", c.ListenAddr)
		}
	}
	for name, v := range map[string]string{
		"data_dir": c.DataDir, "state_file": c.StateFile, "apps_dir": c.AppsDir,
		"catalog_dir": c.CatalogDir, "web_root": c.WebRoot, "helper_socket": c.HelperSocket,
		"setup_token_file": c.SetupTokenFile, "audit_log_file": c.AuditLogFile,
	} {
		if strings.TrimSpace(v) == "" {
			return fmt.Errorf("%s must not be empty", name)
		}
	}
	if c.SessionIdleMinutes <= 0 {
		return errors.New("session_idle_minutes must be positive")
	}
	if c.SessionMaxHours <= 0 {
		return errors.New("session_max_hours must be positive")
	}
	if len(c.FileRoots) == 0 {
		return errors.New("file_roots must not be empty")
	}
	for _, p := range append(append([]string{}, c.FileRoots...), c.BackupDestinations...) {
		if p == "/" {
			return fmt.Errorf("refusing to use / as a managed root")
		}
	}
	for _, p := range c.TrustedProxies {
		if _, _, err := net.ParseCIDR(p); err != nil {
			return fmt.Errorf("trusted_proxies: %q is not a CIDR: %w", p, err)
		}
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("log_level must be debug|info|warn|error, got %q", c.LogLevel)
	}
	return nil
}

// EnsureDirs creates runtime directories with restrictive permissions.
func (c *Config) EnsureDirs() error {
	dirs := []string{
		c.DataDir,
		filepath.Dir(c.StateFile),
		c.AppsDir,
		filepath.Dir(c.SetupTokenFile),
		filepath.Dir(c.AuditLogFile),
	}
	for _, d := range append(dirs, c.FileRoots...) {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return fmt.Errorf("create %s: %w", d, err)
		}
	}
	return nil
}

func findRepoRoot() string {
	dir, err := os.Getwd()
	if err != nil {
		return ""
	}
	for i := 0; i < 8; i++ {
		if _, err := os.Stat(filepath.Join(dir, "go.work")); err == nil {
			return dir
		}
		if _, err := os.Stat(filepath.Join(dir, "core", "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}
