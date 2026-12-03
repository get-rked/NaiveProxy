package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func testServer(t *testing.T) (*server, initialCredentials) {
	t.Helper()
	dir:=t.TempDir()
	authDir:=filepath.Join(dir,"auth")
	if err:=os.Mkdir(authDir,0700);err!=nil { t.Fatal(err) }
	authPath:=filepath.Join(authDir,"panel-auth.json")
	credentials,err:=initializeAdmin(authPath)
	if err!=nil { t.Fatal(err) }
	auth,err:=newAuthManager(authPath)
	if err!=nil { t.Fatal(err) }
	return &server{statusFile:filepath.Join(dir,"panel-status.json"),serviceCheck:func(context.Context)string{return "active"},auth:auth},credentials
}

func loginRequest(t *testing.T,s *server,credentials initialCredentials) *http.Cookie {
	t.Helper()
	body,_:=json.Marshal(map[string]string{"username":credentials.Username,"password":credentials.Password})
	req:=httptest.NewRequest(http.MethodPost,"/api/login",bytes.NewReader(body))
	req.RemoteAddr="127.0.0.1:12345"
	rec:=httptest.NewRecorder()
	s.routes().ServeHTTP(rec,req)
	if rec.Code!=http.StatusOK { t.Fatalf("login returned %d: %s",rec.Code,rec.Body.String()) }
	cookies:=rec.Result().Cookies()
	if len(cookies)==0 || cookies[0].Name!=authCookieName || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite!=http.SameSiteStrictMode || cookies[0].Path!="/"+credentials.BasePath+"/" { t.Fatal("login did not set a hardened session cookie") }
	return cookies[0]
}

func loginRequestWithCSRF(t *testing.T, s *server, credentials initialCredentials) (*http.Cookie, string) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"username": credentials.Username, "password": credentials.Password})
	req := httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewReader(body))
	req.RemoteAddr = "127.0.0.1:12345"
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK { t.Fatalf("login returned %d: %s", rec.Code, rec.Body.String()) }
	var result struct { CSRFToken string `json:"csrf_token"` }
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || result.CSRFToken == "" { t.Fatal("login did not return a CSRF token") }
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 { t.Fatal("login did not set a session cookie") }
	return cookies[0], result.CSRFToken
}

func TestClientIPUsesOnlyCaddyOverwrittenHeader(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "127.0.0.1:8787"
	req.Header.Set("X-Forwarded-For", "192.0.2.55")
	req.Header.Set("X-Real-IP", "198.51.100.27")
	if got := clientIP(req); got != "198.51.100.27" {
		t.Fatalf("clientIP returned %q, want the trusted Caddy address", got)
	}
	req.Header.Del("X-Real-IP")
	if got := clientIP(req); got != "127.0.0.1" {
		t.Fatalf("clientIP trusted X-Forwarded-For or ignored RemoteAddr: %q", got)
	}
}

func TestValidateListenAddressRequiresLoopback(t *testing.T) {
	for _,address:=range []string{"127.0.0.1:8787","[::1]:8787"} { if err:=validateListenAddress(address);err!=nil { t.Fatalf("%s should be accepted: %v",address,err) } }
	for _,address:=range []string{"0.0.0.0:8787",":8787","192.0.2.1:8787","bad"} { if err:=validateListenAddress(address);err==nil { t.Fatalf("%s should be rejected",address) } }
}

func TestPanelRootServesLoginShellAndProtectsAPI(t *testing.T) {
	s,_:=testServer(t)
	rec:=httptest.NewRecorder()
	s.routes().ServeHTTP(rec,httptest.NewRequest(http.MethodGet,"/",nil))
	if rec.Code!=http.StatusOK || !strings.Contains(rec.Body.String(),`id="root"`) {
		t.Fatalf("unauthenticated panel root did not serve React shell: %d",rec.Code)
	}
	rec=httptest.NewRecorder()
	s.routes().ServeHTTP(rec,httptest.NewRequest(http.MethodGet,"/api/status",nil))
	if rec.Code!=http.StatusUnauthorized { t.Fatalf("protected API returned %d without a session",rec.Code) }
	rec=httptest.NewRecorder()
	s.routes().ServeHTTP(rec,httptest.NewRequest(http.MethodGet,"/login",nil))
	if rec.Code!=http.StatusOK || !strings.Contains(rec.Body.String(),`id="root"`) { t.Fatalf("login path did not serve React shell: %d",rec.Code) }
}

func TestLoginReturnsSessionAndStatusOnlySafeMetadata(t *testing.T) {
	s,credentials:=testServer(t)
	panelStatus:=`{"server":{"domain":"proxy.example.com","http3":false,"listen_port":443},"users_configured":true,"user_count":2,"privacy":{"probe_secret":"do-not-disclose-this"}}`
	if err:=os.WriteFile(s.statusFile,[]byte(panelStatus),0600);err!=nil { t.Fatal(err) }
	if err:=os.WriteFile(filepath.Join(filepath.Dir(s.statusFile),"users.tsv"),[]byte("alice\tsecret-one\nbob\tsecret-two\n"),0600);err!=nil { t.Fatal(err) }
	cookie:=loginRequest(t,s,credentials)
	req:=httptest.NewRequest(http.MethodGet,"/api/status",nil);req.AddCookie(cookie)
	rec:=httptest.NewRecorder();s.routes().ServeHTTP(rec,req)
	if rec.Code!=http.StatusOK { t.Fatalf("status returned %d: %s",rec.Code,rec.Body.String()) }
	var got statusResponse
	if err:=json.Unmarshal(rec.Body.Bytes(),&got);err!=nil { t.Fatal(err) }
	if got.Domain!="proxy.example.com" || got.UserCount!=2 || got.Service!="active" { t.Fatalf("unexpected status payload: %+v",got) }
	for _,secret:=range []string{"secret-one","secret-two","do-not-disclose-this","probe_secret"} { if bytes.Contains(rec.Body.Bytes(),[]byte(secret)) { t.Fatalf("response leaked sensitive value %q",secret) } }
}

func TestCSRFProtectsCredentialRotationAndOldSessionExpires(t *testing.T) {
	s,credentials:=testServer(t)
	cookie:=loginRequest(t,s,credentials)
	body,_:=json.Marshal(map[string]string{"current_password":credentials.Password,"username":"new-admin","new_password":"a-strong-new-password-that-is-long-enough"})
	req:=httptest.NewRequest(http.MethodPost,"/api/account",bytes.NewReader(body));req.AddCookie(cookie)
	rec:=httptest.NewRecorder();s.routes().ServeHTTP(rec,req)
	if rec.Code!=http.StatusForbidden { t.Fatalf("credential change without CSRF returned %d",rec.Code) }
	s.auth.mu.Lock()
	var csrf string
	for _,entry:=range s.auth.sessions { csrf=entry.CSRF }
	s.auth.mu.Unlock()
	req=httptest.NewRequest(http.MethodPost,"/api/account",bytes.NewReader(body));req.AddCookie(cookie);req.Header.Set("X-CSRF-Token",csrf)
	rec=httptest.NewRecorder();s.routes().ServeHTTP(rec,req)
	if rec.Code!=http.StatusOK { t.Fatalf("credential change returned %d: %s",rec.Code,rec.Body.String()) }
	check:=httptest.NewRequest(http.MethodGet,"/",nil);check.AddCookie(cookie)
	if _,_,ok:=s.auth.session(check);ok { t.Fatal("session survived credential rotation") }
	if s.auth.file.Username!="new-admin" || !s.auth.passwordMatches("a-strong-new-password-that-is-long-enough") { t.Fatal("new credentials were not persisted") }
}


func TestInvalidCredentialChangeDoesNotLockAuthManager(t *testing.T) {
	s,credentials:=testServer(t)
	cookie:=loginRequest(t,s,credentials)
	s.auth.mu.Lock()
	var csrf string
	for _,entry:=range s.auth.sessions { csrf=entry.CSRF }
	s.auth.mu.Unlock()
	body,_:=json.Marshal(map[string]string{"current_password":credentials.Password,"username":"x","new_password":"a-strong-new-password-that-is-long-enough"})
	req:=httptest.NewRequest(http.MethodPost,"/api/account",bytes.NewReader(body));req.AddCookie(cookie);req.Header.Set("X-CSRF-Token",csrf)
	rec:=httptest.NewRecorder();s.routes().ServeHTTP(rec,req)
	if rec.Code!=http.StatusBadRequest { t.Fatalf("invalid username returned %d",rec.Code) }
	check:=httptest.NewRequest(http.MethodGet,"/",nil);check.AddCookie(cookie)
	if _,_,ok:=s.auth.session(check);!ok { t.Fatal("session was lost after a rejected request") }
}

func TestAuthManagerRejectsWritableAuthDirectory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "auth.json")
	if _, err := initializeAdmin(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := newAuthManager(path); err == nil {
		t.Fatal("auth manager accepted a group/world-accessible auth directory")
	}
}


func TestLoginBoundsConcurrentArgonWork(t *testing.T) {
	s,credentials:=testServer(t)
	s.auth.hashSlots<-struct{}{}
	s.auth.hashSlots<-struct{}{}
	body,_:=json.Marshal(map[string]string{"username":credentials.Username,"password":credentials.Password})
	req:=httptest.NewRequest(http.MethodPost,"/api/login",bytes.NewReader(body));req.RemoteAddr="127.0.0.1:12345"
	rec:=httptest.NewRecorder();s.routes().ServeHTTP(rec,req)
	if rec.Code!=http.StatusTooManyRequests { t.Fatalf("login while hash slots are full returned %d",rec.Code) }
	<-s.auth.hashSlots
	<-s.auth.hashSlots
}

func TestAuthFileRejectsWorldReadablePermissions(t *testing.T) {
	dir:=t.TempDir();authDir:=filepath.Join(dir,"auth")
	if err:=os.Mkdir(authDir,0700);err!=nil { t.Fatal(err) }
	path:=filepath.Join(authDir,"auth.json")
	if _,err:=initializeAdmin(path);err!=nil { t.Fatal(err) }
	if err:=os.Chmod(path,0644);err!=nil { t.Fatal(err) }
	if _,err:=newAuthManager(path);err==nil { t.Fatal("world-readable auth file was accepted") }
}

func TestPanelAssetsStayWithinSecretBasePath(t *testing.T) {
	checks := map[string][]string{
		"web/dist/index.html": {`src="/assets/`, `href="/assets/`, `src="/`, `href="/`},
		"web/login.html": {`href="/style.css"`, `src="/login.js"`},
		"web/login.js": {`fetch("/api/`, `location.replace("/"`},
	}
	for name, forbidden := range checks {
		data, err := webAssets.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, value := range forbidden {
			if bytes.Contains(data, []byte(value)) {
				t.Errorf("%s contains an absolute URL that escapes the panel base path: %s", name, value)
			}
		}
	}
}

func TestDashboardAssetsAreServedWithSecurityHeaders(t *testing.T) {
	s, credentials := testServer(t)
	cookie := loginRequest(t, s, credentials)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("dashboard returned %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("dashboard missing nosniff header")
	}

	const assetMarker = `src="./`
	start := strings.Index(rec.Body.String(), assetMarker)
	if start < 0 {
		t.Fatal("dashboard does not reference a relative Vite asset")
	}
	assetPath := strings.SplitN(rec.Body.String()[start+len(assetMarker):], `"`, 2)[0]
	if !strings.HasPrefix(assetPath, "assets/") || strings.Contains(assetPath, "..") {
		t.Fatalf("unexpected dashboard asset path %q", assetPath)
	}

	for _, path := range []string{"/" + assetPath, "/login.js", "/style.css"} {
		assetReq := httptest.NewRequest(http.MethodGet, path, nil)
		assetReq.AddCookie(cookie)
		assetRec := httptest.NewRecorder()
		s.routes().ServeHTTP(assetRec, assetReq)
		if assetRec.Code != http.StatusOK || assetRec.Body.Len() == 0 {
			t.Fatalf("%s returned %d: %s", path, assetRec.Code, assetRec.Body.String())
		}
		if assetRec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s missing nosniff header", path)
		}
	}
}


func TestConsoleAdminAndBasePathUpdatesPreserveAuthRecord(t *testing.T) {
	dir := t.TempDir()
	authDir := filepath.Join(dir, "auth")
	if err := os.Mkdir(authDir, 0700); err != nil { t.Fatal(err) }
	path := filepath.Join(authDir, "panel-auth.json")
	initial, err := initializeAdmin(path)
	if err != nil { t.Fatal(err) }
	if err := updateAdminCredentials(path, "console-admin", "a-new-console-password-longer-than-16"); err != nil { t.Fatal(err) }
	if err := updatePanelBasePath(path, "p-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"); err != nil { t.Fatal(err) }
	auth, err := newAuthManager(path)
	if err != nil { t.Fatal(err) }
	if auth.file.Username != "console-admin" { t.Fatalf("username = %q", auth.file.Username) }
	if !auth.passwordMatches("a-new-console-password-longer-than-16") { t.Fatal("new console password does not match stored Argon2id hash") }
	if auth.file.BasePath != "p-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" { t.Fatalf("base path = %q", auth.file.BasePath) }
	if auth.passwordMatches(initial.Password) { t.Fatal("old administrator password remained valid") }
	if err := updateAdminCredentials(path, "x", "short"); err == nil { t.Fatal("invalid administrator credentials were accepted") }
	if err := updatePanelBasePath(path, "not-valid"); err == nil { t.Fatal("invalid panel base path was accepted") }
}


func TestGenerateAdminCredentialsReplacesCredentialsAndPreservesBasePath(t *testing.T) {
	dir := t.TempDir()
	authDir := filepath.Join(dir, "auth")
	if err := os.Mkdir(authDir, 0700); err != nil { t.Fatal(err) }
	path := filepath.Join(authDir, "panel-auth.json")
	initial, err := initializeAdmin(path)
	if err != nil { t.Fatal(err) }
	generated, err := generateAdminCredentials(path)
	if err != nil { t.Fatal(err) }
	if generated.Username == "" || generated.Password == "" { t.Fatal("generated credentials must not be empty") }
	if generated.Username == initial.Username || generated.Password == initial.Password { t.Fatal("generated credentials must replace the initial values") }
	if generated.BasePath != initial.BasePath { t.Fatal("base path changed during credential regeneration") }
	auth, err := newAuthManager(path)
	if err != nil { t.Fatal(err) }
	if auth.file.Username != generated.Username { t.Fatal("generated username was not persisted") }
	if !auth.passwordMatches(generated.Password) { t.Fatal("generated password does not match stored Argon2id hash") }
	if auth.passwordMatches(initial.Password) { t.Fatal("previous password remained valid") }
}


func TestValidDNSNameRejectsUnsafeTargets(t *testing.T) {
	for _, domain := range []string{"proxy.example.com", "node-1.example.org", "proxy.example.com."} {
		if !validDNSName(domain) { t.Errorf("valid domain %q was rejected", domain) }
	}
	for _, domain := range []string{"", ".", "-bad.example.com", "bad-.example.com", "bad..example.com", "https://example.com", "127.0.0.1", "bad_name.example.com"} {
		if validDNSName(domain) { t.Errorf("invalid domain %q was accepted", domain) }
	}
}

func TestInspectConnectionTLSReportsUntrustedCertificateMetadata(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	_, portText, err := net.SplitHostPort(strings.TrimPrefix(server.URL, "https://"))
	host := "localhost"
	if err != nil { t.Fatal(err) }
	port, err := strconv.Atoi(portText)
	if err != nil { t.Fatal(err) }

	result := inspectConnectionTLS(context.Background(), host, port)
	if result.Status != "tls_invalid" || result.TLSValid {
		t.Fatalf("self-signed certificate should fail trust validation: %+v", result)
	}
	if result.Subject == "" || result.Issuer == "" || result.NotAfter == "" {
		t.Fatalf("certificate metadata was not retained for diagnostics: %+v", result)
	}
	if result.TLSVersion == "" || result.CipherSuite == "" {
		t.Fatalf("TLS handshake metadata is missing: %+v", result)
	}
}

func TestConnectionDiagnosticsRejectsInvalidConfiguredDomain(t *testing.T) {
	s, credentials := testServer(t)
	panelStatus := `{"server":{"domain":"https://example.com","http3":false,"listen_port":443}}`
	if err := os.WriteFile(s.statusFile, []byte(panelStatus), 0600); err != nil { t.Fatal(err) }
	cookie := loginRequest(t, s, credentials)
	req := httptest.NewRequest(http.MethodGet, "/api/connection/diagnostics", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("invalid configured domain returned %d: %s", rec.Code, rec.Body.String())
	}
}


func TestUsersEndpointRequiresAuthenticationAndReturnsOnlyUsernames(t *testing.T) {
	s, credentials := testServer(t)
	socketPath := filepath.Join(t.TempDir(), "manager.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil { t.Fatal(err) }
	defer listener.Close()
	if err := os.Chmod(socketPath, 0660); err != nil { t.Fatal(err) }
	s.manager = newManagerClient(socketPath)
	go func() {
		conn, err := listener.Accept()
		if err != nil { return }
		defer conn.Close()
		_, _ = bufio.NewReader(conn).ReadString(byte(10))
		_ = json.NewEncoder(conn).Encode(map[string]any{"ok": true, "data": map[string]any{"users": []string{"alice", "bob"}}})
	}()

	unauthorized := httptest.NewRecorder()
	s.routes().ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, "/api/users", nil))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated users request returned %d", unauthorized.Code)
	}

	cookie := loginRequest(t, s, credentials)
	req := httptest.NewRequest(http.MethodGet, "/api/users", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK { t.Fatalf("users request returned %d: %s", rec.Code, rec.Body.String()) }
	var response struct { Users []string `json:"users"` }
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil { t.Fatal(err) }
	if len(response.Users) != 2 || response.Users[0] != "alice" || response.Users[1] != "bob" {
		t.Fatalf("unexpected user directory: %+v", response.Users)
	}
	if strings.Contains(rec.Body.String(), "password") || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("user endpoint leaked sensitive data: %s", rec.Body.String())
	}
}


func TestUserMutationAPIsRequireAuthenticationCSRFAndUseBridge(t *testing.T) {
	s, credentials := testServer(t)
	path := startManagerTestSocket(t, func(request managerRequest) managerResponse {
		if request.Operation != "users.create" { t.Errorf("unexpected manager operation %q", request.Operation) }
		var payload map[string]string
		if err := json.Unmarshal(request.Payload, &payload); err != nil { t.Errorf("invalid manager payload: %v", err) }
		if payload["username"] != "alice" || payload["password"] != "Abcdefghijk1_234" {
			t.Errorf("unexpected manager payload: %+v", payload)
		}
		return managerResponse{OK:true, Data:json.RawMessage(`{"operation_id":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","status":"accepted","username":"alice"}`)}
	})
	s.manager = newManagerClient(path)
	body := []byte(`{"username":"alice","password":"Abcdefghijk1_234"}`)
	unauthorized := httptest.NewRecorder()
	s.routes().ServeHTTP(unauthorized, httptest.NewRequest(http.MethodPost, "/api/users/create", bytes.NewReader(body)))
	if unauthorized.Code != http.StatusUnauthorized { t.Fatalf("unauthenticated mutation returned %d", unauthorized.Code) }

	cookie, csrf := loginRequestWithCSRF(t, s, credentials)
	req := httptest.NewRequest(http.MethodPost, "/api/users/create", bytes.NewReader(body))
	req.AddCookie(cookie)
	req.Header.Set("X-CSRF-Token", csrf)
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), "alice") {
		t.Fatalf("authenticated user creation failed: %d %s", rec.Code, rec.Body.String())
	}
}

func TestOperationStatusEndpointRequiresAuthAndReturnsOnlyJobMetadata(t *testing.T) {
	s, credentials := testServer(t)
	const operationID = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	path := startManagerTestSocket(t, func(request managerRequest) managerResponse {
		if request.Operation != "operation.status" { t.Errorf("unexpected manager operation %q", request.Operation) }
		var payload map[string]string
		if err := json.Unmarshal(request.Payload, &payload); err != nil { t.Errorf("invalid status payload: %v", err) }
		if payload["id"] != operationID { t.Errorf("unexpected operation id: %+v", payload) }
		return managerResponse{OK:true, Data:json.RawMessage(`{"operation_id":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","status":"succeeded","username":"alice"}`)}
	})
	s.manager = newManagerClient(path)
	var direct map[string]string
	if err := s.manager.call(context.Background(), "operation.status", map[string]string{"id": operationID}, &direct); err != nil {
		t.Fatalf("direct operation status bridge call failed: %v", err)
	}
	if direct["operation_id"] != operationID { t.Fatalf("bridge operation id mismatch: %+v", direct) }
	unauthorized := httptest.NewRecorder()
	s.routes().ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, "/api/operations/"+operationID, nil))
	if unauthorized.Code != http.StatusUnauthorized { t.Fatalf("unauthenticated status returned %d", unauthorized.Code) }

	cookie := loginRequest(t, s, credentials)
	req := httptest.NewRequest(http.MethodGet, "/api/operations/"+operationID, nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "succeeded") {
		t.Fatalf("operation status failed: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "password") { t.Fatalf("operation status leaked secrets: %s", rec.Body.String()) }
}

func TestUserMutationRejectsInvalidInputAndMissingCSRF(t *testing.T) {
	s, credentials := testServer(t)
	path := startManagerTestSocket(t, func(request managerRequest) managerResponse {
		t.Fatal("invalid request reached the manager bridge")
		return managerResponse{}
	})
	s.manager = newManagerClient(path)
	cookie, csrf := loginRequestWithCSRF(t, s, credentials)
	for _, test := range []struct{ body, token string; want int }{
		{`{"username":"bad user","password":"Abcdefghijk1_234"}`, csrf, http.StatusBadRequest},
		{`{"username":"alice","password":"short"}`, csrf, http.StatusBadRequest},
		{`{"username":"alice","password":"Abcdefghijk1_234"}`, "", http.StatusForbidden},
	} {
		req := httptest.NewRequest(http.MethodPost, "/api/users/create", strings.NewReader(test.body))
		req.AddCookie(cookie)
		if test.token != "" { req.Header.Set("X-CSRF-Token", test.token) }
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, req)
		if rec.Code != test.want { t.Errorf("mutation returned %d, want %d: %s", rec.Code, test.want, rec.Body.String()) }
	}
}

func TestConnectionsEndpointRequiresAuthenticationAndReturnsSanitizedInventory(t *testing.T) {
	s, credentials := testServer(t)
	path := startManagerTestSocket(t, func(request managerRequest) managerResponse {
		if request.Operation != "connections.list" { t.Errorf("unexpected manager operation %q", request.Operation) }
		if len(request.Payload) != 0 && string(request.Payload) != "null" { t.Errorf("unexpected connection list payload: %s", request.Payload) }
		return managerResponse{OK:true, Data:json.RawMessage(`{"connections":[{"id":"primary","name":"Main","domain":"proxy.example.com","port":443,"protocols":["http2"]}]}`)}
	})
	s.manager = newManagerClient(path)
	unauthorized := httptest.NewRecorder()
	s.routes().ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, "/api/connections", nil))
	if unauthorized.Code != http.StatusUnauthorized { t.Fatalf("unauthenticated connections request returned %d", unauthorized.Code) }

	cookie := loginRequest(t, s, credentials)
	req := httptest.NewRequest(http.MethodGet, "/api/connections", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK { t.Fatalf("connections request returned %d: %s", rec.Code, rec.Body.String()) }
	if !strings.Contains(rec.Body.String(), "proxy.example.com") || !strings.Contains(rec.Body.String(), "http2") {
		t.Fatalf("connection inventory is incomplete: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "password") || strings.Contains(rec.Body.String(), "private_key") {
		t.Fatalf("connection inventory leaked sensitive fields: %s", rec.Body.String())
	}
}

func TestManagerHealthRequiresAuthentication(t *testing.T) {
	s, _ := testServer(t)
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/manager/health", nil))
	if rec.Code != http.StatusUnauthorized { t.Fatalf("manager health returned %d without a session", rec.Code) }
}

func TestManagerHealthReportsBridgeAvailabilityWithoutLeakingDetails(t *testing.T) {
	s, credentials := testServer(t)
	path := startManagerTestSocket(t, func(request managerRequest) managerResponse {
		if request.Operation != "health" { t.Errorf("unexpected manager operation %q", request.Operation) }
		return managerResponse{OK:true, Data:json.RawMessage(`{"version":"internal"}`)}
	})
	s.manager = newManagerClient(path)
	cookie := loginRequest(t, s, credentials)
	req := httptest.NewRequest(http.MethodGet, "/api/manager/health", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "available") {
		t.Fatalf("available bridge was not reported: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "internal") { t.Fatalf("internal bridge data leaked: %s", rec.Body.String()) }
}


func TestAuthenticatedRootServesViteDashboardAndAssets(t *testing.T) {
	s, credentials := testServer(t)
	cookie := loginRequest(t, s, credentials)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("dashboard returned %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `id="root"`) || !strings.Contains(rec.Body.String(), "./assets/index-") {
		t.Fatalf("dashboard did not serve the embedded Vite entry point: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "data-module-link") {
		t.Fatal("legacy dashboard HTML was served instead of the Vite dashboard")
	}

	assetPath := strings.Split(strings.Split(rec.Body.String(), `src="./`)[1], `"`)[0]
	assetReq := httptest.NewRequest(http.MethodGet, "/"+assetPath, nil)
	assetReq.AddCookie(cookie)
	assetRec := httptest.NewRecorder()
	s.routes().ServeHTTP(assetRec, assetReq)
	if assetRec.Code != http.StatusOK || assetRec.Body.Len() == 0 {
		t.Fatalf("Vite asset %q returned %d", assetPath, assetRec.Code)
	}
}


func TestVersionedAPIUsesSessionAndCSRFProtection(t *testing.T) {
	s, credentials := testServer(t)
	body, _ := json.Marshal(map[string]string{"username": credentials.Username, "password": credentials.Password})
	login := httptest.NewRequest(http.MethodPost, "/api/v1/session", bytes.NewReader(body))
	login.RemoteAddr = "127.0.0.1:12345"
	loginRec := httptest.NewRecorder()
	s.routes().ServeHTTP(loginRec, login)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("versioned login returned %d: %s", loginRec.Code, loginRec.Body.String())
	}
	var session struct { CSRFToken string `json:"csrf_token"` }
	if err := json.Unmarshal(loginRec.Body.Bytes(), &session); err != nil || session.CSRFToken == "" {
		t.Fatal("versioned login did not return a CSRF token")
	}
	cookies := loginRec.Result().Cookies()
	if len(cookies) == 0 || !cookies[0].HttpOnly || !cookies[0].Secure {
		t.Fatal("versioned login did not issue a hardened session cookie")
	}

	status := httptest.NewRequest(http.MethodGet, "/api/v1/status", nil)
	status.AddCookie(cookies[0])
	statusRec := httptest.NewRecorder()
	s.routes().ServeHTTP(statusRec, status)
	if statusRec.Code != http.StatusOK {
		t.Fatalf("versioned status returned %d: %s", statusRec.Code, statusRec.Body.String())
	}

	for _, request := range []*http.Request{
		httptest.NewRequest(http.MethodPut, "/api/v1/connections/primary", strings.NewReader(`{"domain":"proxy.example.com","http3":false}`)),
		httptest.NewRequest(http.MethodDelete, "/api/v1/users/alice", nil),
		httptest.NewRequest(http.MethodPost, "/api/v1/session/logout", strings.NewReader(`{}`)),
	} {
		request.AddCookie(cookies[0])
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, request)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s without CSRF returned %d, want %d", request.Method, request.URL.Path, rec.Code, http.StatusForbidden)
		}
	}
}


func TestVersionedUserMutationRoutesReachManagerBridge(t *testing.T) {
	s, credentials := testServer(t)
	var calls []managerRequest
	socket := startManagerTestSocket(t, func(request managerRequest) managerResponse {
		calls = append(calls, request)
		var payload struct { Username string `json:"username"` }
		if err := json.Unmarshal(request.Payload, &payload); err != nil {
			t.Errorf("decode manager payload: %v", err)
		}
		data, _ := json.Marshal(map[string]string{
			"operation_id": strings.Repeat("a", 64),
			"status": "accepted",
			"username": payload.Username,
		})
		return managerResponse{OK: true, Data: data}
	})
	s.manager = newManagerClient(socket)
	cookie, csrf := loginRequestWithCSRF(t, s, credentials)

	requests := []struct {
		method string
		path string
		body string
		wantOperation string
	}{
		{http.MethodPost, "/api/v1/users", `{"username":"alice","password":"Abcdefghijk1_234"}`, "users.create"},
		{http.MethodPut, "/api/v1/users/alice/password", `{"password":"Zbcdefghijk1_234"}`, "users.rotate"},
		{http.MethodDelete, "/api/v1/users/alice", "", "users.delete"},
	}
	for _, item := range requests {
		req := httptest.NewRequest(item.method, item.path, strings.NewReader(item.body))
		req.AddCookie(cookie)
		req.Header.Set("X-CSRF-Token", csrf)
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, req)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("%s %s returned %d: %s", item.method, item.path, rec.Code, rec.Body.String())
		}
		var accepted acceptedOperation
		if err := json.Unmarshal(rec.Body.Bytes(), &accepted); err != nil {
			t.Fatal(err)
		}
		if accepted.Status != "accepted" || accepted.OperationID != strings.Repeat("a", 64) {
			t.Fatalf("unexpected operation response: %+v", accepted)
		}
	}
	if len(calls) != len(requests) {
		t.Fatalf("manager received %d mutations, want %d", len(calls), len(requests))
	}
	for i, item := range requests {
		if calls[i].Operation != item.wantOperation {
			t.Errorf("manager call %d = %q, want %q", i, calls[i].Operation, item.wantOperation)
		}
	}
}
