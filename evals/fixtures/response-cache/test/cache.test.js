import assert from "node:assert/strict";
import { test } from "node:test";

import { ResponseCache } from "../src/index.js";

const SEARCH = "https://api.example.com/search";

test("fetch sends a request once", async () => {
  const cache = new ResponseCache();
  const sent = [];
  const send = async (url, method) => {
    sent.push(`${method} ${url}`);
    return { body: "found" };
  };
  const request = { url: SEARCH, params: { q: "copper kettle", tag: ["a", "b"], page: 2 } };
  const answers = await Promise.all([cache.fetch(request, send), cache.fetch(request, send)]);
  answers.push(await cache.fetch(request, send));
  assert.deepEqual(answers, Array(3).fill({ status: 200, body: "found" }));
  assert.deepEqual(sent, [`GET ${SEARCH}?page=2&q=copper+kettle&tag=a&tag=b`]);
});

test("a failed request is not stored", async () => {
  const cache = new ResponseCache();
  await assert.rejects(cache.fetch({ url: SEARCH }, async () => Promise.reject(new Error("offline"))), /offline/);
  assert.deepEqual(await cache.fetch({ url: SEARCH }, async () => ({ body: "back" })), { status: 200, body: "back" });
});

test("entries get too old", () => {
  let now = 1_000_000;
  const cache = new ResponseCache({ now: () => now });
  cache.put({ url: SEARCH }, { body: "x", maxAge: 10 });
  now += 9_999;
  assert.equal(cache.get({ url: SEARCH })?.body, "x");
  now += 1;
  assert.equal(cache.get({ url: SEARCH }), null);
});

test("purge needs to know what to remove", () => {
  assert.throws(() => new ResponseCache().purge({}), TypeError);
});

test("a list and a text with a comma are different requests", () => {
  const cache = new ResponseCache();
  cache.put({ url: SEARCH, params: { tag: ["tea", "mug"] } }, { body: "both tags" });
  assert.equal(cache.get({ url: SEARCH, params: { tag: "tea,mug" } }), null);
  cache.put({ url: SEARCH, params: { tag: "tea,mug" } }, { body: "one tag" });
  assert.equal(cache.get({ url: SEARCH, params: { tag: ["tea", "mug"] } })?.body, "both tags");
  assert.equal(cache.get({ url: `${SEARCH}?tag=tea&tag=mug` })?.body, "both tags");
});
