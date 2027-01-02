---
"muxon": minor
---

You can save passwords and tokens that the model uses by name without seeing them, with `muxon secrets add <name>` or under Settings > Secrets in the desktop app. The values are only in the keychain of your system. muxon asks before a command gets one, also in auto mode, gives it to that command alone, and hides the value in what programs print, in what goes to the provider and in what it stores. A command that gets a secret can still do anything with it, so allow only those that you trust. A project's `.env` can no longer set `MUXON_HOME`.
