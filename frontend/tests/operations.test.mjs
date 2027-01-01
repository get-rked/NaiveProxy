import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { stripTypeScriptTypes } from "node:module";

const source = readFileSync(new URL("../src/shared/operations.ts",import.meta.url),"utf8");
const poll=Function("api","Date","setTimeout","clearTimeout",
  stripTypeScriptTypes(source.replace(/^import .*$/m,"const {ApiError,$}=api;").replace("export async","async"))+";return waitForOperation;");

function clock(replies){
 let now=1000;
 const waits=[];
 const api={ApiError:class extends Error{},$:async()=>{
   const value=replies.shift();
   if(value instanceof Error)throw value;
   if(!value)throw new Error("unexpected request");
   return {operation_id:"job",...value};
 }};
 const run=poll(api,{now:()=>now},(fn,delay)=>{
   if(delay<=1500){now+=delay;waits.push(delay);fn()}
 },()=>{});
 return {run,waits};
}
test("short jobs complete at the first 200ms check",async()=>{
 const {run,waits}=clock([{status:"succeeded"}]);
 await run("job");
 assert.deepEqual(waits,[200]);
});
test("progress, temporary disconnect and rollback do not turn into success",async()=>{
 const {run,waits}=clock([{status:"running",phase:"export"},new TypeError(),{status:"failed",error:"rollback"}]);
 const progress=[];
 await assert.rejects(run("job",()=>assert.fail(),label=>progress.push(label)),/rollback/);
 assert.deepEqual(waits,[200,300,450]);
 assert.match(progress[0],/профилей/);
});
test("only a sustained loss of contact calls the port handoff",async()=>{
 const {run,waits}=clock(Array(12).fill(new TypeError()));
 let notified=0;
 await run("job",()=>notified++);
 assert.equal(notified,1);
 assert.ok(waits.reduce((a,b)=>a+b)>=5000);
});
test("a different operation cannot confirm a save",async()=>{
 await assert.rejects(clock([{operation_id:"other",status:"succeeded"}]).run("job"),/другую операцию/);
});
test("access must be acknowledged before a guarded change succeeds",async()=>{
 const {run}=clock([{status:"running",phase:"confirm"},{status:"succeeded"}]);
 let called=0;
 await run("job",undefined,undefined,async()=>{called++;return false});
 assert.equal(called,1);
});
