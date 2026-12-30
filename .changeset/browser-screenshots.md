---
"muxon": minor
---

The model can take a picture of a web page with the `browser` tool, to check a layout, also of its own mock-ups. Only a model that sees pictures gets it. muxon asks the provider about that, and you can set `"vision": true` or `false` for a model in `~/.muxon/catalog.json`. The pictures are saved with the session, and `/picture` opens the last one. If the server of a model refuses a picture, muxon goes on without pictures.
