# muxon

## 0.8.0

### Minor Changes

- [#168](https://github.com/angelrdavila/muxon/pull/168) [`d3908d8`](https://github.com/angelrdavila/muxon/commit/d3908d8f4a6abfdb609b411787bc5a871d2181f7) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Delete worktrees that you no longer need. In the desktop app, point at one in the Worktrees tab and click the trash button, or use "Delete worktrees…" to delete all of them or only the merged ones. In the CLI, use `muxon worktrees delete`. Branches stay, and a worktree in which a session is open is never deleted.

- [#175](https://github.com/angelrdavila/muxon/pull/175) [`f61294a`](https://github.com/angelrdavila/muxon/commit/f61294a7f1c439dff915edd33b49e6d53e335204) Thanks [@angelrdavila](https://github.com/angelrdavila)! - When the window of the desktop app stops responding for about 2 seconds, muxon now writes what it was doing to `desktop-freeze-<time>.txt` in `~/.muxon`, which you can attach to a bug report. The files hold none of your chats, files or keys, and are never sent anywhere. muxon keeps the last 10.

- [#182](https://github.com/angelrdavila/muxon/pull/182) [`c8e556e`](https://github.com/angelrdavila/muxon/commit/c8e556e2caba49de64c3b43fa402a5fcb2407dd6) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Incognito chats: muxon keeps nothing of them. In the desktop app, click **Incognito** below "Open a project". In the CLI, run `muxon --incognito`. The chat has no project and works in a temporary folder. When you close it, the conversation, its history and the folder are deleted, and muxon asks first if there are files in it. Messages still go to the model provider, and changes outside that folder stay.

- [#166](https://github.com/angelrdavila/muxon/pull/166) [`8fb022f`](https://github.com/angelrdavila/muxon/commit/8fb022fa223f6349d7edac913845f9644a4965d5) Thanks [@angelrdavila](https://github.com/angelrdavila)! - You can speak instead of typing. Press Ctrl+R or use `/dictate` in the CLI, or the microphone beside the prompt in the desktop app, and muxon writes what you say into the prompt. This happens on your computer only. muxon asks before it downloads the speech model the first time.

- [#179](https://github.com/angelrdavila/muxon/pull/179) [`9a0f373`](https://github.com/angelrdavila/muxon/commit/9a0f373f9f022286ff59a85583aa5e84d398351c) Thanks [@angelrdavila](https://github.com/angelrdavila)! - You can now chat without choosing a project. In the desktop app, click **+** beside "No project" at the top of the sidebar. In the CLI, run `muxon --no-project`, `muxon run --no-project -p "<goal>"` or `muxon resume --no-project`. Each chat works in an empty folder of its own in `~/.muxon/chats`, so muxon can still write scripts and documents there. `muxon resume --list` lists the saved sessions of a project, or with `--no-project` those chats.

- [#171](https://github.com/angelrdavila/muxon/pull/171) [`019d972`](https://github.com/angelrdavila/muxon/commit/019d972c51969c9f18e3d7afd1e89794332f2544) Thanks [@angelrdavila](https://github.com/angelrdavila)! - In the desktop app, the projects in the sidebar now stay where they are when you open another session or project. A project that is not in the list yet joins it at the bottom. To change the order, drag a project by its grip and drop it where you want it.

- [#170](https://github.com/angelrdavila/muxon/pull/170) [`5ea1f49`](https://github.com/angelrdavila/muxon/commit/5ea1f49498da945d00ced2cbc7b656b0d6d6f93e) Thanks [@angelrdavila](https://github.com/angelrdavila)! - The model picker can now sort the models of all providers by name or by token cost. In the desktop app, choose the order below the providers. In the CLI, press Ctrl+S in the picker. `muxon models list --sort cost` prints the same order. By cost, the lowest price for input tokens comes first, models without a known price come last, and models that need a key stay below the others.

### Patch Changes

- [#185](https://github.com/angelrdavila/muxon/pull/185) [`cb9b002`](https://github.com/angelrdavila/muxon/commit/cb9b002229b7cd82830fe1882860b7b0266c6d50) Thanks [@angelrdavila](https://github.com/angelrdavila)! - The desktop app no longer freezes while a reply with a long code block comes in, or when you resize the window with one in the chat.

- [#177](https://github.com/angelrdavila/muxon/pull/177) [`54efcf4`](https://github.com/angelrdavila/muxon/commit/54efcf405c7f41a09d865690417b3619e9a15464) Thanks [@angelrdavila](https://github.com/angelrdavila)! - With a long `AGENTS.md`, a model with a small context window gets the whole share of the map of the code. At 32k, that is about 7 KB instead of 2 KB.

- [#167](https://github.com/angelrdavila/muxon/pull/167) [`92523c0`](https://github.com/angelrdavila/muxon/commit/92523c087b0e58db6c58f9aa9acfb7e1a70ebbe0) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Sessions and documents that were used within the same second are now always listed in the right order.

- [#172](https://github.com/angelrdavila/muxon/pull/172) [`8fc8269`](https://github.com/angelrdavila/muxon/commit/8fc826978c8af42f3a2a2b276ca399f141727d12) Thanks [@angelrdavila](https://github.com/angelrdavila)! - In large projects, muxon updates its map of the code faster, because it reads only the files that changed. The map no longer misses a file that was moved or copied into the project with an old date.

- [#176](https://github.com/angelrdavila/muxon/pull/176) [`90c03fc`](https://github.com/angelrdavila/muxon/commit/90c03fccf5d2ecfa700b3028bf3a2fc44ce7f307) Thanks [@angelrdavila](https://github.com/angelrdavila)! - In large projects, the map of the code that the model starts with is more useful. It shows the folders of the whole project and the files that matter most, based on your request and on which files the others use. Before, it mostly had the files that come first in the alphabet. The `repo-map` tool works the same way. muxon also no longer hangs with a long `AGENTS.md` and a model with a very small context window.

- [#173](https://github.com/angelrdavila/muxon/pull/173) [`e276445`](https://github.com/angelrdavila/muxon/commit/e276445c87a45ce5464878e1458670f2c69f6af8) Thanks [@angelrdavila](https://github.com/angelrdavila)! - A session that you come back to shows how full its context is at once, in the ring of the desktop app and in `/context` after `muxon resume`, not only after the next reply.

- [#174](https://github.com/angelrdavila/muxon/pull/174) [`21abd54`](https://github.com/angelrdavila/muxon/commit/21abd5411a0f57b2cbe7467ca3fc2bc3851f6e56) Thanks [@angelrdavila](https://github.com/angelrdavila)! - The desktop app has an undo icon at the newest reply, while there is a change of the session to undo. It names the files and asks before it takes back the last change. "Copy" under each message is an icon now too.

- [#184](https://github.com/angelrdavila/muxon/pull/184) [`1f71167`](https://github.com/angelrdavila/muxon/commit/1f71167f91951ef74a32e1d489ea64d78bac7486) Thanks [@angelrdavila](https://github.com/angelrdavila)! - The desktop app no longer freezes when a project is on a network drive that is slow or can't be reached. The project stays in the list with the note "Can't be reached now", and works again by itself when the drive is back. Sending a goal or opening a project there waits in the background, and you can cancel it. In the CLI too, such a folder no longer holds up goals in other folders.

## 0.7.0

### Minor Changes

- [#162](https://github.com/angelrdavila/muxon/pull/162) [`1d0f688`](https://github.com/angelrdavila/muxon/commit/1d0f688d6056fc78dc3ec7a4471f6e1ccebd3c12) Thanks [@angelrdavila](https://github.com/angelrdavila)! - muxon can now check a change with only the tests that it affects. Set `affected_command` under `[verify]` in `muxon.toml`, with `{base}` for the commit to compare with or `{files}` for the changed files, or approve the command that the model finds in your project. Such a goal ends as `affected_tests_passed`.
  
  A test suite that takes longer than `timeout` no longer ends the goal as failed. The model picks the tests that cover its change, and muxon runs those and tells you which and why. The goal then ends as `picked_tests_passed`, which does not count as verified: `muxon run` exits with 3. muxon remembers for a week that the suite is too slow.
  
  **Upgrade:** When a check times out twice and no tests can be picked, `muxon run` now ends as `unverified` with exit code 3, not as `verify_timeout` with exit code 1.

- [#158](https://github.com/angelrdavila/muxon/pull/158) [`238fab4`](https://github.com/angelrdavila/muxon/commit/238fab406a5bd451068ff22572c78e6f9d2e8355) Thanks [@angelrdavila](https://github.com/angelrdavila)! - The model picker in the CLI and the desktop app now shows the models of all providers and what they cost, also for providers that have no key yet. Picking a model of another provider connects it, or asks for its key first. `muxon models list --all` prints the same list, and `muxon run --model provider/model` uses any model in it. Before, you saw the models of the provider in use, and a price only for the few models that muxon ships.
  
  muxon reads models and prices from the providers themselves. What they do not say comes from models.dev, a public catalog that muxon downloads at most once a day. Set `catalog = "off"` under `[models]` in `~/.muxon/config.toml` to turn that off.

- [#165](https://github.com/angelrdavila/muxon/pull/165) [`6018964`](https://github.com/angelrdavila/muxon/commit/601896404d10f36196cd8210c416f31c2d3fa40e) Thanks [@angelrdavila](https://github.com/angelrdavila)! - See how full the context of the model is, and with what: your conversation, tool results, pictures, project instructions, skills, tool descriptions and more. In the desktop app, click the ring at the bottom right of the chat. In the CLI, type `/context`.

- [#144](https://github.com/angelrdavila/muxon/pull/144) [`ccaadc6`](https://github.com/angelrdavila/muxon/commit/ccaadc69a99e8219cd79e194720b38d5f4db549a) Thanks [@angelrdavila](https://github.com/angelrdavila)! - In the desktop app, the list of models now has the providers beside it. Click one to see and search only its models. Providers show their logos there and in the settings. For your own provider, set `logo` in its settings or in `catalog.json` to a picture or to the name of a logo that muxon ships. Without one it shows the first letter of its name.

- [#156](https://github.com/angelrdavila/muxon/pull/156) [`47acb82`](https://github.com/angelrdavila/muxon/commit/47acb82bf1ce04be8bc757c1bb144f66a6084ba3) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Models without a profile, such as those of a local server, now get native tool calls when they can make them. muxon tries that once per session with one small request, and falls back to asking in two steps. Set `tool_protocol` in `catalog.json` to skip the trial.
  
  When a server fails a call because the reply is not the JSON it asked for, muxon now retries with a looser format instead of sending the same request again. Such a failure no longer turns off pictures for a model that already got some.

- [#158](https://github.com/angelrdavila/muxon/pull/158) [`238fab4`](https://github.com/angelrdavila/muxon/commit/238fab406a5bd451068ff22572c78e6f9d2e8355) Thanks [@angelrdavila](https://github.com/angelrdavila)! - OpenAI with an API key now uses the Responses API, as the ChatGPT sign-in already did, because some models can't call tools without it. New connections start with GPT-6.2 Sol, and GPT-6.3 Astra takes over when it is stuck. An `openai` provider with your own `base_url` still uses Chat Completions.
  
  **Upgrade:** muxon no longer ships `gpt-5`. If your `catalog.json` names it under `worker` or `escalated`, choose another model.

- [#158](https://github.com/angelrdavila/muxon/pull/158) [`238fab4`](https://github.com/angelrdavila/muxon/commit/238fab406a5bd451068ff22572c78e6f9d2e8355) Thanks [@angelrdavila](https://github.com/angelrdavila)! - OpenCode Zen is now a provider of its own beside OpenCode Go. It uses the same key and is paid from your OpenCode balance. Models of OpenCode that need the Anthropic or the Responses API now get it.
  
  **Upgrade:** `opencode` now means OpenCode Zen. Use `opencode-go` for the subscription, for example in `/providers opencode-go`. OpenCode no longer offers Kimi K2.7 Code, so OpenCode Go starts with GPT-6 Luna and uses GLM-5.4 when a model is stuck. If your `catalog.json` names `opencode-go-kimi`, choose another model.

- [#149](https://github.com/angelrdavila/muxon/pull/149) [`e48fbd8`](https://github.com/angelrdavila/muxon/commit/e48fbd88fe16c2c6cfcc6dfed2a38b11491601ab) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Escalate to the stronger model when a provider call fails on the server side (5xx, such as a gateway's `structured_output_failed`), instead of ending the goal with a model error. Refusals and client errors still fail at once, and escalation stays bounded by the usual limits.

- [#157](https://github.com/angelrdavila/muxon/pull/157) [`45046c1`](https://github.com/angelrdavila/muxon/commit/45046c17c97b5e670bebf956e3ec8ce032f047ff) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Models without a profile, such as those of a local server, now get the context window that their server states in its list of models, up to 131,072 tokens. Before, muxon assumed 32,768 for all of them. Long sessions with such a model can now use more tokens per call. Set `context_window` in `catalog.json` to choose the size yourself.

### Patch Changes

- [#146](https://github.com/angelrdavila/muxon/pull/146) [`87c7a16`](https://github.com/angelrdavila/muxon/commit/87c7a1631c3aa5f71aad0f73726a161fbbbfc52d) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Record the claude-haiku-5-5 eval run (10 of 10 tasks passed) in the README benchmark tables and evals/results.jsonl.

- [#164](https://github.com/angelrdavila/muxon/pull/164) [`cf59ae6`](https://github.com/angelrdavila/muxon/commit/cf59ae61339e244d84b375afb2f3b3c25b748794) Thanks [@angelrdavila](https://github.com/angelrdavila)! - The desktop app has a bar above the project list that collapses or expands every project at once, and remembers how the user left it.

- [#151](https://github.com/angelrdavila/muxon/pull/151) [`2b6c31d`](https://github.com/angelrdavila/muxon/commit/2b6c31d321ca58558a25655bfd85a1c8a53cea2a) Thanks [@angelrdavila](https://github.com/angelrdavila)! - The desktop chat composer now puts picture attachments and the design-file action in a plus menu, with the model picker and Auto mode below the prompt.

- [#163](https://github.com/angelrdavila/muxon/pull/163) [`864c373`](https://github.com/angelrdavila/muxon/commit/864c373aebc1bac278daa8e3211fb5bd3f5236d9) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Record the first benchmark run of DeepSeek V4.1 Flash on OpenCode Go (9 of 10 SWE-bench Multilingual tasks passed) in the README and evals/results.jsonl.

- [#142](https://github.com/angelrdavila/muxon/pull/142) [`2b84e32`](https://github.com/angelrdavila/muxon/commit/2b84e32de747ea945b2e0ca6cf082771c7dc4095) Thanks [@angelrdavila](https://github.com/angelrdavila)! - The desktop app now shows the muxon mark beside the wordmark at the top of the sidebar, and uses it as its window and taskbar icon, in place of the generic app icon.

- [#158](https://github.com/angelrdavila/muxon/pull/158) [`238fab4`](https://github.com/angelrdavila/muxon/commit/238fab406a5bd451068ff22572c78e6f9d2e8355) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Long replies are no longer cut off after two minutes and paid for again. This affected GPT-6 Luna, Claude and Ollama models.
  
  Models that think now get their earlier thinking back after a tool call. DeepSeek and Kimi refuse a request without it, and others lost their train of thought.
  
  Tool results no longer carry a field that Gemini models refuse.

- [#158](https://github.com/angelrdavila/muxon/pull/158) [`238fab4`](https://github.com/angelrdavila/muxon/commit/238fab406a5bd451068ff22572c78e6f9d2e8355) Thanks [@angelrdavila](https://github.com/angelrdavila)! - `muxon models probe` now asks the provider for the model by the provider's own name. Before, it sent muxon's id for the model, which most providers do not know, and saved that as the name.

- [#161](https://github.com/angelrdavila/muxon/pull/161) [`193b95c`](https://github.com/angelrdavila/muxon/commit/193b95c3604bb54a42bfaa525827cc67dcd6bcf9) Thanks [@angelrdavila](https://github.com/angelrdavila)! - While a goal runs with another model than the one you chose, the model picker of the desktop app now shows both, such as `big-model · then your-model`. This happens when a stuck goal switches to the stronger model, or when you pick another model during a goal. Before, it showed only `Next goal: your-model`, and not which model was working.

- [#161](https://github.com/angelrdavila/muxon/pull/161) [`bf16c53`](https://github.com/angelrdavila/muxon/commit/bf16c531699355e8b97335eedc03f20a7d7ccbd0) Thanks [@angelrdavila](https://github.com/angelrdavila)! - On macOS, muxon now recognizes a failure that was there before the goal when its output has the path of a temporary file. Before, the path looked like a new failure on each run.

- [#153](https://github.com/angelrdavila/muxon/pull/153) [`355d241`](https://github.com/angelrdavila/muxon/commit/355d24103842b8fc843113bc1854beb2c48a34f7) Thanks [@angelrdavila](https://github.com/angelrdavila)! - On Windows, a terminal of the desktop app now ends when its shell does. It waited for more output forever.

- [#161](https://github.com/angelrdavila/muxon/pull/161) [`bf16c53`](https://github.com/angelrdavila/muxon/commit/bf16c531699355e8b97335eedc03f20a7d7ccbd0) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Trust in a project now holds by whatever name its folder is reached, such as through a link or a short Windows name. Before, muxon could say that a worktree of a trusted project is not trusted. `muxon trust rm` also works with each name.

- [#155](https://github.com/angelrdavila/muxon/pull/155) [`93ab625`](https://github.com/angelrdavila/muxon/commit/93ab625e440f6f1d182eac32e354639b5cc169a7) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Trusting two projects at the same moment no longer loses one of them or damages the list of trusted projects.

## 0.6.0

### Minor Changes

- [#126](https://github.com/angelrdavila/muxon/pull/126) [`f2949df`](https://github.com/angelrdavila/muxon/commit/f2949dfe8a223c0ec39f144ff6ce72116ffc3fb4) Thanks [@angelrdavila](https://github.com/angelrdavila)! - You can start every new session in a git worktree of its own. Turn it on in the new General page of the settings in the desktop app, or write `always = true` under `[worktree]` in `~/.muxon/config.toml`. It counts for the desktop app and for `muxon` in the terminal, where `--worktree=false` works in the folder itself.

- [#137](https://github.com/angelrdavila/muxon/pull/137) [`5227955`](https://github.com/angelrdavila/muxon/commit/5227955035cf1c1c2d2ec1e1146e3e27fc4bbc8d) Thanks [@angelrdavila](https://github.com/angelrdavila)! - You can install muxon with Go: `go install github.com/angelrdavila/muxon/harness/cmd/muxon@latest`. The Go module had a placeholder in its path until now, so this didn't work.

- [#121](https://github.com/angelrdavila/muxon/pull/121) [`3db5b93`](https://github.com/angelrdavila/muxon/commit/3db5b93063f9339dd3bf4e6cb8ed4a7f635f9dba) Thanks [@angelrdavila](https://github.com/angelrdavila)! - See all git worktrees of a project in one place. `muxon worktrees` and the new Worktrees tab in the desktop app list every worktree of the repository, also those that other programs made, and mark the one you are in. Each shows its uncommitted files, how many commits are not in your main branch yet, its size, when something last changed there and its last session. `muxon worktrees --json` prints the same for scripts.

- [#122](https://github.com/angelrdavila/muxon/pull/122) [`47db17c`](https://github.com/angelrdavila/muxon/commit/47db17c06ca521ca71a0e7b320a07886a2f60d19) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Run models on your own computer with llama.cpp, free and without a key. Give muxon a link to a GGUF model, such as its page on Hugging Face, and it installs llama.cpp, downloads the model and connects to it. You can also use a model file or a folder that you already have, or a model server that is already running. Use `/providers llamacpp <link>` in a chat, `muxon models add <link>` in a terminal, or the llama.cpp page in the settings of the desktop app. If a page has several versions of a model, muxon shows their sizes and lets you pick one.
  
  `muxon models local` lists what you added, and `muxon models remove` takes it back. muxon deletes only files that it downloaded. To use your own build of llama.cpp, set `path` under `[llamacpp]` in `~/.muxon/config.toml`.

- [#117](https://github.com/angelrdavila/muxon/pull/117) [`6a7c2a3`](https://github.com/angelrdavila/muxon/commit/6a7c2a363241d119c55f2af27323607c238b7a6f) Thanks [@angelrdavila](https://github.com/angelrdavila)! - A long chat no longer fails with "budget exhausted". When a goal reaches its token or cost limit, the chat pauses, says which limit it was and which setting changes it, and sums up what is left, if the budget has room for that. `/continue` in the CLI, or a new message in the CLI or the desktop app, goes on with a fresh budget. `muxon run` still fails at a limit.
  
  Input that the provider had cached no longer counts toward the token limit, so a goal can run much longer before it reaches it.

- [#127](https://github.com/angelrdavila/muxon/pull/127) [`2c73d6a`](https://github.com/angelrdavila/muxon/commit/2c73d6a1cad5f9ea9e48e5a4e00c9d9c23290602) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Mock-ups, reports and other files that the model shows you now belong to the project, and all its sessions share them. The Docs tab of the desktop app lists them and opens them inside the app: web pages, Markdown, Word, PDF, pictures, sound, video and text. The new "Documents" button in the sidebar shows those of all projects. You can search them, add files of your own, rename them and sort them into folders without moving a file in your project. In the terminal, `/docs` and `muxon docs` do the same.
  
  - The model can show a file of any type, and can make Word and PDF files. You can export a document yourself, too.
  - Mock-ups from a worktree are no longer lost with it. muxon keeps them in `~/.muxon/documents/` and gives each session a copy.
  - All pages now come from one small server on your computer instead of one for each session. It runs only while a page is open and ends with muxon.

- [#119](https://github.com/angelrdavila/muxon/pull/119) [`1e40514`](https://github.com/angelrdavila/muxon/commit/1e40514c7141775476f68f8421f05224d1f064e2) Thanks [@angelrdavila](https://github.com/angelrdavila)! - You can sign in to a provider in the browser instead of pasting a key. "Sign in with ChatGPT" uses your ChatGPT plan for OpenAI models, and "Sign in with OpenRouter" gives muxon a key of its own. Run `muxon auth login openai`, open `/providers`, or use the settings of the desktop app. `muxon auth logout` signs you out again. Pasted keys work as before.
  
  OpenRouter is now one of the providers that muxon ships. In `catalog.json`, the new `sign_in` setting adds a sign-in for any provider that uses standard OAuth.

- [#117](https://github.com/angelrdavila/muxon/pull/117) [`6a7c2a3`](https://github.com/angelrdavila/muxon/commit/6a7c2a363241d119c55f2af27323607c238b7a6f) Thanks [@angelrdavila](https://github.com/angelrdavila)! - `token_budget` under `[session]` in `~/.muxon/config.toml` sets how many tokens one goal may use, in chats and in `muxon run`. The default stays 2 million.

- [#140](https://github.com/angelrdavila/muxon/pull/140) [`3541e7e`](https://github.com/angelrdavila/muxon/commit/3541e7e22f2d7f85d3e1b0f049946f170742d89f) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Your computer stays usable while several sessions run tests and builds. Commands that muxon's agents run now have a lower priority than muxon itself and your other programs, so windows keep reacting. When nothing else needs the processor, they are as fast as before.
  
  At most two long commands now run at once, in all muxon windows and terminals together. Long means that a command may take more than two minutes, as a check of the work does by default. Others wait for their turn, the chat says so, and the wait does not count toward their time limit.

### Patch Changes

- [#123](https://github.com/angelrdavila/muxon/pull/123) [`60ffc32`](https://github.com/angelrdavila/muxon/commit/60ffc32787c9b50bb69654f0d80caee751c1fa34) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Turning on auto mode while a command or site waits for your approval now approves it, so the goal goes on at once. Before, it kept waiting until you answered.
  
  When the model has read content from the web, muxon still asks before each command and new site until the goal ends, also in auto mode. The CLI and the desktop app now say so and show auto mode as paused, instead of only as on.

- [#130](https://github.com/angelrdavila/muxon/pull/130) [`7e46119`](https://github.com/angelrdavila/muxon/commit/7e46119b7939edcdf82988e3a5974dcb015b0352) Thanks [@angelrdavila](https://github.com/angelrdavila)! - A new session in the desktop app now shows a centered muxon title in the middle of the empty chat, like the CLI does, until the first goal adds messages.

- [#120](https://github.com/angelrdavila/muxon/pull/120) [`9014a42`](https://github.com/angelrdavila/muxon/commit/9014a424c2cc1ee6b1de6f6889a26c759a4b0155) Thanks [@angelrdavila](https://github.com/angelrdavila)! - In the desktop app chat, every goal and reply now shows how long ago it arrived next to its Copy button, such as "just now", "3 hours ago" or, for older rows, the date.

- [#129](https://github.com/angelrdavila/muxon/pull/129) [`e504298`](https://github.com/angelrdavila/muxon/commit/e5042989c2a5838089ff137948d24d014e3c8fbf) Thanks [@angelrdavila](https://github.com/angelrdavila)! - When you go on with a model that has a larger context window, it gets back what was taken out of the conversation for a smaller one.

- [#138](https://github.com/angelrdavila/muxon/pull/138) [`0397ce2`](https://github.com/angelrdavila/muxon/commit/0397ce25b834894bf67e8cf3d9eccb2365a77210) Thanks [@angelrdavila](https://github.com/angelrdavila)! - On Windows, Ctrl+C now always stops the program in a terminal of the desktop app. It did nothing when muxon was started by a program that ignores Ctrl+C itself.

- [#138](https://github.com/angelrdavila/muxon/pull/138) [`21f549a`](https://github.com/angelrdavila/muxon/commit/21f549a44a06a876fdf36acd8541a1016993885e) Thanks [@angelrdavila](https://github.com/angelrdavila)! - On Windows, a session that another muxon window is still working in can now be deleted completely. Before, its trace file stayed behind and the session was still listed.

- [#114](https://github.com/angelrdavila/muxon/pull/114) [`c24d4c4`](https://github.com/angelrdavila/muxon/commit/c24d4c423137319cccb5a93bd9961c5cb15a8c17) Thanks [@angelrdavila](https://github.com/angelrdavila)! - In the list of sessions in the desktop app, the hint with the full title now opens to the right of the row. It no longer covers the sessions above it, and it closes when the mouse leaves the row, so you can move up and down the list. Long titles wrap.

- [#129](https://github.com/angelrdavila/muxon/pull/129) [`e504298`](https://github.com/angelrdavila/muxon/commit/e5042989c2a5838089ff137948d24d014e3c8fbf) Thanks [@angelrdavila](https://github.com/angelrdavila)! - `preview` now also finds text that is too small, too pale, covered or drawn on other text, in charts too. A mock-up made of loose files counts as one, so muxon no longer asks for a look at its styles and scripts.

- [#129](https://github.com/angelrdavila/muxon/pull/129) [`e504298`](https://github.com/angelrdavila/muxon/commit/e5042989c2a5838089ff137948d24d014e3c8fbf) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Mock-ups follow the design file of the project instead of an earlier mock-up, keep what the screen can already do, and get their controls tried.

- [#131](https://github.com/angelrdavila/muxon/pull/131) [`ce72aaa`](https://github.com/angelrdavila/muxon/commit/ce72aaa0aa792abe7521d8f3b8cdf9649a26128e) Thanks [@angelrdavila](https://github.com/angelrdavila)! - The release files are built with the newest version of Go. Earlier ones were built with Go 1.26.0, whose standard library has known vulnerabilities, so please update.

- [#129](https://github.com/angelrdavila/muxon/pull/129) [`e504298`](https://github.com/angelrdavila/muxon/commit/e5042989c2a5838089ff137948d24d014e3c8fbf) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Pages no longer crash in the browser tool after muxon read them in recent versions of Chrome.

- [#125](https://github.com/angelrdavila/muxon/pull/125) [`3231c16`](https://github.com/angelrdavila/muxon/commit/3231c16601e0891bbeffaeda021b6345746a6c8f) Thanks [@angelrdavila](https://github.com/angelrdavila)! - On Windows, the desktop app now shows mock-ups in Docs and web pages in Browser. They loaded before, but the space for them stayed empty.

- [#124](https://github.com/angelrdavila/muxon/pull/124) [`0014880`](https://github.com/angelrdavila/muxon/commit/0014880e40584abc0f62a8b505c14c219d9cedde) Thanks [@angelrdavila](https://github.com/angelrdavila)! - In the desktop app, Changes, Files, Docs, Terminal, Browser and Worktrees are now icons at the top right of the window, in place of the **Panel** button. Click one to open it beside the chat, and click it again to close the panel. Ctrl or Cmd+J still closes the panel, and opens it again where you were.

- [#116](https://github.com/angelrdavila/muxon/pull/116) [`79deb18`](https://github.com/angelrdavila/muxon/commit/79deb18090dc1f5913e20d09357d87bafa147f0f) Thanks [@angelrdavila](https://github.com/angelrdavila)! - In the desktop app, **+** beside a project still opens a new session at once, and you can now choose below the prompt box where it works: in the project folder or in a new worktree. The worktree is made when you send the first goal. Before, a new worktree was only in the **…** menu of the project. It now always starts from the last commit, without a question. To take uncommitted changes along, use `muxon --worktree --uncommitted`. A menu in the list of sessions also stays open now when another session starts or ends.

- [#129](https://github.com/angelrdavila/muxon/pull/129) [`e504298`](https://github.com/angelrdavila/muxon/commit/e5042989c2a5838089ff137948d24d014e3c8fbf) Thanks [@angelrdavila](https://github.com/angelrdavila)! - A model that reads a part of a file now learns how long the file is, so it no longer takes the first part for all of it.

- [#118](https://github.com/angelrdavila/muxon/pull/118) [`f473f18`](https://github.com/angelrdavila/muxon/commit/f473f183e41d2925b5a7a38b747f49704e2eece4) Thanks [@angelrdavila](https://github.com/angelrdavila)! - muxon could say that it can't push or open a pull request, although it can run commands. The model is now told that it can use any installed command-line program, such as `git` or `gh`, and to check its tools before it says that something is not possible. It is also told to do work outside the workspace only when you ask for it. Commands still need your approval unless auto mode is on.

- [#141](https://github.com/angelrdavila/muxon/pull/141) [`fd41e16`](https://github.com/angelrdavila/muxon/commit/fd41e16e1b9af73e51d026aece6449ef5164c76e) Thanks [@angelrdavila](https://github.com/angelrdavila)! - In the desktop app, the Documents and Settings buttons at the bottom of the sidebar now put their icon and label at the left edge, lined up with the rest of the sidebar, instead of centring them.

- [#129](https://github.com/angelrdavila/muxon/pull/129) [`e504298`](https://github.com/angelrdavila/muxon/commit/e5042989c2a5838089ff137948d24d014e3c8fbf) Thanks [@angelrdavila](https://github.com/angelrdavila)! - When a goal stops early and you type what to do next, the skills that it used stay loaded, as with "Continue".

- [#128](https://github.com/angelrdavila/muxon/pull/128) [`be4f126`](https://github.com/angelrdavila/muxon/commit/be4f126b73ecf67eb44f20162e17c90ab152b4b6) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Scrolling in a long chat of the desktop app is up to twice as fast, and no longer stops when earlier messages load. Tool output that you opened and answers that you began to type are still there when you scroll back to them.

## 0.5.0

### Minor Changes

- [#101](https://github.com/angelrdavila/muxon/pull/101) [`d6627e8`](https://github.com/angelrdavila/muxon/commit/d6627e86e27da2626c5b83bde45e11bda4a76cd8) Thanks [@angelrdavila](https://github.com/angelrdavila)! - You can show the model a picture, for example a sketch or a screenshot of what you want. In the desktop app, drop pictures on the window or use Add pictures. In the CLI, drop one on the terminal or write its full path in your goal. PNG, JPEG, GIF, WebP, BMP and TIFF work, up to eight for a goal. Your pictures stay with the model while it takes screenshots of its own. If your model can't see pictures, muxon says so.

- [#103](https://github.com/angelrdavila/muxon/pull/103) [`cc38a2d`](https://github.com/angelrdavila/muxon/commit/cc38a2d4f9ec344c6ecfbf921ccc8086811616ed) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Sessions in the desktop app keep working while you look at another one. Open another session, a new one or another project at any time: goals, background programs and the browser go on, and the sidebar shows which sessions work, wait for you or are done. Up to six goals run at once, one in each folder. If another session already works in a folder, the desktop app says which one and does not start a second goal there. The CLI warns you and continues. A session can only be open once.

- [#111](https://github.com/angelrdavila/muxon/pull/111) [`ab25d78`](https://github.com/angelrdavila/muxon/commit/ab25d78c4c853c03176cd9827377afb607cba67d) Thanks [@angelrdavila](https://github.com/angelrdavila)! - The desktop app shows the chat id at the top of the window, with a copy button. Paste it to an agent to give it the context of that chat.

- [#99](https://github.com/angelrdavila/muxon/pull/99) [`dd595ad`](https://github.com/angelrdavila/muxon/commit/dd595adc9a2cc0aee2b11831d5ad6e988ca9e3ac) Thanks [@angelrdavila](https://github.com/angelrdavila)! - What muxon shows you has its own place now. In the desktop app, mock-ups open in a new Docs tab beside the chat instead of the Browser tab, which keeps only the pages that you opened. The model can also show you a Markdown file. After `/design`, `DESIGN.md` opens in Docs, and in the CLI `/preview` opens it in your browser. The open file follows every change. Looking at a document does not make muxon forget the mock-up that you are working on.

- [#102](https://github.com/angelrdavila/muxon/pull/102) [`13df370`](https://github.com/angelrdavila/muxon/commit/13df3702e839a9900e1f24de9f5d3efadebf6f05) Thanks [@angelrdavila](https://github.com/angelrdavila)! - muxon answers right away. It no longer runs your project's whole test suite before it sends your message to the model, which could take minutes and showed nothing in the meantime. The check still runs after a change, and the model fixes what fails. muxon can't know any more which failures are older than the change. If the model says that the ones that are left are not from its change, and a second check shows the same failures, the goal ends as `preexisting_failures` with exit code 3, and muxon says that it did not check this. The setting `[verify] baseline` has no effect any more, and muxon warns if `muxon.toml` still has it.

- [#106](https://github.com/angelrdavila/muxon/pull/106) [`f2b2b74`](https://github.com/angelrdavila/muxon/commit/f2b2b74afb03020c8211becc9c684c6ace730742) Thanks [@angelrdavila](https://github.com/angelrdavila)! - You can paste a copied picture, such as a screenshot, to show it to the model. In the desktop app, press Ctrl+V or Cmd+V in the prompt. In the CLI, type `/paste` or press Alt+V. Ctrl+V works too where your terminal passes it on. Copied picture files work as well. If you copied text, it is pasted as before. Over SSH, muxon can't see your clipboard and says so. On Linux you need `wl-clipboard` or `xclip`.

- [#107](https://github.com/angelrdavila/muxon/pull/107) [`faf5a5d`](https://github.com/angelrdavila/muxon/commit/faf5a5dc92e7d6e9d9f4fde6f8115ced0d10eea8) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Mock-ups get a review before the model is done. muxon looks at the page in a wide and a narrow window, gives the model pictures, and lists text that is cut off, content that sticks out of its box and pages that scroll sideways. The model names the worst faults, fixes them and looks again, up to three times. This also works for other HTML pages that muxon shows, without the review. It needs an installed browser such as Chrome or Edge, and muxon says so if there is none. The model no longer asks you before it opens a page that muxon itself shows.

- [#108](https://github.com/angelrdavila/muxon/pull/108) [`af6bbee`](https://github.com/angelrdavila/muxon/commit/af6bbee64ca75a0d6801e7f40c0b492255948200) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Several sessions can work on one project at the same time. A new session can get a git worktree: a copy of the project on a branch of its own, so the sessions don't touch each other's files. In the desktop app, choose "New session in a worktree…" in the menu of a project, or accept the offer when another session already works there. In the CLI, start `muxon --worktree`. You choose whether your uncommitted changes come along. The chat shows the branch and the folder, and muxon keeps both when you archive or delete the session. With `[worktree] setup` in `muxon.toml`, a command prepares each new worktree, for example by installing dependencies.

### Patch Changes

- [#111](https://github.com/angelrdavila/muxon/pull/111) [`ab25d78`](https://github.com/angelrdavila/muxon/commit/ab25d78c4c853c03176cd9827377afb607cba67d) Thanks [@angelrdavila](https://github.com/angelrdavila)! - In the desktop app, the prompt no longer sits flush against the bottom edge of the window; it has space below it, so it reads like part of the chat.

- [#110](https://github.com/angelrdavila/muxon/pull/110) [`ac0598f`](https://github.com/angelrdavila/muxon/commit/ac0598fd74334b0cd0959bcbb3d36df15ed6ddd9) Thanks [@angelrdavila](https://github.com/angelrdavila)! - muxon recognizes failures that are older than a change more often. Times, temporary folders, random ids and process numbers in the output of a check no longer make an old failure look new, so a goal doesn't use up its budget on failures that it did not cause. A test that fails only now and then can still count as a new failure.

- [#113](https://github.com/angelrdavila/muxon/pull/113) [`383244f`](https://github.com/angelrdavila/muxon/commit/383244f92e331d8a0d3e9044ba37b90fddfadaa8) Thanks [@angelrdavila](https://github.com/angelrdavila)! - muxon sends your request to the model only once. Before, the model got it again after every step, so it could think that you kept asking the same thing, answer it over and over, and go on after the work was done.

- [#97](https://github.com/angelrdavila/muxon/pull/97) [`9a723c1`](https://github.com/angelrdavila/muxon/commit/9a723c1c5ab6a9a74b3ed24313796119f053e179) Thanks [@angelrdavila](https://github.com/angelrdavila)! - The address of a page that muxon shows you has a secret part. It no longer gets into the trace or the log when a provider quotes the conversation in an error. `/picture` works on more Linux systems and in WSL, because it opens a screenshot the way `/preview` opens a page. It also no longer gives your API keys to the program that shows the picture. In the desktop app, the name of a picture is beside its button.

- [#112](https://github.com/angelrdavila/muxon/pull/112) [`bf3b626`](https://github.com/angelrdavila/muxon/commit/bf3b626b0e8082ecab3144334be2e508624e2ebb) Thanks [@angelrdavila](https://github.com/angelrdavila)! - The desktop app shows in the chat that muxon is running your project's checks, and with which command and for how long, so a goal no longer looks finished while they run. The terminal names the command too.

- [#104](https://github.com/angelrdavila/muxon/pull/104) [`890221e`](https://github.com/angelrdavila/muxon/commit/890221ec86dcb5604874b66ac8d9e5a8b1f5f18e) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Scrolling up in a long chat of the desktop app stays smooth. The app now unloads messages that are far from where you read, and loads them again when you scroll back.

- [#111](https://github.com/angelrdavila/muxon/pull/111) [`ab25d78`](https://github.com/angelrdavila/muxon/commit/ab25d78c4c853c03176cd9827377afb607cba67d) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Fixes for Windows: a previewed page with a name Windows cannot spell now says the file is not there instead of showing a broken page; the skills folder reports a clear problem when the skills path is a plain file; and the browser error when a program named in the settings cannot start now says why.

## 0.4.0

### Minor Changes

- [#96](https://github.com/angelrdavila/muxon/pull/96) [`9fac877`](https://github.com/angelrdavila/muxon/commit/9fac8777d638ae6e7356b73fab56afb0a2e7fca6) Thanks [@angelrdavila](https://github.com/angelrdavila)! - The model can take a picture of a web page with the `browser` tool, to check a layout. Only a model that sees pictures gets it. muxon asks the provider about that, and you can set `"vision": true` or `false` for a model in `~/.muxon/catalog.json`. The pictures are saved with the session, and `/picture` opens the latest one. If the server of a model refuses a picture, muxon goes on without pictures.

- [#94](https://github.com/angelrdavila/muxon/pull/94) [`32ce9e7`](https://github.com/angelrdavila/muxon/commit/32ce9e7877ee80b9e68408ed15537afcf2ed2556) Thanks [@angelrdavila](https://github.com/angelrdavila)! - The model can use web pages with the new `browser` tool: open the app that it is building, click, type, and read what the page shows and the errors in its console. It drives a Chromium browser that is already installed, with an empty profile, so none of your sign-ins are there. muxon asks before it opens a site for the first time. What the model types into a page is not shown in the chat. Set `visible = true` under `[browser]` in `~/.muxon/config.toml` to watch, or `path` to choose the browser.
  
  **Upgrade:** Auto mode, `permission = "full"` and `muxon run --yolo` now also let the model use web pages in a browser without asking.

- [#88](https://github.com/angelrdavila/muxon/pull/88) [`8ffa0f5`](https://github.com/angelrdavila/muxon/commit/8ffa0f50a320958242fc6beb798c8a393e0fc574) Thanks [@angelrdavila](https://github.com/angelrdavila)! - muxon knows `DESIGN.md`, the file that says how your project looks. When your project has one, the model is told to read it before it changes something that you see. `/design` lets the model write the file from your code, or update it and keep what you wrote. `[design] file` in `muxon.toml` names another file. This is the first skill that ships with muxon, so the model now has the `skill` tool in every session. `muxon run --no-skills` turns it off.

- [#79](https://github.com/angelrdavila/muxon/pull/79) [`b450bfd`](https://github.com/angelrdavila/muxon/commit/b450bfda6744597bccab9b0cf4864e7e9baaab9e) Thanks [@angelrdavila](https://github.com/angelrdavila)! - The model can read a web address as text with the new `fetch` tool: pages, docs, JSON and raw files. muxon asks before it opens a site for the first time, and you can allow it once, for the session, or turn on auto mode. After it has read something from the web, muxon asks again for every site and command that you have not allowed, also in auto mode.
  
  **Upgrade:** Auto mode, `permission = "full"` and `muxon run --yolo` now also let the model open web addresses without asking. Commands work as before.

- [#84](https://github.com/angelrdavila/muxon/pull/84) [`d2b8e66`](https://github.com/angelrdavila/muxon/commit/d2b8e66478e85b1313d3393b21cfb4e2ab4497c4) Thanks [@angelrdavila](https://github.com/angelrdavila)! - An app or server that the model starts in the background keeps running after the goal, so that you can try it. It stops when you or the model stop it, or when you leave muxon. `/processes` lists what runs, shows its output and stops it, and the footer shows how many run. muxon pauses them while it checks the work. In the desktop app, which is not released yet, each has its own terminal in the Terminal tab.

- [#90](https://github.com/angelrdavila/muxon/pull/90) [`8d7524d`](https://github.com/angelrdavila/muxon/commit/8d7524dac1ce1f32f14beda24ee7bc9663b3647c) Thanks [@angelrdavila](https://github.com/angelrdavila)! - Ask muxon to mock up a screen, and look at it before any real code changes. "Mock up a new settings page" gives you an HTML page in the style of your app. The CLI prints its address, and `/preview` opens it in your browser. Say what to change, and the open page follows. If your project has no `DESIGN.md`, muxon offers once to write it first. Mock-ups are in `.muxon/mockups/`, stay out of your commits, and can be undone. A goal that changes only mock-ups does not run your tests. The model can show any other HTML file of your project the same way.

- [#89](https://github.com/angelrdavila/muxon/pull/89) [`f9071d3`](https://github.com/angelrdavila/muxon/commit/f9071d3611d72e55f1b540fc2eb1fe954014ef40) Thanks [@angelrdavila](https://github.com/angelrdavila)! - muxon can now start a dev server or watcher in the background, read its output, and stop it. It asks before each start, like for other commands.

- [#83](https://github.com/angelrdavila/muxon/pull/83) [`2cf152c`](https://github.com/angelrdavila/muxon/commit/2cf152c55fee05ceba78d68ab855dd03e9d4b959) Thanks [@angelrdavila](https://github.com/angelrdavila)! - When muxon can run commands, it now asks the model to run what it changed before it finishes, read the output, and fix what fails. This works for any kind of project: the model takes the commands from your `AGENTS.md`, README or build files. Its summary says what it ran and what it couldn't check.

- [#81](https://github.com/angelrdavila/muxon/pull/81) [`d91bfc6`](https://github.com/angelrdavila/muxon/commit/d91bfc64c65711dca417821f129f61e8818b725c) Thanks [@angelrdavila](https://github.com/angelrdavila)! - muxon has skills: procedures that the model loads when a task needs one. Put yours in `~/.muxon/skills/<name>/SKILL.md`, or in `.muxon/skills/<name>/SKILL.md` of a project that you trust, with a `description` in the front matter. The model sees the names and descriptions, and loads at most two per goal. muxon tells you when it can't use a file and why. `muxon run --no-skills` turns them off. Without skills nothing changes.

### Patch Changes

- [#71](https://github.com/angelrdavila/muxon/pull/71) [`df92032`](https://github.com/angelrdavila/muxon/commit/df9203272b7aacae5e5c302ebd92d3907958117b) Thanks [@angelrdavila](https://github.com/angelrdavila)! - The database of muxon gets a new column the first time that this version opens it. Older versions can still use it. The desktop app, which is not released yet, can archive sessions so that they leave its list, and restore them. A new goal in an archived session, also with `muxon resume <session-id>`, puts it back in the list.

- [#75](https://github.com/angelrdavila/muxon/pull/75) [`944d804`](https://github.com/angelrdavila/muxon/commit/944d8044e3684656c27bfb1e7f6f8bb6a2b3a78c) Thanks [@angelrdavila](https://github.com/angelrdavila)! - A chat whose session was deleted in the desktop app, which is not released yet, can't go on. The next goal says that the session was deleted and saves nothing, and `/clear` starts a new conversation. A goal that runs at that moment stops at its next step.

- [#67](https://github.com/angelrdavila/muxon/pull/67) [`60aa33d`](https://github.com/angelrdavila/muxon/commit/60aa33d5d4282dcfcea39aac23d62f43b74d819e) Thanks [@angelrdavila](https://github.com/angelrdavila)! - `muxon resume <session-id>` also continues a session whose files `muxon gc` removed, because its conversation is still saved. The desktop app, which is not released yet, lists the sessions of each project, also those made in the CLI, and can continue them or start new ones.

- [#93](https://github.com/angelrdavila/muxon/pull/93) [`67a31c0`](https://github.com/angelrdavila/muxon/commit/67a31c05b959cff6945f81414fea4d2c92f8fe51) Thanks [@angelrdavila](https://github.com/angelrdavila)! - `muxon eval report` without a run id shows the run that started last. Before, it went by the name of the run: a run of `muxon eval run` or one with a chosen `--run-id` could hide newer runs, and two runs in the same second could be mixed up.

- The model can wait for a slow dev server, or load your local page again and again, without being stopped for repeating itself. If a background process was started with a web address, muxon asks before each command in every goal that reads its output. Closing the terminal now also ends what runs in the background. A server that crashes is no longer reported as running for a moment.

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
