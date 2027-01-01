from datetime import datetime, timedelta, timezone


class SystemClock:
    def now(self):
        return datetime.now(timezone.utc)


class FixedClock:
    """A clock for tests. It stands still until it is moved."""

    def __init__(self, at="2026-03-02T09:00:00+00:00"):
        self._at = datetime.fromisoformat(at)

    def now(self):
        return self._at

    def advance(self, **delta):
        self._at += timedelta(**delta)


def stamp(moment):
    return moment.astimezone(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
