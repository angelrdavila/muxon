import json
import os
from pathlib import Path

VERSION = 3


def save(folder, seq, projections):
    path = _path(folder)
    content = {
        "version": VERSION,
        "seq": seq,
        "state": {projection.name: projection.state() for projection in projections},
    }
    temporary = path.with_suffix(".tmp")
    temporary.write_text(json.dumps(content, ensure_ascii=False, indent=1), encoding="utf-8")
    os.replace(temporary, path)


def load(folder, last_seq, projections):
    """Restore the projections and return the seq that they are at.

    Without a snapshot that fits this version and log, nothing changes and the
    result is 0.
    """
    path = _path(folder)
    if not path.exists():
        return 0
    try:
        content = json.loads(path.read_text(encoding="utf-8"))
    except ValueError:
        return 0
    if content.get("version") != VERSION or content["seq"] > last_seq:
        return 0
    for projection in projections:
        projection.restore(content["state"][projection.name])
    return content["seq"]


def _path(folder):
    return Path(folder) / "snapshot.json"
