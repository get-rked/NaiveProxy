import test from "node:test";
import assert from "node:assert/strict";
import { applyActivity, watchActivity } from "../src/features/users/activity.ts";

test("activity merges changed accounts, preserves untouched rows and handles a fresh snapshot", () => {
  const initial = [
    { username: "alice" },
    { username: "bob" },
    { username: "retired" },
  ];
  const users = [{ username: "bob", used_bytes: 1 }, { username: "__proto__" }];
  const result = applyActivity(initial, {
    full: false,
    users,
    removed: ["retired"],
  });
  assert.equal(result[0], initial[0]);
  assert.deepEqual(result, [initial[0], ...users]);
  assert.deepEqual(
    applyActivity(result, { full: true, users: [], removed: [] }),
    [],
  );
  assert.equal(initial.length, 3);
});

test("stream renews normally, falls back on error and stops all timers", (t) => {
  const timers = new Map();
  const streams = [];
  class Source {
    constructor(url) {
      assert.equal(url, "api/events");
      streams.push(this);
    }
    addEventListener(name, fn) {
      this[name] = fn;
    }
    close() {
      this.closed = true;
    }
  }
  globalThis.EventSource = Source;
  globalThis.window = {
    EventSource: Source,
    setTimeout(fn, delay) {
      timers.set(fn, delay);
      return fn;
    },
    clearTimeout(fn) {
      timers.delete(fn);
    },
  };
  t.after(() => {
    delete globalThis.window;
    delete globalThis.EventSource;
  });
  const updates = [];
  let polls = 0;
  const stop = watchActivity(
    (event) => updates.push(event),
    () => polls++,
  );
  streams[0].onmessage({ data: '{"full":true,"users":[],"removed":[]}' });
  assert.equal(updates.length, 1);
  streams[0].renew();
  assert.ok(streams[0].closed);
  const [renew] = timers.keys();
  timers.delete(renew);
  renew();
  streams[0].onerror();
  assert.equal(polls, 0);
  streams[1].onerror();
  assert.ok(streams[1].closed);
  assert.equal(polls, 1);
  assert.deepEqual([...timers.values()], [5000]);
  stop();
  assert.equal(timers.size, 0);
});
