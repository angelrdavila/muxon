---
"muxon": minor
---

After a failed test, the model now sees the test output and not only the name of the test. A tool call that muxon can't read gets one more try instead of ending the session, and chats with such a call are saved completely.

For work on muxon itself, `muxdev evals check` tests one section of muxon at a time, `evals show` prints everything a trial did, and `evals compare` says if a change helped.
