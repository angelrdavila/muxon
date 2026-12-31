---
"muxon": minor
---

muxon can now set up llama.cpp as a local provider. It finds `llama-server` on your PATH, or downloads the latest release build for your system into `~/.muxon/llamacpp/`. You can pull a model from a Hugging Face link, start the server, and register it as a provider so muxon can use it for coding.