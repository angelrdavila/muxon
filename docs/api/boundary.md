# Harness / muxon-server boundary

## Repos

| Part | Where | Who gets it | Language |
|------|-------|-------------|----------|
| Harness | `harness/` in this repo | Public, free and open source | Go |
| muxon-server | A separate private repo | Companies that license it, as a Docker image | Go |

They share **no code**. The contract is HTTP.

## Contract the harness may rely on

- `POST /v1/chat/completions` with streaming
- `GET /v1/models`
- Bearer credential issued by the company's server
- OpenAI-style `usage` on the final stream chunk (prompt, completion, cached, and reasoning tokens)
- Request fields passed through unchanged: `tools`, `tool_choice`, `response_format` (including `json_schema`), `prompt_cache_key`, sampling parameters, `stop`, and reasoning parameters
- Response fields passed through unchanged: `tool_calls`, `reasoning_content`, `finish_reason`
- A capability block per model on `GET /v1/models`, in the same schema as the harness manifest ([capability fields](../harness-architecture/providers.md#capability-fields))
- Error JSON with HTTP status codes from [approach.md](./approach.md)

If the server changes a field, it keeps the OpenAI shape so the client does not fork.
- `GET /v1/models` also returns a top-level `muxon_server` object, which marks a muxon-server, and may give each model a `price` in USD per million tokens (`input_per_m`, `output_per_m`, `cached_input_per_m`, `cache_write_per_m`). The first model is the default.
- `POST /v1/test_records` stores the result of a check: `tested_at`, `passed`, `exit_code`, `duration_ms`, `command`, `repository`, `base_commit`, `tree`, `session_id`, `muxon_version`. It replies 201.
- Errors from the server itself have the type `muxon_server_error`. Below status 500, a retry won't help.
- **Server-side routing.** The server may offer a model that stands for several, such as `auto`. Its capability block suits all of them, because the harness builds the request before the server chooses. The reply header `X-Muxon-Model` names the model that served the request, which the harness uses for its cost.

### Not in the contract yet

- **Single sign-on.** Developers log in with a key that IT gives them.

## What stays out of this repo

- Any secret, including license signing keys
- Pricing, margins, and sales plans
- The server's internal design
- Customer details

## What stays out of the server

- Workspace files, shell, git, verifier
- System prompts, skills, compaction
- A requirement that harness users must use the server

A documented `muxon` provider in the manifest is fine. Hard-coding a server address or a secret is not: each company has its own address.

## Default user experience

On your own:

1. Install the CLI.
2. Set a provider key, or point `catalog.json` at a local model.

At a company with muxon-server:

1. Install the CLI.
2. Run `muxon connect <address>` and paste the key from IT.

The loop is the same either way.

## Related

- [approach.md](./approach.md)
- [README.md](./README.md)
