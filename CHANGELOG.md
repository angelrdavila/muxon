# muxon

## 0.3.0

### Minor Changes

- [#38](https://github.com/angelrdavila/muxon/pull/38) [`24c2023`](https://github.com/angelrdavila/muxon/commit/24c2023e9be5fc1d00a9b7799133350359937306) Thanks [@angelrdavila](https://github.com/angelrdavila)! - muxon works in more kinds of projects, instead of mostly Go, Node and Python:
  
  - **Projects muxon doesn't recognize:** `muxon run` now does the work instead of refusing to start. If it changed files and knows no command to check them, it ends as `unverified` with exit code 3. In a chat, the model looks up the project's own check command and you approve it.
  - **Fewer wrong guesses:** muxon no longer runs `pytest` or `make test` in projects that don't have them, and it uses the package manager that `package.json` names. Quotes in `--verify-cmd` work.
  - **Repo map:** it lists functions and types in any language. Before, it was empty for anything but Go.
  - **Failed checks:** the model also sees the first errors of a long output, whatever tool wrote them.
  - **Test files:** edits to tests are noticed in any language, such as `FooTest.java` or `user_spec.rb`. Correct it with `[verify] test_files` in `muxon.toml`.
  - **Folders:** `build`, `dist` and `target` are searchable unless your `.gitignore` lists them. `.gitignore` files in subfolders count too, and `!vendor/` in `.muxonignore` shows a hidden folder.
  - **Providers:** `/providers` lists every provider, including OpenAI, Anthropic and your own from `catalog.json`. A provider there can set `responses_models` or `"api": "openai_responses"` for models that need OpenAI's Responses API.

- [#42](https://github.com/angelrdavila/muxon/pull/42) [`7084b4e`](https://github.com/angelrdavila/muxon/commit/7084b4ed9cab933d3d1cbf2b7845942e694d5f8b) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Auto mode: muxon can run commands without asking about each one.
  
  - Press Shift+Tab, type `/auto`, or pick "Run all commands without asking" when muxon asks about a command. It also works while a task runs, and the footer shows `auto`.
  - muxon still asks after a web search or a command that fetched a web page. Commands run as you, without a sandbox.
  - It lasts for the session. To start every session in auto mode, set `permission = "full"` under `[security]` in `~/.muxon/config.toml`. `max_permission` below `full` turns it off.

- [#53](https://github.com/angelrdavila/muxon/pull/53) [`2ac6156`](https://github.com/angelrdavila/muxon/commit/2ac6156d2300a5bc9b820a285aaaf743ac51ac6b) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Replies appear while the model writes them, for providers with an OpenAI-style chat API. A long reply no longer stops after two minutes as long as text keeps coming.

- [#46](https://github.com/angelrdavila/muxon/pull/46) [`e8d0e88`](https://github.com/angelrdavila/muxon/commit/e8d0e881d914cb8b4b3d1403eeeb174fe3fa7ba8) Thanks [@angelrdavila](https://github.com/angelrdavila)! - muxon can finish in a project whose tests were already failing. Before, it kept working until it ran out of rounds and reported a failure, even if its change was right.
  
  If the check fails only as it did before the change, and the goal wasn't to fix it, muxon now ends as `preexisting_failures` with exit code 3. It never calls such a change verified. New failures still have to be fixed.

- [#39](https://github.com/angelrdavila/muxon/pull/39) [`50c51d8`](https://github.com/angelrdavila/muxon/commit/50c51d8aef02d32bb40d2919fefceaf4f02d784f) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Undo, resume, escalation and error recovery now work:
  
  - **`/undo`** reverts the latest file changes, whichever tool made them: edits, new files, deletes, moves and commands. Repeat it to go further back. It changes nothing if you edited those files yourself in the meantime. The undone versions are kept in `.muxon`, in case you want one back. Files your `.gitignore` excludes can't be restored after a command changed them, and muxon names them.
  - **`muxon resume`** continues the conversation. Before, it started an empty one. `/continue` also works after a crash.
  - **Stronger model:** when the model is stuck, muxon switches once per goal to a stronger one from the same provider. For DeepInfra that is Qwen4-Max, for OpenCode Go Kimi, and for Anthropic Opus, and they cost more. Choose another with `"escalated"` in `catalog.json`, or turn it off with `max_escalations = 0` under `[session]` in `~/.muxon/config.toml`. `/escalate` says so when there is no stronger model.
  - **Checks that hang** are stopped after 10 minutes. Set `[verify] timeout = "20m"` in `muxon.toml` for a slower one.
  - **Provider errors:** a wrong key fails at once instead of being retried, and muxon waits as long as a busy provider asks. A conversation that is too long for the model is shortened and sent again. Replies that hit the output limit are retried with a higher one.

- [#40](https://github.com/angelrdavila/muxon/pull/40) [`478b045`](https://github.com/angelrdavila/muxon/commit/478b04530601d3ee9c5b8770d9bffc76ff356a23) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Type `/session` (or `/id`) in a chat to copy its session id, so you can give it to another agent for troubleshooting. It also shows where the trace is saved. muxon prints both again when you exit a chat that ran a goal.

- [#33](https://github.com/angelrdavila/muxon/pull/33) [`5df0e4a`](https://github.com/angelrdavila/muxon/commit/5df0e4aa5b3d45deb9dba50511cf7cf4d25ff8e6) Thanks [@angelrdavila](https://github.com/angelrdavila)! - muxon can now run commands, such as `npm install` or a build, so it can install what a new app needs and read the errors itself.
  
  - In the interactive UI, muxon shows each command and asks before running it. You can allow the same command for the rest of the session. With `permission = "full"` in `~/.muxon/config.toml`, it runs commands without asking, except after a web search or a command that fetched a web page.
  - `muxon run` lets the model run commands only with `--yolo`.
  - Files that a command changes are checked before the task counts as done.
  - A project's `muxon.toml` can now only lower the permission tier, never raise it.

- [#43](https://github.com/angelrdavila/muxon/pull/43) [`14af960`](https://github.com/angelrdavila/muxon/commit/14af960345dcb375f026b38a24a59499839d4466) Thanks [@angelrdavila](https://github.com/angelrdavila)! - You can now stop muxon from switching to the stronger model.
  
  - `/escalate` a second time cancels the first. Picking a model with `/model`, connecting a provider or `/clear` cancels it too. Until the goal starts, the footer shows `next goal: <model>`.
  - `/escalate off` keeps every goal in the session on the model you chose, also when it is stuck. `/escalate on` allows switching again.

### Patch Changes

- [#48](https://github.com/angelrdavila/muxon/pull/48) [`f9549ff`](https://github.com/angelrdavila/muxon/commit/f9549ff007f137f36949c9ecf89c84b544bf0ffb) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Stopping muxon while the model is replying or a tool is running now ends as cancelled, with exit code 130. It used to be reported as a model error or a failed tool.

- [#50](https://github.com/angelrdavila/muxon/pull/50) [`e5f9212`](https://github.com/angelrdavila/muxon/commit/e5f9212280c18988d8f3be27c8dfc99e36c8dc1e) Thanks [@angelrdavila](https://github.com/angelrdavila)! - muxon starts with the provider you used last, also when it has a key for the default one. A provider whose models muxon doesn't know no longer opens the model picker at every start: it uses the model you chose.

- [#52](https://github.com/angelrdavila/muxon/pull/52) [`7b39da1`](https://github.com/angelrdavila/muxon/commit/7b39da197c74419c8de48818774fdabd22277bb9) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Tool rows show the real result: commands show how they ended instead of `<tool_result …`, line and match counts are right, and web searches and repo maps have readable titles.

- [#54](https://github.com/angelrdavila/muxon/pull/54) [`45ec6e9`](https://github.com/angelrdavila/muxon/commit/45ec6e915991bb4fb7ef8533c1b2ec6e8a62dddd) Thanks [@angelrdavila](https://github.com/angelrdavila)! - muxon saves the project once per session, in its own folder, instead of before every goal in your git repository. Large projects start later goals faster.

- [#62](https://github.com/angelrdavila/muxon/pull/62) [`5bd68e5`](https://github.com/angelrdavila/muxon/commit/5bd68e5ae3124faa0dd38691a0ed74d027e8b96c) Thanks [@angelrdavila](https://github.com/angelrdavila)! - The status line and `/cost` count the cost and the tokens of a session again. They always showed zero. A model without a known price now shows "cost unknown".

## 0.2.0

### Minor Changes

- [#24](https://github.com/angelrdavila/muxon/pull/24) [`b1b88af`](https://github.com/angelrdavila/muxon/commit/b1b88afd0ead0ae0ec0a9ee8be280043d598c1d8) Thanks [@angelrdavila](https://github.com/angelrdavila)! - `muxon connect <address>` logs in to a company muxon-server and uses its models by default; `muxon disconnect` undoes it. muxon then reads each model's capabilities and price from the server, sends it a record of every check, and never uses another provider for that work.

- [#16](https://github.com/angelrdavila/muxon/pull/16) [`838687b`](https://github.com/angelrdavila/muxon/commit/838687bae768eba734fe71dd33de9c7d84bf02fd) Thanks [@angelrdavila](https://github.com/angelrdavila)! - `muxon eval basket` now ends with a report that groups failed runs by cause, and saves it as `report.txt`. `--area edit` (or `search`, `planning`, `verify`) runs only the tasks that test that part of muxon.
  
  Eval traces now record each tool call's arguments, output and time, the cost of each model call, and where the run stopped. Traces of normal sessions still leave out arguments and output.

- [#24](https://github.com/angelrdavila/muxon/pull/24) [`014cd2e`](https://github.com/angelrdavila/muxon/commit/014cd2e3871c6965f15593d27cd6187927a5a771) Thanks [@angelrdavila](https://github.com/angelrdavila)! - The `/model` picker now has search: type to filter by model or provider name, and `/model <text>` suggestions match the same way. Models with a known price come first, and models the provider marks as non-chat are hidden.

- [#31](https://github.com/angelrdavila/muxon/pull/31) [`10a28e6`](https://github.com/angelrdavila/muxon/commit/10a28e6873072b96bef134b2d46a4894b78270a6) Thanks [@angelrdavila](https://github.com/angelrdavila)! - For work on muxon itself, `muxdev` can now run evals on models installed in Ollama, for free. They appear in the menu and with `--provider ollama`.

- [#32](https://github.com/angelrdavila/muxon/pull/32) [`be25f78`](https://github.com/angelrdavila/muxon/commit/be25f7884ccb1a86c19194a36cb15d62a6681fa9) Thanks [@angelrdavila](https://github.com/angelrdavila)! - You can now choose Ollama in `/providers` and use the models installed on your machine, without a key. muxon remembers the choice for the next session.

- [#28](https://github.com/angelrdavila/muxon/pull/28) [`c5019a8`](https://github.com/angelrdavila/muxon/commit/c5019a8f1934a9488fbc697d1e02828ed821a56c) Thanks [@angelrdavila](https://github.com/angelrdavila)! - muxon now keeps the chat history of all your projects in one database, `~/.muxon/muxon.sqlite` (or `muxon.sqlite` in `MUXON_HOME`), instead of one file per project. You can run muxon in several projects at once. Existing `.muxon/muxon.sqlite` files in your projects stay where they are, and muxon no longer reads or writes them.

- [#30](https://github.com/angelrdavila/muxon/pull/30) [`9f33a24`](https://github.com/angelrdavila/muxon/commit/9f33a24bcb08dc3c3f6f6d9cbb8811e207fef0f4) Thanks [@angelrdavila](https://github.com/angelrdavila)! - After a failed test, the model now sees the test output and not only the name of the test. A tool call that muxon can't read gets one more try instead of ending the session, and chats with such a call are saved completely.
  
  For work on muxon itself, `muxdev evals check` tests one section of muxon at a time, `evals show` prints everything a trial did, and `evals compare` says if a change helped.

### Patch Changes

- [#29](https://github.com/angelrdavila/muxon/pull/29) [`a65e702`](https://github.com/angelrdavila/muxon/commit/a65e70243e228b029e61632eac1b38de0eaaae69) Thanks [@angelrdavila](https://github.com/angelrdavila)! - muxon no longer reports a change as done without checking it:
  
  - In the interactive UI, a task that changed files is now checked even when the model ends with a normal message instead of calling `finish`. If the check fails and the model gives up, the task ends as failed.
  - For Node projects, muxon runs the `test` script only if there is one, and otherwise the `build` script.
  - When a check fails, the model now sees the end of its output, not just the first error line.

- [#23](https://github.com/angelrdavila/muxon/pull/23) [`b0beb69`](https://github.com/angelrdavila/muxon/commit/b0beb69d7049628da8b7333107f64591920fbe76) Thanks [@angelrdavila](https://github.com/angelrdavila)! - `muxon chat` now answers in folders with no verify command. It asks for one only when files changed, and you can finish without verifying. DeepInfra connects with a real default model, `Qwen/Qwen4-35B-A3B`, and the model picked with `/model` is restored on restart.

- [#24](https://github.com/angelrdavila/muxon/pull/24) [`fdf52b7`](https://github.com/angelrdavila/muxon/commit/fdf52b7d8a7fdcc21f3869f8452e1256cbbb8039) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Fix four bugs that broke edits, tool calls and undo:
  
  - An edit that matched except for its indentation no longer strips the indentation from the whole file.
  - Diffs with more than one hunk now apply, and a hunk with a wrong line number moves to the one place where it fits.
  - Tool calls that contain source code are recovered without changing the code.
  - `muxon gc` keeps the undo history of sessions that are still in use. It only removes sessions idle for 14 days.

- [#25](https://github.com/angelrdavila/muxon/pull/25) [`3acacbf`](https://github.com/angelrdavila/muxon/commit/3acacbfbb9b8e433312129872756e1310084bdc6) Thanks [@angelrdavila](https://github.com/angelrdavila)! - You can now scroll a `muxon chat` session with the mouse wheel or PgUp/PgDn, even while a goal runs. New output no longer pulls you back to the bottom while you read. Hold Shift while you drag to select text.

- [#26](https://github.com/angelrdavila/muxon/pull/26) [`34ba2d8`](https://github.com/angelrdavila/muxon/commit/34ba2d8167f099b395ce289881560b4ec2378d81) Thanks [@angelrdavila](https://github.com/angelrdavila)! - The status bar in `muxon chat` and `muxon version` now show the real version when you build with `make` or `task`. They used to show `dev`.

- [#21](https://github.com/angelrdavila/muxon/pull/21) [`bc1883f`](https://github.com/angelrdavila/muxon/commit/bc1883fe77da91282b851339bf8f27b65467444e) Thanks [@angelrdavila](https://github.com/angelrdavila)! - The start screen of `muxon chat` now shows the muxon name. It still showed the old one.

## 0.1.0

### Minor Changes

- [#14](https://github.com/angelrdavila/muxon/pull/14) [`8e8efd2`](https://github.com/angelrdavila/muxon/commit/8e8efd2eab4d0feff9e597d3ee2dbebe76e36148) Thanks [@angelrdavila](https://github.com/angelrdavila)! - `muxon` can now use Claude models. Set `ANTHROPIC_API_KEY`, then pass `--model claude-opus-5-6`, `claude-sonnet-5-6` or `claude-haiku-5-5`. Custom providers in `catalog.json` can set `api: anthropic_messages`.
  
  A model's `max_output_tokens` now sets its output limit for each call and is used in budget estimates. Before, every model was limited to 4,096.

- [`8cb223d`](https://github.com/angelrdavila/muxon/commit/8cb223dbcf19108bdddb214005921faed5509d76) Thanks [@angelrdavila](https://github.com/angelrdavila)! - `muxon` reads provider keys such as `OPENCODE_API_KEY` from the nearest `.env` at or above the current directory, up to the repo root. Variables already set in your shell win over the file. Copy `.env.example` to `.env` to get started.
  
  **Upgrade:** a `.env` line that isn't `KEY=VALUE` (for example `name: value`) now stops every `muxon` command with the file and line number. Fix or remove that line.

- [#14](https://github.com/angelrdavila/muxon/pull/14) [`7b931d4`](https://github.com/angelrdavila/muxon/commit/7b931d4e0b06850e4d268b506b55fded86692fa9) Thanks [@angelrdavila](https://github.com/angelrdavila)! - The 15 one-line eval tasks are replaced by 10 harder ones: five real muxon bugs, a root-cause hunt, a spec to implement, a refactor, a concurrency change and a feature in a long file. Results from the old tasks can't be compared with new runs.
  
  `muxon eval validate` now also checks `verify_cmd`: it must fail on the untouched fixture and pass on the reference solution.

- [`1012292`](https://github.com/angelrdavila/muxon/commit/10122920ca39751cc0dfe6d4f4c5958adf8d3d66) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Rename the project and CLI from thee to muxon (binary, module path, `MUXON_*` env vars, `.muxon/` config dir) and add the logo to the README.

- [#14](https://github.com/angelrdavila/muxon/pull/14) [`c5e29c0`](https://github.com/angelrdavila/muxon/commit/c5e29c0f63eb996e36000235eb7ffd6175614f39) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Stop ending runs that a small model could finish: run every tool call in a reply, let a model recover after a loop warning, accept a second edit without a re-read, and always verify before accepting `finish` once a file was edited. Add Qwen4 35B on DeepInfra to the model list.

- [#14](https://github.com/angelrdavila/muxon/pull/14) [`184d48d`](https://github.com/angelrdavila/muxon/commit/184d48d8449c95ff410bc404e633bb1270ce7ce0) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Fix three tools that small models could not use: name the `search` and `replace` keys in the patch tool schema, allow `list` while editing, default it to the project root, and expand its glob, and search without ripgrep when it is not installed. A search of a single file now applies the secret-file deny list.

- [`a9f4c90`](https://github.com/angelrdavila/muxon/commit/a9f4c9083dec07e4ab031f19294efddc8fbcf243) Thanks [@angelrdavila](https://github.com/angelrdavila)! - `muxon eval` gains `validate`, which checks each task against its reference and wrong solutions, and `readiness`, which probes the container runtime used for grading. `eval basket --live --grading-image <image>` requires a pinned container for grading before any model is called. `eval compare` accepts `--left-arm`, `--right-arm` and `--confirm`. Results without a `run.json` header stay readable but can't be confirmed.
  
  File tools now reject paths that leave the workspace through a symlink, and `patch` accepts only the edit format set for the model.
  
  **Upgrade:** with a session cost budget set, `muxon` stops before calling a model that has no input or output price. Add its prices to the model manifest, or set `free: true` if it costs nothing.

### Patch Changes

- [`9fa60af`](https://github.com/angelrdavila/muxon/commit/9fa60af7f15e4e5e63ae0b1b9087d8f9feb6a172) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Eval tasks, hidden checks, fixtures and model matrices moved from `harness/testdata/eval` to a root `evals/` folder. With no `--tasks`, `muxon eval basket` now reads `evals/tasks/*.json`. Matrices are `evals/matrices/{default,ci,opencode}.yaml`.
  
  **Upgrade:** scripts that pass `--matrix testdata/eval/...` or `--tasks 'testdata/eval/*.json'` need the new paths.

- [#11](https://github.com/angelrdavila/muxon/pull/11) [`e7a70c9`](https://github.com/angelrdavila/muxon/commit/e7a70c95b8f74b6cb9f53fab849b9a45dedf32f3) Thanks [@angelrdavila](https://github.com/angelrdavila)! - `muxon run` and the interactive UI work again. Every model request was failing with "call recorder requires request, cell, role, and call identity".

- [#12](https://github.com/angelrdavila/muxon/pull/12) [`8279fef`](https://github.com/angelrdavila/muxon/commit/8279fefa6291c188a34da7e7451fe2b8a798b9ad) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Editing a file no longer clears the model's prompt cache. The symbol list in the system prompt is now built once per goal, and it leaves out muxon's own `.muxon/` folder.
