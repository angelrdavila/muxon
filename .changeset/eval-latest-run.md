---
"muxon": patch
---

`muxon eval report` without a run id shows the run that started last. Before, it went by the name of the run: a run of `muxon eval run` or one with a chosen `--run-id` could hide newer runs, and two runs in the same second could be mixed up.
