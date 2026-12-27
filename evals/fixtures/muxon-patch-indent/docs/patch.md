# patch: SEARCH/REPLACE edits

The model sends one or more `{search, replace}` pairs for one file. `ApplySearchReplace` tries a fixed ladder and stops at the first step that applies every pair:

1. **exact**: each search block occurs exactly once in the file, byte for byte.
2. **whitespace**: like exact, but tolerant of indentation and line endings. See below.
3. **fuzzy**: exactly one region of the file is similar enough.
4. **reject**: the file stays as it was and the error shows nearby lines.

Pairs apply in order, and each one sees the result of the pairs before it.

## The whitespace step

- A pair that still matches exactly once is applied exactly, even when another pair in the same call needs tolerance.
- Otherwise the search block is compared with whole lines of the file, ignoring leading and trailing whitespace on each line, including `\r`. It must match in exactly one place.
- A newline at the end of the search or replace block doesn't count as an extra line.
- A search block with no visible characters never matches.
- Everything outside the matched lines stays the same, byte for byte.
- Replacement lines are moved to the indentation of the code they replace. Take the indentation of the first non-blank search line and of the file line it matched. A replacement line that starts with the former gets the latter instead. Other replacement lines keep their indentation, and blank ones become empty lines.
- Replacement lines use the line ending of the first matched line, or `\n` if it has none. If the last matched line has no line ending, neither does the last replacement line.
- An empty replacement deletes the matched lines.
