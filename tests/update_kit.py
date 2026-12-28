"""Builds real versions of the installed program for the update tests, signed with a key of the test.

  update_kit.py <empty folder> <checkout of the previous release> [test build of Frankenstein.exe]

The folder gets programs/<version> (what Setup puts on the disk) and feed/<version> (what the owner publishes). The key of
the owner is never used: the cores here trust the open half of the key made a moment ago.
"""

import hashlib
import json
import os
import shutil
import subprocess
import sys
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

BASE = Path(__file__).resolve().parent.parent
PREVIOUS = "0.2.0"  # the last release: it has no updater, its buyers come through Setup
FIRST = "0.3.0"
NEXT = "0.4.0"  # with a migration of its own
BAD_BASE = "0.5.0"  # its migration does not fit the data
BAD_START = "0.6.0"  # works on the copy and stops on the farm
GOOD_SQL = "ALTER TABLE brands ADD COLUMN r7_note TEXT NOT NULL DEFAULT 'kept';\nCREATE TABLE r7_next(id TEXT PRIMARY KEY) STRICT;\n"
BAD_SQL = "CREATE UNIQUE INDEX r7_bad ON publications(platform);\n"
FAILS = """package main

import (
	"fmt"
	"os"
	"strings"
)

func init() {
	if all := strings.Join(os.Args, " "); strings.Contains(all, " ui ") && !strings.Contains(all, "rehearsal") {
		fmt.Println("бракує бібліотеки")
		os.Exit(3)
	}
}
"""


def go(cwd: Path, *args, **extra) -> str:
    cache = BASE / ".cache"
    env = os.environ | {"GOCACHE": str(cache / "go-build"), "GOMODCACHE": str(cache / "gomod"), "GOPATH": str(cache / "gopath"),
                        "GOTOOLCHAIN": "local", "GOFLAGS": "-mod=mod -buildvcs=false"} | extra
    done = subprocess.run(["go", *map(str, args)], cwd=cwd, env=env, capture_output=True, encoding="utf8", check=False)
    assert done.returncode == 0, (args, done.stdout, done.stderr)
    return done.stdout


def run(tool: Path, *args) -> str:
    done = subprocess.run([tool, *map(str, args)], cwd=BASE, capture_output=True, encoding="utf8", check=False)
    assert done.returncode == 0, (args, done.stdout, done.stderr)
    return done.stdout


def overlay(folder: Path, added: tuple = (), broken: bool = False) -> list:
    """Files the build sees next to the sources. The checkout itself is not touched."""
    folder.mkdir(parents=True)
    replace = {}
    last = int(max(p.name for p in (BASE / "migrations").glob("*.sql"))[:4])
    for n, sql in enumerate(added, last + 1):
        (folder / f"{n}.sql").write_text(sql, encoding="utf8")
        replace[str(BASE / f"migrations/{n:04}_r7_next.sql")] = str(folder / f"{n}.sql")
    if broken:
        (folder / "fails.go").write_text(FAILS, encoding="utf8")
        replace[str(BASE / "cmd/factory/zz_fails.go")] = str(folder / "fails.go")
    if not replace:
        return []
    (folder / "overlay.json").write_text(json.dumps({"Replace": replace}), encoding="utf8")
    return ["-overlay", str(folder / "overlay.json")]


def resign(program: Path, tool: Path, key: Path) -> None:
    """The list of components was signed by the owner; the test cores trust another key."""
    run(tool, "sign", "-root", program, "-key", key)
    pack = json.loads((program / "package.json").read_text(encoding="utf8"))
    for f in pack["files"]:
        if f["path"] == "config/components.json.sig":
            raw = (program / f["path"]).read_bytes()
            f["size"], f["sha256"] = len(raw), hashlib.sha256(raw).hexdigest()
    (program / "package.json").write_text(json.dumps(pack), encoding="utf8")


def make(out: Path, previous: Path, shell: Path | None) -> None:
    go(BASE, "build", "-o", out / "plain.exe", "./cmd/release")
    key = out / "test.key"
    public = run(out / "plain.exe", "keygen", "-key", key).strip()
    trust = f"-X farms/internal/components.publicKey={public}"
    go(BASE, "build", "-ldflags", trust, "-o", out / "tool.exe", "./cmd/release")
    notes = out / "notes"
    (notes / "desktop").mkdir(parents=True)
    versions = {FIRST: ((), False), NEXT: ((GOOD_SQL,), False), BAD_BASE: ((GOOD_SQL, BAD_SQL), False), BAD_START: ((GOOD_SQL,), True)}
    (notes / "desktop/changes.json").write_text(json.dumps({v: [f"Зміни версії {v}", "Друга зміна"] for v in versions}), encoding="utf8")

    def lay(version: str, core: Path, source: Path) -> Path:
        program = out / "programs" / version
        program.mkdir(parents=True)
        run(out / "plain.exe", "pack", "-root", source, "-dir", program, "-version", version)
        shutil.copyfile(core, program / "factory.exe")
        body = shell.read_bytes() if shell else b"no window in this test "
        (program / "Frankenstein.exe").write_bytes(body + version.encode())
        return program

    def current(version: str) -> None:
        extra = overlay(out / "overlay" / version, *versions[version])
        core, tool = out / f"core-{version}.exe", out / f"kit-{version}.exe"
        go(BASE, "build", "-ldflags", trust, *extra, "-o", core, "./cmd/factory")
        go(BASE, "build", "-ldflags", trust, *extra, "-o", tool, "./cmd/release")
        program = lay(version, core, BASE)
        resign(program, out / "tool.exe", key)
        run(tool, "kit", "-root", notes, "-dir", program, "-shell", program / "Frankenstein.exe", "-version", version,
            "-from", PREVIOUS, "-key", key, "-out", out / "feed" / version)

    go(previous, "build", "-o", out / f"core-{PREVIOUS}.exe", "./cmd/factory")
    lay(PREVIOUS, out / f"core-{PREVIOUS}.exe", previous)
    with ThreadPoolExecutor(2) as pool:
        list(pool.map(current, versions))
    key.unlink()


if __name__ == "__main__":
    make(Path(sys.argv[1]).resolve(), Path(sys.argv[2]).resolve(), Path(sys.argv[3]).resolve() if len(sys.argv) > 3 else None)
    print("Готово:", sys.argv[1])
