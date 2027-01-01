import { parseKey } from "./key.js";

/** Tells which keys a purge is about. */
export function matcher({ url, param, value }) {
  if (url === undefined && param === undefined) throw new TypeError("purge needs a url or a param");
  const start = url && new URL(url).href;
  return (key) => {
    const { address, params } = parseKey(key);
    if (start && !address.startsWith(start)) return false;
    if (param === undefined) return true;
    return value === undefined ? params.has(param) : Boolean(params.get(param)?.includes(String(value)));
  };
}
