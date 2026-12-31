# Documents

The files that a project keeps for the user: mock-ups, plans, reports and anything else that the model showed or the user added. All sessions of the project share them, also those in [worktrees](./desktop-plan.md#step-42--worktrees-start). The code is in `internal/app` (`documents.go`, `library.go`), and both interfaces only draw what it returns.

## What is on the list

- Every file that the model shows with [preview](./tools/preview.md), of any type. The list has one entry for each file of a project, however often it was shown.
- Files that the user adds. They have to be in the folder of the project or in one of its worktrees.
- Files that sessions showed before muxon had this list. They are found once for each project, in the saved conversations.

Nothing else. Files that the model only writes, such as code or changesets, don't fill the list. The list is in `$MUXON_HOME/muxon.sqlite`. It has the path, the name and the folder of each document, and not its content.

A file whose copy is gone everywhere stays on the list and says so.

## Folders and names

Folders and names are only for the list. Renaming a document, or moving it to a folder, changes no file of the project. Removing a folder keeps its documents, and removing a document keeps its file. Mock-ups are the exception, because muxon owns them.

## Mock-ups

Git ignores [mock-ups](./tools/preview.md#mock-ups), so one that was made in a worktree would never reach the project. muxon therefore keeps them in a folder of its own, `$MUXON_HOME/documents/<project>-<hash>/`, and each session works on a copy in its workspace.

- Before and after each goal, the copy of the session and the one of the project are made the same. The one that changed since the last time wins.
- If both changed, both stay. The older one gets a number at the end of its name.
- Deleting a mock-up, in the list or in a session, deletes it for the whole project. muxon keeps the files for 30 days in `removed/`, in the same folder.
- When all mock-ups of a workspace are gone at once, as after `git clean -x`, nothing was deleted on purpose, and they come back.

## Opening one

| Type | In the desktop app | In a browser |
|------|--------------------|--------------|
| HTML | The page | The page |
| Markdown | Drawn like the chat | A page |
| Word (`.docx`) | Its text, tables and pictures as a page | The same |
| PDF | A viewer with pages and zoom | Its own program |
| Pictures, sound, video, text | A page | The same page |
| Anything else | Its name, "Open in its default app" and "Show in folder" | Its own program |

The type comes from the content first and then from the name, so a file that no list knows still opens. The page of a Word file leaves out comments, headers and footers.

"Its own program" starts what the system has for the file. muxon does not do that for a file that would run, such as a script or an installer.

All pages come from [one server](./tools/preview.md#the-page) for the whole program. It runs only while a page is open, and ends with muxon.

## Making a PDF or a Word file

Markdown and text become a PDF or a Word file. HTML, Word files and pictures become a PDF. The model does it with the tool [export](./tools/export.md), and the user in the menu of a document or with `muxon docs export`.

## Where it is

| | Desktop app | CLI |
|--|-------------|-----|
| Documents of this project | Docs tab beside the chat | `/docs` in a session, `muxon docs` |
| Documents of all projects | "Documents" in the sidebar | `muxon docs --all` |
| Search | Field above the list | `muxon docs <text>` |
| Open | Click it | `/docs <number or name>`, `muxon docs open` |
| Add, rename, move, remove, export | Buttons and menus | `muxon docs add`, `rename`, `move`, `remove`, `export` |
| Folders | Buttons and menus | `muxon docs folder` |

A mock-up that the user opens in a session is the one that [the next goal is about](./context-engine.md#mock-up-in-work). One that is opened in the list of all projects belongs to no session and changes nothing for the model.

## Comparison

| Harness | What it does | Closer to |
|---------|--------------|-----------|
| **muxon** | One list for each project and one for all, with folders that change no files. Any type of file. Mock-ups are shared by all sessions and stay out of the repository. |  |
| **Open Design** | One local server for all projects, and files in the app's own folder. | closest |
| **Claude Code** (desktop) | Opens HTML, PDF and video files of a session in the app. |  |
| **VS Code** (Live Preview) | One server for each project folder, for HTML. No list. |  |
