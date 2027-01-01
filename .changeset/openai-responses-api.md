---
"muxon": minor
---

OpenAI with an API key now uses the Responses API, as the ChatGPT sign-in already did, because some models can't call tools without it. New connections start with GPT-6.2 Sol, and GPT-6.3 Astra takes over when it is stuck. An `openai` provider with your own `base_url` still uses Chat Completions.

**Upgrade:** muxon no longer ships `gpt-5`. If your `catalog.json` names it under `worker` or `escalated`, choose another model.
