# repo-map

Return a map of symbols in the repo: file, name, and line. It is built from the tree, not by pasting source into the prompt. The model uses it to decide what to `search` or `read`.

| | |
|--|--|
| **Args** | optional path filter |
| **Limit** | Fits in the context budget. Ranked by relevance to the task, not alphabetical dump. |
| **Permission** | read-only |

Names are found by pattern in any language, so an unusual style can be missed. A text file without names is listed by path only.

The map skips ignored, bulk, and secret paths, and muxon's own `.muxon/` folder. The tool updates it when files change: `.muxon/index/repomap.json` keeps the time, size and symbols of each file, and muxon reads only files that are new or whose time or size is different. The prompt also carries a copy, fixed when the goal starts, so that edits don't clear the provider's prompt cache.

## Comparison

| Harness | What it does | Closer to |
|---------|--------------|-----------|
| **muxon** | A ranked symbol map, always on. The model still reads the bodies it edits. |  |
| **OpenCode** | LSP and file tools, without Aider’s map as the index. |  |
| **Aider** | The repo map is how the agent orients before editing. | closest |
| **Ante** | A profile can skip it. |  |
| **Pi** | Indexing is an extension if you add one. |  |
| **Goose** | An extension can index the repo. |  |
