# Evals: research and plan

How to test muxon with real models without paying for the whole set each time. Researched 2026-12-28. How to use the result: [evals/README.md](../../evals/README.md).

## What others do

- **Test one part from a saved conversation.** Zed's edit evals start from recorded messages and grade only the edit that follows ([source](https://github.com/zed-industries/zed/blob/main/crates/agent/src/tools/evals/edit_file.rs)).
- **Use layers.** Cline, OpenHands and Anthropic describe cheap checks that run often and full tasks that run rarely ([Cline](https://github.com/cline/cline/blob/main/evals/README.md), [OpenHands](https://github.com/OpenHands/software-agent-sdk/tree/main/tests/integration), [Anthropic](https://www.anthropic.com/engineering/demystifying-evals-for-ai-agents)).
- **Grade with code where possible.** It is free and gives the same answer every time.
- **Replay recordings only for code.** A recording can test a parser. It can't test a new prompt, because the model would have answered differently ([source](https://arxiv.org/abs/2608.08239)).

Some of these pages were read as summaries, not in full.

## How much one run proves

Little. Repeated runs of the same agent on SWE-bench Verified differ by 2.2 to 6.0 points ([source](https://arxiv.org/html/2602.07150v2)), and machine resources alone moved Terminal-Bench 2.0 by 6 points ([source](https://www.anthropic.com/engineering/infrastructure-noise)).

Our own simulation of paired before-and-after runs, for an 80% chance to see a real gain:

| Real gain | Pairs needed |
|---|---|
| 30 points | about 40 |
| 20 points | about 60 |
| 10 points | 150 to 200 |

So one section with three trials finds breakage and large gains, not small ones. That is why `evals compare` can answer CAN'T TELL.

We found no study showing that scores on parts predict scores on full tasks. Full tasks stay the final test.

## What is cheapest

1. Free tests with scripted replies, for everything that is muxon's own code.
2. Small checks on a cheap model: a few calls instead of a full session.
3. Full tasks only after a section improves.

Batch prices are half for Claude ([source](https://platform.claude.com/docs/en/about-claude/pricing)), but a batch can't answer a session that waits for each reply, so muxon doesn't use them.

## The plan, and what it changed

| Problem | Fix |
|---|---|
| Only full tasks could be run | 28 small checks in seven sections, with `evals check` |
| Before-and-after comparison refused normal runs | `evals compare` pairs identical checks and says if luck explains the gap |
| `rerun` repeated only failures, which looks like progress | `rerun --all` repeats everything |
| Logs didn't show what the model was sent or thought | `calls.jsonl` for each trial, and `evals show` |
| Results were lost with the worktree | They are kept in `~/.muxon/eval` |
| Evals wrote to the user's own chat history | Each trial has its own database |
| Trials at the same time could overspend, and could stop early on expensive models | One count of money for the whole run, checked before each call |
| Trying a setting needed a matrix file | `--set` and `--off` |

The audit also found bugs in muxon that made models look worse than they are:

- After a failed test, the model saw only the test's name, or `[build failed]`, not the error text.
- A tool call that couldn't be read ended the session. It now gets one more try, like a missing tool call.
- A tool call with invalid JSON lost its row in the chat database.

No paid run was made for this work. Checks were proved with scripted replies: each one passes with a right reply and fails with a wrong one. How hard they are for each model is still unknown until the first real run.
