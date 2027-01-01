---
"muxon": patch
---

`muxon models probe` now asks the provider for the model by the provider's own name. Before, it sent muxon's id for the model, which most providers do not know, and saved that as the name.
