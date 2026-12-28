# patch

Change a file that already exists. The model sends an edit in the format its capability profile names (`edit_format`): a **unified diff** or **SEARCH/REPLACE blocks**. The model only ever sees one of the two schemas. Format decision: [ADR-004](../adrs.md#adr-004--edit-formats-and-apply-ladder).

| | |
|--|--|
| **Args** | `udiff`: unified diff. `search_replace`: path plus one or more `{search, replace}` pairs. The tool schema names both keys, and an edit without `search` text is rejected with an example. |
| **Limit** | One file per call |
| **Permission** | edit |

Malformed edits are the top risk for small models, so the harness tries a fixed ladder and stops at the first step that applies cleanly:

1. **Exact.** Every hunk of a diff matches at the line its header names; for SEARCH/REPLACE, each search block occurs exactly once.
2. **Whitespace-tolerant.** SEARCH/REPLACE only. Whole lines match when they differ just in indentation or line endings, in exactly one place. Everything outside the matched lines stays byte for byte the same, and the new lines take the indentation and line endings of the code they replace.
3. **Fuzzy locate.** For a diff, a hunk whose line number is wrong moves to the one later place where its context and removed lines match exactly. For SEARCH/REPLACE, find the block by similarity. Applied only if there is **exactly one** match; ambiguous matches are never applied.
4. **Reject.** The file stays as it was. The error names the failing hunk and shows the actual current lines nearest to where it expected to match, so the repair turn has what it needs.

A diff may have several hunks. Models often get line counts wrong, so the counts in hunk headers are ignored, apart from an old count of `0`, which marks a hunk that only adds lines. An empty line inside a hunk counts as empty context, because editors strip the trailing space.

A patch on a file the user changed since the model last read it is rejected before the ladder ("file changed since you read it"). See [tool runtime](../tool-runtime.md#files).

The tool returns the path, a short diff stat, and which ladder step applied. Observability records `apply_strategy` per call, and the eval reports `percent_cases_well_formed` (applied at step 1–2) separately from fuzzy applies, so tolerance does not hide a model that cannot write edits.

## Comparison

| Harness | What it does | Closer to |
|---------|--------------|-----------|
| **muxon** | Unified diff or SEARCH/REPLACE, picked per model. One file. Exact, then whitespace-tolerant, then unique fuzzy match, then a targeted reject. |  |
| **OpenCode** | Search-replace and whole-file edits are both common. |  |
| **Aider** | Several edit formats chosen per model, with flexible matching when a hunk does not apply exactly. | closest |
| **Ante** | Edits are whatever tools the profile exposes. |  |
| **Pi** | Patch or write, depending on the tool pack. |  |
| **Goose** | A developer extension edits files. The format is not fixed. |  |
