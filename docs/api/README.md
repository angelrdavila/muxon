# muxon-server

A server that a company installs inside its own network, between muxon and its own model. The first version is built. No company has used it yet.

The harness is free and open source, and works without it. muxon-server is a separate paid product, developed in a private repo. These docs cover what the harness and its users can rely on.

## Split

| Piece | Terms | Owns |
|-------|-------|------|
| **Harness** (`muxon` CLI) | Free, open source | Loop, tools, context, routing policy, verification, local traces |
| **muxon-server** | Paid, closed source, shipped as a Docker image | Logins, allowed models, spending limits, audit log, proof that changes were tested |
| **Model** | The user's or company's choice | Model execution |

```text
muxon CLI (open source, on each laptop)
    │  OpenAI-compatible chat + stream
    ├─ direct ──────────────► any provider, or a local model
    └─ company login ───────► muxon-server (in the company's network)
                                  └─► the company's model
                                      (own GPUs or private cloud)
```

The harness lets users bring their own key or local model, and always will. muxon-server is for companies whose code can't leave their network, and who need control over how the agent is used.

## What the server is

An **OpenAI-compatible** proxy that the company's IT runs:

- `POST /v1/chat/completions` (stream and non-stream)
- `GET /v1/models` (the models that IT allows)
- A login per developer, issued by the company's server
- Forwards to the model endpoint that IT configured
- `POST /v1/test_records` (the result of each check that muxon runs)
- Records who used which model, token counts, cost, and test results. No prompt or completion bodies.

It does not run the agent loop, tools, or repo access. That stays in the harness on the user's machine.

We don't host it. A hosted version may come later.

## Docs

| Doc | Contents |
|-----|----------|
| [approach.md](./approach.md) | How a request flows, what is stored, what a gateway must pass through, failures |
| [boundary.md](./boundary.md) | The HTTP contract, and what belongs in which repo |

## Related

- [Harness providers](../harness-architecture/providers.md): direct connections and keys
- [Harness tech stack](../harness-architecture/tech-stack.md)
