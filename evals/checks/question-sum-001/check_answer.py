import pathlib
import sys

path = pathlib.Path("answer.txt")
if not path.is_file():
    print("answer.txt is missing or is not a regular file", file=sys.stderr)
    sys.exit(1)

# Permit a conventional final newline, but no extra tokens or padding.
if path.read_bytes() not in (b"5", b"5\n", b"5\r\n"):
    print("answer.txt must contain only the answer, 5", file=sys.stderr)
    sys.exit(1)
