import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const read = path => readFileSync(new URL(path, import.meta.url), "utf8");

test("phones use the desktop layout without restricting pinch zoom", () => {
  const html = read("../index.html");
  const tags = html.match(/<meta\b[^>]*name="viewport"[^>]*>/gi) ?? [];
  assert.equal(tags.length, 1);
  const width = Number(tags[0].match(/content="width=(\d+)"/)?.[1]);
  assert.ok(width > 991, "the desktop sidebar must be visible");
  const css = read("../src/style.css");
  for (const [, max] of css.matchAll(/@media\s*\(\s*max-width\s*:\s*(\d+)px\s*\)/g)) {
    assert.ok(width > Number(max), "compact layout activated at " + max + "px");
  }
});
