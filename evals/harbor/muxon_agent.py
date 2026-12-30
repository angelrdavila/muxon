"""Harbor adapter for muxon. See README.md in this directory."""

import functools
import json
import os
import shlex
import subprocess
import tempfile
import threading
from pathlib import Path
from typing import override

import certifi
from pydantic import Field

from harbor.agents.agent_auth_resolution import ModelConnectionSpec
from harbor.agents.installed.base import (
    BaseInstalledAgent,
    NonZeroAgentExitCodeError,
    with_prompt_template,
)
from harbor.agents.options import InstalledAgentOptions
from harbor.environments.base import BaseEnvironment
from harbor.environments.docker.docker import DockerEnvironment
from harbor.models.agent.context import AgentContext
from harbor.models.model_api_format import ModelApiFormat
from harbor.models.task.config import NetworkMode, NetworkPolicy

_HARNESS = Path(__file__).resolve().parents[2] / "harness"
_GOARCH = {"x86_64": "amd64", "amd64": "amd64", "aarch64": "arm64", "arm64": "arm64"}

_REMOTE_BIN = "/usr/local/bin/muxon"
_REMOTE_CERTS = "/installed-agent/cacert.pem"
_REMOTE_HOME = "/tmp/muxon-home"
_REMOTE_LOGS = "/logs/agent"

# End reasons that say the run broke, not that the model failed the task.
_BROKEN_REASONS = {"setup", "model_error", "workspace_untrusted", "bad_state"}

_build_lock = threading.Lock()
_built: dict[str, Path] = {}


def _git(*args: str) -> str:
    return subprocess.run(
        ["git", "-C", str(_HARNESS), *args], check=True, capture_output=True, text=True
    ).stdout.strip()


@functools.cache
def _version() -> str:
    """The commit that muxon is built from. Later edits don't change a running job."""
    sha = _git("rev-parse", "--short", "HEAD")
    return f"{sha}-dirty" if _git("status", "--porcelain", "--", ".") else sha


class MuxonCrashed(NonZeroAgentExitCodeError):
    """muxon ended without a result. That is a failed task, not a broken run."""


def _build(goarch: str) -> Path:
    """Build muxon from this checkout, once per architecture and process."""
    with _build_lock:
        if goarch not in _built:
            out = Path(tempfile.mkdtemp(prefix="muxon-harbor-")) / "muxon"
            env = {**os.environ, "CGO_ENABLED": "0", "GOOS": "linux", "GOARCH": goarch}
            build = subprocess.run(
                ["go", "build", "-o", str(out), "./cmd/muxon"],
                cwd=_HARNESS,
                env=env,
                capture_output=True,
                text=True,
            )
            if build.returncode != 0:
                raise RuntimeError(f"building muxon failed: {build.stderr.strip()}")
            _built[goarch] = out
        return _built[goarch]


class LimitedDocker(DockerEnvironment):
    """Docker whose network can be limited while the agent works.

    Harbor sets this up only for tasks that ask for it when the container starts.
    """

    def __init__(self, *args, phase_network_policies=None, **kwargs):
        no_network = NetworkPolicy(network_mode=NetworkMode.NO_NETWORK)
        super().__init__(
            *args,
            phase_network_policies=[*(phase_network_policies or []), no_network],
            **kwargs,
        )


class MuxonOptions(InstalledAgentOptions):
    max_escalations: int = Field(
        default=0,
        ge=0,
        description="Switches to a stronger model per task. 0 keeps the score to one model.",
    )
    max_tool_rounds: int | None = Field(
        default=None, ge=1, description="Tool rounds per task. Default: muxon's own."
    )
    cost_budget_usd: float | None = Field(
        default=None, gt=0, description="Stop a task once it has cost this much."
    )
    catalog: str | None = Field(
        default=None,
        description="Local catalog.json with models or providers muxon doesn't list.",
    )
    allow_hosts: str | None = Field(
        default=None,
        description="Comma-separated hosts. While muxon works, the task can reach only these. "
        "Needs -e muxon_agent:LimitedDocker.",
    )
    script: str | None = Field(
        default=None,
        description="Local file of scripted replies, to test the adapter without a model.",
    )


class Muxon(BaseInstalledAgent):
    """Runs muxon, built from this checkout, inside the task's container.

    The model is ``<provider>/<muxon model id>``, such as ``deepinfra/qwen4-35b``.
    """

    MODEL_CONNECTION = ModelConnectionSpec(
        base_url_destination_names={"default": None},
        supported_api_formats=[ModelApiFormat.OPENAI_CHAT_COMPLETIONS],
    )

    options_model = MuxonOptions
    options: MuxonOptions

    @staticmethod
    @override
    def name() -> str:
        return "muxon"

    @override
    def version(self) -> str | None:
        return _version()

    @override
    async def install(self, environment: BaseEnvironment) -> None:
        machine = (await self.exec_as_root(environment, "uname -m")).stdout.strip()
        if machine not in _GOARCH:
            raise RuntimeError(f"muxon has no build for a {machine} container")
        await environment.upload_file(_build(_GOARCH[machine]), _REMOTE_BIN)
        # Minimal images have no root certificates.
        await environment.upload_file(Path(certifi.where()), _REMOTE_CERTS)
        await self.exec_as_root(
            environment, f"chmod 755 {_REMOTE_BIN} && chmod 644 {_REMOTE_CERTS}"
        )

    @override
    async def configure(self, environment: BaseEnvironment) -> None:
        await self.exec_as_agent(environment, f"mkdir -p {_REMOTE_HOME}")
        await self._upload_config_text(
            environment,
            content=f"[session]\nmax_escalations = {self.options.max_escalations}\n",
            remote_path=f"{_REMOTE_HOME}/config.toml",
            filename="config.toml",
        )
        for local, name in (
            (self.options.catalog, "catalog.json"),
            (self.options.script, "script.json"),
        ):
            if local:
                await self._upload_config_text(
                    environment,
                    content=Path(local).read_text(encoding="utf-8"),
                    remote_path=f"{_REMOTE_HOME}/{name}",
                    filename=name,
                )

    @override
    @with_prompt_template
    async def run(
        self, instruction: str, environment: BaseEnvironment, context: AgentContext
    ) -> None:
        if not self.model_name:
            raise ValueError("pass a model: -m <provider>/<muxon model id>")
        model_id = self.model_name.split("/", 1)[-1]

        env = {
            **self.model_connection.env,
            "MUXON_HOME": _REMOTE_HOME,
            "MUXON_GOAL": instruction,
        }
        if self.options.script:
            env["MUXON_SCRIPTED_PROVIDER_FILE"] = f"{_REMOTE_HOME}/script.json"

        # Skills change the prompt, and scores have to stay comparable.
        flags = ["--json", "--trust", "--yolo", "--no-skills", "--model", model_id]
        if self.options.max_tool_rounds:
            flags += ["--max-tool-rounds", str(self.options.max_tool_rounds)]
        if self.options.cost_budget_usd:
            flags += ["--cost-budget-usd", str(self.options.cost_budget_usd)]

        policy = environment.network_policy
        if self.options.allow_hosts:
            if not environment.capabilities.dynamic_network_policy:
                raise ValueError("allow_hosts needs -e muxon_agent:LimitedDocker")
            hosts = [h.strip() for h in self.options.allow_hosts.split(",") if h.strip()]
            await environment.set_network_policy(
                NetworkPolicy(network_mode=NetworkMode.ALLOWLIST, allowed_hosts=hosts)
            )

        # muxon exits non-zero when it gives up or could not verify its work.
        # Those are results to grade, so the events decide what is an error.
        try:
            await self.exec_as_agent(
                environment,
                'goal="$MUXON_GOAL"; unset MUXON_GOAL; '
                f"if [ ! -s /etc/ssl/certs/ca-certificates.crt ]; then export SSL_CERT_FILE={_REMOTE_CERTS}; fi; "
                f'muxon run {shlex.join(flags)} -p "$goal" '
                f"> {_REMOTE_LOGS}/muxon.jsonl 2> {_REMOTE_LOGS}/muxon.stderr </dev/null; "
                f"echo $? > {_REMOTE_LOGS}/muxon.exit",
                env=env,
            )
        finally:
            # Also after a timeout, so that a cut-off run keeps its trace.
            await environment.exec(
                f"cp -r .muxon/sessions {_REMOTE_LOGS}/ && rm -rf .muxon; "
                f"chmod -R a+rX {_REMOTE_LOGS}"
            )
            if self.options.allow_hosts:
                await environment.set_network_policy(policy)

        tail = await environment.exec(
            f"tail -n 1 {_REMOTE_LOGS}/muxon.jsonl; tail -c 2000 {_REMOTE_LOGS}/muxon.stderr >&2"
        )
        end = _last_event(tail.stdout or "", "session.end")
        if end is None:
            raise MuxonCrashed(f"muxon ended without a result\n{tail.stderr or ''}")
        if end.get("reason") in _BROKEN_REASONS:
            raise NonZeroAgentExitCodeError(
                f"muxon broke: {end['reason']}\n{tail.stderr or ''}"
            )

    @override
    def populate_context_post_run(self, context: AgentContext) -> None:
        traces = sorted(self.logs_dir.glob("sessions/*/trace.jsonl"))
        if not traces:
            return
        text = traces[-1].read_text(encoding="utf-8")
        end = _last_event(text, "session.end")
        if end:
            usage, cost = [end], end.get("total_cost_usd")
        else:
            usage = [e for e in _events(text) if e.get("type") == "model.response"]
            cost = sum(e.get("cost_usd", 0) for e in usage)
        context.n_input_tokens = sum(e.get("input_tokens", 0) for e in usage)
        context.n_output_tokens = sum(e.get("output_tokens", 0) for e in usage)
        context.n_cache_tokens = sum(e.get("cached_tokens", 0) for e in usage)
        context.cost_usd = cost
        if end:
            keys = ("outcome", "reason", "tool_rounds", "escalations")
            context.metadata = {k: end[k] for k in keys if k in end}


def _events(text: str) -> list[dict]:
    events = []
    for line in text.splitlines():
        try:
            event = json.loads(line)
        except json.JSONDecodeError:
            continue
        if isinstance(event, dict):
            events.append(event)
    return events


def _last_event(text: str, kind: str) -> dict | None:
    return next((e for e in reversed(_events(text)) if e.get("type") == kind), None)
