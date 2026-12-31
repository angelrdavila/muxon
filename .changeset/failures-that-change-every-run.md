---
"muxon": patch
---

muxon recognizes failures that are older than a change more often. Times, temporary folders, random ids and process numbers in the output of a check no longer make an old failure look new, so a goal doesn't use up its budget on failures that it did not cause. A test that fails only now and then can still count as a new failure.
