---
"muxon": minor
---

The model can use web pages with the new `browser` tool: open the app that it is building, click, type, and read what the page shows and the errors in its console. It drives a Chromium browser that is already installed, with an empty profile, so none of your sign-ins are there. muxon asks before it opens a site for the first time. What the model types into a page is not shown in the chat. Set `visible = true` under `[browser]` in `~/.muxon/config.toml` to watch, or `path` to choose the browser.

**Upgrade:** Auto mode, `permission = "full"` and `muxon run --yolo` now also let the model use web pages in a browser without asking.
