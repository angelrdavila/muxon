---
"muxon": minor
---

Models without a profile, such as those of a local server, now get the context window that their server states in its list of models, up to 131,072 tokens. Before, muxon assumed 32,768 for all of them. Long sessions with such a model can now use more tokens per call. Set `context_window` in `catalog.json` to choose the size yourself.
