// Command dinhoos-core is the DinhoOS management daemon. It serves the
// dashboard API and WebSocket feed and delegates privileged operations to
// dinhoos-helper over a unix socket.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/dinhoos/dinhoos/core/internal/api"
	"github.com/dinhoos/dinhoos/core/internal/apps"
	"github.com/dinhoos/dinhoos/core/internal/auth"
	"github.com/dinhoos/dinhoos/core/internal/backups"
	"github.com/dinhoos/dinhoos/core/internal/config"
	"github.com/dinhoos/dinhoos/core/internal/docker"
	"github.com/dinhoos/dinhoos/core/internal/files"
	"github.com/dinhoos/dinhoos/core/internal/logging"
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

// version is overridden at build time with -ldflags "-X main.version=...".
var version = "1.0.1"

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "dinhoos-core: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		configPath  = flag.String("config", "", "path to core.yaml (default /etc/dinhoos/core.yaml, env DINHOOS_CONFIG)")
		dev         = flag.Bool("dev", false, "use development defaults and local data directories")
		showVersion = flag.Bool("version", false, "print the version and exit")
	)
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return nil
	}
	if *dev {
		_ = os.Setenv("DINHOOS_DEV", "1")
	}
	path := *configPath
	if path == "" {
		path = os.Getenv("DINHOOS_CONFIG")
	}
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	logger := logging.New(cfg.LogLevel, cfg.Dev)
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := cfg.EnsureDirs(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(cfg.HelperSocket), 0o755); err != nil {
		return fmt.Errorf("create helper socket directory: %w", err)
	}

	st, err := store.Open(cfg.StateFile)
	if err != nil {
		return err
	}
	defer st.Close()

	audit, err := security.NewAudit(st, cfg.AuditLogFile, logger)
	if err != nil {
		return err
	}
	defer audit.Close()

	usersSvc := users.New(st)
	authSvc := auth.New(auth.Options{
		Store: st, Users: usersSvc, Audit: audit, Logger: logger,
		SessionIdle:    time.Duration(cfg.SessionIdleMinutes) * time.Minute,
		SessionMax:     time.Duration(cfg.SessionMaxHours) * time.Hour,
		SetupTokenPath: cfg.SetupTokenFile,
	})

	// Generate and display the one-time setup token until an admin exists.
	if required, err := authSvc.SetupRequired(); err != nil {
		return err
	} else if required {
		tok, err := authSvc.SetupToken()
		if err != nil {
			return err
		}
		logger.Warn("dashboard setup is required",
			"setupTokenFile", cfg.SetupTokenFile,
			"setupToken", tok,
			"hint", "open the dashboard as the local administrator, or read the token file")
	}

	collector := monitoring.NewCollector(logger, 2*time.Second, append([]string{cfg.DataDir}, cfg.FileRoots...))
	go collector.Start(ctx)

	runner := platform.NewExecRunner(
		"docker", "systemctl", "journalctl", "timedatectl", "pacman", "checkupdates",
		"ip", "ping", "nmcli", "lsblk", "df", "findmnt", "smartctl",
	)
	helperClient := privileged.NewClient(cfg.HelperSocket)
	if !helperClient.Available(ctx) {
		logger.Warn("privileged helper is unavailable; privileged features are disabled",
			"socket", cfg.HelperSocket)
	}

	dockerMgr := docker.New(runner, logger)
	storageSvc := storage.New(runner, helperClient, logger)
	networkSvc := network.New(runner, helperClient, logger)
	filesMgr, err := files.New(cfg.FileRoots)
	if err != nil {
		return err
	}
	logsSvc := logs.New(runner, audit, logger)
	systemSvc := system.New(runner, helperClient, st, logger, version, dockerMgr.Available)
	backupMgr := backups.New(cfg, st, audit, logger)

	catalog, err := apps.LoadCatalog(cfg.CatalogDir)
	if err == nil {
		for _, loadErr := range catalog.LoadErrors() {
			logger.Warn("application catalog entry skipped", "error", loadErr)
		}
	} else {
		// An empty catalog must not prevent system management from working.
		logger.Error("application catalog unavailable", "dir", cfg.CatalogDir, "error", err)
	}
	appsMgr := apps.New(apps.Options{
		Catalog: catalog, Store: st, Config: cfg, Docker: dockerMgr, Audit: audit, Logger: logger,
	})

	server := api.New(api.Options{
		Config: cfg, Store: st, Auth: authSvc, Users: usersSvc, Audit: audit,
		Collector: collector, Docker: dockerMgr, Storage: storageSvc, Network: networkSvc,
		Files: filesMgr, Apps: appsMgr, Backups: backupMgr, Logs: logsSvc, System: systemSvc,
		Helper: helperClient, Logger: logger, Version: version,
	})
	if spa, err := api.NewSPAHandler(cfg.WebRoot); err != nil {
		logger.Warn("dashboard assets are not installed; serving API only",
			"webRoot", cfg.WebRoot, "error", err)
	} else {
		server.SetStatic(spa)
	}

	httpServer := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           server.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      0, // WebSocket connections are long-lived
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	go backupMgr.StartScheduler(ctx)
	go pruneLoop(ctx, authSvc, logger)

	errCh := make(chan error, 1)
	go func() {
		logger.Info("DinhoOS Core listening", "address", cfg.ListenAddr, "version", version, "dev", cfg.Dev)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return fmt.Errorf("http server: %w", err)
	case <-ctx.Done():
		logger.Info("shutdown requested")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Warn("http shutdown did not complete cleanly", "error", err)
	}
	if err := server.Shutdown(shutdownCtx); err != nil {
		logger.Warn("api shutdown", "error", err)
	}
	return nil
}

// pruneLoop removes expired sessions and old audit entries every 10 minutes.
func pruneLoop(ctx context.Context, authSvc *auth.Service, logger *slog.Logger) {
	ticker := time.NewTicker(10 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			authSvc.Prune()
			logger.Debug("pruned expired sessions")
		}
	}
}

// ensure imports used by optional startup paths stay referenced.
var _ = strings.TrimSpace
