---
"muxon": patch
---

muxon no longer reports a change as done without checking it:

- In the interactive UI, a task that changed files is now checked even when the model ends with a normal message instead of calling `finish`. If the check fails and the model gives up, the task ends as failed.
- For Node projects, muxon runs the `test` script only if there is one, and otherwise the `build` script.
- When a check fails, the model now sees the end of its output, not just the first error line.
