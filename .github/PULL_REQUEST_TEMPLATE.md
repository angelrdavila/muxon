## Summary

<!-- What changed, and why? Name the issue if there is one: "Fixes #12". -->

## Checks

- [ ] `go test ./harness/...`, `go vet ./harness/...`, `gofmt`
- [ ] Changeset added (`pnpm changeset`, or `pnpm changeset --empty` for docs-only or internal), or [written by hand](https://github.com/angelrdavila/muxon/blob/main/CONTRIBUTING.md#add-a-changeset)
- [ ] Nothing is hard-coded for one framework, language, model or example (`.agents/rules/general-solutions.mdc`)
- [ ] The CLI and the desktop app still behave the same, or the difference is listed (`.agents/rules/interface-parity.mdc`)
- [ ] Matching doc under `docs/harness-architecture/` updated (if behavior changed)
