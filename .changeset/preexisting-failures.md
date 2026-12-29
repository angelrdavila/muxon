---
"muxon": minor
---

muxon can finish in a project whose tests were already failing. Before, it kept working until it ran out of rounds and reported a failure, even if its change was right.

If the check fails only as it did before the change, and the goal wasn't to fix it, muxon now ends as `preexisting_failures` with exit code 3. It never calls such a change verified. New failures still have to be fixed.
