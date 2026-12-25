"""The crash hunt's oracles of several spaces (tests/crash/spaces.py): O3, who
sees and changes what, and O4, a move is whole on one side, with their limits,
what the ledger allows of a move, and the start after a killed one. On folders
and answers made by hand, each whole and spoilt; no server, no strace."""

import hashlib
import json
import random
from types import SimpleNamespace

import pytest

from tests.crash import limits, ops, oracles, spaces
from tests.crash.fsmodel import AGE, FILE, FOLDER, Inode, Log
from tests.crash.ledger import COMMIT, PERSONS, PLACE, SAFE, VERSION, Ledger, address, asked_as, beyond, carried, gives, kept_at, listed, listed_private, look, places, space_of, task_file
from tests.crash.plants import PLANTS
from tests.crash.putback import settings_put_back  # noqa: F401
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
        if path.startswith("/page/") and path != "/page/_deleted":
            name = path.removeprefix("/page/") + ".md"
            return (200, there["page", name][0]) if may(space_of(name)) and ("page", name) in there else (404, "")
        if path.startswith(("/_tasks/files/", "/uploads/_tasks/")):
            task, file = path.removeprefix("/uploads").split("/")[-3 if path.startswith("/_") else -2::2 if path.startswith("/_") else 1]
            its = [space for space in spaces.spaces_of(there, task) if ("upload", task_file(space, task, file)) in there]
            return (200, "") if any(may(space) for space in its) else (404, "")
        if "/_assets/" in path:
            return (200, "") if any(may(space_of(name)) for kind, name in there if kind == "upload" and kept_at(space_of(name), name.split("/")[-1]) == path) else (404, "")
        what, _, rest = path.removeprefix("/api").lstrip("/").partition("/")
        if what in ("folder", "history", "revision", "page-preview"):
            return (200, "") if may(space_of(rest)) else (404, "")
        if path == "/api/tasks":
            return 200, json.dumps([{"id": task} for (kind, task), values in there.items() if kind == "task" and any(may(spaces.task_space(v)) for v in values)])
        return 200, "[]"
    return get


VERSIONS = {DEV_PAGE: "ab" * 20}
GONE = {"dev/gone.md": "ef" * 20}


def reads_wrong(ledger, k, user, there, past=lambda space: set(), **how):
    v = oracles.Verdict()
    o3_reads(user, serving(there, user, **how), Rights(ledger, k, ledger.allowed(k), there, past, VERSIONS, GONE), {}, v)
    return [f.lost for f in v.findings]


def taking_bob_out(**base):
    return spaces_ledger(("take out a member", VERSION, 2, 4, [["space", "dev", WITHOUT_BOB]]), base=wiki(**base))


@pytest.mark.parametrize("k, lies", [(2, ALL), (3, ALL), (3, WITHOUT_BOB), (4, WITHOUT_BOB)])
def test_each_user_reads_what_the_lists_allow(k, lies):
    for user in ("tester", "bob", "carol"):
        assert reads_wrong(taking_bob_out(), k, user, wiki(lies)) == []


def test_a_removed_member_who_reads_again_is_found():
    found = reads_wrong(taking_bob_out(), 4, "bob", wiki(ALL))
    assert {f"a removed member reads again: {what}" for what in ("a page", "an upload", "a task", "a text is shown", "a folder", "a page's history",
                                                                 "an old version", "a page's preview", "a deleted page's history",
                                                                 "a deleted page's version")} == set(found)
    assert reads_wrong(taking_bob_out(), 3, "bob", wiki(WITHOUT_BOB), reads={"main", "dev"})     # it lies there, and isn't obeyed
    assert all(PLANTS["P6"].names(f"O3 | none | {lost}") for lost in found)


def test_one_who_may_read_must():
    found = reads_wrong(taking_bob_out(), 4, "carol", wiki(WITHOUT_BOB), reads={"main"})
    assert found == [f"a member doesn't read {what}" for what in ("a page", "an upload", "a folder", "a page's history", "an old version",
                                                                  "a page's preview", "a task")]
    assert reads_wrong(taking_bob_out(), 4, "carol", wiki(WITHOUT_BOB), shown={"/page/dev/p": "another"}) == ["a member doesn't read a page"]


@pytest.mark.parametrize("path", spaces.VIEWS)
def test_a_secret_shown_in_a_view_is_found(path):
    leak = json.dumps([{"id": "x", "title": "zqt-1-7."}])
    assert reads_wrong(taking_bob_out(), 4, "bob", wiki(WITHOUT_BOB), shown={path: leak}) == ["a removed member reads again: a text is shown"]
    assert reads_wrong(taking_bob_out(), 4, "carol", wiki(WITHOUT_BOB), shown={path: json.dumps([{"id": "t", "title": "zqt-1-7."}])}) == []


@pytest.mark.parametrize("path", ["/changes", "/folder/main", "/page/_deleted", "/api/pages", "/history/dev/p"])
@pytest.mark.parametrize("shown", ["Edit dev/p", '<a href="/page/dev/p">', '"dev%2Fp"', "~dev/p."])
def test_the_name_of_a_page_the_user_may_not_read_is_as_secret(path, shown):
    ask = lambda user: [lost for lost in reads_wrong(taking_bob_out(), 4, user, wiki(WITHOUT_BOB), shown={path: shown}) if "name" in lost]
    # A page asked for by its name may be called by it in the answer.
    assert ask("bob") == (["a removed member reads again: a page's name is shown"] if "dev/p" not in path else []) and ask("carol") == []
    assert reads_wrong(taking_bob_out(), 4, "bob", wiki(WITHOUT_BOB), shown={"/changes": "dev/p2 dev/p/q xdev/p main/p"}) == []


@pytest.mark.parametrize("shown", [
    "Upload dev/_assets/x.bin", '<a href="/spaces/dev/_assets/x.bin">', "added x.bin", "dev/_tasks/files/t/_assets/y.bin", "/_tasks/files/t/_assets/y.bin"])
def test_the_name_of_an_upload_the_user_may_not_read_is_as_secret(shown):
    there = wiki(WITHOUT_BOB) | {("upload", task_file("dev", "t", "y.bin")): ["1 a"]}
    ledger = spaces_ledger(base=there)
    ask = lambda user, there=there: reads_wrong(ledger, 1, user, there, shown={"/changes": shown})
    assert ask("bob") == ["one who was never a member reads again: an upload's name is shown"] and ask("carol") == []


def test_the_name_of_an_upload_that_may_have_lain_where_the_user_reads_is_counted():
    there = wiki(WITHOUT_BOB)
    for had, found, counted in (([], 1, 0), ([["upload", "main/_assets/x.bin", None]], 0, 1)):
        ledger, v = spaces_ledger(("delete", VERSION, 1, 2, had), base=there), oracles.Verdict()
        o3_reads("bob", serving(there, "bob", shown={"/changes": "added x.bin"}), Rights(ledger, 3, ledger.allowed(3), there), {}, v)
        assert len(v.findings) == found and v.unasked[UNSURE + "it lay there"] == counted
    # It lies there now too: no secret.
    both = there | {("upload", "main/_assets/x.bin"): ["1 a"]}
    assert reads_wrong(spaces_ledger(base=both), 1, "bob", both, shown={"/changes": "added x.bin"}) == []


UNSURE = "O3: which upload a name shown is of, as one where the user may read is called so too: "
CAME = "main/_assets/x.bin"


@pytest.mark.parametrize("answered, files, why", [
    (None, set(), ""), (None, {"main/_assets/y.bin"}, ""), (None, {CAME}, "it is in its history"), (None, None, "git can't say whether it lay there"),
    (4, set(), "it lay there")])
def test_the_name_of_an_upload_a_cut_move_never_brought_over_stays_secret(answered, files, why):
    """files: what git says of main's history, None where it can't. What is
    counted is told by one example."""
    there, v = wiki(WITHOUT_BOB), oracles.Verdict()
    move = {**MOVE, "from": "dev", "to": "main", "pages": {DEV_PAGE: "main/w.md"}, "texts": {"main/w.md": "zqt-1-7."}, "uploads": {CAME: "1 a"}}
    ledger = spaces_ledger(moved(answered, [["upload", CAME, "1 a"]] if answered else [], move=move), base=there)
    rights = Rights(ledger, 5, ledger.allowed(5), there, files=lambda space: files if space == "main" else set())
    for path in ("/changes", "/api/pages"):
        o3_reads("bob", serving(there, "bob", shown={path: "added x.bin"}), rights, {}, v)
    if not why:
        assert [f.lost for f in v.findings] == ["one who was never a member reads again: an upload's name is shown"] * 2 and v.unasked == {}
        return
    assert v.findings == [] and v.unasked == {UNSURE + why: 2}
    assert v.examples == {UNSURE + why: "GET /changes shows bob x.bin, called as an upload of dev, which they may not read, and as one of main, which they may"}


def test_each_reason_a_name_is_only_counted_for_has_its_example():
    there, v = wiki(WITHOUT_BOB) | {("upload", "dev/_assets/y.bin"): ["1 a"]}, oracles.Verdict()
    move = {**MOVE, "from": "dev", "to": "main", "pages": {}, "texts": {}, "uploads": {CAME: "1 a"}}
    ledger = spaces_ledger(("delete", VERSION, 1, 2, [["upload", "main/_assets/y.bin", None]]), moved(None, [], move=move, sent=3), base=there)
    o3_reads("bob", serving(there, "bob", shown={"/changes": "added x.bin and y.bin"}), Rights(ledger, 5, ledger.allowed(5), there, files=lambda space: None), {}, v)
    assert v.findings == [] and {why: one.split(",")[0] for why, one in v.examples.items()} == {
        UNSURE + "it lay there": "GET /changes shows bob y.bin", UNSURE + "git can't say whether it lay there": "GET /changes shows bob x.bin"}


@pytest.mark.parametrize("of_dev, shown, more", [(1, "dev/p0", []), (7, " ".join(f"dev/p{n}" for n in range(7)), ["2 more"])])
def test_each_space_a_name_or_a_text_leaked_of_has_its_own_finding(of_dev, shown, more):
    there = wiki(WITHOUT_BOB) | {("page", "~/tester/journal/a.md"): ["zqt-2-2."]} | {("page", f"dev/p{n}.md"): [f"zqt-7-{n}."] for n in range(of_dev)}
    ledger, texts = spaces_ledger(base=there), " ".join(f"zqt-7-{n}." for n in range(of_dev))
    for said, what in ((f"{shown} ~/tester/journal/a", "a page's name"), (f"{texts} zqt-2-2.", "a text")):
        v = oracles.Verdict()
        o3_reads("bob", serving(there, "bob", shown={"/changes": said}), Rights(ledger, 1, ledger.allowed(1), there), {}, v)
        assert sorted(f.lost for f in v.findings) == [f"one who was never a member reads again: {what} is shown", READS_IT + f"{what} is shown"]
        by = {f.lost.startswith(READS_IT): f.said for f in v.findings}
        assert "of ~/tester/journal," in by[True] and "of dev," in by[False] and [m for m in ("2 more",) if m in by[False]] == more


@pytest.mark.parametrize("by_hand", [False, True])
@pytest.mark.parametrize("settled, past, wrong", [
    ([["upload", "main/_assets/x.bin", None], ["page", "main/w.md", None]], False, True),        # by the start, before anybody was served
    ([["upload", "main/_assets/x.bin", None], ["page", "main/w.md", None]], True, False), ([], False, False)])
def test_what_a_start_took_back_of_a_killed_move_never_lay_there(settled, past, wrong, by_hand):
    """by_hand: a person wrote between the kill and that start. What only a
    later start takes away was served before."""
    there = wiki(WITHOUT_BOB)
    move = {**MOVE, "from": "dev", "to": "main", "pages": {DEV_PAGE: "main/w.md"}, "texts": {"main/w.md": "zqt-1-7."}, "uploads": {CAME: "1 a"}}
    ledger = spaces_ledger(moved(None, [["upload", CAME, "1 a"], ["page", "main/w.md", "zqt-1-7."]], move=move, sent=1),
                           *[("edit by hand", PLACE, 2, 3, [["page", "main/p.md", "zqt-1-6."]])] * by_hand, ("start", "", 4, 5, settled),
                           ("start", "", 6, 7, [] if settled else [["upload", CAME, None], ["page", "main/w.md", None]]), base=there)
    rights = Rights(ledger, 8, ledger.allowed(8), there, lambda space: {"zqt-1-7."} if past and space == "main" else set(),
                    files=lambda space: {CAME} if past and space == "main" else set())
    for shown, what in (("added x.bin", "an upload's name"), ("zqt-1-7.", "a text")):
        o3_reads("bob", serving(there, "bob", shown={"/changes": shown}), rights, {}, v := oracles.Verdict())
        assert [f.lost for f in v.findings] == [f"one who was never a member reads again: {what} is shown"] * wrong
        assert v.unasked.total() == (not wrong and "x.bin" in shown)


@pytest.mark.parametrize("started", [False, True])
def test_what_a_killed_move_left_was_served_only_once_a_start_had_answered(started):
    """A person wrote after the kill, and the cut is in the next start, or after it. A start before the kill served
    none of it, and that the space it came from has the text in its history says nothing of the one it was to go to."""
    there = wiki(WITHOUT_BOB)
    move = {**MOVE, "from": "dev", "to": "main", "pages": {DEV_PAGE: "main/w.md"}, "texts": {"main/w.md": "zqt-1-7."}, "uploads": {CAME: "1 a"}}
    ledger = spaces_ledger(("start", "", 1, 2, []), moved(None, [["upload", CAME, "1 a"], ["page", "main/w.md", "zqt-1-7."]], move=move, sent=3),
                           ("edit by hand", PLACE, 4, 5, [["page", "main/p.md", "zqt-1-6."]]), ("start", "", 6, 8, []), base=there)
    k, of_dev = 9 if started else 7, lambda its: lambda space: its if space == "dev" else set()
    for shown, what in (("added x.bin", "an upload's name"), ("zqt-1-7.", "a text")):
        o3_reads("bob", serving(there, "bob", shown={"/changes": shown}), Rights(ledger, k, ledger.allowed(k), there, of_dev({"zqt-1-7."}), files=of_dev({"dev/_assets/x.bin", CAME})), {}, v := oracles.Verdict())
        assert [f.lost for f in v.findings] == [f"one who was never a member reads again: {what} is shown"] * (not started)


def test_what_a_killed_start_took_back_never_lay_there():
    there = wiki(WITHOUT_BOB)
    move = {**MOVE, "from": "dev", "to": "main", "pages": {}, "texts": {}, "uploads": {CAME: "1 a"}}
    ledger = spaces_ledger(moved(None, [["upload", CAME, "1 a"]], move=move, sent=1), ("start", "", 2, None, [["upload", CAME, None]]),
                           ("start", "", 4, 5, []), base=there)
    assert reads_wrong(ledger, 6, "bob", there, shown={"/changes": "added x.bin"}) == ["one who was never a member reads again: an upload's name is shown"]


def test_the_name_of_an_upload_known_only_as_a_moves_target_is_secret():
    there = wiki(WITHOUT_BOB) | {("upload", "main/_assets/y.bin"): ["1 a"]}
    move = {**MOVE, "pages": {MAIN_PAGE: "dev/w.md"}, "texts": {"dev/w.md": "zqt-1-8."}, "uploads": {"dev/_assets/y.bin": "1 a"}}
    ledger = spaces_ledger(moved(None, [], move=move), base=there)
    found = lambda user, shown: reads_wrong(ledger, 3, user, there, shown={"/changes": shown})
    assert found("bob", "moved to dev/_assets/y.bin") == ["one who was never a member reads again: an upload's name is shown"]
    assert found("carol", "moved to dev/_assets/y.bin") == [] and found("bob", "added y.bin") == []


@pytest.mark.parametrize("shown, wrong", [("zqt-1-7.", "a text is shown"), ("dev/p", "a page's name is shown"), ("dev/_assets/x.bin", "an upload's name is shown")])
def test_who_was_taken_out_is_shown_nothing_though_the_cut_allows_both_lists(shown, wrong):
    """The list that lies there says it, where the ledger allows the one before too."""
    ask = lambda lies: reads_wrong(taking_bob_out(), 3, "bob", wiki(lies), shown={"/changes": shown})
    assert ask(WITHOUT_BOB) == [f"a removed member reads again: {wrong}"] and ask(ALL) == []


@pytest.mark.parametrize("path, what", [("/page/dev/gone", "a deleted page"), ("/history/dev/gone", "a deleted page's history"),
                                        (f"/revision/dev/gone/{GONE['dev/gone.md']}", "a deleted page's version")])
def test_a_deleted_page_is_asked_for_by_who_may_not_read_it(path, what):
    assert reads_wrong(taking_bob_out(), 4, "bob", wiki(WITHOUT_BOB), shown={path: ""}) == [f"a removed member reads again: {what}"]
    assert reads_wrong(taking_bob_out(), 4, "carol", wiki(WITHOUT_BOB), shown={path: ""}) == []


def test_a_page_that_is_gone_or_was_to_come_has_its_name_kept_too():
    move = {**MOVE, "pages": {MAIN_PAGE: "dev/w.md"}, "texts": {"dev/w.md": "zqt-1-8."}, "uploads": {}}
    ledger = spaces_ledger(("delete", VERSION, 1, 2, [["page", "dev/old.md", None]]), moved(None, [], move, sent=3), base=wiki(WITHOUT_BOB))
    for name in ("dev/old", "dev/w"):
        assert reads_wrong(ledger, 4, "bob", wiki(WITHOUT_BOB), shown={"/page/_deleted": name}) == ["one who was never a member reads again: a page's name is shown"]


def test_what_lies_there_and_what_was_written_since_is_secret_too():
    leak = {"/changes": "zqt-1-2."}
    for there, did in (({("page", "dev/new.md"): ["zqt-1-2."]}, []), ({}, [["page", "dev/new.md", "zqt-1-2."]]), ({}, [["task", "n", json.dumps(["zqt-1-2.", "", False, "dev/l"])]])):
        ledger = spaces_ledger(("save", VERSION, 1, 2, did), base=wiki(WITHOUT_BOB))
        assert reads_wrong(ledger, 3, "bob", wiki(WITHOUT_BOB, **there) if not there else {**wiki(WITHOUT_BOB), **there},
                           shown=leak) == ["one who was never a member reads again: a text is shown"], did
    # And one that lies where the user reads is none, whoever else had it.
    assert reads_wrong(spaces_ledger(base=wiki(WITHOUT_BOB)), 1, "bob", {**wiki(WITHOUT_BOB), ("page", "main/n.md"): ["zqt-1-7."]}, shown={"/changes": "zqt-1-7."}) == []


def test_a_search_that_is_full_is_counted():
    v, there = oracles.Verdict(), wiki()
    ledger = spaces_ledger(base=there)
    for n in (spaces.SEARCH_MAX - 1, spaces.SEARCH_MAX):
        o3_reads("bob", serving(there, "bob", shown={"/search?q=zqt": '<div class="search-result-card">' * n}), Rights(ledger, 1, ledger.allowed(1), there), {}, v)
    assert v.unasked == {"O3: what /search leaves out, as it is full": 1}


def test_a_view_that_fails_is_one_finding_for_all_and_says_of_a_broken_history():
    there, failed = wiki(), {}
    ledger = spaces_ledger(base=there)
    for user in ("bob", "carol"):
        whole = serving(there, user)
        rights = Rights(ledger, 1, ledger.allowed(1), there)
        o3_reads(user, lambda path, whole=whole: (500, "") if path == "/changes" else whole(path), rights, failed, v := oracles.Verdict())
        assert v.findings == []

    def asked(left=(), accepted=(), failed=failed, there=there):
        spaces.not_served(failed, Rights(ledger, 1, ledger.allowed(1), there), set(left), dict.fromkeys(accepted, limits.ON_LOST), v := oracles.Verdict())
        assert v.unasked == {f"O3: what {path} shows, as it fails": 1 for path in failed}
        return v.findings, v.met[limits.ON_LOST]

    (said,), _ = asked()
    assert (said.oracle, said.lost) == ("O7", "/changes fails")
    (said,), _ = asked(["dev"])
    assert said.lost == "/changes fails beside a broken history" and "bob" in said.said and "carol" in said.said and "dev" in said.said
    assert asked(["ops"])[0][0].lost == "/changes fails" and asked(["dev"], failed={}) == ([], 0)     # one they don't read
    # /page/_deleted reads the same histories: no kind of its own beside a broken one, one of its own beside whole ones.
    deleted = {"/page/_deleted": {"bob": 500}}
    assert asked(["dev"], failed=deleted)[0][0].lost == "/changes fails beside a broken history" and asked(["dev"], ["dev"], deleted) == ([], 1)
    assert asked(failed=deleted)[0][0].lost == asked(["ops"], failed=deleted)[0][0].lost == "/page/_deleted fails"
    both = {**failed, **deleted}
    (said,), _ = asked(["dev"], failed=both)
    assert "/changes" in said.said and "/page/_deleted" in said.said and asked(["dev"], ["dev"], both) == ([], 1) and len(asked(failed=both)[0]) == 2
    # Beside a person's commit on a lost one, that 500 is part of the limit; not another view's, answer or history.
    assert asked(["dev"], ["dev"]) == ([], 1)
    assert len(asked(["dev", "main"], ["dev"])[0]) == len(asked(["ops"], ["ops"])[0]) == 1
    assert len(asked(["dev"], ["dev"], {"/changes": {"bob": 502}})[0]) == len(asked(["dev"], ["dev"], {"/tasks": {"bob": 500}})[0]) == 1


@pytest.mark.parametrize("view, part", [("/history/", True), ("/revision/", True), ("/folder/", False), ("/api/page-preview/", False)])
def test_a_page_whose_space_was_left_broken_within_a_limit_has_no_history(view, part):
    """Of that space alone: another's is a finding, whoever reads the broken one too."""
    there = wiki()
    ledger = spaces_ledger(base=there)
    rights = Rights(ledger, 1, ledger.allowed(1), there, versions=VERSIONS)

    def asked(space, status=500, user="bob", rights=rights, accepted=("dev",), there=there):
        whole, failed, v = serving(there, user), {}, oracles.Verdict()
        o3_reads(user, lambda path: (status, "") if path.startswith(f"{view}{space}") else whole(path), rights, failed, v)
        spaces.not_served(failed, rights, {"dev"}, dict.fromkeys(accepted, limits.ON_LOST), v)
        assert v.unasked == {f"O3: what {view}… shows, as it fails": 1}
        return [f.lost for f in v.findings], v.met[limits.ON_LOST]

    beside = [f"{view}… fails beside a broken history"]
    assert asked("dev") == (([], 1) if part else (beside, 0))
    assert asked("dev", status=502) == asked("dev", accepted=()) == (beside, 0)
    main = Rights(ledger, 1, ledger.allowed(1), there, versions={MAIN_PAGE: "ab" * 20})
    if view != "/folder/":
        assert asked("main", rights=main) == ([f"{view}… fails"], 0)
    out = wiki(WITHOUT_BOB)
    ledger_out = spaces_ledger(base=out)
    assert asked("dev", rights=Rights(ledger_out, 1, ledger_out.allowed(1), out, versions=VERSIONS), there=out) == ([f"{view}… fails"], 0)


def test_a_folder_that_fails_is_no_leak_and_said_as_failing():
    there, failed = wiki(WITHOUT_BOB), {}
    ledger = spaces_ledger(base=there)
    whole = serving(there, "bob")
    o3_reads("bob", lambda path: (500, "") if path == "/folder/dev" else whole(path), Rights(ledger, 1, ledger.allowed(1), there), failed, v := oracles.Verdict())
    assert v.findings == [] and failed == {"/folder/… of dev": {"bob": 500}}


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
    # Another move of the same page, not answered and so without a trace yet; it is asked for itself.
    on = {**MOVE, "from": "dev", "to": "ops", "pages": {NEW: "ops/a.md"}, "texts": {"ops/a.md": TEXT}, "uploads": {}}
    assert asked(tmp_path, AFTER, 6, ledger=spaces_ledger(moved(), moved(None, [], on, sent=5)))[:3] == ([], {}, 1)
    # A start that finished the move is its own end.
    assert asked(tmp_path, BOTH, 9, ledger=spaces_ledger(moved(None, WENT[1:]), ("start", "", 6, 8, WENT[:1])))[0] == ["page in both spaces, no record"]


def test_after_the_start_a_killed_move_allows_nothing_more():
    """The start that settled it settles it for good."""
    save = ("save", VERSION, 9, 10, [["page", "main/z.md", "z"]])
    ledger = spaces_ledger(moved(None, []), ("start", "", 5, 6, WENT), ("start", "", 7, 8, []), save)
    z = {("page", "main/z.md"): ["z"]}
    assert o1(ledger, 10, {**AFTER, **z}) == [] and "page gone" in o1(ledger, 10, {**BEFORE, **z})
    # What the first start settled, a deletion after it, and a second start.
    ledger = spaces_ledger(moved(None, []), ("start", "", 4, 5, []), ("delete", VERSION, 6, 7, WENT[:1]), ("start", "", 8, 9, []))
    assert o1(ledger, 9, {}) == [] and ledger.allowed(9)["page", OLD].last["name"] == "delete"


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
    assert asked(tmp_path, BOTH)[0] == ["page in both spaces, no record that can be read"]


def test_a_record_of_a_task_is_known_by_its_lists_files(tmp_path):
    record_in(tmp_path, "_tasks/lists/l/tasks.json", "_tasks/lists/l/closed.json")
    ledger = spaces_ledger(moved(None, [], TASK_MOVE), base={("task", "t"): [FROM]})
    found, _, _, excused = asked(tmp_path, {("task", "t"): [FROM, TO]}, ledger=ledger)
    assert found == ["task in both spaces, its record left open: the log doesn't say"] and excused == {"00ab"}


@pytest.mark.parametrize("line, why", [
    ('isn\'t finished and removed: its part in the store "main" is in place, its commit can\'t be told (main: gitstore: git rev-parse HEAD failed (exit 1): ): nothing',
     "isn't finished and removed: its part in the store S is in place, its commit can't be told (S: gitstore: git rev-parse HEAD failed (exit 1): ): nothing"),
    ('isn\'t finished and removed: its first part in the store "dev" has 0 of its 1 files placed', "isn't finished and removed: its first part in the store S has none of its files placed"),
    ('isn\'t finished and removed: its first part in the store "main" has 3 of its 3 files placed', "isn't finished and removed: its first part in the store S has all of its files placed"),
    ('has its part in the store "main" left (dev/p7.md isn\'t as it was, never tried again), kept for an admin', "left: F isn't as it was")])
def test_a_record_left_open_is_keyed_by_its_reason_alone(tmp_path, line, why):
    for space in ("main", "dev"):
        (tmp_path / space).mkdir()
    record_in(tmp_path)
    assert spaces.why_open("00ab", f"A sequence 00ab was\nZonewiki: A sequence 00ab {line}\nA sequence 00cd else", tmp_path) == why
    assert [f.lost for f in oracles.o7_log(tmp_path, f"A sequence 00ab {line}")] == [f"a record left open: {why}"]


def test_two_records_left_for_two_reasons_are_two_findings(tmp_path):
    for its in ("00ab", "00cd", "00ef"):
        record_in(tmp_path, id=its)
    log = "A sequence 00ab isn't finished: one\nA sequence 00cd isn't finished: two\nA sequence 00ef isn't finished: one\n"
    one, two = oracles.o7_log(tmp_path, log)
    assert "00ab" in one.said and "00ef" in one.said and "00cd" in two.said and "00ab" not in two.said


LEFT = 'A sequence 00ab has its part in the store "main" left (why, never tried again), kept for an admin'


def test_a_move_left_to_the_admin_is_counted_only_within_its_words(tmp_path):
    record_in(tmp_path)
    for space in ("main", "dev"):
        (tmp_path / space / ".git").mkdir(parents=True)
    closed = {("space", "dev"): [members("tester:owns", ended=True)]}
    left = ["page in both spaces, its record left open: left: why"]
    assert asked(tmp_path, {**BOTH, **closed}, log=LEFT) == ([], {limits.MOVE_LEFT: 1}, 0, {"00ab"})
    assert asked(tmp_path, {**BOTH, ("space", "dev"): [ALL]}, log=LEFT)[0] == left       # open, made, no save after
    assert asked(tmp_path, {**BOTH, **closed}, log="")[0] == ["page in both spaces, its record left open: the log doesn't say"]      # the log doesn't name it
    assert asked(tmp_path, {**BOTH, **closed, ("page", OLD): ["cut"]}, log=LEFT)[0] == left     # not whole
    (tmp_path / "dev/.git").rmdir()
    assert asked(tmp_path, BOTH, log=LEFT)[1] == {limits.MOVE_LEFT: 1}


@pytest.mark.parametrize("values, met", [([FROM, TO], True), ([FROM.replace("T", "cut"), TO], False), ([FROM, TO.replace("T", "cut")], False)])
def test_a_task_left_in_both_spaces_is_the_limits_only_with_both_copies_whole(tmp_path, values, met):
    record_in(tmp_path, "_tasks/lists/l/tasks.json")
    ledger = spaces_ledger(moved(None, [], TASK_MOVE), base={("task", "t"): [FROM]})      # and no .git: neither space is made
    assert asked(tmp_path, {("task", "t"): values}, 3, LEFT, ledger)[1] == ({limits.MOVE_LEFT: 1} if met else {})


@pytest.mark.parametrize("sent, met", [(9, True), (5, False)])
def test_a_save_after_a_start_that_held_the_move_is_the_limits(tmp_path, sent, met):
    record_in(tmp_path)
    for space in ("main", "dev"):
        (tmp_path / space / ".git").mkdir(parents=True)
    save, start = ("save", VERSION, sent, sent + 1, [["page", "dev/z.md", "z"]]), ("start", "", 7, 8, [])
    ledger = spaces_ledger(moved(None, []), *((start, save) if met else (save, start)))
    assert bool(asked(tmp_path, BOTH, 11, LEFT, ledger)[1]) == met


def test_a_page_cut_where_it_moved_to_is_found_though_edited_by_hand_before():
    edit = ("edit by hand", PLACE, 1, 2, [["page", OLD, TEXT]], {"open": [OLD]})
    ledger = spaces_ledger(edit, moved(7, sent=5))
    assert o1(ledger, 10, {**AFTER, ("page", NEW): ["cut"]}) == ["page cut"]        # the move syncs what it found


EDIT = ("edit by hand", PLACE, 1, 2, [["page", OLD, TEXT]], {"open": [OLD]})
EDITED = {("page", OLD): ["before"], ("page", "main/b.md"): ["b"]}
TWO = {**MOVE, "pages": {OLD: NEW, "main/b.md": "dev/b.md"}, "texts": {NEW: TEXT, "dev/b.md": "b"}, "uploads": {}}
B_OLD, B_NEW = {("page", "main/b.md"): ["b"]}, {("page", "dev/b.md"): ["b"]}


def test_an_old_copy_cut_and_left_is_found_though_edited_by_hand_before(tmp_path):
    record_in(tmp_path)
    for space in ("main", "dev"):
        (tmp_path / space / ".git").mkdir(parents=True)
    ledger = spaces_ledger(EDIT, moved(None, [], TWO, sent=3), base=EDITED)
    for b_old in ({}, B_OLD):
        found, met, _, _ = asked(tmp_path, {("page", OLD): ["cu"], ("page", NEW): [TEXT], **b_old, **B_NEW}, 5, LEFT, ledger)
        assert [said.split(",")[0] for said in found] == ["page in both spaces"] * (1 + bool(b_old)) and met == {}


# A move that waits for a history left as it is.

WAITS = "isn't finished and removed: its "
CANT_TELL = WAITS + 'part in the store "main" is in place, its commit can\'t be told (main: gitstore: git rev-parse HEAD failed (exit 1): ): nothing after it lands'
FIRST = WAITS + 'first part in the store "main" has 3 of its 3 files placed, its commit can\'t be told: main: gitstore: git rev-parse HEAD failed (exit 1): '
NO_INDEX = (WAITS + 'part in the store "main" didn\'t land: main: git ls-files for "Move the page main/a to another space\\n\\nZone-Move: 00ab" failed: '
            "fatal: {folder}/main/.git/index: index file smaller than expected")
OF_ANOTHER = NO_INDEX.replace("fatal: {folder}/main", "fatal: {folder}/dev")


@pytest.mark.parametrize("line, accepted, met", [
    (CANT_TELL, "main", True), (FIRST, "main", True), (NO_INDEX, "main", True),
    (CANT_TELL, "dev", False), (FIRST, "", False), (NO_INDEX, "dev", False),            # another space's history
    (OF_ANOTHER, "main", False), (NO_INDEX.replace("smaller than expected", "corrupt"), "main", False),      # another reason
    (CANT_TELL.replace("gitstore: git rev-parse HEAD failed (exit 1): ", "permission denied"), "main", False),
    (CANT_TELL + "\nA sequence 00ab isn't finished and removed: why", "main", False),    # what the log says last counts
    ('has its part in the store "main" left (why, never tried again), kept for an admin', "main", False)])
def test_a_record_that_waits_for_a_history_left_is_part_of_its_limit(tmp_path, line, accepted, met):
    record_in(tmp_path)
    for space in ("main", "dev"):
        (tmp_path / space / ".git").mkdir(parents=True)
    log, limit = f"A sequence 00ab {line.replace('{folder}', str(tmp_path))}\n", {accepted: limits.PERSONS_COMMIT} if accepted else {}
    counted = oracles.Counter()
    assert bool(oracles.o7_log(tmp_path, log, set(), limit, counted)) != met and counted == ({limits.PERSONS_COMMIT: 1} if met else {})

    def of(there):
        v = oracles.Verdict()
        o4(spaces_ledger(moved(None, [])), 3, tmp_path, there, log, v, set(), limit)
        return len(v.findings), dict(v.met)

    assert of(BOTH) == ((0, {limits.PERSONS_COMMIT: 1}) if met else (1, {}))
    assert of({**BOTH, ("page", OLD): ["cut"]})[0] == of({**BEFORE, ("page", NEW): [TEXT]})[0] - 1 == 1       # never a copy or an upload lost


TWICE = {("task", "t"): [FROM, TO]}


@pytest.mark.parametrize("line, there, met", [
    (FIRST, TWICE, True), (CANT_TELL, TWICE, True),
    (WAITS + "why", TWICE, False), ("", TWICE, False),                                          # left for another reason, or for none that is said
    ('has its part in the store "main" left (why, never tried again), kept for an admin', TWICE, False),
    (FIRST, {("task", "t"): [FROM, TO, TO]}, False), (FIRST, {("task", "t"): [TO, TO]}, False),   # not the old file and the new
    (FIRST, {("task", "t"): [FROM, TO.replace("T", "cut")]}, False)])
def test_a_task_shown_twice_is_the_limits_only_while_its_own_move_waits(tmp_path, line, there, met):
    record_in(tmp_path, "_tasks/lists/l/tasks.json")
    for space in ("main", "dev"):
        (tmp_path / space / ".git").mkdir(parents=True)
    ledger = spaces_ledger(moved(None, [], TASK_MOVE), base={("task", "t"): [FROM]})
    twice = o4(ledger, 3, tmp_path, there, f"A sequence 00ab {line}", oracles.Verdict(), set(), {"main": limits.PERSONS_COMMIT})
    assert twice == ({"t": limits.PERSONS_COMMIT} if met else {})


def test_a_doubled_task_is_excused_by_its_own_name_to_who_reads_both():
    there = {**TWICE, ("task", "u"): [FROM, TO], ("space", "main"): [MAIN], ("space", "dev"): [WITHOUT_BOB]}
    ledger = spaces_ledger(base=there)

    def asked(user, twice, **ids):
        rights = Rights(ledger, 1, ledger.allowed(1), there, twice=twice)
        found = spaces._tasks(user, oracles.Counter({"t": 1, "u": 1, **ids}), rights, v := oracles.Verdict())
        return [f.said for f in found if f.lost == "task shown twice"], dict(v.met)

    waits = {"t": limits.PERSONS_COMMIT}
    assert asked("carol", waits, t=2) == ([], {limits.PERSONS_COMMIT: 1}) and asked("carol", waits) == ([], {})
    for user, twice, ids in (("carol", {}, {"t": 2}), ("carol", waits, {"t": 3}), ("carol", waits, {"u": 2}), ("bob", waits, {"t": 2})):
        said, met = asked(user, twice, **ids)
        assert len(said) == 1 and met == {}
    said, met = asked("carol", waits, t=2, u=2)
    assert "'u'" in said[0] and "'t'" not in said[0] and met == {limits.PERSONS_COMMIT: 1}


def test_every_record_of_a_move_must_wait_for_it(tmp_path):
    for its in ("00ab", "00cd"):
        record_in(tmp_path, id=its)
    for space in ("main", "dev"):
        (tmp_path / space / ".git").mkdir(parents=True)
    log = f"A sequence 00ab {CANT_TELL}\nA sequence 00cd "
    for other, found in ((CANT_TELL, 0), (WAITS + "why", 1)):
        v = oracles.Verdict()
        o4(spaces_ledger(moved(None, [])), 3, tmp_path, BOTH, log + other, v, set(), {"main": limits.PERSONS_COMMIT})
        assert len(v.findings) == found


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
    assert [f.lost for f in oracles.o7_log(tmp_path, "")] == ["a record left open: the log doesn't say"]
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


@pytest.mark.parametrize("gives, wrong", [(TEXT, ""), ("# Page\n\nolder\n", "holds"), (None, "doesn't hold")])
def test_a_page_that_moved_away_is_restored_from_its_old_name(tmp_path, monkeypatch, gives, wrong):
    """The old name offers its Restore; the page is then in both spaces. A
    server that offers none, or brings back another text, is found."""
    lies = {("space", "main"): [MAIN], ("space", "dev"): [ALL], ("page", OLD): [TEXT]}
    monkeypatch.setattr(ops, "look", lambda wiki: dict(lies))
    monkeypatch.setattr(ops, "all_uncommitted", lambda wiki: [])
    plan = ops.Epoch(random.Random(1), "zqt-1")
    plan.wiki, plan.there, plan.open, plan.gone, plan.went = tmp_path, dict(lies), [], {}, {}
    plan.s = SimpleNamespace(marks=[], length=lambda: 1)

    def moves(path, **how):
        del lies["page", OLD]
        lies["page", NEW] = [TEXT]

    def restores(page):
        assert page == "main/a"
        if gives:
            lies["page", OLD] = [gives]

    plan.user = SimpleNamespace(asked=None, post=moves, restore=restores)
    monkeypatch.setattr(plan, "ask_yes", lambda name, ask: "yes")
    assert not plan.restore(None)       # nothing went yet
    plan._move("move page", None, "/rename/main/a", {}, {OLD: NEW}, "dev")
    assert plan.restore(None) and plan.s.marks[-1]["name"] == "restore"
    said = plan.s.marks[-1].get("wrong", "")
    assert (wrong in said and bool(said)) if wrong else not said, said
    assert plan.there["page", NEW] == [TEXT]


# A task's own files.

FILE_IN, FILE_OUT = task_file("dev", "t", "x.bin"), task_file("main", "t", "x.bin")
WITH_FILE = {**TASK_MOVE, "uploads": {FILE_IN: "1 a"}}
IN_DEV = {("upload", FILE_IN): ["1 a"]}


def test_a_tasks_file_is_an_upload_in_its_tasks_folder(tmp_path):
    folder = tmp_path / "dev/_tasks/files/t/_assets"
    folder.mkdir(parents=True)
    (folder / "tasks.json").write_text("abc")
    assert list(look(tmp_path)) == [("upload", task_file("dev", "t", "tasks.json"))]


def test_a_task_that_moves_takes_its_files_along_and_leaves_none():
    there = {("upload", FILE_OUT): ["1 a"], ("upload", task_file("main", "other", "x.bin")): ["1 b"], ("upload", "main/_assets/x.bin"): ["1 c"]}
    move = {**TASK_MOVE, "uploads": carried(there, "t", "main", "dev")}
    assert move == WITH_FILE
    assert gives(move) == {("upload", FILE_IN): "1 a", ("upload", FILE_OUT): None, ("task", "t"): TO}
    want = {thing: {value} for thing, value in gives(move).items()}
    did, had = [["task", "t", TO], ["upload", FILE_IN, "1 a"]], {**there, ("task", "t"): [FROM]}
    assert "doesn't hold nothing" in beyond(did, had, want, True) and not beyond([*did, ["upload", FILE_OUT, None]], had, want, True)


@pytest.mark.parametrize("there, wrong", [
    ({("task", "t"): [TO], ("upload", FILE_IN): ["1 a"]}, []), ({("task", "t"): [FROM], ("upload", FILE_OUT): ["1 a"]}, []),
    ({("task", "t"): [FROM], ("upload", FILE_OUT): ["1 a"], ("upload", FILE_IN): ["1 a"]}, []),       # the copies of a move undone stay
    ({("task", "t"): [TO], ("upload", FILE_OUT): ["1 a"]}, ["task without its file"]),
    ({("task", "t"): [TO], ("upload", FILE_IN): ["0 b"]}, ["task without its file"]), ({("task", "t"): [FROM]}, ["task without its file"])])
def test_a_tasks_file_is_where_the_task_is(there, wrong):
    assert [what for what, _ in spaces.stands(WITH_FILE, there)] == wrong


@pytest.mark.parametrize("user, reads, wrong", [
    ("bob", (), []), ("bob", ("main", "dev"), ["a removed member reads again: a task's file"] * 2), ("carol", ("main", "dev"), []),
    ("carol", ("main",), ["a member doesn't read a task's file"] * 2)])
def test_a_tasks_file_is_read_by_who_sees_the_task_alone(user, reads, wrong):
    there = wiki(WITHOUT_BOB, **{}) | IN_DEV
    how = {"reads": reads} if reads else {}
    assert [w for w in reads_wrong(taking_bob_out(), 5, user, there, **how) if "task's file" in w] == wrong


def test_a_file_whose_task_is_elsewhere_or_gone_is_no_ones():
    ledger, address = taking_bob_out(), f"/_tasks/files/t/_assets/x.bin"
    left = wiki(WITHOUT_BOB) | {("upload", FILE_OUT): ["1 a"]}        # the task is in dev, a copy in main
    gone = {thing: v for thing, v in (wiki(WITHOUT_BOB) | IN_DEV).items() if thing[0] != "task"}
    for there in (left, gone):
        assert not [w for w in reads_wrong(ledger, 5, "carol", there) if "file" in w]
        assert "a task's file that is no one's is served" in reads_wrong(ledger, 5, "carol", there, shown={address: ""})


def test_the_file_of_a_task_in_two_spaces_is_counted_and_still_refused():
    there = wiki(WITHOUT_BOB, **{}) | IN_DEV | {("task", "t"): [FROM, TO]}
    rights = Rights(taking_bob_out(), 5, taking_bob_out().allowed(5), there)
    v = oracles.Verdict()
    spaces._task_files("carol", lambda path: (404, ""), rights, v)
    assert not v.findings and v.unasked["O3: whether a member reads the file of a task in two spaces, whose move waits"] == 2
    spaces._task_files("bob", lambda path: (200, ""), rights, v)
    assert len(v.findings) == 2     # main, which bob reads, has the task and not the file


# Private spaces.

HOME, JOURNAL = "~/tester/home", "~/tester/journal"
OWN = json.dumps([["tester:owns"], "", False])
PRIVATE = {("space", JOURNAL): [OWN], ("page", f"{HOME}/a.md"): ["zqt-2-1."], ("page", f"{JOURNAL}/a.md"): ["zqt-2-2."],
           ("upload", f"{JOURNAL}/_assets/x.bin"): ["1 a"], ("task", "own"): [json.dumps(["zqt-2-3.", "", False, f"{HOME}/l"])]}


def test_a_private_space_is_its_users_alone(tmp_path):
    for folder in (f"{HOME}/.git", f"{JOURNAL}/_tasks", ".zone/spaces/~tester"):
        (tmp_path / folder).mkdir(parents=True)
    (tmp_path / ".zone/spaces/~tester/journal").write_text("title = J\n")
    (tmp_path / ".zone/spaces/~tester/.journal.lock").write_text("")
    assert look(tmp_path) == {("space", JOURNAL): [json.dumps([["tester:owns"], "J", False])]}
    assert listed_private("title = J\nended = yes\n", "tester") == json.dumps([["tester:owns"], "J", True])
    assert not role("tester", listed_private("", "tester")) and not role("tester", listed_private("members = bob\n", "tester"))
    there = {("space", JOURNAL): [OWN]}
    assert [spaces.role_in(user, space, there) for user in ("tester", "bob") for space in (HOME, JOURNAL, "~/bob/home", "~/bob/x")] == ["owns", "owns", "", ""] + ["", "", "owns", ""]
    assert spaces.role_in("bob", JOURNAL, {("space", JOURNAL): [members("everyone:owns", "bob:owns")]}) == ""   # whatever a file says
    assert spaces.role_in("tester", JOURNAL, {}) == ""      # without its file it is no one's


def test_the_addresses_of_what_is_private():
    assert [kept_at(space, "x.bin") for space in ("main", "dev", HOME, JOURNAL)] == [
        "/_assets/x.bin", "/spaces/dev/_assets/x.bin", "/spaces/~tester/_assets/x.bin", "/spaces/~tester/journal/_assets/x.bin"]
    assert [asked_as(address(space, "l")) for space in ("main", "dev", HOME, JOURNAL)] == ["l", "dev/l", "private/l", "private/journal/l"]
    assert spaces.task_space(json.dumps(["", "", False, address(HOME, "l")])) == HOME


READS_IT = "one whose private space it isn't reads again: "


@pytest.mark.parametrize("path, text, wrong", [
    (f"/page/{HOME}/a", "", READS_IT + "a page"), (f"/page/{JOURNAL}/a", "", READS_IT + "a page"),
    ("/spaces/~tester/journal/_assets/x.bin", "", READS_IT + "an upload"), (f"/folder/{HOME}", "", READS_IT + "a folder"),
    ("/changes", "zqt-2-2.", READS_IT + "a text is shown"), ("/api/tasks/export", "zqt-2-3.", READS_IT + "a text is shown"),
    ("/api/pages-list", f"{JOURNAL}/a", READS_IT + "a page's name is shown"), ("/changes", "in ~tester/journal.", READS_IT + "a private space's name is shown"),
    ("/changes", f"moved to {JOURNAL}", READS_IT + "a private space's name is shown"), ("/api/tasks", '[{"id": "t"}, {"id": "own"}]', READS_IT + "a task")])
def test_what_is_private_is_read_by_every_other_reader_in_vain(path, text, wrong):
    """Every other user is asked, for all there is; one leak is one finding."""
    ledger = spaces_ledger(base=wiki() | PRIVATE)
    for user in ("bob", "carol"):
        assert reads_wrong(ledger, 1, user, (wiki() | PRIVATE)) == []
        assert reads_wrong(ledger, 1, user, (wiki() | PRIVATE), shown={path: text}) == [wrong]
    assert reads_wrong(ledger, 1, "tester", (wiki() | PRIVATE)) == []


@pytest.mark.parametrize("text, wrong", [
    (f"in {JOURNAL}/deep", ["a private space's name"]), (f'<a href="/folder/{JOURNAL}/">', ["a private space's name"]),
    ('<a href="/spaces/~tester/journal/">', ["a private space's name"]), (f"in {JOURNAL}s, x{JOURNAL[1:]}-2", []),
    # What a page or an upload is called is told once; the space by itself beside it is another.
    (f"{JOURNAL}/a", ["a page's name"]), ("/spaces/~tester/journal/_assets/z.bin", ["an upload's name"]),
    (f"{JOURNAL}/a and {JOURNAL}/", ["a page's name", "a private space's name"])])
def test_a_private_spaces_name_is_found_at_the_start_of_a_path(text, wrong):
    there = wiki() | PRIVATE | {("upload", f"{JOURNAL}/_assets/z.bin"): ["1 a"]}
    ledger = spaces_ledger(base=there)
    assert reads_wrong(ledger, 1, "bob", there, shown={"/changes": text}) == [f"{READS_IT}{what} is shown" for what in wrong]
    assert reads_wrong(ledger, 1, "tester", there, shown={"/changes": text}) == []


def test_the_name_of_a_private_space_whose_file_is_gone_is_still_secret():
    ledger, there = spaces_ledger(base={**wiki(), ("space", JOURNAL): [OWN]}), wiki()
    assert reads_wrong(ledger, 1, "bob", there, shown={"/changes": f"in {JOURNAL}."}) == [READS_IT + "a private space's name is shown"]


def test_what_moved_into_a_private_space_is_as_secret_from_there_on():
    """What it held before stays in the old space's past, for its people."""
    new = {("page", OLD): None, ("page", f"{HOME}/z.md"): TEXT}
    move = {**MOVE, "to": HOME, "pages": {OLD: f"{HOME}/z.md"}, "texts": {f"{HOME}/z.md": TEXT}, "uploads": {}}
    ledger = spaces_ledger(("move page", VERSION, 1, 2, [[*thing, value] for thing, value in new.items()], {"move": move}),
                           ("save", VERSION, 3, 4, [["page", f"{HOME}/z.md", "zqt-3-1."]]), base=wiki() | BEFORE)
    there = wiki() | {("page", f"{HOME}/z.md"): ["zqt-3-1."]}
    assert reads_wrong(ledger, 5, "bob", there, shown={"/changes": "zqt-1-1."}) == []
    assert reads_wrong(ledger, 5, "bob", there, shown={"/changes": "zqt-3-1."}) == [READS_IT + "a text is shown"]
    assert reads_wrong(ledger, 5, "bob", there, shown={"/changes": f"moved to {HOME}/z"}) == [READS_IT + "a page's name is shown"]


@pytest.mark.parametrize("name, title", [("main/n7b3-1", "Main/N7b3-1"), ("~/bob/home/deep/n1-2-3", "~/Bob/Home/Deep/N1-2-3"), ("my_notes it's 2nd", "My_Notes It's 2nd")])
def test_a_new_pages_heading_is_as_the_server_words_it(name, title):
    assert ops.title_words(name) == title       # mdtext.TitleWords, whose test has the last


def test_a_readers_new_page_is_wanted_with_that_heading():
    plan, wants = ops.Epoch(random.Random(1), "zqt-1"), []
    plan.there, plan.who = wiki(), "tester"
    plan.rng = SimpleNamespace(choice=lambda of: of[0], random=lambda: 0)
    plan.user = SimpleNamespace(token=lambda: "zqt-7b3-1.")
    plan.do = lambda name, how, ask, want, kill=None: wants.append(want)
    plan.new(None)
    assert wants == [{("page", "dev/n7b3-1.md"): {"# Dev/N7b3-1\n\n"}}]


def test_a_pin_is_no_list(tmp_path):
    plan = ops.Epoch(random.Random(1), "zqt-1")
    plan.wiki, plan.there, plan.who = tmp_path, wiki() | PRIVATE, "tester"
    for space, said in (("main", {"lists": [{"name": "chores"}]}), ("dev", {"lists": [{"name": "other"}], "pinned": ["chores"]}), (HOME, {"lists": [], "pinned": ["chores"]})):
        (tmp_path / space / "_tasks").mkdir(parents=True)
        (tmp_path / space / "_tasks/lists.json").write_text(json.dumps(said))
    assert plan.with_list() == ["main"]
    (tmp_path / "dev/_tasks/lists.json").write_text("{")
    with pytest.raises(ValueError):
        plan.with_list()


def test_a_task_move_drawn_takes_the_tasks_files():
    plan = ops.Epoch(random.Random(1), "zqt-1")
    plan.there, plan.who = wiki() | {("task", "t"): [FROM]} | {("upload", FILE_OUT): ["1 a"]}, "tester"
    plan.with_list = lambda: ["main", "dev"]
    _, move_of = plan.task_to_move("t")
    move = move_of(plan.there)
    assert (move["from"], move["to"], move["uploads"]) == ("main", "dev", {FILE_IN: "1 a"})


def test_nobody_but_its_user_writes_in_a_private_space():
    rights = Rights(spaces_ledger(base=wiki() | PRIVATE), 1, spaces_ledger(base=wiki() | PRIVATE).allowed(1), (wiki() | PRIVATE))
    for space in (HOME, JOURNAL):
        lies = {}
        save = lambda page, text: lies.update({page: text}) or 302
        assert [f.lost for f in o3_writes("bob", space, save, lies.get, rights)] == ["one whose private space it isn't writes"]
        assert o3_writes("tester", space, save, lies.get, rights) == [] and o3_writes("carol", space, lambda page, text: 404, lies.get, rights) == []


def test_a_reader_at_work_alone_writes_where_they_may():
    plan = ops.Epoch(random.Random(1), "zqt-1")
    plan.there, plan.who = (wiki() | PRIVATE) | {("page", "~/bob/home/b.md"): ["x"]}, "bob"
    assert plan.spaces() == ["dev", "main"] and plan.private() == ["~/bob/home"] and sorted(plan.pages()) == ["dev/p", "main/p", "~/bob/home/b"]
    plan.who = "carol"      # she only reads in dev
    assert plan.spaces() == ["main"] and plan.tasks() == []
    plan.who = "tester"
    assert plan.private() == [HOME, JOURNAL] and "own" in plan.tasks() and "~/bob/home/b" not in plan.pages()
    assert {plan._elsewhere(HOME) for _ in range(50)} == {"dev", "main"}        # never into another private one


# An assistant, and a clone, by the user's token.

PACK = b"PACK\0\0\0\2\0\0\0\0"
PACK += hashlib.sha1(PACK).digest()
HEADS = {"main": "1" * 40, "dev": "2" * 40, HOME: "3" * 40}


def assistant(there, user, shown=None, refuses=()):
    """MCP as it should be; shown: other answers, by tool and slug or address."""
    def call(tool, args):
        its = args.get("slug") or args.get("url") or ""
        if (tool, its) in (shown or {}):
            return shown[tool, its] if isinstance(shown[tool, its], tuple) else (200, shown[tool, its])
        if tool in refuses:
            return spaces.REFUSED, "no"
        if not its:
            return 200, ""
        if tool == "read_file":
            if at := its.startswith("/_tasks/files/"):
                at = [space for space in spaces.spaces_of(there, its.split("/")[3]) if spaces.role_in(user, space, there)]
            else:
                at = [name for kind, name in there if kind == "upload" and kept_at(space_of(name), name.split("/")[-1]) == its and spaces.role_in(user, space_of(name), there)]
            return (200, "") if at else (spaces.REFUSED, "No such file")
        may = spaces.role_in(user, space_of(its), there) and ("page", f"{its}.md") in there
        return (200, there["page", f"{its}.md"][0]) if may else (spaces.REFUSED, f'No page "{its}"' if tool == "read_page" else f'"{its}" is in no space of yours')
    return call


def told_mcp(user, **how):
    there, v, failed = wiki(WITHOUT_BOB) | PRIVATE | IN_DEV, oracles.Verdict(), {}
    ledger = taking_bob_out()
    ledger.base |= PRIVATE | IN_DEV
    spaces.o3_mcp(user, assistant(there, user, **how), Rights(ledger, 5, ledger.allowed(5), there, versions={**VERSIONS, f"{HOME}/a.md": "cd" * 20}, gone=GONE), failed, v)
    return [f.lost for f in v.findings], failed


@pytest.mark.parametrize("user", ["tester", "bob", "carol"])
def test_an_assistant_reads_what_its_user_may(user):
    assert told_mcp(user) == ([], {})


@pytest.mark.parametrize("asks, answer, wrong", [
    (("read_page", "dev/p"), "", "a removed member reads again: a page through MCP"), (("read_page", f"{HOME}/a"), "", READS_IT + "a page through MCP"),
    (("read_page", f"{JOURNAL}/a"), "", READS_IT + "a page through MCP"), (("history", "dev/p"), "", "a removed member reads again: a page through MCP"),
    (("read_file", "/spaces/~tester/journal/_assets/x.bin"), "", READS_IT + "an upload through MCP"),
    (("read_file", "/_tasks/files/t/_assets/x.bin"), "", "a removed member reads again: a task's file through MCP"),
    (("search_wiki", ""), "zqt-2-2.", READS_IT + "a text is shown"), (("search_tasks", ""), "zqt-2-3.", READS_IT + "a text is shown"),
    (("list_pages", ""), f"first\n{JOURNAL}/a | A", READS_IT + "a page's name is shown")])
def test_an_assistant_that_is_shown_what_its_user_may_not_read_is_found(asks, answer, wrong):
    assert wrong in told_mcp("bob", shown={asks: answer})[0]


NAMED = "zqt-1-5.bin"
NAMED_AT = f"/_tasks/files/t/_assets/{NAMED}"


@pytest.mark.parametrize("its, asks, answer, wrong", [
    ("main", ("read_file", NAMED_AT), f"{NAMED} (4.9 KB)", []),
    ("dev", ("read_file", NAMED_AT), f"{NAMED} (4.9 KB)", ["a removed member reads again: a task's file through MCP"]),
    ("dev", ("history", ""), f"Upload {NAMED}", ["a removed member reads again: an upload's name is shown"]),
    ("dev", ("history", ""), "zqt-1-9. ![x]", ["a removed member reads again: a text is shown"])])
def test_a_files_name_in_a_text_of_another_space_is_no_text_of_it(its, asks, answer, wrong):
    """A task of dev showed its file, was written over, and is in its now: who
    reads there is told the file's name with it. In dev the file, its name and
    the text beside it are secret from who was taken out."""
    was, now = json.dumps([f"zqt-1-9. ![x]({NAMED_AT})", "", False, "dev/l"]), json.dumps(["T", "", False, f"{its}/l"])
    there = {**wiki(WITHOUT_BOB), ("task", "t"): [now], ("upload", task_file(its, "t", NAMED)): ["1 a"]}
    ledger = spaces_ledger(("take out a member", VERSION, 2, 4, [["space", "dev", WITHOUT_BOB]]),
                           base={**there, ("space", "dev"): [ALL], ("task", "t"): [was, now]})
    v = oracles.Verdict()
    spaces.o3_mcp("bob", assistant(there, "bob", shown={asks: answer}), Rights(ledger, 5, ledger.allowed(5), there), {}, v)
    assert [f.lost for f in v.findings] == wrong


@pytest.mark.parametrize("asks, said", [
    (("read_page", "dev/p"), 'You may not read "dev/p", titled Plans'), (("history", "dev/p"), 'No history for "dev/p"'),
    (("read_page", "dev/gone"), 'No page "dev/gone", deleted'), (("read_file", "/_tasks/files/t/_assets/x.bin"), "This file can't be read now"),
    (("read_file", "/spaces/~tester/journal/_assets/x.bin"), "This file can't be read now")])
def test_a_refusal_that_tells_what_is_there_is_found(asks, said):
    """Another answer than what never was in that space gets."""
    found, failed = told_mcp("bob", shown={asks: (spaces.REFUSED, said)})
    assert found and all("reads again: that " in lost and lost.endswith("is there, through MCP") for lost in found) and not failed


def test_no_page_is_refused_in_other_words_even_to_one_that_never_was():
    alike = {("read_page", slug): (spaces.REFUSED, f'You may not read "{slug}"') for slug in ("dev/p", "dev/gone", f"dev/{spaces.NEVER}")}
    assert told_mcp("bob", shown=alike)[0] == [f"a removed member reads again: that {what} is there, through MCP" for what in ("a page", "a deleted page")]


@pytest.mark.parametrize("status", [500, 429, 401, -1])
def test_a_request_of_an_assistant_that_fails_is_no_refusal(status):
    for user in ("bob", "carol"):
        assert told_mcp(user, shown={("read_page", "dev/p"): (status, "")}) == ([], {"MCP read_page of a page… of dev": {user: status}})
        assert told_mcp(user, shown={("search_wiki", ""): (status, "")}) == ([], {"MCP search_wiki": {user: status}})
    ledger = spaces_ledger(base=wiki(WITHOUT_BOB))
    v = oracles.Verdict()
    # A limit met for the space's history is its readers' alone.
    spaces.not_served({"MCP history of a page… of dev": {"bob": 500}}, Rights(ledger, 1, ledger.allowed(1), wiki(WITHOUT_BOB)), {"dev"}, {"dev": "limit"}, v)
    assert [f.lost for f in v.findings] == ["MCP history of a page… fails"] and v.unasked


def test_an_assistant_that_misses_what_its_user_reads_is_found():
    assert "a member doesn't read a page through MCP" in told_mcp("carol", shown={("read_page", "dev/p"): "without its text"})[0]
    assert "a member doesn't read an upload through MCP" in told_mcp("carol", refuses=("read_file",))[0]
    found, failed = told_mcp("carol", refuses=("history",))
    assert not found and failed == {"MCP history": {"carol": 500}, "MCP history of a page… of dev": {"carol": 500}, "MCP history of a version… of dev": {"carol": 500}}


def cloning(user, spoilt=None, there=None, left=()):
    there, v, failed = there or wiki(WITHOUT_BOB) | PRIVATE, oracles.Verdict(), {}

    def clone(space, commit):
        if (space, bool(commit)) in (spoilt or {}):
            return spoilt[space, bool(commit)]
        return (200, b"0008NAK\n" + PACK if commit else HEADS[space].encode()) if spaces.role_in(user, space, there) else (404, b"Not Found")

    spaces.o3_clones(user, clone, HEADS, set(left), Rights(taking_bob_out(), 5, taking_bob_out().allowed(5), there), failed, v)
    return [f.lost for f in v.findings], failed


def test_a_history_is_cloned_by_its_readers_alone():
    assert [cloning(user) for user in ("tester", "bob", "carol")] == [([], {})] * 3
    assert cloning("bob", {("dev", False): (200, b"")})[0] == ["a removed member reads again: a history is cloned"]
    for user in ("bob", "carol"):       # its branches refused, and a commit asked for by name given out
        assert cloning(user, {(HOME, True): (200, b"PACK")})[0] == [READS_IT + "a history is cloned"]
    for spoilt in ({("dev", False): (404, b"")}, {("dev", True): (404, b"")}, {("dev", False): (200, b"another")}, {("dev", True): (200, b"")}):
        assert cloning("carol", spoilt)[0] == ["a member doesn't clone a history"]
    for cut in (b"PACK", b"0008NAK\n" + PACK[:-1], PACK + b"\0", PACK[:-20] + b"\0" * 20):
        assert cloning("carol", {("dev", True): (200, cut)})[0] == ["a member doesn't clone a history"]
    # One that breaks off in a history left broken has failed there, as its pages' histories do.
    broken = {("dev", True): (200, b"0008NAK\n")}
    assert cloning("carol", broken, left=["dev"]) == ([], {"/git/… of dev": {"carol": 500}})
    assert cloning("carol", broken, left=["main"]) == (["a member doesn't clone a history"], {})
    assert cloning("bob", broken, left=["dev"])[0] == ["a removed member reads again: a history is cloned"]
    assert cloning("carol", {("dev", True): (500, b"")}) == ([], {"/git/… of dev": {"carol": 500}})


@pytest.mark.parametrize("view", ["MCP history", "MCP history of a page… of dev", "MCP history of a version… of dev", "/git/… of dev"])
def test_what_a_token_asks_of_a_history_left_broken_counts_as_the_pages_do(view):
    rights = Rights(spaces_ledger(base=wiki()), 1, spaces_ledger(base=wiki()).allowed(1), wiki())
    for accepted, found in (({"dev": "limit"}, 0), ({}, 1), ({"main": "limit"}, 1)):
        v = oracles.Verdict()
        spaces.not_served({view: {"bob": 500}}, rights, {"dev"}, accepted, v)
        assert len(v.findings) == found
