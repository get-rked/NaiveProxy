package main

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWGCFProfileAndEdit(t *testing.T) {
	private := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", 32)))
	peer := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("y", 32)))
	raw := "[Interface]\nPrivateKey = " + private + "\nAddress = 172.16.0.2/32, 2606:4700::1/128\nDNS = 1.1.1.1\nMTU = 1280\n[Peer]\nPublicKey = " + peer + "\nAllowedIPs = 0.0.0.0/0, ::/0\nEndpoint = engage.cloudflareclient.com:2408\n"
	exit := parseWGCF(raw)
	if exit == nil || exit.Secret != private || exit.PublicKey != peer || exit.Type != "warp" {
		t.Fatal("profile")
	}
	for _, bad := range []string{raw + "PrivateKey = x", strings.Replace(raw, private, "x", 1), strings.Replace(raw, "2408", "0", 1), strings.Replace(raw, "::/0", "::/1", 1), raw + "Reserved = 123"} {
		if parseWGCF(bad) != nil {
			t.Fatal("accepted invalid profile")
		}
	}
	dir := t.TempDir()
	exit.Name = "warp1"
	exit.Type = "warp-plus"
	b := bridge{policyFile: filepath.Join(dir, "policy")}
	other := outboundExit{Name: "vpn", Type: "https", Secret: "not-wireguard"}
	data, _ := json.Marshal(outboundConfig{Default: "direct", Exits: []outboundExit{*exit, other}})
	path := filepath.Join(dir, "outbounds.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	d, _, err := readOutbound(path)
	if err != nil {
		t.Fatal(err)
	}
	safe, _ := json.Marshal(d.redact())
	if strings.Contains(string(safe), private) {
		t.Fatal("key in list")
	}
	load := func(name, rev string) response {
		p, _ := json.Marshal(map[string]string{"Name": name, "Revision": rev})
		return b.wireguardRequest(request{Operation: "outbounds.wireguard", Payload: p})
	}
	if load("warp1", "stale").OK || load("vpn", d.Revision).OK {
		t.Fatal("wrong credential returned")
	}
	got := load("warp1", d.Revision).Data.(wgResult)
	if *got.Exit != *exit || got.ClientPublicKey == "" || got.ClientPublicKey != clientKey(private) {
		t.Fatal("incomplete edit")
	}
}
func TestWGCFGuards(t *testing.T) {
	b := bridge{}
	for _, r := range []request{
		{Operation: "wgcf.start", Payload: json.RawMessage(`{"AcceptTerms":true,"Plus":true}`)},
		{Operation: "wgcf.start", Payload: json.RawMessage(`{"AcceptTerms":true,"License":"abcd-1234"}`)},
		{Operation: "wgcf.start", Payload: json.RawMessage(`{"AcceptTerms":true,"Plus":true,"License":"abcd;1234"}`)},
		{Operation: "wgcf.start", Payload: json.RawMessage(`{"AcceptTerms":false}`)},
		{Operation: "wgcf.start", Payload: json.RawMessage(`{"AcceptTerms":true,"command":"extra"}`)},
		{Operation: "wgcf.poll", Payload: json.RawMessage(`{"ID":"wrong"}`)},
	} {
		if b.wireguardRequest(r).OK {
			t.Fatal("invalid request accepted")
		}
	}
	cmd := exec.Command("bash", "-n")
	cmd.Stdin = strings.NewReader(wgcfScript)
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}

func TestWGCFIsolatedScript(t *testing.T) {
	// Replace both network and package verification with local test doubles.
	const stub = `curl(){
 cat >wgcf <<'CLI'
#!/bin/bash
echo sensitive-account-output
case "$*" in
 "register --accept-tos") echo secret >wgcf-account.toml ;;
 update) [[ "$WGCF_LICENSE_KEY" == "mock-license" ]] || exit 1 ;;
 generate) test -f wgcf-account.toml && echo mock-profile >wgcf-profile.conf ;;
 *) exit 1 ;;
esac
CLI
}
sha256sum(){ cat >/dev/null; return "$VERIFY"; }
`
	for _, tc := range []struct{ verify, license, output string }{
		{"0", "", "register\ngenerate\nmock-profile\n"},
		{"0", "mock-license", "register\nlicense\ngenerate\nmock-profile\n"},
		{"0", "rejected-key", "register\nlicense\n"},
		{"1", "", ""},
	} {
		verify := tc.verify
		dir := t.TempDir()
		cmd := exec.Command("bash", "-c", stub + wgcfScript)
		cmd.Env = []string{"PATH=/usr/bin:/bin", "TMPDIR=" + dir, "VERIFY=" + verify}
		cmd.Stdin = strings.NewReader(tc.license + "\n")
		out, err := cmd.CombinedOutput()
		if string(out) != tc.output || (err != nil) != (verify == "1" || tc.license == "rejected-key") {
			t.Fatal("unexpected output or credential leak", err)
		}
		if verify == "1" && (err == nil || len(out) != 0) {
			t.Fatal("executed unverified package")
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Fatal("temporary files not removed")
		}
	}
}
