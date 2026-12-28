---
"muxon": patch
---

Editing a file no longer clears the model's prompt cache. The symbol list in the system prompt is now built once per goal, and it leaves out muxon's own `.muxon/` folder.
