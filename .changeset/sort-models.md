---
"muxon": minor
---

The model picker can now sort the models of all providers by name or by token cost. In the desktop app, choose the order below the providers. In the CLI, press Ctrl+S in the picker. `muxon models list --sort cost` prints the same order. By cost, the lowest price for input tokens comes first, models without a known price come last, and models that need a key stay below the others.
