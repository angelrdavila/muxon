---
"muxon": minor
---

Incognito chats: muxon keeps nothing of them. In the desktop app, click **Incognito** below "Open a project". In the CLI, run `muxon --incognito`. The chat has no project and works in a temporary folder. When you close it, the conversation, its history and the folder are deleted, and muxon asks first if there are files in it. Messages still go to the model provider, and changes outside that folder stay.
