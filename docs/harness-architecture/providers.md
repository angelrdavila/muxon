# Providers

Providers are **adapters** from the harness to inference backends. The default path is **OpenAI-compatible chat completions** (tools + streaming), which covers open-model hosts, local servers, gateways, and muxon-server. Anthropic and OpenAI get native adapters as well, because their compatibility layers drop the features (explicit caching, signed thinking, reasoning state) that make them worth paying for. See [Adapters](#adapters).

## Bring your own keys (BYOK)

**muxon never requires a key from us or a muxon account** to run inference. Users authenticate to whatever backends they choose; the harness only reads credentials from the user’s machine (or their team secret store).

We don't sell or host inference. Companies whose code can't leave their network can run [muxon-server](../api/README.md), a paid product that sits between muxon and the company's own model. The client protocol is the same OpenAI-compatible call either way.

| Principle | Detail |
|-----------|--------|
| **User-owned credentials** | Keys live in env vars, OS keychain, or a user-level config file—not embedded in the binary. |
| **Any supported host** | If it speaks OpenAI-compatible chat completions (+ tools), you can register it. |
| **Default ≠ exclusive** | Shipped `models.yaml` recommends frugal OSS routes (often DeepInfra); users replace providers, models, and rates freely. |
| **No key escrow** | CLI talks directly to the provider; we never see or store keys. With muxon-server, the company's own server holds the model key, and developers log in to that server. |
| **Multi-provider** | Different roles (router / worker / escalated) may use different providers and keys in one session. |

### Credential resolution order

1. A [sign-in](#sign-in-in-the-browser) of the user, until they sign out or enter a key.
2. Per-provider `api_key_env` in `models.yaml` or `catalog.json` (e.g. `DEEPINFRA_API_KEY`). At startup `muxon` loads the nearest `.env` at or above the current directory (stopping at the directory that holds `.git`). It never overrides variables already set in the environment.
3. Generic fallbacks where documented (e.g. `OPENAI_API_KEY` for OpenAI-compatible base URLs)—explicit in config, not magic.
4. OS keychain entries via `muxon auth login <provider>`, `/providers` or the settings of the desktop app.
5. **(team)** CI/org secret injection—same env-based contract.

`muxon doctor` should report which providers are configured (key present, base URL reachable) without printing secret values.

### Sign-in in the browser

A provider entry with `sign_in` lets the user sign in instead of pasting a key: with `muxon auth login <provider>`, `/providers` or the settings of the desktop app. The shared code is in `internal/signin` (protocol, tokens) and `internal/app/signin.go` (what both interfaces call).

| Provider | What the user gets | `flow` |
|----------|--------------------|--------|
| OpenAI | [Sign in with ChatGPT](https://developers.openai.com/siwc/token-sharing-open-source/sign-in): the ChatGPT plan pays for the requests | `oauth_agent` |
| OpenRouter | [A key of its own for muxon](https://openrouter.ai/docs/guides/overview/auth/oauth), saved like a pasted one | `key` |
| Anthropic | Nothing. [Its terms](https://code.claude.com/docs/en/legal-and-compliance) don't let other apps offer the Claude.ai login | — |

Other providers with standard OAuth need only an entry in `catalog.json`:

```json
{
  "providers": {
    "my-gateway": {
      "base_url": "https://llm.example.com/v1",
      "sign_in": { "issuer": "https://login.example.com", "client_id": "muxon", "scopes": ["openid", "offline_access"] }
    }
  }
}
```

| Field of `sign_in` | Meaning |
|--------------------|---------|
| `label` | Text of the button. Default: "Sign in to" and the title |
| `flow` | `oauth` (default): authorization code with PKCE. `oauth_agent`: the same, for a server that gives each installation its own client id at the first sign-in. `key`: the exchange returns an API key |
| `issuer` | Address of the OAuth server. Its published description fills in the addresses that are missing |
| `authorize_url`, `token_url`, `revoke_url` | Those addresses, if the server has no description |
| `client_id`, `scopes`, `resource`, `params` | What muxon sends. `params` are extra parameters of the page |
| `required_scope` | The scope without which the sign-in is of no use, because users can leave some out |
| `redirect` | Address on this computer to which the browser returns. If the port is taken or missing, muxon uses a free one |
| `api`, `base_url` | Replace those of the provider while the user is signed in |
| `stream_only`, `no_output_limit` | For `openai_responses`: the server takes only streamed requests, or none with a limit for the output |
| `plan` | A plan pays, so muxon shows "included in your plan" and counts no cost |

Rules:

- **Where tokens go.** They are kept in the OS keychain, in parts, because Windows takes only 2560 bytes per entry. They are sent only to the scheme and host of the API, never after a redirect to another site, and only over https or to this computer. They are never in the catalog, traces, logs or errors.
- **Renewal.** A token is replaced five minutes before it ends, or when the server refuses it. A server may accept each refresh token only once, so one muxon renews at a time, with a lock in `~/.muxon/locks`, and the others use the result. A server that is down does not end a sign-in; one that refuses the refresh token does, and the user is asked to sign in again.
- **Return of the browser.** muxon listens only on this computer, and only until the sign-in ends (ten minutes at most). It checks `state` and PKCE. If the browser runs elsewhere, for example over SSH, the user pastes the address on which it ended (CLI only).
- **ID token.** It comes straight from the token address over TLS, so muxon checks its issuer, audience, nonce and expiry, but not its signature ([OpenID Connect Core 3.1.3.7](https://openid.net/specs/openid-connect-core-1_0.html#IDTokenValidation)). It only supplies the name of the account.
- **Installation id.** `oauth_agent` sends a random id of this installation, which is kept in `~/.muxon/state.json` and says nothing about the user or the computer.
- **Model.** An account may not have the usual model. muxon asks for the list and starts with the last model of the user, the usual one, or the first of the list.
- **Evals and `muxon models probe` use API keys only.** The models and limits of a plan would change the results.

### User provider registry: `catalog.json`

Ante-style file (default `~/.muxon/catalog.json` or path in `muxon.toml`) for providers and models **without** waiting for a release:

```json
{
  "providers": {
    "my-deepinfra": {
      "base_url": "https://api.deepinfra.com/v1/openai",
      "api_key_env": "DEEPINFRA_API_KEY"
    },
    "company-gateway": {
      "base_url": "https://llm.internal.example/v1",
      "api_key_env": "CORP_LLM_KEY"
    }
  }
}
```

Model entries in `models.yaml` reference `provider: my-deepinfra` (or inline overrides).

`/providers` offers every provider of the manifest and of this file. Nothing about a provider is decided by its name or address in code; these optional fields say what is special about it:

| Field | Meaning |
|-------|---------|
| `api` | `openai_chat` (default), `openai_responses`, `anthropic_messages`, `ollama_chat`, or `llama_cpp` for [model files that muxon runs itself](#model-files-with-llamacpp), which needs no `base_url` |
| `model_paths` | Model files and folders of a `llama_cpp` provider. `muxon models add` writes it |
| `free_note` | What limits the free models of the provider, as in `limited outside OpenCode`. It stands beside their price |
| `title`, `order` | Display name, and position in lists (lowest first) |
| `logo` | The logo in the desktop app: the path of an SVG, PNG, JPEG or GIF file up to 1 MB, or the name of one that muxon ships, such as `openai`. A relative path starts at the folder of `catalog.json`. A provider without a logo shows the first letter of its name. SVGs that use `currentColor` follow the light or dark theme |
| `default_model` | Model id a new connection starts with. Without any known model, muxon asks the provider for its list |
| `escalated_model` | Model id that takes over when the worker is stuck. `"escalated"` at the top level of the file sets one for all providers, and may belong to another provider |
| `responses_models` | Models that speak the Responses API although `api` is `openai_chat`. `*` matches part of a name, as in `gpt-6-*`. Adds to the shipped list |
| `responses_url` | The Responses endpoint, if it isn't `base_url` + `/responses`. With a `base_url` of your own, muxon uses nothing that it ships about the Responses API. Set `api` or `responses_models` if that server speaks it |
| `session_header` | HTTP header in which the provider wants a session id |
| `sign_in` | How the user can [sign in in the browser](#sign-in-in-the-browser) |

The settings of the [desktop app](./desktop-plan.md) change the same fields, except `sign_in`.

A model entry can have an `api` and a `base_url` of its own, for a provider whose models need different ones. Without them it uses those of the provider.

Project `muxon.toml` cannot register providers or redirect base URLs; that would let a repo route your code to its own endpoint. Provider config is user-level only ([security-and-policy.md](./security-and-policy.md#workspace-trust)).

### Lists of models and prices

muxon asks every provider that has a key for its models when the user opens the model picker or runs `muxon models list --all`, and the provider in use also when it connects. That costs nothing and sends no request to a model. A list counts for an hour. It is kept in `~/.muxon/models/`, so that a later session, `muxon run` and the settings know the same models.

From a list muxon takes the name, the price, the context window, whether the model calls tools and sees pictures, and the API that it needs. No standard says how to write these, so muxon reads the forms of OpenCode, OpenRouter and DeepInfra, and a provider with another form loses only what muxon can't read. Each of these counts only if nothing above it says something:

1. `catalog.json` of the user.
2. The list of the provider.
3. [models.dev](https://models.dev), a public catalog of many providers. It fills the gaps in the list of a provider, and stands in for the list while the provider has no key or refuses it. muxon finds the provider there by its `base_url`, or else by its id.
4. `models.yaml`. Its capabilities are measured, so they come before those of the lists.

- A model without a price anywhere says "price unknown". It is never shown as free.
- When a price rises with the length of the prompt, the context window ends before that. `context_window` in `catalog.json` can set more.
- An `api` address from a list only counts on the server of the provider itself, because the key goes there.
- A shipped model that the provider does not list any longer is not offered, unless `catalog.json` names it. As the stronger model it gives an error that says so.
- A list counts only for the key or sign-in that it was read with.
- The catalog of models.dev is downloaded at most once a day, and the request says nothing about the user. Set another address, or `"off"`, in `~/.muxon/config.toml`:

```toml
[models]
catalog = "off"
```

`MUXON_MODEL_CATALOG` does the same for one run.

### muxon-server as a provider

[muxon-server](../api/README.md) is a provider entry that `muxon connect <address>` writes: the company server's `base_url`, and each allowed model with its capabilities and price. The key goes in the OS keyring. The server's first model becomes the default worker. It is **optional**. BYOK remains fully supported for solo devs, air-gapped machines, and teams with existing vendor contracts. The server controls only the traffic sent to it; it doesn't disable other providers on a laptop. While the worker runs on a muxon-server, though, muxon uses no other provider for the router or escalated role, so the task's code stays with the server.

## Recommended defaults (not lock-in)

| Provider | Typical use | Notes |
|----------|-------------|--------|
| **DeepInfra** | Default OSS worker/router SKUs | User’s `DEEPINFRA_API_KEY`; caching, flex tier — [research](../research/01-deepinfra.md) |
| **OpenRouter** | Failover / model variety | User’s `OPENROUTER_API_KEY`, or a [sign-in](#sign-in-in-the-browser) |
| **Anthropic** | Frontier escalation | User’s `ANTHROPIC_API_KEY`; native `anthropic_messages` adapter |
| **OpenAI** | Frontier escalation | User’s `OPENAI_API_KEY`, or a [sign-in](#sign-in-in-the-browser) with a ChatGPT plan; native `openai_responses` adapter, because with chat completions some models can't call tools |
| **OpenCode Go** | Curated hosted models with a subscription | User’s `OPENCODE_API_KEY` |
| **OpenCode Zen** | More hosted models, paid from the balance | The same key. Its free models are limited outside OpenCode |
| **llama.cpp** | Offline, free | No key. muxon installs it, and downloads and runs [model files](#model-files-with-llamacpp) |
| **Ollama / vLLM / LM Studio** | Offline / on-prem | Often no key; `base_url` only. See [Local and self-hosted servers](#local-and-self-hosted-servers) |
| **LiteLLM-style gateways** | Team or company proxy | OpenAI-compatible; may publish capabilities on `GET /v1/models` |
| **catalog.json** | Custom gateways | Internal proxies, Azure OpenAI, Bedrock OpenAI shim, etc. |

## Adapters

Every provider entry names its wire API with `api:` (default `openai_chat`). The rest of the harness only sees the normalized request and response below; adapters translate.

| `api` | For | What the adapter handles |
|-------|-----|--------------------------|
| `openai_chat` | Open-model hosts, local servers, gateways, muxon-server | `tools[]`, `response_format`, `stream_options.include_usage`, `prompt_cache_key`, reasoning on the message or the delta, sent back in the field that it came in |
| `anthropic_messages` | Anthropic, and gateways that expose the Messages API | `system` as a separate field; `cache_control` breakpoints at the context engine's cache boundary; `tool_use` / `tool_result` blocks; `thinking` blocks with signatures kept across tool turns; `cache_creation_input_tokens` / `cache_read_input_tokens` usage |
| `openai_responses` | OpenAI reasoning models | Reasoning items carried between turns client-side (`store: false` with encrypted reasoning content, so nothing is retained at the vendor and no `previous_response_id` is needed); `reasoning.effort`; function call items; usage with `reasoning_tokens` |

**`anthropic_messages` today:** the adapter (`internal/provider/anthropic`) does not send `response_format`, and it returns a refusal as an error instead of switching models. A signed `thinking` block goes back only in front of the same prompt that it answered, because Claude rejects one when anything before it changed. Where the context engine rebuilt that prompt, the reply goes back without its thinking.

The normalized interface:

```text
Provider.complete(CompletionRequest) -> CompletionResponse
Provider.stream(CompletionRequest) -> Stream<Chunk>

CompletionRequest {
  model_id,
  messages[],          // normalized: role, content parts, tool calls, tool results, reasoning parts
  tools?,              // native protocol only
  constraint?,         // json_schema | grammar | json_object, from structured_output
  max_output_tokens,
  sampling,            // from the capability profile; overridable per role
  reasoning?,          // effort or budget, when the profile supports it
  cache?,              // prompt_cache_key, or the index of the cache boundary for explicit markers
  service_tier?,       // standard | flex | priority
  fail_fast?,
}

CompletionResponse {
  text,
  tool_calls[],
  reasoning?,          // text and, where present, the opaque signature or encrypted item
  finish_reason,       // stop | tool_calls | length | content_filter
  usage,               // normalized; see Usage parsing
}
```

**Pictures.** A message can carry pictures, and each adapter puts them where its protocol takes them. A request without pictures is the same as before muxon knew them, byte for byte.

| `api` | Picture of a tool result |
|-------|--------------------------|
| `openai_chat` | A tool message takes only text. So the pictures come in a user message after all results of the reply, as `image_url` parts with a data URL. Its text says to which result they belong and that they are not from the user. |
| `openai_responses` | `input_image` in the `output` of the function call |
| `anthropic_messages` | `image` block in the `tool_result` |
| `ollama_chat` | `images` of a user message after all results, like in `openai_chat` |

With `two_step`, results are text for the model, and the pictures go the same way.

A model reached through a gateway keeps the capability profile of the model, not the gateway. If a gateway translates Anthropic into OpenAI-compatible chat, the entry uses `openai_chat` and the profile records what survives the translation (usually: no explicit caching, `reasoning_history: strip`).

## Reasoning content

Reasoning models return their thinking in different places, and each provider has its own rule for what must be sent back. Getting this wrong breaks multi-turn tool use silently: the reply looks fine, then the next turn errors or the model loses track.

| Where it shows up | Examples | `reasoning_history` default |
|-------------------|----------|-----------------------------|
| `<think>...</think>` inside the text | Qwen3, DeepSeek-R1 distills, many local models | `strip` |
| `reasoning_content`, `reasoning` or `reasoning_details` field on the message or delta | DeepSeek API, Kimi, OpenRouter, vLLM and DeepInfra reasoning parsers | sent back |
| `thinking` blocks with a signature | Anthropic extended thinking | `keep_signed`, for the same prompt (see [Adapters](#adapters)) |
| Reasoning items, possibly encrypted | OpenAI Responses | `keep_signed` |

Rules:

- **Always separate it.** Reasoning never reaches the tool parser, the salvage parser, or the user-facing answer. `<think>` blocks are cut out of the text before anything else reads it; an unclosed `<think>` at `max_tokens` means the turn produced no answer and is retried with a higher output cap once.
- **`strip`:** prior reasoning is dropped from history. Recommended by Qwen for `<think>` in the text. Saves context on small windows.
- **Sent back:** reasoning in a field of its own returns unchanged, in the same field, with the reply that it led to. DeepSeek and Kimi refuse a tool result without it. If a server refuses the field, muxon tries the other name and then leaves reasoning out for that model. Another model, endpoint or API never gets it.
- **`keep`:** prior reasoning stays as plain text in history. Rare; only when the probe shows the model degrades without it.
- **`keep_signed`:** the opaque block or item is sent back unchanged with the tool result that followed it, as the provider requires. The engine never edits or summarizes these; compaction drops them whole once their tool round leaves the recent window.
- Reasoning tokens are metered either way ([cost accounting](./model-router.md#cost-accounting)). In strict ZDR export, reasoning text is omitted like any other body.

## Local and self-hosted servers

Most "small models don't work in this harness" reports come from the server, not the model. The harness checks the usual failures instead of trusting defaults:

- **Silent truncation.** Ollama's default context is far smaller than the model's window and it drops the start of the prompt without an error, which deletes the system prompt and tool catalog first. The adapter sends `num_ctx` (Ollama `options`) sized to the turn budget, and the probe measures `served_context` for every local endpoint. When usage shows `prompt_tokens` well below the harness estimate, the turn is flagged as truncated and the session drops to the measured window. Before that, a model without a profile gets the window that its server states ([Context window](./model-router.md#context-window)).
  The `ollama_chat` adapter (`internal/provider/ollama`) uses `/api/chat`, because Ollama's OpenAI-compatible API ignores `num_ctx`. It sends `truncate: false`, so a prompt over the window is an error. `/providers` and `muxdev evals` list the installed models themselves (`internal/router/local.go`) and use at most a 32K window. `muxon run` needs an `ollama` entry in `catalog.json`.
- **Chat template and tool parser.** vLLM and llama.cpp only return native tool calls when the server runs with the right tool parser and template. Without them, calls arrive as text. The salvage parser handles this, and `muxon doctor` reports when a native-profile model is producing text calls.
- **Stop sequences.** Some templates leak end-of-turn tokens or continue past them. Per-model `sampling.stop` covers this.
- **Concurrency.** Local servers often serve one request at a time. The harness does not send concurrent model calls (subagents, background summarization) to an endpoint marked `max_concurrency: 1`; they queue.
- **No usage.** Some servers omit usage in streams. Token budgets then use the harness estimate, marked as estimated in the trace.

### Model files with llama.cpp

A provider with `api: llama_cpp` runs GGUF files on the user's computer. muxon ships one, `llamacpp`. The engine is `internal/llamacpp`, and both interfaces reach it through `internal/app/localmodels.go`.

**Adding a model.** The user names a source, in `/providers llamacpp <source>`, `muxon models add <source>` or the settings of the desktop app:

| Source | What happens |
|--------|--------------|
| A link to a GGUF file, on any site | muxon downloads it, with all parts of a split model |
| A link to a model or one of its folders, or `owner/model` or `owner/model:Q4_K_M` | muxon reads the list of files. With several models in it, the user picks one. This works for every site with the API of Hugging Face. `owner/model` means huggingface.co, or `HF_ENDPOINT` |
| A file or folder on this computer | muxon uses it where it is, and finds what is put in the folder later |
| The address of a server that runs already, such as `localhost:8080` | muxon uses the models of that server instead of its own, until the address is removed or a model is added |

`HF_TOKEN` is sent only to the hub. A download is checked against its checksum if the site gives one, and then also goes on after it was stopped. Downloads are in `~/.muxon/llamacpp/models`. Removing a model deletes only what muxon downloaded.

**Installing llama.cpp.** muxon uses the first of these that knows `--models-preset`: `[llamacpp] path` in `~/.muxon/config.toml`, `llama-server` in `PATH`, and its own in `~/.muxon/llamacpp/bin`. It downloads its own from the releases of llama.cpp when there is none, and looks for a newer one when a model is added, at most once a day. It takes the Vulkan build if there is one, which uses the graphics cards of all makers, and otherwise the plain one. For another build, such as CUDA, install it yourself and set `path`.

```toml
[llamacpp]
path = "/opt/llama.cpp/llama-server"
args = ["--n-gpu-layers", "20"]   # added to the command line
```

**Running.** The server starts with the first connection, on a free port of `127.0.0.1` and with a random key. It loads a model at the first request, has one in memory at a time, and unloads it after 15 minutes without work. It ends with muxon. If muxon itself is killed, the server stays, but its model also leaves memory after 15 minutes. Each running muxon has a server of its own, so two sessions in two terminals need the memory twice. To share one, start `llama-server` yourself and add its address.

**What a model can do** comes from its file: tools from the chat template, pictures from an `mmproj` file beside it, and the longest context. muxon uses at most 32K tokens of context, because more takes memory from the model. An entry in `catalog.json` with the id `llamacpp/<name>` replaces all of this, for example with a larger `context_window`. A server that the user started is asked for the same, and gets the safe defaults if it does not say.

`muxon run --model llamacpp/<name>` uses a model without a chat.

### Dictation

muxon turns speech into text only on the user's computer. No provider gets the sound, and it is never written to a file. Both interfaces use `internal/app/dictation.go`.

- **Recording** is in `internal/microphone`: 16 kHz, mono, 16 bit, for at most 10 minutes. Windows records through its own sound API. Elsewhere muxon runs the first program that is installed: `parec`, `arecord` or `rec` of SoX on Linux, and `rec` or `ffmpeg` on macOS.
- **The model** runs in a llama.cpp server of its own (`internal/llamacpp/speech.go`), so it does not push the chat model out of memory and is in no list of models. It is stored in `~/.muxon/llamacpp/speech`. The default is `ggml-org/Qwen3-ASR-0.6B-GGUF:Q8_0`, which knows 30 languages. Nothing is downloaded before the user agrees.

```toml
[dictation]
model = "owner/model:Q8_0"   # a link, a file, a folder or a name on Hugging Face, for a model that llama.cpp can give sound
prompt = "Write down what is said."   # only for models that do more than write down speech
recorder = ["my-recorder", "--raw"]   # writes raw 16 kHz mono signed 16-bit little-endian samples to its output
```

Only `~/.muxon/config.toml` can have this section, because `recorder` is a program that muxon runs.

## DeepInfra-specific behavior

| Feature | Harness use |
|---------|-------------|
| **Prompt caching** | Stable prefix from [context-engine.md](./context-engine.md); read `cached_tokens` from usage |
| **Flex tier** | Background summarization, eval jobs |
| **Priority** | Optional, for interactive turns when the fleet is busy |
| **fail_fast** | Failover to secondary provider when overloaded |
| **Tool calling** | Native path for models whose profile says `tool_protocol: native`; otherwise two-step or fenced over plain completions |

## ZDR mode

When `zdr_strict = true` in config:

- Block manifest models that proxy to Google/Anthropic on DeepInfra.
- Prefer OSS weights only.
- Optional: disallow cloud providers entirely (local only).

Harness still does not log bodies; provider choice reduces subprocessors.

## Secrets

- **BYOK only on the client path:** resolve keys at runtime; never commit to repo or session traces.
- Prefer `api_key_env` indirection in YAML/JSON over literal keys in config files.
- Keychain storage for interactive dev; env vars for CI and headless.
- Never write keys into traces, logs, or error reports (redact on export).
- Passwords and tokens that the model uses by name, without seeing them: [secret-store.md](./secret-store.md).
- A project's `.env` can't set `MUXON_HOME`, which would choose whose settings, trust and secrets apply.

## Streaming

- A request can ask for the reply in pieces (`Request.OnDelta`). `Complete` still returns the whole reply, so retries, accounting and parsing are the same with and without a stream. Sessions ask for pieces; `muxon run` and evals don't.
- If an attempt fails after some text, a reset piece takes that text back before the next attempt. The last attempt of a call doesn't stream.
- A server that refuses to stream, whose streams keep breaking, or that leaves token counts out of streams only, gets normal requests for that model from then on. Each failed attempt is in the trace.
- While a reply streams, the request timeout limits the silence between two pieces, not the whole reply.
- Models that write tool calls as text show the tool's name while they write, not the JSON.
- Every adapter streams. `openai_responses`, `anthropic_messages` and `ollama_chat` do so even when nobody reads along, because a server that sends the reply in one piece says nothing until it is complete, and a timeout would end a long one and pay for it again. A chat completion in one piece may take 10 minutes.
- Tool calls: accumulate until finish_reason complete; validate JSON args before tool runtime. Text is buffered for the salvage parser when no native call arrived.
- Reasoning deltas (`reasoning_content`, `<think>` spans, thinking blocks) are routed to a separate channel as they stream, so the UI can show or hide them and parsers never see them.
- `finish_reason: length` inside a tool call means the arguments were cut off. Salvage may close a final brace; otherwise the call is retried once with a larger `max_tokens`, not sent to repair.
- Cancellation: closing the request context aborts the HTTP stream; partial tool arguments are discarded ([session-director.md](./session-director.md#interrupts-and-steering)).

## Usage parsing

Normalize every provider's usage into one record:

| Field | `openai_chat` | `anthropic_messages` | `openai_responses` |
|-------|---------------|----------------------|--------------------|
| `input_tokens` | `prompt_tokens` (includes cached) | `input_tokens + cache_read_input_tokens + cache_creation_input_tokens` | `input_tokens` |
| `cached_tokens` | `prompt_tokens_details.cached_tokens` (or provider equivalent) | `cache_read_input_tokens` | `input_tokens_details.cached_tokens` |
| `cache_write_tokens` | — | `cache_creation_input_tokens` (priced at the cache-write rate) | — |
| `output_tokens` | `completion_tokens` (includes reasoning) | `output_tokens` (includes thinking) | `output_tokens` |
| `reasoning_tokens` | `completion_tokens_details.reasoning_tokens` when present | not reported separately | `output_tokens_details.reasoning_tokens` |
| `provider_cost_usd` | `usage.cost` (OpenRouter), gateway cost headers, or muxon-server | — | — |

Request `stream_options.include_usage` when streaming on `openai_chat`. Cost formula: [model-router.md](./model-router.md#cost-accounting); a model with `cache_write_per_m` prices cache writes at that rate.

## Error handling

| Error | Action |
|-------|--------|
| 429 `engine_overloaded` + fail_fast | Retry on backup provider |
| 408, 409, 425, 429, 5xx, network error | Retry with backoff. Wait as long as `Retry-After` asks, up to a minute |
| Other 4xx, such as a wrong key | Fail at once |
| 401 with a sign-in | Renew the token and try once more. If that is refused, ask the user to sign in again |
| The plan of a sign-in is used up or not eligible | Fail at once and say so |
| Context length (413, or a 400, 422 or 500 that says so in any wording) | Shorten the history to about half, retry up to twice; use the size that failed as the context window for the rest of the run |
| Provider rejects `max_tokens` | Send `max_completion_tokens`, else no limit, and remember it for the model |
| Tool parse error | Salvage, then return error to model; do not crash session (rules in [tools/README.md](./tools/README.md#salvage-before-repair)) |
| Provider rejects `tools` | Mark the model `tool_protocol: two_step` for the session and retry once |
| Provider refuses a picture | Send the request again without pictures. If that works, no more pictures for this model in the session, unless it was a server error and the server took pictures before ([Vision](./model-router.md#vision)) |
| Provider rejects `response_format` | Send it again with the next looser format, down to none, and remember it for the model |
| 400 or 422 without a known reason, or a 5xx other than 503 and 504 or an error inside a stream, to a request with `response_format` | The server may have checked the reply and failed it, which it can't say in a common way. A 400 or 422 is sent again without a format, and the retries of the others each use the next looser one. After two calls that only worked that way, remember it for the model |
| Provider rejects reasoning in history | Switch `reasoning_history` to `strip` for the session and retry once |
| Reply truncated by the server (usage far below estimate) | Treat as `served_context` too small; compact to the measured size and retry once |

## Manifest: `models.yaml`

Shipped as a **starter** manifest; users override path via `muxon.toml` or `--models-manifest`. All `provider` names must exist in `providers:` or `catalog.json`.

```yaml
version: 1
providers:
  deepinfra:
    base_url: https://api.deepinfra.com/v1/openai
    api_key_env: DEEPINFRA_API_KEY   # user sets in their environment
  openrouter:
    base_url: https://openrouter.ai/api/v1
    api_key_env: OPENROUTER_API_KEY
  anthropic:
    api: anthropic_messages
    base_url: https://api.anthropic.com
    api_key_env: ANTHROPIC_API_KEY
  ollama:
    api: ollama_chat
    base_url: http://localhost:11434
    max_concurrency: 1
models:
  - id: worker-primary
    provider: deepinfra
    model: Qwen/Qwen3-Coder-480B-A35B-Instruct-Turbo
    input_per_m: 0.30      # for cost display; user may edit if rates change
    output_per_m: 1.00
    cached_input_per_m: 0.10
    replaced_by: null
    capabilities:
      context_window: 262144
      max_output_tokens: 16384
      tool_protocol: native      # native | two_step | fenced
      structured_output: json_schema  # json_schema | grammar | json_object | none
      text_tool_dialect: qwen_xml     # none | hermes | qwen_xml | json_block | auto
      parallel_tool_calls: false
      edit_format: udiff         # udiff | search_replace
      vision: false
      reasoning: none            # none | tokens | effort
      reasoning_history: strip   # strip | keep | keep_signed
      prompt_variant: standard   # compact | standard
      sampling: { temperature: 0.7, top_p: 0.8, top_k: 20, repetition_penalty: 1.05 }
      tokenizer: hf:Qwen/Qwen3-Coder-480B-A35B-Instruct
      prompt_cache: key          # auto | key | explicit | none
  - id: router-small
    provider: deepinfra
    model: meta-llama/Meta-Llama-3.1-8B-Instruct-Turbo
    input_per_m: 0.02
    output_per_m: 0.03
    capabilities:
      context_window: 131072
      tool_protocol: fenced
      structured_output: json_schema
      edit_format: search_replace
      prompt_variant: compact
  - id: worker-local
    provider: ollama
    model: qwen3-coder:30b
    capabilities:
      context_window: 262144
      served_context: 32768      # measured by `muxon models probe`; adapter sends num_ctx
      tool_protocol: two_step
      structured_output: json_schema  # Ollama `format`
      text_tool_dialect: qwen_xml
      edit_format: search_replace
      prompt_variant: compact
      sampling: { temperature: 0.7, top_p: 0.8, top_k: 20, repetition_penalty: 1.05 }
  - id: escalated-frontier
    provider: anthropic
    model: claude-sonnet-4-5
    input_per_m: 3.00
    output_per_m: 15.00
    cached_input_per_m: 0.30
    cache_write_per_m: 3.75
    capabilities:
      context_window: 200000
      tool_protocol: native
      parallel_tool_calls: true
      edit_format: udiff
      reasoning: tokens
      reasoning_history: keep_signed
      prompt_cache: explicit
  - id: worker-fallback
    provider: openrouter
    model: qwen/qwen3-coder
    input_per_m: null      # observability: estimate unavailable unless rates set
    output_per_m: null
    # no capabilities block: conservative defaults (two_step, compact prompt, search_replace, 32k)
```

If `input_per_m` / `output_per_m` are omitted, **observability** still records token counts but may show `$—` until the user adds rates. A model with reasoning billed at a different rate sets `reasoning_per_m`.

### Capability fields

What each field drives is in [model-router.md](./model-router.md#capability-profile). Rules:

- Missing fields take conservative defaults, so an unknown model works, just less efficiently. `parallel_tool_calls` stays off.
- A missing `vision` means that muxon asks the provider ([Vision](./model-router.md#vision)).
- Native models connected through `/providers` are the exception: they are created with `tool_protocol: native` and `parallel_tool_calls: true`. A later `/model` switch on that provider keeps the flag. One reply may then contain up to 8 calls, run in order.
- `catalog.json` entries can carry the same `capabilities` block; user values override the shipped manifest.
- `muxon models probe <id>` measures served context, structured-output support, tool protocols, edit formats, and reasoning behavior against the real endpoint, and writes a suggested block to the catalog ([Probe](./model-router.md#probe)).
- What a provider says in its [list of models](#lists-of-models-and-prices) fills defaults automatically; local config still wins.

## Related

- [model-router.md](./model-router.md)  
- [observability.md](./observability.md) — usage accounting  
- [security-and-policy.md](./security-and-policy.md)
