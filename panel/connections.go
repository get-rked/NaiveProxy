package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

func (s *server) connections(w http.ResponseWriter, r *http.Request) {
	if s.manager == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "connection inventory is unavailable"})
		return
	}
	var result struct {
		Connections []panelConnection `json:"connections"`
	}
	if err := s.manager.call(r.Context(), "connections.list", nil, &result); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "connection inventory is unavailable"})
		return
	}
	if result.Connections == nil {
		result.Connections = []panelConnection{}
	}
	writeJSON(w, http.StatusOK, result)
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
	if input.HTTP3 == nil || len(input.Domain) < 4 || !strings.Contains(input.Domain, ".") || !validDNSName(input.Domain) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid domain"})
		return
	}
	if s.manager == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "connection management is unavailable"})
		return
	}
	var result struct {
		OperationID string `json:"operation_id"`
		Status string `json:"status"`
	}
	if err := s.manager.call(r.Context(), "connection.update", input, &result); err != nil ||
		!panelOperationIDPattern.MatchString(result.OperationID) || result.Status != "accepted" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "connection change could not be started"})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"status": result.Status,
		"operation_id": result.OperationID,
	})
}
