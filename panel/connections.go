package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
)

func (s *server) connections(w http.ResponseWriter, r *http.Request) {
	connections, err := (panelServices{manager: s.manager}).ListConnections(r.Context())
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "connection inventory is unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"connections": connections})
}

func (s *server) updateConnection(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var input struct {
		Domain string `json:"domain"`
		HTTP3 *bool `json:"http3"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	input.Domain = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(input.Domain)), ".")
	data, readErr := os.ReadFile(s.statusFile)
	var current settings
	if readErr != nil || json.Unmarshal(data, &current) != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "connection settings are unavailable"})
		return
	}
	if !strings.EqualFold(input.Domain, current.Server.Domain) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "DNS domain changes are only available through CLI"})
		return
	}
	if input.HTTP3 == nil || len(input.Domain) < 4 || !strings.Contains(input.Domain, ".") || !validDNSName(input.Domain) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid domain"})
		return
	}
	result, err := (panelServices{manager: s.manager}).UpdateConnection(r.Context(), input.Domain, *input.HTTP3)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "connection change could not be started"})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": result.Status, "operation_id": result.OperationID})
}
