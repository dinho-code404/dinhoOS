package api

import (
	"net/http"
	"strings"

	"github.com/dinhoos/dinhoos/core/internal/storage"
)

func (s *Server) handleDisks(w http.ResponseWriter, r *http.Request, a *authContext) {
	disks, err := s.storage.Disks(r.Context())
	if err != nil {
		s.mapError(w, r, err)
		return
	}
	writeOK(w, r, map[string]any{
		"devices": storage.OSDisks(disks),
		"supportedFilesystems": storage.SupportedFilesystems(),
		"managedMountRoot": "/mnt/dinhoos",
	})
}

func (s *Server) handleMounts(w http.ResponseWriter, r *http.Request, a *authContext) {
	mounts, err := s.storage.Mounts(r.Context())
	if err != nil {
		s.mapError(w, r, err)
		return
	}
	writeOK(w, r, mounts)
}

func (s *Server) handleSmart(w http.ResponseWriter, r *http.Request, a *authContext) {
	device := r.URL.Query().Get("device")
	if device == "" {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "device query parameter is required", nil)
		return
	}
	info, err := s.storage.Smart(r.Context(), device)
	if err != nil {
		s.writeServiceError(w, r, err)
		return
	}
	writeOK(w, r, info)
}

func (s *Server) handleMount(w http.ResponseWriter, r *http.Request, a *authContext) {
	var req struct {
		Device     string `json:"device"`
		Mountpoint string `json:"mountpoint"`
		FSType     string `json:"fstype"`
		Confirm    bool   `json:"confirm"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if !req.Confirm {
		writeError(w, r, http.StatusBadRequest, "confirmation_required", "set confirm=true to mount a filesystem", nil)
		return
	}
	if err := s.storage.Mount(r.Context(), req.Device, req.Mountpoint, req.FSType); err != nil {
		s.writeServiceError(w, r, err)
		return
	}
	s.recordAudit(r, a.User.Username, "storage.mount", req.Device, "success", map[string]any{"mountpoint": req.Mountpoint, "fstype": req.FSType})
	writeOK(w, r, map[string]any{"mounted": true, "device": req.Device, "mountpoint": req.Mountpoint})
}

func (s *Server) handleUnmount(w http.ResponseWriter, r *http.Request, a *authContext) {
	var req struct {
		Mountpoint string `json:"mountpoint"`
		Confirm    bool   `json:"confirm"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if !req.Confirm {
		writeError(w, r, http.StatusBadRequest, "confirmation_required", "set confirm=true to unmount a filesystem", nil)
		return
	}
	if !strings.HasPrefix(req.Mountpoint, "/mnt/dinhoos/") {
		writeError(w, r, http.StatusBadRequest, "invalid_mountpoint", "only /mnt/dinhoos mounts are managed", nil)
		return
	}
	if err := s.storage.Unmount(r.Context(), req.Mountpoint); err != nil {
		s.writeServiceError(w, r, err)
		return
	}
	s.recordAudit(r, a.User.Username, "storage.unmount", req.Mountpoint, "success", nil)
	writeOK(w, r, map[string]any{"unmounted": true, "mountpoint": req.Mountpoint})
}
