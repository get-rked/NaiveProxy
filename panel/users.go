package main

import (
	"encoding/json"
 "naiveproxy-panel/internal/accounts"
	"errors"
	"io"
	"net/http"
	"strings"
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

func (s *server) userSubscription(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	username := r.PathValue("username")
	if !panelUsernamePattern.MatchString(username) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid username"})
		return
	}
	token, err := (panelServices{manager: s.manager}).UserSubscription(r.Context(), username)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "subscription could not be created"})
		return
	}
	base := strings.TrimSuffix(s.auth.cookiePath(), "/")
	writeJSON(w, http.StatusOK, map[string]string{"url": base + "/sub/" + token})
}

func (s *server) publicSubscription(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	token := r.PathValue("token")
	if !subscriptionTokenPattern.MatchString(token) {
		http.NotFound(w, r)
		return
	}
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "uri"
	}
	if format == "auto" {
		format = autoSubscriptionFormat(r)
	}
	if format != "uri" && format != "sing-box" && format != "sing-box-1.14" && format != "naive" && format != "shadowrocket" && format != "page" {
		http.Error(w, "unsupported subscription format", http.StatusBadRequest)
		return
	}
	bridgeFormat := format
	if format == "naive" || format == "shadowrocket" || format == "page" {
		bridgeFormat = "uri"
	}
	content, err := (panelServices{manager: s.manager}).SubscriptionContent(r.Context(), token, bridgeFormat)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if format == "naive" || format == "shadowrocket" || format == "page" {
		s.serveSubscriptionExport(w, r, format, content)
		return
	}
	if format == "sing-box" || format == "sing-box-1.14" {
		content, err = rewriteGeoProfile(content, s.auth.cookiePath(), s.geo)
		if err != nil {
			http.Error(w, "geo rules temporarily unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(content))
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
	NaiveLink        string `json:"naive_link"`
	ShadowrocketLink string `json:"shadowrocket_link"`
	NaiveQR          string `json:"naive_qr"`
	ShadowrocketQR   string `json:"shadowrocket_qr"`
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

func (s *server) editUser(w http.ResponseWriter, r *http.Request) {
	s.mutateUser(w, r, "users.edit", false)
}

func (s *server) mutateUser(w http.ResponseWriter, r *http.Request, operation string, passwordRequired bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var input struct {
		Constraints *accounts.Constraints `json:"constraints,omitempty"`
  Revision          string  `json:"policy_revision,omitempty"`
		Outbound          *string `json:"outbound,omitempty"`
		NewUsername       string  `json:"new_username,omitempty"`
		Username          string  `json:"username"`
		Password          *string `json:"password,omitempty"`
		ExpiresAt         *string `json:"expires_at,omitempty"`
		TrafficLimitBytes *int64  `json:"traffic_limit_bytes,omitempty"`
		Disabled          *bool   `json:"disabled,omitempty"`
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
	if input.Constraints!=nil&&(operation!="users.update"||!input.Constraints.Valid())||len(input.Revision) > 128 || (input.Revision != "" && operation != "users.update" && operation != "users.edit") ||
		(input.Outbound != nil && operation != "users.create" && operation != "users.edit") ||
		(input.NewUsername != "" && (operation != "users.edit" || !panelUsernamePattern.MatchString(input.NewUsername) || input.NewUsername == input.Username)) ||
		(operation == "users.edit" && input.Password != nil && !panelPasswordPattern.MatchString(*input.Password)) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid user change"})
		return
	}
	if !passwordRequired && input.Password != nil && operation != "users.edit" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "password is not accepted for this operation"})
		return
	}
	if operation == "users.edit" && (input.ExpiresAt == nil || input.TrafficLimitBytes == nil || input.Disabled == nil) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "complete user policy required"})
		return
	}
	var expiry string
	var limit int64
	var disabled bool
	if input.ExpiresAt != nil {
		expiry = *input.ExpiresAt
	}
	if input.TrafficLimitBytes != nil {
		limit = *input.TrafficLimitBytes
	}
	if input.Disabled != nil {
		disabled = *input.Disabled
	}
	if limit < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid traffic limit"})
		return
	}
	if expiry != "" {
		if _, err := time.Parse(time.RFC3339, expiry); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid expiry"})
			return
		}
	}
	if operation == "users.delete" && (expiry != "" || limit != 0 || disabled) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "delete accepts only a username"})
		return
	}
	if operation == "users.update" {
		patch := map[string]any{"username": input.Username}
  if input.Constraints!=nil{patch["constraints"]=input.Constraints}
		if input.Disabled != nil {
			patch["disabled"] = disabled
		}
		if input.TrafficLimitBytes != nil {
			patch["traffic_limit_bytes"] = limit
		}
		if input.ExpiresAt != nil {
			patch["expires_at"] = expiry
		}
		if len(patch) == 1 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "empty policy change"})
			return
		}
		if input.Revision != "" {
			patch["policy_revision"] = input.Revision
		}
		var result acceptedOperation
		if err := (panelServices{manager: s.manager}).call(r.Context(), operation, patch, &result); err != nil {
			if err.Error() == "users.stale" {
				http.Error(w, "Настройки уже изменились. Обновите список пользователей.", http.StatusConflict)
				return
			}
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "user policy unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, result)
		return
	}
	result, err := (panelServices{manager: s.manager}).MutateUser(r.Context(), operation, input.Username, input.Password, expiry, limit, disabled, userEditFields{Revision: input.Revision, NewUsername: input.NewUsername, Outbound: input.Outbound})
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "user change could not be started"})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"status":       result.Status,
		"operation_id": result.OperationID,
		"username":     result.Username,
	})
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (s *server) renameUser(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var input struct {
		Username    string  `json:"username"`
		NewUsername string  `json:"new_username"`
		Password    *string `json:"password,omitempty"`
	}
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF || !panelUsernamePattern.MatchString(input.Username) || !panelUsernamePattern.MatchString(input.NewUsername) || input.Username == input.NewUsername || (input.Password != nil && !panelPasswordPattern.MatchString(*input.Password)) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid user rename request"})
		return
	}
	result, err := (panelServices{manager: s.manager}).RenameUser(r.Context(), input.Username, input.NewUsername, input.Password)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "user rename could not be started"})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": result.Status, "operation_id": result.OperationID, "username": result.Username})
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}
func (s *server) resetUserTraffic(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	var input struct {
		Username string `json:"username"`
	}
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF || !panelUsernamePattern.MatchString(input.Username) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid traffic reset request"})
		return
	}
	result, err := (panelServices{manager: s.manager}).ResetUserTraffic(r.Context(), input.Username)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "traffic reset could not be started"})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": result.Status, "operation_id": result.OperationID, "username": result.Username})
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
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
