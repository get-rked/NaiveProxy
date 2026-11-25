package forwardproxy

import (
 "context"
 "crypto/tls"
 "encoding/base64"
 "net/http"
 "net/http/httptest"
 "testing"

 "github.com/caddyserver/caddy/v2"
)

type probeNextHandler struct{ called *bool }
func (h probeNextHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) error {
 *h.called = true
 w.WriteHeader(http.StatusNotFound)
 return nil
}

func TestProbeSNIRejectsAuthenticatedCONNECT(t *testing.T) {
 const username = "probe-user"
 const password = "long-probe-password"
 req := httptest.NewRequest(http.MethodConnect, "http://target.example.com:443", nil)
 req.Host = "target.example.com:443"
 req.TLS = &tls.ConnectionState{ServerName:"probe.example.com"}
 req = req.WithContext(context.WithValue(req.Context(),caddy.ReplacerCtxKey,caddy.NewReplacer()))
 req.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(username+":"+password)))
 req = req.WithContext(context.WithValue(req.Context(), caddy.ReplacerCtxKey, caddy.NewReplacer()))

 h := &Handler{
  AuthCredentials: [][]byte{EncodeAuthCredentials(username,password)},
  ProbeResistance: &ProbeResistance{Domain:"probe.example.com"},
  quotas: map[string]*userQuota{},
 }
 called := false
 next := probeNextHandler{called:&called}
 recorder := httptest.NewRecorder()
 if err := h.ServeHTTP(recorder,req,next); err != nil { t.Fatalf("ServeHTTP returned error: %v",err) }
 if !called { t.Fatal("authenticated CONNECT using probe SNI reached proxy handler instead of next handler") }
 if recorder.Code != http.StatusNotFound { t.Fatalf("status=%d, want %d",recorder.Code,http.StatusNotFound) }
}
