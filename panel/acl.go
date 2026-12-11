package main

import (
 "net/http"
 "log"
)

type forwardProxyACLResponse struct {
 Rules []forwardProxyACLRule `json:"rules"`
}

func (s *server) forwardProxyACL(w http.ResponseWriter, r *http.Request) {
 rules, err := (panelServices{manager:s.manager}).ForwardProxyACL(r.Context())
 if err != nil {
  log.Printf("read forwardproxy ACL: %v", err)
  writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error":"Не удалось прочитать фактические ACL-правила forwardproxy"})
  return
 }
 writeJSON(w, http.StatusOK, forwardProxyACLResponse{Rules:rules})
}
