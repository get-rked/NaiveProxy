package main

import (
	"encoding/json"
	"io"
	"naiveproxy-panel/internal/clientconfig"
	"naiveproxy-panel/internal/manager"
	"net/http"
	"net"
	"os"
	"strings"
)

func (s *server) connections(w http.ResponseWriter, r *http.Request) {
	connections, err := (panelServices{manager: s.manager}).ListConnections(r.Context())
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "connection inventory is unavailable"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	for i := range connections {
		c := &connections[i]
		c.ResolvedIPs, c.ProbeResolvedIPs = resolvePair(r.Context(), c.Domain, c.ProbeDomain)
	}
	writeJSON(w, http.StatusOK, map[string]any{"connections": connections})
}

func (s *server) updateConnection(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var input struct {
		Guard bool `json:"confirm_port"`
		ListenPort *int                  `json:"listen_port"`
		Domain     string                `json:"domain"`
		HTTP3      *bool                 `json:"http3"`
		UOT        *bool                 `json:"uot"`
		TFO        *bool                 `json:"tfo"`
		Client     *clientconfig.Options `json:"client,omitempty"`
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
	if input.ListenPort != nil && !manager.ValidListenPort(*input.ListenPort) {
		http.Error(w, "Недопустимый порт подключения", 400)
		return
	}
	if input.HTTP3 == nil || !input.Client.Valid(*input.HTTP3) || (input.Client != nil && input.UOT == nil) || (input.UOT == nil) != (input.TFO == nil) || len(input.Domain) < 4 || !strings.Contains(input.Domain, ".") || !validDNSName(input.Domain) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid domain"})
		return
	}
	result, err := (panelServices{manager: s.manager}).UpdateConnection(r.Context(), input.Domain, *input.HTTP3, input.UOT, input.TFO, input.Client, input.ListenPort, input.Guard)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "connection change could not be started"})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": result.Status, "operation_id": result.OperationID})
}

func (s *server) confirmPort(w http.ResponseWriter,r *http.Request) {
	var q struct{ ID string }
	if json.NewDecoder(http.MaxBytesReader(w,r.Body,256)).Decode(&q)!=nil || !panelOperationIDPattern.MatchString(q.ID) {
		http.Error(w,"invalid operation",400);return
	}
	_,port,err:=net.SplitHostPort(r.Host)
	if err!=nil { port="443" }
	var ok bool
	if (panelServices{manager:s.manager}).call(r.Context(),"connection.confirm",map[string]string{"id":q.ID,"port":port},&ok)!=nil || !ok {
		http.Error(w,"Подтверждение недоступно",409);return
	}
	writeJSON(w,200,true)
}
