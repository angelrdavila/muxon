# preview

Show the user an HTML or Markdown file of the workspace, such as a mock-up or a design file that the model wrote.

| | |
|--|--|
| **Args** | path of the file, or of a folder with an `index.html` |
| **Limit** | HTML and Markdown files inside the workspace. Nothing on the secret deny list. |
| **Permission** | read-only. It needs no approval, because it only shows the user a file of their own. |

The result has the address of the page and says what the page can't do. The page loads again by itself when one of its files changes, so the model can go on editing while the user looks.

- **With a user.** The session gets a `PreviewOpened` event with the path and the address. The CLI prints the address, and `/preview` opens the last page in the user's browser. The desktop app shows the page beside the chat, in the Docs tab, and a line in the chat opens it again.
- **Without a user**, as in `muxon run`, nothing is served. The tool checks the file in the same way and tells the model to name its path at the end.
- **In evals** the tool is not offered, because each tool changes the prompt.

## The page

The server is `internal/preview`. It listens only on this computer, from the first page on.

- The address has a part that can't be guessed. Whoever knows the address can see the page, so it is never written to the trace or a log, also not when a provider quotes the conversation in an error. It is in the conversation, because the model reads it. The model can also read the page with [fetch](./fetch.md) or use it in the [browser](./browser.md), after the user approved its site. The approval that is remembered has only the site, without the secret part.
- A change loads the page in a new frame and goes back to where the user was in it. The new frame matters in the desktop app: a page can't take the keyboard from the prompt until the user clicks in it. A page that jumps by itself to a field of its own (`#name`) still can.
- Each session has a server of its own, and closes it when it ends. A resumed session gets new addresses.
- The page gets nothing from the internet and has no storage. It can use files from its own folder and below, and run its own scripts. It is shown in a frame of muxon's own that holds it there. The [plan](../design-plan.md#step-122--preview-server) lists what the frame can't stop.
- A Markdown file becomes a page with the same rules, also for the HTML in it. A link from a page to a Markdown file shows it in the same way. The desktop app draws Markdown itself, without a web view, and uses the address only for "Open in your browser". A picture has to be in the folder of the file or below.
- Over SSH the address belongs to the other computer. Forward its port to see the page.

## Opening a browser

`/preview` in the CLI tries these in turn, and says so when none works. The address is then on the screen.

1. The commands in `BROWSER`, on every system. `%s` stands for the address. Several are separated like the folders in `PATH`.
2. `open` on macOS, and the handler of the system on Windows.
3. Elsewhere `xdg-open`, `gio` and `x-www-browser` if there is a display, then `wslview`.

`/picture` and the button of a [picture](./browser.md#screenshots) in the desktop app use 2 and 3 for the file.

## Mock-ups

A mock-up is a page that looks like a screen of the user's app, made before any real code changes. It is a look-alike and does not run the app's components. The built-in [skill](./skills.md) `mockup` says how to make one.

- **Where.** `.muxon/mockups/<name>/index.html`, with the other files of the page beside it. It is the one folder in `.muxon` that the model works in: `list` and `search` find it when they are asked for it, also if the project ignores `.muxon/`, and undo covers it. muxon puts a `.gitignore` there that keeps mock-ups out of commits.
- **No check.** A goal that changed only mock-ups ends without the project's [check](../verifier.md#mock-ups).
- **The look.** The model reads the [design file](../context-engine.md#design-file). If there is none and there are no mock-ups yet, the skill offers once to write it first. After a "no" the model reads the styles of the project itself.
- **The next goal.** The instructions of a skill end with their goal. So while the user works on a mock-up, the prompt [names it](../context-engine.md#mock-up-in-work), and "make the buttons bigger" changes the mock-up and not the app.

## Comparison

| Harness | What it does | Closer to |
|---------|--------------|-----------|
| **muxon** | Shows any HTML or Markdown file of the workspace on a local address that follows changes. No internet, no approval. |  |
| **OpenCode** | No tool for it. The model can start a server with its shell. |  |
| **Aider** | No tool for it. `--browser` is an interface for aider itself. |  |
| **Ante** | Not a core tool. |  |
| **Pi** | An extension can add one. | closest |
| **Goose** | An extension can draw charts and pages in its app. |  |
