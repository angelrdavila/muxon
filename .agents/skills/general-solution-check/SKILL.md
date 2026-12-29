---
name: general-solution-check
description: Use before designing a muxon feature or bug fix, and when reviewing a muxon diff or PR, to find behavior hard-coded for one framework, language, model, provider, project or example. Also use when a request comes with one concrete failing case ("my Next.js app doesn't work"), even if nobody mentions hard-coding.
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

## Example

- **Reported:** muxon said a Next.js app was done, but it didn't run.
- **Wrong:** after the build, muxon starts the dev server if the script is `next`, `vite`, `astro` or `nuxt`, and requests `/`. Django, Rails, a CLI and every other project get nothing.
- **Right:** general `shell` and `process` tools, a system rule to run what changed before finishing, and the commands from the project's `AGENTS.md`, README or build files.
