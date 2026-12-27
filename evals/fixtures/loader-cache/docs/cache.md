# Loader cache

`cache.Cache` keeps values for a fixed time and loads the missing ones with a function. Loads are slow and expensive, and many goroutines ask for the same key at once.

## Loading

- Callers that ask for the same key at the same time share one load.
- A slow load never holds up callers of other keys, or `Invalidate` and `Len`.
- Every caller of a shared load gets its value or its error. Errors are never cached.
- When the load function panics, every caller gets an error. The cache stays usable.

## Leaving early

- A caller whose context ends returns the context's error right away, even while the load is running.
- The load keeps running for the callers that are still waiting, no matter who started it.
- When every caller has left, the context passed to the load function is cancelled. The result of that load is thrown away, and a new `Get` starts a new load without waiting for the old one.

## Expiry and invalidation

- A value is fresh for `ttl`, counted from when its load finished. At exactly `ttl` it has expired.
- `Invalidate` drops the value of a key. If the key is being loaded, the value may already be out of date: callers who are waiting still get it, but it isn't cached, and a `Get` after `Invalidate` starts a new load.
- `Len` counts the fresh values.
