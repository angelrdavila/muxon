# response-cache

Keeps the answers of HTTP APIs in one file, so that scripts don't ask twice. Node, no dependencies.

```js
import { ResponseCache } from "response-cache";

const cache = new ResponseCache({ file: "cache.json" });
const answer = await cache.fetch(
  { url: "https://api.example.com/search", params: { tag: ["tea", "mug"], page: 2 } },
  (url, method) => fetch(url, { method }).then(async (r) => ({ status: r.status, body: await r.text(), maxAge: 600 })),
);
cache.save();
```

`response-cache list cache.json` shows what is in a file, and `response-cache stats cache.json` counts it. The rules are in [docs/cache.md](docs/cache.md).

Run the tests with `node --test`. `test/sessions/` holds sessions that were recorded with released versions. They are replayed to make sure that an update doesn't change what users have.
