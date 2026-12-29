# Public benchmarks with Harbor

[Harbor](https://github.com/harbor-framework/harbor) runs public coding benchmarks in Docker on your machine. `muxon_agent.py` lets it run muxon, built from this checkout. Harbor also ships other harnesses, such as OpenCode and Pi, so you can compare them on the same model and tasks.

## Set up

You need Docker, Go and [uv](https://docs.astral.sh/uv/). Install Harbor once with `uv tool install harbor`. The adapter was tested with Harbor 0.32.0 on Windows.

Harbor has to find the adapter, so set this in each terminal, from the repo root:

```powershell
$env:PYTHONPATH = "$PWD\evals\harbor"; $env:PYTHONUTF8 = "1"
```

## Run

Test the setup with one tiny task:

```powershell
harbor run -t hello-world/hello-world -a muxon_agent:Muxon -m deepinfra/qwen4-35b --env-file .env -o .muxon/harbor -y
```

Run chosen tasks from SWE-bench Multilingual (300 real GitHub issues in 9 languages):

```powershell
harbor run -d swebench_multilingual@1.0 -i gin-gonic__gin-1805 -a muxon_agent:Muxon -e muxon_agent:LimitedDocker -m deepinfra/qwen4-35b --ak cost_budget_usd=0.25 --ak allow_hosts=api.deepinfra.com -n 2 --env-file .env -o .muxon/harbor -y
```

- Always set `allow_hosts` for a score, with `-e muxon_agent:LimitedDocker`, which makes it possible. The tasks are public, so with web search muxon can find the published fix.
- `-m` takes `<provider>/<muxon model id>`. `muxdev evals models` lists the ids.
- `-i` picks tasks by name or pattern, `-l` limits how many run, and `-k` repeats each one.
- `-n` is how many run at once. These tasks may use 8 GB of memory each.
- `harbor view .muxon/harbor` opens the results in a browser.

Harbor has no budget for a whole run. `cost_budget_usd` is per task, so the most a run should cost is that times the number of tasks.

## Adapter options

Pass these as `--ak name=value`.

| Option | Meaning |
|---|---|
| `cost_budget_usd` | Stop a task once it has cost this much |
| `allow_hosts` | The only hosts that muxon and its commands can reach, separated by commas. Set it to your provider's host |
| `max_tool_rounds` | Tool rounds per task. Default: muxon's own |
| `max_escalations` | Switches to a stronger model per task. Default: 0, so that the score belongs to one model |
| `catalog` | A local `catalog.json` with models or providers that muxon doesn't list |
| `script` | A file of scripted replies, to test the adapter without a model |

For a provider that Harbor doesn't know, pass its key with `--ae NAME=value`.

## Read the results

The hidden tests decide the score, not muxon. A task where muxon gives up, or can't verify its own work, is still graded. A task where muxon broke, for example because the provider failed, is listed as an exception. Harbor still grades what was left behind, so check the exceptions before you quote a score.

Each task's `agent/` folder has `muxon.jsonl`, `muxon.stderr` and the session trace.

## Add a run to the results table

From the repo root, once the job has finished:

```powershell
go run ./harness/cmd/muxdev evals harbor .muxon/harbor/<job> --benchmark-tasks 300
```

This adds the scores to [`results.jsonl`](../results.jsonl) and to the public benchmarks in the [main README](../../README.md#eval-results). Commit both files to keep the result.

- `--benchmark-tasks` is the size of the whole benchmark. The table shows it next to the number of tasks that ran.
- The table uses the newest run of each task, so you can run a benchmark in parts. Pick the tasks at random, not by how likely they are to pass, and don't repeat only the failed ones.
- Only a full reward counts as passed. A timeout and a crash of muxon count as failed.
- Trials that broke for another reason, such as a provider error, are left out and listed.
- A job without `allow_hosts` is refused, because muxon may have found the published fixes.
- Changed options, such as `max_tool_rounds`, get a row of their own. `cost_budget_usd` doesn't, so keep it the same.
