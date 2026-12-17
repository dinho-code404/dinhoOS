// Package files implements a sandboxed file manager.
//
// Every path is resolved against a configured allowlist of roots. Symlinks
// that escape a root are rejected, so a link inside a shared folder cannot be
// used to read /etc/shadow.
package files

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

// Errors.
var (
	ErrOutsideRoots = errors.New("path is outside the allowed directories")
	ErrNotFound     = errors.New("file or directory not found")
	ErrExists       = errors.New("destination already exists")
	ErrNotDir       = errors.New("not a directory")
	ErrIsDir        = errors.New("is a directory")
	ErrNotEmpty     = errors.New("directory is not empty")
	ErrInvalidName  = errors.New("invalid file name")
)

// MaxUploadBytes is the per-file upload limit (1 GiB).
const MaxUploadBytes = 1 << 30

// Entry is a directory entry.
type Entry struct {
	Name       string    `json:"name"`
	Path       string    `json:"path"`
	IsDir      bool      `json:"isDir"`
	IsSymlink  bool      `json:"isSymlink"`
	LinkTarget string    `json:"linkTarget,omitempty"`
	Size       int64     `json:"size"`
	Modified   time.Time `json:"modified"`
	Mode       string    `json:"mode"`
	UID        int       `json:"uid,omitempty"`
	GID        int       `json:"gid,omitempty"`
	Editable   bool      `json:"editable"`
}

// Root is an authorized directory.
type Root struct {
	Path  string `json:"path"`
	Label string `json:"label"`
}

// Manager is the sandboxed file service.
type Manager struct {
	roots     []string
	maxUpload int64
}

// New creates a manager. Roots are canonicalized; nonexistent roots are
// skipped with an error returned so misconfiguration is visible.
func New(roots []string) (*Manager, error) {
	if len(roots) == 0 {
		return nil, errors.New("at least one file root is required")
	}
	var canonical []string
	for _, r := range roots {
		abs, err := filepath.Abs(r)
		if err != nil {
			return nil, fmt.Errorf("file root %q: %w", r, err)
		}
		abs = filepath.Clean(abs)
		if abs == "/" {
			return nil, errors.New("refusing to expose / as a file root")
		}
		if err := os.MkdirAll(abs, 0o750); err != nil {
			return nil, fmt.Errorf("create file root %q: %w", abs, err)
		}
		real, err := filepath.EvalSymlinks(abs)
		if err != nil {
			return nil, fmt.Errorf("resolve file root %q: %w", abs, err)
		}
		canonical = append(canonical, real)
	}
	return &Manager{roots: canonical, maxUpload: MaxUploadBytes}, nil
}

// Roots returns authorized roots.
func (m *Manager) Roots() []Root {
	out := make([]Root, 0, len(m.roots))
	for _, r := range m.roots {
		out = append(out, Root{Path: r, Label: filepath.Base(r)})
	}
	return out
}

// Resolve maps a user-supplied absolute path to a canonical path inside a
// root. If mustExist is false, the parent directory must still exist and be
// inside a root; the final component may be new.
func (m *Manager) Resolve(path string, mustExist bool) (string, error) {
	if path == "" || !filepath.IsAbs(path) {
		return "", fmt.Errorf("%w: path must be absolute", ErrOutsideRoots)
	}
	clean := filepath.Clean(path)
	if strings.ContainsRune(path, 0) {
		return "", ErrOutsideRoots
	}
	inside := func(p string) bool {
		for _, r := range m.roots {
			if p == r || strings.HasPrefix(p, r+string(filepath.Separator)) {
				return true
			}
		}
		return false
	}
	if !inside(clean) {
		return "", ErrOutsideRoots
	}
	if _, err := os.Lstat(clean); err == nil {
		real, err := filepath.EvalSymlinks(clean)
		if err != nil {
			return "", ErrOutsideRoots
		}
		if !inside(real) {
			return "", ErrOutsideRoots
		}
		if mustExist {
			return real, nil
		}
		return real, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(clean))
	if err != nil {
		return "", ErrNotFound
	}
	if !inside(parent) {
		return "", ErrOutsideRoots
	}
	return filepath.Join(parent, filepath.Base(clean)), nil
}

// List returns directory contents sorted directories-first.
func (m *Manager) List(path string) ([]Entry, error) {
	real, err := m.Resolve(path, true)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(real)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, ErrNotDir
	}
	items, err := os.ReadDir(real)
	if err != nil {
		return nil, err
	}
	entries := make([]Entry, 0, len(items))
	for _, item := range items {
		full := filepath.Join(real, item.Name())
		li, err := os.Lstat(full)
		if err != nil {
			continue // vanished during listing
		}
		e := Entry{
			Name: item.Name(), Path: full, IsDir: li.IsDir(),
			IsSymlink: li.Mode()&os.ModeSymlink != 0,
			Size: li.Size(), Modified: li.ModTime().UTC(),
			Mode: li.Mode().Perm().String(),
		}
		if e.IsSymlink {
			if target, err := os.Readlink(full); err == nil {
				e.LinkTarget = target
			}
		}
		if st, ok := li.Sys().(*syscall.Stat_t); ok {
			e.UID = int(st.Uid)
			e.GID = int(st.Gid)
		}
		// Symlinks are never editable through the manager.
		e.Editable = li.Mode().IsRegular() && li.Size() <= 5<<20 && isTextName(item.Name())
		entries = append(entries, e)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	return entries, nil
}

// Stat returns one entry.
func (m *Manager) Stat(path string) (Entry, error) {
	real, err := m.Resolve(path, true)
	if err != nil {
		return Entry{}, err
	}
	li, err := os.Lstat(real)
	if err != nil {
		return Entry{}, err
	}
	e := Entry{
		Name: filepath.Base(real), Path: real, IsDir: li.IsDir(),
		IsSymlink: li.Mode()&os.ModeSymlink != 0, Size: li.Size(),
		Modified: li.ModTime().UTC(), Mode: li.Mode().Perm().String(),
	}
	e.Editable = li.Mode().IsRegular() && li.Size() <= 5<<20 && isTextName(e.Name)
	if st, ok := li.Sys().(*syscall.Stat_t); ok {
		e.UID = int(st.Uid)
		e.GID = int(st.Gid)
	}
	return e, nil
}

// Read opens a file for download. The caller must close the file.
func (m *Manager) Read(path string) (*os.File, os.FileInfo, error) {
	real, err := m.Resolve(path, true)
	if err != nil {
		return nil, nil, err
	}
	info, err := os.Lstat(real)
	if err != nil {
		return nil, nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, nil, errors.New("only regular files can be downloaded")
	}
	f, err := os.Open(real)
	if err != nil {
		return nil, nil, err
	}
	return f, info, nil
}

// CreateDir creates a directory inside a root.
func (m *Manager) CreateDir(parent, name string) (Entry, error) {
	if err := validateName(name); err != nil {
		return Entry{}, err
	}
	base, err := m.Resolve(parent, true)
	if err != nil {
		return Entry{}, err
	}
	info, err := os.Stat(base)
	if err != nil {
		return Entry{}, err
	}
	if !info.IsDir() {
		return Entry{}, ErrNotDir
	}
	dest := filepath.Join(base, name)
	if _, err := os.Lstat(dest); err == nil {
		return Entry{}, ErrExists
	}
	if err := os.Mkdir(dest, 0o750); err != nil {
		return Entry{}, err
	}
	return m.Stat(dest)
}

// SaveUpload writes an uploaded stream to parent/name. It never overwrites
// unless overwrite is true, writes via a temporary file, and strips
// executable permission bits.
func (m *Manager) SaveUpload(parent, name string, r io.Reader, size int64, overwrite bool) (Entry, error) {
	if err := validateName(name); err != nil {
		return Entry{}, err
	}
	if size < 0 {
		size = 0
	}
	if size > m.maxUpload {
		return Entry{}, fmt.Errorf("file exceeds the %d byte upload limit", m.maxUpload)
	}
	base, err := m.Resolve(parent, true)
	if err != nil {
		return Entry{}, err
	}
	info, err := os.Stat(base)
	if err != nil {
		return Entry{}, err
	}
	if !info.IsDir() {
		return Entry{}, ErrNotDir
	}
	dest := filepath.Join(base, name)
	if _, err := os.Lstat(dest); err == nil && !overwrite {
		return Entry{}, ErrExists
	}
	if st, err := os.Stat(dest); err == nil && st.IsDir() {
		return Entry{}, ErrIsDir
	}
	tmp, err := os.CreateTemp(base, ".dinhoos-upload-*")
	if err != nil {
		return Entry{}, err
	}
	tmpName := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}()
	if err := tmp.Chmod(0o640); err != nil {
		return Entry{}, err
	}
	written, err := io.Copy(tmp, io.LimitReader(r, m.maxUpload+1))
	if err != nil {
		return Entry{}, err
	}
	if written > m.maxUpload {
		return Entry{}, fmt.Errorf("file exceeds the %d byte upload limit", m.maxUpload)
	}
	if err := tmp.Sync(); err != nil {
		return Entry{}, err
	}
	if err := tmp.Close(); err != nil {
		return Entry{}, err
	}
	if overwrite {
		_ = os.Remove(dest)
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return Entry{}, err
	}
	return m.Stat(dest)
}

// Rename moves or renames an entry within a root. Cross-root moves are
// rejected to keep permissions predictable.
func (m *Manager) Rename(oldPath, newPath string) (Entry, error) {
	src, err := m.Resolve(oldPath, true)
	if err != nil {
		return Entry{}, err
	}
	dst, err := m.Resolve(filepath.Join(filepath.Dir(newPath), filepath.Base(newPath)), false)
	if err != nil {
		return Entry{}, err
	}
	if err := validateName(filepath.Base(dst)); err != nil {
		return Entry{}, err
	}
	if src == dst {
		return m.Stat(src)
	}
	if !sameRoot(m.roots, src, dst) {
		return Entry{}, errors.New("cannot move files between different roots")
	}
	if _, err := os.Lstat(dst); err == nil {
		return Entry{}, ErrExists
	}
	if err := os.Rename(src, dst); err != nil {
		return Entry{}, err
	}
	return m.Stat(dst)
}

// Delete removes a file or directory. Non-empty directories require
// recursive=true; callers must confirm destructive intent.
func (m *Manager) Delete(path string, recursive bool) error {
	real, err := m.Resolve(path, true)
	if err != nil {
		return err
	}
	for _, r := range m.roots {
		if real == r {
			return errors.New("cannot delete an authorized root")
		}
	}
	info, err := os.Lstat(real)
	if err != nil {
		return err
	}
	if info.IsDir() && !info.Mode().IsRegular() {
		entries, err := os.ReadDir(real)
		if err != nil {
			return err
		}
		if len(entries) > 0 && !recursive {
			return ErrNotEmpty
		}
		if recursive {
			return os.RemoveAll(real)
		}
		return os.Remove(real)
	}
	return os.Remove(real)
}

func sameRoot(roots []string, a, b string) bool {
	rootOf := func(p string) string {
		for _, r := range roots {
			if p == r || strings.HasPrefix(p, r+string(filepath.Separator)) {
				return r
			}
		}
		return ""
	}
	return rootOf(a) != "" && rootOf(a) == rootOf(b)
}

func validateName(name string) error {
	if name == "" || name == "." || name == ".." {
		return ErrInvalidName
	}
	if strings.ContainsAny(name, "/\\\x00") {
		return ErrInvalidName
	}
	if len(name) > 255 {
		return ErrInvalidName
	}
	return nil
}

func isTextName(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".txt", ".md", ".json", ".yaml", ".yml", ".conf", ".cfg", ".ini", ".log",
		".csv", ".xml", ".html", ".css", ".js", ".ts", ".go", ".env", ".sh":
		return true
	}
	return false
}
