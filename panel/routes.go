package main

import (
 "io/fs"
 "net/http"
)



func (s *server) routes() http.Handler {
 mux := http.NewServeMux()
 mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
  writeJSON(w, http.StatusOK, map[string]string{"status":"ok"})
 })
 mux.HandleFunc("POST /api/login", s.auth.login)
 mux.HandleFunc("GET /login", s.loginPage)
 mux.HandleFunc("GET /{$}", s.homePage)
 distAssets, err := fs.Sub(webAssets, "web/dist/assets")
 if err != nil { panic(err) }
 // Hashed Vite assets are public so the React login route can load before authentication.
 mux.Handle("GET /assets/", http.StripPrefix("/assets/", http.FileServer(http.FS(distAssets))))
 mux.Handle("GET /api/status", s.auth.require(http.HandlerFunc(s.status)))
 mux.Handle("GET /api/system/metrics", s.auth.require(http.HandlerFunc(s.systemMetrics)))
 mux.Handle("GET /api/manager/health", s.auth.require(http.HandlerFunc(s.managerHealth)))
 mux.Handle("GET /api/users", s.auth.require(http.HandlerFunc(s.users)))
 mux.Handle("GET /api/users/{username}/clients", s.auth.require(http.HandlerFunc(s.userClientBundle)))
 mux.Handle("GET /api/users/{username}/subscription", s.auth.require(http.HandlerFunc(s.userSubscription)))
 mux.HandleFunc("GET /sub/{token}", s.publicSubscription)
 mux.HandleFunc("GET /geo/{name}", s.publicGeoRule)
 mux.Handle("GET /api/routing/geo", s.auth.require(http.HandlerFunc(s.geoStatus)))
 mux.Handle("POST /api/routing/geo/refresh", s.auth.require(s.auth.csrf(http.HandlerFunc(s.geoRefresh))))
 mux.Handle("GET /api/connections", s.auth.require(http.HandlerFunc(s.connections)))
 mux.Handle("GET /api/routing", s.auth.require(http.HandlerFunc(s.clientRouting)))
 mux.Handle("POST /api/routing", s.auth.require(s.auth.csrf(http.HandlerFunc(s.clientRouting))))
 mux.Handle("GET /api/acl", s.auth.require(http.HandlerFunc(s.forwardProxyACL)))
 mux.Handle("GET /api/decoy", s.auth.require(http.HandlerFunc(s.decoyConfig)))
 mux.Handle("POST /api/decoy/update", s.auth.require(s.auth.csrf(http.HandlerFunc(s.updateDecoy))))
 mux.Handle("POST /api/connection/update", s.auth.require(s.auth.csrf(http.HandlerFunc(s.updateConnection))))
 mux.Handle("POST /api/users/create", s.auth.require(s.auth.csrf(http.HandlerFunc(s.createUser))))
 mux.Handle("POST /api/users/delete", s.auth.require(s.auth.csrf(http.HandlerFunc(s.deleteUser))))
 mux.Handle("POST /api/users/rename", s.auth.require(s.auth.csrf(http.HandlerFunc(s.renameUser))))
 mux.Handle("POST /api/users/reset-traffic", s.auth.require(s.auth.csrf(http.HandlerFunc(s.resetUserTraffic))))
 mux.Handle("POST /api/users/rotate", s.auth.require(s.auth.csrf(http.HandlerFunc(s.rotateUser))))
 mux.Handle("POST /api/users/update", s.auth.require(s.auth.csrf(http.HandlerFunc(s.updateUser))))
 mux.Handle("GET /api/operations/{id}", s.auth.require(http.HandlerFunc(s.operationStatus)))
 mux.Handle("GET /api/backups", s.auth.require(http.HandlerFunc(s.listBackups)))
 mux.Handle("POST /api/backups/create", s.auth.require(s.auth.csrf(http.HandlerFunc(s.createBackup))))
 mux.Handle("POST /api/backups/restore", s.auth.require(s.auth.csrf(http.HandlerFunc(s.restoreBackup))))
 mux.Handle("POST /api/backups/delete", s.auth.require(s.auth.csrf(http.HandlerFunc(s.deleteBackup))))
 mux.Handle("GET /api/connection/diagnostics", s.auth.require(http.HandlerFunc(s.connectionDiagnostics)))
 mux.Handle("GET /api/diagnostics/selfcheck", s.auth.require(http.HandlerFunc(s.selfCheck)))
 mux.Handle("POST /api/logout", s.auth.require(s.auth.csrf(http.HandlerFunc(s.auth.logout))))
 mux.Handle("GET /api/account", s.auth.require(http.HandlerFunc(s.auth.accountInfo)))
 mux.Handle("POST /api/account/username", s.auth.require(s.auth.csrf(http.HandlerFunc(s.auth.changeUsername))))
 mux.Handle("POST /api/account/password", s.auth.require(s.auth.csrf(http.HandlerFunc(s.auth.changePassword))))
 mux.Handle("POST /api/account", s.auth.require(s.auth.csrf(http.HandlerFunc(s.auth.changeCredentials))))
 mux.Handle("GET /api/audit", s.auth.require(http.HandlerFunc(s.auditAPI)))
 mux.Handle("GET /api/notifications", s.auth.require(http.HandlerFunc(s.notificationsAPI)))
 mux.Handle("POST /api/notifications/read", s.auth.require(s.auth.csrf(http.HandlerFunc(s.readNotification))))
 mux.Handle("GET /api/security", s.auth.require(http.HandlerFunc(s.auth.securityInfo)))
 mux.Handle("POST /api/security/totp/setup", s.auth.require(s.auth.csrf(http.HandlerFunc(s.auth.setupTOTP))))
 mux.Handle("POST /api/security/totp/enable", s.auth.require(s.auth.csrf(http.HandlerFunc(s.auth.enableTOTP))))
 mux.Handle("POST /api/security/totp/disable", s.auth.require(s.auth.csrf(http.HandlerFunc(s.auth.disableTOTP))))
 mux.Handle("POST /api/security/sessions/revoke", s.auth.require(s.auth.csrf(http.HandlerFunc(s.auth.revokeSession))))
 mux.Handle("POST /api/security/subscription/rotate", s.auth.require(s.auth.csrf(http.HandlerFunc(s.rotateSubscription))))
 mux.Handle("GET /api/updates", s.auth.require(http.HandlerFunc(s.updatesAPI)))
 mux.Handle("POST /api/updates/check", s.auth.require(s.auth.csrf(http.HandlerFunc(s.checkUpdatesAPI))))
 return securityHeaders(s.protectHTTP(s.auditHTTP(mux)))
}
