package api

import (
	"net/http"

	"github.com/dinhoos/dinhoos/core/internal/privileged"
)

func (s *Server) handleNetworkStatus(w http.ResponseWriter, r *http.Request, a *authContext) {
	st, err := s.network.Status(r.Context())
	if err != nil {
		s.mapError(w, r, err)
		return
	}
	writeOK(w, r, st)
}

func (s *Server) handleNetworkApply(w http.ResponseWriter, r *http.Request, a *authContext) {
	name := r.PathValue("name")
	var req struct {
		Method  string   `json:"method"`
		Address string   `json:"address"`
		Gateway string   `json:"gateway"`
		DNS     []string `json:"dns"`
		Confirm bool     `json:"confirm"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	if !req.Confirm {
		writeError(w, r, http.StatusBadRequest, "confirmation_required",
			"network changes require confirm=true; the previous configuration is restored automatically unless confirmed", nil)
		return
	}
	res, err := s.network.Apply(r.Context(), privileged.NetworkApplyArgs{
		Interface: name, Method: req.Method, Address: req.Address,
		Gateway: req.Gateway, DNS: req.DNS, Confirm: true,
	})
	if err != nil {
		s.writeServiceError(w, r, err)
		return
	}
	s.recordAudit(r, a.User.Username, "network.apply", name, "success", map[string]any{
		"method": req.Method, "address": req.Address, "gateway": req.Gateway, "dns": req.DNS,
	})
	writeOK(w, r, res)
}

func (s *Server) handleNetworkConfirm(w http.ResponseWriter, r *http.Request, a *authContext) {
	name := r.PathValue("name")
	if err := s.network.Confirm(r.Context(), name); err != nil {
		s.writeServiceError(w, r, err)
		return
	}
	s.recordAudit(r, a.User.Username, "network.confirm", name, "success", nil)
	writeOK(w, r, map[string]any{"confirmed": true, "interface": name})
}

func (s *Server) handleNetworkDiagnose(w http.ResponseWriter, r *http.Request, a *authContext) {
	var req struct {
		Target string `json:"target"`
		Count  int    `json:"count"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	res, err := s.network.Diagnose(r.Context(), req.Target, req.Count)
	if err != nil {
		s.writeServiceError(w, r, err)
		return
	}
	writeOK(w, r, res)
}
