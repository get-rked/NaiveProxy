import test from "node:test";
import assert from "node:assert/strict";
import {loginRequest} from "../src/features/auth/loginRequest.ts";

function submit() {
 const data = new FormData();
 data.set("username","admin");
 data.set("password"," dummy +/@ ");
 data.set("code","001234");
 return loginRequest(data,new AbortController().signal);
}
test("login submits actual field values and confirms the session under the panel prefix",async t=>{
 const calls=[];
 t.mock.method(globalThis,"fetch",async (url,options)=>{
  calls.push(url);
  assert.equal(options.credentials,"same-origin");
  if(url==="api/login"){
   assert.deepEqual(JSON.parse(options.body),{username:"admin",password:" dummy +/@ ",code:"001234"});
   return Response.json({username:"admin",csrf_token:"token"});
  }
  return Response.json({username:"admin"});
 });
 assert.equal(await submit(),"token");
 assert.deepEqual(calls,["api/login","api/account"]);
});
test("a rejected session cannot cause a silent redirect loop",async t=>{
 t.mock.method(globalThis,"fetch",async url=>url==="api/login"?
  Response.json({username:"admin",csrf_token:"token"}):new Response("",{status:401}));
 await assert.rejects(submit(),/cookies/);
});
test("show a specific error for rejected credentials, TOTP and rate limits",async t=>{
 const replies=[new Response("invalid credentials",{status:401}),new Response("invalid or missing TOTP code",{status:401}),new Response("",{status:429})];
 t.mock.method(globalThis,"fetch",async()=>replies.shift());
 for(const message of [/пароль/,/TOTP/,/попыток/]) await assert.rejects(submit(),message);
});
