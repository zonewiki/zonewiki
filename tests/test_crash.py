"""The model of a power cut and the reader of a trace (tests/crash), on short
logs written by hand: no server, no strace. A real recording is checked by
./run.sh crash alone."""

import json
import os
import random
import re
import time

import pytest

from tests.crash import record, trace
from tests.crash.__main__ import note_times
from tests.crash.fsmodel import (AGE, CUT, EMPTY, FILE, FOLDER, JOURNAL, PROFILES, STEP, SYNCED, TREE, Cut, Inode, Keep, Log, choices,
                                 draw, earliest_commit, state, whole)
from tests.crash.image import OTHER_BOOT, differences, image, snapshot
from tests.crash.trace import HarnessError


class Told:
    """A log told by paths. What the folder has from the start: a name ending
    in / is a folder, any other a file with its text."""

    def __init__(self, **there):
        self.log, self.t, self.place = Log(), 0.0, 0
        for path, text in there.pop("start", {}).items():
            folder, name = self.at(path.rstrip("/"))
            self.log.there(folder, name, Inode(FOLDER, 0o755) if path.endswith("/") else Inode(FILE, 0o644, text))

    def at(self, path):
        folder, _, name = path.rpartition("/")
        return self[folder], name

    def __getitem__(self, path):
        n = 0
        for name in filter(None, path.split("/")):
            n = self.log.live[n][name]
        return n

    def when(self, began=None):
        self.t += 0.001
        self.place += 2
        return self.t, self.t, len(self.log.ops) if began is None else began, self.place, self.place + 1

    def mkdir(self, path):
        self.log.make(self.when(), *self.at(path), FOLDER, 0o755)

    def new(self, path, text=b""):
        n = self.log.make(self.when(), *self.at(path), FILE, 0o600)
        self.log.write(self.when(), n, 0, text)

    def write(self, path, text, offset=0):
        self.log.write(self.when(), self[path], offset, text)

    def empty(self, path):
        self.log.resize(self.when(), self[path], 0)

    def rename(self, old, new):
        self.log.rename(self.when(), *self.at(old), *self.at(new))

    def remove(self, path):
        self.log.remove(self.when(), *self.at(path))

    def sync(self, path, began=None):
        self.log.sync(self.when(began), self[path])

    def left(self, profile=TREE, commit=None, data=None, at=None, time=None):
        """The files and folders a cut leaves, the top aside; as early a
        commit as may be."""
        at = len(self.log.ops) if at is None else at
        commit = earliest_commit(self.log, at, profile, time) if commit is None else commit
        nodes = state(self.log, Cut(at, profile, commit, data or {}, time))
        return {p: n.data for p, n in nodes.items() if p}


# Names.

@pytest.mark.parametrize("synced, there", [(None, "a/x"), ("a", "b/x"), ("b", "b/x")])
def test_a_rename_is_whole_on_both_sides(synced, there):
    """A sync of either folder keeps both sides, none neither: never two
    names, never none."""
    t = Told(start={"a/": b"", "b/": b"", "a/x": b"text"})
    t.rename("a/x", "b/x")
    if synced:
        t.sync(synced)
    assert t.left() == {"a": b"", "b": b"", there: b"text"}


def test_a_folders_entries_are_kept_once_it_is_synced():
    t = Told(start={"d/": b"", "e/": b"", "d/old": b"o"})
    t.new("d/new")
    t.remove("d/old")
    t.new("e/new")
    assert t.left() == {"d": b"", "e": b"", "d/old": b"o"}
    t.sync("d")
    assert t.left() == {"d": b"", "e": b"", "d/new": b""}
    t.new("d/later")
    assert "d/later" not in t.left()


def test_a_name_made_while_a_folders_sync_ran_isnt_kept():
    t = Told(start={"d/": b""})
    t.new("d/before")
    began = len(t.log.ops)
    t.new("d/during")
    t.sync("d", began)
    assert t.left() == {"d": b"", "d/before": b""}


def test_a_synced_file_keeps_its_names_and_new_folders():
    t = Told(start={"other/": b""})
    t.mkdir("a")
    t.mkdir("a/b")
    t.new("a/b/tmp", b"text")
    t.log.chmod(t.when(), t["a/b/tmp"], 0o644)
    t.new("a/b/beside")
    t.sync("a/b/tmp")
    t.rename("a/b/tmp", "a/b/page")     # not synced: the text lies under its old name
    assert t.left() == {"a": b"", "a/b": b"", "a/b/tmp": b"text", "other": b""}
    nodes = state(t.log, Cut(len(t.log.ops), TREE, 0))
    assert nodes["a/b/tmp"].mode == 0o644
    t.sync("a/b/page")
    assert t.left() == {"a": b"", "a/b": b"", "a/b/page": b"text", "other": b""}


def test_a_name_made_anew_rests_on_the_old_ones_move():
    """The old file set aside, then a new one in its place and synced: the old
    one isn't lost from both names."""
    t = Told(start={"x": b"old", "b/": b""})
    t.rename("x", "b/aside")
    t.new("x", b"new")
    t.sync("x")
    assert t.left() == {"x": b"new", "b": b"", "b/aside": b"old"}


def test_a_name_taken_away_rests_on_the_files_other_name():
    """As git places an object: a second name, then the first one goes."""
    t = Told(start={"a/": b"", "b/": b"", "a/tmp": b"text"})
    t.log.link(t.when(), t["a/tmp"], t["b"], "x")
    t.remove("a/tmp")
    t.sync("a")
    assert t.left() == {"a": b"", "b": b"", "b/x": b"text"}


def test_a_folder_gone_takes_nothing_moved_out_of_it_along():
    t = Told(start={"a/": b"", "b/": b"", "a/x": b"text"})
    t.rename("a/x", "b/x")
    t.remove("a")
    t.sync("")
    assert t.left() == {"b": b"", "b/x": b"text"}


def test_a_folder_moved_into_one_that_left_it_stays_in_reach():
    t = Told(start={"d/": b"", "d/e/": b"", "d/e/x": b"text"})
    t.rename("d/e", "e")
    t.rename("d", "e/d")
    t.sync("e")
    assert t.left() == {"e": b"", "e/d": b"", "e/x": b"text"}


# The commit.

def test_the_journal_goes_as_far_as_what_a_sync_covered():
    """In a journal all before the last change of what was synced is there too;
    a tree keeps the synced folder alone."""
    t = Told(start={"d/": b"", "e/": b""})
    t.new("e/before")
    t.new("d/new")
    t.new("e/after")
    t.sync("d")
    assert t.left(JOURNAL) == {"d": b"", "e": b"", "e/before": b"", "d/new": b""}
    assert t.left(TREE) == {"d": b"", "e": b"", "d/new": b""}


def test_a_sync_of_what_hasnt_changed_moves_nothing_in_the_journal():
    t = Told(start={"d/": b"", "e/": b"", "never": b""})
    t.new("d/new")
    t.sync("d")
    before = earliest_commit(t.log, len(t.log.ops), JOURNAL)
    t.new("e/new")
    for same in ("d", "never", ""):
        t.sync(same)
        assert earliest_commit(t.log, len(t.log.ops), JOURNAL) == before
    assert "e/new" not in t.left(JOURNAL)


def test_a_sync_not_finished_by_the_cut_keeps_nothing():
    t = Told(start={"d/": b""})
    t.new("d/new")
    t.sync("d")
    for profile in PROFILES:
        assert t.left(profile, at=len(t.log.ops) - 1) == {"d": b""}


def test_a_sync_of_everything_keeps_everything_before_it():
    t = Told(start={"d/": b""})
    t.new("d/new", b"text")
    t.log.syncall(t.when())
    t.new("d/after")
    for profile in PROFILES:
        assert t.left(profile) == {"d": b"", "d/new": b"text"}
        assert t["d/new"] not in choices(t.log, len(t.log.ops), profile, 3)


def test_an_earlier_commit_than_the_syncs_allow_is_refused():
    t = Told()
    t.new("x")
    t.sync("")
    with pytest.raises(ValueError, match="no such cut"):
        t.left(JOURNAL, commit=0)
    with pytest.raises(ValueError, match="no such cut"):
        t.left(TREE, commit=len(t.log.ops) + 1)


@pytest.mark.parametrize("profile", PROFILES)
def test_what_is_older_than_the_age_limit_is_there_whole(profile):
    t = Told()
    t.new("x", b"text")
    first = t.t
    ops = len(t.log.ops)
    young, old = first + AGE - 1, first + AGE + 1
    assert t.left(profile, time=young) == {}
    assert choices(t.log, ops, profile, ops, young)
    assert t.left(profile, time=old) == {"x": b"text"}
    assert choices(t.log, ops, profile, ops, old) == {}


# Data.

def ways(t, path, commit=None, profile=TREE):
    ops = len(t.log.ops)
    return [(k.how, k.offset) for k in choices(t.log, ops, profile, ops if commit is None else commit).get(t[path], [])]


def test_a_new_files_data_is_whole_empty_or_cut_at_a_page():
    t = Told()
    text = bytes(range(256)) * 40      # 10240: two pages and a half
    t.new("x", text)
    n = t["x"]
    assert ways(t, "x") == [(SYNCED, 0), (CUT, STEP), (CUT, 2 * STEP)]
    done = len(t.log.ops)
    assert t.left(commit=done) == {"x": text}
    assert t.left(commit=done, data={n: Keep(SYNCED)}) == {"x": b""}
    assert t.left(commit=done, data={n: Keep(CUT, STEP)}) == {"x": text[:STEP]}
    with pytest.raises(ValueError, match="step"):
        t.left(commit=done, data={n: Keep(CUT, STEP + 1)})
    t.sync("x")
    assert ways(t, "x") == []
    with pytest.raises(ValueError, match="can be lost"):
        t.left(data={n: Keep(SYNCED)})


def test_a_write_not_finished_when_the_sync_began_isnt_synced():
    t = Told()
    t.new("x", b"one")
    began = len(t.log.ops)
    t.write("x", b"two", 3)     # ended after the sync began
    t.sync("x", began)
    assert t.left(data={t["x"]: Keep(SYNCED)}) == {"x": b"one"}
    t.sync("x")
    assert ways(t, "x") == []


def test_synced_bytes_are_never_touched_by_what_is_added():
    old, new = b"o" * 5000, b"n" * 9000
    t = Told(start={"x": old})
    t.write("x", new, len(old))
    assert ways(t, "x") == [(SYNCED, 0), (CUT, 2 * STEP), (CUT, 3 * STEP)]
    for how, offset in ways(t, "x"):
        (left,) = t.left(data={t["x"]: Keep(how, offset)}).values()
        assert left.startswith(old) and (old + new).startswith(left)


def test_a_file_written_anew_in_place_may_be_empty_or_as_it_was():
    t = Told(start={"x": b"old text"})
    t.empty("x")
    t.write("x", b"new")
    n, cut, done = t["x"], 0, len(t.log.ops)
    assert ways(t, "x", cut) == [(SYNCED, 0), (EMPTY, 0)]
    assert t.left(commit=cut, data={n: Keep(SYNCED)}) == {"x": b"old text"}
    # A truncation the commit has can't be undone.
    assert ways(t, "x", done) == [(EMPTY, 0)]
    assert t.left(commit=done, data={n: Keep(EMPTY)}) == {"x": b""}
    with pytest.raises(ValueError, match="can't be undone"):
        t.left(commit=done, data={n: Keep(SYNCED)})


# Times.

def test_a_files_time_is_the_last_stats_after_its_last_write():
    t = Told()
    t.new("x", b"one")
    n = t["x"]

    def mtime(at=None):
        return state(t.log, whole(t.log, at))["x"].mtime

    assert mtime() == round(t.t * 1e9)              # none read it: the write's
    t.log.saw(n, 111, 100, 101)
    t.log.saw(n, 222, 102, 103)
    t.place = 200
    ops = len(t.log.ops)
    assert mtime() == 222                           # also one logged after the cut
    t.write("x", b"two")
    assert mtime() == round(t.t * 1e9) and mtime(ops) == 222
    t.log.saw(n, 333, t.place - 5, t.place + 9)     # begun before the write ended
    assert mtime() == round(t.t * 1e9)
    t.log.utime(t.when(), n, 444)
    assert mtime() == 444
    assert state(t.log, Cut(len(t.log.ops), TREE, 1, {n: Keep(SYNCED)}))["x"].mtime == round(0.001 * 1e9)


def test_a_stat_that_ended_after_the_next_write_began_doesnt_count():
    t = Told()
    t.new("x", b"one")
    t.log.saw(t["x"], 111, 100, 121)
    t.log.write((t.t, t.t, len(t.log.ops), 120, 130), t["x"], 0, b"two")
    assert state(t.log, whole(t.log, 2))["x"].mtime == round(0.002 * 1e9)


# Draws.

@pytest.mark.parametrize("seed", range(20))
def test_draws_are_possible_and_lose_no_file_that_was_only_moved(seed):
    rng = random.Random(seed)
    t = Told(start={"a/": b"", "b/": b"", "a/c/": b"", **{f"a/{i}": b"%d" % i for i in range(4)}})
    where = {str(i): f"a/{i}" for i in range(4)}
    for step in range(40):
        name = rng.choice(sorted(where))
        folder = rng.choice(["a", "b", t_c(t)])
        what = rng.random()
        if what < 0.5:
            new = f"{folder}/{name}"
            if new != where[name]:
                t.rename(where[name], new)
                where[name] = new
        elif what < 0.6:
            old = t_c(t)
            new = "b/c" if old == "a/c" else "a/c"
            t.rename(old, new)
            where = {k: v.replace(old + "/", new + "/") for k, v in where.items()}
        elif what < 0.8:
            t.new(f"{folder}/n{step}", b"x" * rng.randint(1, 9000))
        else:
            t.sync(rng.choice([folder, where[name]]))
    for _ in range(20):
        cut = draw(t.log, rng.randint(0, len(t.log.ops)), rng.choice(PROFILES), rng)
        nodes = state(t.log, cut)
        assert sorted(n.data for p, n in nodes.items() if p.rpartition("/")[2] in where) == [b"0", b"1", b"2", b"3"], cut
        assert state(t.log, cut) == nodes


def t_c(t):
    return "a/c" if "c" in t.log.live[t["a"]] else "b/c"


# Reading a trace.

TOP = "/w"


def x(text):
    return "".join(f"\\x{b:02x}" for b in (text if isinstance(text, bytes) else text.encode()))


def lines(*said):
    """strace's lines: "PID call" each, ‹…› in them put in hex as strace does."""
    out = []
    for i, line in enumerate(said):
        pid, rest = line.split(" ", 1)
        rest = re.sub("‹(.*?)›", lambda m: x(m[1]), rest, flags=re.S)
        out.append(f"{pid}  {100 + i / 1000:.6f} {rest}\n".encode())
    return out


def told(*said, start=None, landed=()):
    return trace.read(lines(*said), Told(start=start or {}).log, TOP, "/", frozenset(landed))


def files(got):
    return {p: n.data for p, n in state(got.log, whole(got.log)).items() if p}


def st(mtime, ino=5, kind="REG"):
    return f"{{st_dev=makedev(0, 0x1), st_ino={ino}, st_mode=S_IF{kind}|0644, st_mtime={mtime} /* then */, st_mtime_nsec=7}}"


def test_a_trace_is_read_with_each_process_in_its_folder():
    got = told("1 mkdir(\"‹/w/d›\", 0777) = 0",
               "1 clone(child_stack=NULL, flags=CLONE_CHILD_CLEARTID|SIGCHLD <unfinished ...>",
               "2 chdir(\"‹/w/d›\") = 0",                      # logged before the clone that made it ended
               "1 <... clone resumed>) = 2",
               "2 umask(077) = 022",
               "2 openat(AT_FDCWD<‹/w/d›>, \"‹x.lock›\", O_RDWR|O_CREAT|O_EXCL|O_CLOEXEC, 0666) = 3<‹/w/d/x.lock›>",
               "2 write(3<‹/w/d/x.lock›>, \"‹one, (two)›\", 10) = 10",
               "2 fsync(3<‹/w/d/x.lock›>) = 0",
               "2 rename(\"‹x.lock›\", \"‹x›\") = 0",
               "2 +++ exited with 0 +++",
               "1 rename(\"‹w/d/x›\", \"‹w/y›\") = 0")
    assert files(got) == {"d": b"", "y": b"one, (two)"}
    assert state(got.log, whole(got.log))["y"].mode == 0o600
    assert [op.kind for op in got.log.ops] == ["name", "name", "write", "sync", "name", "name"]


def test_a_git_outlives_the_server_killed_while_it_started_it():
    got = told("1 chdir(\"‹/w/d›\") = 0",
               "1 clone3({flags=CLONE_VM|CLONE_VFORK, exit_signal=SIGCHLD}, 88 <unfinished ...>",
               "3 ???( <detached ...>",
               "1 <... clone3 resumed> <unfinished ...>) = ?",
               "1 +++ killed by SIGKILL +++",
               "2 mkdir(\"‹new›\", 0777) = 0",
               "2 mkdir(\"‹never›\", 0777 <detached ...>", start={"d/": b""})
    assert files(got) == {"d": b"", "d/new": b""}
    assert got.unsure == 1


def test_descriptors_move_as_the_system_moves_them():
    got = told("1 openat(AT_FDCWD<‹/›>, \"‹/w/x›\", O_RDWR|O_CREAT, 0644) = 3<‹/w/x›>",
               "1 write(3<‹/w/x›>, \"‹abcdef›\", 6) = 6",
               "1 dup2(3<‹/w/x›>, 7) = 7<‹/w/x›>",
               "1 lseek(7<‹/w/x›>, 1, SEEK_SET) = 1",
               "1 writev(3<‹/w/x›>, [{iov_base=\"‹B›\", iov_len=1}, {iov_base=\"‹CD›\", iov_len=2}], 2) = 3",
               "1 pwrite64(3<‹/w/x›>, \"‹F›\", 1, 5) = 1",
               "1 write(7<‹/w/x›>, \"‹EE›\", 2) = 1",          # a short write
               "1 write(7<‹socket:[12]›>, \"‹no›\", 2) = 2",   # its close isn't traced: another file's number now
               "1 openat(AT_FDCWD<‹/›>, \"‹/w/x›\", O_WRONLY|O_APPEND) = 4<‹/w/x›>",
               "1 write(4<‹/w/x›>, \"‹g›\", 1) = 1",
               "1 openat(AT_FDCWD<‹/›>, \"‹/w/y›\", O_WRONLY|O_CREAT|O_TRUNC, 0644) = -1 EACCES (Permission denied)")
    assert files(got) == {"x": b"aBCDEFg"}


def test_a_write_that_ends_after_the_sync_began_comes_after_it():
    got = told("1 openat(AT_FDCWD<‹/›>, \"‹/w/x›\", O_WRONLY|O_CREAT, 0644) = 3<‹/w/x›>",
               "1 clone(child_stack=0x1, flags=CLONE_VM|CLONE_FS|CLONE_FILES|CLONE_THREAD) = 2",
               "1 write(3<‹/w/x›>, \"‹one›\", 3 <unfinished ...>",
               "2 fsync(3<‹/w/x›> <unfinished ...>",
               "1 <... write resumed>) = 3",
               "2 <... fsync resumed>) = 0")
    ops = len(got.log.ops)
    (n,) = choices(got.log, ops, TREE, ops)
    assert state(got.log, Cut(ops, TREE, ops, {n: Keep(SYNCED)}))["x"].data == b""


def test_a_call_that_another_saw_done_is_taken_before_its_end():
    """mkdir and unlink took effect, as the other process's calls show, but are
    logged after them."""
    got = told("1 clone(child_stack=NULL, flags=SIGCHLD) = 2",
               "1 mkdir(\"‹/w/d›\", 0777 <unfinished ...>",
               "2 mkdir(\"‹/w/d›\", 0777) = -1 EEXIST (File exists)",
               "2 openat(AT_FDCWD<‹/›>, \"‹/w/d/x›\", O_WRONLY|O_CREAT|O_EXCL, 0644) = 3<‹/w/d/x›>",
               "1 <... mkdir resumed>) = 0",
               "1 unlink(\"‹/w/lock›\" <unfinished ...>",
               "2 openat(AT_FDCWD<‹/›>, \"‹/w/lock›\", O_WRONLY|O_CREAT|O_EXCL, 0644) = 4<‹/w/lock›>",
               "2 write(4<‹/w/lock›>, \"‹mine›\", 4) = 4",
               "1 <... unlink resumed>) = 0",
               start={"lock": b"its"})
    assert files(got) == {"d": b"", "d/x": b"", "lock": b"mine"}
    assert got.odd == {"calls taken before their end": 2}


def test_an_exchange_swaps_two_names():
    got = told("1 renameat2(AT_FDCWD<‹/w›>, \"‹a›\", AT_FDCWD<‹/w›>, \"‹b›\", RENAME_EXCHANGE) = 0", start={"a": b"A", "b": b"B"})
    assert files(got) == {"a": b"B", "b": b"A"}


def test_stats_and_utimensat_give_the_times():
    opened = "1 openat(AT_FDCWD<‹/›>, \"‹/w/x›\", O_WRONLY|O_CREAT, 0644) = 3<‹/w/x›>"
    wrote = "1 write(3<‹/w/x›>, \"‹one›\", 3) = 3"

    def mtime(*said):
        return state((got := told(opened, *said)).log, whole(got.log))["x"].mtime

    assert mtime(wrote) == 100_001_000_000
    for call in (f"fstat(3<‹/w/x›>, {st(9)}) = 0", f"newfstatat(3<‹/w/x›>, \"\", {st(9)}, AT_EMPTY_PATH) = 0",
                 f"newfstatat(AT_FDCWD<‹/w›>, \"‹x›\", {st(9)}, AT_SYMLINK_NOFOLLOW) = 0",
                 "statx(AT_FDCWD<‹/w›>, \"‹x›\", AT_STATX_SYNC_AS_STAT, STATX_ALL, {stx_mask=STATX_ALL, stx_mode=S_IFREG|0644, "
                 "stx_ino=5, stx_ctime={tv_sec=3, tv_nsec=3}, stx_mtime={tv_sec=9, tv_nsec=7} /* then */}) = 0"):
        assert mtime(wrote, "1 " + call) == 9_000_000_007, call
        assert mtime("1 " + call, wrote) == 100_002_000_000, call
    # Another file by now, or a folder: not this one's time.
    assert mtime(wrote, f"1 fstat(3<‹/w/x›>, {st(9)}) = 0", f"1 fstat(3<‹/w/x›>, {st(8, ino=6)}) = 0") == 9_000_000_007
    assert mtime(wrote, f"1 fstat(3<‹/w/x›>, {st(9, kind='DIR')}) = 0") == 100_001_000_000
    assert mtime(wrote, "1 utimensat(AT_FDCWD<‹/w›>, \"‹x›\", [{tv_sec=1, tv_nsec=1} /* 1970-01-01T00:00:01+0000 */, "
                        "{tv_sec=4, tv_nsec=5}], 0) = 0") == 4_000_000_005
    assert mtime(wrote, "1 utimensat(AT_FDCWD<‹/w›>, \"‹x›\", NULL, 0) = 0") == 100_002_000_000
    assert mtime(wrote, "1 utimensat(3<‹/w/x›>, NULL, [UTIME_NOW, UTIME_OMIT], 0) = 0") == 100_001_000_000


@pytest.mark.parametrize("said, why", [
    ("1 sendfile(3<‹/w/x›>, 4<‹/w/y›>, NULL, 9) = 9", "sendfile"),
    ("1 write(3<‹/w/x›>, \"‹on›\"..., 3) = 3", "not a whole string"),
    ("1 write(3<‹/w/x›>, \"‹on›\", 3) = 3", "isn't whole"),
    ("1 mmap(NULL, 9, PROT_READ|PROT_WRITE, MAP_SHARED, 3<‹/w/x›>, 0) = 0x7f00", "mmap"),
    ("1 ioctl(3<‹/w/x›>, FICLONE, 4<‹/w/y›>) = 0", "ioctl"),
    ("1 openat(AT_FDCWD<‹/w›>, \"‹z›\", O_WRONLY|O_CREAT|O_DSYNC, 0644) = 5<‹/w/z›>", "O_SYNC"),
    ("1 rename(\"‹/w/x›\", \"‹/tmp/x›\") = 0", "out of it"),
    ("1 unlink(\"‹/w/z›\") = 0", "z is not there"),
    ("1 mkdir(\"‹/w/x›\", 0777) = 0", "x is there"),
    ("1 write(9<‹/w/x›>, \"‹one›\", 3) = 3", "opening isn't in the log"),
    ("2 chdir(\"‹/w›\") = 0", "came from nowhere"),
    ("1 swapon(\"‹/w/x›\") = 0", "not known"),
    ("1 what strace never says", "not a line of strace"),
])
def test_what_a_trace_cant_tell_is_a_harness_error(said, why):
    with pytest.raises(HarnessError, match=why):
        told("1 openat(AT_FDCWD<‹/w›>, \"‹x›\", O_RDWR|O_CREAT, 0644) = 3<‹/w/x›>", said)


def test_the_same_calls_outside_the_wiki_are_nothing():
    got = told("1 openat(AT_FDCWD<‹/›>, \"‹/wiki2/x›\", O_RDWR|O_CREAT|O_SYNC, 0644) = 3<‹/wiki2/x›>",
               "1 sendfile(3<‹/wiki2/x›>, 4<‹/t›>, NULL, 9) = 9",
               "1 mmap(NULL, 9, PROT_READ|PROT_WRITE, MAP_SHARED, 3<‹/wiki2/x›>, 0) = 0x7f00",
               "1 rename(\"‹/wiki2/x›\", \"‹/tmp/x›\") = 0",
               "1 fsync(3<‹/tmp/x›>) = 0")
    assert files(got) == {} and got.log.ops == []


# A recording's self-check, and its image.

def a_recording(tmp_path, *said, start):
    """A recording as record() leaves it: the folder before, the trace."""
    out = tmp_path / "out"
    out.mkdir()
    image((log := Told(start=start).log), whole(log), out / "base")
    (out / "trace").write_bytes(b"".join(lines(*said)))
    return record.Recording(out, TOP)


def test_the_self_check_wants_the_folder_byte_for_byte(tmp_path):
    rec = a_recording(tmp_path, "1 rename(\"‹/w/a›\", \"‹/w/b›\") = 0", start={"a": b"text"})
    wiki = tmp_path / "wiki"
    wiki.mkdir(mode=0o755)
    (wiki / "b").write_bytes(b"text")
    (wiki / "b").chmod(0o644)
    record.self_check(rec, wiki)
    assert files(rec) == {"b": b"text"}
    assert files(record.load(rec.folder)) == {"b": b"text"}
    for spoil, said in ((lambda: (wiki / "b").write_bytes(b"texT"), "b: other contents"),
                        (lambda: (wiki / "b").write_bytes(b"text") and (wiki / "b").chmod(0o600), "b: mode 600, 644 in the log"),
                        (lambda: (wiki / "c").touch(), "only in the folder: c"),
                        (lambda: (wiki / "b").unlink(), "only in the log: b")):
        spoil()
        with pytest.raises(HarnessError, match=said):
            record.self_check(rec, wiki)


@pytest.mark.parametrize("landed", [False, True])
def test_the_folder_says_whether_a_call_cut_by_a_kill_took_effect(tmp_path, landed):
    rec = a_recording(tmp_path,
                      # One that can't have taken effect, tried first.
                      "1 rename(\"‹/w/gone›\", \"‹/w/c›\") = ?", "1 +++ killed by SIGKILL +++",
                      "2 rename(\"‹/w/a›\", \"‹/w/b›\" <unfinished ...>",
                      "2 <... rename resumed> <unfinished ...>) = ?", "2 +++ killed by SIGKILL +++", start={"a": b"text"})
    wiki = tmp_path / "wiki"
    wiki.mkdir(mode=0o755)
    name = "b" if landed else "a"
    (wiki / name).write_bytes(b"text")
    (wiki / name).chmod(0o644)
    assert files(record.self_check(rec, wiki)) == {name: b"text"}
    assert files(record.load(rec.folder)) == {name: b"text"}


def test_a_saved_notes_times_are_the_models():
    def noted(mtime):
        note = json.dumps({"at": 1, "files": {"x": [mtime, 3], "gone": None}}) + "\n"
        return told("1 openat(AT_FDCWD<‹/w›>, \"‹x›\", O_WRONLY|O_CREAT, 0644) = 3<‹/w/x›>",
                    "1 write(3<‹/w/x›>, \"‹one›\", 3) = 3",
                    f"1 newfstatat(AT_FDCWD<‹/w›>, \"‹x›\", {st(9)}, 0) = 0",
                    "1 openat(AT_FDCWD<‹/w›>, \"‹.git/zonewiki-saved›\", O_WRONLY|O_CREAT, 0644) = 4<‹/w/.git/zonewiki-saved›>",
                    f"1 write(4<‹/w/.git/zonewiki-saved›>, \"‹{note}›\", {len(note)}) = {len(note)}", start={".git/": b""}).log

    assert note_times(noted(9_000_000_007)) == 2
    with pytest.raises(HarnessError, match="names x as"):
        note_times(noted(9_000_000_008))


def test_an_image_is_the_state_as_the_next_boot_finds_it(tmp_path):
    mark = {"boot": "this-one", "folder": "1:2", "whole": {"main": "ü"}}
    t = Told(start={".zone/": b"", ".zone/booted": json.dumps(mark).encode(), "r/": b"", "r/.git/": b"", "r/.git/index.lock": b"",
                    "r/.git/refs/": b"", "r/.git/refs/heads/": b"", "r/.git/refs/heads/main.lock": b"", "page.lock": b"p"})
    t.log.link(t.when(), t["page.lock"], 0, "second")
    t.log.chmod(t.when(), t["page.lock"], 0o600)
    now = 2_000_000_000 * 10**9     # ahead of any clock: young
    for path in ("page.lock", "r/.git/index.lock", "r/.git/refs/heads/main.lock"):
        t.log.utime(t.when(), t[path], now)
    cut = whole(t.log)
    made = image(t.log, cut, tmp_path / "old")
    assert json.loads((made / ".zone" / "booted").read_text()) == {**mark, "boot": OTHER_BOOT}
    assert (made / "second").samefile(made / "page.lock")
    assert (made / "page.lock").stat().st_mode & 0o7777 == 0o600
    assert (made / "page.lock").stat().st_mtime_ns == now
    for lock in ("index.lock", "refs/heads/main.lock"):
        assert 60 < time.time() - (made / "r" / ".git" / lock).stat().st_mtime < 600
    cut.young_locks = True
    made = image(t.log, cut, tmp_path / "young")
    assert (made / "r" / ".git" / "index.lock").stat().st_mtime_ns == now
    (wrong,) = differences(state(t.log, cut), made)
    assert wrong.startswith(".zone/booted: other contents")


def test_a_mark_cut_short_stays_as_it_is(tmp_path):
    log = Told(start={".zone/": b"", ".zone/booted": b'{"boot": "th'}).log
    assert (image(log, whole(log), tmp_path / "i") / ".zone" / "booted").read_bytes() == b'{"boot": "th'


def test_a_snapshot_is_the_folder(tmp_path):
    folder = tmp_path / "f"
    (folder / "d").mkdir(parents=True)
    (folder / "d" / "x").write_bytes(b"one")
    os.link(folder / "d" / "x", folder / "y")
    os.symlink("d/x", folder / "l")
    log = snapshot(folder)
    nodes = state(log, whole(log))
    assert {p: n.data for p, n in nodes.items() if p} == {"d": b"", "d/x": b"one", "l": b"d/x", "y": b"one"}
    assert nodes["y"].inode == nodes["d/x"].inode and nodes["y"].mtime == (folder / "y").stat().st_mtime_ns
    again = image(log, whole(log), tmp_path / "again")
    assert differences(nodes, again) == []
    (again / "y").unlink()
    (again / "y").write_bytes(b"one")
    (again / "y").chmod(nodes["y"].mode)
    assert differences(nodes, again) == ["one file in the log, not in the folder: d/x, y"]
