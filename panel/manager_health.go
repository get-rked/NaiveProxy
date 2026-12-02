package main

import "net/http"

func (s *server) managerHealth(w http.ResponseWriter, r *http.Request) {
	if err := (panelServices{manager: s.manager}).Health(r.Context()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "available"})
}
