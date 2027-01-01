import json
from pathlib import Path

from stockroom.errors import BrokenLog
from stockroom.events import types
from stockroom.events.types import Event


class EventLog:
    """The file ``events.jsonl``. Lines are only ever added."""

    def __init__(self, folder):
        self.path = Path(folder) / "events.jsonl"
        self._events = self._read()

    def _read(self):
        if not self.path.exists():
            return []
        events = []
        with self.path.open(encoding="utf-8") as file:
            for number, line in enumerate(file, start=1):
                if line.strip():
                    events.append(self._parse(number, line, len(events) + 1))
        return events

    def _parse(self, number, line, seq):
        try:
            raw = json.loads(line)
            event = Event(raw["seq"], raw["at"], raw["type"], raw["data"])
        except (ValueError, KeyError, TypeError) as error:
            raise BrokenLog(f"{self.path.name}:{number}: not an event") from error
        if event.seq != seq:
            raise BrokenLog(f"{self.path.name}:{number}: event {event.seq}, expected {seq}")
        if event.type not in types.ALL:
            raise BrokenLog(f"{self.path.name}:{number}: unknown event type {event.type!r}")
        return event

    @property
    def last_seq(self):
        return len(self._events)

    def after(self, seq):
        return self._events[seq:]

    def append(self, at, type, data):
        event = Event(self.last_seq + 1, at, type, data)
        line = json.dumps({"seq": event.seq, "at": at, "type": type, "data": data}, ensure_ascii=False)
        with self.path.open("a", encoding="utf-8", newline="\n") as file:
            file.write(line + "\n")
        self._events.append(event)
        return event
