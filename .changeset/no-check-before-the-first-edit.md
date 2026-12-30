---
"muxon": minor
---

muxon answers right away. It no longer runs your project's whole test suite before it sends your message to the model, which could take minutes and showed nothing in the meantime. The check still runs after a change, and the model fixes what fails. muxon can't know any more which failures are older than the change. If the model says that the ones that are left are not from its change, and a second check shows the same failures, the goal ends as `preexisting_failures` with exit code 3, and muxon says that it did not check this. The setting `[verify] baseline` has no effect any more, and muxon warns if `muxon.toml` still has it.
