# Product

muxon is one coding agent harness for every model. Open or frontier, hosted or local, from any provider: you use them all from a single place, with the same loop, the same tools, and the same bill.

It is a command-line harness. You point it at a repo, describe the change, and it searches, reads, patches, and runs your tests. Which model does the work is a setting, not a different product. Swap providers or model sizes without changing how you work.

A [desktop app](./harness-architecture/desktop-plan.md) is being built on the same engine, for what a terminal does badly: several sessions at once, diffs, and cost over time.

## The goal

Build the widest harness, not one tuned for a single model. muxon should drive any model from any surface (frontier APIs like Anthropic and OpenAI, aggregators like OpenRouter and DeepInfra, a company's own server, and models on your own machine) through one interface.

To make that work, the harness is **optimized for the weakest model it supports**. If the loop holds up on a small open model with a short context window and shaky tool calling, it holds up everywhere. Stronger models do not need a different harness; they just finish faster and fail less. Design for the worst case, and every model benefits:

- **Tight context.** The harness picks the right files instead of sending the whole repository. That keeps small models inside their window and frontier models cheaper.
- **Reliable tool calling.** Malformed or in-text calls are caught and repaired by the harness before they cost a model turn.
- **Capability profiles.** What differs per model (tool protocol, edit format, context size, caching) comes from its profile, not from code paths written for one model class.
- **Verify before done.** No task is called done until a harness-run check passes, whichever model did the work.
- **Cost visible.** Every session shows what it spent, in tokens and dollars, so models can be compared on the same task.

A cheap model can handle most work. A larger model is used when the cheap path fails or when you choose it.

## Free on your own, with a server for companies

The harness is free and open source, and works with any model, from a 9B open model up to Opus. Bring your own key, or point it at a model on your own machine, and the request goes straight there. That never needs a muxon account.

**muxon-server** is the paid product, for companies whose code can't leave their network. The company installs it inside that network and points it at its own model, on its own GPUs or private cloud. muxon on each laptop connects to it. The server adds what a company needs around the agent:

- logins for each developer
- a list of allowed models
- spending limits
- an audit log
- proof that each change was tested

The agent's work still happens on the developer's machine. Prompts, completions, and code go to the company's own server and model, and never to us. See [api/README.md](./api/README.md).

We don't host inference. A hosted version may come later.

The product is not a cheaper chatbot. It is one tight loop for every model: less context, reliable tools, a test run before the task is called done, and a bill you can see.

## Not proven yet

muxon is designed to do better than other agents on small models, but no results show that yet. [benchmarks.md](./benchmarks.md) describes how we plan to measure it.
