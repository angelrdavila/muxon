---
"muxon": minor
---

Run models on your own computer with llama.cpp, free and without a key. Give muxon a link to a GGUF model, such as its page on Hugging Face, and it installs llama.cpp, downloads the model and connects to it. You can also use a model file or a folder that you already have, or a model server that is already running. Use `/providers llamacpp <link>` in a chat, `muxon models add <link>` in a terminal, or the llama.cpp page in the settings of the desktop app. If a page has several versions of a model, muxon shows their sizes and lets you pick one.

`muxon models local` lists what you added, and `muxon models remove` takes it back. muxon deletes only files that it downloaded. To use your own build of llama.cpp, set `path` under `[llamacpp]` in `~/.muxon/config.toml`.
