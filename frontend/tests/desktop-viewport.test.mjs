import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const read = path => readFileSync(new URL(path, import.meta.url), "utf8");

test("login and dashboard adapt to device width on first paint and allow zoom",()=>{
 const tags=read("../index.html").match(/<meta\b[^>]*name="viewport"[^>]*>/gi)??[];
 assert.equal(tags.length,1);
 assert.match(tags[0],/width=device-width/);
 assert.match(tags[0],/initial-scale=1/);
 assert.doesNotMatch(tags[0],/maximum-scale|user-scalable/);
 assert.doesNotMatch(read("../src/main.tsx")+read("../src/app/SystemToolPage.tsx"),/np-layout/);
});
