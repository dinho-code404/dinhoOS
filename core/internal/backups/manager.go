// Package backups creates, verifies and restores DinhoOS data backups.
//
// Backups contain application data, uploaded files and a consistent snapshot
// of the state database. They are written with mode 0600 and verified with
// SHA-256 before any restore.
package backups

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/dinhoos/dinhoos/core/internal/config"
	"github.com/dinhoos/dinhoos/core/internal/security"
	"github.com/dinhoos/dinhoos/core/internal/store"
)

// Errors.
var (
	ErrNotFound     = errors.New("backup not found")
	ErrBusy         = errors.New("another backup operation is in progress")
	ErrConfirmation = errors.New("explicit confirmation is required")
	ErrVerify       = errors.New("backup verification failed")
)

// Manager coordinates backups.
type Manager struct {
	cfg    config.Config
	store  *store.Store
	audit  *security.Audit
	logger *slog.Logger
	mu     sync.Mutex
	now    func() time.Time
}

// New creates a backup manager.
func New(cfg config.Config, st *store.Store, audit *security.Audit, logger *slog.Logger) *Manager {
	return &Manager{cfg: cfg, store: st, audit: audit, logger: logger, now: func() time.Time { return time.Now().UTC() }}
}

// Sources returns the managed paths included in backups.
func (m *Manager) Sources() []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range append([]string{m.cfg.DataDir}, m.cfg.FileRoots...) {
		p = filepath.Clean(p)
		if p == "" || p == "/" || seen[p] {
			continue
		}
		if isWithinAny(p, m.cfg.BackupDestinations) {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// Create writes a new archive.
func (m *Manager) Create(ctx context.Context, kind, actor, requestID string) (store.BackupRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.createLocked(ctx, kind, actor, requestID)
}

func (m *Manager) createLocked(ctx context.Context, kind, actor, requestID string) (store.BackupRecord, error) {
	if kind != "manual" && kind != "scheduled" && kind != "pre-restore" {
		kind = "manual"
	}
	dest, err := m.destination()
	if err != nil {
		return store.BackupRecord{}, err
	}
	now := m.now()
	id := fmt.Sprintf("%s-%s", now.Format("20060102T150405Z"), security.NewID(3))
	name := fmt.Sprintf("dinhoos-%s-%s.tar.gz", kind, id)
	finalPath := filepath.Join(dest, name)
	tmpPath := finalPath + ".part"
	rec := store.BackupRecord{
		ID: id, CreatedAt: now, Status: "running", Kind: kind,
		Sources: m.Sources(), Path: finalPath,
	}
	_ = m.store.Put(store.BucketBackups, "b-"+id, rec)

	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		m.fail(rec, err, actor, requestID)
		return rec, fmt.Errorf("create backup file: %w", err)
	}
	hasher := sha256.New()
	mw := io.MultiWriter(f, hasher)
	gz, _ := gzip.NewWriterLevel(mw, gzip.BestSpeed)
	tw := tar.NewWriter(gz)

	entries, walkErr := m.writeEntries(tw)
	if walkErr == nil {
		walkErr = tw.Close()
	} else {
		_ = tw.Close()
	}
	if walkErr == nil {
		walkErr = gz.Close()
	} else {
		_ = gz.Close()
	}
	if walkErr == nil {
		walkErr = f.Sync()
	}
	closeErr := f.Close()
	if walkErr == nil {
		walkErr = closeErr
	}
	if walkErr != nil {
		_ = os.Remove(tmpPath)
		m.fail(rec, walkErr, actor, requestID)
		return rec, walkErr
	}
	rec.SHA256 = hex.EncodeToString(hasher.Sum(nil))
	if err := os.Rename(tmpPath, finalPath); err != nil {
		m.fail(rec, err, actor, requestID)
		return rec, err
	}
	if st, err := os.Stat(finalPath); err == nil {
		rec.SizeBytes = st.Size()
	}
	rec.Status = "success"
	rec.FinishedAt = m.now()
	if err := m.store.Put(store.BucketBackups, "b-"+id, rec); err != nil {
		return rec, err
	}
	// Sidecar checksum for offline verification.
	_ = os.WriteFile(finalPath+".sha256", []byte(rec.SHA256+"  "+name+"\n"), 0o600)

	if err := m.prune(rec.Kind); err != nil {
		m.logger.Warn("backup pruning failed", "error", err)
	}
	m.recordAudit(ctx, actor, "backup.create", id, "success", requestID, map[string]any{
		"kind": kind, "sizeBytes": rec.SizeBytes, "entries": entries,
	})
	return rec, nil
}

func (m *Manager) fail(rec store.BackupRecord, cause error, actor, requestID string) {
	rec.Status = "failed"
	rec.Error = cause.Error()
	rec.FinishedAt = m.now()
	_ = m.store.Put(store.BucketBackups, "b-"+rec.ID, rec)
	m.recordAudit(context.Background(), actor, "backup.create", rec.ID, "failure", requestID, map[string]any{"error": cause.Error()})
}

// writeEntries walks sources and writes archive entries. It returns the
// number of files written.
func (m *Manager) writeEntries(tw *tar.Writer) (int, error) {
	statePath := filepath.Clean(m.cfg.StateFile)
	skipDirs := make([]string, 0, len(m.cfg.BackupDestinations))
	for _, d := range m.cfg.BackupDestinations {
		if abs, err := filepath.Abs(d); err == nil {
			skipDirs = append(skipDirs, filepath.Clean(abs))
		}
	}
	count := 0
	for _, source := range m.Sources() {
		root := filepath.Clean(source)
		err := filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
			if walkErr != nil {
				// Missing or unreadable entries are skipped; the archive stays
				// usable and the condition is visible in service logs.
				m.logger.Warn("backup walk skipped entry", "path", path, "error", walkErr)
				return nil
			}
			clean := filepath.Clean(path)
			if clean == statePath {
				return nil // added from a consistent snapshot below
			}
			for _, skip := range skipDirs {
				if clean == skip || strings.HasPrefix(clean, skip+string(filepath.Separator)) {
					if info.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
			}
			mode := info.Mode()
			if mode&os.ModeSocket != 0 || mode&os.ModeDevice != 0 || mode&os.ModeNamedPipe != 0 {
				return nil
			}
			link := ""
			if mode&os.ModeSymlink != 0 {
				if l, err := os.Readlink(path); err == nil {
					link = l
				}
			}
			hdr, err := tar.FileInfoHeader(info, link)
			if err != nil {
				return nil
			}
			hdr.Name = filepath.ToSlash(strings.TrimPrefix(clean, "/"))
			if info.IsDir() {
				hdr.Name += "/"
			}
			hdr.Format = tar.FormatPAX
			if err := tw.WriteHeader(hdr); err != nil {
				return err
			}
			count++
			if !mode.IsRegular() {
				return nil
			}
			f, err := os.Open(path)
			if err != nil {
				m.logger.Warn("backup could not read file", "path", path, "error", err)
				return nil
			}
			_, copyErr := io.Copy(tw, f)
			_ = f.Close()
			if copyErr != nil {
				return copyErr
			}
			return nil
		})
		if err != nil {
			return count, err
		}
	}
	// Consistent bbolt snapshot.
	if _, err := os.Stat(statePath); err == nil {
		tmp, err := os.CreateTemp(filepath.Dir(statePath), ".state-snapshot-*")
		if err != nil {
			return count, err
		}
		tmpName := tmp.Name()
		defer os.Remove(tmpName)
		if err := m.store.SnapshotTo(tmp); err != nil {
			_ = tmp.Close()
			return count, fmt.Errorf("snapshot state database: %w", err)
		}
		if err := tmp.Sync(); err != nil {
			_ = tmp.Close()
			return count, err
		}
		if _, err := tmp.Seek(0, io.SeekStart); err != nil {
			_ = tmp.Close()
			return count, err
		}
		st, err := tmp.Stat()
		if err != nil {
			_ = tmp.Close()
			return count, err
		}
		hdr := &tar.Header{
			Name: filepath.ToSlash(strings.TrimPrefix(statePath, "/")),
			Mode: 0o600, Size: st.Size(), ModTime: m.now(), Typeflag: tar.TypeReg,
			Format: tar.FormatPAX,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			_ = tmp.Close()
			return count, err
		}
		if _, err := io.Copy(tw, tmp); err != nil {
			_ = tmp.Close()
			return count, err
		}
		_ = tmp.Close()
		count++
	}
	return count, nil
}

func (m *Manager) destination() (string, error) {
	if len(m.cfg.BackupDestinations) == 0 {
		return "", errors.New("no backup destination is configured")
	}
	dest := m.cfg.BackupDestinations[0]
	if err := os.MkdirAll(dest, 0o750); err != nil {
		return "", fmt.Errorf("create backup destination: %w", err)
	}
	total, _, free, err := diskFree(dest)
	if err == nil && total > 0 && free < 1<<30 {
		return "", fmt.Errorf("backup destination has less than 1 GiB free")
	}
	return dest, nil
}

// List returns backups newest first.
func (m *Manager) List() ([]store.BackupRecord, error) {
	var out []store.BackupRecord
	if err := m.store.ForEach(store.BucketBackups, func(_ string, raw []byte) error {
		var rec store.BackupRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			return nil
		}
		out = append(out, rec)
		return nil
	}); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// Get returns a backup record.
func (m *Manager) Get(id string) (store.BackupRecord, error) {
	var rec store.BackupRecord
	found, err := m.store.Get(store.BucketBackups, "b-"+id, &rec)
	if err != nil {
		return rec, err
	}
	if !found {
		return rec, ErrNotFound
	}
	return rec, nil
}

// Verify recomputes the checksum and reads the full archive.
func (m *Manager) Verify(id string) (store.BackupRecord, error) {
	rec, err := m.Get(id)
	if err != nil {
		return rec, err
	}
	if rec.Status != "success" {
		return rec, fmt.Errorf("%w: backup did not complete successfully", ErrVerify)
	}
	f, err := os.Open(rec.Path)
	if err != nil {
		return rec, fmt.Errorf("%w: %v", ErrVerify, err)
	}
	defer f.Close()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, f); err != nil {
		return rec, err
	}
	if hex.EncodeToString(hasher.Sum(nil)) != rec.SHA256 {
		return rec, fmt.Errorf("%w: checksum mismatch", ErrVerify)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return rec, err
	}
	gz, err := gzip.NewReader(f)
	if err != nil {
		return rec, fmt.Errorf("%w: corrupt gzip stream", ErrVerify)
	}
	tr := tar.NewReader(gz)
	entries := 0
	for {
		_, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return rec, fmt.Errorf("%w: corrupt tar stream", ErrVerify)
		}
		entries++
	}
	_ = gz.Close()
	if entries == 0 {
		return rec, fmt.Errorf("%w: archive is empty", ErrVerify)
	}
	rec.Verified = true
	if err := m.store.Put(store.BucketBackups, "b-"+id, rec); err != nil {
		return rec, err
	}
	return rec, nil
}

// Restore extracts a backup over managed paths after making a safety backup.
// The state database cannot be safely replaced while Core is running, so it
// is staged and the response reports that a restart is required.
func (m *Manager) Restore(ctx context.Context, id, confirm, actor, requestID string) (map[string]any, error) {
	if confirm != "RESTORE "+id {
		return nil, fmt.Errorf("%w: type %q to continue", ErrConfirmation, "RESTORE "+id)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	if rec.Status != "success" {
		return nil, ErrVerify
	}
	// Always verify before touching data.
	if _, err := m.Verify(id); err != nil {
		return nil, err
	}
	safety, err := m.createLocked(ctx, "pre-restore", actor, requestID)
	if err != nil {
		return nil, fmt.Errorf("safety backup failed; restore aborted: %w", err)
	}
	staging := filepath.Join(m.cfg.DataDir, ".restore-"+id)
	_ = os.RemoveAll(staging)
	if err := os.MkdirAll(staging, 0o700); err != nil {
		return nil, err
	}
	defer os.RemoveAll(staging)

	f, err := os.Open(rec.Path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var extracted int
	var skipped []string
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		name := filepath.Clean(filepath.FromSlash(hdr.Name))
		if filepath.IsAbs(name) || strings.HasPrefix(name, ".."+string(filepath.Separator)) || name == ".." {
			return nil, fmt.Errorf("unsafe archive entry %q", hdr.Name)
		}
		target := filepath.Join(staging, name)
		if !strings.HasPrefix(target, staging+string(filepath.Separator)) {
			return nil, fmt.Errorf("unsafe archive entry %q", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o750); err != nil {
				return nil, err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
				return nil, err
			}
			mode := os.FileMode(hdr.Mode) & 0o770
			if mode == 0 {
				mode = 0o640
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
			if err != nil {
				return nil, err
			}
			if _, err := io.Copy(out, io.LimitReader(tr, 8<<30)); err != nil {
				_ = out.Close()
				return nil, err
			}
			if err := out.Close(); err != nil {
				return nil, err
			}
		case tar.TypeSymlink:
			if filepath.IsAbs(hdr.Linkname) {
				skipped = append(skipped, hdr.Name+" (absolute symlink)")
				continue
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
				return nil, err
			}
			_ = os.Remove(target)
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				skipped = append(skipped, hdr.Name)
				continue
			}
		default:
			continue
		}
		extracted++
	}

	statePath := filepath.Clean(m.cfg.StateFile)
	stagedState := filepath.Join(staging, strings.TrimPrefix(statePath, "/"))
	if _, err := os.Stat(stagedState); err == nil {
		pending := statePath + ".restored"
		if err := copyFile(stagedState, pending, 0o600); err != nil {
			return nil, fmt.Errorf("stage state database: %w", err)
		}
	}
	restored := 0
	for _, source := range m.Sources() {
		src := filepath.Join(staging, strings.TrimPrefix(source, "/"))
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if err := copyTree(src, source); err != nil {
			return nil, fmt.Errorf("restore %s: %w", source, err)
		}
		restored++
	}
	now := m.now()
	rec.RestoredAt = &now
	if err := m.store.Put(store.BucketBackups, "b-"+id, rec); err != nil {
		return nil, err
	}
	m.recordAudit(ctx, actor, "backup.restore", id, "success", requestID, map[string]any{
		"entries": extracted, "safetyBackup": safety.ID,
	})
	out := map[string]any{
		"restored": true, "entries": extracted, "safetyBackupId": safety.ID,
		"restartRequired": true,
		"note": "The state database was staged as " + statePath + ".restored. Stop dinhoos-core, move it into place, then start the service.",
	}
	if len(skipped) > 0 {
		out["skipped"] = skipped
	}
	return out, nil
}

// Delete removes a backup after confirmation.
func (m *Manager) Delete(ctx context.Context, id, confirm, actor, requestID string) error {
	if confirm != id {
		return fmt.Errorf("%w: type %q to delete the backup", ErrConfirmation, id)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, err := m.Get(id)
	if err != nil {
		return err
	}
	path := filepath.Clean(rec.Path)
	if !isWithinAny(path, m.cfg.BackupDestinations) {
		return errors.New("refusing to delete a file outside the backup destinations")
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	_ = os.Remove(path + ".sha256")
	if err := m.store.Delete(store.BucketBackups, "b-"+id); err != nil {
		return err
	}
	m.recordAudit(ctx, actor, "backup.delete", id, "success", requestID, nil)
	return nil
}

func (m *Manager) prune(kind string) error {
	keep := 10
	var st store.Settings
	if found, err := m.store.Get(store.BucketSettings, "instance", &st); err == nil && found && st.BackupKeep > 0 {
		keep = st.BackupKeep
	}
	// Keep the most recent successful backups plus all pre-restore ones.
	list, err := m.List()
	if err != nil {
		return err
	}
	success := make([]store.BackupRecord, 0)
	for _, r := range list {
		if r.Status == "success" && r.Kind != "pre-restore" {
			success = append(success, r)
		}
	}
	if len(success) <= keep {
		return nil
	}
	for _, old := range success[keep:] {
		if err := os.Remove(old.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
			continue
		}
		_ = os.Remove(old.Path + ".sha256")
		_ = m.store.Delete(store.BucketBackups, "b-"+old.ID)
	}
	return nil
}

// Schedules returns configured schedules.
func (m *Manager) Schedules() ([]store.BackupSchedule, error) {
	var out []store.BackupSchedule
	if err := m.store.ForEach(store.BucketSchedules, func(_ string, raw []byte) error {
		var s store.BackupSchedule
		if json.Unmarshal(raw, &s) == nil {
			out = append(out, s)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

// CreateSchedule adds a recurring backup.
func (m *Manager) CreateSchedule(spec string, keep int, actor, requestID string) (store.BackupSchedule, error) {
	if keep <= 0 || keep > 100 {
		keep = 10
	}
	next, err := nextRun(spec, m.now())
	if err != nil {
		return store.BackupSchedule{}, err
	}
	s := store.BackupSchedule{
		ID: security.NewID(4), Cron: spec, Sources: m.Sources(), Enabled: true,
		Keep: keep, CreatedAt: m.now(), NextRun: &next,
	}
	if err := m.store.Put(store.BucketSchedules, s.ID, s); err != nil {
		return s, err
	}
	m.recordAudit(context.Background(), actor, "backup.schedule.create", s.ID, "success", requestID, map[string]any{"cron": spec})
	return s, nil
}

// DeleteSchedule removes a schedule.
func (m *Manager) DeleteSchedule(id string) error {
	var s store.BackupSchedule
	found, err := m.store.Get(store.BucketSchedules, id, &s)
	if err != nil {
		return err
	}
	if !found {
		return errors.New("schedule not found")
	}
	return m.store.Delete(store.BucketSchedules, id)
}

// StartScheduler runs due schedules until ctx is cancelled.
func (m *Manager) StartScheduler(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.runDueSchedules(ctx)
		}
	}
}

func (m *Manager) runDueSchedules(ctx context.Context) {
	schedules, err := m.Schedules()
	if err != nil {
		m.logger.Error("read backup schedules", "error", err)
		return
	}
	for _, s := range schedules {
		if !s.Enabled || s.NextRun == nil || s.NextRun.After(m.now()) {
			continue
		}
		next, err := nextRun(s.Cron, m.now())
		if err != nil {
			m.logger.Error("invalid backup schedule", "id", s.ID, "error", err)
			continue
		}
		rec, err := m.Create(ctx, "scheduled", "scheduler", "")
		now := m.now()
		s.LastRun = &now
		s.NextRun = &next
		if err != nil {
			s.LastError = err.Error()
		} else {
			s.LastError = ""
			_ = rec
		}
		if err := m.store.Put(store.BucketSchedules, s.ID, s); err != nil {
			m.logger.Error("update backup schedule", "error", err)
		}
	}
}

// nextRun parses @hourly, @daily, @weekly, @every <duration>, or HH:MM.
func nextRun(spec string, from time.Time) (time.Time, error) {
	spec = strings.TrimSpace(spec)
	switch spec {
	case "@hourly":
		return from.Truncate(time.Hour).Add(time.Hour), nil
	case "@daily":
		y, m, d := from.Date()
		next := time.Date(y, m, d, 3, 0, 0, 0, from.Location()).Add(24 * time.Hour)
		return next, nil
	case "@weekly":
		next := from.AddDate(0, 0, 7-int(from.Weekday()))
		return time.Date(next.Year(), next.Month(), next.Day(), 3, 0, 0, 0, next.Location()), nil
	}
	if strings.HasPrefix(spec, "@every ") {
		d, err := time.ParseDuration(strings.TrimPrefix(spec, "@every "))
		if err != nil || d < 5*time.Minute || d > 30*24*time.Hour {
			return time.Time{}, errors.New("interval must be between 5m and 720h")
		}
		return from.Add(d), nil
	}
	var h, min int
	if n, err := fmt.Sscanf(spec, "%d:%d", &h, &min); n == 2 && err == nil {
		if h < 0 || h > 23 || min < 0 || min > 59 {
			return time.Time{}, errors.New("time must be HH:MM in 24-hour format")
		}
		y, mo, d := from.Date()
		next := time.Date(y, mo, d, h, min, 0, 0, from.Location())
		if !next.After(from) {
			next = next.Add(24 * time.Hour)
		}
		return next, nil
	}
	return time.Time{}, errors.New("schedule must be @hourly, @daily, @weekly, @every <duration>, or HH:MM")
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

func isWithinAny(path string, roots []string) bool {
	p := filepath.Clean(path)
	for _, r := range roots {
		abs, err := filepath.Abs(r)
		if err != nil {
			continue
		}
		abs = filepath.Clean(abs)
		if p == abs || strings.HasPrefix(p, abs+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func copyTree(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		link, err := os.Readlink(src)
		if err != nil {
			return err
		}
		_ = os.Remove(dst)
		return os.Symlink(link, dst)
	}
	if info.IsDir() {
		if err := os.MkdirAll(dst, info.Mode().Perm()); err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := copyTree(filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	return copyFile(src, dst, info.Mode().Perm())
}
