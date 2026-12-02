package main

import "net/http"

func (s *server) managerHealth(w http.ResponseWriter, r *http.Request) {
	if s.manager == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status":"unavailable"})
		return
	}
	var result map[string]string
	if err := s.manager.call(r.Context(), "health", nil, &result); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status":"unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status":"available"})
}
