package main

import (
	"encoding/json"
	"io"
	"net/http"
)

func (s *server) users(w http.ResponseWriter, r *http.Request) {
	if s.manager == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "manager bridge unavailable"})
		return
	}
	var result struct {
		Users []string `json:"users"`
	}
	if err := s.manager.call(r.Context(), "users.list", nil, &result); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "user directory is temporarily unavailable"})
		return
	}
	if result.Users == nil {
		result.Users = []string{}
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *server) userClientBundle(w http.ResponseWriter, r *http.Request) {
	username := r.PathValue("username")
	if !panelUsernamePattern.MatchString(username) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid username"})
		return
	}
	if s.manager == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "client exports are unavailable"})
		return
	}
	var result userClientBundleResponse
	if err := s.manager.call(r.Context(), "users.clients", map[string]string{"username": username}, &result); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "client data is unavailable for this user"})
		return
	}
	if result.NaiveLink == "" || result.ShadowrocketLink == "" || result.NaiveQR == "" || result.ShadowrocketQR == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "client data is incomplete"})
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

func (s *server) mutateUser(w http.ResponseWriter, r *http.Request, operation string, passwordRequired bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var input struct {
		Username string
		Password *string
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
	if s.manager == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "user management is unavailable"})
		return
	}
	payload := map[string]string{"username": input.Username}
	if passwordRequired {
		payload["password"] = *input.Password
	}
	var result struct {
		OperationID string `json:"operation_id"`
		Status string `json:"status"`
		Username string `json:"username"`
	}
	if err := s.manager.call(r.Context(), operation, payload, &result); err != nil ||
		!panelOperationIDPattern.MatchString(result.OperationID) || result.Status != "accepted" || result.Username != input.Username {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "user change could not be started"})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"status": result.Status,
		"operation_id": result.OperationID,
		"username": result.Username,
	})
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (s *server) operationStatus(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !panelOperationIDPattern.MatchString(id) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid operation identifier"})
		return
	}
	if s.manager == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "operation status is unavailable"})
		return
	}
	var result struct {
		OperationID string `json:"operation_id"`
		Status string `json:"status"`
		Username string `json:"username"`
	}
	if err := s.manager.call(r.Context(), "operation.status", map[string]string{"id": id}, &result); err != nil || result.OperationID != id {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "operation status is unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, result)
}
