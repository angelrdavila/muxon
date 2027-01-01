---
"muxon": minor
---

Models without a profile, such as those of a local server, now get native tool calls when they can make them. muxon tries that once per session with one small request, and falls back to asking in two steps. Set `tool_protocol` in `catalog.json` to skip the trial.

When a server fails a call because the reply is not the JSON it asked for, muxon now retries with a looser format instead of sending the same request again. Such a failure no longer turns off pictures for a model that already got some.
