import json
import os
import pathlib
import shutil
import subprocess
import sys
import tempfile

MODULE = "github.com/google/uuid"
TARGET = "v1.6.1-0.20241114170450-2d3c2a9cc518"


def run(go, args, cwd, env=None):
    result = subprocess.run(
        [go, *args],
        cwd=cwd,
        env=env,
        text=True,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        check=False,
    )
    if result.returncode != 0:
        print(f"go {' '.join(args)} failed:\n{result.stdout}", file=sys.stderr)
        sys.exit(1)
    return result.stdout


def main():
    go = shutil.which("go")
    if go is None:
        print("go is required to validate the dependency bump", file=sys.stderr)
        sys.exit(1)

    root = pathlib.Path.cwd()
    module_file = root / "go.mod"
    if not module_file.is_file():
        print("go.mod is missing", file=sys.stderr)
        sys.exit(1)

    document = json.loads(run(go, ["mod", "edit", "-json"], root))
    requirements = [
        requirement
        for requirement in document.get("Require") or []
        if requirement.get("Path") == MODULE
    ]
    if len(requirements) != 1 or requirements[0].get("Version") != TARGET:
        print(f"go.mod must require {MODULE} at exactly {TARGET}", file=sys.stderr)
        sys.exit(1)
    if requirements[0].get("Indirect"):
        print(f"{MODULE} must be a direct requirement", file=sys.stderr)
        sys.exit(1)

    with tempfile.TemporaryDirectory(prefix="dep-bump-001-") as temporary:
        temporary_path = pathlib.Path(temporary)
        work = temporary_path / "work"
        shutil.copytree(
            root,
            work,
            ignore=shutil.ignore_patterns(".git", ".muxon", "check_mod.py", "*.exe"),
        )

        # Seed a compile-only local replacement so validation never needs a network
        # or a pre-populated module cache. The submitted module version is still
        # checked independently above and through go list below.
        seed = temporary_path / "uuid-seed"
        seed.mkdir()
        (seed / "go.mod").write_text(
            f"module {MODULE}\n\ngo 1.24\n", encoding="utf-8"
        )
        (seed / "uuid.go").write_text(
            """package uuid

type UUID [16]byte

var Nil UUID

func New() UUID { return UUID{} }

func NewString() string { return New().String() }

func (UUID) String() string { return "00000000-0000-0000-0000-000000000000" }
""",
            encoding="utf-8",
        )

        env = os.environ.copy()
        env.update(
            {
                "GOPROXY": "off",
                "GOSUMDB": "off",
                "GOWORK": "off",
                "GOFLAGS": "-mod=mod",
                "GOTOOLCHAIN": "local",
                "GOMODCACHE": str(temporary_path / "module-cache"),
                "GOCACHE": str(temporary_path / "build-cache"),
            }
        )
        run(go, ["mod", "edit", f"-replace={MODULE}={seed.as_posix()}"], work, env)
        listed = json.loads(run(go, ["list", "-m", "-json", MODULE], work, env))
        if listed.get("Version") != TARGET:
            print("go list did not resolve the exact target version", file=sys.stderr)
            sys.exit(1)
        replacement = (listed.get("Replace") or {}).get("Dir")
        if replacement is None or pathlib.Path(replacement).resolve() != seed.resolve():
            print("offline validation did not use the seeded local replacement", file=sys.stderr)
            sys.exit(1)

        dependencies = run(
            go,
            [
                "list",
                "-deps",
                "-f",
                f'{{{{if eq .ImportPath "{MODULE}"}}}}{{{{.ImportPath}}}}{{{{"\\n"}}}}{{{{end}}}}',
                ".",
            ],
            work,
            env,
        )
        if MODULE not in dependencies.split():
            print("the root package does not import github.com/google/uuid", file=sys.stderr)
            sys.exit(1)

        run(go, ["test", "./..."], work, env)
        run(go, ["build", "./..."], work, env)


if __name__ == "__main__":
    main()
