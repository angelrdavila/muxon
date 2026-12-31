# export

Make a PDF or a Word file from a file of the project.

| | |
|--|--|
| **Args** | `path` of the file, `to`: the new file, which ends in `.pdf` or `.docx` |
| **Limit** | Markdown and text become either of them. HTML, pictures and Word files become a PDF. One minute. |
| **Permission** | edit, like [write](./write.md). Undo covers the new file. |

A model can only write text, so it writes a document as Markdown and turns it into a file for other people with this tool. [preview](./preview.md) then shows the result to the user and puts it on the list of [documents](../documents.md).

- **Word.** muxon writes the file itself (`internal/docx`), without another program. It has headings, lists, tables, links, code, quotes and pictures as Word knows them, so the user can go on working with it.
- **PDF.** The installed [browser](./browser.md#which-browser) prints the page that `preview` would show. It is invisible, has an empty profile and can't reach other computers. The styles of a page can set the size of the paper. Without a browser the tool says so.
- **Pictures** have to be in the folder of the document or below, as in `preview`.
- **A file that is there already** is only replaced if this goal made or read it. Otherwise the model has to give another name, or delete the old file first if the user wants it replaced.
- **In evals** the tool is not offered, because each tool changes the prompt.

The user can do the same without the model: "Export as…" in the menu of a document in the desktop app, and `muxon docs export` in the CLI.

## Comparison

| Harness | What it does | Closer to |
|---------|--------------|-----------|
| **muxon** | One tool for PDF and Word files, from what the model can write well. |  |
| **OpenCode** | No tool for it. The model needs a program such as Pandoc and its shell. |  |
| **Aider** | No tool for it. |  |
| **Ante** | Not a core tool. |  |
| **Pi** | An extension can add one. |  |
| **Goose** | An extension reads and writes Office files. | closest |
