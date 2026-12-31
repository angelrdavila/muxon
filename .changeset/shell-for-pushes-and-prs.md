---
"muxon": patch
---

muxon could say that it can't push or open a pull request, although it can run commands. The model is now told that it can use any installed command-line program, such as `git` or `gh`, and to check its tools before it says that something is not possible. It is also told to do work outside the workspace only when you ask for it. Commands still need your approval unless auto mode is on.
