# preview

Show the user a file of the workspace, such as a mock-up, a report or a design file that the model wrote. The project keeps it in its list of [documents](../documents.md).

| | |
|--|--|
| **Args** | path of the file, or of a folder with an `index.html` |
| **Limit** | Files of any type inside the workspace. Nothing on the secret deny list. |
| **Permission** | read-only. It needs no approval, because it only shows the user a file of their own. Afterwards the model may open the page itself without an approval too. |

The result has the address of the page and says what the page can't do. For an HTML file it also says [what the page looks like](#the-look). The page loads again by itself when one of its files changes, so the model can go on editing while the user looks.

- **With a user.** The session gets a `PreviewOpened` event with the path and the address. The CLI prints the address, and `/preview` opens the last page in the user's browser. The desktop app shows the page beside the chat, in the Docs tab, and a line in the chat opens it again. [What each type looks like](../documents.md#opening-one).
- **Without a user**, as in `muxon run`, nothing is served. The tool checks the file in the same way, puts it on the list of documents, and tells the model to name its path at the end.
- **In evals** the tool is not offered, because each tool changes the prompt.

## The page

The server is `internal/preview`. It listens only on this computer, and only while a page is open. The whole program has one server, however many sessions and pages are open, and it ends with muxon.

- The address has a part that can't be guessed. Whoever knows the address can see the page, so it is never written to the trace or a log, also not when a provider quotes the conversation in an error. It is in the conversation, because the model reads it. The model can also read the page with [fetch](./fetch.md) or use it in the [browser](./browser.md). It needs no [approval](../security-and-policy.md#site-approval) for that, because the site is muxon's own. What is remembered has only the site, without the secret part.
- A change loads the page in a new frame and goes back to where the user was in it. The new frame matters in the desktop app: a page can't take the keyboard from the prompt until the user clicks in it. A page that jumps by itself to a field of its own (`#name`) still can.
- Each page has an address of its own, which ends with its session. A resumed session gets new addresses.
- The page gets nothing from the internet and has no storage. It can use files from its own folder and below, and run its own scripts. It is shown in a frame of muxon's own that holds it there. The [plan](../design-plan.md#step-122--preview-server) lists what the frame can't stop.
- A Markdown file becomes a page with the same rules, also for the HTML in it. A link from a page to a Markdown file shows it in the same way. The desktop app draws Markdown and PDF files itself, without a web view, and uses the address only for "Open in your browser". A picture has to be in the folder of the file or below.
- Over SSH the address belongs to the other computer. Forward its port to see the page.

## The look

A model that wrote a page tends to believe that it looks right. So muxon looks at each HTML page that `preview` shows, and the result has:

- **Pictures**, in a window 1280 pixels wide and in one 360 pixels wide, from the start of the page down to 1500 pixels at most. The result says when that is not all. Without vision the model gets a note in their place, as with a [screenshot](./browser.md#screenshots).
- **Layout problems** in each of the two windows, with the element, the pixels and how many more places have the same problem:
  - the page scrolls sideways,
  - content sticks out of its box, such as columns that are wider than their grid,
  - text is cut off without dots that say so, also at the edge of a drawing (SVG),
  - text is smaller than 10 pixels on the screen, for example because a chart shrinks with the window,
  - text has less contrast to what is behind it than WCAG AA asks for: 4.5 to 1, or 3 to 1 for large text,
  - something covers a part of a text, or two texts are drawn on each other.
- **Errors** of the page, and files that it could not load.

The checks measure boxes and know no framework. They leave out what a page does on purpose: areas that scroll, text that ends in dots, text for screen readers only, badges that are placed on a corner, negative margins, open menus, disabled controls, marks without a letter or a number. What can't be told is not reported: text in a picture or a canvas, on a gradient or a picture, with a shadow, or while it moves. Contrast and covered text are checked as far down as the picture shows. When there are more problems than fit, each kind gets a line first. The checks can be wrong, and they can't judge taste or facts, so the result says that no finding is not the same as a good page. No other file is looked at.

muxon uses the installed [browser](./browser.md#which-browser) for it, but a new one with an empty profile, invisible and offline, which ends with the call. The page that the model has open in `browser` stays as it is. If there is no browser, or it takes longer than 45 seconds, the result says that nobody looked and why, and the page is shown all the same. It works without a user too.

## Opening a browser

`/preview` in the CLI tries these in turn, and says so when none works. The address is then on the screen.

1. The commands in `BROWSER`, on every system. `%s` stands for the address. Several are separated like the folders in `PATH`.
2. `open` on macOS, and the handler of the system on Windows.
3. Elsewhere `xdg-open`, `gio` and `x-www-browser` if there is a display, then `wslview`.

`/picture` and the button of a [picture](./browser.md#screenshots) in the desktop app use 2 and 3 for the file. So do [documents](../documents.md#opening-one) that open in their own program, except that muxon refuses files that would run.

## Mock-ups

A mock-up is a page that looks like a screen of the user's app, made before any real code changes. It is a look-alike and does not run the app's components. The built-in [skill](./skills.md) `mockup` says how to make one.

- **Where.** Each session works on `.muxon/mockups/<name>/index.html` in its workspace, with the other files of the page beside it. It is the one folder in `.muxon` that the model works in: `list` and `search` find it when they are asked for it, also if the project ignores `.muxon/`, and undo covers it. muxon puts a `.gitignore` there that keeps mock-ups out of commits.
- **For the whole project.** muxon keeps the mock-ups of a project [outside the repository](../documents.md#mock-ups) and brings them to each session, so one that was made in a worktree is not lost.
- **No check.** A goal that changed only mock-ups ends without the project's [check](../verifier.md#mock-ups).
- **The review.** After each [look](#the-look) at a mock-up that the goal changed, the result asks the model to judge the page like someone who did not make it: what is broken, untrue, missing or weak. It names the three worst faults, fixes them and looks again, up to three times.
- **No early end.** muxon sends the model back when it wants to end the goal and did not look after its last change, looked once and changed nothing, or left layout problems. What a page loads is part of it, also when its files lie in `.muxon/mockups` without a folder of their own. So a look at the page counts for its styles and scripts, and a document beside it needs no look. It does so once for each state of a mock-up, so a model that disagrees can still end. It never does after the third look, when muxon could not look, or when fewer than three rounds are left.
- **The style.** The model reads the [design file](../context-engine.md#design-file). If there is none and there are no mock-ups yet, the skill offers once to write it first. After a "no" the model reads the styles of the project itself. The design file counts more than an earlier mock-up, so a new version does not take over the mistakes of the old one.
- **The controls.** The skill has the model list what the user can do on the real screen now, keep that, and try each control of the mock-up in the [browser](./browser.md), because `preview` does not click. A view that opens on a click is in none of its pictures, so the model takes a screenshot of it there.
- **The next goal.** The instructions of a skill end with their goal. So while the user works on a mock-up, the prompt [names it](../context-engine.md#mock-up-in-work), and "make the buttons bigger" changes the mock-up and not the app. A document in the folder of the mock-ups counts too, as long as no page was shown. After a goal that did not get to its end, the next one [starts with its skills](./skills.md).

## Comparison

| Harness | What it does | Closer to |
|---------|--------------|-----------|
| **muxon** | Shows any file of the workspace, most of them on a local address that follows changes. Tells the model what an HTML page looks like and what is wrong with its layout. No internet, no approval. |  |
| **OpenCode** | No tool for it. The model can start a server with its shell. |  |
| **Aider** | No tool for it. `--browser` is an interface for aider itself. |  |
| **Ante** | Not a core tool. |  |
| **Pi** | An extension can add one. | closest |
| **Goose** | An extension can draw charts and pages in its app. |  |
