package api

import (
	"errors"
	"net/http"

	"github.com/dinhoos/dinhoos/core/internal/backups"
	"github.com/dinhoos/dinhoos/core/internal/store"
)

func (s *Server) handleBackups(w http.ResponseWriter, r *http.Request, a *authContext) {
	list, err := s.backups.List()
	if err != nil {
		s.mapError(w, r, err)
		return
	}
	if list == nil {
		list = []store.BackupRecord{}
	}
	writeOK(w, r, map[string]any{
		"backups": list, "sources": s.backups.Sources(),
		"destinations": s.cfg.BackupDestinations,
	})
}

func (s *Server) handleBackupCreate(w http.ResponseWriter, r *http.Request, a *authContext) {
	rec, err := s.backups.Create(r.Context(), "manual", a.User.Username, requestID(r))
	if err != nil {
		s.mapError(w, r, err)
		return
	}
	writeCreated(w, r, rec)
}

func (s *Server) handleBackup(w http.ResponseWriter, r *http.Request, a *authContext) {
	rec, err := s.backups.Get(r.PathValue("id"))
	if err != nil {
		writeError(w, r, http.StatusNotFound, "backup_not_found", "backup not found", nil)
		return
	}
	writeOK(w, r, rec)
}

func (s *Server) handleBackupVerify(w http.ResponseWriter, r *http.Request, a *authContext) {
	rec, err := s.backups.Verify(r.PathValue("id"))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "verification_failed", err.Error(), nil)
		return
	}
	s.recordAudit(r, a.User.Username, "backup.verify", rec.ID, "success", nil)
	writeOK(w, r, rec)
}

func (s *Server) handleBackupRestore(w http.ResponseWriter, r *http.Request, a *authContext) {
	var req struct {
		Confirm string `json:"confirm"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	res, err := s.backups.Restore(r.Context(), r.PathValue("id"), req.Confirm, a.User.Username, requestID(r))
	if err != nil {
		if errors.Is(err, backups.ErrConfirmation) {
			writeError(w, r, http.StatusBadRequest, "confirmation_required", err.Error(), nil)
			return
		}
		writeError(w, r, http.StatusBadRequest, "restore_failed", err.Error(), nil)
		return
	}
	writeOK(w, r, res)
}

func (s *Server) handleBackupDelete(w http.ResponseWriter, r *http.Request, a *authContext) {
	id := r.PathValue("id")
	if err := s.backups.Delete(r.Context(), id, r.URL.Query().Get("confirm"), a.User.Username, requestID(r)); err != nil {
		if errors.Is(err, backups.ErrConfirmation) {
			writeError(w, r, http.StatusBadRequest, "confirmation_required", err.Error(), nil)
			return
		}
		writeError(w, r, http.StatusBadRequest, "delete_failed", err.Error(), nil)
		return
	}
	writeOK(w, r, map[string]any{"deleted": true, "id": id})
}

func (s *Server) handleBackupSchedules(w http.ResponseWriter, r *http.Request, a *authContext) {
	list, err := s.backups.Schedules()
	if err != nil {
		s.mapError(w, r, err)
		return
	}
	if list == nil {
		list = nil
	}
	writeOK(w, r, list)
}

func (s *Server) handleBackupScheduleCreate(w http.ResponseWriter, r *http.Request, a *authContext) {
	var req struct {
		Cron string `json:"cron"`
		Keep int    `json:"keep"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	sched, err := s.backups.CreateSchedule(req.Cron, req.Keep, a.User.Username, requestID(r))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_schedule", err.Error(), nil)
		return
	}
	writeCreated(w, r, sched)
}

func (s *Server) handleBackupScheduleDelete(w http.ResponseWriter, r *http.Request, a *authContext) {
	id := r.PathValue("id")
	if err := s.backups.DeleteSchedule(id); err != nil {
		writeError(w, r, http.StatusNotFound, "schedule_not_found", "schedule not found", nil)
		return
	}
	s.recordAudit(r, a.User.Username, "backup.schedule.delete", id, "success", nil)
	writeOK(w, r, map[string]any{"deleted": true, "id": id})
}
