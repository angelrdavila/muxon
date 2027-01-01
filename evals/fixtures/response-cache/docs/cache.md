# How the cache works

## Requests

A request has a `url`, and optionally a `method` (default `GET`) and `params`. Parameters in the query of the URL and in `params` are the same thing; for a name in both, the values are joined into one list.

This is what goes to the server, and it decides which requests are the same:

| Value | Sent as |
|---|---|
| text, number, boolean | its text, so `7` and `"7"` are the same |
| date | ISO 8601 with milliseconds |
| list | the parameter once per item, in order, so a list of one is the same as its item |
| object | JSON |
| `null`, `undefined`, empty list | not sent |

The order of the parameters, the case of the method and host, a default port and a `#fragment` make no difference. Everything else does.

## Entries

Two requests share an entry only if they are the same. An entry can be used until it is `maxAge` seconds old. When there are more than `limit` entries, those that were used longest ago are dropped.

Requests that are the same and are made at the same time are sent once.

## The file

`{"version": 1, "entries": {...}}`. Each entry has the request that it answers, the answer, and when it was stored and last used. A file that can't be read, or one of another version, counts as empty.

Users keep their files for months. An update must still find what an older version stored.

## Commands

- `list()` has one line per entry, sorted: method, address and parameters. It is meant for people, so values are shown as they are, without any encoding, and lists with commas.
- `purge({ url })` removes the entries whose address starts with `url`, whatever their parameters are.
- `purge({ param, value })` removes the entries in which the parameter has this value, alone or as an item of a list. Without `value`, it removes every entry that has the parameter.
- `stats()` counts entries per host, and hits and misses since the cache was opened.
