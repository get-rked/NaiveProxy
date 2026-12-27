import test from "node:test";
import assert from "node:assert/strict";
import {defaultRules,normalizeRouting,moveRule,ruleKey,ruleLabel} from "../src/features/routing/routingRules.ts";
const legacy={enabled:true,direct_ru:true,direct_by:false,direct_lan:true,block_ads:false,split_dns:true,sniff:true,interval:"24h",direct:["example.org","AS13335"],proxy:["192.0.2.0/24"],reject:[]};
test("defaults expose technical rules and do not contain a torrent row",()=>{const r=defaultRules();const labels=r.map(ruleLabel);for(const v of ["geo:private","geo:ru","geo:by","geosite:apple","geosite:category-ads-all"])assert.ok(labels.includes(v),v);assert.equal(r.length,5);assert.ok(!r.some(x=>x.kind==="torrent"||x.kind==="ip"||x.kind==="domain"))});
test("migration preserves flags, custom rules and DNS defaults",()=>{const p=normalizeRouting(legacy);assert.equal(p.direct_dns,"77.88.8.8");assert.equal(p.proxy_dns,"1.1.1.1");assert.ok(p.rules.some(r=>r.kind==="asn"&&r.action==="direct"));assert.ok(p.rules.some(r=>r.kind==="ip"&&r.action==="proxy"));assert.ok(p.block_torrent);assert.ok(p.rules.some(r=>ruleLabel(r)==="geosite:apple"));assert.ok(!p.rules.some(r=>r.value==="category-ads-all"||r.value==="by"))});
test("old table migrates the torrent row into a switch and combines Apple and country",()=>{const p=normalizeRouting({...legacy,block_torrent:false,rules:[{action:"block",kind:"torrent",value:""},{action:"direct",kind:"apple",value:""},{action:"proxy",kind:"country",value:"ru"}]});assert.equal(p.routing_version,2);assert.equal(p.block_torrent,true);assert.ok(!p.rules.some(r=>r.kind==="torrent"));assert.ok(p.rules.some(r=>ruleLabel(r)==="geo:ru"&&r.action==="proxy"));assert.ok(p.rules.some(r=>ruleLabel(r)==="geosite:apple"));assert.equal(p.rules.length,2)});
test("explicit empty table is not restored and user DNS is preserved",()=>{const p=normalizeRouting({...legacy,rules:[],direct_dns:"8.8.8.8",proxy_dns:"9.9.9.9"});assert.deepEqual(p.rules,[]);assert.equal(p.block_torrent,false);assert.equal(p.direct_dns,"8.8.8.8");assert.equal(p.proxy_dns,"9.9.9.9");assert.equal(normalizeRouting({...p,block_torrent:true}).block_torrent,true)});
test("moving rules changes priority without mutating original order",()=>{const r=defaultRules();const moved=moveRule(r,0,2);assert.equal(moved[2].value,"category-ads-all");assert.equal(r[0].value,"category-ads-all");assert.equal(moveRule(r,0,-1),r);assert.equal(ruleKey({kind:"domain",action:"direct",value:".Example.ORG"}),"domain:example.org");assert.equal(ruleKey({kind:"asn",action:"direct",value:"AS13335"}),"asn:13335")});

test("complete old preset groups collapse without moving custom exceptions",()=>{
 const rule=(kind,value,action="direct")=>({kind,value,action});
 const rows=[rule("domain","special.by","proxy"),rule("domain","by"),rule("domain","xn--90ais"),rule("geo","by"),rule("geosite","apple"),...["17.0.0.0/8","2403:300::/32","2620:149::/32","2a01:b740::/32"].map(v=>rule("ip",v)),rule("domain","ru","block"),rule("geo","ru")];
 const p=normalizeRouting({...legacy,routing_version:2,block_torrent:false,rules:rows});
 assert.deepEqual(p.rules.map(ruleLabel),["domain:special.by","geo:by","geosite:apple","domain:ru","geo:ru"]);
 assert.equal(p.rules[3].action,"block");
 assert.deepEqual(normalizeRouting(p).rules,p.rules);
});
import {parseExport} from "../src/features/routing/routingRules.ts";
test("IPv6 resolver defaults, compatibility and export",()=>{
 const p=normalizeRouting(legacy);
 assert.equal(p.direct_dns_ipv6,"2a02:6b8::feed:ff");
 assert.equal(p.proxy_dns_ipv6,"2606:4700:4700::1111");
 assert.equal(p.use_direct_ipv6,false);
 const custom=normalizeRouting({...legacy,proxy_dns:"2001:db8::53",proxy_dns_tls_name:"dns.example.org",direct_dns:"fd00::53"});
 assert.equal(custom.proxy_dns_ipv6_tls_name,"dns.example.org");
 assert.ok(custom.use_direct_ipv6&&custom.prefer_proxy_ipv6);
 assert.deepEqual(parseExport(JSON.stringify(custom)),custom);
 assert.throws(()=>parseExport(JSON.stringify({...p,use_direct_ipv6:"false"})));
});
