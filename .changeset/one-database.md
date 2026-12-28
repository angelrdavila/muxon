---
"muxon": minor
---

muxon now keeps the chat history of all your projects in one database, `~/.muxon/muxon.sqlite` (or `muxon.sqlite` in `MUXON_HOME`), instead of one file per project. You can run muxon in several projects at once. Existing `.muxon/muxon.sqlite` files in your projects stay where they are, and muxon no longer reads or writes them.
