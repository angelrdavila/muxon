import { readFileSync, renameSync, writeFileSync } from "node:fs";

const VERSION = 1;

/** Reads the entries of a cache file into a map from key to entry. */
export function readEntries(file) {
  let content;
  try {
    content = JSON.parse(readFileSync(file, "utf8"));
  } catch {
    return new Map();
  }
  if (content?.version !== VERSION) return new Map();
  return new Map(Object.entries(content.entries));
}

export function writeEntries(file, entries) {
  const temporary = `${file}.tmp`;
  const content = { version: VERSION, entries: Object.fromEntries(entries) };
  writeFileSync(temporary, `${JSON.stringify(content, null, 1)}\n`);
  renameSync(temporary, file);
}
