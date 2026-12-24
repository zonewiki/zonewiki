"""./run.sh crash: records a server through one run of each kind of write, two
kills and three starts, and checks the recorder and the model on it. It ends
with 0, or with 2 for a HarnessError: what the harness couldn't tell, never
something found wrong with Zonewiki (that will be 1)."""

import io
import json
import os
import random
import sys
import tempfile
import time
from pathlib import Path

from tests import settings
from tests.crash.fsmodel import PROFILES, Log, Node, draw, state, whole
from tests.crash.image import differences, image
from tests.crash.record import Recording, Session, load, record
from tests.crash.trace import HarnessError
from tests.goserver import binary

NOTE = ".git/zonewiki-saved"    # savedNoteName in go/internal/gitstore/savednote.go
CUTS = 10                       # images written for each profile
HOST = {"Host": "localhost:5000"}


def plan(s: Session) -> None:
    def ask(name: str, method: str, path: str, **more) -> None:
        r = s.op(name, lambda: getattr(s.client, method)(path, headers=HOST, **more))
        if r.status_code >= 400:
            raise HarnessError(f"{name} was answered {r.status_code}: {r.get_data(as_text=True)[:300]}")

    def save(text: str) -> None:
        ask("save", "post", "/edit/main/plans", data={"content": f"# Plans\n\n{text}\n", "summary": "s"})

    def by_hand(safely: bool, synced: bool) -> None:
        s.write("main/plans.md", b"# Plans\n\nby hand\n" if safely else b"# Plans\n\nin place\n", safely)
        s.commit("main/plans.md", "by hand", synced)

    s.op("start", s.start)
    save("the first text")
    save("the second text")
    ask("task", "post", "/api/tasks", json={"title": "a task"})
    ask("upload", "post", "/api/upload", data={"file": (io.BytesIO(random.Random(1).randbytes(300_000)), "a.bin")},
        content_type="multipart/form-data")
    s.op("hand edit", lambda: by_hand(True, True))
    save("over the hand edit")
    s.op("hand edit in place", lambda: by_hand(False, False))
    s.op("kill", s.kill)
    s.op("start again", s.start)
    save("after a kill")
    ask("rename", "post", "/rename/main/plans", data={"new_name": "main/deep/er/plans"})
    s.op("kill with its git", lambda: s.kill(group=True))
    s.op("start again", s.start)
    ask("new page", "post", "/edit/main/last", data={"content": "# Last\n", "summary": "s"})
    s.op("stop", s.stop)


def note_times(log: Log) -> int:
    """Every time and size a line of a saved note names is the file's in the
    state right after the line. How many there were."""
    count = 0
    for i, op in enumerate(log.ops):
        if op.kind != "write" or b'"files"' not in op.data:
            continue
        nodes = state(log, whole(log, i + 1))
        path = next((p for p, node in nodes.items() if node.inode == op.inodes[0]), "")
        if path != NOTE and not path.endswith("/" + NOTE):
            continue
        for line in op.data.splitlines():
            for name, said in json.loads(line).get("files", {}).items():
                node = nodes.get(path.removesuffix(NOTE) + name)
                got = node and [node.mtime, len(node.data)]
                if got != said:
                    raise HarnessError(f"{path} names {name} as {said}, the model has {got}")
                count += 1
    return count


def disk_times(nodes: dict[str, Node], real: Path, copy: Path) -> tuple[int, int, float]:
    """How many files' times in copy are real's exactly, of how many, and
    how far off the others are at most (ms). One the saved notes name as real
    has it must be exact."""
    noted = {}
    for path, node in nodes.items():
        if path == NOTE or path.endswith("/" + NOTE):
            for line in node.data.splitlines():
                noted.update({path.removesuffix(NOTE) + f: v for f, v in json.loads(line).get("files", {}).items()})
    exact = files = off = 0
    for path, node in nodes.items():
        if node.kind != "file":
            continue
        want, got = (real / path).stat(), (copy / path).stat()
        files += 1
        exact += want.st_mtime_ns == got.st_mtime_ns
        off = max(off, abs(want.st_mtime_ns - got.st_mtime_ns))
        if noted.get(path) == [want.st_mtime_ns, want.st_size] != [got.st_mtime_ns, got.st_size]:
            raise HarnessError(f"{path}'s time in the image isn't the one its saved note names")
    return exact, files, off / 1e6


def check(rec: Recording, wiki: Path, work: Path) -> None:
    """The recorder's and the model's promises, on a real recording."""
    log = rec.log
    nodes = state(log, whole(log))
    print(f"recorded: {len(rec.marks)} operations, {len(log.ops)} changes and syncs, "
          f"{(rec.folder / 'trace').stat().st_size / 2**20:.0f} MB of trace; left out: {rec.odd or 'nothing'}")
    print(f"self-check: {len(nodes)} entries equal, byte for byte, "
          f"{sum(n.kind == 'file' for n in nodes.values())} of them files")
    print(f"saved notes: {note_times(log)} times and sizes equal")
    # On the disk as in the model, from the recording's folder alone.
    copy = image(load(rec.folder).log, whole(log), work / "whole")
    if wrong := [d for d in differences(nodes, copy) if not d.startswith(".zone/booted: other contents")]:
        raise HarnessError("the image isn't the state it was made of:\n  " + "\n  ".join(wrong[:20]))
    print("image with nothing lost: equal; %d of %d files' times exact, the others up to %.0f ms off" % disk_times(nodes, wiki, copy))
    rng = random.Random(1)
    begun = time.monotonic()
    fewer = 0
    for i in range(CUTS):
        for profile in PROFILES:
            cut = draw(log, rng.randint(1, len(log.ops)), profile, rng)
            left = state(log, cut)
            made = image(log, cut, work / f"{profile}-{i}")
            if wrong := [d for d in differences(left, made) if not d.startswith(".zone/booted: other contents")]:
                raise HarnessError(f"the image of {cut} isn't its state:\n  " + "\n  ".join(wrong[:20]))
            fewer += left != state(log, whole(log, cut.at))
    print(f"cuts: {2 * CUTS} images written, {fewer} of them with something lost, "
          f"{(time.monotonic() - begun) / (2 * CUTS):.2f} s each")


def main() -> int:
    if len(sys.argv) > 1:
        print("./run.sh crash takes no arguments yet: it records one run and checks itself.", file=sys.stderr)
        return 2
    binary()
    os.environ["GOMAXPROCS"] = "2"
    work = Path(tempfile.mkdtemp(prefix="crash-", dir=os.environ.get("ZONE_CRASH_DIR")))
    wiki = work / "wiki"
    wiki.mkdir()
    settings.ZONE_DATA = wiki
    try:
        begun = time.monotonic()
        rec = record(wiki, work / "recording", plan)
        print(f"recorded and read in {time.monotonic() - begun:.0f} s")
        check(rec, wiki, work)
    except HarnessError as e:
        print(f"HARNESS ERROR (not a finding about Zonewiki): {e}", file=sys.stderr)
        server_log = work / "recording" / "server.log"
        if server_log.exists():
            print("The server's log ends:\n" + server_log.read_text(errors="replace")[-3000:], file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main())
