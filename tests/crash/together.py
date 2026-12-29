"""Several writers in the same moment: two or three of the users and the person
at the files, one act each, begun together (tests/crash/ops.py draws when).

Which of two came first is often not to be known, so what may come of them is
computed: orders() tries every order the times of asking and answering leave,
each act upon what the ones before it left. One of them must explain what lies
there when all are over; the marks are then written in that order, so that they
read as if one had followed the other, and the first carries all outcomes, of
which a cut may have left any that holds what was answered (Ledger.outcomes_at).

An act may be refused where another changes what it is about: a page or a task,
or who may do what in a space. That another writes in the same space is no
reason. No server
is killed while a move runs beside others: a move cut by a kill is asked for
alone, and beside others by the computed cuts. A move beside another who writes
over what it brings or leaves stops, with both copies left (half), and says so."""

import json
import re
import threading
import time
from collections.abc import Callable
from dataclasses import dataclass, field
from itertools import combinations, permutations

from tests.crash.ledger import COMMIT, DRAFT, PERSONS, PLACE, REMOVED, SAFE, VERSION, WRITTEN, Thing, address, gives, half, look, moved, short, space_of
from tests.crash.spaces import ADMIN, READERS, role_in, task_space
from tests.crash.trace import HarnessError

State = dict[Thing, list[str]]
Did = dict[Thing, str | None]
HAND = "hand"           # the person at the files
APART = 0.03            # seconds at most between the first to begin and the last
# A 500's text (putBackInPart in go/internal/web/tasksapi.go).
NOT_WHOLE = ("Not saved whole: its files were changed meanwhile or may not be safely on the disk. "
             "Check it, then do it again (Zonewiki's log says more).")


@dataclass
class Act:
    name: str
    how: str
    user: str
    ask: Callable
    # What it does to what lies there, with what its mark says beside; None
    # where it can do nothing there and is refused.
    step: Callable[[State], tuple[Did, dict] | None]
    about: set[Thing]               # what it changes or rests on
    more: dict = field(default_factory=dict)
    makes: str = ""                 # a new task's value: Zonewiki names it
    task: str = ""
    changes: set[Thing] | None = None   # of about; None: all but the spaces

    def __post_init__(self) -> None:
        if self.changes is None:
            self.changes = {thing for thing in self.about if thing[0] != "space"}


@dataclass
class Order:
    of: tuple[int, ...]
    steps: list[tuple[Did, dict]]
    did: Did                        # all of them together
    half: tuple[int, ...] = ()      # the moves of them that stopped


def after(state: State, did: Did) -> State:
    out = {**state, **{thing: value.split("\n") if thing[0] == "task" else [value] for thing, value in did.items() if value is not None}}
    return {thing: values for thing, values in out.items() if did.get(thing, "") is not None}


def changed(before: State, now: State) -> Did:
    return {thing: "\n".join(now[thing]) if thing in now else None
            for thing in sorted(before.keys() | now.keys()) if before.get(thing) != now.get(thing)}


def orders(acts: list[Act], before: State, spans: list[tuple[int, int | None]], refused: set[int]) -> list[Order]:
    """Every order of all or some of the acts that weren't refused. spans: when
    each was begun and ended; one that ended before another began came first."""
    out = []
    able = [n for n in range(len(acts)) if n not in refused]
    for size in range(len(able) + 1):
        for of in permutations(able, size):
            if any(spans[b][1] is not None and spans[b][1] <= spans[a][0] for at, a in enumerate(of) for b in of[at + 1:]):
                continue
            moves = [n for n in of if acts[n].name.startswith("move ")]
            out += [order for size in range(len(moves) + 1) for halved in combinations(moves, size) if (order := _order(acts, before, of, halved))]
    return out


def _order(acts: list[Act], before: State, of: tuple[int, ...], halved: tuple[int, ...]) -> Order | None:
    state, steps = before, []
    for n in of:
        if (step := acts[n].step(state)) is None:
            return None
        if n in halved and "move" not in step[1]:
            return None
        if n in halved:
            step = half(step[1]["move"], state), {**step[1], "half": True}
        steps.append(step)
        state = after(state, step[0])
    return Order(of, steps, changed(before, state), halved)


def run(e, acts: list[Act], kill: float | None) -> None:
    """The acts begun together on the epoch e, and their marks."""
    boxes, start, logged = [{} for _ in acts], threading.Barrier(len(acts)), len(e.s.said().encode())
    waits = [0.0] + [e.rng.choice((0.0, e.rng.uniform(0, APART))) for _ in acts[1:]]

    def ask(act: Act, box: dict, wait: float) -> None:
        try:
            start.wait(10)
            time.sleep(wait)
            box["begun"] = e.s.length()
            e.asked(act.ask, box, kill is not None)
            if "lost" not in box:
                box["ended"] = e.s.length()
        except Exception as err:
            box["error"] = err

    threads = [threading.Thread(target=ask, args=args, daemon=True) for args in zip(acts, boxes, waits)]
    for thread in threads:
        thread.start()
    if kill is not None:
        time.sleep(kill)
        e.s.kill(group=e.rng.random() < 0.5)
    for thread in threads:
        thread.join(150)
        if thread.is_alive():
            raise HarnessError("a writer among several still waits for its answer")
    for box in boxes:
        if "error" in box:
            raise box["error"]
    if kill is not None:
        e.s.settle()
    there = look(e.wiki)
    opened, fault = e.opened("several writers")
    marks = write(acts, boxes, e.there, there, set(e.open) - set(opened), kill is not None, e.refused, e.s.said(logged), e.in_both)
    if fault:
        marks[0]["wrong"] = "; ".join(filter(None, (marks[0].get("wrong"), fault)))
    for mark in marks:
        e.s.marks.append({**mark, "run": e.run, "open": opened})
    for page in {name.removesuffix(".md") for act in acts if act.name == "delete" for kind, name in act.about if kind == "page"}:
        if ("page", f"{page}.md") not in there:     # what it held as it went may be any other writer's
            texts = {value for mark in marks for kind, name, value in mark["did"] if (kind, name) == ("page", f"{page}.md")} - {None}
            e.gone[page] = texts | set(e.there.get(("page", f"{page}.md"), [])), False
    for page in {old.removesuffix(".md") for mark in marks if "move" in mark for old in mark["move"]["pages"]}:
        if ("page", f"{page}.md") not in there:
            e.gone.pop(page, None)
            e.went[page] = ({value for mark in marks for kind, name, value in mark["did"] if (kind, name) == ("page", f"{page}.md")} - {None}
                            | set(e.there.get(("page", f"{page}.md"), []))), False
    e.there, e.open = there, opened


def write(acts: list[Act], boxes: list[dict], before: State, there: State, settled: set[str], killed: bool, is_refused: Callable,
          logged: str = "", in_both: Callable = lambda answer: False) -> list[dict]:
    """The marks of the acts, in an order that explains what lies there. boxes:
    each act's begun, ended, got (its answer) or lost; settled: the files that
    lay uncommitted before and don't now; logged: what the server logged
    meanwhile."""
    wrong: dict[int, str] = {}
    written, under_hand = uncommitted_beside(acts, boxes, logged), edited_beside(acts, boxes, logged)
    refused = {n for n, box in enumerate(boxes) if "got" in box and is_refused(box["got"])} - written
    halved = {n for n in refused if in_both(boxes[n]["got"])}
    refused -= halved
    for n, (act, box) in enumerate(zip(acts, boxes)):
        status = getattr(box.get("got"), "status_code", 0)
        if act.makes:
            act.task = next((name for (kind, name), values in there.items() if kind == "task" and values == [act.makes] and (kind, name) not in before),
                            f"of {act.makes}")
        if "lost" in box and not killed:
            wrong[n] = (f"{act.name} by {act.user} got no answer: {type(box['lost']).__name__}: {box['lost']}"[:1500])
        elif status >= 500 and n not in written | under_hand:
            wrong[n] = (f"{act.name} by {act.user} was answered {status}: {box['got'].get_data(as_text=True)[:500]}")
        elif n in refused | halved and not any(meets(act, other, status) for other in acts if other is not act):
            wrong[n] = (f"{act.name} by {act.user} was refused ({status}), though nobody else changed what it is about: "
                        f"{sorted(act.about)}: {box['got'].get_data(as_text=True)[:300] if status else 'git'}")
    all_orders = orders(acts, before, [(box["begun"], box.get("ended")) for box in boxes], refused)
    answered = {n for n, box in enumerate(boxes) if box.get("ended") is not None} - refused
    did = changed(before, there)
    # The one with the fewest: an act cut by the kill that left nothing did nothing.
    seen = next((o for o in all_orders if answered <= set(o.of) and halved == answered & set(o.half) and o.did == did), None)
    if not seen:
        none = ("no order of " + ", ".join(f"{act.name} by {act.user} ({'refused' if n in refused else 'answered' if n in answered else 'no answer'})"
                                                for n, act in enumerate(acts)) + " leaves what is there: " +
                     (", ".join(f"{kind} {name} held {short(before.get((kind, name)))} and holds {short(value)}" for (kind, name), value in did.items())
                      or "nothing changed"))
        rest = list(range(len(acts)))
        wrong[0] = "; ".join(filter(None, (wrong.get(0), none)))
        steps = {rest[-1]: (did, {})}       # what is there is the truth of what follows
    else:
        rest = [*seen.of, *(n for n in range(len(acts)) if n not in seen.of)]
        steps = dict(zip(seen.of, seen.steps))
    place = {n: at for at, n in enumerate(rest)}
    wrote = {name for o in all_orders for (kind, name), _ in o.did.items() if kind in ("page", "upload")}
    persons = {act.more["file"] for n, act in enumerate(acts) if act.how == PERSONS and n not in refused}
    marks = []
    for n in rest:
        act, box, (its, more) = acts[n], boxes[n], steps.get(n, ({}, {}))
        mark = {"name": act.name, "how": WRITTEN if n in written | halved else act.how, "user": act.user, "begun": box["begun"], "ended": box.get("ended"),
                "did": [[*thing, value] for thing, value in its.items()], "group": {"at": place[n], "size": len(acts)}, **act.more, **more,
                "committed": []}
        if n in wrong:
            mark["wrong"] = wrong[n]
        if hasattr(box.get("got"), "status_code"):
            mark["status"] = box["got"].status_code
        if n in refused:
            mark["refused"] = True
            mark["meant"] = [[*thing, value] for thing, value in (act.step(before) or ({}, {}))[0].items()]
        elif act.how == PERSONS:
            mark["sha"], mark["committed"] = box.get("got"), sorted({act.more["file"]} & settled - wrote)
        elif act.how == COMMIT:
            mark["committed"] = sorted(settled - wrote - persons)
        marks.append(mark)
    marks[0]["outcomes"] = [{"of": [place[n] for n in o.of], "did": [[*thing, value] for thing, value in o.did.items()], "half": [place[n] for n in o.half]}
                            for o in all_orders]
    return marks


def uncommitted_beside(acts: list[Act], boxes: list[dict], logged: str) -> set[int]:
    """The acts answered 500 whose text is written all the same, as a person's
    git held the space's meanwhile (rendering.md "A commit that fails"): the
    log says so of that very request and space, a line for each, and a person's
    git was at work in that space between its asking and its answer. No move:
    what it leaves then is asked as of any other."""
    lines, out = logged.splitlines(), set()
    for n, (act, box) in enumerate(zip(acts, boxes)):
        if getattr(box.get("got"), "status_code", 0) != 500 or act.how != VERSION or act.name.startswith("move "):
            continue
        for space in sorted({space for other, its in zip(acts, boxes) if other.how == PERSONS and its["begun"] < box["ended"]
                             and box["begun"] < its.get("ended", box["ended"]) for space in _spaces(act) & _spaces(other)}):
            says = re.compile(rf"\b[A-Z]+ {re.escape(box['got'].request.path)}: {re.escape(space)}: the change is written but not committed\b")
            if line := next((line for line in lines if says.search(line)), None):
                lines.remove(line)
                out.add(n)
                break
    return out


def edited_beside(acts: list[Act], boxes: list[dict], logged: str) -> set[int]:
    """The acts answered 500 as a person edited their page's file while git
    committed it (rendering.md "How a page write is made"): refused, though a
    commit was made. The answer says so in its words, the log of that very
    request and space, a line for each, and an edit or a removal by hand of
    that page ran between its asking and its answer. Of acts about one page
    alone: one about several may leave some, which a refused one doesn't."""
    lines, out = logged.splitlines(), set()
    for n, (act, box) in enumerate(zip(acts, boxes)):
        about = [thing for thing in act.about if thing[0] != "space"]
        if (getattr(box.get("got"), "status_code", 0) != 500 or act.how != VERSION or act.name.startswith("move ") or len(about) != 1
                or about[0][0] != "page" or box["got"].get_data(as_text=True).strip() != NOT_WHOLE):
            continue
        if not any(other.how in (SAFE, PLACE, REMOVED) and about[0] in other.changes and its["begun"] < box["ended"]
                   and box["begun"] < its.get("ended", box["ended"]) for other, its in zip(acts, boxes)):
            continue
        says = re.compile(rf"\b[A-Z]+ {re.escape(box['got'].request.path)}: {re.escape(space_of(about[0][1]))}: the change didn't stay whole\b"
                          r".* was made, but it doesn't hold them all\b")
        if line := next((line for line in lines if says.search(line)), None):
            lines.remove(line)
            out.add(n)
    return out


def meets(one: Act, other: Act, status: int) -> bool:
    """Whether the other act may be why this one was refused (with status, 0 for
    a git's): it changes what this one is about. A person's commit holds the
    space's git for its moment, which takes nobody's right (403)."""
    if one.about & other.changes:
        return True
    return status != 403 and PERSONS in (one.how, other.how) and bool(_spaces(one) & _spaces(other))


def _spaces(act: Act) -> set[str]:
    return {name if kind == "space" else space_of(name) for kind, name in act.about if kind != "task"} | set(act.more.get("in", ()))


# Drawing them.

def draw(e, kill: float | None) -> bool:
    """Two or three writers, most of them about the same page or task."""
    writers = e.rng.sample([ADMIN, *sorted(READERS), HAND], e.rng.choice((2, 2, 3)))
    writers.sort(key=lambda w: w != ADMIN)      # whose moves the others are drawn beside
    page = e.rng.choice(e.pages()) if e.pages() else ""
    tasks = [t for t in e.tasks() if len(e.there["task", t]) == 1]
    task = e.rng.choice(tasks) if tasks else ""
    on_tasks = bool(task) and e.rng.random() < 0.35
    if not page:
        return False
    acts: list[Act] = []
    for writer in writers:
        if writer in READERS:
            e.sign_in(writer)
        # A page a move or an append reads isn't edited by hand meanwhile: a
        # person's editor and Zonewiki's reading keep no order.
        kept = {thing for act in acts for thing in act.about if act.name in ("append", "move page")}
        act = _hand(e, page, kept) if writer == HAND else _task(e, writer, task, kill) if on_tasks else _page(e, writer, page, kill)
        if act:
            acts.append(act)
    if len(acts) < 2:
        return False
    run(e, acts, kill)
    return True


def _may(there: State, user: str, space: str) -> bool:
    return role_in(user, space, there) in ("writes", "owns")


def _set(page: str, text: str | None, user: str) -> Callable:
    def step(state: State):
        gone = text is None and ("page", page) not in state
        return ({("page", page): text}, {}) if _may(state, user, space_of(page)) and not gone else None
    return step


def _page(e, user: str, focus: str, kill: float | None) -> Act | None:
    pages = [p for p in e.pages(user) if _may(e.there, user, space_of(p))]
    if not pages:
        return None
    page = focus if focus in pages and e.rng.random() < 0.75 else e.rng.choice(pages)
    space, name, its = space_of(page), f"{page}.md", e.user_of(user)
    about = {("page", name), ("space", space)}
    what = e.rng.choice(["save", "save", "autosave", "new", "delete"] + ["append", "move page", "move page", "members", "commit all"] * (user == ADMIN))
    if what == "move page" and kill is None and (drawn := e.page_to_move(page)):
        kind, path, form, pages, to = drawn
        if not (yes := e.ask_yes(kind, lambda: its.asked(path, form))):
            return None
        new = pages[name]

        def step(state: State):
            if ("page", name) not in state or ("page", new) in state:
                return None
            move = moved(state, {name: new}, to)
            return gives(move), {"move": move}

        about |= {("page", new), ("space", to)} | set(gives(moved(e.there, {name: new}, to)))
        return Act(kind, VERSION, user, lambda: its.post(path, data={**form, "confirmed": yes}), step, about, changes=about - {("space", space)})
    if what == "members" and space != "main" and space[0] != "~":
        return _members(e, space, its)
    if what == "commit all":
        return Act(what, COMMIT, user, lambda: its.post("/api/commit-all", json={}), lambda state: ({}, {}), {("page", f) for f in e.open} | {("page", name)}, changes=set())
    if what == "delete" and len(e.pages()) > 5:
        return Act(what, VERSION, user, lambda: its.post(f"/delete/{page}"), _set(name, None, user), about)
    if what == "append":
        token = its.token()

        def append(state: State):
            return ({("page", name): state["page", name][0].rstrip("\n") + f"\n\n{token}\n"}, {}) if ("page", name) in state else None

        return Act(what, VERSION, user, lambda: its.append(page, token), append, about)
    token = its.token()
    text = its.text(token)
    if what == "new":
        page = f"{space}/n{token.strip('.').removeprefix('zqt-')}"
        return Act(what, VERSION, user, lambda: its.save(page, text), _set(f"{page}.md", text, user), {("page", f"{page}.md"), ("space", space)})
    if what == "autosave":
        return Act(what, DRAFT, user, lambda: its.autosave(page, text), _set(name, text, user), about)
    return Act("save", VERSION, user, lambda: its.save(page, text), _set(name, text, user), about)


def _members(e, space: str, its) -> Act | None:
    name, path, form, after_it = e.member_change(space)
    if not (yes := e.ask_yes(name, lambda: its.asked(path, form))):
        return None
    return Act(name, VERSION, ADMIN, lambda: its.post(path, data={**form, "confirmed": yes}), lambda state: ({("space", space): json.dumps(after_it)}, {}),
               {("space", space)}, changes={("space", space)})


def _task(e, user: str, focus: str, kill: float | None) -> Act | None:
    its = e.user_of(user)
    tasks = [t for t in e.tasks() if len(e.there["task", t]) == 1 and _may(e.there, user, task_space(e.there["task", t][0]))]
    if not tasks or e.rng.random() < 0.15:
        spaces = [s for s in e.with_list() if _may(e.there, user, s)]
        if not spaces:
            return None
        title, space = its.token(), e.rng.choice(spaces)
        act = Act("make task", VERSION, user, lambda: its.make_task(title, space), lambda state: ({("task", act.task): act.makes}, {}) if _may(state, user, space) else None,
                  {("space", space)}, {"in": [space]}, makes=json.dumps([title, "", False, address(space, e.chores)]))
        return act
    task = focus if focus in tasks and e.rng.random() < 0.8 else e.rng.choice(tasks)
    thing, space = ("task", task), task_space(e.there["task", task][0])
    about = {thing, ("space", space)}
    what = e.rng.choice(["title", "description", "completed"] + ["delete", "move", "move"] * (user == ADMIN))      # another's task is not theirs to delete
    if what == "move" and kill is None and (drawn := e.task_to_move(task)):
        put, move_of = drawn
        if not (yes := e.ask_yes("move task", put)):
            return None

        def step(state: State):
            if thing not in state:
                return None
            move = move_of(state)
            return gives(move), {"move": move}

        to = move_of(e.there)["to"]
        return Act("move task", VERSION, user, lambda: put(confirm=yes), step, about | {("space", to)}, {"in": [space, to]},
                   changes={thing, ("space", to)})
    if what == "delete" and len(tasks) > 3:
        return Act("delete task", VERSION, user, lambda: its.client.delete(f"/api/tasks/{task}", headers=e.host),
                   lambda state: _to_copy(state, thing, user, space, lambda value: None), about, {"in": [space]})
    at = {"title": 0, "description": 1, "completed": 2}.get(what, 0)
    field_, value = ("title", "description", "completed")[at], True if at == 2 else its.token()

    def changed_to(was: str) -> str:
        said = json.loads(was)
        said[at] = value
        return json.dumps(said)

    def change(state: State):
        return _to_copy(state, thing, user, space, changed_to)

    return Act("close task" if at == 2 else "change task", VERSION, user, lambda: its.client.put(f"/api/tasks/{task}", json={field_: value}, headers=e.host),
               change, about, {"in": [space]})


def _to_copy(state: State, thing: Thing, user: str, space: str, becomes: Callable) -> tuple[Did, dict] | None:
    """What a write of the task, asked for while it lay in space, does: to its
    only copy, wherever that is, or, where a move left two, to the one there."""
    its = state.get(thing, [])
    if not (one := next((v for v in its if len(its) == 1 or task_space(v) == space), None)) or not _may(state, user, task_space(one)):
        return None
    return {thing: "\n".join(v for v in (becomes(v) if v == one else v for v in its) if v) or None}, {}


def _hand(e, focus: str, kept: set[Thing]) -> Act | None:
    """An edit, or a commit of a file that lies there uncommitted."""
    files = [name for name in e.to_commit() if ("page", name) in e.there]
    if files and e.rng.random() < 0.5:
        name = e.rng.choice(files)
        return Act("commit by hand", PERSONS, HAND, lambda: e.commit(name), lambda state: ({}, {}) if ("page", name) in state else None,
                   {("page", name)}, {"file": name, "synced": e.synced, "own": e.own, "space": space_of(name), "sha": None})
    pages = [p for p in e.pages() if ("page", f"{p}.md") not in kept]
    if not pages:
        return None
    page = focus if focus in pages else e.rng.choice(pages)
    text, safely = e.user.text(e.user.token()), e.rng.random() < 0.6
    return Act("edit by hand", SAFE if safely else PLACE, HAND, lambda: e.s.write(f"{page}.md", text.encode(), safely),
               lambda state: ({("page", f"{page}.md"): text}, {}), {("page", f"{page}.md")})
