import assert from "node:assert/strict";
import { mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

import { ResponseCache } from "../src/index.js";

const folder = new URL("sessions/", import.meta.url);

for (const name of readdirSync(folder).sort()) {
  const session = JSON.parse(readFileSync(new URL(name, folder), "utf8"));
  test(`session ${name}`, (t) => {
    const home = mkdtempSync(join(tmpdir(), "response-cache-"));
    t.after(() => rmSync(home, { recursive: true, force: true }));
    replay(session, join(home, "cache.json"));
  });
}

function replay({ file: content, limit, start, steps }, file) {
  let now = Date.parse(start);
  if (content) writeFileSync(file, JSON.stringify(content));
  const open = () => new ResponseCache({ file, limit, now: () => now });
  let cache = open();
  const run = {
    get: (request) => cache.get(request)?.body ?? null,
    put: ([request, answer]) => cache.put(request, answer),
    purge: (what) => cache.purge(what),
    list: () => cache.list(),
    hosts: () => cache.stats().hosts,
    wait: (seconds) => void (now += seconds * 1000),
    reopen: () => {
      cache.save();
      cache = open();
    },
  };
  steps.forEach(([command, input, want], i) => {
    now += 1000;
    const got = run[command](input);
    if (want !== undefined) {
      assert.deepEqual(got, want, `step ${i + 1}, ${command} ${JSON.stringify(input)}: got ${JSON.stringify(got)}, released versions give ${JSON.stringify(want)}`);
    }
  });
}
