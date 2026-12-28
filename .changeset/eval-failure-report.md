---
"muxon": minor
---

`muxon eval basket` now ends with a report that groups failed runs by cause, and saves it as `report.txt`. `--area edit` (or `search`, `planning`, `verify`) runs only the tasks that test that part of muxon.

Eval traces now record each tool call's arguments, output and time, the cost of each model call, and where the run stopped. Traces of normal sessions still leave out arguments and output.
