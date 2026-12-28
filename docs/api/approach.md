# How muxon-server works

What the harness and its users can expect from [muxon-server](./README.md). The first version is built. Its internal design lives in its own private repo.

## Role

The server is a **controlled front door to the company's own model**, not a second harness.

| In the server | Not in the server |
|---------------|-------------------|
| Logins, allowed models, spending limits | Agent loop, tools, shell, repo files |
| Forwarding to the company's model | Prompt construction, compaction, skills |
| Audit log and test records | Running the tests, local traces |

The harness already speaks OpenAI-compatible chat. `muxon connect <address>` points it at the company's server. No private SDK is required.

## Request path

```text
1. CLI builds messages (local).
2. POST <company server>/v1/chat/completions
     Authorization: Bearer <credential from the company's server>
     body: model, messages, tools, stream, max_tokens
3. Server checks the login, allowed models, and spending limit.
4. Server forwards to the company's model endpoint.
     Passed through untouched: response_format, sampling, stop,
     prompt_cache_key, reasoning params
5. Server streams tokens back unchanged, including tool_calls and reasoning_content.
6. Server writes a usage row and an audit entry.
7. Request body and response text are discarded.
```

Streaming is required. Coding-agent turns are long; the CLI must render tokens as they arrive.

## Models

- The company's IT chooses which models are allowed. Unknown or disallowed ids return 404.
- Router, worker, and escalated roles in the harness manifest can map to these ids.
- `GET /v1/models` returns each model's capability block (tool protocol, structured output, reasoning history, prompt variant, sampling, served context), produced by running `muxon models probe` against the company's endpoint. `muxon connect` saves it, so developers get a tuned profile without configuring anything. Run `muxon connect` again after IT changes the models.

### Models behind a gateway

A company may already run a LiteLLM-style gateway in front of its models. Gateways normalize requests, and normalization is where small-model features get lost. Whatever sits behind the server must:

- Pass `response_format` with `json_schema` (and grammar parameters for servers that take them) to the backend, not drop or rewrite them.
- Return `reasoning_content` and `<think>` text as the backend sent them. The harness decides what to strip.
- Report cached and reasoning tokens in usage.
- Keep per-model sampling parameters, including `top_k`, `min_p`, and `repetition_penalty`, which some gateways discard as non-OpenAI fields.

If a gateway cannot meet these for a model, that model's capability block says so (for example `structured_output: none`), so the harness adapts instead of failing.

## What is stored, and where

- Prompts, completions, tool arguments, and code exist in the server's memory only while the request is in flight. They are not written to its logs or database.
- The server stores users, limits, usage, the audit log, and test records. All of it stays in the company's network.
- None of it is sent to muxon's makers.

The company's model endpoint is under the company's control, including anything that endpoint logs.

## Proof of testing

The harness already runs its own check before a task counts as done ([verifier.md](../harness-architecture/verifier.md)). With a muxon-server, it sends the result of every check, passed or failed, so the company has a record that each change was tested. The record has the command, exit code, time, repository, starting commit, and the git tree of the tested files, but no output and no code. A commit of exactly those files has the same tree. If the server can't store the record, muxon says so and the task still finishes.

The check runs on the developer's machine, so the record is only as trustworthy as that machine.

## Failure behavior

| Case | Server behavior |
|------|-----------------|
| Bad login | 401, no model call |
| Over the spending limit | 429, no model call |
| Model not allowed | 404 |
| License lapsed | 403, no model call |
| Model endpoint returns 429 or is overloaded | Pass status through |
| Client disconnect | Cancel the model call. Count the tokens reported, or an estimate. |

The harness shows a refusal (error type `muxon_server_error` below status 500) and doesn't retry it. Other failures get the usual backoff. It never moves the work to another provider, even if the developer has a key for one. That holds for model calls; the `web_search` tool still sends its queries outside.

## Related

- [README.md](./README.md)
- [boundary.md](./boundary.md)
- [Harness providers](../harness-architecture/providers.md)
