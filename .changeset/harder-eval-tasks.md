---
"muxon": minor
---

The 15 one-line eval tasks are replaced by 10 harder ones: five real muxon bugs, a root-cause hunt, a spec to implement, a refactor, a concurrency change and a feature in a long file. Results from the old tasks can't be compared with new runs.

`muxon eval validate` now also checks `verify_cmd`: it must fail on the untouched fixture and pass on the reference solution.
