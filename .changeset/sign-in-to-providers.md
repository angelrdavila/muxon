---
"muxon": minor
---

You can sign in to a provider in the browser instead of pasting a key. "Sign in with ChatGPT" uses your ChatGPT plan for OpenAI models, and "Sign in with OpenRouter" gives muxon a key of its own. Run `muxon auth login openai`, open `/providers`, or use the settings of the desktop app. `muxon auth logout` signs you out again. Pasted keys work as before.

OpenRouter is now one of the providers that muxon ships. In `catalog.json`, the new `sign_in` setting adds a sign-in for any provider that uses standard OAuth.
