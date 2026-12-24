package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestPanelDNSInventory(t *testing.T) {
	ips := normalizedAddresses([]netip.Addr{netip.MustParseAddr("2001:db8::1"), netip.MustParseAddr("::ffff:192.0.2.4"), netip.MustParseAddr("192.0.2.4"), {}})
	if !reflect.DeepEqual(ips, []string{"192.0.2.4", "2001:db8::1"}) {
		t.Fatal(ips)
	}
	a, b := resolvePair(context.Background(), "localhost", "")
	if len(a) == 0 || len(b) != 0 {
		t.Fatal(a, b)
	}
	raw, _ := json.Marshal(panelConnection{ResolvedIPs: ips, ProbeResolvedIPs: a})
	if !strings.Contains(string(raw), `"resolved_ips":["192.0.2.4","2001:db8::1"]`) || !strings.Contains(string(raw), `"probe_resolved_ips":[`) {
		t.Fatal(string(raw))
	}
}
func TestExitResultsExpire(t *testing.T) {
	for _, tc := range []struct {
		row  exitObservation
		want string
	}{
		{exitObservation{}, "skipped"}, {exitObservation{Testing: true}, "skipped"}, {exitObservation{Checked: 1, Online: true}, "warning"}, {exitObservation{Checked: 999}, "warning"}, {exitObservation{Checked: 999, Online: true}, "ok"},
	} {
		got, _ := exitHealth(map[string]exitObservation{"node": tc.row}, 1000)
		if got != tc.want {
			t.Fatal(tc, got)
		}
	}
}
func TestCertificateWarningWindow(t *testing.T) {
	for _, days := range []int{0, 14, 15, 90} {
		state, _ := tlsHealth(connectionDiagnostics{TLSValid: true, DaysRemaining: days, NotAfter: time.Now().AddDate(0, 0, days).Format(time.RFC3339)})
		if (state == "warning") != (days <= 14) {
			t.Fatal(days, state)
		}
	}
	if state, _ := tlsHealth(connectionDiagnostics{}); state != "error" {
		t.Fatal(state)
	}
}
func TestSelectiveDiagnosticsMissingProbe(t *testing.T) {
	path := filepath.Join(t.TempDir(), "status")
	if err := os.WriteFile(path, []byte(`{"server":{"domain":"localhost","listen_port":443}}`), 0600); err != nil {
		t.Fatal(err)
	}
	s := server{statusFile: path}
	w := httptest.NewRecorder()
	s.selfCheck(w, httptest.NewRequest("GET", "/diagnostics?only=domain,probe", nil))
	var result struct{ Checks []selfCheckItem }
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Checks) != 2 || result.Checks[0].Status != "ok" || result.Checks[1].Status != "error" {
		t.Fatal(w.Body.String())
	}
}
