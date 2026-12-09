package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

func (s *server) users(w http.ResponseWriter, r *http.Request) {
	users, err := (panelServices{manager: s.manager}).ListUsers(r.Context())
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "user directory is temporarily unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

func (s *server) userClientBundle(w http.ResponseWriter, r *http.Request) {
	username := r.PathValue("username")
	if !panelUsernamePattern.MatchString(username) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid username"})
		return
	}
	result, err := (panelServices{manager: s.manager}).UserClients(r.Context(), username)
	if errors.Is(err, errClientExportIncomplete) {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "client data is incomplete"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "client data is unavailable for this user"})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

type userClientBundleResponse struct {
	NaiveLink string `json:"naive_link"`
	ShadowrocketLink string `json:"shadowrocket_link"`
	NaiveQR string `json:"naive_qr"`
	ShadowrocketQR string `json:"shadowrocket_qr"`
}

func (s *server) createUser(w http.ResponseWriter, r *http.Request) {
	s.mutateUser(w, r, "users.create", true)
}

func (s *server) deleteUser(w http.ResponseWriter, r *http.Request) {
	s.mutateUser(w, r, "users.delete", false)
}

func (s *server) rotateUser(w http.ResponseWriter, r *http.Request) {
	s.mutateUser(w, r, "users.rotate", true)
}

func (s *server) updateUser(w http.ResponseWriter, r *http.Request) {
	s.mutateUser(w, r, "users.update", false)
}

func (s *server) mutateUser(w http.ResponseWriter, r *http.Request, operation string, passwordRequired bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var input struct {
		Username string `json:"username"`
		Password *string `json:"password,omitempty"`
		ExpiresAt string `json:"expires_at,omitempty"`
		TrafficLimitBytes int64 `json:"traffic_limit_bytes,omitempty"`
		Disabled bool `json:"disabled,omitempty"`
	}
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request"})
		return
	}
	if !panelUsernamePattern.MatchString(input.Username) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid username"})
		return
	}
	if passwordRequired && (input.Password == nil || !panelPasswordPattern.MatchString(*input.Password)) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid password"})
		return
	}
	if !passwordRequired && input.Password != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "password is not accepted for this operation"})
		return
	}
	if input.TrafficLimitBytes < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error":"invalid traffic limit"}); return
	}
	if input.ExpiresAt != "" {
		if _, err := time.Parse(time.RFC3339, input.ExpiresAt); err != nil { writeJSON(w, http.StatusBadRequest, map[string]string{"error":"invalid expiry"}); return }
	}
	if operation == "users.delete" && (input.ExpiresAt != "" || input.TrafficLimitBytes != 0 || input.Disabled) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error":"delete accepts only a username"}); return
	}
	result, err := (panelServices{manager: s.manager}).MutateUser(r.Context(), operation, input.Username, input.Password, input.ExpiresAt, input.TrafficLimitBytes, input.Disabled)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "user change could not be started"})
		return
	}
	if operation == "users.update" {
		writeJSON(w, http.StatusOK, map[string]string{"status":"updated", "username":input.Username})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"status": result.Status,
		"operation_id": result.OperationID,
		"username": result.Username,
	})
	if flusher, ok := w.(http.Flusher); ok { flusher.Flush() }
}

func (s *server) operationStatus(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !panelOperationIDPattern.MatchString(id) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid operation identifier"})
		return
	}
	result, err := (panelServices{manager: s.manager}).OperationStatus(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "operation status is unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, result)
}
