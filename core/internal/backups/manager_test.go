package backups

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dinhoos/dinhoos/core/internal/config"
	"github.com/dinhoos/dinhoos/core/internal/security"
	"github.com/dinhoos/dinhoos/core/internal/store"
)

type env struct {
	mgr     *Manager
	cfg     config.Config
	store   *store.Store
	dataDir string
	dest    string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	base := t.TempDir()
	dataDir := filepath.Join(base, "data")
	dest := filepath.Join(base, "dest")
	cfg := config.DevDefaults()
	cfg.DataDir = dataDir
	cfg.StateFile = filepath.Join(dataDir, "state.db")
	cfg.FileRoots = []string{filepath.Join(base, "files")}
	cfg.BackupDestinations = []string{dest}
	if err := os.MkdirAll(cfg.FileRoots[0], 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(cfg.StateFile)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	audit, err := security.NewAudit(st, filepath.Join(base, "audit.log"), logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = audit.Close() })
	mgr := New(cfg, st, audit, logger)
	mgr.now = func() time.Time { return time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC) }
	return &env{mgr: mgr, cfg: cfg, store: st, dataDir: dataDir, dest: dest}
}

func TestCreateVerifyAndDeleteBackup(t *testing.T) {
	e := newEnv(t)
	if err := os.WriteFile(filepath.Join(e.dataDir, "kept.txt"), []byte("important"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec, err := e.mgr.Create(context.Background(), "manual", "admin", "req-1")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if rec.Status != "success" || rec.SHA256 == "" || rec.SizeBytes == 0 {
		t.Fatalf("unexpected record: %+v", rec)
	}
	if _, err := os.Stat(rec.Path); err != nil {
		t.Fatalf("backup file missing: %v", err)
	}
	verified, err := e.mgr.Verify(rec.ID)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if !verified.Verified {
		t.Fatal("backup not marked verified")
	}
	if err := e.mgr.Delete(context.Background(), rec.ID, "wrong", "admin", "req-2"); !errors.Is(err, ErrConfirmation) {
		t.Fatalf("delete without confirmation error = %v", err)
	}
	if err := e.mgr.Delete(context.Background(), rec.ID, rec.ID, "admin", "req-3"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := os.Stat(rec.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("backup file still exists after delete")
	}
	if _, err := e.mgr.Get(rec.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("record still present after delete: %v", err)
	}
}

func TestVerifyDetectsTampering(t *testing.T) {
	e := newEnv(t)
	if err := os.WriteFile(filepath.Join(e.dataDir, "file.txt"), []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec, err := e.mgr.Create(context.Background(), "manual", "admin", "")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(rec.Path, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("tampered")); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if _, err := e.mgr.Verify(rec.ID); !errors.Is(err, ErrVerify) {
		t.Fatalf("tampered backup verified: %v", err)
	}
}

func TestRestoreRequiresConfirmationAndRestoresFiles(t *testing.T) {
	e := newEnv(t)
	file := filepath.Join(e.dataDir, "app.conf")
	if err := os.WriteFile(file, []byte("original"), 0o640); err != nil {
		t.Fatal(err)
	}
	rec, err := e.mgr.Create(context.Background(), "manual", "admin", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("modified"), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := e.mgr.Restore(context.Background(), rec.ID, "nope", "admin", ""); !errors.Is(err, ErrConfirmation) {
		t.Fatalf("restore without confirmation error = %v", err)
	}
	result, err := e.mgr.Restore(context.Background(), rec.ID, "RESTORE "+rec.ID, "admin", "")
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if result["restored"] != true {
		t.Fatalf("unexpected restore result: %+v", result)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "original" {
		t.Fatalf("restored content = %q", data)
	}
	list, err := e.mgr.List()
	if err != nil {
		t.Fatal(err)
	}
	safety := 0
	for _, r := range list {
		if r.Kind == "pre-restore" {
			safety++
		}
	}
	if safety != 1 {
		t.Fatalf("expected one pre-restore safety backup, got %d", safety)
	}
	if _, err := os.Stat(e.cfg.StateFile + ".restored"); err != nil {
		t.Fatalf("restored state database was not staged: %v", err)
	}
}

func TestSchedules(t *testing.T) {
	e := newEnv(t)
	sched, err := e.mgr.CreateSchedule("@daily", 5, "admin", "")
	if err != nil {
		t.Fatalf("CreateSchedule: %v", err)
	}
	if sched.NextRun == nil || !sched.NextRun.After(e.mgr.now()) {
		t.Fatalf("next run not scheduled in the future: %+v", sched.NextRun)
	}
	if _, err := e.mgr.CreateSchedule("every second", 5, "admin", ""); err == nil {
		t.Fatal("invalid schedule accepted")
	}
	schedules, err := e.mgr.Schedules()
	if err != nil || len(schedules) != 1 {
		t.Fatalf("Schedules = %v, %v", schedules, err)
	}
	if err := e.mgr.DeleteSchedule(sched.ID); err != nil {
		t.Fatalf("DeleteSchedule: %v", err)
	}
	if err := e.mgr.DeleteSchedule(sched.ID); err == nil {
		t.Fatal("deleting a missing schedule did not fail")
	}
}

func TestNextRun(t *testing.T) {
	base := time.Date(2026, 3, 4, 10, 30, 0, 0, time.UTC)
	cases := []struct {
		spec string
		want time.Time
	}{
		{"@hourly", time.Date(2026, 3, 4, 11, 0, 0, 0, time.UTC)},
		{"@daily", time.Date(2026, 3, 5, 3, 0, 0, 0, time.UTC)},
		{"@every 2h", base.Add(2 * time.Hour)},
		{"23:15", time.Date(2026, 3, 4, 23, 15, 0, 0, time.UTC)},
		{"09:00", time.Date(2026, 3, 5, 9, 0, 0, 0, time.UTC)},
	}
	for _, tc := range cases {
		got, err := nextRun(tc.spec, base)
		if err != nil {
			t.Fatalf("nextRun(%q): %v", tc.spec, err)
		}
		if !got.Equal(tc.want) {
			t.Fatalf("nextRun(%q) = %v, want %v", tc.spec, got, tc.want)
		}
	}
	for _, bad := range []string{"", "@minutely", "@every 1m", "25:00", "12:99", "tomorrow"} {
		if _, err := nextRun(bad, base); err == nil {
			t.Fatalf("nextRun(%q) accepted an invalid schedule", bad)
		}
	}
}
