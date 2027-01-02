---
"muxon": patch
---

Trust in a project now holds for every path that leads to its folder, such as a symbolic link or a short Windows name. Before, muxon could call the worktrees of such a project untrusted. On macOS, muxon now also recognizes failures that differ only in the name of a temporary folder as the same.
