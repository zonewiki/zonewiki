"""The crash hunt's several writers in one moment (tests/crash/together.py):
which orders explain what lies there, what a cut in the middle may leave
(ledger.py), and that a page lost among them is found (spaces.py). On acts and
answers made by hand; no server, no strace."""

import itertools
import json
import random
import threading
from types import SimpleNamespace

import pytest

from tests import test_crash_spaces as made
from tests.crash import ops, oracles, together
from tests.crash.ledger import COMMIT, DRAFT, PERSONS, PLACE, REMOVED, SAFE, VERSION, WRITTEN, gives, moved
from tests.crash.spaces import Rights, o4
from tests.crash.together import Act, after, changed, orders, write

P, Q, NEW = ("page", "main/p.md"), ("page", "main/q.md"), ("page", "dev/p.md")
SPACES = {("space", "main"): [made.MAIN], ("space", "dev"): [made.ALL]}
BASE = {P: ["old"], Q: ["q"], **SPACES}
TOGETHER = (1, None)


def text(user, value, name="main/p.md", how=VERSION):
    return Act("save", how, user, None, together._set(name, value, user), {("page", name)})


def move(user="tester"):
    def step(state):
        if P not in state or NEW in state:
            return None
        its = moved(state, {P[1]: NEW[1]}, "dev")
        return gives(its), {"move": its}
    return Act("move page", VERSION, user, None, step, {P, NEW})


def append(user="tester"):
    return Act("append", VERSION, user, None, lambda state: ({P: state[P][0] + "+"}, {}) if P in state else None, {P})


def ends(acts, spans=None, refused=()):
    """What each order leaves of p."""
    return {(o.of, after(BASE, o.did).get(P, [None])[0]) for o in orders(acts, BASE, spans or [TOGETHER] * len(acts), set(refused))}


def test_every_order_is_tried_and_those_the_times_rule_out_are_not():
    acts = [text("tester", "a"), text("bob", "b")]
    assert ends(acts) == {((), "old"), ((0,), "a"), ((1,), "b"), ((0, 1), "b"), ((1, 0), "a")}
    assert ends(acts, [(1, 3), (3, 5)]) == {((), "old"), ((0,), "a"), ((1,), "b"), ((0, 1), "b")}       # the first ended as the second began
    assert ends(acts, refused=[1]) == {((), "old"), ((0,), "a")}


def test_an_act_does_its_part_upon_what_the_others_left():
    assert {left for of, left in ends([append(), text("bob", "b")]) if len(of) == 2} == {"b", "b+"}
    assert {left for of, left in ends([append(), text("bob", None)]) if len(of) == 2} == {None}      # nothing to append to: no such order
    both = [after(BASE, o.did) for o in orders([move(), text("bob", "b")], BASE, [TOGETHER] * 2, set()) if len(o.of) == 2]
    assert [(s.get(P), s.get(NEW)) for s in both] == [(["b"], ["old"]), (["b"], ["old"]), (None, ["b"]), (["b"], ["b"])]      # the second of each: the move stopped


def test_a_write_beside_a_move_that_stopped_takes_the_copy_where_it_was_asked():
    t, later = ("task", "t"), made.FROM.replace("T", "later")
    base = {t: [made.FROM], ("space", "main"): [made.MAIN], ("space", "dev"): [made.ALL]}
    mover = Act("move task", VERSION, "tester", None, lambda state: (gives(made.TASK_MOVE), {"move": made.TASK_MOVE}), {t})
    for becomes, left in ((lambda was: was.replace("T", "later"), [made.TO, later]), (lambda was: None, [made.TO])):
        write_ = Act("change task", VERSION, "tester", None, lambda state, becomes=becomes: together._to_copy(state, t, "tester", "main", becomes), {t})
        its = [after(base, o.did)[t] for o in orders([mover, write_], base, [(1, 2), (3, 4)], set()) if o.of == (0, 1) and o.half]
        assert its == [left]


def test_who_was_taken_out_writes_no_more():
    out = Act("take out a member", VERSION, "tester", None, lambda state: ({("space", "dev"): made.WITHOUT_BOB}, {}), {("space", "dev")})
    assert [o.of for o in orders([out, text("bob", "x", "dev/n.md")], BASE, [TOGETHER] * 2, set())] == [(), (0,), (1,), (1, 0)]


# The marks.

class Said:
    def __init__(self, status=200, path="", said="said"):
        self.status_code, self.request, self.said = status, SimpleNamespace(path=path), said

    def get_data(self, as_text):
        return self.said


def asked_by(act):
    """The path of a save of its page."""
    return next((f"/api/save/{name.removesuffix('.md')}" for kind, name in sorted(act.about) if kind == "page"), "")


def marks_of(acts, there, statuses=(), settled=(), killed=False, spans=None, before=BASE, logged="", said="said"):
    boxes = []
    for n in range(len(acts)):
        status = statuses[n] if n < len(statuses) else 200
        begun, ended = spans[n] if spans else (3, 9)
        boxes.append({"begun": begun, **({"lost": ConnectionResetError("x")} if status is None else {"got": Said(status, asked_by(acts[n]), said), "ended": ended})})
    return write(acts, boxes, before, there, set(settled), killed, lambda r: r.status_code >= 400, logged)


def wrongs(*args, **more):
    return "; ".join(m["wrong"] for m in marks_of(*args, **more) if "wrong" in m)


def test_the_marks_are_in_an_order_that_explains_what_lies_there():
    acts = [text("tester", "a"), text("bob", "b")]
    for last, user in (("a", "tester"), ("b", "bob")):
        marks = marks_of(acts, {**BASE, P: [last]})
        assert marks[-1]["user"] == user and marks[-1]["did"] == [[*P, last]] and not any("wrong" in m for m in marks)
        assert [m["group"] for m in marks] == [{"at": 0, "size": 2}, {"at": 1, "size": 2}]
        both = [o for o in marks[0]["outcomes"] if len(o["of"]) == 2]
        assert {tuple(o["of"]): o["did"][0][2] for o in both} == {(0, 1): last, (1, 0): {"a": "b", "b": "a"}[last]}


@pytest.mark.parametrize("left", ["old", "", "ab", None])
def test_what_no_order_leaves_is_wrong(left):
    there = {**BASE, P: [left]} if left is not None else {thing: v for thing, v in BASE.items() if thing != P}
    assert "no order of save by tester (answered), save by bob (answered)" in wrongs([text("tester", "a"), text("bob", "b")], there)


def test_a_page_none_of_them_had_a_part_in_is_wrong_to_change():
    assert "main/q.md held" in wrongs([text("tester", "a"), text("bob", "b")], {**BASE, P: ["a"], Q: ["?"]})


def test_a_refusal_needs_another_with_a_part_in_it():
    acts = [text("tester", "a"), text("bob", "b")]
    assert not wrongs(acts, {**BASE, P: ["a"]}, (200, 409))
    assert "save by bob was refused (409), though nobody else" in wrongs([acts[0], text("bob", "b", "main/q.md")], {**BASE, P: ["a"]}, (200, 409))
    assert "no order" in wrongs(acts, {**BASE, P: ["b"]}, (200, 409))        # refused, and written all the same
    assert "was answered 500" in wrongs(acts, {**BASE, P: ["a"]}, (200, 500))


def test_a_refused_ones_mark_says_what_it_meant_to_write():
    """limits.refused_under_edit and refused_running ask whose text a cut left. One who may not write there meant nothing that may lie there."""
    for page, meant in ((P[1], [[*P, "b"]]), ("~/bob/home/a.md", [])):
        marks = marks_of([text("tester", "a"), text("tester", "b", page)], {**BASE, P: ["a"]}, (200, 409))
        assert [mark["did"] for mark in marks] == [[[*P, "a"]], []] and "meant" not in marks[0] and marks[1]["meant"] == meant


def in_space(user, value, name, **more):
    """A save as _page draws it: it rests on its space too."""
    return Act("save", VERSION, user, None, together._set(name, value, user), {("page", name), ("space", "main")}, **more)


def test_another_who_writes_in_the_same_space_is_no_reason_for_a_refusal():
    save, there = in_space("bob", "b", Q[1]), {**BASE, P: ["a"]}
    assert "save by bob was refused (403), though nobody else changed" in wrongs([in_space("tester", "a", P[1]), save], there, (200, 403))
    # Who takes a right in that space is one, and a move into it.
    for name, about in (("take out a member", {("space", "main")}), ("move page", {NEW, ("space", "main")})):
        other = Act(name, VERSION, "tester", None, lambda state: ({}, {}), about, changes=about)
        assert not wrongs([other, save], BASE, (200, 403))
    whole = Act("commit all", COMMIT, "tester", None, lambda state: ({}, {}), {Q}, changes=set())
    assert "was refused" in wrongs([whole, save], BASE, (200, 409)) and not wrongs([save, whole], {**BASE, Q: ["b"]}, (200, 409))


def test_a_persons_commit_takes_the_git_of_its_space_and_nobodys_right():
    hand = Act("commit by hand", PERSONS, "hand", None, lambda state: ({}, {}), {P}, {"file": P[1]})
    for status, wrong in ((409, False), (403, True)):
        assert bool(wrongs([hand, in_space("bob", "b", Q[1])], BASE, (200, status))) == wrong


# A save beside a person's git commit.

NOT_COMMITTED = ("Zonewiki: POST /api/save/main/p: main: the change is written but not committed: no version made: git add for \"Update main/p\" failed: "
                 "fatal: Unable to create '/w/main/.git/index.lock': File exists.\n")


def by_hand(file="main/q.md"):
    return Act("commit by hand", PERSONS, "hand", None, lambda state: ({}, {}), {("page", file)}, {"file": file})


def test_a_save_beside_a_persons_commit_may_be_written_and_not_committed():
    acts, there = [text("bob", "b"), by_hand()], {**BASE, P: ["b"]}

    def wrong(acts=acts, there=there, statuses=(500,), logged=NOT_COMMITTED, **more):
        return wrongs(acts, there, statuses, logged=logged, **more)

    marks = {m["name"]: m for m in marks_of(acts, there, (500,), logged=NOT_COMMITTED)}
    assert not wrong() and marks["save"]["how"] == WRITTEN and "refused" not in marks["save"] and marks["save"]["did"] == [[*P, "b"]]
    assert not wrong(statuses=(500, 409))                                       # the person's git was at work, and failed
    assert "no order of save by bob (answered)" in wrong(there=BASE)            # the page must hold the text
    # Without the log's line, of this request and this space, or without a person's git beside it.
    for logged in ("", NOT_COMMITTED.replace("/main/p:", "/main/p2:"), NOT_COMMITTED.replace(" main: ", " dev: "),
                   NOT_COMMITTED.replace("the change is written but not committed", "nothing was written")):
        assert "save by bob was answered 500" in wrong(logged=logged)
    assert "was answered 500" in wrong([acts[0], text("tester", "x", Q[1])], {**there, Q: ["x"]})
    assert "was answered 500" in wrong([acts[0], by_hand("dev/p.md")])
    for spans, found in (([(1, 3), (3, 5)], True), ([(3, 5), (1, 3)], True), ([(1, 4), (3, 5)], False)):
        assert ("was answered 500" in wrong(spans=spans)) == found
    assert "was answered 502" in wrong(statuses=(502,))
    # A line speaks of one request.
    two = [text("bob", "b"), text("carol", "b"), by_hand()]
    assert wrong(two, statuses=(500, 500)).count("was answered 500") == 1 and not wrong(two, statuses=(500, 500), logged=NOT_COMMITTED * 2)
    acts = [move(), by_hand()]
    assert "move page by tester was answered 500" in wrong(acts, {**BASE, NEW: ["old"]}, logged=NOT_COMMITTED.replace("/api/save/main/p:", "/api/save/dev/p:"))


# A save under whose git commit a person edits the page's file.

MADE_WITHOUT = ("Zonewiki: POST /api/save/main/p: main: the change didn't stay whole, as its files were changed meanwhile or may not be safely on the disk: "
                "check it and make it again: commit \"Update main/p\": its files don't lie as it put them, or that can't be told: p.md; "
                "the commit \"4208\" was made, but it doesn't hold them all, or that can't be told\n")


def test_a_save_whose_page_a_person_edits_as_git_commits_it_may_be_refused():
    acts, there = [text("bob", "b"), text("hand", "h", how=SAFE)], {**BASE, P: ["h"]}

    def wrong(acts=acts, there=there, statuses=(500,), logged=MADE_WITHOUT, said=together.NOT_WHOLE + "\n", **more):
        return wrongs(acts, there, statuses, logged=logged, said=said, **more)

    marks = {m["user"]: m for m in marks_of(acts, there, (500,), logged=MADE_WITHOUT, said=together.NOT_WHOLE)}
    assert not wrong() and marks["bob"]["refused"] and marks["bob"]["how"] == VERSION and marks["bob"]["did"] == [] and marks["hand"]["did"] == [[*P, "h"]]
    assert not wrong([acts[0], text("hand", "h", how=PLACE)])
    assert not wrong([acts[0], text("hand", None, how=REMOVED)], {thing: v for thing, v in BASE.items() if thing != P})
    assert "no order of save by bob (refused)" in wrong(there={**BASE, P: ["b"]})       # the person's text must be there
    found = "save by bob was answered 500"
    # No hand beside it, the hand at another page, or before or after it.
    assert found in wrong([acts[0], text("tester", "h")])
    assert found in wrong([acts[0], text("hand", "h", Q[1], SAFE)], {**BASE, Q: ["h"]})
    for spans, is_found in (([(1, 3), (3, 5)], True), ([(3, 5), (1, 3)], True), ([(1, 4), (3, 5)], False)):
        assert (found in wrong(spans=spans)) == is_found
    # Another 500, or another answer.
    assert found in wrong(said="Internal Server Error") and "was answered 502" in wrong(statuses=(502,))
    # No line in the log: none, of another request or space, or of no commit made.
    for logged in ("", MADE_WITHOUT.replace("/main/p:", "/main/p2:"), MADE_WITHOUT.replace(" main: ", " dev: "),
                   MADE_WITHOUT.replace("was made, but it doesn't hold them all", "failed"),
                   MADE_WITHOUT.replace("the change didn't stay whole", "nothing was written")):
        assert found in wrong(logged=logged)
    # A line speaks of one request.
    two = [acts[0], text("carol", "c"), acts[1]]
    assert wrong(two, statuses=(500, 500)).count("was answered 500") == 1 and not wrong(two, statuses=(500, 500), logged=MADE_WITHOUT * 2)
    # One about more than its page may have left some of it, as a move or a Commit all.
    more = text("bob", "b")
    more.about = more.changes = {P, Q}
    assert found in wrong([more, acts[1]])
    assert found in wrong([text("bob", "b", how=COMMIT), acts[1]])


def test_what_was_only_written_must_hold():
    ledger = ledger_with([text("bob", "b", how=WRITTEN), by_hand()], {**BASE, P: ["b"]}, [(2, 5), (3, 7)])
    assert held_at(ledger, 9) == {"b"} and held_at(ledger, 4) == {"old", "b"}
    assert ledger.only_written(P, "b", 9) and not ledger.only_written(P, "old", 9)


@pytest.mark.parametrize("user, what", [("tester", "move page"), ("tester", "members"), ("tester", "commit all"), ("bob", "save")])
def test_what_the_drawn_acts_change(user, what):
    """Only a member change and a move into it change a space."""
    said = json.dumps([["tester:owns"], "", False])
    e = SimpleNamespace(pages=lambda user="": ["dev/a"], there={("page", "dev/a.md"): ["t"], ("space", "dev"): [made.ALL], ("space", "main"): [made.MAIN]},
                        rng=SimpleNamespace(choice=lambda of: what if what in of else of[0], random=lambda: 0.5), open=["dev/a.md"],
                        user_of=lambda name: ops.User(None, random.Random(1), "zqt-1"), ask_yes=lambda *its: "yes",
                        page_to_move=lambda page: ("move page", "/x", {}, {"dev/a.md": "main/a.md"}, "main"),
                        member_change=lambda space: ("take out a member", "/x", {}, json.loads(said)))
    act = together._page(e, user, "dev/a", None)
    assert act.changes == {"move page": {("page", "dev/a.md"), ("page", "main/a.md"), ("space", "main")}, "members": {("space", "dev")},
                           "commit all": set(), "save": {("page", "dev/a.md")}}[what]


def test_an_answered_save_over_an_edit_in_place_must_hold():
    acts = [text("hand", "h", how=PLACE), text("tester", "a"), text("bob", "b", Q[1])]
    ask = lambda ledger, k, value: [f.lost for f in oracles.o1(ledger, k, {**BASE, P: [value]})]
    # The edit was over as the save began, which was answered at 5; bob's isn't yet at 6.
    ledger = ledger_with(acts, {**BASE, P: ["a"], Q: ["b"]}, [(2, 3), (4, 5), (4, 9)])
    assert ask(ledger, 6, "torn rubbish") == ["page cut"] and ask(ledger, 6, "a") == []
    # Begun at once with it, the edit may have been the last.
    ledger = ledger_with(acts, {**BASE, P: ["a"], Q: ["b"]}, [(2, 5), (2, 5), (4, 9)])
    assert ask(ledger, 6, "torn rubbish") == []


def test_a_yes_answered_by_the_question_again_is_a_refusal():
    for there, asked in (("/page/main/p?rename_name=x", True), ("/folder/main/d?move_to=dev", True), ("/page/dev/p", False)):
        assert ops.Epoch.refused(SimpleNamespace(status_code=302, headers={"Location": there})) == asked
    assert ops.Epoch.refused(ops.NotCommitted()) and not ops.Epoch.refused("a commit's id")


def test_a_killed_one_left_its_own_or_nothing():
    acts = [text("tester", "a"), text("bob", "b")]
    assert "got no answer" in wrongs(acts, {**BASE, P: ["a"]}, (200, None))
    assert not wrongs(acts, {**BASE, P: ["a"]}, (200, None), killed=True) and not wrongs(acts, {**BASE, P: ["b"]}, (200, None), killed=True)
    assert "no order" in wrongs(acts, {**BASE, P: ["old"]}, (200, None), killed=True)      # the one answered is gone


def test_a_commit_beside_others_is_said_of_what_it_surely_committed():
    persons = Act("commit by hand", PERSONS, "hand", None, lambda state: ({}, {}), {Q}, {"file": "main/q.md"})
    whole = Act("commit all", COMMIT, "tester", None, lambda state: ({}, {}), {Q})
    ask = lambda *acts: {m["name"]: m["committed"] for m in marks_of(acts, {**BASE, P: ["a"]}, settled=["main/q.md", "main/p.md"])}
    assert ask(text("bob", "a"), whole) == {"save": [], "commit all": ["main/q.md"]}      # p.md was written by another
    assert ask(text("bob", "a"), whole, persons)["commit all"] == [] and ask(text("bob", "a"), persons)["commit by hand"] == ["main/q.md"]


# What a cut may leave.

def ledger_with(acts, there, spans, before=(), base=BASE):
    """The ledger of a moment, its acts' spans in ops, after marks before."""
    said = marks_of(acts, there, spans=[(2 * a - 1, None if b is None else 2 * b - 1) for a, b in spans], before=base)
    ledger = made.spaces_ledger(*before, base=base)
    for mark in said:
        ledger.marks.append({**mark, "run": 1, "open": []})
    return type(ledger)(ledger.base, ledger.marks, ledger.log)


def held_at(ledger, k):
    return ledger.allowed(k)[P].values


def test_a_cut_may_leave_what_any_order_of_those_sent_makes():
    ledger = ledger_with([text("tester", "a"), text("bob", "b")], {**BASE, P: ["b"]}, [(2, 5), (3, 7)])
    assert held_at(ledger, 2) == {"old"} and held_at(ledger, 3) == {"old", "a"} and held_at(ledger, 4) == {"old", "a", "b"}
    assert held_at(ledger, 5) == {"a", "b"}             # one is answered: the old text is gone for good
    assert held_at(ledger, 7) == {"b"}                  # both are: what lay there says which came last


def test_beside_a_hand_edit_the_answered_save_holds():
    for how in (SAFE, PLACE):
        ledger = ledger_with([text("tester", "a"), text("hand", "h", how=how)], {**BASE, P: ["h"]}, [(2, 5), (3, 7)])
        ledger.base["space", "main"] = [made.MAIN]
        assert held_at(ledger, 6) == {"a", "h"} and held_at(ledger, 9) == {"a", "h"}       # nothing syncs a person's
        assert ledger.allowed(6)[P].unjudged == (how == PLACE)


    # Answered itself, and the save not yet: it may be lost all the same.
    ledger = ledger_with([text("tester", "a"), text("hand", "h", how=SAFE)], {**BASE, P: ["a"]}, [(3, 7), (2, 4)])
    assert held_at(ledger, 5) == {"old", "h", "a"}


def test_one_refused_by_the_cut_has_no_part_in_what_it_leaves():
    marks = marks_of([text("tester", "a"), text("bob", "b")], {**BASE, P: ["a"]}, (200, 409), spans=[(3, 13), (3, 7)])
    ledger = made.spaces_ledger(base=BASE)
    ledger = type(ledger)(BASE, [{**m, "run": 1, "open": []} for m in marks], ledger.log)
    assert sorted(did.get(P, "old") for _, did in ledger.outcomes_at(0, 5)) == ["a", "old"] and held_at(ledger, 5) == {"old", "a"}


def test_o1_finds_the_text_neither_of_two_wrote():
    ledger = ledger_with([text("tester", "a"), text("bob", "b")], {**BASE, P: ["b"]}, [(2, 5), (3, 7)])
    ask = lambda k, value: [f.lost for f in oracles.o1(ledger, k, {**BASE, P: [value]})]
    assert ask(6, "a") == ask(6, "b") == ask(7, "b") == [] and ask(6, "old") == ["page old"] and ask(6, "") == ["page empty"] and ask(7, "a") == ["page old"]


def test_a_page_moved_beside_a_save_is_judged_as_a_whole(tmp_path):
    """Each name alone may hold nothing: only together they show the loss."""
    ledger = ledger_with([move(), text("bob", "b")], {**{t: v for t, v in BASE.items() if t != P}, NEW: ["b"]}, [(2, 5), (3, 7)])

    def ask(k, **there):
        lies = {**{t: v for t, v in BASE.items() if t != P}, **{{"old": P, "new": NEW}[name]: [value] for name, value in there.items()}}
        v = oracles.Verdict()
        o4(ledger, k, tmp_path, lies, v)
        # The new copy's version isn't asked for beside another writer, which is said.
        assert (v.unasked == {"O4: whether a move's new copy is in a version, beside other writers": 1}) == (not v.findings)
        return [f.lost for f in v.findings], [f.lost for f in oracles.o1(ledger, k, lies)]

    for right in ({"old": "old"}, {"new": "old"}, {"old": "b"}, {"new": "b"}, {"old": "b", "new": "old"}):
        assert ask(4, **right) == ([], []), right
    assert ask(4) == (["page in neither space"], [])
    assert ask(4, old="old", new="old") == ask(4, old="b", new="b") == ([], [])       # stopped by the cut
    assert ask(5, old="b")[0] == ["no order of several writers"]        # the move is answered, and p's text went with it
    assert ask(5, new="old")[0] == []


def test_what_came_over_before_the_cut_may_stay(tmp_path):
    shown, up = "![x](/_assets/x.bin)", ("upload", "main/_assets/x.bin")
    base = {**BASE, P: [shown], up: ["1 a"]}
    over, over_text = ("upload", "dev/_assets/x.bin"), "![x](/spaces/dev/_assets/x.bin)"
    ledger = ledger_with([move(), text("bob", "b")], {**{t: v for t, v in base.items() if t != P}, NEW: [over_text], over: ["1 a"], P: ["b"]},
                         [(2, 5), (3, 7)], base=base)
    for there, found in (({**base, over: ["1 a"]}, []), ({**base, NEW: [over_text]}, [])):
        v = oracles.Verdict()
        o4(ledger, 4, tmp_path, there, v)
        assert [f.lost for f in v.findings] == found


def test_a_move_beside_a_stranger_is_judged_as_ever(tmp_path):
    ledger = ledger_with([move(), text("bob", "b", "main/q.md")], {**{t: v for t, v in BASE.items() if t != P}, NEW: ["old"], Q: ["b"]}, [(2, 5), (3, 7)])
    v = oracles.Verdict()
    o4(ledger, 4, tmp_path, {Q: ["q"]}, v)
    assert [f.lost for f in v.findings] == ["page in neither space"]


class InBoth(Said):
    def get_data(self, as_text):
        return "Moved only in part: the page is at both main/p and dev/p."


@pytest.mark.parametrize("beside, wrong", [(text("bob", "b"), ""), (text("bob", "b", "main/q.md"), "though nobody else changed")])
def test_a_move_answered_as_stopped_left_both_copies(beside, wrong):
    its = {**BASE, NEW: ["old"], **{thing: ["b"] for thing in beside.about if thing[0] == "page"}}
    boxes = [{"begun": 1, "ended": 9, "got": InBoth(409)}, {"begun": 2, "ended": 8, "got": Said()}]
    marks = write([move(), beside], boxes, BASE, its, set(), False, lambda r: r.status_code >= 400, "", ops.in_both)
    stopped = next(m for m in marks if "move" in m)
    assert stopped["half"] and [*P, None] not in stopped["did"] and wrong in stopped.get("wrong", "") and bool(wrong) == ("wrong" in stopped)
    gone = write([move(), beside], boxes, BASE, {t: v for t, v in its.items() if t != P}, set(), False, lambda r: r.status_code >= 400, "", ops.in_both)
    assert "no order of" in gone[0]["wrong"]


# What must be kept of a text written over.

def kept(before, acts, last, spans=((5, 7), (5, 8))):
    ledger = ledger_with(acts, {**BASE, P: [last]}, list(spans)[:len(acts)], before)
    return [k.value for k in ledger.kept(9, {**BASE, P: [last]})]


def test_a_text_two_wrote_over_is_kept_by_whichever_was_first():
    hand = ("edit by hand", SAFE, 1, 2, [[*P, "mine"]])
    assert kept([hand], [text("tester", "a"), text("bob", "b")], "b") == ["mine"]
    # A person's write among them may have been the first, and keeps nothing.
    assert kept([hand], [text("tester", "a"), text("hand", "h", how=SAFE), ], "a") == []


def test_a_text_a_person_commits_beside_the_write_over_it_may_be_theirs_to_keep():
    """Zonewiki found it committed: whether so is not to be known, and counted."""
    hand = ("edit by hand", SAFE, 1, 2, [[*P, "mine"]])
    for file, asked in ((P[1], False), (Q[1], True)):
        ledger, unsure = ledger_with([by_hand(file), text("bob", None)], {t: v for t, v in BASE.items() if t != P}, [(5, 7), (5, 8)], [hand]), []
        assert [k.value for k in ledger.kept(9, {Q: ["q"]}, unsure)] == ["mine"] * asked and [k.value for k in unsure] == ["mine"] * (not asked)


@pytest.mark.parametrize("writer, run, others, must", [("bob", 1, "tester", True), ("tester", 1, "tester", False), ("bob", 2, "tester", False)])
def test_a_draft_another_saves_over_is_kept(writer, run, others, must):
    draft = ("autosave", DRAFT, 1, 2, [[*P, "mine"]], {"user": writer, "run": run})
    save = ("save", VERSION, 3, 4, [[*P, "a"]], {"user": others})
    ledger = made.spaces_ledger(draft, save, base=BASE)
    assert [k.value for k in ledger.kept(5, {P: ["a"]})] == ["mine"] * must
    # Of two at once, the draft's own writer may have been the first.
    assert kept([draft], [text("tester", "a"), text("carol", "c")], "c") == ["mine"] * (writer == "bob" and run == 1)


def test_a_secret_text_one_order_puts_where_the_user_reads_is_known_by_its_history():
    base = made.wiki(made.WITHOUT_BOB)
    dev, main = ("page", "dev/p.md"), ("page", "main/w.md")

    def step(state):
        its = moved(state, {dev[1]: main[1]}, "main")
        return gives(its), {"move": its}

    acts = [Act("move page", VERSION, "tester", None, step, {dev, main}), text("carol", "zqt-1-3.", "dev/p.md")]
    acts[1].step = lambda state: ({dev: "zqt-1-3."}, {})
    ledger = ledger_with(acts, {**{t: v for t, v in base.items() if t != dev}, main: ["zqt-1-3."]}, [(2, 5), (3, 7)], base=base)
    past = lambda space: {"zqt-1-3."} if space == "main" else set()
    for its_past, sure in ((past, True), (lambda space: set(), False)):
        surely, at_most = Rights(ledger, 4, ledger.allowed(4), base, its_past).tokens()
        assert ("zqt-1-3." in surely["main"]) == sure and "zqt-1-3." in at_most["dev"]
    assert "main/w" in Rights(ledger, 4, ledger.allowed(4), base).names()["main"]


def test_a_text_whose_move_the_cut_undid_stays_secret_though_another_was_answered():
    base = made.wiki(made.WITHOUT_BOB)
    dev, main, other = ("page", "dev/p.md"), ("page", "main/w.md"), ("page", "main/p.md")

    def step(state):
        its = moved(state, {dev[1]: main[1]}, "main")
        return gives(its), {"move": its}

    acts = [Act("move page", VERSION, "tester", None, step, {dev, main}), text("carol", "zqt-1-3.")]
    there = {**{t: v for t, v in base.items() if t != dev}, main: base[dev], other: ["zqt-1-3."]}
    ledger = ledger_with(acts, there, [(2, 7), (3, 5)], base=base)
    assert "move" in ledger.marks[0]        # before the one answered
    surely, _ = Rights(ledger, 6, ledger.allowed(6), {**base, other: ["zqt-1-3."]}).tokens()
    assert "zqt-1-7." not in surely["main"] and "zqt-1-3." in surely["main"]
    assert "zqt-1-7." in Rights(ledger, 8, ledger.allowed(8), there).tokens()[0]["main"]


def test_a_text_only_another_order_brings_to_a_space_may_have_been_there():
    base = made.wiki()
    dev, main = ("page", "dev/p.md"), ("page", "main/w.md")

    def step(state):
        its = moved(state, {dev[1]: main[1]}, "main")
        return gives(its), {"move": its}

    acts = [Act("move page", VERSION, "tester", None, step, {dev, main}), Act("save", VERSION, "carol", None, lambda state: ({dev: "zqt-1-3."}, {}), {dev})]
    ledger = ledger_with(acts, {**base, main: base[dev], dev: ["zqt-1-3."]}, [(2, 5), (3, 7)], base=base)      # moved, then saved
    surely, at_most = Rights(ledger, 4, ledger.allowed(4), base).tokens()
    assert "zqt-1-3." in at_most["main"] and "zqt-1-3." not in surely["main"]


def test_what_a_mark_says_it_committed_is_what_counts():
    marks = [("edit by hand", SAFE, 1, 2, [], {"open": [Q[1]]}), ("save", VERSION, 3, 4, [], {"committed": []}), ("commit all", COMMIT, 3, 5, [], {"committed": [Q[1]]})]
    ledger = made.spaces_ledger(*marks, base=BASE)
    assert [ledger.committed(i) for i in range(3)] == [[], [], [Q[1]]]


def test_writers_begin_together_and_the_lost_answer_of_one_takes_no_other(monkeypatch):
    lies, there, ticks = dict(BASE), [], itertools.count(1)
    monkeypatch.setattr(together, "look", lambda wiki: dict(lies))
    e = SimpleNamespace(rng=random.Random(1), wiki=None, there=dict(BASE), open=[], run=1, gone={}, went={}, opened=lambda name: ([], ""),
                        refused=lambda r: False, in_both=ops.in_both, s=SimpleNamespace(marks=[], length=lambda: next(ticks)))

    def asked(act, box, killed):
        there.append(1)
        box["got"] = act()

    e.asked = asked
    acts = [text("tester", "a"), text("bob", "x", "main/q.md")]
    e.s.said = lambda since=0: ""
    acts[0].ask, acts[1].ask = (lambda: lies.update({P: ["a"]})), (lambda: lies.update({Q: ["x"]}))
    together.run(e, acts, None)
    assert len(there) == 2 and [m["run"] for m in e.s.marks] == [1, 1] and not any(m.get("wrong") for m in e.s.marks) and e.there[P] == ["a"]


def test_a_page_a_move_took_away_can_be_restored_from_its_old_name(monkeypatch):
    """Offered are the texts it may have held as it went: of any of the writers."""
    lies, ticks = dict(BASE), itertools.count(1)
    monkeypatch.setattr(together, "look", lambda wiki: dict(lies))
    e = SimpleNamespace(rng=random.Random(1), wiki=None, there=dict(BASE), open=[], run=1, gone={"main/p": ({"x"}, True)}, went={}, opened=lambda name: ([], ""),
                        refused=lambda r: False, in_both=ops.in_both, s=SimpleNamespace(marks=[], length=lambda: next(ticks), said=lambda since=0: ""),
                        asked=lambda act, box, killed: box.update(got=act()))
    acts = [move(), text("bob", "x", "main/q.md")]

    def goes():
        lies[NEW] = lies.pop(P)

    acts[0].ask, acts[1].ask = goes, (lambda: lies.update({Q: ["x"]}))
    together.run(e, acts, None)
    assert e.went == {"main/p": ({"old"}, False)} and e.gone == {} and not any(m.get("wrong") for m in e.s.marks)


@pytest.mark.parametrize("when, found", [("before", True), ("meanwhile", False)])
def test_only_what_the_server_logs_meanwhile_says_that_a_save_is_written(monkeypatch, when, found):
    lies, log, both = dict(BASE), ["Zonewiki: é\n"], threading.Barrier(2)
    monkeypatch.setattr(together, "look", lambda wiki: dict(lies))
    e = SimpleNamespace(rng=random.Random(1), wiki=None, there=dict(BASE), open=[], run=1, gone={}, went={}, opened=lambda name: ([P[1]], ""),
                        refused=lambda r: getattr(r, "status_code", 0) >= 400, in_both=ops.in_both,
                        s=SimpleNamespace(marks=[], length=itertools.count(1).__next__, said=lambda since=0: "".join(log).encode()[since:].decode()))
    e.asked = lambda act, box, killed: box.update(got=act())

    def save():
        both.wait(10)
        lies[P] = ["a"]
        log.extend([NOT_COMMITTED] * (when == "meanwhile"))
        both.wait(10)
        return Said(500, "/api/save/main/p")

    log.extend([NOT_COMMITTED] * (when == "before"))
    acts = [text("tester", "a"), by_hand()]
    acts[0].ask, acts[1].ask = save, lambda: (both.wait(10), both.wait(10), "ab" * 20)[2]
    together.run(e, acts, None)
    assert any("was answered 500" in m.get("wrong", "") for m in e.s.marks) == found


def test_changed_says_what_came_and_went():
    assert changed({P: ["a"], Q: ["q"]}, {Q: ["q"], NEW: ["a"]}) == {P: None, NEW: "a"}
