---
"muxon": minor
---

muxon now starts your web app before it reports a task as done. After the tests or build pass, it runs the `dev` script of a Next.js, Vite, Astro or Nuxt project on a free port and requests the home page. If the server crashes, returns a server error or doesn't answer, the model gets the server's output and keeps working.

This runs when muxon picks the check command itself. Set `startup = false` under `[verify]` in `muxon.toml` to turn it off, or `true` to also run it with your own command.
