"""O8, asked by tests/crash/oracles.py: after the first start on what a cut or a
kill left, and a clean stop, two more starts change nothing (deployment.md "A
history a power cut broke": a whole history stays as it is, and a start stopped
short is done over "without a second entry"). The second is in place, the third
in another boot, so it looks at every history again.

Compared are the branches, every file but git's own and what a start is to
write anew (NOT_COMPARED), and the open records of changes across spaces."""

import hashlib
import os
from collections.abc import Collection
from dataclasses import dataclass
from pathlib import Path

from tests.crash.finding import Finding
from tests.crash.ledger import places
from tests.crash.ops import git

# In .zone: marks of the start's own, caches, counts and locks.
NOT_COMPARED = {"booted", "usage", "index", "tmp", "tasks-checked", "pruned", "wake", "digest.json", "queries.jsonl", "embeddings.json"}
SEQUENCES = ".zone/sequences/"


@dataclass
class Left:
    """What lies there while no server runs."""
    branches: dict[str, str]    # "main refs/heads/main": its commit, "main HEAD": the branch's name
    files: dict[str, str]       # the hash of each, by its path
    records: dict[str, str]     # the same of the open records' files


def left(folder: Path, apart: Collection[str] = (), waiting: Collection[str] = ()) -> Left:
    """apart: spaces left out, those of the changes across spaces that wait for a
    later start (waiting, by id): it may finish one, and writes its pairing then."""
    out = Left({}, {}, {})
    passed = {*apart, *(f"{SEQUENCES}{its}" for its in waiting)}
    for space in places(folder):
        if space in apart or not (folder / space / ".git").is_dir():
            continue
        out.branches[f"{space} HEAD"] = (folder / space / ".git/HEAD").read_text(errors="replace").strip()
        for line in git(folder / space, "for-each-ref", "--format=%(refname) %(objectname)").stdout.decode(errors="replace").splitlines():
            name, _, sha = line.rpartition(" ")
            out.branches[f"{space} {name}"] = sha
    for at, folders, files in os.walk(folder):
        rel = os.path.relpath(at, folder)
        folders[:] = [name for name in folders if name != ".git" and not (rel == ".zone" and name in NOT_COMPARED)
                      and os.path.normpath(os.path.join(rel, name)) not in passed]
        for name in files:
            path = os.path.normpath(os.path.join(rel, name))
            if rel == ".zone" and name in NOT_COMPARED or path.startswith(".zone/") and name.endswith(".lock"):
                continue
            if path in {f".zone/moves/{its}.json" for its in waiting}:
                continue
            into = out.records if path.startswith(SEQUENCES) else out.files
            into[path] = hashlib.sha256((folder / path).read_bytes()).hexdigest()
    return out


def o8(folder: Path, was: Left, now: Left, which: str, may_commit: set[str], repaired: str) -> list[Finding]:
    """What the start (which) changed. may_commit: the spaces it may still give
    their one entry (repaired: how its message begins)."""
    out = []

    def differ(kind: str, a: dict[str, str], b: dict[str, str]) -> None:
        if names := sorted(name for name in a.keys() | b.keys() if a.get(name) != b.get(name)):
            what = "went" if all(name not in b for name in names) else "came" if all(name not in a for name in names) else "changed"
            out.append(Finding("O8", "none", f"{which}: {kind} {what}",
                               f"{len(names)} differ: " + ", ".join(f"{name}: {a.get(name, 'none')[:60]} -> {b.get(name, 'none')[:60]}" for name in names[:8])))

    after = dict(now.branches)
    for name, sha in was.branches.items():
        space, _, ref = name.partition(" ")
        if ref == "HEAD" or after.get(name) in (sha, None):
            continue
        said = git(folder / space, "log", "--format=%P %s", f"{sha}..{after[name]}").stdout.decode(errors="replace").splitlines()
        if said and said[0].startswith(f"{sha} {repaired}"):
            if space not in may_commit:
                out.append(Finding("O8", "none", f"{which}: a second entry", f"{space}: {after[name]} on {sha}, \"{said[0].partition(' ')[2]}\""))
            after[name] = sha       # said, or allowed
    differ("a branch", was.branches, after)
    differ("a file", was.files, now.files)
    differ("an open record", was.records, now.records)
    return out
