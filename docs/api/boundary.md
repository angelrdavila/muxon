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

### Not in the contract yet

- **Proof of testing.** The server is meant to record that each change was tested. The harness has no call that sends it a result.
- **Company login.** The harness can store a credential. It has no single sign-on flow.
- **Server-side routing.** The server sees chat requests, not the plan or its subtasks. The harness adapts its tool protocol, edit format, and context budget to the model, so it has to know which model was chosen **before** it builds the request. The harness names the model in every request.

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
2. Point it at the company's server and log in.

The loop is the same either way.

## Related

- [approach.md](./approach.md)
- [README.md](./README.md)
