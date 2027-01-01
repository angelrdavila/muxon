# Events

`events.jsonl` holds one event per line: `seq`, `at`, `type`, `data`. Lines are only ever added. Old logs must keep loading, so no event type may start to need a field that older logs don't have.

Starting the app replays the log. A shop that was restarted shows the same numbers as one that kept running.

## Snapshots

Replaying a long log takes time, so `save_snapshot` writes the state of every projection to `snapshot.json`. The next start reads it and replays only the events after it.

A snapshot is a shortcut, never a source. It has a `version`, and a snapshot of another version is ignored: the app replays the whole log instead. Raise `VERSION` in `events/snapshot.py` whenever the saved state changes, or the way it is worked out.
