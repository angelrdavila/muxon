---
"muxon": minor
---

You can now stop muxon from switching to the stronger model.

- `/escalate` a second time cancels the first. Picking a model with `/model`, connecting a provider or `/clear` cancels it too. Until the goal starts, the footer shows `next goal: <model>`.
- `/escalate off` keeps every goal in the session on the model you chose, also when it is stuck. `/escalate on` allows switching again.
