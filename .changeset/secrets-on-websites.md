---
"muxon": minor
---

The model can sign in on websites with your secrets without seeing them. Say for which websites a secret is, with `muxon secrets add <name> --site https://shop.example` or under Settings > Secrets in the desktop app. Before the model types one into a page, muxon checks that the field really belongs to one of these sites and asks you, also in auto mode. It hides the value in what the model sees of the page, and takes no screenshot while the page shows it. The website gets the real value, so allow only those that you trust.
