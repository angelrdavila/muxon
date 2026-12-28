# muxon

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
