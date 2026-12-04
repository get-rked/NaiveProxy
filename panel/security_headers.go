package main

import (
 "context"
 "crypto/rand"
 "encoding/base64"
 "net/http"
)

type cspNonceContextKey struct{}

func securityHeaders(next http.Handler) http.Handler {
 return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
  raw := make([]byte, 18)
  if _, err := rand.Read(raw); err != nil {
   http.Error(w, "security context unavailable", http.StatusInternalServerError)
   return
  }
  nonce := base64.RawStdEncoding.EncodeToString(raw)
  w.Header().Set("X-Content-Type-Options", "nosniff")
  w.Header().Set("X-Frame-Options", "DENY")
  w.Header().Set("Referrer-Policy", "no-referrer")
  w.Header().Set("Strict-Transport-Security", "max-age=31536000")
  w.Header().Set("X-Permitted-Cross-Domain-Policies", "none")
  w.Header().Set("Cache-Control", "no-store")
  w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'nonce-"+nonce+"'; style-src 'self' 'nonce-"+nonce+"'; style-src-attr 'unsafe-inline'; connect-src 'self'; img-src 'self' data:; frame-ancestors 'none'; form-action 'self'; base-uri 'none'")
  next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), cspNonceContextKey{}, nonce)))
 })
}
