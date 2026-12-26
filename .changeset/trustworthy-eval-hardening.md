---
"muxon": minor
---

`muxon eval` gains `validate`, which checks each task against its reference and wrong solutions, and `readiness`, which probes the container runtime used for grading. `eval basket --live --grading-image <image>` requires a pinned container for grading before any model is called. `eval compare` accepts `--left-arm`, `--right-arm` and `--confirm`. Results without a `run.json` header stay readable but can't be confirmed.

File tools now reject paths that leave the workspace through a symlink, and `patch` accepts only the edit format set for the model.

**Upgrade:** with a session cost budget set, `muxon` stops before calling a model that has no input or output price. Add its prices to the model manifest, or set `free: true` if it costs nothing.
