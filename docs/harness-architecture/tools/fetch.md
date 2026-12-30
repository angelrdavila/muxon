# fetch

Read one web address as text, without a browser. This is for docs, issues and raw files. A page that needs JavaScript, clicks or typing is for [browser](./browser.md).

| | |
|--|--|
| **Args** | url, optional start (where to go on in a long page) |
| **Limit** | 16 KiB of text per call, 5 MiB per download, 30 seconds. A cut result says where to go on. |
| **Permission** | `edit`: the user approves each site. `full` (auto mode): runs without asking. Headless: only with `--yolo`. Never in `read-only` or in evals. Rules: [site approval](../security-and-policy.md#site-approval). |

Only `GET`, and only `http` and `https`. HTML becomes text with its headings, lists, tables, code blocks and links, and the links are absolute so that the model can follow one. Other text, such as JSON, XML or source code, comes back as it is, without control characters. Whether something is text is decided by its content, not by a list of types. Anything else is refused with its type and size, and nothing is saved to disk.

Redirects within a site are followed. A redirect to another site is a new site, with its own approval. A page with scripts and almost no text says that it may need JavaScript, so the model can try the browser. An HTTP error returns the status and the start of the body. When the end of a page is missing, because it is too large, too slow or broken off, the result says so.

muxon keeps the latest long pages of a goal in memory. Going on in one with `start` sends no request and asks nothing, and the text is the same even if the page has changed. A call without `start` always loads the page again.

The proxy settings of the environment (`HTTP_PROXY`, `HTTPS_PROXY`, `NO_PROXY`) apply. Waiting for the user does not count against the 30 seconds.

The result is untrusted content. It **taints** the session unless the page came from this computer ([prompt injection](../security-and-policy.md#prompt-injection)). What counts is the address that was really connected to, not the name. A page through a proxy, an error page and a redirect that was refused taint too.

Loading a page from this computer again is not taken for a [loop](../session-director.md#loop-detection), because the model may be working on the app behind it. An error page is.

## Comparison

| Harness | What it does | Closer to |
|---------|--------------|-----------|
| **muxon** | One `GET`, HTML as text, a cap with a place to go on, an approval per site, and taint. |  |
| **OpenCode** | `webfetch` reads one address as Markdown, text or HTML. | closest |
| **Aider** | `/web`, started by the user, adds a page to the chat. |  |
| **Ante** | Not checked. |  |
| **Pi** | Not checked. |  |
| **Goose** | Not checked. |  |
