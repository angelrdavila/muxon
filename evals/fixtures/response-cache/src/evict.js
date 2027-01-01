/** Drops the entries that were used longest ago until at most limit are left. */
export function evict(entries, limit) {
  const extra = entries.size - limit;
  if (extra <= 0) return;
  const byUse = [...entries].sort(([, a], [, b]) => a.usedAt - b.usedAt);
  for (const [key] of byUse.slice(0, extra)) entries.delete(key);
}
