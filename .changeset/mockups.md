---
"muxon": minor
---

Ask muxon to mock up a screen, and look at it before any real code changes. "Mock up a new settings page" gives you an HTML page in the style of your app. The CLI prints its address, and `/preview` opens it in your browser. Say what to change, and the open page follows. If your project has no `DESIGN.md`, muxon offers once to write it first. Mock-ups are in `.muxon/mockups/`, stay out of your commits, and can be undone. A goal that changes only mock-ups does not run your tests. The model can show any other HTML file of your project the same way.
