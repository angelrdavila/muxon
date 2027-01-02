---
"muxon": minor
---

muxon can now check a change with only the tests that it affects. Set `affected_command` under `[verify]` in `muxon.toml`, with `{base}` for the commit to compare with or `{files}` for the changed files, or approve the command that the model finds in your project. Such a goal ends as `affected_tests_passed`.

A test suite that takes longer than `timeout` no longer ends the goal as failed. The model picks the tests that cover its change, and muxon runs those and tells you which and why. The goal then ends as `picked_tests_passed`, which does not count as verified: `muxon run` exits with 3. muxon remembers for a week that the suite is too slow.

**Upgrade:** When a check times out twice and no tests can be picked, `muxon run` now ends as `unverified` with exit code 3, not as `verify_timeout` with exit code 1.
