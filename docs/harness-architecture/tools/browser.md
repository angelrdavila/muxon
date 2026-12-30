# browser

Use a web page the way a person does: open it, read it, click, type. This is mainly for trying the app that the model is building. To read a page that needs none of this, [fetch](./fetch.md) is cheaper.

| | |
|--|--|
| **Args** | action, and what it needs of url, ref, text, key |
| **Limit** | 16 KiB of page text per call, 30 seconds per action |
| **Permission** | `edit`: the user approves each site. `full` (auto mode): runs without asking. Headless: only with `--yolo`. Never in `read-only` or in evals. Rules: [site approval](../security-and-policy.md#site-approval). |

| Action | Does |
|--------|------|
| `open` | Go to a url |
| `read` | Return the page, or the part below a ref |
| `find` | Return the lines of the page that contain a text, with their refs |
| `click` | Click a ref |
| `type` | Replace the text of a field; with `key` it then presses that key, such as `Enter` |
| `select` | Choose an option of a list by its text |
| `press` | Press a key, on a ref or on the page |
| `wait` | Wait until a text is on the page |
| `back` | Go back |
| `screenshot` | Take a picture of the page (see below) |
| `close` | End the browser |

## What the model sees

An outline of the page, not its HTML and not a picture, so that it works for models without vision:

```text
Page: Sign in — http://localhost:3000/login
heading "Sign in" (level 1)
textbox "Email" [e3] value "ada@example.com"
textbox "Password" [e4]
button "Continue" [e5] disabled
link "Forgot password?" [e6]
Errors since the last call:
  console: Uncaught TypeError: user is undefined (login.js:14)
  request: POST http://localhost:3000/api/session failed with 500
```

- It comes from the browser's accessibility tree: role, name, value and state. Elements that can be used have a **ref**. A ref counts until the page changes. An old one fails with a hint to read again, and never hits another element.
- Every action returns what the page looks like afterwards, so the model needs no second call. When only a part changed, only that part may be returned, and the result says so.
- Errors in the console, exceptions and failed requests since the last call are part of every result, because they are why a page that looks fine does not work.
- What does not fit is cut, and the result says how to see the rest: `read` with a ref, or `find`. A part of the page that can't be read, such as a frame, is named and never left out silently.
- After an action the harness waits until the page is quiet, with a limit. It does not know frameworks. When the limit is reached the result says that the page is still loading.
- Dialogs: an `alert` is closed. A `confirm` or `prompt` is dismissed. The text of each is in the result.
- A link that opens a new tab moves the browser to that tab, and the result says so.

Clicking something that is hidden, covered or disabled fails and says why.

## Which browser

muxon drives a browser that is already installed, over the Chrome DevTools Protocol ([ADR-017](../adrs.md#adr-017--drive-the-installed-browser)). It downloads none. It looks for the common Chromium browsers, and any other one that speaks the protocol works when the user names it:

```toml
# ~/.muxon/config.toml
[browser]
path = "/opt/my-browser/browser"  # default: the first one found
visible = true                    # default: false, no window
args = ["--lang=de"]              # extra flags, default: none
```

Only the user can set these, never a project, because `path` is a program that muxon runs. Without a browser the tool is still offered, and its first call says what was looked for and how to set `path`.

**Own profile.** The browser starts with an empty profile in a temporary folder, so it has none of the user's sign-ins, history or extensions. It is deleted when the browser ends. The browser's own sandbox stays on. Its environment is scrubbed like that of any [subprocess](../tool-runtime.md#subprocesses).

**Lifetime.** One browser for a session. It starts with the first `open` and lives until `close` or the end of the session, over several goals. If it crashes or the user closes its window, the next call says so and `open` starts a new one.

**Not allowed.** Downloads, choosing files, and permissions such as the camera. Addresses other than `http` and `https`.

It is not the Browser tab of the desktop app. That one is for the user, uses the system's web view, and the model does not see it ([desktop-plan.md](../desktop-plan.md#step-314--browser)).

## Safety

Page content is untrusted. It is wrapped as such in context, and it **taints** the session unless every frame of the page came from this computer ([prompt injection](../security-and-policy.md#prompt-injection)). This holds for each call, so a page that stays open taints the next goal again when it is read there.

A click or redirect that leads the page to a new site is stopped until that site is approved. What a page loads by itself, such as scripts, pictures and frames, is not held back, because most apps would break.

Using the browser is not verification. It never sets the verified flag ([verifier.md](../verifier.md)). `read`, `find` and `wait` are never answered from the result cache, because the page can change without a call.

## Screenshots

`screenshot` saves a PNG in the folder of the session and returns its path. The model gets the picture itself only when its profile has `vision: true` ([model-router.md](../model-router.md#capability-profile)). Otherwise the result says that this model can't see pictures and that `read` returns the page as text. Pictures cost many tokens, so only the latest ones stay in context.

## Comparison

| Harness | What it does | Closer to |
|---------|--------------|-----------|
| **muxon** | A built-in tool on the installed browser, in the CLI and the desktop app. An outline with refs, capped. An approval per site, and taint. |  |
| **OpenCode** | Page snapshots, clicks, screenshots and inspection, attached by its desktop app. No approval per action. | closest |
| **Aider** | No browser. |  |
| **Ante** | Not part of the default daemon profile. |  |
| **Pi** | A skill or MCP server can add one. |  |
| **Goose** | The Playwright MCP server, added as an extension. Needs Node. |  |
