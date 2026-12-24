"""The model of a power cut: which states of a folder a file system may leave.

Pure: no server, no trace, no disk. A Log holds a folder as it was and, in
order, every change made to it and every sync (tests/crash/trace.py reads one
from strace; a test writes one by hand). A Cut picks a moment and what is lost
there; state(log, cut) is the folder that is left.

What survives a cut before op `at`:

1. Names and modes: every op before `commit`, the last commit of the file
   system's journal or transaction.
2. What a sync that had finished made durable, as it was when the sync began:
   a folder's entries, its mode and its own name; a file's data, its mode and
   the names it had.
3. With each op kept, what it rests on: the earlier ops on the same name and on
   the same inode, and the making of its folder. A rename is one op: whole on
   both sides or not there at all. A folder's removal rests on all that was
   done in it, or a file moved out of it before would be lost from both.
4. All that is older than AGE seconds.

The profiles differ in how early `commit` may be. JOURNAL (ext4, XFS: one log,
in order): not before the last op on any inode a finished sync covered, as that
inode was when the sync began, so a sync of what hasn't changed moves nothing.
TREE (btrfs): anywhere, as a sync writes only its own file or folder ahead of
the transaction.

A file's data goes its own way, whatever `commit` is: what was written since its
last sync is there whole, not at all, or up to a 4 KiB step (WHOLE, SYNCED,
COMMITTED, EMPTY, CUT). What a sync covered is never touched, and a truncation
the commit has is never undone.

Not modelled: disks that lie about a flush, damaged journals, file systems
that lose the name of a synced file.

States a real cut may leave that are never drawn:
- zeros where data hadn't landed yet, in a file of its full length;
- what an earlier write left where a later one not synced either followed (an
  earlier cut draws it);
- the old text under the new time, in a file written over in place (SYNCED
  gives the old time with it)."""

import random
from dataclasses import dataclass, field

AGE = 40.0      # seconds: the spec's "about half a minute", with some room
STEP = 4096     # the data of a file is cut at a page

JOURNAL, TREE = "journal", "tree"
PROFILES = (JOURNAL, TREE)

WHOLE = "whole"     # all that was written
SYNCED = "synced"   # as last synced, or as it was when the log began; empty for a new file
EMPTY = "empty"     # as its last truncation left it, nothing written since
COMMITTED = "committed"     # as the last truncation before the commit left it, where another followed
CUT = "cut"         # what was written since lands only up to an offset

FILE, FOLDER, LINK = "file", "folder", "link"


@dataclass(slots=True)
class Inode:
    kind: str
    mode: int
    data: bytes = b""       # a file's at the log's start, a link's target
    mtime: int = 0          # ns, at the log's start
    size: int = 0           # with nothing lost, as the log goes on
    real: int | None = None # its number on the disk the log was made on, once known


@dataclass(slots=True)
class Op:
    """One change or one finished sync. t is when it ended (s), t0 when it
    began; began is how many ops had ended when it began; start and end are
    where in the log's text it began and ended. These five are a method's
    `when`."""
    kind: str                                   # name, write, resize, mode, time, sync, syncall
    t: float
    t0: float
    began: int
    start: int
    end: int
    slots: tuple[tuple[int, str, int | None], ...] = ()   # name: folder, name, the inode there from now on
    inodes: tuple[int, ...] = ()                # name: those that gain or lose a name; else the one changed
    made: int | None = None                     # name: the inode this op makes
    gone: tuple[int, ...] = ()                  # name: folders this op removes
    above: tuple[int, ...] = ()                 # name: a moved folder's new folder and those over it
    offset: int = 0                             # write; resize: the new size
    data: bytes = b""
    mode: int = 0
    mtime: int | None = None                    # time: ns, None for now
    seen: dict[int, list[tuple[int, int]]] = field(default_factory=dict)  # inode: (end, mtime ns) of stats after it


@dataclass(slots=True)
class Keep:
    """What is left of one file's data not synced yet; offset is CUT's."""
    how: str
    offset: int = 0


@dataclass(slots=True)
class Cut:
    """A power cut just before op `at`, `time` its moment (None: right after
    the op before). commit: the ops before it survive (1 above). data: by
    inode; a file not in it is WHOLE. young_locks is the image's
    (tests/crash/image.py)."""
    at: int
    profile: str
    commit: int
    data: dict[int, Keep] = field(default_factory=dict)
    time: float | None = None
    young_locks: bool = False


@dataclass(slots=True)
class Node:
    """One entry of a state."""
    kind: str
    mode: int
    data: bytes     # a link's: its target
    mtime: int      # ns
    inode: int      # two names of one file share it


class Log:
    """A folder and what was done to it. The folder itself is inode 0. The
    methods add an op at the end; live holds each folder's entries with nothing
    lost."""

    def __init__(self, mode: int = 0o755):
        self.inodes: dict[int, Inode] = {0: Inode(FOLDER, mode)}
        self.base: dict[int, dict[str, int]] = {0: {}}
        self.live: dict[int, dict[str, int]] = {0: {}}
        self.over: dict[int, int] = {}          # a folder's folder, with nothing lost
        self.ops: list[Op] = []
        self.last: dict[int, Op] = {}           # an inode's last op that set its mtime
        self.ended: float | None = None         # when the log ends, if later than its last op

    # As it was when the log began.

    def there(self, folder: int, name: str, inode: Inode | int) -> int:
        """An entry the folder had from the start; an int is an inode there
        already, a second name of it."""
        assert not self.ops
        n = inode
        if isinstance(inode, Inode):
            n = self._new(inode)
            inode.size = len(inode.data)
            if inode.kind == FOLDER:
                self.base[n] = {}
                self.over[n] = folder
        self.base[folder][name] = self.live[folder][name] = n
        return n

    def _new(self, inode: Inode) -> int:
        n = len(self.inodes)
        self.inodes[n] = inode
        if inode.kind == FOLDER:
            self.live[n] = {}
        return n

    # Changes.

    def _add(self, op: Op, stamps: tuple[int, ...] = ()) -> Op:
        self.ops.append(op)
        for n in stamps:
            if n in self.last and n in self.last[n].seen:
                # A stat that ended after this op began may have seen this one.
                self.last[n].seen[n] = [s for s in self.last[n].seen[n] if s[0] <= op.start]
            self.last[n] = op
        return op

    def _name(self, when, slots, **more) -> Op:
        """slots applied to live as one op."""
        touched, gone = [], []
        for folder, name, n in slots:
            was = self.live[folder].get(name)
            for x in (was, n):
                if x is not None and x not in touched:
                    touched.append(x)
        for folder, name, n in slots:
            if n is None:
                self.live[folder].pop(name)
            else:
                self.live[folder][name] = n
        for folder, name, n in slots:
            if n is not None and self.inodes[n].kind == FOLDER:
                self.over[n] = folder
        named = {n for _, _, n in slots}
        for n in touched:
            if self.inodes[n].kind == FOLDER and n not in named:
                gone.append(n)
        return self._add(Op("name", *when, slots=tuple(slots), inodes=tuple(touched), gone=tuple(gone), **more),
                         tuple({f for f, _, _ in slots} | ({more["made"]} if more.get("made") else set())))

    def make(self, when, folder: int, name: str, kind: str, mode: int, target: bytes = b"") -> int:
        """A new file, folder or link."""
        n = self._new(Inode(kind, mode, target))
        self._name(when, [(folder, name, n)], made=n)
        return n

    def link(self, when, n: int, folder: int, name: str) -> None:
        self._name(when, [(folder, name, n)])

    def remove(self, when, folder: int, name: str) -> None:
        self._name(when, [(folder, name, None)])

    def rename(self, when, folder: int, name: str, to: int, new: str, swap: bool = False) -> None:
        n, there = self.live[folder][name], self.live[to].get(new)
        if n == there:      # two names of one file, or the same: the system does nothing
            return
        slots = [(folder, name, there if swap else None), (to, new, n)]
        moved = [f for x, f in ((n, to), (there if swap else None, folder))
                 if x is not None and self.inodes[x].kind == FOLDER]
        above = []
        for f in moved:
            while f is not None:
                above.append(f)
                f = self.over.get(f)
        self._name(when, slots, above=tuple(above))

    def write(self, when, n: int, offset: int, data: bytes) -> None:
        if data:
            self.inodes[n].size = max(self.inodes[n].size, offset + len(data))
            self._add(Op("write", *when, inodes=(n,), offset=offset, data=data), (n,))

    def resize(self, when, n: int, size: int) -> None:
        self.inodes[n].size = size
        self._add(Op("resize", *when, inodes=(n,), offset=size), (n,))

    def chmod(self, when, n: int, mode: int) -> None:
        self._add(Op("mode", *when, inodes=(n,), mode=mode & 0o7777))     # git gives a file's whole st_mode

    def utime(self, when, n: int, mtime: int | None) -> None:
        self._add(Op("time", *when, inodes=(n,), mtime=mtime), (n,))

    def sync(self, when, n: int) -> None:
        """A finished sync of a file or folder."""
        self._add(Op("sync", *when, inodes=(n,)))

    def syncall(self, when) -> None:
        """A finished sync of the whole file system."""
        self._add(Op("syncall", *when))

    def saw(self, n: int, mtime: int, start: int, end: int) -> None:
        """A stat, begun and ended there in the log, gave n this mtime: the last
        op that set it before the stat began set it to that."""
        if n in self.last and self.last[n].end <= start:
            self.last[n].seen.setdefault(n, []).append((end, mtime))

    def at_line(self, end: int) -> int:
        """The cut right after what the log held at length `end`."""
        return next((i for i, op in enumerate(self.ops) if op.end > end), len(self.ops))


# What a cut must keep.

@dataclass(slots=True)
class _Durable:
    """What the syncs finished before a cut, and age, made durable."""
    synced: dict[int, int]      # inode: its ops before this one
    all: int                    # everything before this op
    commit: int                 # the earliest commit the profile allows


def _moment(log: Log, cut_at: int, time: float | None) -> float:
    if time is not None:
        return time
    return log.ops[cut_at - 1].t if cut_at else 0.0


def _touched(op: Op) -> set[int]:
    return {f for f, _, _ in op.slots} | set(op.inodes)


def _durable(log: Log, at: int, profile: str, time: float | None) -> _Durable:
    if profile not in PROFILES:
        raise ValueError(f"no profile {profile!r}")
    synced: dict[int, int] = {}
    whole = 0
    now = _moment(log, at, time)
    for i, op in enumerate(log.ops[:at]):
        if op.kind == "sync":
            synced[op.inodes[0]] = max(op.began, synced.get(op.inodes[0], 0))
        elif op.kind == "syncall":
            whole = max(whole, op.began)
        if op.t < now - AGE:
            whole = max(whole, i + 1)
    commit = whole
    if profile == JOURNAL:
        for i in range(at - 1, whole - 1, -1):
            if log.ops[i].kind not in ("sync", "syncall") and any(i < synced.get(n, 0) for n in _touched(log.ops[i])):
                commit = i + 1
                break
    return _Durable(synced, whole, commit)


def durable_from(log: Log, i: int) -> list[int]:
    """The moments (as Cut.at) at which op i became durable by itself: the end
    of each sync that covered it, and its age."""
    op = log.ops[i]
    out = [j + 1 for j, s in enumerate(log.ops) if s.began > i and touches(op, s)]
    out += [j for j, later in enumerate(log.ops) if later.t > op.t + AGE][:1]
    return out


def touches(op: Op, sync: Op) -> bool:
    """Whether sync, where it began after op, covers it."""
    return sync.kind == "syncall" or sync.kind == "sync" and sync.inodes[0] in _touched(op)


def earliest_commit(log: Log, at: int, profile: str, time: float | None = None) -> int:
    """The earliest commit a cut before op `at` may have: what loses most."""
    return _durable(log, at, profile, time).commit


def kept(log: Log, cut: Cut) -> list[int]:
    """The ops on names, modes and times that survive cut, in order."""
    d = _durable(log, cut.at, cut.profile, cut.time)
    if not d.commit <= cut.commit <= cut.at <= len(log.ops):
        raise ValueError(f"no such cut: commit {cut.commit} isn't within {d.commit} and {cut.at} (of {len(log.ops)} ops)")
    names, inodes, makings, folders = set(), set(), set(), set()
    out = []
    for i in range(cut.at - 1, -1, -1):
        op = log.ops[i]
        if op.kind not in ("name", "mode", "time"):
            continue
        if not (i < cut.commit
                or any(i < d.synced.get(f, 0) for f, _, _ in op.slots)
                or any(i < d.synced.get(n, 0) for n in op.inodes)
                or op.made in makings
                or any((f, name) in names or f in folders for f, name, _ in op.slots)
                or any(n in inodes for n in op.inodes)):
            continue
        out.append(i)
        inodes.update(op.inodes)
        inodes.update(op.above)
        folders.update(op.gone)
        for f, name, _ in op.slots:
            names.add((f, name))
            makings.add(f)
    out.reverse()
    return out


# Data.

def _data_ops(log: Log, at: int) -> dict[int, list[int]]:
    out: dict[int, list[int]] = {}
    for i, op in enumerate(log.ops[:at]):
        if op.kind in ("write", "resize"):
            out.setdefault(op.inodes[0], []).append(i)
    return out


def _apply(data: bytearray, op: Op) -> None:
    if op.kind == "resize":
        del data[op.offset:]
    if len(data) < op.offset:
        data.extend(bytes(op.offset - len(data)))
    if op.kind == "write":
        data[op.offset:op.offset + len(op.data)] = op.data


@dataclass(slots=True)
class _Data:
    """One file's data at a cut: as last synced, as each truncation since then
    left it, and all that was written, each with the op that made it so (None:
    as the log began)."""
    synced: tuple[bytes, int | None]
    emptied: list[tuple[bytes, int]]
    whole: tuple[bytes, int | None]

    def start(self) -> tuple[bytes, int | None]:
        """What the writes not synced yet land on."""
        return self.emptied[-1] if self.emptied else self.synced

    def committed(self, commit: int) -> tuple[bytes, int] | None:
        """What the last truncation before the commit left. A truncation is a
        change of the inode, so the commit has it."""
        return next((e for e in reversed(self.emptied) if e[1] < commit), None)


def _data(log: Log, n: int, ops: list[int], floor: int) -> _Data:
    data, last = bytearray(log.inodes[n].data), None
    synced, emptied = (bytes(data), None), []
    for i in ops:
        _apply(data, log.ops[i])
        last = i
        if i < floor:
            synced = (bytes(data), i)
        elif log.ops[i].kind == "resize":
            emptied.append((bytes(data), i))
    return _Data(synced, emptied, (bytes(data), last))


def _left(d: _Data, keep: Keep, commit: int) -> tuple[bytes, int | None]:
    """The data keep leaves, and the op its time is of."""
    committed = d.committed(commit)
    if keep.how == WHOLE:
        return d.whole
    if keep.how == SYNCED:
        if committed:
            raise ValueError("a truncation before the commit can't be undone")
        return d.synced
    if keep.how == COMMITTED:
        if not committed or committed == d.emptied[-1]:
            raise ValueError("no other truncation followed a committed one")
        return committed
    if keep.how == EMPTY:
        if not d.emptied:
            raise ValueError("this file wasn't truncated since its last sync")
        return d.emptied[-1]
    if keep.how == CUT:
        if keep.offset % STEP:
            raise ValueError(f"a file is cut at a step of {STEP}")
        return d.whole[0][:keep.offset] + d.start()[0][keep.offset:], d.whole[1]
    raise ValueError(f"no data is left {keep.how!r}")


def _files(log: Log, cut_at: int, profile: str, time: float | None) -> dict[int, _Data]:
    """Each file with data written since its last sync."""
    d = _durable(log, cut_at, profile, time)
    out = {}
    for n, ops in _data_ops(log, cut_at).items():
        floor = max(d.all, d.synced.get(n, 0))
        if ops[-1] >= floor:
            out[n] = _data(log, n, ops, floor)
    return out


def choices(log: Log, at: int, profile: str, commit: int, time: float | None = None) -> dict[int, list[Keep]]:
    """What may be left of each file with data not synced yet, WHOLE aside:
    for CUT every step that differs from the others."""
    out = {}
    for n, d in _files(log, at, profile, time).items():
        ways = []
        committed = d.committed(commit)
        if not committed:
            ways.append(Keep(SYNCED))
        elif committed != d.emptied[-1]:
            ways.append(Keep(COMMITTED))
        if d.emptied:
            ways.append(Keep(EMPTY))
        start, whole = d.start()[0], d.whole[0]
        for offset in range(STEP, len(whole), STEP):
            left = whole[:offset] + start[offset:]
            if left != whole and left != start:
                ways.append(Keep(CUT, offset))
        out[n] = ways
    return out


# States and cuts.

def state(log: Log, cut: Cut) -> dict[str, Node]:
    """The folder cut leaves: each entry by its path, a folder before what is
    in it, the top as ""."""
    entries = {f: dict(names) for f, names in log.base.items()}
    modes = {n: inode.mode for n, inode in log.inodes.items()}
    stamp: dict[int, int] = {}      # inode: the op its mtime is of
    for i in kept(log, cut):
        op = log.ops[i]
        for folder, name, n in op.slots:
            if n is None:
                entries.setdefault(folder, {}).pop(name, None)
            else:
                entries.setdefault(folder, {})[name] = n
            stamp[folder] = i
        if op.made is not None:
            stamp[op.made] = i
        if op.kind == "mode":
            modes[op.inodes[0]] = op.mode
        elif op.kind == "time":
            stamp[op.inodes[0]] = i
    data = {}
    unsynced = _files(log, cut.at, cut.profile, cut.time)
    if wrong := set(cut.data) - set(unsynced):
        raise ValueError(f"nothing of the files {sorted(wrong)} can be lost")
    for n, ops in _data_ops(log, cut.at).items():
        if n in unsynced:
            data[n], last = _left(unsynced[n], cut.data.get(n, Keep(WHOLE)), cut.commit)
        else:
            data[n], last = _data(log, n, ops, len(log.ops)).synced
        if last is not None:
            stamp[n] = max(last, stamp.get(n, 0))
    out: dict[str, Node] = {}

    def walk(n: int, path: str) -> None:
        inode = log.inodes[n]
        out[path] = Node(inode.kind, modes[n], data.get(n, inode.data), _mtime(log, n, stamp.get(n)), n)
        for name, child in sorted(entries.get(n, {}).items()) if inode.kind == FOLDER else ():
            walk(child, f"{path}/{name}" if path else name)

    walk(0, "")
    return out


def _mtime(log: Log, n: int, i: int | None) -> int:
    """The time op i gave inode n: as a later stat saw it, else the log's."""
    if i is None:
        return log.inodes[n].mtime
    op = log.ops[i]
    if op.kind == "time" and op.mtime is not None:
        return op.mtime
    return op.seen[n][-1][1] if op.seen.get(n) else round(op.t0 * 1e9)


def whole(log: Log, at: int | None = None) -> Cut:
    """The cut that loses nothing."""
    at = len(log.ops) if at is None else at
    return Cut(at, TREE, at)


def draw(log: Log, at: int, profile: str, rng: random.Random, time: float | None = None) -> Cut:
    """A possible cut before op at, drawn at random."""
    commit = rng.randint(earliest_commit(log, at, profile, time), at)
    data = {}
    for n, ways in choices(log, at, profile, commit, time).items():
        # Each way as likely as the others, however many steps a cut has.
        by_way: dict[str, list[Keep]] = {WHOLE: [Keep(WHOLE)]}
        for w in ways:
            by_way.setdefault(w.how, []).append(w)
        k = rng.choice(by_way[rng.choice(sorted(by_way))])
        if k.how != WHOLE:
            data[n] = k
    return Cut(at, profile, commit, data, time, young_locks=rng.random() < 0.1)
