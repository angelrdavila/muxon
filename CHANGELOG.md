# muxon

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
