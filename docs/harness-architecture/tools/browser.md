# browser

Use a web page the way a person does: open it, read it, click, type. This is mainly for trying the app that the model is building. To read a page that needs none of this, [fetch](./fetch.md) is cheaper.

| | |
|--|--|
| **Args** | action, and what it needs of url, ref, text, key, secret |
| **Limit** | 16 KiB of page text per call, 30 seconds per action |
| **Permission** | `edit`: the user approves each site. `full` (auto mode): runs without asking. Headless: only with `--yolo`. Never in `read-only` or in evals. Rules: [site approval](../security-and-policy.md#site-approval). |

| Action | Does |
|--------|------|
| `open` | Go to a url |
| `read` | Return the page, or the part below a ref. When nothing is below it, go on from there |
| `find` | Return the lines of the page that contain a text, each with a ref |
| `click` | Click a ref |
| `type` | Replace the text of a field; with `key` it then presses that key, such as `Enter`. `secret` instead of `text` enters a [secret of the user](../secret-store.md#use-on-a-website) by its name, after the user allowed it |
| `select` | Choose an option of a list by its text |
| `press` | Press a key, on a ref or on the page |
| `wait` | Wait until a text is on the page |
| `back` | Go back. A tab without a page before it is closed |
| `screenshot` | Take a [picture](#screenshots) of what is visible, or of the part at a ref |
| `close` | End the browser |

## What the model sees

An outline of the page, not its HTML and not a picture, so that it works for models without vision:

```text
Page: "Sign in" — http://localhost:3000/login
heading "Sign in" (level 1)
textbox "Email" [e3] value "ada@example.com"
textbox "Password" [e4]
button "Continue" [e5] disabled
list
  link "Forgot password?" [e6]
  link "Create an account" [e7]
Errors since the last call:
  console: "Uncaught TypeError: user is undefined" (login.js:14)
  request: POST http://localhost:3000/api/session failed with 500
```

- It comes from the browser's accessibility tree: role, name, value and state. Elements that can be used have a **ref**, also ones that are no control but react to a click. A ref counts until the page changes at that place. An old one fails with a hint to read again, and never hits another element: when several elements have the same name, such as *Delete* in each row, the text around them has to be the same as well.
- Every text of the page is in quotes, with control characters escaped, and addresses are one word. So a page can't write a line, a ref or an error that looks like one of muxon's.
- Every action returns what the page looks like afterwards, so the model needs no second call. The first line says what was done and to what, such as `Clicked button "Continue"`. When the page is too long for one result, only what changed is returned, and the result says so.
- Errors in the console, exceptions and failed requests since the last call are part of every result, because they are why a page that looks fine does not work.
- What does not fit is cut, and the last line has a ref to read on from, or `find` finds it. A part of the page that can't be read, such as a frame, is named and never left out silently.
- A `wait` whose text does not come within 20 seconds has failed. The result still has the page.
- A site that the user refused is no error of the browser: the page stays where it is, and the first lines say which site it wanted to go to and what the user answered.
- After an action the harness waits until the page is quiet: nothing is loading, no request runs, and its content did not change for half a second. It does not know frameworks. After 10 seconds the result says that the page is still loading, and what it waited for.
- A page that a script keeps busy, or whose site does not answer, can't be read. The result says so, and `open` goes on in a new tab.
- When a page can't be loaded, for example because its server stopped, the result names its address and says to check the server and open the page again. A page that is already open stays as it is without its server, and what it fails to load is among its errors. This also happens for a moment after muxon verified the work, because it pauses the [processes](./process.md) in that time.
- The address of a [preview](./preview.md#the-page) works too, and needs no server of the project and no approval. The page is in a frame of the outline, and what it could not load is below it. `screenshot` shows it as the user sees it. It comes from this computer, so it does not taint.
- Dialogs: an `alert` is closed. A `confirm` or `prompt` is dismissed. The text of each is in the result. A page that asks whether to leave it is left.
- A link that opens a new tab moves the browser to that tab, and the result says so. `open` closes all tabs but one.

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

Only the user can set these, never a project, because `path` is a program that muxon runs. They are read again with each `open` and count from the next start of the browser, so a corrected `path` needs no new session. Without a browser the tool is still offered, and its first call says what was looked for and how to set `path`.

**Own profile.** The browser starts with an empty profile in a temporary folder, so it has none of the user's sign-ins, history or extensions. It is deleted when the browser ends. The browser's own sandbox stays on. Its environment is scrubbed like that of any [subprocess](../tool-runtime.md#subprocesses).

**Lifetime.** One browser for a session. It starts with the first `open` and lives over several goals, also when one is cancelled or the chat is cleared. It ends with `close`, and when the session ends or muxon quits. In the desktop app it stays while the user looks at another session. In `muxon run` it ends with the goal. If it crashes or the user closes its window, the next call says so and `open` starts a new one.

If muxon itself is killed, the browser ends too, because the pipe between them closes, but its temporary folder stays.

**Control.** Over a pipe, not over a port that other programs could use. That works on Unix and on Windows.

**Not allowed.** Downloads, choosing files, permissions such as the camera, tabs that a script opens without a click, and signing in with the password window of the browser (HTTP authentication). Addresses other than `http` and `https`.

It is not the Browser tab of the desktop app. That one is for the user, uses the system's web view, and the model does not see it ([desktop-plan.md](../desktop-plan.md#step-314--browser)).

## Safety

Page content is untrusted. It is wrapped as such in context, and it **taints** the session unless every frame of the page came from this computer ([prompt injection](../security-and-policy.md#prompt-injection)). This holds for each call, also for a failed one, so a page that stays open taints the next goal again when it is used there. In that case the session is tainted before the call does anything, so a click on such a page can't open a new site without asking.

A click, form, script or redirect that leads the page to a new site is stopped until that site is approved. Nothing is sent to the site before, not even a connection to be faster later. When a page leaves while the model does not use it, it waits, and the next call asks. A site that is open in a tab needs no new approval. What a page loads by itself, such as scripts, pictures and frames, is not held back, because most apps would break.

A service worker could answer for its site without a request that muxon sees. So it only runs while a page of its site is open, and is removed when the last one leaves.

**This computer or not.** A page counts as local only when every response came over a connection to this computer, in all frames and workers. A connection to this computer can also be a proxy, so the name of the site has to belong to this computer as well. A page from the network address of this computer counts as outside.

**Link-local addresses** are refused in what the page opens, and the browser can't reach them by number in what a page loads. For a name, muxon looks it up before the page goes there and checks the address that the browser really used when the answer arrives. Then it leaves the page. What is left: a request that a page sends to a name that leads to such an address is noticed only by its answer.

What muxon can't see: connections between browsers (WebRTC), and data that a page from outside stored for a local site in an earlier page of the same browser.

**What is typed.** Neither interface shows the text that the model types, only the field and the name of a secret, because it can be a password. The kind of the field is not known before the call, so this holds for every field. The outline shows the value of a password field as dots. The arguments of the call are stored in the database of the user like those of every tool, because the conversation needs them.

Using the browser is not verification. It never sets the verified flag ([verifier.md](../verifier.md)).

**Repeating a call.** `read`, `find`, `wait` and `screenshot` are never answered from the result cache, because the page can change without a call. When they succeed they don't count for [loop detection](../session-director.md#loop-detection). The other actions don't count either when the page looks different afterwards than the last time the model saw it: clicking *+* three times is no loop. A click that changes nothing counts, and so does every call that fails.

## Screenshots

**Secrets.** No picture is taken of a page that shows the value of one of the [user's secrets](../secret-store.md#use-on-a-website).

`screenshot` shows what the outline does not: overlaps, sizes, colors, what is cut off. It takes a picture of what is visible in the browser. With a ref, the page scrolls there first. The result has the path of the PNG, its size and the title and address of the page, but no outline.

**Size.** A picture has at most 1500 pixels on each side and 3 MiB, also on a screen with a high resolution or with a page full of photos. A larger one is scaled down, and the result says so. A long page is never put in one picture: the result says which part is shown and that a ref shows another one.

**Who sees it.** The model gets the picture only when it is known to see pictures ([Vision](../model-router.md#vision)). Otherwise the result says that it can't, and that `read` returns the page as text. The picture is saved in both cases, for the user.

**In context.** The history keeps the path, not the picture. It is read from the file for each request ([Pictures](../context-engine.md#pictures)). If the file is gone or was changed, for example in a session that is resumed, the model is told so and the goal goes on.

**On disk.** `.muxon/sessions/<id>/screenshots/`, which only the user can read, like other private files of muxon, and which git ignores in every project. It goes with the session: `muxon gc` removes it, and so does deleting the session. A picture can show private things that are on the page. It is sent to the provider of the model like all other content.

**For the user.** Both interfaces say that a picture was taken, how large it is, and whether the model could see it. They open it in the [program](./preview.md#opening-a-browser) that the user has for pictures: the CLI with `/picture`, the desktop app with a button at the call.

A screenshot taints like every other call. What text in a picture can do: [prompt injection](../security-and-policy.md#prompt-injection).

## Comparison

| Harness | What it does | Closer to |
|---------|--------------|-----------|
| **muxon** | A built-in tool on the installed browser, in the CLI and the desktop app. An outline with refs, capped. An approval per site, and taint. |  |
| **OpenCode** | Page snapshots, clicks, screenshots and inspection, attached by its desktop app. No approval per action. | closest |
| **Aider** | No browser. |  |
| **Ante** | Not part of the default daemon profile. |  |
| **Pi** | A skill or MCP server can add one. |  |
| **Goose** | The Playwright MCP server, added as an extension. Needs Node. |  |
