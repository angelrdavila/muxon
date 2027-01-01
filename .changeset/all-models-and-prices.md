---
"muxon": minor
---

The model picker in the CLI and the desktop app now shows the models of all providers and what they cost, also for providers that have no key yet. Picking a model of another provider connects it, or asks for its key first. `muxon models list --all` prints the same list, and `muxon run --model provider/model` uses any model in it. Before, you saw the models of the provider in use, and a price only for the few models that muxon ships.

muxon reads models and prices from the providers themselves. What they do not say comes from models.dev, a public catalog that muxon downloads at most once a day. Set `catalog = "off"` under `[models]` in `~/.muxon/config.toml` to turn that off.
