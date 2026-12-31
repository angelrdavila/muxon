# Agent instructions

This repository is the **muxon** monorepo. The free, open-source harness is the Go module under `harness/` (`muxon` CLI). Before implementing behavior, read the matching doc under `docs/harness-architecture/` and the [implementation plan](docs/harness-architecture/implementation-plan.md).

## No hard-coding

muxon is a general harness. It must work for any project, language, framework, model and operating system.

- A reported failure is one case of a problem. Solve the general problem, never only that case.
- Do not branch on the name of a framework, library, model, provider or project in harness logic, and do not shape code or prompts around one example, test or eval.
- Give the model general tools, and let the project (`AGENTS.md`, build files, `muxon.toml`) or the capability profile supply the specifics. Check how other harnesses do it before you design something new.
- A list of known cases may only be a shortcut. What is not on it must still work, never stop muxon and never fail silently. Test that with a case no list mentions.
- Do not ship a shortcut for a few popular cases. If the general version is too big, say so and ask first.

Read [`.agents/rules/general-solutions.mdc`](.agents/rules/general-solutions.mdc) before you design a feature or a fix. It lists the exceptions. Use the `general-solution-check` skill to review a diff or to audit the whole code base.

## CLI and desktop app

The CLI and the desktop app are two interfaces to one harness, and must behave the same.

- Behavior goes in `harness/internal/app` or below. `cmd/muxon`, `internal/ui` and `harness/desktop` only read input, call it and draw the result.
- Connect a new ability to both in the same PR, or add it to [Differences from the CLI](docs/harness-architecture/desktop-plan.md#differences-from-the-cli). Never copy logic from one interface to the other.
- After a change to `internal/app` or below, run `go test ./...` in `harness` and in `harness/desktop`.

Read [`.agents/rules/interface-parity.mdc`](.agents/rules/interface-parity.mdc) before you change something a user can see. Use the `interface-parity-check` skill to review a diff or to audit both interfaces.

## Pull requests

Every PR follows [docs/RELEASING.md](docs/RELEASING.md) ("Every pull request"): run the tests and vet, and add a changeset per user-visible change (`pnpm changeset`, or `pnpm changeset --empty` for docs-only or internal PRs). The `changeset.yml` check refuses a PR without one.

## Go code

Follow project rules in `.agents/rules/`:

| Rule | Topic |
|------|--------|
| `muxon-context.mdc` | Layout, deps, specs (always on) |
| `general-solutions.mdc` | General mechanisms, no hard-coded cases (always on) |
| `interface-parity.mdc` | Same behavior in the CLI and the desktop app |
| `go-format-and-naming.mdc` | Naming, packages, receivers |
| `go-errors-context-concurrency.mdc` | Errors, `context`, goroutines, slog |
| `go-documentation.mdc` | Godoc only — no inline narration |
| `go-project-structure.mdc` | `internal/` boundaries, interfaces |
| `go-cli-muxon.mdc` | Thin `cmd/muxon` + Cobra |
| `go-testing.mdc` | Tests, `testdata`, replay |

## Agent skills (`.agents/skills/`)

Tier 1 skills are vendored in-repo. Invoke with `/skill-name` or let Agent attach them when relevant. See [`.agents/skills/README.md`](.agents/skills/README.md) for the list and update commands.

| Source | Skills |
|--------|--------|
| [spf13/go-skills](https://github.com/spf13/go-skills) | `cobra-viper`, `go`, `go-spec-reviewer`, `go-release` |
| This repo | `general-solution-check`, `interface-parity-check` |
| [cxuu/golang-skills](https://github.com/cxuu/golang-skills) | `go-code-review`, `go-linting`, `go-context`, `go-concurrency`, `go-error-handling`, `go-logging`, `go-testing` |

If a skill conflicts with `.agents/rules/` or `docs/harness-architecture/`, **follow the project rules and specs**.

External references: [Effective Go](https://go.dev/doc/effective_go), [Go Code Review Comments](https://go.dev/wiki/CodeReviewComments), [Go module layout](https://go.dev/doc/modules/layout).

## Git worktrees

Put worktrees inside the repo, under `.claude/worktrees/` (ignored by git), never beside the repo. From the root of the main checkout: `git worktree add .claude/worktrees/<name> -b <branch> origin/main`. Remove yours with `git worktree remove` when you are done.

## Tool config layout

`.agents/` is the single source of truth. Each tool's directory symlinks back to it:

| Path | Target |
|------|--------|
| `.cursor/rules`, `.claude/rules`, `.opencode/rules` | `.agents/rules` |
| `.cursor/skills`, `.claude/skills`, `.opencode/skills` | `.agents/skills` |
| `AGENT.md` | `AGENTS.md` |

`CLAUDE.md` imports this file. Edit `.agents/` and `AGENTS.md`, never the links. On Windows, enable Developer Mode and run `git config core.symlinks true` before cloning so the links check out as real symlinks.
