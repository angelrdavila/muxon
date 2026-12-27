# Workspace files

Tools never touch the disk directly. They go through `workspace.Workspace`, which resolves paths and tracks what the model has seen and what the harness has changed.

## Stale edits

The workspace remembers the content of each file as the model last knew it. That is the content it last read or last wrote, whichever came later. `CheckFresh` compares that with the disk before every edit:

- They match, or the model has never read or written the file: the edit may go ahead.
- They differ, because the user or another program changed the file: `file changed since you read it`, plus the lines to read again when a range is known.
- The file is gone: the edit may go ahead and create it.

## Changed

`Changed` reports whether the harness's own writes left any file different from how it was before the harness first wrote it. `finish` uses it to decide whether verification must run, so a wrong `false` lets unverified work through.

- Reading never changes the answer, before or after an edit.
- A file that the user changed and the harness never wrote doesn't count.
- If the user changes a file before the harness first writes it, the user's version is the starting point.
- Writing the starting content back makes the file unchanged again.
- A file that the harness created counts as changed.

## Paths

Different tools may name one file in different ways, such as `dir/a.txt`, `./dir/a.txt` and `dir//a.txt`. Every spelling that `Resolve` accepts for one file shares one record.
