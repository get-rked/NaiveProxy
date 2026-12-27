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
func TestDiagnosticExitProbes(t *testing.T) {
	exits := []diagnosticExit{{Name: "direct"}, {Name: "off", Disabled: true}, {Name: "one"}, {Name: "two"}}
	var started []string
	polls := 0
	call := func(ctx context.Context, op string, input, output any) error {
		switch op {
		case "outbounds.check":
			started = append(started, input.(map[string]string)["Name"])
			*output.(*bool) = true
		case "outbounds.status":
			polls++
			*output.(*map[string]exitObservation) = map[string]exitObservation{
				"one": {Testing: polls == 1, Online: polls == 1, Checked: 1},
				"two": {Online: true, Checked: 2},
			}
		default:
			t.Fatal(op)
		}
		return nil
	}
	state, detail := checkEnabledExits(context.Background(), exits, call)
	if state != "warning" || !strings.Contains(detail, "one") || polls != 2 || !reflect.DeepEqual(started, []string{"one", "two"}) {
		t.Fatal(state, detail, started, polls)
	}
	state, _ = checkEnabledExits(context.Background(), exits[3:], call)
	if state != "ok" {
		t.Fatal(state)
	}
	state, _ = checkEnabledExits(context.Background(), exits[:2], nil)
	if state != "skipped" {
		t.Fatal(state)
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

func TestCascadeDoHHealth(t *testing.T) {
	for _, tc := range []struct{ v4, v6, status, detail string }{{"ok", "failed", "ok", "IPv4"}, {"failed", "ok", "ok", "IPv6"}, {"failed", "failed", "warning", "нет ответа"}} {
		state, detail := checkEnabledExits(context.Background(), []diagnosticExit{{Name: "hop"}}, func(_ context.Context, op string, _ any, out any) error {
			if op == "outbounds.check" {
				*out.(*bool) = true
			} else {
				*out.(*map[string]exitObservation) = map[string]exitObservation{"hop": {Online: true, Checked: 1, DNS4: tc.v4, DNS6: tc.v6}}
			}
			return nil
		})
		if state != tc.status || !strings.Contains(detail, tc.detail) {
			t.Fatal(state, detail)
		}
	}
}
