/**
 * Brings a request into one form: an upper-case method, an address without a
 * query, and the parameters as a list of values per name, sorted by name.
 */
export function normalize({ url, method = "GET", params = {} }) {
  const address = new URL(url);
  const values = new Map();
  const add = (name, value) => {
    for (const item of Array.isArray(value) ? value : [value]) {
      if (item === null || item === undefined) continue;
      if (!values.has(name)) values.set(name, []);
      values.get(name).push(item);
    }
  };
  for (const [name, value] of address.searchParams) add(name, value);
  for (const [name, value] of Object.entries(params)) add(name, value);
  address.search = "";
  address.hash = "";
  return {
    method: method.toUpperCase(),
    address: address.href,
    params: [...values].sort(([a], [b]) => (a < b ? -1 : 1)),
  };
}

/** The text that is sent for one value. */
export function wireValue(value) {
  if (value instanceof Date) return value.toISOString();
  return typeof value === "object" ? JSON.stringify(value) : String(value);
}

/** The URL that a request is sent to. */
export function toUrl(request) {
  const { address, params } = normalize(request);
  const query = new URLSearchParams();
  for (const [name, items] of params) {
    for (const item of items) query.append(name, wireValue(item));
  }
  return params.length ? `${address}?${query}` : address;
}
