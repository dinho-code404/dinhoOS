package helper

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/dinhoos/dinhoos/core/internal/platform"
)

// writePackageSnapshot records explicitly installed packages before an
// upgrade so a rollback decision can be made with evidence.
func writePackageSnapshot(ctx context.Context, runner *platform.ExecRunner, updateDir string) error {
	if updateDir == "" {
		return nil
	}
	if err := os.MkdirAll(updateDir, 0o750); err != nil {
		return err
	}
	res, err := runner.Run(ctx, "pacman", "-Qqe")
	if err != nil {
		return err
	}
	path := filepath.Join(updateDir, "packages-"+time.Now().UTC().Format("20060102T150405Z")+".txt")
	return os.WriteFile(path, []byte(res.Stdout+"\n"), 0o640)
}

// snapshotEtc creates a gzipped tar of /etc before an OS upgrade. It is a
// best-effort recovery aid, not a substitute for a full backup.
func snapshotEtc(updateDir string) error {
	if updateDir == "" {
		return nil
	}
	if err := os.MkdirAll(updateDir, 0o750); err != nil {
		return err
	}
	path := filepath.Join(updateDir, "etc-"+time.Now().UTC().Format("20060102T150405Z")+".tar.gz")
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)

	root := "/etc"
	skipped := 0
	err = filepath.Walk(root, func(p string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			skipped++
			return nil
		}
		if p == root {
			return nil
		}
		// Avoid archiving volatile or secret-bearing runtime trees that are
		// not configuration.
		if strings.HasPrefix(p, "/etc/ssl/private") {
			return nil
		}
		link := ""
		if info.Mode()&os.ModeSymlink != 0 {
			if l, err := os.Readlink(p); err == nil {
				link = l
			}
		}
		hdr, err := tar.FileInfoHeader(info, link)
		if err != nil {
			skipped++
			return nil
		}
		hdr.Name = strings.TrimPrefix(p, "/")
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		src, err := os.Open(p)
		if err != nil {
			skipped++
			return nil
		}
		_, copyErr := io.Copy(tw, io.LimitReader(src, 512<<20))
		_ = src.Close()
		if copyErr != nil {
			skipped++
		}
		return nil
	})
	if err != nil {
		_ = tw.Close()
		_ = gz.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("finalize /etc snapshot: %w", err)
	}
	return nil
}
