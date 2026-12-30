---
"muxon": minor
---

muxon knows `DESIGN.md`, the file that says how your project looks. When your project has one, the model is told to read it before it changes something that you see. `/design` lets the model write the file from your code, or update it and keep what you wrote. `[design] file` in `muxon.toml` names another file. This is the first skill that ships with muxon, so the model now has the `skill` tool in every session. `muxon run --no-skills` turns it off.
