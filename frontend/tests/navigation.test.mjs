import test from "node:test";
import assert from "node:assert/strict";
import {navigation,navigationPage,expandActiveParent,initialOpenKeys} from "../src/app/navigation.ts";
test("system groups all seven requested sections including notifications",()=>{
 const group=navigation.find(i=>i.key==="system-group");
 assert.equal(group.label,"Система");
 assert.deepEqual(group.children.map(i=>i.key),["security","updates","diagnostics","audit","backups","notifications","settings"]);
 for(const child of group.children){
  assert.equal(navigationPage(child.key).parent,"system-group");
  assert.equal(navigationPage(child.key).label,child.label);
  assert.ok(!navigation.some(i=>i.key===child.key));
 }
 assert.equal(navigationPage("notifications").parent,"system-group");
 assert.deepEqual(expandActiveParent([],"notifications"),["system-group"]);
 assert.equal(navigationPage("decoys").parent,"domain-group");
});
test("deep links open their own group and unknown or parent hashes fall back to overview",()=>{
 assert.deepEqual(expandActiveParent(["domain-group"],"settings"),["domain-group","system-group"]);
 assert.deepEqual(expandActiveParent(["system-group"],"security"),["system-group"]);
 assert.deepEqual(expandActiveParent([],"acl"),["domain-group"]);
 assert.equal(navigationPage("system-group").key,"overview");
 assert.equal(navigationPage("unknown").key,"overview");
});

test("retired statistics page is not in navigation",()=>{
 assert.ok(!navigation.some(i=>i.key==="history"||i.children?.some(c=>c.key==="history")));
 assert.equal(navigationPage("history").key,"overview");
});

test("both menu groups start collapsed except the parent of a directly opened page",()=>{
 assert.deepEqual(initialOpenKeys("overview"),[]);
 assert.deepEqual(initialOpenKeys("users"),[]);
 assert.deepEqual(initialOpenKeys("routing"),[]);
 assert.deepEqual(initialOpenKeys("connections"),["domain-group"]);
 assert.deepEqual(initialOpenKeys("audit"),["system-group"]);
});

test("Telegram is a standalone page next to automation",()=>{
 assert.deepEqual(navigationPage("telegram"),{key:"telegram",label:"Telegram"});
 assert.deepEqual(initialOpenKeys("telegram"),[]);
 assert.equal(navigation[navigation.findIndex(i=>i.key==="control")+1].key,"telegram");
});
