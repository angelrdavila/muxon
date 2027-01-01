import { parseKey } from "./key.js";

/** Counts the entries per host. */
export function countHosts(keys) {
  const hosts = {};
  for (const key of keys) {
    const { host } = new URL(parseKey(key).address);
    hosts[host] = (hosts[host] ?? 0) + 1;
  }
  return hosts;
}
