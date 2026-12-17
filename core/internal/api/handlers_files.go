package api

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/dinhoos/dinhoos/core/internal/files"
)

const maxEditableBytes = 1 << 20

func (s *Server) handleFileRoots(w http.ResponseWriter, r *http.Request, a *authContext) {
	writeOK(w, r, s.files.Roots())
}

func (s *Server) handleFileList(w http.ResponseWriter, r *http.Request, a *authContext) {
	path := r.URL.Query().Get("path")
	if path == "" {
		roots := s.files.Roots()
		if len(roots) == 0 {
			writeError(w, r, http.StatusInternalServerError, "no_roots", "no file roots are configured", nil)
			return
		}
		path = roots[0].Path
	}
	entries, err := s.files.List(path)
	if err != nil {
		s.writeFileError(w, r, err)
		return
	}
	parent := ""
	if path != "" {
		clean := filepath.Clean(path)
		for _, root := range s.files.Roots() {
			if clean != root.Path && strings.HasPrefix(clean, root.Path+string(filepath.Separator)) {
				parent = filepath.Dir(clean)
				break
			}
		}
	}
	writeOK(w, r, map[string]any{"path": filepath.Clean(path), "parent": parent, "entries": entries})
}

func (s *Server) handleFileStat(w http.ResponseWriter, r *http.Request, a *authContext) {
	entry, err := s.files.Stat(r.URL.Query().Get("path"))
	if err != nil {
		s.writeFileError(w, r, err)
		return
	}
	writeOK(w, r, entry)
}

func (s *Server) handleFileDownload(w http.ResponseWriter, r *http.Request, a *authContext) {
	f, info, err := s.files.Read(r.URL.Query().Get("path"))
	if err != nil {
		s.writeFileError(w, r, err)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": info.Name()}))
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

func (s *Server) handleFileContent(w http.ResponseWriter, r *http.Request, a *authContext) {
	path := r.URL.Query().Get("path")
	real, err := s.files.Resolve(path, true)
	if err != nil {
		s.writeFileError(w, r, err)
		return
	}
	info, err := os.Lstat(real)
	if err != nil {
		s.writeFileError(w, r, err)
		return
	}
	if !info.Mode().IsRegular() {
		writeError(w, r, http.StatusBadRequest, "not_a_file", "only regular files can be previewed", nil)
		return
	}
	if info.Size() > maxEditableBytes {
		writeError(w, r, http.StatusRequestEntityTooLarge, "file_too_large", "file exceeds the 1 MiB preview limit", nil)
		return
	}
	data, err := os.ReadFile(real)
	if err != nil {
		s.mapError(w, r, err)
		return
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		writeError(w, r, http.StatusUnsupportedMediaType, "binary_file", "binary files cannot be previewed", nil)
		return
	}
	writeOK(w, r, map[string]any{"path": real, "content": string(data), "size": info.Size(), "modified": info.ModTime().UTC()})
}

func (s *Server) handleFileWrite(w http.ResponseWriter, r *http.Request, a *authContext) {
	var req struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if len(req.Content) > maxEditableBytes {
		writeError(w, r, http.StatusRequestEntityTooLarge, "file_too_large", "content exceeds the 1 MiB edit limit", nil)
		return
	}
	real, err := s.files.Resolve(req.Path, true)
	if err != nil {
		s.writeFileError(w, r, err)
		return
	}
	info, err := os.Lstat(real)
	if err != nil {
		s.writeFileError(w, r, err)
		return
	}
	if !info.Mode().IsRegular() {
		writeError(w, r, http.StatusBadRequest, "not_a_file", "only regular files can be edited", nil)
		return
	}
	dir := filepath.Dir(real)
	tmp, err := os.CreateTemp(dir, ".dinhoos-edit-*")
	if err != nil {
		s.mapError(w, r, err)
		return
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(info.Mode().Perm()); err != nil {
		_ = tmp.Close()
		s.mapError(w, r, err)
		return
	}
	if _, err := tmp.WriteString(req.Content); err != nil {
		_ = tmp.Close()
		s.mapError(w, r, err)
		return
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		s.mapError(w, r, err)
		return
	}
	if err := tmp.Close(); err != nil {
		s.mapError(w, r, err)
		return
	}
	if err := os.Rename(tmpName, real); err != nil {
		s.mapError(w, r, err)
		return
	}
	s.recordAudit(r, a.User.Username, "file.write", real, "success", map[string]any{"bytes": len(req.Content)})
	writeOK(w, r, map[string]any{"saved": true, "path": real, "bytes": len(req.Content)})
}

func (s *Server) handleFileUpload(w http.ResponseWriter, r *http.Request, a *authContext) {
	r.Body = http.MaxBytesReader(w, r.Body, files.MaxUploadBytes+(4<<20))
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_upload", "could not parse multipart upload", nil)
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_upload", "multipart field 'file' is required", nil)
		return
	}
	defer file.Close()
	parent := r.FormValue("path")
	if parent == "" {
		roots := s.files.Roots()
		if len(roots) == 0 {
			writeError(w, r, http.StatusInternalServerError, "no_roots", "no file roots are configured", nil)
			return
		}
		parent = roots[0].Path
	}
	name := filepath.Base(strings.ReplaceAll(hdr.Filename, "\\", "/"))
	overwrite := r.FormValue("overwrite") == "true"
	entry, err := s.files.SaveUpload(parent, name, io.LimitReader(file, files.MaxUploadBytes+1), hdr.Size, overwrite)
	if err != nil {
		s.writeFileError(w, r, err)
		return
	}
	s.recordAudit(r, a.User.Username, "file.upload", entry.Path, "success", map[string]any{"bytes": entry.Size})
	writeCreated(w, r, entry)
}

func (s *Server) handleFileMkdir(w http.ResponseWriter, r *http.Request, a *authContext) {
	var req struct {
		Path string `json:"path"`
		Name string `json:"name"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	entry, err := s.files.CreateDir(req.Path, req.Name)
	if err != nil {
		s.writeFileError(w, r, err)
		return
	}
	s.recordAudit(r, a.User.Username, "file.mkdir", entry.Path, "success", nil)
	writeCreated(w, r, entry)
}

func (s *Server) handleFileRename(w http.ResponseWriter, r *http.Request, a *authContext) {
	var req struct {
		Path    string `json:"path"`
		NewName string `json:"newName"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if strings.ContainsAny(req.NewName, `/\`) || req.NewName == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_name", "newName must be a plain file name", nil)
		return
	}
	newPath := filepath.Join(filepath.Dir(req.Path), req.NewName)
	entry, err := s.files.Rename(req.Path, newPath)
	if err != nil {
		s.writeFileError(w, r, err)
		return
	}
	s.recordAudit(r, a.User.Username, "file.rename", req.Path, "success", map[string]any{"newPath": entry.Path})
	writeOK(w, r, entry)
}

func (s *Server) handleFileDelete(w http.ResponseWriter, r *http.Request, a *authContext) {
	path := r.URL.Query().Get("path")
	recursive := r.URL.Query().Get("recursive") == "true"
	confirm := r.URL.Query().Get("confirm")
	if path == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "path is required", nil)
		return
	}
	clean := filepath.Clean(path)
	if confirm != filepath.Base(clean) {
		writeError(w, r, http.StatusBadRequest, "confirmation_required",
			"confirm must equal the name of the item being deleted", nil)
		return
	}
	if err := s.files.Delete(clean, recursive); err != nil {
		s.writeFileError(w, r, err)
		return
	}
	s.recordAudit(r, a.User.Username, "file.delete", clean, "success", map[string]any{"recursive": recursive})
	writeOK(w, r, map[string]any{"deleted": true, "path": clean})
}

func (s *Server) writeFileError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, files.ErrOutsideRoots):
		writeError(w, r, http.StatusForbidden, "outside_roots", err.Error(), nil)
	case errors.Is(err, files.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "not_found", "file or directory not found", nil)
	case errors.Is(err, files.ErrExists):
		writeError(w, r, http.StatusConflict, "already_exists", "destination already exists", nil)
	case errors.Is(err, files.ErrNotEmpty):
		writeError(w, r, http.StatusConflict, "not_empty", "directory is not empty; pass recursive=true to delete everything inside", nil)
	case errors.Is(err, files.ErrInvalidName):
		writeError(w, r, http.StatusBadRequest, "invalid_name", "file name is invalid", nil)
	case errors.Is(err, files.ErrNotDir), errors.Is(err, files.ErrIsDir):
		writeError(w, r, http.StatusBadRequest, "invalid_target", err.Error(), nil)
	case errors.Is(err, os.ErrNotExist):
		writeError(w, r, http.StatusNotFound, "not_found", "file or directory not found", nil)
	default:
		s.mapError(w, r, err)
	}
}
