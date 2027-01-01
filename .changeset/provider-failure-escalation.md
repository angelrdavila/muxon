---
"muxon": minor
---

Escalate to the stronger model when a provider call fails on the server side (5xx, such as a gateway's `structured_output_failed`), instead of ending the goal with a model error. Refusals and client errors still fail at once, and escalation stays bounded by the usual limits.