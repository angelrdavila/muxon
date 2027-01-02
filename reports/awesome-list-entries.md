# Awesome list entries for muxon

Drafts only. Nothing has been submitted. Checked against each list's rules on 2027-01-01.

Before each submission: pull the list again, confirm muxon is still absent, and recheck where the entry goes. Update the star count for list 1.

---

## 1. bradAGI/awesome-cli-coding-agents

**How:** pull request against `README.md`
**Where:** Terminal-native coding agents → Open Source, at the end, after `agentty` (sorted by stars)
**PR title:** Add muxon to Open Source

**Entry:**

```md
- **[muxon](https://github.com/angelrdavila/muxon)** `⭐ 0` — Go terminal coding agent designed around small open models: repairs malformed tool calls, keeps context tight, and runs the project's check when it finds one, and marks the work unverified when it doesn't. Works with Anthropic, OpenAI, OpenRouter, DeepInfra, Ollama and llama.cpp; TUI and headless modes, with token and dollar cost per session. Linux, macOS, Windows. Apache-2.0.
```

**PR body:**

```md
Adds muxon, an open-source terminal coding agent written in Go. I'm the author.

- Terminal interface: interactive TUI (`muxon`) and headless (`muxon run -p "..."`)
- Reads and edits code, and runs the project's check itself when it finds one
- Active, with release binaries for Linux, macOS and Windows

It is a new project, so I placed it at the end of the section by star count.
```

---

## 2. slavakurilyak/awesome-ai-agents

**How:** [project submission issue](https://github.com/slavakurilyak/awesome-ai-agents/issues/new?template=project-submission.yml), which the maintainer prefers for founders
**Title:** Project submission: muxon

| Field | Answer |
|---|---|
| Project name | muxon |
| Public source repository | https://github.com/angelrdavila/muxon |
| Recent substantive commit | https://github.com/angelrdavila/muxon/commit/2dde06c1416926f54dfd1ebf1b1e75880f482b4a |
| AI disclosure | AI was used |
| AI disclosure harness | Claude Code (desktop app) |
| AI disclosure model | claude-opus-5-6 (change it if your app shows another model) |
| Suggested category | CLI |
| Founder submission | Tick |
| Current project maintainer | Tick |
| Public evidence for maintainers | https://github.com/angelrdavila/muxon/blob/main/LICENSE or leave empty |

**What does it do?**

```text
muxon is an open-source coding agent for the terminal. You describe a change, and it searches the project, edits files, and runs the project's check when it finds one. In a chat it asks you to approve a check when it can't detect one. In a non-interactive run without a check, it says the work is unverified.

It is for developers who want to use one agent with different models, including small open models on their own machine. It repairs malformed tool calls, keeps the context small, and shows tokens and dollars for each session. It works with Anthropic, OpenAI, OpenRouter, DeepInfra, Ollama and llama.cpp.
```

**Evidence and how to try it:**

```text
Install: download a release from https://github.com/angelrdavila/muxon/releases/latest
Or, with Go 1.26 or newer:
go install github.com/angelrdavila/muxon/harness/cmd/muxon@latest

Run `muxon` in a project, connect a model with /providers (Ollama needs no key), and ask for a change such as "fix the failing test".

User guide: https://github.com/angelrdavila/muxon/blob/main/docs/guide.md
How verification works: https://github.com/angelrdavila/muxon/blob/main/docs/harness-architecture/verifier.md
Eval results: https://github.com/angelrdavila/muxon#eval-results

Note: this is a new project (first public in December 2026) with little usage history.
```

---

## 3. Jenqyang/Awesome-AI-Agents

**How:** pull request against `README.md`
**Where:** Applications → Autonomous Agent Task Solver Projects, at the end
**PR title:** Add muxon to Autonomous Agent Task Solver Projects

**Entry:**

```md
- [muxon](https://github.com/angelrdavila/muxon) - Apache-2.0 terminal coding agent in Go for hosted and local models. Repairs malformed tool calls from small models and runs the project's check when it finds one, marking the work unverified when it doesn't. ![GitHub Repo stars](https://img.shields.io/github/stars/angelrdavila/muxon?style=social)
```

**PR body** (fill in their template; tick "Add new resource entry", the target section, and all quality checks):

```md
## Summary

Adds muxon, an Apache-2.0 terminal coding agent written in Go. I'm the author.

## Evidence

- User guide: https://github.com/angelrdavila/muxon/blob/main/docs/guide.md
- Verification design: https://github.com/angelrdavila/muxon/blob/main/docs/harness-architecture/verifier.md
- Eval results: https://github.com/angelrdavila/muxon#eval-results

The agent runs entirely on the user's machine and needs no muxon account or service. With Ollama or llama.cpp it works without any hosted API. A separate paid server for companies exists, but nothing in this repository depends on it.
```

Paste the entry under "Proposed entry line" too.

---

## 4. walkinglabs/awesome-harness-engineering

**How:** pull request against `README.md`
**Where:** Runtimes, Harnesses & Reference Implementations → Coding-Agent Harnesses, at the end, after `Synaps`
**PR title:** Add muxon to Coding-Agent Harnesses

**Entry:**

```md
- [muxon](https://github.com/angelrdavila/muxon) - Apache-2.0 Go harness that treats verification as the harness's job: when the model calls `finish` on a changed workspace, the harness, not the model, runs the project's check if it finds one, returns a short failure bundle, and otherwise labels the result unverified. Per-model capability profiles set the tool protocol, edit format and context size.
```

**PR body** (their template; tick the checklist):

```md
## Summary

- Adds muxon, an open-source coding-agent harness, to Coding-Agent Harnesses

## Affiliation disclosure

I created and maintain muxon. The entry links directly to its Apache-2.0 source repository.

## Notes

The harness angle is the `finish` gate and the capability profiles. The design is documented in the repository:

- https://github.com/angelrdavila/muxon/blob/main/docs/harness-architecture/verifier.md
- https://github.com/angelrdavila/muxon/blob/main/docs/harness-architecture/README.md
```

---

## 5. ai-boost/awesome-harness-engineering

**How:** pull request against `README.md`
**Where:** Reference Implementations, at the end of the main list, before "Tutorials & Educational"
**PR title:** Add muxon to Reference Implementations

**Entry:**

```md
- [muxon](https://github.com/angelrdavila/muxon) — Go coding-agent harness designed for the weakest model it supports, on the premise that a loop which survives shaky tool calls and short context also works for stronger models. Worth reading for its `finish` gate: the harness, not the model, runs the project's check, flags edits to tests or verify config, and labels work unverified when it finds no check to run.
```

**PR body:**

```md
Adds muxon to Reference Implementations. I'm the author.

It addresses two harness problems: verification (who decides that work is done) and tool-call reliability on small models. Both patterns apply to any model or vendor. The verifier design, including how it handles a project with no detectable check, is written up here: https://github.com/angelrdavila/muxon/blob/main/docs/harness-architecture/verifier.md
```

---

## 6. ai-for-developers/awesome-ai-coding-tools

**How:** pull request against `README.md`
**Where:** Coding Agents, at the end of the section
**PR title:** Add muxon to Coding Agents

**Entry:**

```md
- **[muxon](https://github.com/angelrdavila/muxon)** – Free, open-source terminal coding agent that works with hosted and local models, runs your project's check when it finds one, says when work is unverified, and shows the cost of each session.
```

**PR body** (their template; tick the checklist):

```md
## 🚀 Summary

Adds muxon, a free, open-source (Apache-2.0) terminal coding agent, to Coding Agents. I'm the author.

## 📌 Why is this tool awesome?

It is designed so that small and local models can do useful coding work: it repairs malformed tool calls, keeps the context small, and runs the project's check when it finds one, or says the work is unverified.

## 🔗 Link

https://github.com/angelrdavila/muxon

## 📝 Additional context

Runs on Linux, macOS and Windows. Works with Anthropic, OpenAI, OpenRouter, DeepInfra, Ollama and llama.cpp.
```
