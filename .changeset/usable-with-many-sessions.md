---
"muxon": minor
---

Your computer stays usable while several sessions run tests and builds. Commands that muxon's agents run now have a lower priority than muxon itself and your other programs, so windows keep reacting. When nothing else needs the processor, they are as fast as before.

At most two long commands now run at once, in all muxon windows and terminals together. Long means that a command may take more than two minutes, as a check of the work does by default. Others wait for their turn, the chat says so, and the wait does not count toward their time limit.
