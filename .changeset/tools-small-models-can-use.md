---
"muxon": minor
---

Fix three tools that small models could not use: name the `search` and `replace` keys in the patch tool schema, allow `list` while editing, default it to the project root, and expand its glob, and search without ripgrep when it is not installed. A search of a single file now applies the secret-file deny list.
