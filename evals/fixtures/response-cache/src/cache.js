import { evict } from "./evict.js";
import { keyOf } from "./key.js";
import { matcher } from "./purge.js";
import { toUrl } from "./request.js";
import { countHosts } from "./stats.js";
import { readEntries, writeEntries } from "./store.js";

export class ResponseCache {
  #file;
  #limit;
  #now;
  #entries;
  #running = new Map();
  #hits = 0;
  #misses = 0;

  /** Without a file, the entries live only as long as the cache. */
  constructor({ file, limit = 1000, now = Date.now } = {}) {
    this.#file = file;
    this.#limit = limit;
    this.#now = now;
    this.#entries = file ? readEntries(file) : new Map();
  }

  /** The stored answer as `{ status, body }`, or null. */
  get(request) {
    const entry = this.#entries.get(keyOf(request));
    const now = this.#now();
    if (!entry || now >= entry.storedAt + entry.maxAge * 1000) {
      this.#misses++;
      return null;
    }
    this.#hits++;
    entry.usedAt = now;
    return { status: entry.status, body: entry.body };
  }

  put(request, { status = 200, body, maxAge = 300 }) {
    const now = this.#now();
    const { url, method = "GET", params = {} } = request;
    const entry = { request: { url, method, params }, status, body, maxAge, storedAt: now, usedAt: now };
    this.#entries.set(keyOf(request), entry);
    evict(this.#entries, this.#limit);
  }

  /** The stored answer, or that of `send(url, method)`, which is then stored. */
  async fetch(request, send) {
    const stored = this.get(request);
    if (stored) return stored;
    const key = keyOf(request);
    if (!this.#running.has(key)) {
      const sending = Promise.resolve(send(toUrl(request), (request.method ?? "GET").toUpperCase()))
        .then((answer) => {
          this.put(request, answer);
          return { status: answer.status ?? 200, body: answer.body };
        })
        .finally(() => this.#running.delete(key));
      this.#running.set(key, sending);
    }
    return this.#running.get(key);
  }

  /** Removes entries and returns how many there were. See docs/cache.md. */
  purge(what) {
    const matches = matcher(what);
    const keys = [...this.#entries.keys()].filter(matches);
    for (const key of keys) this.#entries.delete(key);
    return keys.length;
  }

  list() {
    return [...this.#entries.keys()].sort();
  }

  stats() {
    return {
      entries: this.#entries.size,
      hosts: countHosts(this.#entries.keys()),
      hits: this.#hits,
      misses: this.#misses,
    };
  }

  save() {
    if (this.#file) writeEntries(this.#file, this.#entries);
  }
}
