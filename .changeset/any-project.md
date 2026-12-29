---
"muxon": minor
---

muxon works in more kinds of projects, instead of mostly Go, Node and Python:

- **Projects muxon doesn't recognize:** `muxon run` now does the work instead of refusing to start. If it changed files and knows no command to check them, it ends as `unverified` with exit code 3. In a chat, the model looks up the project's own check command and you approve it.
- **Fewer wrong guesses:** muxon no longer runs `pytest` or `make test` in projects that don't have them, and it uses the package manager that `package.json` names. Quotes in `--verify-cmd` work.
- **Repo map:** it lists functions and types in any language. Before, it was empty for anything but Go.
- **Failed checks:** the model also sees the first errors of a long output, whatever tool wrote them.
- **Test files:** edits to tests are noticed in any language, such as `FooTest.java` or `user_spec.rb`. Correct it with `[verify] test_files` in `muxon.toml`.
- **Folders:** `build`, `dist` and `target` are searchable unless your `.gitignore` lists them. `.gitignore` files in subfolders count too, and `!vendor/` in `.muxonignore` shows a hidden folder.
- **Providers:** `/providers` lists every provider, including OpenAI, Anthropic and your own from `catalog.json`. A provider there can set `responses_models` or `"api": "openai_responses"` for models that need OpenAI's Responses API.
