package main

import (
	"naiveproxy-panel/internal/accounts"

	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
 "path/filepath"
	"regexp"
	"time"
)

//go:embed web/dist
var webAssets embed.FS

var panelUsernamePattern = accounts.Username
var panelPasswordPattern = accounts.Password
var panelOperationIDPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
var subscriptionTokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

type server struct {
 activity activityCache
 fleet fleetState
	statusFile string
	serviceCheck func(context.Context) string
	auth *authManager
	manager *managerClient
	metrics metricState
 geo *geoCache
 history *historyStore
 updates updateState
 requestGuard requestGuard
}

func main() {
	listen := flag.String("listen", "127.0.0.1:8787", "loopback address for the panel API")
	historyFile := flag.String("history-file", "/opt/NaiveProxy/history/history.sqlite", "persistent panel event database")
 statusFile := flag.String("status-file", "/opt/NaiveProxy/panel-data/panel-status.json", "sanitized panel status snapshot")
	authFile := flag.String("auth-file", "/opt/NaiveProxy/panel-data/auth/panel-auth.json", "administrator authentication file")
	initAdmin := flag.Bool("init-admin", false, "create initial administrator credentials and exit")
	generateAdmin := flag.Bool("generate-admin", false, "generate new administrator credentials and exit")
	updateAdmin := flag.Bool("update-admin", false, "update administrator credentials from JSON on stdin and exit")
	setBasePath := flag.String("set-basepath", "", "set the panel base path and exit")
	managerSocket := flag.String("manager-socket", managerSocketDefault, "restricted root manager Unix socket")
	flag.StringVar(&adminRecoveryPublicKey,"admin-recovery-public-key","","public RSA key for administrator recovery")
 showAdmin:=flag.Bool("show-admin",false,"show administrator credentials as root and exit")
 recoveryPrivate:=flag.String("admin-recovery-private-key","","root-only private RSA recovery key")
 resetTOTP:=flag.Bool("reset-totp",false,"disable TOTP as root and exit")
 printPath:=flag.Bool("print-basepath",false,"read the panel path and exit")
 rotatePath:=flag.Bool("rotate-basepath",false,"rotate the staged panel path and exit")
 formatCredentials:=flag.String("format-credentials","","display generated or recovered credentials from stdin")
 flag.Parse()
 if *printPath || *rotatePath {
  value,err:=consoleBasePath(*authFile,*rotatePath)
  if err!=nil{fmt.Fprintln(os.Stderr,err);os.Exit(1)}
  fmt.Println(value)
  return
 }
 if *formatCredentials!="" {
  if *formatCredentials!="generated"&&*formatCredentials!="recovered"{os.Exit(2)}
  value,err:=consoleCredentials(os.Stdin,*formatCredentials=="generated")
  if err!=nil{fmt.Fprintln(os.Stderr,err);os.Exit(1)}
  fmt.Println(value)
  return
 }
 if *resetTOTP { if err:=resetTOTPFile(*authFile);err!=nil{fmt.Fprintln(os.Stderr,err);os.Exit(1)};return }
 if *showAdmin { credentials,err:=showAdminCredentials(*authFile,*recoveryPrivate);if err!=nil{fmt.Fprintln(os.Stderr,err);os.Exit(1)};_ = json.NewEncoder(os.Stdout).Encode(credentials);return }
	if *initAdmin {
		credentials, err := initializeAdmin(*authFile)
		if err != nil { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
		_ = json.NewEncoder(os.Stdout).Encode(credentials)
		return
	}
	if *generateAdmin {
		credentials, err := generateAdminCredentials(*authFile)
		if err != nil { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
		_ = json.NewEncoder(os.Stdout).Encode(credentials)
		return
	}
	if *updateAdmin {
		var input struct { Username string `json:"username"`; Password string `json:"password"` }
		if err := json.NewDecoder(os.Stdin).Decode(&input); err != nil { fmt.Fprintln(os.Stderr, "invalid administrator update input"); os.Exit(2) }
		if err := updateAdminCredentials(*authFile, input.Username, input.Password); err != nil { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
		return
	}
	if *setBasePath != "" {
		if err := updatePanelBasePath(*authFile, *setBasePath); err != nil { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
		return
	}
	if err := validateListenAddress(*listen); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	auth, err := newAuthManager(*authFile)
	if err != nil { fmt.Fprintln(os.Stderr, "panel authentication is unavailable:", err); os.Exit(1) }
	if err:=auth.readNetworks("/etc/naiveproxy-admin.cidr");err!=nil{fmt.Fprintln(os.Stderr,"invalid administrator network configuration",err);os.Exit(1)}
	s := &server{statusFile: *statusFile, serviceCheck: systemdServiceStatus, auth: auth, manager: newManagerClient(*managerSocket)}
	s.geo = newGeoCache(filepath.Join(filepath.Dir(*authFile), "geo-cache"))
 s.geo.load()
 go s.geo.run(context.Background())
 go s.runMetricsSampler(context.Background())
 s.history,err=openHistory(*historyFile)
 if err!=nil {fmt.Fprintln(os.Stderr,"history store unavailable:",err)} else {defer s.history.db.Close()}
 auth.onLogin=s.requestEntryUpdateCheck
	if err:=s.initFleet();err!=nil{fmt.Fprintln(os.Stderr,"fleet disabled:",err)}
	if s.history!=nil {go s.runEventMaintenance(context.Background());s.startAutomation()}
 httpServer := &http.Server{
		Addr: *listen, Handler: s.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second,
		WriteTimeout: 50 * time.Second,
		IdleTimeout: 30 * time.Second,
		MaxHeaderBytes: 32 << 10,
	}
	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func validateListenAddress(address string) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil { return fmt.Errorf("invalid listen address: %w", err) }
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() { return errors.New("panel API must bind to a loopback IP address") }
	return nil
}

func writeJSON(w http.ResponseWriter, code int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(value)
}
