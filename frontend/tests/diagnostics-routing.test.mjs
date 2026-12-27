import test from "node:test";
import assert from "node:assert/strict";
import {mergeResults,safeReport,needsAttention} from "../src/features/diagnostics/checks.ts";
import {parseExport,normalizeRouting,shadowedRules,moveRule} from "../src/features/routing/routingRules.ts";

test("retry only changes requested checks and report omits private details",()=>{
 const old=[{key:"dns",status:"error",detail:"10.1.1.2"},{key:"tls",status:"warning",detail:"secret.example"}];
 const result=mergeResults(old,[{key:"dns",status:"ok",detail:"127.0.0.1"}]);
 assert.equal(result.filter(needsAttention).length,1);
 assert.equal(result[1],old[1]);
 assert.doesNotMatch(safeReport(result),/secret|127\.0|detail/);
});

test("routing editor preserves disabled rows and notes across import and reorder",()=>{
 const rules=[{kind:"domain",action:"direct",value:"example.net",comment:"Test"},{kind:"domain",action:"block",value:"ad.example.net"}];
 const cfg=normalizeRouting({rules,routing_version:2,block_torrent:false,sniff:false,enabled:true,split_dns:true,interval:"24h"});
 assert.equal(shadowedRules(cfg.rules).length,1);
 assert.deepEqual(shadowedRules(moveRule(cfg.rules,0,1)),[]);
 cfg.rules[0].disabled=true;
 const restored=normalizeRouting(parseExport(JSON.stringify(cfg)));
 assert.equal(restored.rules[0].comment,"Test");
 assert.equal(restored.rules[0].disabled,true);
 assert.equal(shadowedRules(restored.rules).length,0);
 assert.throws(()=>parseExport(JSON.stringify({...cfg,password:"private"})));
 assert.throws(()=>parseExport(JSON.stringify({...cfg,rules:[...rules,rules[1]]})));
});

import {groupChecks,retryKeys} from "../src/features/diagnostics/checks.ts";
test("diagnostics prioritizes failing sections and retains unknown checks",()=>{
 const items=[{key:"storage",status:"ok"},{key:"renewal",status:"warning"},{key:"control",status:"error"},{key:"extension",status:"ok"}];
 assert.deepEqual(groupChecks(items).map(([,rows])=>rows[0].key),["control","renewal","storage","extension"]);
 assert.deepEqual(retryKeys(["domain","domain"]),["domain","probe"]);
 assert.deepEqual(retryKeys(["profile"]),["profile"]);
});

test("panel protection groups service and live rules and retries both",()=>{
 const rows=[{key:"fail2ban",status:"ok"},{key:"panel_jail",status:"error",detail:"sensitive"}];
 assert.deepEqual(groupChecks(rows),[["Защита панели",rows]]);
 for(const row of rows) assert.deepEqual(retryKeys([row.key]).sort(),["fail2ban","panel_jail"]);
 assert.ok(!safeReport(rows).includes("sensitive"));
});
