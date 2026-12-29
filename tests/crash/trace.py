"""Reads what strace logged of a server, its git and the hands into the model's
Log (tests/crash/fsmodel.py): read(). command() is how strace is started.

strace logs a call when it ends, before its thread goes on. A call another one
cut into is two lines, begun and resumed. Two calls that ran at the same time
may be logged in the other order than they took effect: where a name is missing,
or there against what a call says, the unfinished call that explains it is
taken first (_Reader.need).

A call its process was killed in never says whether it took effect. The reader
is told which did (read's landed), and takes each where its process ended, or
earlier where a later call shows it done. Nothing else is known of its place:
where a sync that would cover it began meanwhile, Trace.unplaced names it.

What can't be told from the log (data copied inside the kernel, a shared
writable mapping, a call not known here) is a HarnessError, never guessed."""

import os
import re
from dataclasses import dataclass, field
from pathlib import Path

from tests.crash.fsmodel import FILE, FOLDER, LINK, Log, touches

STRING_MAX = 8 << 20    # no write is longer; a cut string is a HarnessError

_NAMES = {"rename", "renameat", "renameat2", "link", "linkat", "unlink", "unlinkat", "rmdir", "mkdir", "mkdirat",
          "symlink", "symlinkat", "open", "openat", "openat2", "creat"}
_WRITES = {"write", "pwrite64", "writev", "pwritev", "pwritev2", "ftruncate", "truncate"}
_MODES = {"chmod", "fchmod", "fchmodat", "fchmodat2", "utimensat"}
_SYNCS = {"fsync", "fdatasync", "syncfs", "sync"}
_STATS = {"stat", "lstat", "fstat", "newfstatat", "statx"}
_PROCESS = {"clone", "clone3", "fork", "vfork", "chdir", "fchdir", "umask", "dup", "dup2", "dup3", "fcntl", "lseek"}
# Not replayed: an error where one succeeds on a file of the wiki.
_UNKNOWN = {"copy_file_range", "sendfile", "splice", "ioctl", "mmap", "fallocate", "mknod", "mknodat", "io_uring_setup",
            "io_setup", "sync_file_range", "msync", "utime", "utimes", "futimesat"}
_CLONES = {"clone", "clone3", "fork", "vfork"}


class HarnessError(Exception):
    """The harness can't tell what happened: never a finding about Zonewiki.
    unsure: the calls cut by a kill that a reader had met by then."""

    def __init__(self, said: str, unsure: int = 0):
        super().__init__(said)
        self.unsure = unsure


class Unprinted(HarnessError):
    """strace didn't print an argument, but NULL, its address or a bare number:
    the call's process was killed as it began it."""


def command(log: Path) -> list[str]:
    """strace with its options, the command to trace still to come. read and
    close aren't traced (half the log): a descriptor counts only while the name
    strace gives it lies in the wiki. A copy inside the kernel is refused, so
    that Go and cp read and write instead. Signals are logged for the line that
    says which one a process died of: strace leaves it out with the signal. Go
    sends itself URG all the time."""
    calls = sorted(_NAMES | _WRITES | _MODES | _SYNCS | _STATS | _PROCESS | _UNKNOWN)
    # "?": a call this processor doesn't have (open, on arm64) isn't an error.
    return ["strace", "-f", "-y", "-v", "-ttt", "-xx", "-s", str(STRING_MAX), "-e", "signal=!URG,CHLD", "--seccomp-bpf",
            "-e", "trace=" + ",".join("?" + c for c in calls), "--inject=copy_file_range:error=ENOSYS", "-o", str(log)]


# How a server's lines on a history it mended, or found without commits of its own, begin, as strace prints them.
_MENDED = tuple(b'"' + "".join(f"\\x{b:02x}" for b in words).encode() for words in (b"Zonewiki: a power cut broke the history in ", b"Zonewiki: commits of Zonewiki's in "))

# Lines to calls.

_LINE = re.compile(rb"(\d+) +(\d+\.\d+) (.*)", re.S)
_RESUMED = re.compile(rb"<\.\.\. (\w+|\?\?\?) resumed>(.*)", re.S)
_CALL = re.compile(rb"(\w+)\((.*)", re.S)
_RETURN = re.compile(rb"(.*)\)\s+= (-?\d+|0x[0-9a-f]+|\?)(.*)", re.S)
_UNFINISHED = b" <unfinished ...>"
_DETACHED = b" <detached ...>"      # as unfinished: the process was gone before strace could ask
_GONE = re.compile(rb"\(errno \d{10,}\)")     # so was the answer: no error has such a number
_NO_NAME = (b"???(", b"<... ??? resumed>")
_FD = re.compile(rb"(AT_FDCWD|-?\d+)(?:<(.*)>)?(?:\(deleted\))?", re.S)


@dataclass(slots=True, eq=False)
class Call:
    pid: int
    name: str
    start: int          # where its first line starts in the log, and its last ends
    t0: float
    args: bytes = b""
    ret: int | None = None      # None: never answered, its process was killed in it
    end: int = 0
    t: float = 0.0
    failed: bool = False
    landed: bool = False        # never answered, but took effect
    done: bool = False          # taken before its end (_Reader.need)
    began: int = 0              # the ops there were when it began
    process: "_Process | None" = None   # who made it


def _calls(text) -> list[tuple[str, int, Call | None]]:
    """The log's events in order: ("begin" | "end" | "both", pid, call), and
    ("gone", pid, None) where a process ended."""
    events, open_calls, pos = [], {}, 0
    killed = set()      # processes with a call never answered: they make no other
    for raw in text:
        start, pos = pos, pos + len(raw)
        m = _LINE.fullmatch(raw.rstrip(b"\n"))
        if not m:
            raise HarnessError(f"not a line of strace, at {start}: {raw[:80]!r}")
        pid, t, rest = int(m[1]), float(m[2]), m[3]
        if rest.startswith(b"+++"):
            if call := open_calls.pop(pid, None):
                call.end, call.t = pos, t
                events.append(("end", pid, call))
            events.append(("gone", pid, None))
            killed.discard(pid)
            continue
        if rest.startswith(b"---"):     # a signal
            continue
        if rest.startswith(_NO_NAME) and pid not in open_calls:
            # Killed as it began a call, before strace knew which: the system
            # doesn't begin it any more. If it did, the self-check says so.
            killed.add(pid)
            continue
        if r := _RESUMED.fullmatch(rest):
            call = open_calls.pop(pid, None)
            if call is None or r[1] not in (call.name.encode(), b"???"):
                raise HarnessError(f"a call resumed that never began, at {start}: {raw[:80]!r}")
            body, kind = call.args + r[2], "end"
        elif c := _CALL.fullmatch(rest):
            if pid in open_calls or pid in killed:
                raise HarnessError(f"a call after a call that never ended, at {start}: {raw[:80]!r}")
            call, body, kind = Call(pid, c[1].decode(), start, t), c[2], "both"
            if body.endswith((_UNFINISHED, _DETACHED)):
                call.args = body.removesuffix(_UNFINISHED).removesuffix(_DETACHED)
                open_calls[pid] = call
                events.append(("begin", pid, call))
                continue
        else:
            raise HarnessError(f"not a line of strace, at {start}: {raw[:80]!r}")
        r = _RETURN.fullmatch(body)
        if not r:
            raise HarnessError(f"a call without its answer, at {start}: {raw[:80]!r}")
        call.args, call.end, call.t = r[1].removesuffix(_UNFINISHED), pos, t
        if r[2] == b"?" and r[3].strip().startswith(b"ERESTART"):
            call.failed = True      # interrupted, to be made again
        elif r[2] == b"?" and r[3].strip() in (b"", b"<unavailable>") or _GONE.fullmatch(r[3].strip()):
            killed.add(pid)
        elif r[2] == b"?":
            raise HarnessError(f"an answer not known here, at {start}: {raw[-80:]!r}")
        else:
            call.ret = int(r[2], 16 if r[2].startswith(b"0x") else 10)      # umask gives 022
            call.failed = call.ret < 0
        events.append((kind, pid, call))
    for call in open_calls.values():
        raise HarnessError(f"a call never ended, nor did its process, at {call.start}: {call.name}")
    return events


# Who held a git's index lock as a server's git met it.

_REFUSED = re.compile(rb"Zonewiki: [A-Z]+ (/\S+): nothing was changed: .* failed: fatal: Unable to create '(/[^'\n]+/\.git/index\.lock)': File exists\.")


@dataclass(frozen=True)
class HeldOut:
    """A request the server refused as another git held an index's lock."""
    at: int         # where in the trace its log says so
    path: str       # the request's
    lock: str
    met: int        # where in the trace its git met the lock
    held: float     # seconds from its making to its going, or to the refusal where it was still there


@dataclass(slots=True)
class _Held:
    by: int
    made: float
    gone: float | None = None


def held_out(text) -> list[HeldOut]:
    """Those of a trace (its lines) whose lock was made by a git the hands
    began: the last to make it before the server's git couldn't. The hands are
    the trace's first process, and a git of the server's is never their child;
    a server is, and is told by what it says in its log."""
    events, out = _calls(text), []
    hands = events[0][1] if events else 0
    child: dict[int, int] = {}          # a process or thread: the hands' child it comes from
    servers = {0}
    maker: dict[str, _Held] = {}        # a lock: who made it last
    met: dict[str, tuple[int, _Held]] = {}  # a lock: where a git met it last, and who had made it
    for kind, pid, call in events:
        if kind not in ("end", "both") or call.ret is None:
            continue
        if call.name in _CLONES and call.ret > 0:
            child[call.ret] = call.ret if pid == hands else child.get(pid, 0)
        elif call.name == "openat" and b"O_EXCL" in call.args:
            its = _named(*_split(call.args)[:2])
            if not call.failed:
                maker[its] = _Held(pid, call.t)
            elif child.get(pid) != pid:
                met[its] = call.start, maker.get(its, _Held(0, call.t))
        elif call.name in _TAKES and not call.failed:
            args = _split(call.args)
            its = _named(*args[:2]) if call.name not in ("rename", "unlink") else os.fsdecode(_string(args[0]))
            for name in [its] if its.startswith("/") else [n for n in maker if n.endswith(f"/{its}")]:      # its folder isn't said: any it may be
                if name in maker and maker[name].gone is None:
                    maker[name].gone = call.t
        elif call.name == "write" and (told := _string(_split(call.args)[1])).startswith(b"Zonewiki: "):
            servers.add(child.get(pid, 0))
            if not (said := _REFUSED.match(told)):
                continue
            lock = os.fsdecode(said[2])
            began, its = met.get(lock, (0, _Held(0, call.t)))
            if child.get(its.by) == its.by and its.by not in servers:
                out.append(HeldOut(call.start, os.fsdecode(said[1]), lock, began, (call.t if its.gone is None else its.gone) - its.made))
    return out


_TAKES = {"rename", "renameat", "renameat2", "unlink", "unlinkat"}      # what takes a lock away


def _named(at: bytes, name: bytes) -> str:
    """The file a call names, in the folder at."""
    return os.path.join(os.fsdecode(_unhex(_FD.fullmatch(at)[2] or b"")), os.fsdecode(_string(name)))


def _split(args: bytes) -> list[bytes]:
    """The arguments. Every string and name is in hex (-xx), so a comma or a
    bracket is strace's own."""
    out, depth, cur = [], 0, []
    for part in re.split(rb"([\[\]{}(),])", args):
        if part in (b"[", b"{", b"("):
            depth += 1
        elif part in (b"]", b"}", b")"):
            depth -= 1
        elif part == b"," and depth == 0:
            out.append(b"".join(cur).strip())
            cur = []
            continue
        cur.append(part)
    out.append(b"".join(cur).strip())
    return out


def _unhex(b: bytes) -> bytes:
    return bytes.fromhex(b.replace(b"\\x", b"").decode()) if b.startswith(b"\\x") else b


def _string(arg: bytes) -> bytes:
    if arg == b"NULL" or arg.startswith(b"0x"):
        raise Unprinted(f"not a whole string: {arg!r}")
    if not (arg.startswith(b'"') and arg.endswith(b'"')):
        raise HarnessError(f"not a whole string: {arg[:40]!r}…{arg[-10:]!r}")
    return _unhex(arg[1:-1])


# Calls to ops.

@dataclass(slots=True)
class _Open:
    inode: int
    append: bool
    pos: int = 0


@dataclass(slots=True)
class _Where:
    cwd: str
    umask: int = 0o022


@dataclass(slots=True)
class _Process:
    fds: dict[int, _Open]
    where: _Where


@dataclass(slots=True)
class Trace:
    log: Log
    unsure: int                                 # calls on the wiki whose process was killed in them
    odd: dict[str, int] = field(default_factory=dict)   # what was left out, how often
    landed: dict[int, range] = field(default_factory=dict)      # those of them that took effect: their ops
    unplaced: list[str] = field(default_factory=list)   # those that may lie before or after a sync that began meanwhile
    said: list[tuple[int, str]] = field(default_factory=list)   # what the servers logged of a history they mended, each with its end in the trace


class _Reader:
    def __init__(self, log: Log, top: str, cwd: str, landed: frozenset[int]):
        self.log, self.top, self.cwd, self.landed = log, top, cwd, landed
        self.processes: dict[int, _Process] = {}
        self.pending: dict[int, Call] = {}
        self.unsure = 0
        self.odd: dict[str, int] = {}
        self.took: dict[int, tuple[Call, range]] = {}   # of landed: the call and its ops
        self.numbers: dict[Call, int] = {}      # each unsure call's, in landed
        self.first = True
        self.now: Call | None = None    # the call being taken: its end is the ops' moment
        self.said: list[tuple[int, str]] = []

    # Processes.

    def process(self, pid: int, clones: list[Call], at: int) -> _Process:
        """The process that made a call at `at` in the log."""
        if pid not in self.processes:
            begun = [c for c in clones if c.start < at and not c.done]
            maker = next((c for c in begun if c.ret == pid), None)
            # A server killed while it started its git: the git goes on, and
            # the clone never said its number.
            maker = maker or next((c for c in begun if c.ret is None), None)
            if maker:
                maker.ret = pid
                self.child(maker)
            elif not self.first:
                raise HarnessError(f"process {pid} came from nowhere")
            else:
                self.processes[pid] = _Process({}, _Where(self.cwd))
            self.first = False
        return self.processes[pid]

    def child(self, clone: Call) -> None:
        clone.done = True
        parent = clone.process      # gone by now, where it was killed
        self.processes[clone.ret] = _Process(
            parent.fds if b"CLONE_FILES" in clone.args else dict(parent.fds),
            parent.where if b"CLONE_FS" in clone.args else _Where(parent.where.cwd, parent.where.umask))

    # Paths.

    def parts(self, path: str) -> list[str] | None:
        """A path below the wiki's folder as its names; None outside it."""
        path = os.path.normpath(path)
        if path == self.top:
            return []
        return path[len(self.top) + 1:].split("/") if path.startswith(self.top + "/") else None

    def path(self, call: Call, args: list[bytes], i: int, at: int | None) -> list[str] | None:
        """The path in args[i], relative to the folder in args[at], or to the
        process's where the call names none."""
        base = self.processes[call.pid].where.cwd
        if at is not None and (name := _FD.fullmatch(args[at])) and name[2] is not None:
            base = os.fsdecode(_unhex(name[2]))
        return self.parts(os.path.join(base, os.fsdecode(_string(args[i]))))

    def find(self, parts: list[str]) -> int | None:
        n = 0
        for name in parts:
            n = self.log.live.get(n, {}).get(name)
            if n is None:
                return None
        return n

    def names(self, call: Call) -> list[list[str]]:
        """The paths in the wiki a call of _NAMES gives or takes a name."""
        args, name = _split(call.args), call.name
        if name in ("rename", "link"):
            where = [(0, None), (1, None)]
        elif name in ("renameat", "renameat2", "linkat"):
            where = [(1, 0), (3, 2)]
        elif name in ("symlink", "symlinkat"):
            where = [(1, None)] if name == "symlink" else [(2, 1)]
        elif name in ("open", "creat", "mkdir", "unlink", "rmdir"):
            where = [(0, None)]
        else:
            where = [(1, 0)]
        return [p for i, at in where if (p := self.path(call, args, i, at)) is not None]

    def waiting(self, parts: list[str]) -> Call | None:
        """A call that has begun, not ended and succeeds, on this name or
        on a folder over it."""
        for call in self.pending.values():
            if call.name in _NAMES and not call.done and not call.failed and (call.ret is not None or call.landed) \
                    and call is not self.now:
                if call.name in ("open", "openat", "openat2") and b"O_CREAT" not in call.args:
                    continue
                if any(p == parts[:len(p)] for p in self.names(call)):
                    return call
        return None

    def need(self, parts: list[str], there: bool = True) -> int | None:
        """The inode of a name that must be there, or None where it must not:
        what else is so took effect in a call not ended yet."""
        while ((n := self.find(parts)) is not None) != there:
            call = self.waiting(parts)
            if call is None:
                raise HarnessError(f"{'/'.join(parts)} is {'not ' if there else ''}there")
            self.count("calls taken before their end")
            call.done = True
            self.take(call)
        return n

    def folder(self, parts: list[str]) -> int:
        if not parts:
            raise HarnessError("the wiki's own folder was made, moved or removed")
        return self.need(parts[:-1])

    def file(self, call: Call, arg: bytes) -> _Open | None:
        """The open file of the wiki a descriptor is; None for any other."""
        m = _FD.fullmatch(arg)
        fds = self.processes[call.pid].fds
        if not m or m[1] == b"AT_FDCWD":
            return None
        if m[2] is None and call.name in _SYNCS | _WRITES | _MODES:
            raise Unprinted(f"{call.name} on a descriptor without a name")
        if m[2] is None or self.parts(os.fsdecode(_unhex(m[2]))) is None:
            # Another file's number by now: its close isn't in the log.
            fds.pop(int(m[1]), None)
            return None
        if int(m[1]) not in fds:
            if call.name in _STATS or call.name in _PROCESS:
                return None
            raise HarnessError(f"{call.name} on a descriptor whose opening isn't in the log: {os.fsdecode(_unhex(m[2]))}")
        return fds[int(m[1])]

    def count(self, what: str) -> None:
        self.odd[what] = self.odd.get(what, 0) + 1

    # Each call.

    def when(self, call: Call) -> tuple:
        """The model's `when` of call; taken before its end, it ended by now."""
        last = self.now if self.now and self.now is not call else call
        return last.t, call.t0, call.began, call.start, last.end

    def begin(self, call: Call) -> None:
        call.began = len(self.log.ops)
        call.process = self.processes[call.pid]
        self.pending[call.pid] = call
        if call.ret is None and not call.failed and self.may_change(call):
            self.numbers[call] = self.unsure
            call.landed = self.unsure in self.landed
            self.unsure += 1

    def end(self, call: Call) -> None:
        self.pending.pop(call.pid, None)
        if call.done or call.failed:
            return
        self.now = call
        if call.ret is not None or call.landed:
            self.take(call)
        self.now = None

    def may_change(self, call: Call) -> bool:
        """changes, of a call never answered. One whose arguments weren't
        printed may have been on the wiki or not: it is one of the unsure, and
        as its taking effect can't be replayed, only a folder without it is
        accounted for."""
        try:
            return self.changes(call)
        except Unprinted:
            self.count("killed calls whose arguments weren't printed")
            return True

    def changes(self, call: Call) -> bool:
        """Whether call, had it succeeded, changed the wiki."""
        if call.name not in _NAMES | _WRITES | _MODES:
            return False
        args = _split(call.args)
        if call.name in _NAMES:
            return bool(self.names(call)) and not (call.name.startswith("open") and b"O_CREAT" not in call.args
                                                   and b"O_TRUNC" not in call.args)
        if args[0].startswith(b'"'):
            return self.path(call, args, 0, None) is not None
        if len(args) > 1 and call.name in ("fchmodat", "fchmodat2", "utimensat") and args[1].startswith(b'"'):
            return self.path(call, args, 1, 0) is not None
        return self.file(call, args[0]) is not None

    def take(self, call: Call) -> None:
        before = len(self.log.ops)
        self.replay(call)
        if call.landed:
            self.took[self.numbers[call]] = call, range(before, len(self.log.ops))

    def unplaced(self) -> list[str]:
        """The killed calls beside which a sync began that covers what they
        changed: it did, or came too early, and nothing says which."""
        ops, out = self.log.ops, []
        for call, own in self.took.values():
            for i in own:
                if any(call.start < s.start < ops[i].end and touches(ops[i], s) for s in ops):
                    out.append(f"{call.name}, at {call.start} in the log")
                    break
        return out

    def replay(self, call: Call) -> None:
        args, name = _split(call.args), call.name
        if name in _NAMES:
            {"o": self.open, "c": self.open, "r": self.rename, "l": self.link, "s": self.symlink, "u": self.remove,
             "m": self.mkdir}[name[0] if name != "rmdir" else "u"](call, args)
        elif name in _WRITES:
            self.write(call, args)
        elif name in _MODES:
            self.meta(call, args)
        elif name in _STATS:
            self.stat(call, args)
        elif name in _SYNCS:
            f = None if name == "sync" else self.file(call, args[0])
            if name == "sync" or f and name == "syncfs":
                self.log.syncall(self.when(call))
            elif f:
                self.log.sync(self.when(call), f.inode)
        elif name in _PROCESS:
            self.own(call, args)
        elif name in _UNKNOWN:
            self.unknown(call, args)
        else:
            raise HarnessError(f"a call not known here: {name}")

    def open(self, call: Call, args: list[bytes]) -> None:
        i, at = (0, None) if call.name in ("open", "creat") else (1, 0)
        parts, how = self.path(call, args, i, at), b" ".join(args[i + 1:])
        fds = self.processes[call.pid].fds
        fds.pop(call.ret, None)
        if parts is None:
            return
        if call.name == "creat":
            how = b"O_CREAT|O_TRUNC " + how
        if b"O_TMPFILE" in how:
            raise HarnessError("O_TMPFILE isn't replayed")
        # O_SYNC contains O_DSYNC; each write would be a sync.
        if re.search(rb"O_D?SYNC", how):
            raise HarnessError("O_SYNC isn't replayed")
        if b"O_CREAT" not in how:
            n = self.need(parts)
        elif b"O_EXCL" in how:
            n = self.need(parts, there=False)
        else:
            self.folder(parts)
            n = self.find(parts)
        if n is None:
            mode = int(re.findall(rb"mode=(0[0-7]*)" if call.name == "openat2" else rb"\b0[0-7]*\b", how)[-1], 8)
            n = self.log.make(self.when(call), self.folder(parts), parts[-1], FILE, mode & ~self.processes[call.pid].where.umask)
        elif self.log.inodes[n].kind == LINK:
            raise HarnessError(f"opened through a link: {'/'.join(parts)}")
        elif b"O_TRUNC" in how:
            self.log.resize(self.when(call), n, 0)
        if call.ret is not None:
            fds[call.ret] = _Open(n, b"O_APPEND" in how)

    def two(self, call: Call, args: list[bytes]) -> tuple[list[str], list[str]] | None:
        ats = call.name not in ("rename", "link")
        old = self.path(call, args, *((1, 0) if ats else (0, None)))
        new = self.path(call, args, *((3, 2) if ats else (1, None)))
        if old is None and new is None:
            return None
        if old is None or new is None:
            raise HarnessError(f"{call.name} into the wiki or out of it")
        return old, new

    def rename(self, call: Call, args: list[bytes]) -> None:
        if both := self.two(call, args):
            old, new = both
            if len(args) > 4 and b"WHITEOUT" in args[4]:
                raise HarnessError("RENAME_WHITEOUT isn't replayed")
            swap = len(args) > 4 and b"EXCHANGE" in args[4]
            self.need(old)
            to = self.folder(new)
            if swap:
                self.need(new)
            self.log.rename(self.when(call), self.folder(old), old[-1], to, new[-1], swap)

    def link(self, call: Call, args: list[bytes]) -> None:
        if both := self.two(call, args):
            old, new = both
            n = self.need(old)
            self.need(new, there=False)
            self.log.link(self.when(call), n, self.folder(new), new[-1])

    def symlink(self, call: Call, args: list[bytes]) -> None:
        parts = self.path(call, args, *((1, None) if call.name == "symlink" else (2, 1)))
        if parts is not None:
            self.need(parts, there=False)
            self.log.make(self.when(call), self.folder(parts), parts[-1], LINK, 0o777, _string(args[0]))

    def mkdir(self, call: Call, args: list[bytes]) -> None:
        i, at = (0, None) if call.name == "mkdir" else (1, 0)
        parts = self.path(call, args, i, at)
        if parts is not None:
            self.need(parts, there=False)
            mode = int(args[i + 1], 8) & ~self.processes[call.pid].where.umask
            self.log.make(self.when(call), self.folder(parts), parts[-1], FOLDER, mode)

    def remove(self, call: Call, args: list[bytes]) -> None:
        parts = self.path(call, args, *((1, 0) if call.name == "unlinkat" else (0, None)))
        if parts is not None:
            n = self.need(parts)
            for name in list(self.log.live.get(n, ())):     # a folder goes only once it is empty
                self.need([*parts, name], there=False)
            self.log.remove(self.when(call), self.folder(parts), parts[-1])

    def write(self, call: Call, args: list[bytes]) -> None:
        name = call.name
        if name == "truncate":
            parts = self.path(call, args, 0, None)
            if parts is not None:
                self.log.resize(self.when(call), self.need(parts), int(args[1]))
            return
        f = self.file(call, args[0])
        if f is None:
            if name == "write" and args[1].startswith(_MENDED):
                self.said.append((call.end, _string(args[1]).decode(errors="replace")))
            return
        if name == "ftruncate":
            self.log.resize(self.when(call), f.inode, int(args[1]))
            return
        if name in ("write", "pwrite64"):
            data = _string(args[1])
        else:
            data = b"".join(_string(s) for s in re.findall(rb'iov_base=("[^"]*"(?:\.\.\.)?)', args[1]))
        if name == "pwritev2" and args[-1] != b"0":
            raise HarnessError("pwritev2 with flags isn't replayed")
        if call.ret is not None:
            if len(data) < call.ret:
                raise HarnessError(f"{call.name}'s data isn't whole in the log")
            data = data[:call.ret]
        if f.append:
            offset = self.log.inodes[f.inode].size
        else:
            offset = int(args[3]) if name.startswith("p") else f.pos
        self.log.write(self.when(call), f.inode, offset, data)
        if not name.startswith("p"):
            f.pos = offset + len(data)

    def meta(self, call: Call, args: list[bytes]) -> None:
        """chmod and utimensat."""
        name = call.name
        if name == "fchmod" or name == "utimensat" and not args[1].startswith(b'"'):
            f = self.file(call, args[0])
            n = f and f.inode
        else:
            parts = self.path(call, args, *((0, None) if name == "chmod" else (1, 0)))
            n = None if parts is None else self.need(parts)
        if n is None:
            return
        if name != "utimensat" and self.log.inodes[n].kind == LINK:
            raise HarnessError("a mode set through a link")
        if name == "fchmod" or name == "chmod":
            self.log.chmod(self.when(call), n, int(args[1], 8))
        elif name != "utimensat":
            self.log.chmod(self.when(call), n, int(args[2], 8))
        elif args[2] == b"NULL":
            self.log.utime(self.when(call), n, None)
        else:
            mtime = _split(args[2][1:-1])[1]
            if b"UTIME_NOW" in mtime:
                self.log.utime(self.when(call), n, None)
            elif b"UTIME_OMIT" not in mtime:
                self.log.utime(self.when(call), n, _ns(mtime))

    def stat(self, call: Call, args: list[bytes]) -> None:
        name = call.name
        i = {"fstat": 1, "stat": 1, "lstat": 1, "newfstatat": 2, "statx": 4}[name]
        by_path = name != "fstat" and args[0 if name in ("stat", "lstat") else 1] != b'""'
        if by_path:
            parts = self.path(call, args, *((0, None) if name in ("stat", "lstat") else (1, 0)))
            if parts is None or self.waiting(parts):
                return
            n = self.find(parts)
        else:
            f = self.file(call, args[0])
            n = f and f.inode
        if n is None:
            return
        got = re.search(rb"stx?_ino=(\d+)", args[i])
        mode = re.search(rb"stx?_mode=(S_IF\w+)", args[i])
        inode = self.log.inodes[n]
        if not got or not mode or mode[1] != {FILE: b"S_IFREG", FOLDER: b"S_IFDIR", LINK: b"S_IFLNK"}[inode.kind]:
            self.count("stats that don't fit")
            return
        if inode.real not in (None, int(got[1])):
            self.count("stats of another inode")
            return
        inode.real = int(got[1])
        if m := re.search(rb"st_mtime=(-?\d+)", args[i]):
            nsec = re.search(rb"st_mtime_nsec=(\d+)", args[i])
            mtime = int(m[1]) * 10**9 + (int(nsec[1]) if nsec else 0)
        else:
            mtime = _ns(re.search(rb"stx_mtime=(\{[^}]*\})", args[i])[1])
        self.log.saw(n, mtime, call.start, call.end)

    def own(self, call: Call, args: list[bytes]) -> None:
        """What changes the process alone."""
        me, name = self.processes[call.pid], call.name
        if name in _CLONES:
            if call.ret:
                self.child(call)
        elif name == "chdir":
            me.where.cwd = os.path.normpath(os.path.join(me.where.cwd, os.fsdecode(_string(args[0]))))
        elif name == "fchdir":
            me.where.cwd = os.fsdecode(_unhex(_FD.fullmatch(args[0])[2]))
        elif name == "umask":
            me.where.umask = int(args[0], 8)
        elif name == "lseek":
            if f := self.file(call, args[0]):
                f.pos = call.ret
        elif name == "fcntl" and not args[1].startswith(b"F_DUPFD"):
            if args[1] == b"F_SETFL" and b"O_APPEND" in args[2] and (f := self.file(call, args[0])):
                f.append = True
        else:   # dup, dup2, dup3, F_DUPFD
            f = self.file(call, args[0])
            me.fds.pop(call.ret, None)
            if f:
                me.fds[call.ret] = f

    def unknown(self, call: Call, args: list[bytes]) -> None:
        name = call.name
        if name == "ioctl":
            on = b"FICLONE" in args[1] or b"FIDEDUPERANGE" in args[1]
            on = on and self.file(call, args[0]) is not None
        elif name == "mmap":
            on = b"PROT_WRITE" in args[2] and b"MAP_SHARED" in args[3] and self.file(call, args[4]) is not None
        elif name in ("copy_file_range", "splice"):
            on = self.file(call, args[2]) is not None
        elif name in ("mknod", "utime", "utimes"):
            on = self.path(call, args, 0, None) is not None
        elif name in ("mknodat", "futimesat"):
            on = self.path(call, args, 1, 0) is not None
        elif name in ("io_uring_setup", "io_setup", "msync"):
            on = True       # nothing in them says which file
        else:   # sendfile, fallocate, sync_file_range
            on = self.file(call, args[0]) is not None
        if on:
            raise HarnessError(f"{name} on a file of the wiki isn't replayed")


def _ns(spec: bytes) -> int:
    sec, nsec = re.search(rb"tv_sec=(-?\d+)", spec), re.search(rb"tv_nsec=(\d+)", spec)
    return int(sec[1]) * 10**9 + int(nsec[1])


def read(text, base: Log, top: str, cwd: str = "/", landed: frozenset[int] = frozenset()) -> Trace:
    """What strace logged (its lines, as bytes) added to base, the wiki's
    folder top as it was before. cwd is the first process's folder. landed
    names the calls a kill left unanswered that took effect (Trace.unsure of
    them): self_check in tests/crash/record.py finds which."""
    events = _calls(text)
    clones: list[Call] = []
    for kind, _, call in events:
        if call and kind != "end" and call.name in _CLONES and call.ret != 0 and not call.failed:
            clones.append(call)
    r = _Reader(base, top, cwd, landed)
    for kind, pid, call in events:
        try:
            if kind == "gone":
                r.processes.pop(pid, None)
                continue
            r.process(pid, clones, call.start)
            if kind != "end":
                r.begin(call)
            if kind != "begin":
                r.end(call)
        except HarnessError as e:
            raise HarnessError(f"{e} ({_where(pid, call)})", r.unsure) from None
        except (AssertionError, AttributeError, IndexError, KeyError, TypeError, ValueError) as e:
            raise HarnessError(f"not understood: {e!r} ({_where(pid, call)})", r.unsure) from e
    if events:
        base.ended = max(c.t for _, _, c in events if c) if any(c for _, _, c in events) else None
    return Trace(base, r.unsure, r.odd, {n: own for n, (_, own) in r.took.items()}, r.unplaced(), r.said)


def _where(pid: int, call: Call | None) -> str:
    if call is None:
        return f"process {pid}'s end"
    args = re.sub(rb"(?:\\x[0-9a-f]{2})+", lambda m: _unhex(m[0])[:200], call.args[:4000])
    return f"process {pid}: {call.name}({args[:400].decode('utf-8', 'replace')}, at {call.start} in the log"
