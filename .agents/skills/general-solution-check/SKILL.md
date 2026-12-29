---
name: general-solution-check
description: Use to audit the muxon code base for hard-coded behavior, before designing a muxon feature or bug fix, and when reviewing a muxon diff or PR. Finds behavior that works only for one framework, language, model, provider, project or example. Also use when a request comes with one concrete failing case ("my Next.js app doesn't work"), even if nobody mentions hard-coding.
---

# General solution check

The rule is `.agents/rules/general-solutions.mdc`. Read it first. This skill is how to apply it.

## When designing

1. Write the reported case in one line, then the general problem behind it in one line.
2. Look up how at least two other harnesses handle the general problem. Start with `docs/harness-architecture/oss-comparison.md`.
3. Prefer, in this order: a general tool the model uses, an instruction in the system rules, a setting the project supplies, a capability profile field. Special-case code in the harness is not on the list.
4. Test the idea on paper with three unlike projects, for example a Python service, a Go CLI and a web app. If one needs its own branch, start again.

## When reviewing

Read the added lines of the diff, without tests and fixtures:

```bash
git diff origin/main... -- harness ':!*_test.go' ':!harness/testdata'
```

Look for:

- string literals that name a framework, library, model, vendor, file, port or command
- `switch` statements, maps and lists whose entries are examples of something open-ended
- text matching on the output of someone else's program
- prompt text that mentions a language, framework or eval task

For each hit, ask: **what happens for the case that is not listed?**

| Answer | Verdict |
|--------|---------|
| It works the same way | Fine |
| It falls back to a sensible default, and the user can override it | Fine, if it is data and documented |
| It is an adapter or a safety limit | Fine |
| The feature silently does nothing, or needs a code change | Hard-coded. Redesign it |

Report each problem with `file:line`, the case that breaks, and the general design to use instead. Do not suggest adding more entries to the list.

## When auditing the whole code base

Change nothing. The result is a ranked list of findings.

1. List the open branches, pull requests and worktrees (`gh pr list`, `git worktree list`). The same mistake is often in work that is about to land, and somebody may already be fixing a finding.
2. Go through every package in `harness/internal` and `harness/cmd`, and through `harness/internal/assets` and `evals`. Search for candidates:

```bash
cd harness
# lists and maps of names
grep -rnE 'map\[string\](bool|string)\{|\[\]string\{"' --include='*.go' --exclude='*_test.go' internal cmd
# decisions made on file names, addresses and program output
grep -rnE '(HasSuffix|HasPrefix|Contains|EqualFold)\([^)]*"|case "' --include='*.go' --exclude='*_test.go' internal cmd
grep -rnE 'regexp\.MustCompile|filepath\.Join\([^)]*"[A-Za-z.]+"\)' --include='*.go' --exclude='*_test.go' internal cmd
# languages, tools and vendors in prompts and code
grep -rniE '\b(npm|pytest|cargo|next\.?js|vite|django|react|go test|go\.mod)\b' internal cmd --exclude='*_test.go'
```

3. Read each hit in context and ask the question from the table above. Follow the value to where it is used: a list matters when it decides whether something runs, is hidden, is blocked or is offered.
4. **Prove it.** Write a throwaway test that runs the function on unlike inputs: Java, C#, Ruby, Elixir, a project in a subfolder, a made-up language, a provider only in `catalog.json`. Delete the test afterwards. A finding without a failing input is a suspicion, and the report must say so.
5. Look at what the tests and evals cover. If they all use one language, they can't show that others are broken. That is a finding too.
6. Rank by harm: stops the work, gives a wrong or silently empty result, gives less help, cosmetic. For each, give `file:line`, the input that breaks, and the general design. End with what you checked and found fine.

Known and accepted, so don't report them again unless they got worse: verify command detection (`verifier/resolve.go`), test-file naming (`verifier/gaming.go`), symbol patterns (`index/symbols.go`), default ignored folders (`security/ignore.go`), the secret deny list, and the provider adapters. Each works, or can be corrected in config, for cases it doesn't list. Check that this is still true.

## Example

- **Reported:** muxon said a Next.js app was done, but it didn't run.
- **Wrong:** after the build, muxon starts the dev server if the script is `next`, `vite`, `astro` or `nuxt`, and requests `/`. Django, Rails, a CLI and every other project get nothing.
- **Right:** general `shell` and `process` tools, a system rule to run what changed before finishing, and the commands from the project's `AGENTS.md`, README or build files.
