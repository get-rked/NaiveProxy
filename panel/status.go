package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
)

func (s *server) status(w http.ResponseWriter, r *http.Request) {
	result := statusResponse{Status:"not_configured", Service:"unknown"}
	data, err := os.ReadFile(s.statusFile)
	var cfg settings
	if err == nil {
		if json.Unmarshal(data, &cfg) != nil { http.Error(w, "configuration file is invalid", http.StatusInternalServerError); return }
		result.Client=cfg.Server.Client
		result.UOT, result.TFO = cfg.Server.UOT, cfg.Server.TFO
		result.Domain, result.HTTP3, result.ListenPort, result.Status = cfg.Server.Domain, cfg.Server.HTTP3, cfg.Server.ListenPort, "configured"
	} else if !errors.Is(err, os.ErrNotExist) { http.Error(w, "cannot read configuration", http.StatusInternalServerError); return }
	result.UsersConfigured = cfg.UsersConfigured
	result.UserCount = cfg.UserCount
	if s.serviceCheck != nil { result.Service = s.serviceCheck(r.Context()) }
	writeJSON(w, http.StatusOK, result)
}
