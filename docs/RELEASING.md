# Releasing

> **While this repository is private**, `ci.yml` and `security.yml` skip their jobs on a pull
> request, because runners cost money there. Start `ci.yml` from the Actions tab, or run the tests
> yourself, before merging, the Release PR included. Both run on their own once the repository is
> public. `eval.yml` is always started by hand.

`muxon` is one Go binary (`harness/cmd/muxon`) shipped as archives for Linux, macOS and Windows,
versioned with [changesets](https://github.com/changesets/changesets). The version lives in the
root `package.json`, which exists only for the release tooling; nothing is published to npm
(`"private": true`). goreleaser stamps it into the binary (`muxon version`).

## Every pull request

1. Make the change. Run `go test ./harness/...`, `go vet ./harness/...` and `gofmt`.
2. `pnpm install` once, then `pnpm changeset`: pick `muxon`, pick the bump, write the note **as a
   user reads it** ("`muxon run` accepts `--budget-usd`", not "refactor director loop"). One
   changeset per user-visible change; a PR can have several. Docs-only or internal PRs:
   `pnpm changeset --empty`.
3. If the change needs anything from the user at upgrade time (a moved `~/.muxon` file, a flag that
   changed meaning, a config key renamed, a trace schema bump), add an `**Upgrade:**` line to the
   changeset. It ends up in the changelog and the GitHub release.
4. `changeset.yml` refuses a PR without a changeset. `ci.yml` tests and builds on all three
   platforms.

Dependabot's PRs pass without a changeset. If an update has to reach users, such as a security fix,
add a `patch` changeset to its branch before merging. Without one it waits for the next release.

## Versions (before 1.0)

- **patch**: fixes, small improvements, dependency updates, anything with no new flag or setting.
- **minor**: new commands, new flags or config keys, changed defaults, changes to session or trace
  files on disk, anything a user would call "new".
- **major**: reserved for 1.0. Until then, breaking changes are minor and say so in `**Upgrade:**`.

## Cutting a release

1. Merging to `main` runs `version.yml`, which keeps a **"Release"** pull request open. It bumps
   the version, writes `CHANGELOG.md` from the pending changesets and deletes them. Review it like
   any PR: is the changelog readable, are upgrade notes present.
2. Merge. `version.yml` runs `pnpm release:tag`, which pushes two tags on the same commit: `vX.Y.Z`
   and `harness/vX.Y.Z`. Go needs the second one to find the release, because the module is in a
   subfolder. From then on `go install` offers the version, also when `release.yml` fails, and Go
   refuses a tag that was moved, so fix a bad release with a new version.
   `release.yml` runs for the first tag. It runs the tests with a real browser, which run
   nowhere else, and publishes nothing when one fails. It checks the tag matches `package.json`,
   builds the archives with goreleaser (`.goreleaser.yml`), attests them
   (`gh attestation verify <archive> --owner angelrdavila`), and publishes the GitHub release
   with the archives and `checksums.txt`. The release notes are the changelog section
   (`scripts/release-notes.mjs`; maintainers' "Thanks @…!" credits are dropped, outside
   contributors' stay). While this repository is private the attestation is skipped, because GitHub
   does not offer it there; it starts on its own once the repository is public.
3. Download one archive and check `muxon version` prints the new version.

A manual run of `release.yml` (`workflow_dispatch`) runs the tests with a real browser, builds a
goreleaser snapshot and publishes nothing. Start one before you merge the Release PR, to find a
failure before the version tag exists.

If a job of `release.yml` fails because of the machine and not the code, such as a browser that the
system killed, run `gh run rerun <run> --failed`. That keeps the tag and the version.

By hand, without the workflow: run `pnpm release:version` on a branch `changeset-release/<name>`, merge
its pull request, then run `pnpm release:tag` on `main`.

## Pre-releases

`pnpm changeset pre enter beta` on `main` (or a release branch); every release is then
`X.Y.Z-beta.N` and goreleaser marks the GitHub release as a pre-release (`prerelease: auto`).
`pnpm changeset pre exit` before the final release.

## Hotfixes

Branch from the tag (`git switch -c hotfix/1.2.1 v1.2.0`), cherry-pick the fix with its
changeset, `pnpm release:version`, commit, `pnpm release:tag`. Merge the branch back into `main`
so the changelog and version stay ahead.

## Setup (once per repository)

Repository settings live outside the code, so this list is the record of them; change it with the
setting.

- `secrets.RELEASE_TOKEN`: a fine-grained PAT of `angelrdavila` with `contents: write` and
  `pull-requests: write` on this repository. It is required because tags pushed with the default
  `GITHUB_TOKEN` do not trigger `release.yml`. changesets/action (the Release PR)
  and `pnpm release:tag` use it. `release.yml` itself publishes with `GITHUB_TOKEN`. No workflow
  that runs for a pull request may use it, and none may use `pull_request_target`.
- Settings → Actions → General:
  - "Workflow permissions": **Read repository contents**, and "Allow GitHub Actions to create and
    approve pull requests" **off**. Every workflow declares its own `permissions:`.
- Settings → Rules → ruleset `main`: changes only through a pull request, no force push, no
  deletion, and the `changeset` and `ci` checks have to pass. `ci` stands for every job of `ci.yml`.
  It asks for no approval, because nobody can approve their own PR and only `angelrdavila` can
  merge. Ask for one when there is a second maintainer.
- Settings → Rules → ruleset `version tags` (`v*` and `harness/v*`): only an admin can create, move or
  delete one, so only the release flow makes version tags.
- Settings → Advanced Security: Dependabot alerts and security updates **on**.

## Making the repository public

Check first what becomes visible with it: every branch and pull request, the Actions logs, and the
e-mail addresses in the commits. Then change it under Settings → General, and right after that turn
on what GitHub offers only there:

- Settings → Advanced Security: **private vulnerability reporting**, which
  [SECURITY.md](../SECURITY.md) and the [code of conduct](../CODE_OF_CONDUCT.md) link to, and
  **secret scanning** with **push protection**.
- Settings → Actions → General: approval for **all external contributors** before a workflow runs on
  a pull request from a fork.
- Start `ci.yml` and `security.yml` once from the Actions tab and check that they pass.
