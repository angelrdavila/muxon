---
"muxon": minor
---

The model can read a web address as text with the new `fetch` tool: pages, docs, JSON and raw files. muxon asks before it opens a site for the first time, and you can allow it once, for the session, or turn on auto mode. After it has read something from the web, muxon asks again for every site and command that you have not allowed, also in auto mode.

**Upgrade:** Auto mode, `permission = "full"` and `muxon run --yolo` now also let the model open web addresses without asking. Commands work as before.
