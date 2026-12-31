---
"muxon": minor
---

Mock-ups, reports and other files that the model shows you now belong to the project, and all its sessions share them. The Docs tab of the desktop app lists them and opens them inside the app: web pages, Markdown, Word, PDF, pictures, sound, video and text. The new "Documents" button in the sidebar shows those of all projects. You can search them, add files of your own, rename them and sort them into folders without moving a file in your project. In the terminal, `/docs` and `muxon docs` do the same.

- The model can show a file of any type, and can make Word and PDF files. You can export a document yourself, too.
- Mock-ups from a worktree are no longer lost with it. muxon keeps them in `~/.muxon/documents/` and gives each session a copy.
- All pages now come from one small server on your computer instead of one for each session. It runs only while a page is open and ends with muxon.
