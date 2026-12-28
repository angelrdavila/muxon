# Storage, memory, and sync

Research on where muxon should keep sessions and memory, on the laptop and on a company's muxon-server. Written 2026-12-28. Sections marked **proposal** are not decided.

## Recommendation

1. **One SQLite database per machine**, at `~/.muxon/muxon.sqlite`, in WAL mode. It holds the history of every project.
2. **Full-text search first, but it isn't enough alone.** SQLite's built-in FTS5 is fast and needs no model. In [our recall test](#recall-test) it found every answer that shared words with the question, and 1 of 10 that were reworded. Test whether models get around that by searching again before adding embeddings.
3. **Memory is short distilled notes that point at code**, not raw chat pasted into the prompt. The harness checks the code a note cites before using the note.
4. **The server shares approved team notes, not chats.** Transcripts stay on the laptop.
5. **Sync is a small protocol of our own over HTTP**: an outbox on the laptop and a cursor from the server. No sync engine.

## What other agents do

| Agent | Sessions | Memory |
|-------|----------|--------|
| OpenCode | Moved from many small files to [one SQLite file](https://learnopencode.com/en/changelog/v1.2.0) in 1.2.0 | Not checked |
| Codex CLI | JSONL files, with a SQLite state database beside them | [Two background phases](https://raw.githubusercontent.com/openai/codex/main/codex-rs/memories/README.md): extract from idle sessions, then consolidate into files under `~/.codex/memories/`. Ranked by use, and unused notes age out. |
| Claude Code | Not checked | [Markdown per git repository](https://code.claude.com/docs/en/memory.md), shared by its worktrees. Only a capped index loads at start. |
| GitHub Copilot | Hosted | [Facts per repository, shared with its collaborators](https://docs.github.com/en/copilot/concepts/agents/copilot-memory). Each cites code. They expire, and need write access to create. |

All four keep session or memory state in one per-user or hosted place, not in a database per project folder. Copilot is the closest match for team memory. GitHub [reports](https://github.blog/ai-and-ml/github-copilot/building-an-agentic-memory-system-for-github-copilot/) a 90% pull request merge rate with memory against 83% without. That is the vendor's own test.

## What the evidence says about memory

**Bad memory is worse than none.** [VibeMemBench](https://arxiv.org/html/2609.23570) ran 111 real repository tasks with and without memory:

- Four existing memory systems were at or below the no-memory baseline in 11 of 12 pairings.
- Verified, distilled notes gained 0 to 4.5 points. Every confidence interval crossed zero, and the tasks were picked because memory had helped on them.
- Irrelevant notes cost 0.7 to 3.4 points on three models.
- The same note helped weaker solvers more.

It tested no 9B model, so the effect on our smallest models is unknown.

**Text search is a strong start.**

- On LongMemEval, one [vendor's ablation](https://arxiv.org/html/2608.29606v1) scored hybrid search at 95.2%, embeddings alone at 94.0%, and text search alone at 93.4%. These were single runs.
- [Another study](https://arxiv.org/html/2605.15184v1) found grep ahead of vectors for every agent and model when results were put straight in the prompt. The lead shrank or reversed in some other setups.
- Another [vendor's test](https://github.com/rohitg00/agentmemory/blob/main/docs/benchmarks/2026-10-28-retrieval-evaluation.md) had ranked text search (BM25) finding all the evidence 84.7% of the time, against 72.1% for grep.

These measure recall over conversations, not coding results.

## What we measured

On the user's Windows machine, with the driver muxon already uses (`modernc.org/sqlite` 1.60.1) and synthetic data:

| Test | Result |
|------|--------|
| 8 connections, 200 writes each, current settings plus a 5 s wait | 1,269 of 1,600 writes failed |
| Same, WAL only | 1,476 of 1,600 failed |
| Same, WAL and `BEGIN IMMEDIATE` | 0 failed, 0.2 s in total |
| Ranked text search over 100,000 messages | under 1 ms for typical words, 68 ms for a very common one |
| Vector search, 384 dimensions, 50,000 rows | 81 ms, not counting the time to embed the query |

**WAL alone does not make a shared file safe.** muxon reads the next sequence number and then writes. A transaction that starts as a reader fails at once if another process wrote in between. Write transactions must begin as `IMMEDIATE`.

WAL also [does not work on a network drive](https://www.sqlite.org/wal.html), so a home folder on one needs a clear error or another mode.

**Stored requests dominate the size.** `turns.request_json` repeats the whole context for every model call. In one small real database, six turns held 96 KB of requests against 2.6 KB of messages.

### Recall test

`TestHistoryRecall` stores a made-up history of two projects through muxon's database, pads it with paragraphs from our docs (1,211 messages in all), and asks 30 questions. It calls no model and takes under a second. From `harness/`:

```sh
go test ./internal/db -run TestHistoryRecall -count=1 -v
```

| Questions | Right answer first | In the top 5 |
|-----------|--------------------|--------------|
| Same words as the answer | 10 of 10 | 10 of 10 |
| Reworded | 0 of 10 | 1 of 10 |
| Answer changed since | 2 of 5 | 5 of 5 |
| Two projects with different answers | 5 of 5 | 5 of 5 |

- **Rewording is the weak spot.** These questions were written to share few words with the answer, so this is close to the worst case. A model can try other words, but a harness that searches once on the user's prompt can't. That matters most for small models.
- **Ranking ignores time.** In 3 of 5 cases the outdated answer came first. Results need dates, and newer ones should win.
- **Limits.** One author wrote both the history and the questions, and 30 is a small set. Use it to compare search methods, not as a score for real use.

## Laptop design (proposal)

One file, with these groups of tables:

| Group | Holds | Kept |
|-------|-------|------|
| History | `chats`, `messages`, `tool_calls`, `events` | Until the user deletes it, or a limit they set |
| Debug | `turns` request bodies, `logs` | 14 days, like session folders today |
| Projects | One row per repository, with its known paths | Always |
| Notes | Memory notes, their citations, and where they came from | Until they expire or are deleted |
| Search | FTS5 indexes over messages and notes | Can be rebuilt |
| Sync | Outbox and server cursor | Until sent |

- **Project identity.** A folder path is not enough: worktrees and second clones of one repository should share history. Use the normalized git remote, then the path if there is none.
- **Company work is tagged.** Each chat and note records the muxon-server it belongs to, if any. Personal and company work share a file, so sync must filter on this, and `muxon disconnect` should offer to delete that company's data.
- **Privacy.** The file now holds text from every project. It needs owner-only permissions, and a command to delete one project's history.
- **Untrusted repositories** can't read other projects' history. Search covers the current project by default. Searching everywhere is the user's action, not the model's.

### Memory for a 9B model and for Opus

The store is the same. The delivery differs by capability profile:

| | Small model | Large model |
|--|-------------|-------------|
| Who searches | The harness, before the first turn | The harness, and the model through the `memory` tool |
| How much is added | One or two short notes, or none | A handful, within the prefix budget |
| If nothing matches well | Add nothing | Add nothing |

A note is one fact, the reason for it, and the files it cites. Before using a note, the harness checks that the cited files still exist and that the cited text is unchanged. This needs no model call. Writing notes well may need a stronger model than the one doing the work, and that is untested.

The existing rules in [memory.md](../harness-architecture/tools/memory.md) still hold: a 2 KiB cap, provenance, and review of notes written after untrusted content.

### When to add embeddings

The recall test shows that a single text search misses reworded questions. Try the cheaper fixes first: let the model search again with other words, and store a few keywords with each note. Add embeddings if those still miss what a hybrid search finds. The driver already includes [sqlite-vec](https://pkg.go.dev/modernc.org/sqlite@v1.58.0/vec), so the same file can hold vectors. The costs are an embedding model on every laptop or a call to a provider, re-embedding when that model changes, and a [pre-1.0 extension](https://github.com/asg017/sqlite-vec). For company work, embedding must use the company's own endpoint.

## Server design (proposal)

What crosses the network matters more than how. Today the docs promise that the server stores no prompts, completions, or code.

| Data | Leaves the laptop? |
|------|--------------------|
| Usage and test records | Yes, already |
| Notes a developer approved for the team | Yes, if the company turns it on |
| Private notes | No |
| Chats, tool output, requests | No |

Even a note can quote code, so shared notes change that promise. The wording must become "no prompts or completions, and only the notes your developers choose to share". It should be off until IT turns it on.

### How sync works

1. Approving a note writes it and an outbox row in one local transaction.
2. When the server is reachable, muxon posts the outbox. Each entry has a unique id, so a retry is harmless.
3. muxon asks for everything after its cursor. The server numbers changes in the order it accepts them.
4. An edit is a new revision that names the one it replaces. If two people edit the same revision, both are kept and flagged. Nothing is silently overwritten.
5. A delete is a marker that syncs like an edit.

Work never waits for sync. Offline, muxon uses its local copy.

- **Access.** The server doesn't know who can read which repository. IT needs to map people to projects before notes are shared, or a note could reach someone without access to that code.
- **Poisoning.** A shared note reaches everyone's agent. It needs an author, an audit entry, a way to delete it everywhere, and the same citation check on every laptop.
- **Expiry.** Copilot's default is 90 days, renewed when a note proves useful. Start there.

### Why not a sync engine

- **Turso Sync** was [launched as a beta](https://turso.tech/blog/introducing-databases-anywhere-with-turso-sync) that syncs with Turso's cloud. A company's code can't leave its network. The post is from October 2025, so check again before ruling it out for good.
- **cr-sqlite** is a native extension, and our driver is pure Go. It also merges whole tables automatically, which we don't want for shared notes.
- **PowerSync and ElectricSQL** add another service for IT to run. We sync one kind of small record.

## Order of work

1. One home database, WAL, `IMMEDIATE` transactions.
2. Project identity, retention for request bodies, and a delete command.
3. Text search over history, and `muxon history search`.
4. Local notes with citations. Measure them in the eval basket against no memory, on a 9B model and a large one.
5. Team notes on the server, only if step 4 shows a gain.
6. Embeddings, only if repeated searches and keywords still miss in step 4.

Step 4 is the gate. The published evidence does not show that memory reliably helps coding agents, so we should not sell it to companies before we have measured it.

## Decisions needed

- May approved notes be stored on a company's muxon-server? This changes a public promise.
- How long is history kept by default?
- Are the old per-project databases imported, or left where they are?

## Related

- [memory tool](../harness-architecture/tools/memory.md)
- [Memory poisoning](../harness-architecture/security-and-policy.md#memory-poisoning)
- [How muxon-server works](../api/approach.md)
