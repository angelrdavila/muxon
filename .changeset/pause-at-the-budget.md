---
"muxon": minor
---

A long chat no longer fails with "budget exhausted". When a goal reaches its token or cost limit, the chat pauses, says which limit it was and which setting changes it, and sums up what is left, if the budget has room for that. `/continue` in the CLI, or a new message in the CLI or the desktop app, goes on with a fresh budget. `muxon run` still fails at a limit.

Input that the provider had cached no longer counts toward the token limit, so a goal can run much longer before it reaches it.
