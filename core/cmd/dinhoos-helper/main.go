// Command dinhoos-helper is the restricted privileged helper. It runs as root
// and executes a fixed allowlist of operations requested by dinhoos-core over
// a unix socket. It never invokes a shell and never accepts free-form commands.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/dinhoos/dinhoos/core/internal/helper"
	"github.com/dinhoos/dinhoos/core/internal/logging"
)

// version is overridden at build time with -ldflags "-X main.version=...".
var version = "1.0.1"

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "dinhoos-helper: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		socket    = flag.String("socket", "/run/dinhoos/helper.sock", "unix socket path")
		auditLog  = flag.String("audit-log", "/var/log/dinhoos/helper-audit.log", "helper audit log path")
		jobsDir   = flag.String("jobs-dir", "/var/lib/dinhoos/jobs", "job state directory")
		updateDir = flag.String("update-dir", "/var/lib/dinhoos/updates", "update staging directory")
		runDir    = flag.String("run-dir", "/run/dinhoos", "runtime directory")
		coreUID   = flag.Int("core-uid", 0, "UID allowed to call the helper (0 = resolve dinhoos user)")
		coreGID   = flag.Int("core-gid", 0, "GID allowed to call the helper (0 = resolve dinhoos group)")
		logLevel  = flag.String("log-level", "info", "debug|info|warn|error")
		dev       = flag.Bool("dev", false, "development mode: allow the current user and log to stderr")
		showVer   = flag.Bool("version", false, "print the version and exit")
	)
	flag.Parse()

	if *showVer {
		fmt.Println(version)
		return nil
	}
	if *dev {
		_ = os.Setenv("DINHOOS_DEV", "1")
		if *socket == "/run/dinhoos/helper.sock" {
			*socket = "./.devdata/helper.sock"
		}
		if *auditLog == "/var/log/dinhoos/helper-audit.log" {
			*auditLog = "./.devdata/helper-audit.log"
		}
		if *jobsDir == "/var/lib/dinhoos/jobs" {
			*jobsDir = "./.devdata/jobs"
		}
		if *updateDir == "/var/lib/dinhoos/updates" {
			*updateDir = "./.devdata/updates"
		}
		if *runDir == "/run/dinhoos" {
			*runDir = "./.devdata/run"
		}
	}

	logger := logging.New(*logLevel, *dev)
	slog.SetDefault(logger)

	uid, gid := *coreUID, *coreGID
	if *dev && uid == 0 && gid == 0 {
		uid, gid = os.Getuid(), os.Getgid()
	}
	if uid == 0 {
		uid = lookupID("dinhoos", true, 0)
	}
	if gid == 0 {
		gid = lookupID("dinhoos", false, 0)
	}
	if os.Geteuid() != 0 {
		logger.Warn("helper is not running as root; privileged operations will fail", "euid", os.Geteuid())
	}

	srv, err := helper.New(helper.Config{
		SocketPath: *socket,
		AuditLog:   *auditLog,
		JobsDir:    *jobsDir,
		UpdateDir:  *updateDir,
		RunDir:     *runDir,
		CoreUID:    uid,
		CoreGID:    gid,
		Logger:     logger,
		Version:    version,
	})
	if err != nil {
		return err
	}
	defer srv.Close()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	logger.Info("DinhoOS Helper starting", "socket", *socket, "coreUid", uid, "coreGid", gid, "version", version)
	if err := srv.ListenAndServe(ctx); err != nil {
		return err
	}
	logger.Info("helper stopped")
	return nil
}

// lookupID resolves a user or group name to its numeric ID, falling back to
// the supplied default. Running with an informational fallback keeps the
// helper startable in a chroot where /etc/passwd may not list the account yet.
func lookupID(name string, user bool, fallback int) int {
	if user {
		if u, err := lookupUser(name); err == nil {
			return u
		}
		return fallback
	}
	if g, err := lookupGroup(name); err == nil {
		return g
	}
	return fallback
}
