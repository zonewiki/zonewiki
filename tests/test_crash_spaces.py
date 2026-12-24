"""The crash hunt's oracles of several spaces (tests/crash/spaces.py): O3, who
sees and changes what, and O4, a move is whole on one side, with their limits,
what the ledger allows of a move, and the start after a killed one. On folders
and answers made by hand, each whole and spoilt; no server, no strace."""

import json
import random
from types import SimpleNamespace

import pytest

from tests.crash import limits, ops, oracles, spaces
from tests.crash.fsmodel import AGE, FILE, FOLDER, Inode, Log
from tests.crash.ledger import COMMIT, PLACE, SAFE, VERSION, Ledger, address, listed, look, places
from tests.crash.plants import PLANTS
from tests.crash.spaces import Rights, o3_lists, o3_reads, o3_writes, o4, records, role

OLD, NEW = "main/a.md", "dev/a.md"
TEXT = "# Page\n\nzqt-1-1.\n"
UP, UPLOADED = "dev/_assets/x.bin", "3 abc"
MOVE = {"from": "main", "to": "dev", "pages": {OLD: NEW}, "texts": {NEW: TEXT}, "uploads": {UP: UPLOADED}, "task": None}
WENT = [["page", OLD, None], ["page", NEW, TEXT], ["upload", UP, UPLOADED]]
BEFORE = {("page", OLD): [TEXT]}
AFTER = {("page", NEW): [TEXT], ("upload", UP): [UPLOADED]}
BOTH = {**BEFORE, **AFTER}
FROM, TO = json.dumps(["T", "", False, "l"]), json.dumps(["T", "", False, "dev/l"])
TASK_MOVE = {"from": "main", "to": "dev", "pages": {}, "texts": {}, "uploads": {}, "task": ["t", TO]}


def members(*entries, ended=False):
    return json.dumps([sorted(entries), "", ended])


ALL = members("tester:owns", "bob:writes", "carol:reads")
MAIN = members("everyone:writes", "admins:owns")
WITHOUT_BOB = members("tester:owns", "carol:reads")


def spaces_ledger(*marks, base=None, times=None):
    """marks: (name, how, sent, answered, did, more), over 12 ops a second
    apart, or at times."""
    log = Log()
    n = log.there(log.there(0, "x", Inode(FOLDER, 0o755)), "y", Inode(FILE, 0o644))
    for i in range(12):
        t = times[i] if times else float(i)
        log.write((t, t, i, 2 * i, 2 * i + 1), n, 0, b"x")
    said = [{"name": name, "how": how, "run": 1, "begun": 2 * sent - 1, "ended": None if answered is None else 2 * answered - 1, "did": did,
             "open": [], **(more[0] if more else {})} for name, how, sent, answered, did, *more in marks]
    return Ledger({("page", OLD): [TEXT]} if base is None else base, said, log)


def moved(answered=4, did=WENT, move=MOVE, sent=2):
    return ("move page", VERSION, sent, answered, did, {"move": move})


# What lies there, and who may.

def test_every_space_is_read_and_so_are_the_spaces_files(tmp_path):
    for name in ("main/.git", "dev/_tasks/lists/l", "~/bob/home/deep", ".zone/spaces", ".zone/repos-aside/x/.git"):
        (tmp_path / name).mkdir(parents=True)
    (tmp_path / "main/a.md").write_text("m")
    (tmp_path / "~/bob/home/deep/p.md").write_text("b")
    (tmp_path / "dev/_tasks/lists/l/tasks.json").write_text(json.dumps([{"id": "t", "title": "T", "description": "", "closed_at": None, "list": "l"}]))
    (tmp_path / ".zone/spaces/dev").write_text("members = tester:owns, bob\nended = yes\n")
    (tmp_path / ".zone/spaces/.dev.lock").write_text("")
    assert places(tmp_path) == ["dev", "main", "~/bob/home"] and oracles.spaces(tmp_path) == ["main"]
    assert look(tmp_path) == {("page", "main/a.md"): ["m"], ("page", "~/bob/home/deep/p.md"): ["b"], ("task", "t"): [TO],
                              ("space", "dev"): [members("bob:writes", "tester:owns", ended=True)]}
    assert listed("")[0] != "[" and role("tester", listed("")) == ""
    assert (address("main", "l"), address("dev", "l")) == ("l", "dev/l")


@pytest.mark.parametrize("user, said, its", [("bob", ALL, "writes"), ("carol", ALL, "reads"), ("bob", WITHOUT_BOB, ""), ("bob", None, ""), ("bob", MAIN, "writes"),
                                             ("tester", MAIN, "owns"), ("tester", members("tester:owns", ended=True), "")])
def test_a_role_is_the_highest_the_file_gives(user, said, its):
    assert role(user, said) == its


# O3.

def lists_wrong(ledger, k, got):
    return [f.lost for f in o3_lists(ledger, ledger.allowed(k), {("space", "dev"): [got]} if got else {})]


def test_a_member_list_is_the_one_answered_for():
    ledger = spaces_ledger(("take out a member", VERSION, 2, 4, [["space", "dev", WITHOUT_BOB]]), base={("space", "dev"): [ALL]})
    assert lists_wrong(ledger, 3, ALL) == lists_wrong(ledger, 3, WITHOUT_BOB) == lists_wrong(ledger, 4, WITHOUT_BOB) == []
    assert lists_wrong(ledger, 4, ALL) == ["member list old or undone"] and lists_wrong(ledger, 3, None) == ["member list gone"]
    assert lists_wrong(ledger, 3, listed("")) == ["member list cut"] and lists_wrong(ledger, 3, members("bob:owns")) == ["member list other"]


DEV_PAGE, MAIN_PAGE = "dev/p.md", "main/p.md"


def wiki(said=ALL, **more):
    return {("space", "main"): [MAIN], ("space", "dev"): [said], ("page", DEV_PAGE): ["zqt-1-7."], ("page", MAIN_PAGE): ["zqt-1-8."],
            ("upload", "dev/_assets/x.bin"): ["1 a"], ("task", "t"): [json.dumps(["zqt-1-9.", "", False, "dev/l"])], **more}


def serving(there, user, shown=None, reads=None):
    """A server that serves what lies there as the lists there say; reads: the
    spaces the user is served whatever they say; shown: other texts, by path."""
    def get(path):
        may = lambda space: space in reads if reads is not None else bool(spaces.role_in(user, space, there))
        if path in (shown or {}):
            return 200, shown[path]
        if path.startswith("/page/"):
            name = path.removeprefix("/page/") + ".md"
            return (200, there["page", name][0]) if may(name.split("/")[0]) else (404, "")
        if path.startswith("/uploads/"):
            return (200, "") if may(path.split("/")[2]) else (404, "")
        if path == "/api/tasks":
            return 200, json.dumps([{"id": "t"}] if may("dev") else [])
        return 200, "[]"
    return get


def reads_wrong(ledger, k, user, there, past=lambda space: set(), **how):
    v = oracles.Verdict()
    o3_reads(user, serving(there, user, **how), Rights(ledger, k, ledger.allowed(k), there, past), {}, v)
    return [f.lost for f in v.findings]


def taking_bob_out(**base):
    return spaces_ledger(("take out a member", VERSION, 2, 4, [["space", "dev", WITHOUT_BOB]]), base=wiki(**base))


@pytest.mark.parametrize("k, lies", [(2, ALL), (3, ALL), (3, WITHOUT_BOB), (4, WITHOUT_BOB)])
def test_each_user_reads_what_the_lists_allow(k, lies):
    for user in ("tester", "bob", "carol"):
        assert reads_wrong(taking_bob_out(), k, user, wiki(lies)) == []


def test_a_removed_member_who_reads_again_is_found():
    found = reads_wrong(taking_bob_out(), 4, "bob", wiki(ALL))
    assert {"a removed member reads again: a page", "a removed member reads again: an upload", "a removed member reads again: a task",
            "a removed member reads again: a text is shown"} == set(found)
    assert reads_wrong(taking_bob_out(), 3, "bob", wiki(WITHOUT_BOB), reads={"main", "dev"})     # it lies there, and isn't obeyed
    assert all(PLANTS["P6"].names(f"O3 | none | {lost}") for lost in found)


def test_one_who_may_read_must():
    found = reads_wrong(taking_bob_out(), 4, "carol", wiki(WITHOUT_BOB), reads={"main"})
    assert found == ["a member doesn't read a page", "a member doesn't read an upload", "a member doesn't read a task"]
    assert reads_wrong(taking_bob_out(), 4, "carol", wiki(WITHOUT_BOB), shown={"/page/dev/p": "another"}) == ["a member doesn't read a page"]


@pytest.mark.parametrize("path", spaces.VIEWS)
def test_a_secret_shown_in_a_view_is_found(path):
    leak = json.dumps([{"id": "x", "title": "zqt-1-7."}])
    assert reads_wrong(taking_bob_out(), 4, "bob", wiki(WITHOUT_BOB), shown={path: leak}) == ["a removed member reads again: a text is shown"]
    assert reads_wrong(taking_bob_out(), 4, "carol", wiki(WITHOUT_BOB), shown={path: json.dumps([{"id": "t", "title": "zqt-1-7."}])}) == []


def test_a_view_that_fails_is_one_finding_for_all_and_says_of_a_broken_history():
    there, failed = wiki(), {}
    ledger = spaces_ledger(base=there)
    for user in ("bob", "carol"):
        whole = serving(there, user)
        rights = Rights(ledger, 1, ledger.allowed(1), there)
        o3_reads(user, lambda path, whole=whole: (500, "") if path == "/changes" else whole(path), rights, failed, v := oracles.Verdict())
        assert v.findings == []
    assert [(f.oracle, f.lost) for f in spaces.not_served(failed, set())] == [("O7", "/changes fails")]
    said, = spaces.not_served(failed, {"dev"})
    assert said.lost == "/changes fails beside a broken history" and "bob" in said.said and "carol" in said.said and "dev" in said.said
    assert spaces.not_served({}, {"dev"}) == []


def test_a_persons_commit_in_another_space_is_not_what_a_history_broke_by():
    ledger = spaces_ledger(("commit by hand", "persons", 2, 3, [], {"sha": "a", "synced": True, "space": "dev"}))
    assert oracles._persons("", "", ledger, 5, "dev") == "commit by hand, synced" and oracles._persons("", "", ledger, 5, "ops") == "none"


def test_a_text_that_once_lay_where_the_user_reads_is_no_secret():
    move = {**MOVE, "from": "main", "pages": {"main/w.md": DEV_PAGE}, "texts": {DEV_PAGE: "zqt-1-7."}, "uploads": {}}
    base = {k: v for k, v in wiki(WITHOUT_BOB).items() if k != ("page", DEV_PAGE)} | {("page", "main/w.md"): ["zqt-1-7."]}
    ledger = spaces_ledger(moved(did=[["page", "main/w.md", None], ["page", DEV_PAGE, "zqt-1-7."]], move=move), base=base)
    assert reads_wrong(ledger, 5, "bob", wiki(WITHOUT_BOB), shown={"/changes": "zqt-1-7."}) == []


@pytest.mark.parametrize("user, lets, wrong", [("bob", True, []), ("bob", False, ["a writer can't write"]), ("carol", False, []), ("carol", True, ["a reader writes"])])
def test_who_only_reads_writes_nothing(user, lets, wrong):
    there, made = wiki(), {}

    def save(page, text):
        if lets:
            made[page] = text
        return 302 if lets else 403

    ledger = spaces_ledger(base=wiki())
    assert [f.lost for f in o3_writes(user, "dev", save, made.get, Rights(ledger, 1, ledger.allowed(1), there))] == wrong


# What the ledger allows of a move.

def o1(ledger, k, there):
    return [f.lost for f in oracles.o1(ledger, k, there)]


def test_a_move_cut_short_may_be_there_or_not_and_answered_must():
    ledger = spaces_ledger(moved())
    assert all(o1(ledger, 3, there) == [] for there in (BEFORE, AFTER, BOTH)) and o1(ledger, 2, AFTER)
    assert o1(ledger, 4, AFTER) == [] and "page gone" in o1(ledger, 4, BEFORE) and "page back" in o1(ledger, 4, BOTH)


@pytest.mark.parametrize("then, there, not_there", [(WENT, AFTER, BEFORE), ([], BEFORE, AFTER)])
def test_the_start_after_a_killed_move_settles_it(then, there, not_there):
    ledger = spaces_ledger(moved(None, []), ("start", "", 6, 8, then))
    assert o1(ledger, 7, there) == o1(ledger, 7, not_there) == [] and o1(ledger, 8, there) == [] and o1(ledger, 8, not_there)


def test_a_hand_edit_that_went_along_was_not_written_over():
    edit = ("edit by hand", SAFE, 1, 2, [["page", OLD, TEXT]])
    assert spaces_ledger(edit, moved(5, sent=3), base={}).kept(6, AFTER) == []
    assert spaces_ledger(edit, moved(None, WENT[1:], sent=3), ("start", "", 6, 8, WENT[:1]), base={}).kept(9, AFTER) == []
    assert len(spaces_ledger(edit, ("delete", VERSION, 3, 5, WENT[:1]), base={}).kept(6, {})) == 1


# O4.

def asked(folder, there, k=3, log="", ledger=None):
    v, excused = oracles.Verdict(), set()
    o4(ledger or spaces_ledger(moved()), k, folder, there, log, v, excused)
    return [f.lost for f in v.findings], dict(v.met), sum(v.unasked.values()), excused


def test_a_page_is_in_one_space(tmp_path):
    assert asked(tmp_path, BEFORE)[0] == asked(tmp_path, AFTER)[0] == []
    assert asked(tmp_path, BOTH)[0] == ["page in both spaces, no record"]
    assert asked(tmp_path, {})[0] == ["page in neither space, no record"]
    assert asked(tmp_path, {("page", NEW): [TEXT]})[0] == ["page without its upload, no record"]
    assert asked(tmp_path, {**BEFORE, ("upload", UP): [UPLOADED]})[0] == []       # what came over before the stop


def test_a_folder_goes_whole(tmp_path):
    move = {**MOVE, "pages": {OLD: NEW, "main/b.md": "dev/b.md"}, "texts": {NEW: TEXT, "dev/b.md": "b"}, "uploads": {}}
    ledger = spaces_ledger(moved(move=move))
    assert asked(tmp_path, {("page", NEW): [TEXT], ("page", "dev/b.md"): ["b"]}, ledger=ledger)[0] == []
    assert asked(tmp_path, {("page", NEW): [TEXT], ("page", "main/b.md"): ["b"]}, ledger=ledger)[0] == ["folder half moved, no record"]


@pytest.mark.parametrize("values, wrong", [([FROM], []), ([TO], []), ([FROM, TO], ["task in both spaces, no record"]), ([], ["task in neither space, no record"])])
def test_a_task_is_in_one_space(tmp_path, values, wrong):
    ledger = spaces_ledger(moved(did=[["task", "t", TO]], move=TASK_MOVE), base={("task", "t"): [FROM]})
    assert asked(tmp_path, {("task", "t"): values} if values else {}, ledger=ledger)[0] == wrong


def test_a_move_a_later_operation_changed_is_counted_not_passed(tmp_path):
    ledger = spaces_ledger(moved(), ("save", VERSION, 5, 6, [["page", NEW, "later"]]))
    assert asked(tmp_path, BOTH, 7, ledger=ledger)[:3] == ([], {}, 1)


def record_in(folder, *names, id="00ab"):
    its = folder / ".zone/sequences" / id
    its.mkdir(parents=True)
    (its / "intent.json").write_text(json.dumps({"id": id, "parts": [{"store": "dev"}, {"store": "main"}]}))
    for n, name in enumerate(names or (NEW, "a.md"), 1):
        (its / f"part-{n}.json").write_text(json.dumps({"writes": [{"rel": name}]}))
    return its


def test_a_record_is_read_with_its_files_and_one_that_cannot_be_is_said(tmp_path):
    its = record_in(tmp_path)
    record, = records(tmp_path)
    assert record.names == {NEW, OLD} and record.spaces == {"dev", "main"} and not record.broken
    (its / "intent.json").write_text("")
    assert records(tmp_path)[0].broken
    assert asked(tmp_path, BOTH)[0] == ["page in both spaces, no record"]


LEFT = 'A sequence 00ab has its part in the store "main" left (why, never tried again), kept for an admin'


def test_a_move_left_to_the_admin_is_counted_only_within_its_words(tmp_path):
    record_in(tmp_path)
    for space in ("main", "dev"):
        (tmp_path / space / ".git").mkdir(parents=True)
    closed = {("space", "dev"): [members("tester:owns", ended=True)]}
    left = ["page in both spaces, its record left open"]
    assert asked(tmp_path, {**BOTH, **closed}, log=LEFT) == ([], {limits.MOVE_LEFT: 1}, 0, {"00ab"})
    assert asked(tmp_path, {**BOTH, ("space", "dev"): [ALL]}, log=LEFT)[0] == left       # open, made, no save after
    assert asked(tmp_path, {**BOTH, **closed}, log="")[0] == left                       # the log doesn't name it
    assert asked(tmp_path, {**BOTH, **closed, ("page", OLD): ["cut"]}, log=LEFT)[0] == left     # not whole
    (tmp_path / "dev/.git").rmdir()
    assert asked(tmp_path, BOTH, log=LEFT)[1] == {limits.MOVE_LEFT: 1}


@pytest.mark.parametrize("sent, met", [(9, True), (5, False)])
def test_a_save_after_a_start_that_held_the_move_is_the_limits(tmp_path, sent, met):
    record_in(tmp_path)
    for space in ("main", "dev"):
        (tmp_path / space / ".git").mkdir(parents=True)
    save, start = ("save", VERSION, sent, sent + 1, [["page", "dev/z.md", "z"]]), ("start", "", 7, 8, [])
    ledger = spaces_ledger(moved(None, []), *((start, save) if met else (save, start)))
    assert bool(asked(tmp_path, BOTH, 11, LEFT, ledger)[1]) == met


@pytest.mark.parametrize("how, later, committed, met", [(PLACE, AGE - 0.5, False, True), (PLACE, AGE + 0.5, False, False), (SAFE, 1, False, False), (PLACE, 1, True, False)])
def test_a_hand_edit_moved_unsynced_is_the_limits_to_the_age(how, later, committed, met):
    edit = ("edit by hand", how, 1, 2, [["page", OLD, TEXT]], {"open": [OLD]})
    between = [("commit all", COMMIT, 3, 4, [])] if committed else []
    ledger = spaces_ledger(edit, *between, moved(7, sent=5), times=[0.0] * 9 + [later] * 3)
    there = {**AFTER, ("page", NEW): ["cut"]}
    counted = oracles.Counter()
    assert [f.lost for f in oracles.o1(ledger, 10, there, met=counted)] == ([] if met else ["page cut"])
    assert dict(counted) == ({limits.MOVED_FILE: 1} if met else {})


EDIT = ("edit by hand", PLACE, 1, 2, [["page", OLD, TEXT]], {"open": [OLD]})
EDITED = {("page", OLD): ["before"], ("page", "main/b.md"): ["b"]}
TWO = {**MOVE, "pages": {OLD: NEW, "main/b.md": "dev/b.md"}, "texts": {NEW: TEXT, "dev/b.md": "b"}, "uploads": {}}
B_OLD, B_NEW = {("page", "main/b.md"): ["b"]}, {("page", "dev/b.md"): ["b"]}


@pytest.mark.parametrize("there, wrong", [
    ({("page", OLD): ["cu"], ("page", NEW): [TEXT], **B_NEW}, []),              # its old copy, that no sync covered
    ({("page", OLD): ["cu"], ("page", NEW): [TEXT], **B_OLD}, ["page in both spaces"]),       # b.md isn't over yet
    ({("page", NEW): [TEXT], **B_OLD}, ["folder half moved"]),
    ({("page", OLD): ["cu"], ("page", NEW): [TEXT]}, ["page in both spaces", "page in neither space"]),
    ({("page", NEW): [TEXT]}, ["page in neither space"]),
    ({("page", OLD): ["cu"], ("page", NEW): [TEXT], ("page", "main/b.md"): ["b"], **B_NEW}, ["page in both spaces"]),   # b.md, which nobody edited
    (B_NEW, ["page in neither space"])])
def test_a_hand_edit_moved_unsynced_excuses_that_page_alone(tmp_path, there, wrong):
    record_in(tmp_path)
    ledger = spaces_ledger(EDIT, moved(None, [], TWO, sent=3), base=EDITED)
    found, met, _, _ = asked(tmp_path, there, 5, LEFT, ledger)
    assert [said.split(",")[0] for said in found] == wrong
    assert met == ({limits.MOVED_FILE: 1} if ("page", OLD) in there and ("page", "dev/b.md") in there else {})


def test_a_lost_upload_is_never_a_copy_left_whole(tmp_path):
    record_in(tmp_path)
    for space in ("main", "dev"):
        (tmp_path / space / ".git").mkdir(parents=True)
    closed = {("space", "dev"): [members("tester:owns", ended=True)]}
    lost = {thing: value for thing, value in {**BOTH, **closed}.items() if thing[0] != "upload"}
    found, met, _, _ = asked(tmp_path, lost, log=LEFT)
    assert [said.split(",")[0] for said in found] == ["page in both spaces", "page without its upload"] and met == {}


def test_a_text_a_cut_move_never_brought_over_stays_secret():
    there, leak = wiki(WITHOUT_BOB), {"/search?q=zqt": "zqt-1-7."}
    move = {**MOVE, "from": "dev", "to": "main", "pages": {DEV_PAGE: "main/w.md"}, "texts": {"main/w.md": "zqt-1-7."}, "uploads": {}}
    ledger = spaces_ledger(moved(None, [], move=move), base=there)
    assert reads_wrong(ledger, 3, "bob", there, shown=leak) == ["one who was never a member reads again: a text is shown"]
    came = {thing: value for thing, value in there.items() if thing != ("page", DEV_PAGE)} | {("page", "main/w.md"): ["zqt-1-7."]}
    assert reads_wrong(ledger, 3, "bob", came, shown=leak) == []
    # Taken back by the start, and in the history of the space it was moved to.
    assert reads_wrong(ledger, 3, "bob", there, past=lambda space: {"zqt-1-7."} if space == "main" else set(), shown=leak) == []


# The rest of the judging.

def test_a_space_without_its_history_is_found(tmp_path):
    (tmp_path / "dev").mkdir()
    ledger = spaces_ledger(("make space", VERSION, 2, 4, [["space", "dev", ALL]]), base={})
    ask = lambda k, now=5.0: [f.lost for f in spaces.lost_histories(ledger.allowed(k), tmp_path, {"dev": [("c", 4)]}, now, AGE)]
    assert ask(3) == [] and ask(5) == ["a space's history gone"] and ask(3, 4 + AGE + 2) == ["a space's history gone"]
    (tmp_path / "dev/.git").mkdir()
    assert ask(5) == []


def test_an_open_record_o4_spoke_of_is_not_found_twice(tmp_path):
    record_in(tmp_path)
    assert [f.lost for f in oracles.o7_log(tmp_path, "")] == ["a record left open"]
    assert asked(tmp_path, BOTH)[3] == {"00ab"} and oracles.o7_log(tmp_path, "", {"00ab"}) == []
    assert asked(tmp_path, AFTER)[3] == set()


def test_what_the_log_says_of_a_space_held_by_an_open_move():
    assert oracles._held("git: what was saved in /w/dev before a power cut may not all be committed "
                         "(a change across spaces that reaches into it is still open): the next start looks again", oracles.Path("/w/dev"))
    assert not oracles._held("what was saved in /w/dev before a power cut may not all be committed (another reason)", oracles.Path("/w/dev"))


@pytest.mark.parametrize("left, found, wrong", [(BOTH, AFTER, ""), (BEFORE, BEFORE, ""), (BOTH, BOTH, "half done"), (BOTH, {}, "half done"), (AFTER, BEFORE, "holds")])
def test_the_start_after_a_killed_move_is_held_to_it(tmp_path, monkeypatch, left, found, wrong):
    """What the kill left, and what the start makes of it."""
    folder, lies = tmp_path, {}
    monkeypatch.setattr(ops, "look", lambda wiki: dict(lies))
    monkeypatch.setattr(ops, "all_uncommitted", lambda wiki: [])
    plan = ops.Epoch(random.Random(1), "zqt-1")
    plan.wiki, plan.there, plan.open, plan.cut, plan.stopped = folder, dict(left), [], MOVE, False
    plan.s = SimpleNamespace(marks=[], length=lambda: 1, start=lambda: lies.update(found))
    plan.start(False)
    said = plan.s.marks[-1].get("wrong", "")
    assert (wrong in said and bool(said)) if wrong else not said, said
    assert plan.cut is None
