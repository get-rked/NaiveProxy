import test from "node:test";
import assert from "node:assert/strict";
import {applyActivity} from "../src/features/users/activity.ts";

test("activity merges changed accounts, preserves untouched rows and handles a fresh snapshot", () => {
  const initial = [{username:"alice"}, {username:"bob"}, {username:"retired"}];
  const users = [{username:"bob", used_bytes:1}, {username:"__proto__"}];
  const result = applyActivity(initial, {full:false, users, removed:["retired"]});
  assert.equal(result[0], initial[0]);
  assert.deepEqual(result, [initial[0], ...users]);
  assert.deepEqual(applyActivity(result, {full:true, users:[], removed:[]}), []);
  assert.equal(initial.length, 3);
});
