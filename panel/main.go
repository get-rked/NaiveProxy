package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"regexp"
	"time"
)

//go:embed web/dist
var webAssets embed.FS

var panelUsernamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
var panelPasswordPattern = regexp.MustCompile(`^[A-Za-z0-9._~!$()*+,=@%/-]{12,128}$`)
var panelOperationIDPattern = regexp.MustCompile(`^[a-f0-9]{64}package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"regexp"
	"time"
)

//go:embed web/dist
var webAssets embed.FS

var panelUsernamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
var panelPasswordPattern = regexp.MustCompile(`^[A-Za-z0-9._~!$()*+,=@%/-]{12,128}$`)
)
var subscriptionTokenPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"regexp"
	"time"
)

//go:embed web/dist
var webAssets embed.FS

var panelUsernamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
var panelPasswordPattern = regexp.MustCompile(`^[A-Za-z0-9._~!$()*+,=@%/-]{12,128}$`)
)


type server struct {
	statusFile string
	serviceCheck func(context.Context) string
	auth *authManager
	manager *managerClient
 metrics metricState
}

func main() {
	listen := flag.String("listen", "127.0.0.1:8787", "loopback address for the panel API")
	statusFile := flag.String("status-file", "/opt/NaiveProxy/panel-data/panel-status.json", "sanitized panel status snapshot")
	authFile := flag.String("auth-file", "/opt/NaiveProxy/panel-data/auth/panel-auth.json", "administrator authentication file")
	initAdmin := flag.Bool("init-admin", false, "create initial administrator credentials and exit")
	generateAdmin := flag.Bool("generate-admin", false, "generate new administrator credentials and exit")
	updateAdmin := flag.Bool("update-admin", false, "update administrator credentials from JSON on stdin and exit")
	setBasePath := flag.String("set-basepath", "", "set the panel base path and exit")
	managerSocket := flag.String("manager-socket", managerSocketDefault, "restricted root manager Unix socket")
	flag.Parse()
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
	s := &server{statusFile: *statusFile, serviceCheck: systemdServiceStatus, auth: auth, manager: newManagerClient(*managerSocket)}
	go s.runMetricsSampler(context.Background())
	httpServer := &http.Server{
		Addr: *listen, Handler: s.routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second,
		WriteTimeout: 50 * time.Second,
		IdleTimeout: 30 * time.Second,
		MaxHeaderBytes: 1 << 20,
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
