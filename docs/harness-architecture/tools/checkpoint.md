# checkpoint

Undo the latest file changes. The harness saves files before a tool changes them, so the model only lists and restores.

| | |
|--|--|
| **Args** | action (`list`, `restore`) |
| **Limit** | The last 20 checkpoints are kept for the session. |
| **Permission** | `list` is read-only. `restore` is edit, and off in benchmark mode. |

One checkpoint covers one tool round, so several calls in one reply are undone together. `restore`, and `/undo` in the TUI, put the newest checkpoint back and remove it. Repeating them steps further back, also after `muxon resume`.

If somebody else changed one of the files after muxon did, nothing is restored and the files are named. After `/undo`, the model is told which files went back.

The versions that undo replaces or removes are kept in `.muxon/sessions/<id>/snapshots/undone/`. A file that a command seemed to create can be one that the user wrote or moved in meanwhile.

## Storage

- **Edit tools.** `write`, `patch` and `delete` copy the files they are about to change to `.muxon/sessions/<id>/snapshots/cp/<n>/`. `checkpoint.json` there lists each path with its state before and after. If the copy fails, the edit does not happen.
- **Commands.** A command can change any file, so the harness snapshots the workspace before each `shell` call and `process` start. The snapshot is a git tree in a private repository, `.muxon/shadow/git`, with its own index. It works in a folder that is not a git repository, keeps exact bytes whatever `.gitattributes` says, and never touches the user's repository. The earlier versions of the changed files then go into the checkpoint.
- **What can't be restored.** Files that `.gitignore` excludes are not in the snapshot, except for [mock-ups](./preview.md#mock-ups), nor are files that git can't read. Sockets and Windows junctions are left alone. Without git, or when a snapshot takes over a minute, no file that a command changed is. Undo restores the rest and names these files. It leaves folders that a command created, now empty.

`muxon gc` removes snapshots older than 14 days. The session base (`refs/muxon/sessions/<id>/base`) is taken at start in a git repository, including a dirty tree.

Restore only changes local files. It does not undo anything a command did elsewhere, such as on a server.

## Comparison

| Harness | What it does | Closer to |
|---------|--------------|-----------|
| **muxon** | File copies per tool round, plus a private git snapshot before commands. The last 20 are kept. User history is untouched. Restore is local. |  |
| **OpenCode** | Sessions can be resumed. Workspace undo is lighter. |  |
| **Aider** | Git history is the undo path. | closest |
| **Ante** | The daemon keeps the turn. Workspace checkpoints are not the core. |  |
| **Pi** | An extension can snapshot. |  |
| **Goose** | Session state is kept. File undo is not the product. |  |
