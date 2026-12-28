# patch: unified diffs

`ApplyUDiff(content, diff)` applies a unified diff to one file. It returns the new content and how it applied. Models write these diffs by hand, so the parser is tolerant where the meaning is clear and strict where it isn't.

## Reading the diff

- Anything before the first `@@` line is ignored (`diff --git`, `index`, `---`, `+++`).
- A diff has one or more hunks. Each starts with `@@ -start[,count] +start[,count] @@`, and text after the second `@@` is ignored.
- Only the old start line is used, and whether the old count is `0`. Models often get counts wrong, so other counts are never checked.
- An old count of `0` means that the hunk only adds lines, after line `start`. `@@ -0,0 +1,2 @@` adds at the top.
- Inside a hunk, the first character says what a line is: space for context, `-` for removed, `+` for added. A removed line may itself start with `--`.
- An empty line inside a hunk is an empty context line, because editors strip the trailing space. That includes one just before the next `@@`. Empty lines at the end of the diff are ignored.
- Any other line inside a hunk is ignored, such as `\ No newline at end of file`.

## Applying it

- Hunks apply in order. Line numbers in every header refer to the original file, so a hunk moves by the lines that earlier hunks added or removed.
- Context and removed lines must match the file exactly.
- If every hunk matches where its header says, the strategy is `exact`.
- If a hunk doesn't match there, find the place after the previous hunk where its context and removed lines do match. When there is exactly one, apply it there, and the strategy is `fuzzy`. A hunk with nothing to match can't be moved.
- Otherwise the whole diff is rejected, the content is unchanged, and the error names the hunk by number, starting at 1: `hunk 2: ...`.
