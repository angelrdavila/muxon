import { normalize } from "./request.js";

/** The key of a request's entry, such as `GET https://api.example.com/search?page=2&tag=a,b`. */
export function keyOf(request) {
  const { method, address, params } = normalize(request);
  const query = params.map(([name, items]) => `${name}=${items.join(",")}`).join("&");
  return `${method} ${address}${query && `?${query}`}`;
}

/** Takes a key apart again. */
export function parseKey(key) {
  const space = key.indexOf(" ");
  const mark = key.indexOf("?");
  const query = mark < 0 ? "" : key.slice(mark + 1);
  const params = new Map();
  for (const part of query ? query.split("&") : []) {
    const equals = part.indexOf("=");
    params.set(part.slice(0, equals), part.slice(equals + 1).split(","));
  }
  return {
    method: key.slice(0, space),
    address: key.slice(space + 1, mark < 0 ? undefined : mark),
    params,
  };
}
