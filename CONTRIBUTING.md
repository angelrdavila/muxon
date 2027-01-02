# Contributing to muxon

Thanks for helping. Bug reports, fixes, docs and features are all welcome.

- **Found a bug, or have an idea?** [Open an issue](https://github.com/angelrdavila/muxon/issues/new/choose).
- **Found a security problem?** Don't open an issue. See [SECURITY.md](SECURITY.md).
- **Small fix?** Open a pull request right away.
- **New feature, or a change in behavior?** Open an issue first, so that you don't build something that doesn't fit. [docs/product.md](docs/product.md) says what muxon is for.

Everyone here follows the [code of conduct](CODE_OF_CONDUCT.md).

## Set up

You need [Go](https://go.dev/doc/install) 1.26 or newer and Git. Fork the repository, then:

```bash
git clone https://github.com/<you>/muxon.git
cd muxon
go run ./harness/cmd/muxon version
go test ./harness/...
```

The tests need no API key and make no calls to a model. To try muxon with a real one, copy [`.env.example`](.env.example) to `.env` and add a key. Git ignores that file.

On Windows, turn on Developer Mode and run `git config --global core.symlinks true` before you clone, because some folders are symbolic links.

With [Task](https://taskfile.dev/installation/), `task` lists shortcuts for these commands, such as `task build`, `task test` and `task desktop`. `go run ./harness/cmd/muxdev` opens a menu for work on this repo, starting with [evals](evals/README.md#the-loop).

| Path | What is there |
|------|---------------|
| `harness/cmd/muxon` | The CLI: flags, arguments, exit codes. No behavior |
| `harness/internal` | All behavior |
| `harness/desktop` | The desktop app, a Go module of its own. Windows only for now |
| `docs/harness-architecture` | How each part is meant to work |
| `evals` | Checks and tasks that measure models with muxon |

## Make the change

1. Read the document for that part in [docs/harness-architecture](docs/harness-architecture/README.md), and update it if the behavior changes.
2. Solve the general problem. muxon has to work for any project, language, model and system, so don't add a case for the one framework or model that you noticed it with. [The rule](.agents/rules/general-solutions.mdc) has examples.
3. Keep the CLI and the desktop app the same. What both need belongs in `harness/internal/app` or below. [The rule](.agents/rules/interface-parity.mdc) says what may differ.
4. Add a test that fails without your change.
5. Ask in the issue before you add a dependency.

The other rules for Go code are in [`.agents/rules`](.agents/rules).

## Check it

```bash
gofmt -l harness
go vet ./harness/...
go test ./harness/...
```

If you changed `harness/internal/app` or something below it, also run `go test ./...` in `harness/desktop` on Windows. If you have no Windows machine, say so in the pull request.

The tests that start a real browser are skipped, and run before each release. To run them yourself after a change to how muxon uses the browser, set `MUXON_REQUIRE_BROWSER=1`.

CI also runs [golangci-lint](https://golangci-lint.run), and only complains about what your change adds. To see the same, run this in `harness`:

```bash
golangci-lint run --new-from-merge-base origin/main
```

It also checks the format with [gofumpt](https://github.com/mvdan/gofumpt), which is stricter than `gofmt`. `golangci-lint fmt` applies it.

## Add a changeset

Each pull request needs one. It is a small file that becomes the changelog entry. Create `.changeset/<any-name>.md`:

```markdown
---
"muxon": patch
---

`muxon run` no longer stops when the project has no tests.
```

Write it for someone who uses muxon. Use `patch` for a fix and `minor` for something new. If users won't notice the change, such as docs or tests, leave out the text and the `"muxon"` line, and keep the two `---` lines.

If you have Node.js and pnpm, `pnpm install` and then `pnpm changeset` writes the file for you.

## Open the pull request

- Keep it to one change, and say why it is needed.
- The first time, a maintainer has to start the checks for you.
- A maintainer reviews and merges it.

You can use AI tools. You answer for the result, so read and test everything before you send it, and be ready to explain it.

## License

muxon is under the [Apache License 2.0](LICENSE). By sending a contribution, you agree that it is under the same license, and confirm that you have the right to send it. There is nothing to sign.

Don't add code, text or pictures from others unless their license allows it. Name the source and the license in the pull request.
