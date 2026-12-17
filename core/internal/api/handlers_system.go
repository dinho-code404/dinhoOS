package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dinhoos/dinhoos/core/internal/httpx"
	"github.com/dinhoos/dinhoos/core/internal/privileged"
	"github.com/dinhoos/dinhoos/core/internal/store"
)

func (s *Server) writeServiceError(w http.ResponseWriter, r *http.Request, err error) {
	var oe *privileged.OpError
	switch {
	case errors.As(err, &oe):
		writeError(w, r, http.StatusBadRequest, oe.Code, oe.Message, nil)
	case errors.Is(err, privileged.ErrUnavailable):
		writeError(w, r, http.StatusServiceUnavailable, "helper_unavailable",
			"the privileged helper is unavailable; check dinhoos-helper.service", nil)
	default:
		s.mapError(w, r, err)
	}
}

func (s *Server) handleSystemInfo(w http.ResponseWriter, r *http.Request, a *authContext) {
	writeOK(w, r, s.system.Info(r.Context()))
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request, a *authContext) {
	writeOK(w, r, s.collector.Latest())
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request, a *authContext) {
	minutes := 60
	if v := r.URL.Query().Get("minutes"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 1440 {
			minutes = n
		}
	}
	points := 240
	if v := r.URL.Query().Get("points"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 1800 {
			points = n
		}
	}
	since := time.Now().UTC().Add(-time.Duration(minutes) * time.Minute)
	writeOK(w, r, s.collector.History(since, points))
}

func (s *Server) handleProcesses(w http.ResponseWriter, r *http.Request, a *authContext) {
	limit := 25
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 200 {
			limit = n
		}
	}
	procs, err := s.collector.Processes(limit)
	if err != nil {
		s.mapError(w, r, err)
		return
	}
	writeOK(w, r, procs)
}

func (s *Server) handleSystemHealth(w http.ResponseWriter, r *http.Request, a *authContext) {
	snap := s.collector.Latest()
	checks := s.system.Health(r.Context(), snap)
	info := s.system.Info(r.Context())
	writeOK(w, r, map[string]any{
		"checks": checks,
		"timestamp": snap.Timestamp,
		"rebootRequired": info.RebootNeeded,
	})
}

func (s *Server) handleReboot(w http.ResponseWriter, r *http.Request, a *authContext) {
	s.power(w, r, a, "reboot")
}

func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request, a *authContext) {
	s.power(w, r, a, "shutdown")
}

func (s *Server) power(w http.ResponseWriter, r *http.Request, a *authContext, action string) {
	var req struct {
		DelaySeconds int  `json:"delaySeconds"`
		Confirm      bool `json:"confirm"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if !req.Confirm {
		writeError(w, r, http.StatusBadRequest, "confirmation_required", "set confirm=true to schedule a system power action", nil)
		return
	}
	if req.DelaySeconds < 0 || req.DelaySeconds > 600 {
		writeError(w, r, http.StatusBadRequest, "invalid_delay", "delaySeconds must be between 0 and 600", nil)
		return
	}
	if err := s.system.Power(r.Context(), action, req.DelaySeconds); err != nil {
		s.writeServiceError(w, r, err)
		return
	}
	s.recordAudit(r, a.User.Username, "system."+action, "", "success", map[string]any{"delaySeconds": req.DelaySeconds})
	writeOK(w, r, map[string]any{"scheduled": true, "action": action, "delaySeconds": req.DelaySeconds})
}

func (s *Server) handleServices(w http.ResponseWriter, r *http.Request, a *authContext) {
	units, err := s.system.Services(r.Context())
	if err != nil {
		s.mapError(w, r, err)
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if q != "" {
		filtered := units[:0]
		for _, u := range units {
			if strings.Contains(strings.ToLower(u.Name), q) || strings.Contains(strings.ToLower(u.Description), q) {
				filtered = append(filtered, u)
			}
		}
		units = filtered
	}
	limit, _ := httpx.Pagination(r, 200, 1000)
	if len(units) > limit {
		units = units[:limit]
	}
	writeOK(w, r, units)
}

func (s *Server) handleService(w http.ResponseWriter, r *http.Request, a *authContext) {
	name := r.PathValue("name")
	info, err := s.system.Service(r.Context(), name)
	if err != nil {
		s.writeServiceError(w, r, err)
		return
	}
	writeOK(w, r, info)
}

func (s *Server) handleServiceAction(w http.ResponseWriter, r *http.Request, a *authContext) {
	name := r.PathValue("name")
	action := r.PathValue("action")
	switch action {
	case "start", "stop", "restart", "reload":
	default:
		writeError(w, r, http.StatusBadRequest, "invalid_action", "supported actions: start, stop, restart, reload", nil)
		return
	}
	if err := s.system.Action(r.Context(), name, action); err != nil {
		s.recordAudit(r, a.User.Username, "service."+action, name, "failure", map[string]any{"error": err.Error()})
		s.writeServiceError(w, r, err)
		return
	}
	s.recordAudit(r, a.User.Username, "service."+action, name, "success", nil)
	writeOK(w, r, map[string]any{"name": name, "action": action, "status": "ok"})
}

func (s *Server) handleUpdates(w http.ResponseWriter, r *http.Request, a *authContext) {
	info, history, err := s.system.Updates(r.Context())
	if info.Packages == nil {
		info.Packages = []privileged.Package{}
	}
	resp := map[string]any{
		"info": info, "history": history,
		"helperAvailable": !errors.Is(err, privileged.ErrUnavailable),
		"rebootRequired": s.system.Info(r.Context()).RebootNeeded,
	}
	if err != nil && !errors.Is(err, privileged.ErrUnavailable) {
		s.mapError(w, r, err)
		return
	}
	writeOK(w, r, resp)
}

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request, a *authContext) {
	info, _, err := s.system.Updates(r.Context())
	if err != nil {
		s.writeServiceError(w, r, err)
		return
	}
	writeOK(w, r, info)
}

func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request, a *authContext) {
	var req struct {
		Confirm bool `json:"confirm"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if !req.Confirm {
		writeError(w, r, http.StatusBadRequest, "confirmation_required",
			"set confirm=true to start a full system upgrade", nil)
		return
	}
	job, err := s.system.ApplyUpdate(r.Context(), a.User.Username)
	if err != nil {
		s.writeServiceError(w, r, err)
		return
	}
	s.recordAudit(r, a.User.Username, "system.update.apply", job.ID, "success", map[string]any{"logPath": job.LogPath})
	writeOK(w, r, job)
}

func (s *Server) handleUpdateJob(w http.ResponseWriter, r *http.Request, a *authContext) {
	id := r.PathValue("id")
	var job privileged.Job
	if err := s.helper.Call(r.Context(), privileged.OpJobGet, map[string]string{"id": id}, &job); err != nil {
		s.writeServiceError(w, r, err)
		return
	}
	s.system.SyncUpdateJob(r.Context(), job)
	writeOK(w, r, job)
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request, a *authContext) {
	st := store.DefaultSettings()
	if found, err := s.store.Get(store.BucketSettings, "instance", &st); err != nil {
		s.mapError(w, r, err)
		return
	} else if !found {
		st = store.DefaultSettings()
	}
	writeOK(w, r, map[string]any{
		"settings": st,
		"readOnly": map[string]any{
			"dataDir": s.cfg.DataDir, "appsDir": s.cfg.AppsDir,
			"catalogDir": s.cfg.CatalogDir, "fileRoots": s.files.Roots(),
			"secureCookies": s.cfg.SecureCookies, "version": s.version,
			"sessionIdleMinutes": s.cfg.SessionIdleMinutes,
			"sessionMaxHours": s.cfg.SessionMaxHours,
		},
	})
}

func (s *Server) handleSettingsUpdate(w http.ResponseWriter, r *http.Request, a *authContext) {
	var req struct {
		LoginBanner string `json:"loginBanner"`
		BackupKeep  int    `json:"backupKeep"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if len(req.LoginBanner) > 500 {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "login banner must be at most 500 characters", nil)
		return
	}
	if strings.ContainsAny(req.LoginBanner, "\x00\r") {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "login banner contains control characters", nil)
		return
	}
	if req.BackupKeep < 1 || req.BackupKeep > 100 {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "backupKeep must be between 1 and 100", nil)
		return
	}
	st := store.DefaultSettings()
	st.LoginBanner = req.LoginBanner
	st.BackupKeep = req.BackupKeep
	st.UpdatedAt = time.Now().UTC()
	st.UpdatedBy = a.User.Username
	if err := s.store.Put(store.BucketSettings, "instance", st); err != nil {
		s.mapError(w, r, err)
		return
	}
	s.recordAudit(r, a.User.Username, "settings.update", "instance", "success", map[string]any{
		"backupKeep": req.BackupKeep, "bannerChanged": req.LoginBanner != "",
	})
	writeOK(w, r, st)
}
