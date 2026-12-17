// Package store provides local durable state for DinhoOS Core using bbolt.
//
// The database is intentionally embedded: a home server has a single writer,
// and avoiding an external database removes an entire attack surface and
// operational dependency. All values are JSON encoded for forward-compatible
// migrations. Secrets are never stored here except password hashes and
// session token hashes.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	bolt "go.etcd.io/bbolt"
)

// Bucket names. Keep stable; migrations rely on them.
const (
	BucketMeta      = "meta"
	BucketUsers     = "users"
	BucketSessions  = "sessions"
	BucketAudit     = "audit"
	BucketSettings  = "settings"
	BucketApps      = "apps"
	BucketBackups   = "backups"
	BucketSchedules = "backup_schedules"
	BucketUpdates   = "updates"
	BucketEvents    = "events"
)

var allBuckets = []string{
	BucketMeta, BucketUsers, BucketSessions, BucketAudit,
	BucketSettings, BucketApps, BucketBackups, BucketSchedules,
	BucketUpdates, BucketEvents,
}

const schemaVersion = 1

// Store wraps an embedded bbolt database.
type Store struct {
	db *bolt.DB
}

// Open opens (and creates if needed) the state database.
func Open(path string) (*Store, error) {
	db, err := bolt.Open(path, 0o600, &bolt.Options{Timeout: 5 * time.Second})
	if err != nil {
		return nil, fmt.Errorf("open state database: %w", err)
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) migrate() error {
	return s.db.Update(func(tx *bolt.Tx) error {
		for _, name := range allBuckets {
			if _, err := tx.CreateBucketIfNotExists([]byte(name)); err != nil {
				return fmt.Errorf("create bucket %s: %w", name, err)
			}
		}
		meta := tx.Bucket([]byte(BucketMeta))
		if v := meta.Get([]byte("schema_version")); v != nil {
			var current int
			if err := json.Unmarshal(v, &current); err != nil {
				return fmt.Errorf("corrupt schema version: %w", err)
			}
			if current > schemaVersion {
				return fmt.Errorf("state database schema %d is newer than supported %d", current, schemaVersion)
			}
		}
		if err := putTx(meta, "schema_version", schemaVersion); err != nil {
			return err
		}
		return putTx(meta, "last_opened", time.Now().UTC())
	})
}

// Close flushes and closes the database.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Put stores an arbitrary JSON-encodable value.
func (s *Store) Put(bucket, key string, value any) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(bucket))
		if b == nil {
			return fmt.Errorf("unknown bucket %q", bucket)
		}
		return putTx(b, key, value)
	})
}

// Get loads a value into dst.
func (s *Store) Get(bucket, key string, dst any) (bool, error) {
	var found bool
	err := s.db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(bucket))
		if b == nil {
			return fmt.Errorf("unknown bucket %q", bucket)
		}
		raw := b.Get([]byte(key))
		if raw == nil {
			return nil
		}
		found = true
		return json.Unmarshal(raw, dst)
	})
	return found, err
}

// Delete removes a key.
func (s *Store) Delete(bucket, key string) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(bucket))
		if b == nil {
			return fmt.Errorf("unknown bucket %q", bucket)
		}
		return b.Delete([]byte(key))
	})
}

// ForEach iterates all key/value pairs in a bucket. The callback must not
// retain the byte slices.
func (s *Store) ForEach(bucket string, fn func(key string, value []byte) error) error {
	return s.db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(bucket))
		if b == nil {
			return fmt.Errorf("unknown bucket %q", bucket)
		}
		return b.ForEach(func(k, v []byte) error {
			if v == nil { // nested bucket
				return nil
			}
			return fn(string(k), v)
		})
	})
}

// Count returns the number of keys in a bucket.
func (s *Store) Count(bucket string) (int, error) {
	var n int
	err := s.db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte(bucket))
		if b == nil {
			return fmt.Errorf("unknown bucket %q", bucket)
		}
		n = b.Stats().KeyN
		return nil
	})
	return n, err
}

// List decodes up to limit values into a slice.
func (s *Store) List(bucket string, limit int, dst any) error {
	// dst is a pointer to a slice.
	var items []json.RawMessage
	err := s.ForEach(bucket, func(_ string, v []byte) error {
		if limit > 0 && len(items) >= limit {
			return nil
		}
		cp := make([]byte, len(v))
		copy(cp, v)
		items = append(items, cp)
		return nil
	})
	if err != nil {
		return err
	}
	// Re-marshal as an array.
	arr, err := json.Marshal(items)
	if err != nil {
		return err
	}
	return json.Unmarshal(arr, dst)
}

// Update runs a raw transaction. Prefer typed helpers.
func (s *Store) Update(fn func(tx *bolt.Tx) error) error {
	return s.db.Update(fn)
}

// SnapshotTo writes a consistent copy of the database to w. It is used for
// backups so a live service never produces a torn database file.
func (s *Store) SnapshotTo(w io.Writer) error {
	return s.db.View(func(tx *bolt.Tx) error {
		_, err := tx.WriteTo(w)
		return err
	})
}

// View runs a read-only transaction.
func (s *Store) View(fn func(tx *bolt.Tx) error) error {
	return s.db.View(fn)
}

func putTx(b *bolt.Bucket, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode %s: %w", key, err)
	}
	if err := b.Put([]byte(key), raw); err != nil {
		return fmt.Errorf("write %s: %w", key, err)
	}
	return nil
}

// IsNotFound is a convenience for callers that treat a missing value as an
// error. It currently maps only nil; retained for API clarity.
func IsNotFound(err error) bool { return errors.Is(err, ErrNotFound) }

// ErrNotFound indicates a requested record does not exist.
var ErrNotFound = errors.New("record not found")
