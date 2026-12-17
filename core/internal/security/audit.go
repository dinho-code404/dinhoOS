package security

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/dinhoos/dinhoos/core/internal/store"
)

// Audit records security-relevant events both in the state database (for the
// dashboard) and in an append-only file (for offline forensics).
type Audit struct {
	store  *store.Store
	logger *slog.Logger
	path   string
	mu     sync.Mutex
	file   *os.File
}

// MaxAuditEvents bounds stored events; older entries are pruned.
const MaxAuditEvents = 5000

// NewAudit opens the audit log file (creating parent directories).
func NewAudit(st *store.Store, path string, logger *slog.Logger) (*Audit, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create audit log directory: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
	if err != nil {
		return nil, fmt.Errorf("open audit log: %w", err)
	}
	return &Audit{store: st, logger: logger, path: path, file: f}, nil
}

// Record writes one event. Errors are returned so callers can decide whether
// a failed audit write blocks a privileged action.
func (a *Audit) Record(ctx context.Context, e store.AuditEvent) error {
	if e.ID == "" {
		e.ID = NewID(8)
	}
	if e.Time.IsZero() {
		e.Time = time.Now().UTC()
	}
	if e.Result == "" {
		e.Result = "success"
	}
	key := fmt.Sprintf("%020d-%s", e.Time.UnixNano(), e.ID)

	if err := a.store.Put(store.BucketAudit, key, e); err != nil {
		return fmt.Errorf("store audit event: %w", err)
	}
	a.prune()

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.file == nil {
		return nil
	}
	line, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("encode audit event: %w", err)
	}
	if _, err := a.file.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("append audit log: %w", err)
	}
	if err := a.file.Sync(); err != nil {
		return fmt.Errorf("sync audit log: %w", err)
	}
	return nil
}

func (a *Audit) prune() {
	var keys []string
	_ = a.store.ForEach(store.BucketAudit, func(k string, _ []byte) error {
		keys = append(keys, k)
		return nil
	})
	if len(keys) <= MaxAuditEvents {
		return
	}
	for _, k := range keys[:len(keys)-MaxAuditEvents] {
		if err := a.store.Delete(store.BucketAudit, k); err != nil {
			a.logger.Warn("audit prune failed", "error", err)
			return
		}
	}
}

// List returns up to limit events, newest first.
func (a *Audit) List(limit int) ([]store.AuditEvent, error) {
	var keys []string
	if err := a.store.ForEach(store.BucketAudit, func(k string, _ []byte) error {
		keys = append(keys, k)
		return nil
	}); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > len(keys) {
		limit = len(keys)
	}
	out := make([]store.AuditEvent, 0, limit)
	for i := len(keys) - 1; i >= 0 && len(out) < limit; i-- {
		var e store.AuditEvent
		found, err := a.store.Get(store.BucketAudit, keys[i], &e)
		if err != nil {
			return nil, err
		}
		if found {
			out = append(out, e)
		}
	}
	return out, nil
}

// CountFailures returns failed auth events since t matching the action.
func (a *Audit) CountFailures(action string, since time.Time) (int, error) {
	events, err := a.List(MaxAuditEvents)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, e := range events {
		if e.Time.Before(since) {
			continue
		}
		if e.Result == "failure" && (action == "" || e.Action == action) {
			n++
		}
	}
	return n, nil
}

// Close closes the audit file.
func (a *Audit) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.file == nil {
		return nil
	}
	err := a.file.Close()
	a.file = nil
	return err
}

// ErrAuditUnavailable indicates audit logging failed.
var ErrAuditUnavailable = errors.New("audit logging unavailable")
