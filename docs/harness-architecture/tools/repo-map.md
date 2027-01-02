# repo-map

Return a map of symbols in the repo: file, name, and line. It is built from the tree, not by pasting source into the prompt. The model uses it to decide what to `search` or `read`.

| | |
|--|--|
| **Args** | optional path filter |
| **Limit** | 16,000 bytes, the most important files first. The copy in the prompt gets its [share of the window](../context-engine.md#small-windows) and is also ranked for the goal. |
| **Permission** | read-only |

Names are found by pattern in any language, so an unusual style can be missed. A text file without names is listed by path only.

The map skips ignored, bulk, and secret paths, and muxon's own `.muxon/` folder. The tool updates it when files change: `.muxon/index/repomap.json` keeps the time, size, symbols and used names of each file, and muxon reads only files that are new or whose time or size is different. The prompt also carries a copy, fixed when the goal starts, so that edits don't clear the provider's prompt cache.

## Format

One line per file, such as `lib/order.rb: Order:1 total:12`, with each name and its line number. A map that fits is complete. Otherwise it has two parts:

1. **An outline of the folders**, so that nothing disappears without a trace. It starts with the top level, opens folders level by level while they fit, and names the files where room is left. A closed folder shows how many text files are below it. If not even the top level fits, the folders with the best files are shown and the others are counted.
2. **The best files**, each with its eight best symbols and the number of the others. If every file gets a line, the best files get more symbols.

The outline may take a quarter of the space. What one part leaves goes to the other. The last line says how many files have no line of their own and that `repo-map` with a path, `list` and `search` show more.

## Ranking

The idea comes from [Aider's repo map](https://aider.chat/docs/repomap.html): a graph of files and a PageRank. muxon finds definitions and uses by pattern instead of with a parser per language, so it also works for languages nobody thought of.

- **Uses.** Every identifier in a file counts as a use if another file defines it. The cache has them as hashes of four bytes, at most 2000 per file. Documents have no uses.
- **Weight of a name.** One over the square root of the files that use it, and over the number of files that define it. A name of several words, such as `loadCache`, counts 30 times as much as one like `load`, because that may just be a word in a comment.
- **Goal.** Words of the goal are looked up in paths and symbols, also in other forms ("pagination" and `paginate`). The fewer files have a word, the more it counts. A path or file name in the goal counts three times as much. 90% of the start ranks go to the files that match and 10% to all, and files pass on 70% of their rank.
- **Symbols of a file.** Those that match the goal come first, then those that other files use most.

The tool knows no goal, so it ranks by use only, also within a path.

## Comparison

| Harness | What it does | Closer to |
|---------|--------------|-----------|
| **muxon** | A ranked symbol map, always on. The model still reads the bodies it edits. |  |
| **OpenCode** | LSP and file tools, without Aider’s map as the index. |  |
| **Aider** | The repo map is how the agent orients before editing. | closest |
| **Ante** | A profile can skip it. |  |
| **Pi** | Indexing is an extension if you add one. |  |
| **Goose** | An extension can index the repo. |  |
