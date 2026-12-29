"""The model of a power cut and the reader of a trace (tests/crash), on short
logs written by hand: no server, no strace. A real recording is checked by
./run.sh crash and the short check (tests/test_crash_short.py)."""

import json
import os
import random
import re
import signal
import time
from dataclasses import replace

import pytest

from tests.crash import __main__ as main
from tests.crash import check, record, trace
from tests.crash.fsmodel import (AGE, COMMITTED, CUT, EMPTY, FILE, FOLDER, JOURNAL, PROFILES, STEP, SYNCED, TREE, Cut, Inode, Keep, Log,
                                 choices, draw, earliest_commit, state, whole)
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


def test_a_synced_folder_keeps_its_own_name_and_mode():
    """New and empty, or renamed: its sync logs the inode with its name."""
    t = Told(start={"old/": b""})
    t.mkdir("new")
    t.log.chmod(t.when(), t["new"], 0o700)
    t.sync("new")
    assert t.left() == {"new": b"", "old": b""}
    assert state(t.log, Cut(len(t.log.ops), TREE, 0))["new"].mode == 0o700
    t.rename("old", "moved")
    assert t.left() == {"new": b"", "old": b""}
    t.sync("moved")
    assert t.left() == {"moved": b"", "new": b""}


def test_a_later_sync_that_began_earlier_takes_nothing_back():
    t = Told(start={"d/": b""})
    t.new("d/x")
    t.sync("d")
    t.sync("d", 0)      # begun before x was made, ended last
    assert t.left() == {"d": b"", "d/x": b""}


def test_a_rename_between_two_names_of_one_file_does_nothing():
    t = Told(start={"x": b"text"})
    t.log.link(t.when(), t["x"], 0, "y")
    ops = len(t.log.ops)
    t.rename("x", "y")
    assert len(t.log.ops) == ops and t.left(commit=ops) == {"x": b"text", "y": b"text"}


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
    """Without the first move the second would hang d below itself."""
    t = Told(start={"d/": b"", "d/m/": b"", "d/m/e/": b"", "d/m/e/k/": b"", "d/m/e/k/x": b"text", "p/": b""})
    t.rename("d/m/e", "p/e")
    t.rename("d", "p/e/k/d")
    t.sync("p/e/k/d")
    assert t.left() == {"p": b"", "p/e": b"", "p/e/k": b"", "p/e/k/d": b"", "p/e/k/d/m": b"", "p/e/k/x": b"text"}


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


def test_a_files_sync_moves_the_journal_too():
    t = Told(start={"x": b"old"})
    t.new("before")
    t.write("x", b"new")
    t.sync("x")
    assert t.left(JOURNAL) == {"before": b"", "x": b"new"}
    assert t.left(TREE) == {"x": b"new"}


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


def test_no_committed_truncation_is_undone_where_another_follows():
    t = Told(start={"x": b"first"})
    t.empty("x")
    t.write("x", b"second")
    between = len(t.log.ops)
    t.empty("x")
    t.write("x", b"third")
    n = t["x"]
    assert ways(t, "x", 0) == [(SYNCED, 0), (EMPTY, 0)]
    assert ways(t, "x", between) == [(COMMITTED, 0), (EMPTY, 0)]
    with pytest.raises(ValueError, match="can't be undone"):
        t.left(commit=between, data={n: Keep(SYNCED)})
    assert ways(t, "x", len(t.log.ops)) == [(EMPTY, 0)]
    with pytest.raises(ValueError, match="no other truncation"):
        t.left(commit=0, data={n: Keep(COMMITTED)})


def test_the_committed_truncation_leaves_what_it_left():
    t = Told(start={"x": b"first"})
    t.log.resize(t.when(), t["x"], 3)
    t.write("x", b"more", 3)
    between = len(t.log.ops)
    t.empty("x")
    assert t.left(commit=between, data={t["x"]: Keep(COMMITTED)}) == {"x": b"fir"}


def test_what_is_cut_lands_over_the_truncated_file():
    t = Told(start={"x": b"o" * 3 * STEP})
    t.empty("x")
    t.write("x", b"n" * 2 * STEP)
    assert t.left(data={t["x"]: Keep(CUT, STEP)}) == {"x": b"n" * STEP}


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


def test_draws_lose_data_and_commits():
    rng = random.Random(1)
    t = Told()
    for name in "abc":
        t.new(name, b"x" * 9000)
    done = len(t.log.ops)
    cuts = [draw(t.log, done, TREE, rng) for _ in range(100)]
    assert {c.commit for c in cuts} == set(range(done + 1))
    assert {k.how for c in cuts for k in c.data.values()} == {SYNCED, CUT}
    assert {c.young_locks for c in cuts} == {True, False}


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


@pytest.mark.parametrize("line", ["Zonewiki: a power cut broke the history in /w/main: refs/heads/m went back from a to b\n",
                                  "Zonewiki: commits of Zonewiki's in /w/main are on no branch or other ref; commits given up: 1: a\n"])
def test_what_a_server_said_of_a_history_it_mended_is_read_with_its_moment(line):
    write = lambda said, pid=1, got="= 9": f'{pid} write(2<‹/x/server.log›>, "‹{said}›", 9) {got}'
    calls = ('1 mkdir("‹/w/d›", 0777) = 0', write("Zonewiki: up\n"), write(line), '1 mkdir("‹/w/e›", 0777) = 0', write(line, got="<unfinished ...>"),
             '1 +++ killed by SIGKILL +++')
    got = told(*calls)
    assert got.said == [(sum(map(len, lines(*calls)[:3])), line)] and got.log.at_line(got.said[0][0]) == 1      # not the one a kill cut


def test_who_held_the_index_as_the_server_refused():
    """Process 1 is the hands, 2 the server, 3 a person's git, 4 the server's."""
    lock = "/w/main/.git/index.lock"
    make = lambda pid, name=lock, got="= 3": f'{pid} openat(AT_FDCWD<‹/w/main›>, "‹{name}›", O_RDWR|O_CREAT|O_EXCL|O_CLOEXEC, 0666) {got}'
    says = (f"Zonewiki: POST /api/save/main/p: nothing was changed: main/p has text not in git yet, which couldn't be committed first: main: no version made: "
            f"git add for \"Save main/p\" failed: fatal: Unable to create '{lock}': File exists.\n\nAnother git\n")
    log = lambda said=says: f'2 write(2</x/server.log>, "‹{said}›", 9) = 9'
    exists = "= -1 EEXIST (File exists)"
    begun = ["1 clone(child_stack=NULL, flags=SIGCHLD) = 2", "2 clone(child_stack=NULL, flags=SIGCHLD) = 4", "1 vfork( <unfinished ...>", make(3, ".git/index.lock"),
             "1 <... vfork resumed>) = 3"]
    out = trace.held_out(lines(*begun, make(4, got=exists), log()))
    ends = [sum(map(len, lines(*begun, make(4, got=exists), log())[:n])) for n in (5, 6)]
    assert [replace(o, held=0) for o in out] == [trace.HeldOut(ends[1], "/api/save/main/p", lock, ends[0], 0)]
    held = lambda *said: [round(o.held, 3) for o in trace.held_out(lines(*begun, *said))]
    met, wait = make(4, got=exists), "2 umask(077) = 022"           # a line a millisecond
    assert held(met, wait, log()) == [0.003 + 0.001]                # there to the refusal
    for gone in (f'3 rename("‹{lock}›", "‹/w/main/.git/index›") = 0', f'3 unlink("‹{lock}›") = 0', '3 unlink("‹.git/index.lock›") = 0',
                 '3 unlinkat(AT_FDCWD<‹/w/main›>, "‹.git/index.lock›", 0) = 0', f'3 renameat2(AT_FDCWD<‹/›>, "‹{lock}›", AT_FDCWD<‹/›>, "‹x›", 0) = 0'):
        assert held(met, gone, wait, log()) == [0.003]              # let go before it
    assert held(met, f'3 unlink("‹{lock}›") = -1 ENOENT (No such file)', '3 unlink("‹/w/dev/.git/index.lock›") = 0', log()) == [0.005]
    assert held(f'3 unlink("‹{lock}›") = 0', make(3), met, log()) == [0.002]                # made anew: the last one's time
    none = lambda *said: trace.held_out(lines(*said)) == []
    assert none(*begun[:2], begun[2], begun[4], make(4), make(5, got=exists), log())        # a git of the server's own had it
    assert none(*begun, make(5), make(4, got=exists), log())                                # and made it after the person's
    assert none(*begun, log()) and none(*begun[:3], begun[4], make(4, got=exists), log())   # no git met it; who made it isn't there
    assert none(*begun, make(3, got=exists), log())                                         # the person's own met it
    assert none(*begun, make(4, "/w/dev/.git/index.lock", exists), log())                   # another space's
    assert none(*begun, make(4, got=exists), log(says.replace("index.lock", "HEAD.lock"))) and none(*begun, make(4, got=exists), log("Zonewiki: " + says[36:]))
    assert none(*begun, make(2), make(4, got=exists), log())                                # the server's own process made it, no git
    again = ["2 +++ killed by SIGKILL +++", "1 clone(child_stack=NULL, flags=SIGCHLD) = 6", "6 clone(child_stack=NULL, flags=CLONE_THREAD) = 7",
             "7 clone(child_stack=NULL, flags=SIGCHLD) = 8"]
    says_7 = log().replace("2 write", "7 write")
    assert none(*begun, make(6), *again[1:], make(8, got=exists), says_7)                   # one whose thread says so
    assert none(*begun, log("Zonewiki: up"), make(2), *again, make(8, got=exists), says_7)  # the one before it
    assert len(trace.held_out(lines(*begun, log("Zonewiki: up"), *again, make(8, got=exists), says_7))) == 1
    assert none()


def test_a_git_outlives_the_server_killed_while_it_started_it():
    got = told("1 chdir(\"‹/w/d›\") = 0",
               "1 clone3({flags=CLONE_VM|CLONE_VFORK, exit_signal=SIGCHLD}, 88 <unfinished ...>",
               "3 ???( <detached ...>",
               "4 ???( <unfinished ...>",
               "4 <... ??? resumed>) = ?",
               "1 <... clone3 resumed> <unfinished ...>) = ?",
               "1 +++ killed by SIGKILL +++",
               "2 mkdir(\"‹new›\", 0777) = 0",
               "2 mkdir(\"‹never›\", 0777 <detached ...>",
               "2 +++ killed by SIGKILL +++", start={"d/": b""})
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


def test_sizes_modes_and_links_are_replayed():
    got = told("1 truncate(\"‹/w/a›\", 2) = 0",
               "1 openat(AT_FDCWD<‹/w›>, \"‹b›\", O_RDWR) = 3<‹/w/b›>",
               "1 ftruncate(3<‹/w/b›>, 4) = 0",
               "1 fchmod(3<‹/w/b›>, 0600) = 0",
               "1 chmod(\"‹/w/a›\", 0100640) = 0",
               "1 openat(AT_FDCWD<‹/w›>, \"‹c›\", O_WRONLY|O_TRUNC) = 4<‹/w/c›>",
               "1 fcntl(3<‹/w/b›>, F_SETFL, O_RDWR|O_APPEND) = 0",
               "1 write(3<‹/w/b›>, \"‹!›\", 1) = 1",
               "1 symlink(\"‹a›\", \"‹/w/l›\") = 0", start={"a": b"one", "b": b"two", "c": b"three"})
    nodes = state(got.log, whole(got.log))
    assert {p: (n.kind, n.mode, n.data) for p, n in nodes.items() if p} == {
        "a": (FILE, 0o640, b"on"), "b": (FILE, 0o600, b"two\0!"), "c": (FILE, 0o644, b""), "l": ("link", 0o777, b"a")}


def test_threads_share_their_folder_and_descriptors_and_a_child_has_its_own():
    got = told("1 clone(child_stack=0x1, flags=CLONE_VM|CLONE_FS|CLONE_FILES|CLONE_THREAD) = 2",
               "1 clone(child_stack=NULL, flags=SIGCHLD) = 3",
               "2 chdir(\"‹/w/d›\") = 0",
               "2 openat(AT_FDCWD<‹/w/d›>, \"‹x›\", O_RDWR|O_CREAT, 0644) = 3<‹/w/d/x›>",
               "1 write(3<‹/w/d/x›>, \"‹one›\", 3) = 3",
               "1 mkdir(\"‹in-d›\", 0777) = 0",
               "3 mkdir(\"‹w/beside›\", 0777) = 0", start={"d/": b""})
    assert files(got) == {"beside": b"", "d": b"", "d/in-d": b"", "d/x": b"one"}


def test_a_folder_that_isnt_empty_cant_be_removed():
    with pytest.raises(HarnessError, match="d/x is there"):
        told("1 rmdir(\"‹/w/d›\") = 0", start={"d/": b"", "d/x": b""})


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


def test_a_folder_removed_shows_that_what_was_in_it_went_first():
    """Two threads emptied it; one's unlink is logged after the other's rmdir."""
    got = told("1 clone(child_stack=0x1, flags=CLONE_VM|CLONE_FS|CLONE_FILES|CLONE_THREAD) = 2",
               "1 unlink(\"‹/w/d/x›\" <unfinished ...>",
               "2 rmdir(\"‹/w/d›\") = 0",
               "1 <... unlink resumed>) = 0", start={"d/": b"", "d/x": b""})
    assert files(got) == {}
    assert [op.slots[0][1] for op in got.log.ops] == ["x", "d"]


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
    ("1 openat(AT_FDCWD<‹/w›>, \"‹›\", O_RDWR|O_TMPFILE, 0644) = 5<‹/w/#1›>", "O_TMPFILE"),
    ("1 renameat2(AT_FDCWD<‹/w›>, \"‹x›\", AT_FDCWD<‹/w›>, \"‹y›\", RENAME_WHITEOUT) = 0", "RENAME_WHITEOUT"),
    ("1 copy_file_range(4<‹/t›>, NULL, 3<‹/w/x›>, NULL, 9, 0) = 9", "copy_file_range"),
    ("1 splice(4<‹pipe:[1]›>, NULL, 3<‹/w/x›>, NULL, 9, 0) = 9", "splice"),
    ("1 fallocate(3<‹/w/x›>, 0, 0, 9) = 0", "fallocate"),
    ("1 io_uring_setup(8, {flags=0}) = 5", "io_uring_setup"),
    ("1 io_setup(8, [0x7f00]) = 0", "io_setup"),
    ("1 sync_file_range(3<‹/w/x›>, 0, 0, SYNC_FILE_RANGE_WRITE) = 0", "sync_file_range"),
    ("1 msync(0x7f00, 4096, MS_SYNC) = 0", "msync"),
    ("1 fsync(3) = 0", "without a name"),
    ("1 fsync(9<‹/w/x›>) = 0", "opening isn't in the log"),
    ("1 fsync(3<‹/w/x›>) = ? <what>", "an answer not known"),
    ("1 mkdir(\"‹/w/d›\", 0777 <unfinished ...>", "never ended"),
])
def test_what_a_trace_cant_tell_is_a_harness_error(said, why):
    with pytest.raises(HarnessError, match=why):
        told("1 openat(AT_FDCWD<‹/w›>, \"‹x›\", O_RDWR|O_CREAT, 0644) = 3<‹/w/x›>", said)


def test_a_call_begun_in_another_is_a_harness_error():
    for first in ("1 unlink(\"‹/w/a›\" <unfinished ...>", "1 unlink(\"‹/w/a›\") = ?"):
        with pytest.raises(HarnessError, match="after a call"):
            told(first, "1 mkdir(\"‹/w/d›\", 0777) = 0", "1 +++ exited with 0 +++", start={"a": b""})


def test_only_the_first_process_comes_from_nowhere():
    with pytest.raises(HarnessError, match="came from nowhere"):
        told("1 mkdir(\"‹/w/d›\", 0777) = 0", "1 +++ exited with 0 +++", "2 mkdir(\"‹/w/e›\", 0777) = 0")


@pytest.mark.parametrize("call, kept", [
    ("fsync(3<‹/w/x›>) = 0", True), ("fdatasync(3<‹/w/x›>) = 0", True), ("syncfs(3<‹/w/x›>) = 0", True), ("sync() = 0", True),
    ("fsync(3<‹/w/x›>) = -1 EIO (Input/output error)", False), ("fsync(3<‹/w/x›>) = ? ERESTARTSYS (To be restarted)", False),
    ("fsync(3<‹/w/x›>) = ?", False), ("syncfs(5<‹/t›>) = 0", False), ("fsync(5<‹/t›>) = 0", False)])
def test_a_sync_counts_only_where_it_was_done(call, kept):
    """Nothing in the folder shows a sync, so the self-check can't see one read
    wrong."""
    got = told("1 openat(AT_FDCWD<‹/w›>, \"‹x›\", O_RDWR|O_CREAT, 0644) = 3<‹/w/x›>",
               "1 write(3<‹/w/x›>, \"‹one›\", 3) = 3", "1 " + call, "1 +++ exited with 0 +++")
    ops = len(got.log.ops)
    assert ("x" in state(got.log, Cut(ops, TREE, earliest_commit(got.log, ops, TREE)))) == kept
    assert (choices(got.log, ops, TREE, ops) == {}) == kept


@pytest.mark.parametrize("call, everything", [("sync() = 0", True), ("syncfs(3<‹/w/x›>) = 0", True), ("fsync(3<‹/w/x›>) = 0", False)])
def test_sync_and_syncfs_cover_the_other_files_too(call, everything):
    got = told("1 openat(AT_FDCWD<‹/w›>, \"‹x›\", O_RDWR|O_CREAT, 0644) = 3<‹/w/x›>", "1 mkdir(\"‹/w/other›\", 0777) = 0", "1 " + call)
    ops = len(got.log.ops)
    assert ("other" in state(got.log, Cut(ops, TREE, earliest_commit(got.log, ops, TREE)))) == everything


def test_every_call_the_reader_knows_is_traced(tmp_path):
    """One left out of strace's list would never be missed: nor would a sync,
    nor a copy the reader refuses."""
    said = trace.command(tmp_path / "log")
    traced = set(next(a for a in said if a.startswith("trace=")).removeprefix("trace=").replace("?", "").split(","))
    assert traced >= {"fsync", "fdatasync", "syncfs", "sync", "sync_file_range", "msync", "io_uring_setup", "io_setup", "copy_file_range",
                      "sendfile", "splice", "ioctl", "mmap", "fallocate", "mknod", "mknodat", "utime", "utimes", "futimesat",
                      "write", "pwrite64", "writev", "pwritev", "pwritev2", "ftruncate", "truncate", "open", "openat", "openat2", "creat",
                      "rename", "renameat", "renameat2", "link", "linkat", "unlink", "unlinkat", "rmdir", "mkdir", "mkdirat", "symlink",
                      "symlinkat", "chmod", "fchmod", "fchmodat", "fchmodat2", "utimensat", "stat", "lstat", "fstat", "newfstatat",
                      "statx", "clone", "clone3", "fork", "vfork", "chdir", "fchdir", "umask", "dup", "dup2", "dup3", "fcntl", "lseek"}
    # Every process's death is in the log, whatever signal it died of.
    assert "signal=!URG,CHLD" in said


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
    line = "Zonewiki: a power cut broke the history in /w/main: x\n"
    rec = a_recording(tmp_path, "1 rename(\"‹/w/a›\", \"‹/w/b›\") = 0", f'1 write(2<‹/x/server.log›>, "‹{line}›", 9) = 9', start={"a": b"text"})
    wiki = tmp_path / "wiki"
    wiki.mkdir(mode=0o755)
    (wiki / "b").write_bytes(b"text")
    (wiki / "b").chmod(0o644)
    record.self_check(rec, wiki)
    assert files(rec) == {"b": b"text"}
    assert files(loaded := record.load(rec.folder)) == {"b": b"text"}
    assert [said for _, said in rec.said] == [line] and loaded.said == rec.said
    for spoil, said in ((lambda: (wiki / "b").write_bytes(b"texT"), "b: other contents"),
                        (lambda: (wiki / "b").write_bytes(b"text") and (wiki / "b").chmod(0o600), "b: mode 600, 644 in the log"),
                        (lambda: (wiki / "c").touch(), "only in the folder: c"),
                        (lambda: (wiki / "b").unlink(), "only in the log: b")):
        spoil()
        with pytest.raises(HarnessError, match=said):
            record.self_check(rec, wiki)


def a_wiki(tmp_path, **there):
    wiki = tmp_path / "wiki"
    wiki.mkdir(mode=0o755)
    for name, text in there.items():
        (wiki / name).write_bytes(text)
        (wiki / name).chmod(0o644)
    return wiki


KILLED = "1 +++ killed by SIGKILL +++"


@pytest.mark.parametrize("name", ["a", "b"])
@pytest.mark.parametrize("answer", [
    [" <unfinished ...>"], [" <unfinished ...>", "1 <... rename resumed> <unfinished ...>) = ?"], [") = ?"],
    [" <unfinished ...>", "1 <... ??? resumed>) = ?"], [") = ? <unavailable>"], [") = -1 (errno 18446744073709551615)"],
    [" <unfinished ...>", "1 <... rename resumed>) = -1 (errno 18446744073709551534)"]])
def test_the_folder_says_whether_a_call_cut_by_a_kill_took_effect(tmp_path, name, answer):
    """Every way strace has of saying that it never heard the answer."""
    rec = a_recording(tmp_path, "1 rename(\"‹/w/a›\", \"‹/w/b›\"" + answer[0], *answer[1:], KILLED, start={"a": b"text"})
    wiki = a_wiki(tmp_path, **{name: b"text"})
    assert files(record.self_check(rec, wiki)) == {name: b"text"}
    assert files(record.load(rec.folder)) == {name: b"text"}


def test_a_killed_call_that_cant_have_taken_effect_is_tried_and_left(tmp_path):
    rec = a_recording(tmp_path, "1 clone(child_stack=NULL, flags=SIGCHLD) = 2",
                      "1 rename(\"‹/w/gone›\", \"‹/w/c›\") = ?", KILLED,
                      "2 rename(\"‹/w/a›\", \"‹/w/b›\") = ?", "2 +++ killed by SIGKILL +++", start={"a": b"text"})
    assert files(record.self_check(rec, a_wiki(tmp_path, b=b"text"))) == {"b": b"text"}


@pytest.mark.parametrize("call", ["symlinkat(NULL, 5, 0x7ffd10", "symlinkat(0x55d0, 5, 0x7ffd10", "mkdir(NULL, 0777", "write(5, NULL, 0"])
def test_a_killed_call_with_arguments_never_printed_counts_as_not_done_where_the_folder_is_so(tmp_path, call):
    for name in ("cut", "asked", "did"):
        (tmp_path / name).mkdir()
    for name, answer in (("cut", [" <unfinished ...>"]), ("asked", [") = ?"])):
        rec = a_recording(tmp_path / name, f"1 {call}{answer[0]}", KILLED, start={"a": b"text"})
        assert files(record.self_check(rec, a_wiki(tmp_path / name, a=b"text"))) == {"a": b"text"}
        assert rec.odd == {"killed calls whose arguments weren't printed": 1}
    # Had it taken effect, nothing in the log could say so: still an error.
    rec = a_recording(tmp_path / "did", f"1 {call} <unfinished ...>", KILLED, start={"a": b"text"})
    with pytest.raises(HarnessError, match="isn't the folder"):
        record.self_check(rec, a_wiki(tmp_path / "did", a=b"text", new=b""))
    with pytest.raises(HarnessError, match="not a whole string|without a name"):
        told(f"1 {call}) = 0")


def test_a_killed_call_with_a_string_cut_short_stays_an_error():
    with pytest.raises(HarnessError, match="not a whole string"):
        told("1 mkdir(\"‹/w/d›\"..., 0777 <unfinished ...>", KILLED)


def test_a_later_call_shows_that_a_killed_one_took_effect(tmp_path):
    """A lock a killed git made, removed by the next start: without the first
    the second can't be."""
    rec = a_recording(tmp_path, "1 clone(child_stack=NULL, flags=SIGCHLD) = 2",
                      "2 openat(AT_FDCWD<‹/w›>, \"‹lock›\", O_WRONLY|O_CREAT|O_EXCL, 0644) = ?", "2 +++ killed by SIGKILL +++",
                      "1 unlink(\"‹/w/lock›\") = 0", "1 +++ exited with 0 +++", start={"a": b"text"})
    record.self_check(rec, a_wiki(tmp_path, a=b"text"))
    assert [op.kind for op in rec.log.ops] == ["name", "name"]


FSYNC = ["1 openat(AT_FDCWD<‹/›>, \"‹/w›\", O_RDONLY|O_DIRECTORY) = 3<‹/w›>", "1 fsync(3<‹/w›>) = 0"]


def killed_rename(tmp_path, *between, after=()):
    return a_recording(tmp_path, "1 clone(child_stack=NULL, flags=SIGCHLD) = 2", "2 rename(\"‹/w/a›\", \"‹/w/b›\" <unfinished ...>",
                       *between, "2 +++ killed by SIGKILL +++", *after, "1 +++ exited with 0 +++", start={"a": b"text"})


def test_a_killed_call_lies_where_its_process_ended(tmp_path):
    """The next one's sync of the folder covers it."""
    rec = killed_rename(tmp_path, after=FSYNC)
    record.self_check(rec, a_wiki(tmp_path, b=b"text"))
    assert [op.kind for op in rec.log.ops] == ["name", "sync"]
    assert earliest_commit(rec.log, 2, JOURNAL) == 1
    assert "b" in state(rec.log, Cut(2, TREE, 0))


def test_a_killed_call_that_may_lie_before_or_after_a_sync_is_a_harness_error(tmp_path):
    with pytest.raises(HarnessError, match="before or after"):
        record.self_check(killed_rename(tmp_path, *FSYNC), a_wiki(tmp_path, b=b"text"))


def test_what_a_later_call_shows_done_doesnt_place_it_against_an_earlier_sync(tmp_path):
    rec = killed_rename(tmp_path, *FSYNC, "1 rename(\"‹/w/b›\", \"‹/w/c›\") = 0")
    with pytest.raises(HarnessError, match="before or after"):
        record.self_check(rec, a_wiki(tmp_path, c=b"text"))


def test_a_killed_call_with_a_sync_of_something_else_beside_it_is_placed(tmp_path):
    rec = killed_rename(tmp_path, "1 openat(AT_FDCWD<‹/w›>, \"‹other›\", O_WRONLY|O_CREAT, 0644) = 3<‹/w/other›>", "1 fsync(3<‹/w/other›>) = 0")
    assert files(record.self_check(rec, a_wiki(tmp_path, b=b"text", other=b""))) == {"b": b"text", "other": b""}


@pytest.mark.parametrize("synced", [False, True])
def test_a_killed_write_the_folder_no_longer_shows(tmp_path, synced):
    """The file was removed later: harmless, as the write may be lost anyway;
    not where a sync had made it, whatever it was, durable."""
    sync = ["1 openat(AT_FDCWD<‹/w›>, \"‹x›\", O_RDONLY) = 4<‹/w/x›>", "1 fsync(4<‹/w/x›>) = 0"] if synced else []
    rec = a_recording(tmp_path, "1 clone(child_stack=NULL, flags=SIGCHLD) = 2",
                      "2 openat(AT_FDCWD<‹/w›>, \"‹x›\", O_WRONLY|O_CREAT, 0644) = 3<‹/w/x›>",
                      "2 write(3<‹/w/x›>, \"‹one›\", 3) = ?", "2 +++ killed by SIGKILL +++", *sync,
                      "1 unlink(\"‹/w/x›\") = 0", "1 +++ exited with 0 +++", start={})
    wiki = a_wiki(tmp_path)
    if synced:
        with pytest.raises(HarnessError, match="took effect"):
            record.self_check(rec, wiki)
    else:
        record.self_check(rec, wiki)


def test_a_killed_write_older_than_the_age_limit_must_be_known():
    """What time alone makes durable counts as a sync does."""
    t, u = Told(start={"x": b""}), Told(start={"x": b""})
    t.write("x", b"one")
    for told_ in (t, u):
        told_.new("later")
    assert record.differ_once_durable(t.log, u.log, range(0, 1)) is False
    for told_ in (t, u):
        told_.t += AGE + 1
        told_.new("much later")
    assert record.differ_once_durable(t.log, u.log, range(0, 1)) is True


def test_too_many_calls_cut_by_kills_are_not_tried(tmp_path):
    many = [f"1 clone(child_stack=NULL, flags=SIGCHLD) = {pid}" for pid in range(2, 4 + record.UNSURE_MAX)]
    cut = [line for pid in range(2, 4 + record.UNSURE_MAX)
           for line in (f"{pid} mkdir(\"‹/w/{pid}›\", 0777) = ?", f"{pid} +++ killed by SIGKILL +++")]
    with pytest.raises(HarnessError, match="too many"):
        record.self_check(a_recording(tmp_path, *many, *cut, start={"a": b"text"}), a_wiki(tmp_path, a=b"text"))


def test_a_saved_notes_times_are_the_models():
    def noted(mtime):
        note = json.dumps({"at": 1, "files": {"x": [mtime, 3], "gone": None}}) + "\n"
        return told("1 openat(AT_FDCWD<‹/w›>, \"‹x›\", O_WRONLY|O_CREAT, 0644) = 3<‹/w/x›>",
                    "1 write(3<‹/w/x›>, \"‹one›\", 3) = 3",
                    f"1 newfstatat(AT_FDCWD<‹/w›>, \"‹x›\", {st(9)}, 0) = 0",
                    "1 openat(AT_FDCWD<‹/w›>, \"‹.git/zonewiki-saved›\", O_WRONLY|O_CREAT, 0644) = 4<‹/w/.git/zonewiki-saved›>",
                    f"1 write(4<‹/w/.git/zonewiki-saved›>, \"‹{note}›\", {len(note)}) = {len(note)}", start={".git/": b""}).log

    assert check.note_times(noted(9_000_000_007)) == 2
    with pytest.raises(HarnessError, match="names x as"):
        check.note_times(noted(9_000_000_008))


def test_an_image_is_the_state_as_the_next_boot_finds_it(tmp_path):
    mark = {"boot": "this-one", "folder": "1:2", "whole": {"main": "ü"}}
    t = Told(start={".zone/": b"", ".zone/booted": json.dumps(mark).encode(), "r/": b"", "r/.git/": b"", "r/.git/index.lock": b"",
                    "r/.git/HEAD.lock": b"", "r/.git/config.lock": b"", "r/.git/packed-refs.lock": b"", "r/.git/logs/": b"", "r/.git/logs/HEAD.lock": b"",
                    "r/.git/logs/refs/": b"", "r/.git/logs/refs/heads/": b"", "r/.git/logs/refs/heads/main.lock": b"",
                    "r/.git/refs/": b"", "r/.git/refs/heads/": b"", "r/.git/refs/heads/main.lock": b"", "page.lock": b"p"})
    t.log.link(t.when(), t["page.lock"], 0, "second")
    t.log.chmod(t.when(), t["page.lock"], 0o600)
    now = 2_000_000_000 * 10**9     # ahead of any clock: young
    locks = ("index.lock", "config.lock", "HEAD.lock", "packed-refs.lock", "refs/heads/main.lock", "logs/HEAD.lock", "logs/refs/heads/main.lock")
    for path in ("page.lock", *(f"r/.git/{lock}" for lock in locks)):
        t.log.utime(t.when(), t[path], now)
    cut = whole(t.log)
    made = image(t.log, cut, tmp_path / "old")
    assert json.loads((made / ".zone" / "booted").read_text()) == {**mark, "boot": OTHER_BOOT}
    assert (made / ".zone" / "booted").stat().st_mtime_ns == state(t.log, cut)[".zone/booted"].mtime
    assert (made / "second").samefile(made / "page.lock")
    assert (made / "page.lock").stat().st_mode & 0o7777 == 0o600
    assert (made / "page.lock").stat().st_mtime_ns == now
    for lock in locks:
        assert 60 < time.time() - (made / "r" / ".git" / lock).stat().st_mtime < 600
    cut.young_locks = True
    made = image(t.log, cut, tmp_path / "young")
    for lock in locks:  # young now, whenever it was written
        assert abs(time.time() - (made / "r" / ".git" / lock).stat().st_mtime) < 60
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
    (again / "l").unlink()
    (again / "l").mkdir()
    assert "l: a folder, a link in the log" in differences(nodes, again)
    (again / "l").rmdir()
    os.symlink("d/x", again / "l")
    two = snapshot(again)
    assert differences(state(two, whole(two)), folder) == ["one file in the folder, not in the log: d/x, y"]


def test_a_folders_time_isnt_that_of_its_files_writing(tmp_path):
    log = Told(start={"d/": b"", "d/x": b"one"}).log
    log.inodes[1].mtime = 7
    assert (image(log, whole(log), tmp_path / "i") / "d").stat().st_mtime_ns == 7


# ./run.sh crash itself.

@pytest.mark.parametrize("ends, code", [
    (lambda: None, 0), (HarnessError("why"), 2), (ValueError("a pipe"), 2), (OSError("no space"), 2), (ConnectionResetError(), 2)])
def test_only_a_finding_may_end_with_1(monkeypatch, capsys, ends, code):
    def run(args):
        if isinstance(ends, Exception):
            raise ends
        return 0

    monkeypatch.setattr(main, "run", run)
    assert main.main([]) == code
    assert ("HARNESS ERROR" in capsys.readouterr().err) == bool(code)


def test_sigterm_ends_a_run_by_its_own_cleaning_up(monkeypatch):
    cleaned = []

    def run(args):
        try:
            os.kill(os.getpid(), signal.SIGTERM)
            time.sleep(5)
        finally:
            os.kill(os.getpid(), signal.SIGTERM)    # a second one doesn't cut that short
            cleaned.append(True)

    was = signal.getsignal(signal.SIGTERM)
    monkeypatch.setattr(main, "run", run)
    try:
        assert main.main([]) == 143
    finally:
        signal.signal(signal.SIGTERM, was)
    assert cleaned == [True]


def test_a_recording_that_shows_nothing_is_no_pass():
    """No saved note compared, no sync seen, nothing lost by any cut."""
    with pytest.raises(HarnessError, match="no saved note"):
        check.note_times(told("1 mkdir(\"‹/w/d›\", 0777) = 0").log)
    t = Told(start={"d/": b""})
    t.new("x")
    for path in ("x", "d"):
        with pytest.raises(HarnessError, match="no sync of a f"):
            check.syncs(t.log)
        t.sync(path)
    assert check.syncs(t.log) == (1, 1)
    with pytest.raises(HarnessError, match="another inode"):
        check.nothing_odd({"calls taken before their end": 3, "stats of another inode": 1})
    check.nothing_odd({"calls taken before their end": 3})
