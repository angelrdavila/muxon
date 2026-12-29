---
"muxon": patch
---

Stopping muxon while the model is replying or a tool is running now ends as cancelled, with exit code 130. It used to be reported as a model error or a failed tool.
