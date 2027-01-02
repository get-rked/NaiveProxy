import test from "node:test";
import assert from "node:assert/strict";
import {navigation,navigationPage,expandActiveParent,initialOpenKeys} from "../src/app/navigation.ts";
test("system groups maintenance and the five standalone tools",()=>{
 const group=navigation.find(i=>i.key==="system-group");
 assert.equal(group.label,"Система");
 assert.deepEqual(group.children.map(i=>i.key),["security","telegram","route","fleet","traffic","statistics","updates","diagnostics","audit","backups","notifications","settings"]);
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

test("system tools have separate deep links and no automation submenu",()=>{
 const group=navigation.find(i=>i.key==="system-group");
 const pages={telegram:"Telegram",route:"Проверка маршрута",fleet:"Серверы",traffic:"Трафик",statistics:"Статистика"};
 for(const [key,label] of Object.entries(pages)){
  assert.deepEqual(group.children.find(child=>child.key===key),{key,label});
  assert.deepEqual(navigationPage(key),{key,label,parent:"system-group"});
  assert.deepEqual(initialOpenKeys(key),["system-group"]);
 }
 assert.ok(!navigation.flatMap(item=>[item,...(item.children||[])]).some(item=>item.key==="control"||item.label==="Автоматизация"));
});

test("old automation bookmarks still open Telegram",()=>{
 assert.deepEqual(navigationPage("control"),navigationPage("telegram"));
 assert.deepEqual(initialOpenKeys("control"),["system-group"]);
});
