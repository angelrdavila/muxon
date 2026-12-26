---
"muxon": minor
---

`muxon` can now use Claude models. Set `ANTHROPIC_API_KEY`, then pass `--model claude-opus-5-6`, `claude-sonnet-5-6` or `claude-haiku-5-5`. Custom providers in `catalog.json` can set `api: anthropic_messages`.

A model's `max_output_tokens` now sets its output limit for each call and is used in budget estimates. Before, every model was limited to 4,096.
