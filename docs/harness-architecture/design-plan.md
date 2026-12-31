# Design and mock-ups implementation plan

**Status:** Planned. Part 12 of the harness work.

**Goal:** "Mock up a new settings page" gives the user a page they can look at, in the style of their app, before any real code changes. It works in the CLI and in the desktop app.

**How:** The project gets a `DESIGN.md` that says how it looks. The model reads it, writes plain HTML into a folder of muxon's own, and muxon shows that page live. The mock-up is a look-alike: it does not run the project's real components.

The idea comes from [Open Design](https://github.com/nexu-io/open-design) (Apache 2.0), read at commit `aab2390`. muxon builds its own version and copies no code from it.

---

## Decisions

| | Decision | Why |
|---|---|---|
| G1 | A mock-up is plain HTML and CSS that the model writes with `write` and `patch`. No component tree in JSON, no renderer. | Every model can write HTML, for any project and framework. Open Design does the same. |
| G2 | The model learns about the design from `DESIGN.md`, a file the user owns and can edit. | It is a convention other tools read too. |
| G3 | The model writes `DESIGN.md` by reading the project. There is no scanner. | Open Design's scanner mainly knows CSS variables, Tailwind and `package.json`. A project without them must work as well ([rule](../../.agents/rules/general-solutions.mdc)). |
| G4 | Only a note that `DESIGN.md` exists goes into the prompt. The model reads the file when it needs it. | Open Design puts about 68 KB of rules in front of a prototype. That does not fit a small model. |
| G5 | The guidance for both tasks is a **skill**, loaded only when needed. | The [skills](./tools/skills.md) tool is specified and general, and only names cost tokens. |
| G6 | Mock-ups live in `.muxon/mockups/<name>/index.html`. | They must not end up in a commit, the repo map or the test run. Since 12.7 muxon also keeps them [for the whole project](./documents.md#mock-ups). |
| G7 | muxon shows a page over a small server on this computer, for any file of the workspace. | The Docs tab and every browser can open it, so both interfaces work the same way. |
| G8 | The page has no connection to muxon and none to the internet. | It is written by a model, and may hold text from anywhere. |
| G9 | When there is no `DESIGN.md`, muxon offers to write one at the first mock-up. The user may decline. | Mock-ups without it are less consistent, but must work. |

---

## Steps

Each step is one pull request, based on the one before it, in this order. PR title: `[12.N] short description`. The rules, the allowed dependencies and the step template of the [implementation plan](./implementation-plan.md) apply. Only 12.6 adds a dependency.

```text
main ← plan ← 12.1 ← 12.2 ← 12.3 ← 12.4 ← 12.5 ← 12.6 ← 12.7
```

12.1 and 12.2 can be built at the same time, because they share no files. 12.2 is then rebased onto 12.1.

The names in **Contract** are what later steps build on. If one has to change, say so in the PR, and change this file in the same PR.

### Step 12.1 — Skills

**Depends on:** nothing

**Read:** [skills](./tools/skills.md), [context engine](./context-engine.md) (sections 3 and 7, prefix budgets), [workspace trust](./security-and-policy.md#workspace-trust), ADR-009

**Files:** `internal/skills/`, `internal/assets/skills/`, `internal/assets/embed.go`, `internal/tools/impl/skill.go`, `internal/tools/registry.go`, `internal/tools/phases.go`, `internal/contextengine/build.go`, `internal/director/`, `internal/app/session.go`, `internal/app/describe.go`, `docs/harness-architecture/tools/skills.md`

**Build:** The skills tool as it is specified, plus skills that ship with muxon.

- A skill is a folder `<name>/SKILL.md` with `name` and `description` in its front matter, as other agents use it. Unknown fields are ignored. A broken file is left out of the catalog, and the user learns why.
- Three sources: built in, `~/.muxon/skills/`, and `.muxon/skills/` in a trusted workspace. A later one with the same name wins.
- The catalog replaces `Skills: (none)` in the prompt: name and one line each, inside its share of the budget. If not all fit, the prompt says so.
- The tool loads one body, at most two at a time, in every protocol. A loaded body survives compaction until the goal ends.
- An interface can start a goal with a skill already loaded, so that a button does not depend on the model finding it.
- The tool is offered only when there is a skill, and never in evals, so that results stay comparable.

**Contract:**

```go
package skills

// Source is the path of the file, or BuiltIn.
type Skill struct{ Name, Description, Body, Source string }

// Load returns the skills that a session may use, and what is wrong with those left out.
func Load(workspaceRoot string, trusted bool) (all []Skill, problems []error)

package director

// Config.Skills are the names of skills that are loaded when the goal starts.
// Config.DisableSkills runs the goal as if there were no skills. Evals set it.
// Outcome.Skills are the names of the skills that were loaded at the end.

package app

// SendWith is Send for a goal that starts with skills loaded.
func (s *Session) SendWith(text string, skills ...string) error
```

A file `internal/assets/skills/<name>/SKILL.md` is a built-in skill without any other change. This step ships none for users, and tests with one of its own.

**Tests:** Each source, the same name in two of them, an untrusted workspace, broken front matter, a body that is too large, a third skill, an unknown name with a hint of the real ones, `native` and `two_step`, compaction in a long goal, `SendWith` with a name that does not exist, evals.

**Done when:** A scripted model loads a user's skill by name in both protocols, and the prompt of a session without skills has not grown.

### Step 12.2 — Preview server

**Depends on:** nothing. Based on 12.1 for the stack only.

**Files:** `internal/preview/`

**Build:** A package that shows an HTML file of a workspace to a browser on this computer. No tool, session or interface code.

- It listens on a loopback address and a free port, from the first page on, and stops with `Close`.
- An address has a random part that can't be guessed. A request with another `Host`, method or path gets nothing. This stops other web pages and other programs from reading files through it.
- It serves only the folder of the opened file and what is below. Paths can't lead out, also not by a link. Files on the secret deny list are refused.
- Response headers keep the page to itself: nothing is loaded from or sent to another site, and the page can't read cookies or storage of another app on this computer. It can run its own scripts.
- The address leads to a page of muxon's own that holds the file in a sandboxed frame. Headers alone can't stop a page from going to another site with what it knows, but the frame can. A page that sets out to can still reach another site in three ways, because browsers have no policy against them: WebRTC in a frame that it writes itself, `rel=prerender` in Chromium, and the name of a site, which a browser may look up or connect to before it blocks the page.
- The page loads again when a file changes that it asked for, also one that was missing then. Other files in the folder don't matter to it, and a folder can be a whole project. This works without a new dependency on all three systems, also for tools that replace a file instead of writing to it. Nothing is watched while no page is open.
- What was blocked is said on the page, so that a missing font or script is no mystery. What muxon adds to a page is never written to the file.

**Contract:**

```go
package preview

// New returns a server for the files of a workspace. It does not listen yet.
func New(root string, policy *security.Policy) *Server

// Open returns the address that shows an HTML file, or the index.html of a folder. path is
// relative to the workspace. The same path keeps its address until Close.
func (s *Server) Open(path string) (url string, err error)

func (s *Server) Close() error
```

**Tests:** Two pages in unlike folders, a page with its own style, script, image and font files, a file with spaces and non-ASCII letters, a missing file, a file that is not HTML, `..`, a link out of the folder, a secret file, a wrong `Host`, a wrong token, `POST`, a change by writing and by replacing, a page that is deleted and comes back, two pages open at once, `Close` with a page open, no goroutine left behind.

**Done when:** A test opens a page, changes its CSS file, and is told to load it again.

### Step 12.3 — DESIGN.md

**Depends on:** 12.1

**Read:** [context engine](./context-engine.md), [CLI](./cli.md), [desktop plan](./desktop-plan.md)

**Files:** `internal/assets/skills/design-file/SKILL.md`, `internal/config/config.go`, `internal/contextengine/`, `internal/director/`, `internal/app/design.go`, `internal/ui/tui/`, `desktop/internal/ui/`, docs

**Build:**

- *The file.* `DESIGN.md` in the root of the workspace, or the path in `[design] file` of `muxon.toml`. When it exists, the prompt has one line that names it and tells the model to read it before it changes or mocks up something that the user sees. The line does not change while a goal runs. If the path in the settings can't be used, the user is told why (`design.skipped`), and `DESIGN.md` counts.
- *The skill `design-file`.* How to write or update that file: find out how the project defines its look, whatever it is built with, and read those places. Then write down what is really there: colors with their exact values and roles, type, spacing, shapes, the common components and their states, the tone of the text, and what to avoid. Every value comes from the project, with the file it was found in. What was not found is named as open and never invented. A project without an interface yet gets questions instead of guesses. An existing file is updated, and what the user wrote stays. At most two pages.
- *The command.* `/design` in the CLI and a button by the prompt box of the desktop app start that goal. It reads "Write DESIGN.md", or "Update DESIGN.md" if there is one. Both call the same function.

**Contract:**

```go
package app

// DesignFile returns the path of the project's design file, relative to the workspace, and
// whether it exists.
func (s *Session) DesignFile() (path string, exists bool)

// DesignGoal is the goal that WriteDesign sends now, such as "Write DESIGN.md". It is short
// enough to name a button.
func (s *Session) DesignGoal() string

// WriteDesign starts the goal that writes or updates the design file. It fails like Send,
// and also if the settings name a file that can't be used.
func (s *Session) WriteDesign() error
```

**Tests:** No file, a file, another path in the config, a config path that leads out of the workspace, an untrusted workspace, a file that is created during a goal, the command while a goal runs and without a provider, both labels of the button. By hand, if a model is available: two unlike projects, one of them not a web app.

**Done when:** The same goal starts from both interfaces, and the next goal knows about the file.

### Step 12.4 — Mock-ups

**Depends on:** 12.2, 12.3

**Read:** [tool runtime](./tool-runtime.md), [tools](./tools/README.md), [verifier](./verifier.md), [ask_user](./tools/ask_user.md)

**Files:** `internal/tools/impl/preview.go`, `internal/tools/registry.go`, `internal/tools/phases.go`, `internal/assets/skills/mockup/SKILL.md`, `internal/mockup/`, `internal/preview/`, `internal/security/ignore.go`, `internal/checkpoint/shadow.go`, `internal/contextengine/`, `internal/director/`, `internal/workspace/`, `internal/app/`, `internal/ui/tui/`, `docs/harness-architecture/tools/preview.md`, docs

**Build:**

- *The tool `preview`.* One argument, `path`. It shows an HTML file of the workspace to the user, through the server of 12.2, and returns the address and what the page can't do: nothing from the internet, no storage. It needs no approval, because it only shows the user a file of their own. Without a user, as in `muxon run`, it names the path instead. Not offered in evals.
- *The session* owns the server and closes it. Two sessions don't share one.
- *The skill `mockup`.* Read the design file and the code of the screen in question. Write `.muxon/mockups/<name>/index.html` with its CSS in the same folder, in pieces that fit one `write`. Use the real texts and states of the app, and label made-up data as made up. Everything is local. Change nothing outside that folder. Call `preview`, say in two sentences what is shown, and ask what to change. A change edits the same files, and a variant gets its own folder. Then about ten short rules for a good page: contrast, one type scale, spacing in steps, visible focus, a narrow window, and no invented numbers.
- *The offer.* When the prompt names no design file and there are no mock-ups yet, the skill asks once, with `ask_user`, whether to write `DESIGN.md` first. If the user says yes, `design-file` is the second skill of the goal. If not, the model reads the styles of the project itself.
- *No check for mock-ups.* A goal that changed only files in `.muxon/mockups/` ends without the project's check, because it changed nothing that a check covers. One more changed file, and the check runs as always. A link in the folder that leads out of it does not change that.
- *The folder.* The model can list, search, read and change its mock-ups in every goal, and undo covers them, also after a `shell` command. No other part of `.muxon/` is opened for that.
- *The next goal.* Loaded skills end with the goal. So the prompt names the mock-up that the user is looking at, until a later goal changes the project itself. "Make the buttons bigger" then changes the mock-up.
- *The CLI* prints the address. `/preview` opens the last page of the session in the user's browser, and says so when there is none or no browser can be started.

**Contract:**

```go
package tools

// Env.ShowPreview shows an HTML file of the workspace to the user, and returns its address.
// Nil when no user is present.
ShowPreview func(ctx context.Context, path string) (url string, err error)

package app

// PreviewOpened is an Event. The page at URL loads again by itself when its files change.
type PreviewOpened struct{ Path, URL string }

// LastPreview returns the page that was shown last. It opens it again if the session was
// resumed. It returns false when there is none.
func (s *Session) LastPreview() (PreviewOpened, bool)

package preview

// Find returns the name of the file that Open shows for path, relative to the workspace and
// with slashes. It fails if Open would refuse the file, and it does not listen.
func (s *Server) Find(path string) (string, error)
```

**Tests:** Scripted models, `native` and `two_step`: a mock-up from the goal to the event, a change to it, a second one. With and without a design file, each answer to the offer, no second offer. A path that is missing, leads out, or is no HTML. Headless. A goal with only mock-ups, and one with a mock-up and a code change. A mock-up can be undone. A resumed session. `/preview` with and without a page.

**Done when:** "Mock up …" in the CLI leads to an address that shows the page, and a follow-up changes the page while it is open. The desktop app gets a row in [Differences from the CLI](./desktop-plan.md#differences-from-the-cli) until 12.5.

### Step 12.5 — Preview in the desktop app

**Depends on:** 12.4

**Read:** [desktop plan](./desktop-plan.md), step 3.14 (Browser)

**Files:** `desktop/internal/ui/browser.go`, `desktop/internal/ui/webview.go`, `desktop/internal/ui/panel.go`, `desktop/internal/ui/chat.go`, `desktop/internal/ui/rows.go`, `desktop/internal/state/`, `internal/app/preview.go`, `internal/app/history.go`, `internal/preview/frame.html`, `internal/preview/page.js`, docs

**Build:**

- When the open session shows a page, the panel opens on the Browser tab with it. A session in the background does not take the screen: its page is there when the user goes to it. It does not take the keyboard from the prompt.
- The chat has a line for each page, which opens it again.
- The page is an address like any other in the tab: Back, Next, Load again and "Open in your browser" work. In a narrow window the chat stays, and the line in the chat leads to the page.
- What the user had open in the tab stays there, before and after the page. A terminal that the user is typing in is not replaced. The page then waits in the Browser tab.
- An address ends with its session. The tab forgets it then, and gets a new one when the session is opened again.
- The rules of the tab stay as they are: untrusted page, no connection to muxon, and it ends when it is not on the screen.
- A page that changed loads in a new frame. Browsers let a page put the cursor in a field once the user has clicked in its frame, so in the same frame each change could take the keyboard from the prompt.
- The row from 12.4 in Differences from the CLI goes away.

**Contract:**

```go
package app

// OpenPreview returns a page with an address that works now, because the user wants to see
// it again. It counts as the page that was shown last. It sends no event.
func (s *Session) OpenPreview(path string) (PreviewOpened, error)

// The history of a resumed session has a PreviewOpened for each page that is still there.
// Its URL is empty.
```

**Tests:** A page while the panel is closed, on another tab, and in a narrow window. A page of a session in the background. The same page twice. Typing while a page appears. Another project. A resumed session. A system without a web view.

**Done when:** **The goal of this plan**, tried by hand in both interfaces on two unlike projects, one of them not a web app.

### Step 12.6 — Docs tab

**Depends on:** 12.5

**Read:** [preview](./tools/preview.md), [desktop plan](./desktop-plan.md), step 3.14 (Browser)

**Files:** `internal/preview/`, `internal/app/preview.go`, `internal/tools/impl/preview.go`, `internal/assets/skills/design-file/SKILL.md`, `desktop/internal/ui/docs.go`, `desktop/internal/ui/browser.go`, `desktop/internal/ui/panel.go`, `desktop/internal/state/`, docs

**Build:** What the model shows gets a tab of its own, Docs. It replaces the part of 12.5 that put pages in the Browser tab.

- *Pages.* Mock-ups and other HTML pages open in Docs, by their path and without an address field. "Previous page" and "Next page" go through what the session showed. The page that the user goes to counts as the one that was shown last. The rest of 12.5 stays: when the panel opens, what keeps the keyboard, and what happens in a narrow window. The Browser tab has only what the user opened.
- *Markdown.* The tool `preview` also takes a Markdown file. The app draws it like the chat, without a web view, and follows changes to the file. For a browser, as in the CLI, the server turns it into a page under the same rules as HTML. New dependency: `yuin/goldmark`, which Wails already uses.
- *The design file.* The skill `design-file` calls `preview` at the end, so both interfaces show the file.
- *The mock-up in work.* A Markdown file that is shown does not end the work on a mock-up. "Make the buttons bigger" still changes the mock-up after a look at `DESIGN.md`. If no page was shown yet, a file in the folder of the mock-ups counts as the one in work.
- *The row of tabs.* The names of all tabs do not fit in a narrow panel. The tabs are icons at the top of the window, with the name as a tooltip ([step 3.12](./desktop-plan.md#step-312--panel-and-git-changes)).

**Contract:**

```go
package app

// PreviewOpened.Kind says how an interface can show the file. It may draw Markdown itself.
type PreviewOpened struct {
	Path, URL, File string
	Kind            DocumentKind
}
```

**Tests:** Those of 12.5 in the new tab. A Markdown file that changes, goes away and comes back, is empty, too large or not text. Its links to another page, to another file, to the web and out of the project. A mock-up and a document in one session. The page of the user in the Browser tab, before and after a page of the model.

**Done when:** `/design` ends with the design file on the screen, and a mock-up opens beside it without a trace in the Browser tab.

### Step 12.7 — Documents

**Depends on:** 12.6

**Read:** [documents](./documents.md), [desktop plan](./desktop-plan.md), step 3.18

**Build:** What the model shows belongs to the project and not to one session.

- *The list.* Every file that `preview` shows is saved as a document of the project. Both interfaces list them for a project and for all projects, with search and folders.
- *Any type.* `preview` takes any file. This replaces the limit to HTML and Markdown of 12.2 and 12.6.
- *Mock-ups.* muxon keeps the mock-ups of a project in its own folder and brings them to each session. This changes G6: `.muxon/mockups/` in the workspace is now a copy to work on.
- *One server.* All sessions share the server of 12.2.
- *Export.* The tool `export` and both interfaces make PDF and Word files.

**Tests:** Two sessions with one project, a worktree that is deleted, one mock-up that two sessions changed, `git clean`, and files that no list of types knows.

**Done when:** A mock-up that was made in a worktree opens in another session, and in the list of all projects, inside the app.

---

## Not in this plan

- **Click an element and comment on it.** The best part of Open Design, but the page would need a way back to muxon, which the Docs tab rules out on purpose. It needs a decision of its own.
- **A second model that judges the mock-up.** The model reviews [its own page](./tools/preview.md#the-look), with pictures and measured layout problems from muxon. A stronger model that sees only the request and the pictures may find more, but costs more.
- A catalog of brands, slides, video, and a panel of reviewers.
