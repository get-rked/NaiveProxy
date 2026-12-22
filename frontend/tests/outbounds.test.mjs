import test from "node:test";
import assert from "node:assert/strict";
import {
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
test("WireGuard import preserves base64 and rejects multiple peers and partial routes", () => {
  const raw =
    "[Interface]\nPrivateKey = x=\nAddress = 172.16.0.2/32\nAddress = 2606:4700::2/128\n[Peer]\nPublicKey = y=\nEndpoint = example.org:2408\nAllowedIPs = 0.0.0.0/0, ::/0";
  const e = parseProfile(raw, "warp");
  assert.equal(e.Secret, "x=");
  assert.equal(e.PublicKey, "y=");
  assert.equal(e.Addresses, "172.16.0.2/32,2606:4700::2/128");
  assert.throws(() => parseProfile(raw + "\n[Peer]\nPublicKey=z", "warp"));
  assert.throws(() =>
    parseProfile(raw.replace("0.0.0.0/0", "10.0.0.0/8"), "warp"),
  );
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
