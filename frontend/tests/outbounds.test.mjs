import test from "node:test";
import assert from "node:assert/strict";
import {
  emptyExit,
  isWarp,
  warpPlus,
  parseProfile,
  assign,
  targets,
  referenced,
} from "../src/features/routing/outboundModel.ts";
test("naive links decode userinfo, keep IPv6 and never use the fragment as credentials", () => {
  const e = parseProfile(
    "naive+https://user:p%40ss%23%25@[2001:db8::1]?padding=1#test",
    "naive",
  );
  assert.equal(e.Endpoint, "[2001:db8::1]:443");
  assert.equal(e.Secret, "p@ss#%");
  assert.throws(() => parseProfile("http://user:pass@remote", "naive"));
});
test("WireGuard import preserves base64 and partial routes, rejects multiple peers", () => {
  const raw =
    "[Interface]\nPrivateKey = x=\nAddress = 172.16.0.2/32\nAddress = 2606:4700::2/128\n[Peer]\nPublicKey = y=\nEndpoint = example.org:2408\nAllowedIPs = 0.0.0.0/0, ::/0";
  const e = parseProfile(raw, "warp");
  assert.deepEqual(parseProfile(raw, warpPlus), { ...e, Type: warpPlus });
  assert.equal(e.Secret, "x=");
  assert.equal(e.PublicKey, "y=");
  assert.equal(e.Addresses, "172.16.0.2/32,2606:4700::2/128");
  assert.throws(() => parseProfile(raw + "\n[Peer]\nPublicKey=z", "warp"));
  const partial = parseProfile(
    raw.replace("0.0.0.0/0", "10.0.0.0/8") +
      "\nMTU=1400\nPersistentKeepalive=0",
    "warp",
  );
  assert.equal(partial.MTU, 1400);
  assert.equal(partial.PersistentKeepalive, 0);
  assert.equal(partial.AllowedIPs, "10.0.0.0/8, ::/0");
  for (const bad of ["MTU=9001", "PersistentKeepalive=-1", "AllowedIPs=bad"])
    assert.throws(() => parseProfile(raw + "\n" + bad, "wireguard"));
  assert.throws(() => parseProfile(raw + "\nPresharedKey=x", "warp"));
});
test("group and user references survive immutable edits", () => {
  const a = {
    Default: "direct",
    Exits: [{ Name: "nl" }],
    Groups: [{ Name: "auto", Members: ["nl"] }],
    Rules: [],
    Users: {},
  };
  assert.deepEqual(targets(a), ["direct", "block", "nl", "auto"]);
  const b = assign(a, "__proto__", "auto");
  assert.ok(referenced(b, "auto"));
  assert.ok(referenced(b, "nl"));
  assert.deepEqual(assign(b, "__proto__", ""), a);
  assert.deepEqual(a.Users, {});
});

test("WARP+ uses a WireGuard profile without a stored license", () => {
  const z = emptyExit(warpPlus);
  assert.equal(z.Endpoint, "");
  assert.equal(z.Type, "warp-plus");
  assert.equal(z.Secret, "");
  assert.equal(emptyExit("warp").Endpoint, "");
  assert.ok(
    isWarp("warp") &&
      isWarp(z.Type) &&
      !isWarp("wireguard") &&
      !isWarp("socks5"),
  );
  assert.throws(() => parseProfile("PrivateKey=x", warpPlus));
});

import {
  splitMatch,
  serverMatch,
} from "../src/features/routing/serverMatch.ts";
test("server editor preserves IPv6 and normalizes domains", () => {
  assert.deepEqual(splitMatch("cidr:2001:db8::/32"), {
    kind: "cidr",
    value: "2001:db8::/32",
  });
  assert.equal(serverMatch("cidr", "2001:db8::/32"), "cidr:2001:db8::/32");
  assert.equal(serverMatch("domain", " ExAmple.ORG "), "domain:example.org");
  for (const bad of ["10.0.0.0/33", "::/129", "1000.0.0.1/24", "::bad::/64"])
    assert.throws(() => serverMatch("cidr", bad));
  assert.throws(() => serverMatch("domain", "https://example.org"));
});

import { exitNeedsApply } from "../src/features/routing/outboundModel.ts";
test("probe direct immediately and require saving new or edited exits", () => {
  const exit = {
    Name: "relay",
    Endpoint: "host:443",
    Secret: "",
    Disabled: false,
  };
  assert.equal(exitNeedsApply({ Name: "direct" }, []), false);
  assert.equal(exitNeedsApply(exit, []), true);
  assert.equal(exitNeedsApply({ ...exit }, [exit]), false);
  assert.equal(exitNeedsApply({ ...exit, Secret: "new" }, [exit]), true);
  assert.equal(exitNeedsApply(exit, [{ ...exit, Disabled: true }]), true);
});

import {
  probeFailure,
  tunnelError,
} from "../src/features/routing/outboundModel.ts";
test("probe diagnostics use the selected endpoint port and distinguish handshake and HTTPS", () => {
  assert.match(probeFailure("handshake", "[2606:4700::1]:4500"), /UDP.*4500/);
  assert.match(probeFailure("http_403", "example.org:2408", 12345), /HTTP 403/);
  assert.match(probeFailure("trace_eof", ""), /закрылось/);
  assert.match(probeFailure("trace_family", ""), /семейства/);
  assert.match(probeFailure("disabled", ""), /отключён/);
  assert.match(probeFailure("allowed_ips", "example.org:2408"), /AllowedIPs/);
  assert.equal(tunnelError(emptyExit("warp")), "");
  assert.ok(tunnelError({ MTU: 1279 }));
  assert.ok(tunnelError({ PersistentKeepalive: 65536 }));
});
test("Naive cascade transport follows the imported link", () => {
  const url = "naive+https://user:pw@remote.example:443";
  const e = parseProfile(url + "?padding=1&uot=2&tfo=1#user", "naive");
  assert.equal(e.UOT, 2);
  assert.equal(e.TFO, true);
  assert.equal(!!e.DisablePadding, false);
  assert.equal(!!parseProfile(url, "naive").DisablePadding, false);
  assert.equal(parseProfile(url + "?padding=0", "naive").DisablePadding, true);
  assert.throws(() => parseProfile(url + "?padding=0&padding=1", "naive"));
  assert.equal(parseProfile(url, "naive").UOT, undefined);
  for (const q of ["uot=1", "uot=2&uot=2", "uot=", "tfo=2"])
    assert.throws(() => parseProfile(url + "?" + q, "naive"));
});

import {exitProbeSummary} from "../src/features/routing/outboundModel.ts";
test("partial IPv6 and DoH failures do not look like full success",()=>{
 const row={IP:"192.0.2.1",Error6:"trace_eof",DNS4:"ok",DNS6:"failed"};
 assert.match(exitProbeSummary(row,""),/IPv4.*IPv6.*закрылось.*DoH/);
 assert.match(exitProbeSummary({...row,IPv6:"2001:db8::1"},""),/DoH.*IPv6/);
 assert.equal(exitProbeSummary({IP:row.IP,IPv6:"2001:db8::1"},""),"Проверка пройдена");
});

test("Naive QUIC imports and transport changes require applying before a probe", () => {
  const h3 = parseProfile("naive+quic://user:pass@[2001:db8::1]:8443?uot=2", "naive");
  assert.equal(h3.Transport, "h3");
  assert.equal(h3.Endpoint, "[2001:db8::1]:8443");
  assert.equal(h3.UOT, 2);
  const url = "naive+https://user:pass@example.org";
  const old = parseProfile(url, "naive");
  assert.equal(old.Transport, undefined);
  const viaQUIC = parseProfile(url + "?quic=1", "naive");
  assert.equal(viaQUIC.Transport, "h3");
  assert.equal(exitNeedsApply(old, [viaQUIC]), true);
  assert.equal(exitNeedsApply({ ...old, Transport: "auto" }, [old]), true);
  assert.throws(() => parseProfile(url + "?quic=1&quic=0", "naive"));
  assert.throws(() => parseProfile("naive+quic://u:p@host?quic=0", "naive"));
});
