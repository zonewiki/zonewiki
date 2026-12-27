"""The model's states and folders on a disk: image() writes the folder a cut
leaves, ready for the next start; snapshot() reads a folder into a Log;
differences() compares the two."""

import json
import os
import re
import stat
import time
from pathlib import Path

from tests.crash.fsmodel import FILE, FOLDER, LINK, Cut, Inode, Log, Node, state

OTHER_BOOT = "00000000-0000-4000-8000-000000000000"     # the boot the image was last run in
LOCK_AGE = 120      # seconds: Zonewiki removes a git's lock older than a minute

# The locks a killed git leaves that Zonewiki removes once old
# (RemoveStaleLocks in go/internal/spacerepo/locks.go), in a store's repository:
# one in its making (.zone/tmp) goes as a whole at the start, without a word of
# its locks.
_LOCK = re.compile(r"(?!\.zone/)(?:.*/)?\.git/(?:index|config|packed-refs|(?:logs/)?(?:HEAD|refs/heads/.+))\.lock")


def image(log: Log, cut: Cut, folder: Path) -> Path:
    """Writes what cut leaves of log's folder to folder, which must not be
    there, as the machine finds it when it comes up again: the mark of the
    last boot names another one, and the locks a git left are old, or just made
    where the cut says so."""
    nodes = state(log, cut)
    write(nodes, folder)
    other_boot(folder)
    made = time.time_ns() - (0 if cut.young_locks else LOCK_AGE * 10**9)
    for path, node in nodes.items():
        if node.kind == FILE and _LOCK.fullmatch(path):
            os.utime(folder / path, ns=(made, made))
    return folder


def other_boot(folder: Path) -> None:
    """The mark of the last boot names another one than this."""
    booted = folder / ".zone" / "booted"
    if not booted.is_file():
        return
    try:
        mark = json.loads(booted.read_bytes())
    except ValueError:      # cut short: read as no mark at all
        return
    if isinstance(mark, dict):
        at = booted.stat().st_mtime_ns
        mark["boot"] = OTHER_BOOT
        booted.write_text(json.dumps(mark, separators=(",", ":"), ensure_ascii=False) + "\n", encoding="utf-8")
        os.utime(booted, ns=(at, at))


def locks(folder: Path) -> list[Path]:
    """The locks a stopped git left in folder's repositories."""
    return [Path(at, name) for at, _, names in os.walk(folder) for name in names
            if name.endswith(".lock") and _LOCK.fullmatch(str(Path(at, name).relative_to(folder)))]


def age_locks(folder: Path) -> None:
    """Makes them as old as Zonewiki wants them before it removes them."""
    for lock in locks(folder):
        old = time.time_ns() - LOCK_AGE * 10**9
        os.utime(lock, ns=(old, old))


def write(nodes: dict[str, Node], folder: Path) -> None:
    """nodes as a folder: contents, modes, names (two of one file are links)
    and times."""
    first: dict[int, Path] = {}
    for path, node in nodes.items():    # a folder comes before what is in it
        at = folder / path
        if node.kind == FOLDER:
            at.mkdir()
        elif node.inode in first:
            os.link(first[node.inode], at, follow_symlinks=False)
        elif node.kind == LINK:
            os.symlink(node.data, os.fsencode(at))
        else:
            at.write_bytes(node.data)
        first.setdefault(node.inode, at)
    for path, node in reversed(nodes.items()):  # a folder after what is in it
        if node.kind != LINK:
            os.chmod(folder / path, node.mode)
            os.utime(folder / path, ns=(node.mtime, node.mtime))


def snapshot(folder: Path) -> Log:
    """A Log that begins with folder as it is, all of it synced."""
    log = Log(stat.S_IMODE(folder.stat().st_mode))
    log.inodes[0].mtime = folder.stat().st_mtime_ns
    known: dict[int, int] = {}      # its number on the disk: the inode

    def read(path: Path, into: int) -> None:
        for entry in sorted(os.scandir(path), key=lambda e: e.name):
            st = entry.stat(follow_symlinks=False)
            if st.st_ino in known:
                log.there(into, entry.name, known[st.st_ino])
                continue
            kind = _kind(st.st_mode, entry.path)
            data = Path(entry.path).read_bytes() if kind == FILE else os.fsencode(os.readlink(entry.path)) if kind == LINK else b""
            n = log.there(into, entry.name, Inode(kind, stat.S_IMODE(st.st_mode), data, st.st_mtime_ns))
            if kind == FOLDER:
                read(Path(entry.path), n)
            else:
                known[st.st_ino] = n

    read(folder, 0)
    return log


def _kind(mode: int, path: str) -> str:
    for test, kind in ((stat.S_ISREG, FILE), (stat.S_ISDIR, FOLDER), (stat.S_ISLNK, LINK)):
        if test(mode):
            return kind
    raise ValueError(f"neither a file, a folder nor a link: {path}")


def differences(nodes: dict[str, Node], folder: Path) -> list[str]:
    """Where folder isn't what nodes says: names, kinds, modes and contents,
    byte for byte, and which names are one file. Not the times, which the log
    knows exactly only where something read them."""
    there = state(real := snapshot(folder), Cut(0, "tree", 0))
    assert not real.ops
    out = [f"only in the folder: {p}" for p in there.keys() - nodes.keys()]
    out += [f"only in the log: {p}" for p in nodes.keys() - there.keys()]
    for path, node in nodes.items():
        if not (got := there.get(path)):
            continue
        if got.kind != node.kind:
            out.append(f"{path}: a {got.kind}, a {node.kind} in the log")
        elif got.mode != node.mode:
            out.append(f"{path}: mode {got.mode:o}, {node.mode:o} in the log")
        elif got.data != node.data:
            out.append(f"{path}: other contents ({len(got.data)} bytes, {len(node.data)} in the log)")
    for here, other, said in ((nodes, there, "one file in the log, not in the folder"),
                              (there, nodes, "one file in the folder, not in the log")):
        names: dict[int, list[str]] = {}
        for path, node in here.items():
            names.setdefault(node.inode, []).append(path)
        out += [f"{said}: {', '.join(paths)}" for paths in names.values() if len({other[p].inode for p in paths if p in other}) > 1]
    return sorted(out)
