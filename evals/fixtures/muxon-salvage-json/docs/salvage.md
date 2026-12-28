# Salvage before repair

Small models often produce a correct tool call in the wrong place or with small syntax slips. A repair turn costs a full model call, so the harness runs a deterministic salvage pass over the reply text first.

1. **Strip reasoning.** `<think>` blocks are dropped.
2. **Find the call.** The call is a JSON object. It may be the whole reply, sit inside a Markdown fence, or have prose before and after it. Prose may contain braces of its own, and they may be unbalanced. Go through the top-level objects in order and take the first that can be used:
   - `SalvageText`: it parses, and has every required argument.
   - `SalvageStep1`: it parses, and its `tool` names an allowed tool.

   An object nested inside another one is never a call of its own.
3. **Fix the syntax.** A trailing comma before `}` or `]` is removed.
4. **Coerce types.** `"12"` becomes `12` where the schema says integer.

String values are the model's work, often source code or Markdown. They may contain braces, brackets, commas, escaped quotes and code fences. Salvage never changes them, and they never affect where an object starts or ends.

When nothing can be used, salvage returns an error and the model gets one repair turn. It never invents a missing argument.
