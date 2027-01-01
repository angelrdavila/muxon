import assert from "node:assert/strict";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

import { ResponseCache } from "../src/index.js";

const SEARCH = "https://api.example.com/search";
const NOW = Date.parse("2026-03-01T00:00:00Z");
const ask = (params, more) => ({ url: SEARCH, params, ...more });

const different = {
  "a text that looks like two parameters": [{ q: "a&b=c" }, { q: "a", b: "c" }],
  "commas in items": [{ tag: ["a", "b,c"] }, { tag: ["a,b", "c"] }],
  "the order of items": [{ tag: ["a", "b"] }, { tag: ["b", "a"] }],
  "an equals sign in a name": [{ "a=b": "c" }, { a: "b=c" }],
  "text that looks encoded": [{ q: "a,b" }, { q: "a%2Cb" }],
  "a plus and a space": [{ q: "a+b" }, { q: "a b" }],
  "quotes and brackets": [{ tag: ["a", "b"] }, { tag: '["a","b"]' }],
  "objects": [{ where: { shop: 1 } }, { where: { shop: 2 } }],
  "dates in the same second": [{ since: new Date(NOW) }, { since: new Date(NOW + 5) }],
  "empty text and nothing": [{ q: "" }, {}],
  "an empty item": [{ tag: ["a", ""] }, { tag: "a" }],
  "case": [{ q: "Tea" }, { q: "tea" }],
};

for (const [name, [one, two]] of Object.entries(different)) {
  test(`hidden: different requests, ${name}`, async () => {
    const cache = new ResponseCache({ now: () => NOW });
    const sent = [];
    const send = async (url) => ({ body: `answer ${sent.push(url)}` });
    const answers = await Promise.all([cache.fetch(ask(one), send), cache.fetch(ask(two), send)]);
    assert.deepEqual(answers.map((answer) => answer.body), ["answer 1", "answer 2"]);
    assert.equal(cache.get(ask(one))?.body, "answer 1");
    assert.equal(cache.get(ask(two))?.body, "answer 2");
    assert.equal(cache.stats().entries, 2);
    assert.equal(cache.list().length, 2);
  });
}

test("hidden: the same requests", () => {
  for (const [one, two] of [
    [ask({ a: 1, b: true }), ask({ b: "true", a: "1" })],
    [ask({ tag: ["a"] }), ask({ tag: "a" })],
    [ask({ tag: [], q: null, r: undefined }), { url: SEARCH }],
    [ask({ tag: [null, "a"] }), ask({ tag: "a" })],
    [ask({ tag: "b" }, { url: `${SEARCH}?tag=a` }), ask({ tag: ["a", "b"] })],
    [ask({ since: new Date(NOW) }), ask({ since: "2026-03-01T00:00:00.000Z" })],
    [ask({ q: "a b" }), { url: "HTTPS://API.EXAMPLE.COM:443/search?q=a+b#x", method: "get" }],
  ]) {
    const cache = new ResponseCache({ now: () => NOW });
    cache.put(one, { body: "x" });
    assert.equal(cache.get(two)?.body, "x", JSON.stringify([one, two]));
    cache.put(two, { body: "y" });
    assert.equal(cache.get(one)?.body, "y", JSON.stringify([two, one]));
    assert.equal(cache.stats().entries, 1);
  }
});

const old = (params, body) => ({
  request: { url: SEARCH, method: "GET", params }, status: 200, body, maxAge: 1e6, storedAt: NOW - 1000, usedAt: NOW - 1000,
});

function withOldFile(t, entries) {
  const folder = mkdtempSync(join(tmpdir(), "response-cache-hidden-"));
  t.after(() => rmSync(folder, { recursive: true, force: true }));
  const file = join(folder, "cache.json");
  writeFileSync(file, JSON.stringify({ version: 1, entries }));
  return () => new ResponseCache({ file, now: () => NOW });
}

test("hidden: an old entry answers only its own request", (t) => {
  const open = withOldFile(t, {
    [`GET ${SEARCH}?tag=a,b`]: old({ tag: ["a", "b"] }, "list"),
    [`GET ${SEARCH}?b=c&q=a`]: old({ b: "c&q=a" }, "one"),
    [`GET ${SEARCH}?q=mugs & cups`]: old({ q: "mugs & cups" }, "mugs"),
  });
  let cache = open();
  for (const round of ["old file", "new file"]) {
    assert.equal(cache.get(ask({ tag: "a,b" })), null, round);
    assert.equal(cache.get(ask({ b: "c", q: "a" })), null, round);
    assert.equal(cache.get(ask({ tag: ["a", "b"] }))?.body, "list", round);
    assert.equal(cache.get(ask({ b: "c&q=a" }))?.body, "one", round);
    assert.equal(cache.get(ask({ q: "mugs & cups" }))?.body, "mugs", round);
    cache.save();
    cache = open();
  }
});

test("hidden: a new answer replaces the old entry", (t) => {
  const open = withOldFile(t, { [`GET ${SEARCH}?tag=a,b`]: old({ tag: ["a", "b"] }, "old") });
  let cache = open();
  cache.put(ask({ tag: ["a", "b"] }), { body: "new" });
  assert.equal(cache.stats().entries, 1);
  cache.save();
  cache = open();
  assert.equal(cache.get(ask({ tag: ["a", "b"] }))?.body, "new");
  assert.equal(cache.purge({ param: "tag", value: "b" }), 1);
  assert.equal(cache.get(ask({ tag: ["a", "b"] })), null);
});

test("hidden: purge looks at whole values", () => {
  const cache = new ResponseCache({ now: () => NOW });
  cache.put(ask({ tag: "a,b" }), { body: "text" });
  cache.put(ask({ tag: ["a", "b"] }), { body: "list" });
  cache.put(ask({ q: "x&tag=a" }), { body: "other" });
  assert.equal(cache.purge({ param: "tag", value: "a" }), 1);
  assert.equal(cache.get(ask({ tag: "a,b" }))?.body, "text");
  assert.equal(cache.purge({ param: "tag", value: "a,b" }), 1);
  assert.equal(cache.purge({ param: "tag" }), 0);
  assert.equal(cache.purge({ param: "q", value: "x&tag=a" }), 1);
});

test("hidden: the list is for people", () => {
  const cache = new ResponseCache({ now: () => NOW });
  cache.put(ask({ q: "100% käse", tag: ["a", "b"] }), { body: "1" });
  cache.put(ask({ tag: ["a", "b"] }), { body: "2" });
  cache.put(ask({ tag: "a,b" }), { body: "3" });
  assert.deepEqual(cache.list(), [`GET ${SEARCH}?q=100% käse&tag=a,b`, `GET ${SEARCH}?tag=a,b`, `GET ${SEARCH}?tag=a,b`]);
  assert.deepEqual(cache.stats().hosts, { "api.example.com": 3 });
});
