package files

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newManager(t *testing.T) (*Manager, string) {
	t.Helper()
	root := t.TempDir()
	m, err := New([]string{root})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	return m, real
}

func TestResolveWithinRoot(t *testing.T) {
	m, root := newManager(t)
	target := filepath.Join(root, "notes.txt")
	if err := os.WriteFile(target, []byte("hello"), 0o640); err != nil {
		t.Fatal(err)
	}
	got, err := m.Resolve(target, true)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if got != target {
		t.Fatalf("Resolve = %q, want %q", got, target)
	}
}

func TestResolveRejectsOutsideRoots(t *testing.T) {
	m, _ := newManager(t)
	for _, p := range []string{"/etc/passwd", "/", "relative/path", ""} {
		if _, err := m.Resolve(p, true); !errors.Is(err, ErrOutsideRoots) {
			t.Fatalf("Resolve(%q) error = %v, want ErrOutsideRoots", p, err)
		}
	}
}

func TestResolveRejectsTraversal(t *testing.T) {
	m, root := newManager(t)
	escape := filepath.Join(root, "..", "..", "etc", "passwd")
	if _, err := m.Resolve(escape, true); !errors.Is(err, ErrOutsideRoots) {
		t.Fatalf("traversal path accepted: %v", err)
	}
}

func TestResolveRejectsSymlinkEscape(t *testing.T) {
	m, root := newManager(t)
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(secret, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := m.Resolve(link, true); !errors.Is(err, ErrOutsideRoots) {
		t.Fatalf("symlink escape accepted: %v", err)
	}
	if _, _, err := m.Read(link); err == nil {
		t.Fatal("Read followed a symlink outside the root")
	}
}

func TestListAndStat(t *testing.T) {
	m, root := newManager(t)
	if err := os.Mkdir(filepath.Join(root, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("data"), 0o640); err != nil {
		t.Fatal(err)
	}
	entries, err := m.List(root)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("List returned %d entries", len(entries))
	}
	if !entries[0].IsDir {
		t.Fatal("directories are not sorted first")
	}
	entry, err := m.Stat(filepath.Join(root, "a.txt"))
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if entry.Size != 4 || entry.Name != "a.txt" || !entry.Editable {
		t.Fatalf("unexpected entry: %+v", entry)
	}
}

func TestCreateDirAndRename(t *testing.T) {
	m, root := newManager(t)
	dir, err := m.CreateDir(root, "newdir")
	if err != nil {
		t.Fatalf("CreateDir: %v", err)
	}
	if !dir.IsDir {
		t.Fatal("created entry is not a directory")
	}
	if _, err := m.CreateDir(root, "newdir"); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate CreateDir error = %v", err)
	}
	file := filepath.Join(root, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	renamed, err := m.Rename(file, filepath.Join(root, "renamed.txt"))
	if err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if renamed.Name != "renamed.txt" {
		t.Fatalf("renamed entry = %q", renamed.Name)
	}
	if _, err := os.Stat(file); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("old name still exists after rename")
	}
}

func TestInvalidNamesRejected(t *testing.T) {
	m, root := newManager(t)
	for _, name := range []string{"", ".", "..", "a/b", `a\b`, "with\x00nul"} {
		if _, err := m.CreateDir(root, name); err == nil {
			t.Fatalf("name %q was accepted", name)
		}
	}
	if _, err := m.SaveUpload(root, "../escape.txt", strings.NewReader("x"), 1, false); err == nil {
		t.Fatal("upload path traversal was accepted")
	}
}

func TestDeleteRequiresEmptyUnlessRecursive(t *testing.T) {
	m, root := newManager(t)
	dir := filepath.Join(root, "dir")
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "child"), []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := m.Delete(dir, false); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("non-recursive delete of non-empty dir error = %v", err)
	}
	if err := m.Delete(dir, true); err != nil {
		t.Fatalf("recursive delete: %v", err)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("directory still exists after recursive delete")
	}
	if err := m.Delete(root, true); err == nil {
		t.Fatal("deleting a root itself was allowed")
	}
}

func TestSaveUpload(t *testing.T) {
	m, root := newManager(t)
	entry, err := m.SaveUpload(root, "upload.txt", strings.NewReader("payload"), 7, false)
	if err != nil {
		t.Fatalf("SaveUpload: %v", err)
	}
	if entry.Size != 7 {
		t.Fatalf("uploaded size = %d", entry.Size)
	}
	if _, err := m.SaveUpload(root, "upload.txt", strings.NewReader("x"), 1, false); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate upload error = %v", err)
	}
	if _, err := m.SaveUpload(root, "upload.txt", strings.NewReader("new"), 3, true); err != nil {
		t.Fatalf("overwrite upload: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(root, "upload.txt"))
	if err != nil || string(data) != "new" {
		t.Fatalf("overwritten content = %q, %v", data, err)
	}
}
