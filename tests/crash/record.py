"""Records a server on a wiki: record() runs a plan of operations against it
under strace; what comes back can be cut at any moment
(tests/crash/fsmodel.py) and written as a folder (tests/crash/image.py)."""

import base64
import json
import select
import subprocess
import threading
from collections.abc import Callable
from dataclasses import dataclass, field
from pathlib import Path
from types import SimpleNamespace

from tests.crash import trace
from tests.crash.fsmodel import Log, durable_from, state, whole
from tests.crash.image import differences, snapshot, write
from tests.crash.trace import HarnessError, Trace
from tests.goserver import REPO, GoClient, binary, _flags, _settings, config_text

LOG_MAX = 256 << 20     # bytes of trace; over it the recording is given up
UNSURE_MAX = 4          # calls cut by a kill that are tried both ways
ORDER_MAX = 150         # seconds an order to the hands may take: a start within its two minutes


@dataclass
class Recording:
    """What a run left in folder: base (the wiki before), trace (strace's
    log), server.log and recording.json. log is the trace read."""
    folder: Path
    top: str                                    # where the wiki lay
    marks: list[dict] = field(default_factory=list)   # each operation: name, begun, ended (the trace's length)
    log: Log | None = None
    odd: dict[str, int] = field(default_factory=dict)
    said: list[tuple[int, str]] = field(default_factory=list)   # as Trace has it

    def read(self, landed: frozenset[int] = frozenset()) -> Trace:
        with open(self.folder / "trace", "rb") as text:
            return trace.read(text, snapshot(self.folder / "base"), self.top, str(REPO), landed)

    def save(self, landed: frozenset[int]) -> None:
        (self.folder / "recording.json").write_text(json.dumps(
            {"top": self.top, "marks": self.marks, "landed": sorted(landed)}, indent=1), encoding="utf-8")


def load(folder: Path) -> Recording:
    """A recording made before, from its folder alone."""
    said = json.loads((folder / "recording.json").read_text(encoding="utf-8"))
    rec = Recording(folder, said["top"], said["marks"])
    got = rec.read(frozenset(said["landed"]))
    rec.log, rec.odd, rec.said = got.log, got.odd, got.said
    return rec


class Session:
    """What a plan works with: client (requests, signed in as
    settings.TEST_USER) and the hands."""

    def __init__(self, hands: subprocess.Popen, log: Path, server_log: Path):
        self._hands, self._log = hands, log
        self.marks: list[dict] = []
        # What GoClient asks of a LiveServer.
        self._live = SimpleNamespace(ensure=self._running, stop=self.stop, log=server_log)
        self._server = None
        self._ordered = threading.Lock()
        self.client = GoClient.on(self._live)

    def _running(self):
        if self._server is None:
            raise HarnessError("a request while no server runs")
        return self._server

    def order(self, do: str, **more):
        """An order to tests/crash/hands.py, done when it returns; one at a
        time, whoever gives it."""
        with self._ordered:
            return self._order(do, more)

    def _order(self, do: str, more: dict):
        try:
            self._hands.stdin.write(json.dumps({"do": do, **more}) + "\n")
            self._hands.stdin.flush()
            if not select.select([self._hands.stdout], [], [], ORDER_MAX)[0]:
                raise HarnessError(f"the hands took over {ORDER_MAX} s to {do}")
            answer = json.loads(self._hands.stdout.readline() or '{"error": "they are gone"}')
        except BrokenPipeError:
            answer = {"error": "they are gone"}
        if "error" in answer:
            raise HarnessError(f"the hands couldn't {do}: {answer['error']}")
        return answer["ok"]

    def start(self) -> None:
        """Starts the server with the settings as they are (tests/settings.py)."""
        said = self.order("start", env=_settings(), flags=_flags(), config=config_text())
        self._server = SimpleNamespace(host=said["host"], port=said["port"],
                                       proc=SimpleNamespace(pid=said["pid"], poll=lambda: None))

    def stop(self) -> int | str:
        """The server's exit code, "late" where it had to be killed."""
        self._server = None
        return self.order("stop")

    def idle(self) -> int | str:
        """Waits until the server, started with ZONE_IDLE_EXIT, has exited: its
        code, "late" where it doesn't."""
        self._server = None
        return self.order("wait", limit=60)

    def kill(self, group: bool = False) -> None:
        """SIGKILL to the server alone (its git goes on), or to both."""
        self._killed = self._server.proc.pid
        self.order("kill", group=group)
        self._server = None

    def settle(self) -> None:
        """After a kill: until the server's git has ended, the locks it left
        old."""
        self.order("settle", group=self._killed, limit=30)

    def write(self, path: str, data: bytes, safely: bool = False) -> None:
        self.order("write", path=path, data=base64.b64encode(data).decode(), safely=safely)

    def delete(self, path: str) -> None:
        self.order("delete", path=path)

    def commit(self, path: str, message: str, synced: bool = True, own: bool = False) -> str:
        return self.order("commit", path=path, message=message, synced=synced, own=own)

    def said(self, since: int = 0) -> str:
        """The servers' log from byte since on."""
        log = self._live.log
        return log.read_bytes()[since:].decode(errors="replace") if log.exists() else ""

    def length(self) -> int:
        """How long the trace is now: Log.at_line of it is the moment. What a
        client was answered before lies within it."""
        size = self._log.stat().st_size
        if size > LOG_MAX:
            raise HarnessError(f"the trace is over {LOG_MAX >> 20} MB")
        return size

    def op(self, name: str, do: Callable):
        """Does one operation and marks where in the trace it lies."""
        begun = self.length()
        result = do()
        self.marks.append({"name": name, "begun": begun, "ended": self.length()})
        return result


def record(wiki: Path, out: Path, plan: Callable[[Session], None]) -> Recording:
    """Runs plan against a server on wiki (settings.ZONE_DATA must be it), all
    of it traced, and checks the trace (self_check). out is made, for the
    recording. A plan starts the server itself."""
    wiki = wiki.resolve()
    if _settings()["ZONE_DATA"] != str(wiki):
        raise HarnessError("settings.ZONE_DATA isn't the wiki to record")
    binary()    # built before the trace
    out.mkdir(parents=True)
    write(state(before := snapshot(wiki), whole(before)), out / "base")
    log = out / "trace"
    hands = subprocess.Popen([*trace.command(log), "python3", "-m", "tests.crash.hands", str(wiki), str(out / "server.log")],
                             cwd=REPO, stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
    session = Session(hands, log, out / "server.log")
    try:
        session.order("stop")   # strace runs, or this says it doesn't
        plan(session)
    finally:
        # Its end of stdin stops the server; strace ends with its last child.
        hands.stdin.close()
        try:
            code = hands.wait(60)
        except subprocess.TimeoutExpired:
            hands.kill()
            hands.wait()
            code = "none in a minute"
        hands.stdout.close()
    if code != 0:
        raise HarnessError(f"the traced run ended with {code}")
    session.length()
    return self_check(Recording(out, str(wiki), session.marks), wiki)


def self_check(rec: Recording, wiki: Path) -> Recording:
    """rec with its log, once that, with nothing lost, is the folder wiki as
    the run left it, byte for byte; else a HarnessError. A call a kill cut
    may have taken effect or not: the later calls and the folder say which.
    Where they leave it open, and a cut could show the difference, that is a
    HarnessError too."""
    first, equal = None, []
    tries: list[frozenset[int]] = [frozenset()]
    for landed in tries:    # grows: the calls cut are met only as the log is read
        try:
            got = rec.read(landed)
            unsure, wrong = got.unsure, differences(state(got.log, whole(got.log)), wiki)
        except HarnessError as e:   # these can't have taken effect, or others must have
            unsure, wrong = e.unsure, [str(e)]
        if unsure > UNSURE_MAX:
            raise HarnessError(f"{unsure} calls were cut by a kill: too many to try")
        tries += [landed | {n} for n in range(max(landed, default=-1) + 1, unsure)]
        if not wrong:
            equal.append((landed, got))
        first = first or wrong
    if not equal:
        raise HarnessError("the log, replayed with nothing lost, isn't the folder:\n  " + "\n  ".join(first[:20]))
    for landed, got in equal:
        if got.unplaced:
            raise HarnessError(f"a call cut by a kill took effect before or after a sync, nothing says which: {got.unplaced[0]}")
    chosen, best = equal[0]
    for landed, got in equal[1:]:
        for n in chosen ^ landed:
            one, other = (got, best) if n in landed else (best, got)
            if differ_once_durable(one.log, other.log, one.landed[n]):
                raise HarnessError(f"nothing says whether a call cut by a kill took effect (the {n + 1}. of them), and a sync covered it")
    rec.log, rec.odd, rec.said = best.log, best.odd, best.said
    rec.save(chosen)
    return rec


def differ_once_durable(one: Log, other: Log, ops: range) -> bool:
    """Whether two readings of one trace differ at a moment from which one's
    ops can't be lost any more. Before it a cut may lose them, so that they
    weren't there is among its states."""
    def there(log: Log, at: int) -> dict:
        return {p: (n.kind, n.mode, n.data) for p, n in state(log, whole(log, at)).items()}

    return any(there(one, at) != there(other, other.at_line(one.ops[at - 1].end)) for i in ops for at in durable_from(one, i))
