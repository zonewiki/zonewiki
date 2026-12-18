"""The simulation of several editors on one page (docs/spec/editor.md,
What holds when a change lands): two or three editors, each the editor's
real save logic (public/js/editsync.js) under Node with fakes
(tests/sim/fakes.mjs), against the real server, in orders of typing,
saves, polls and answers drawn from a seed (tests/sim/driver.mjs). The
driver holds every request and answer, so the server sees one request at
a time, and moves the clock itself: an order is a function of its seed.

Besides the editors: faults of the network (requests and answers lost,
a 500, the login page for an answer) and other writers (the assistant
over MCP as carol, the hand writing the file); tabs end (Done, leaving)
and come back (a left draft offered), the banner's buttons are pressed,
and one kind of order has section editors. At the end of every order,
once everyone pauses: rule 2, every editor without the banner shows
exactly the page's file, nothing left pending; rule 1, every token typed
is in the page, in its typist's field that says it isn't saved, in the
version Reload theirs set aside or the page Keep mine overwrote (each
found in git's log), or in a left draft; markers, the page's file never
holds git's conflict markers (Merge by hand's, before Done); rule 5,
every banner stands on a base line both sides changed, one of them
someone else (judged as the save reached the server); and no merged
note over a field that lacks the merge; nothing put into a field under
an open composition or the banner. An order past its bounds (wall clock,
requests, the run's time) fails on rule bound. A failure prints its seed,
the steps, and how to run it again:

    SIM_SEED=<seed> SIM_ORDER=<n> SIM_PROFILE=<p> ./run.sh quick tests/test_editsim.py -k replay
    SIM_STEPS=tests/sim/failed/<file> ./run.sh quick tests/test_editsim.py -k replay

(the random orders write a failure's case there; the folder is ignored
by git).

The random orders are a fixed count (SIM_ORDERS, EDITSIM_ORDERS by
default; a longer run: SIM_ORDERS=2000): three quarters seed 1's, a
quarter the day's seed, which the summary names. Faults of the editor not
fixed yet (KNOWN) are named cases that fail as expected, on their own
rule; in the random orders exactly their symptom is let pass. A fix
removes its entry. They skip without Node.
"""

import datetime
import json
import os
import shutil
import subprocess
from pathlib import Path

import pytest

from tests import settings
from tests.goserver import GoClient

REPO = Path(__file__).resolve().parent.parent
DRIVER = REPO / "tests" / "sim" / "driver.mjs"
SYNC = REPO / "public" / "js" / "editsync.js"

pytestmark = pytest.mark.skipif(shutil.which("node") is None, reason="node not installed")

# The editors' users (tests/sim/driver.mjs's EDITORS): a, b and c; carol's
# MCP token is the assistant's.
EDITSIM_TOKEN = "sim-token-carol"
EDITSIM_USERS = {"alice": ("pw-alice", ""), "bob": ("pw-bob", ""), "carol": ("pw-carol", EDITSIM_TOKEN)}

# The fixed seed of the random orders, and how many.
EDITSIM_SEED = 1
EDITSIM_ORDERS = int(os.environ.get("SIM_ORDERS", "200"))

# The editor's faults not fixed yet, by their case in tests/sim/cases.mjs:
# the case fails as expected, on the rule its "fails" names and nothing
# else (strict: once fixed it passes, and the run says so); the random
# orders let exactly that symptom pass (tests/sim/driver.mjs's
# NOTE_OVER_UNMERGED, LOST_ANSWER_SELF_CLASH, TAKE_UNDER_COMPOSITION). A fix
# removes its line.
KNOWN = {
    "no-merged-note-while-typing-on": "a merged answer while typing on shows the merged note over a field without the merge",
    "a-lost-save-merged-with-another-change-is-no-clash-with-itself":
        "a save whose answer was lost, merged with another's change: the next save is refused against the lost one",
    "nothing-is-taken-while-a-composition-is-open":
        "with nothing typed since the last save, the page's text is put in under an open composition",
    "typing-after-done-before-it-answers-is-kept": "typing after Done, before it is answered, goes with the page",
    "done-whose-request-fails-keeps-the-text":
        "Done's request failing keeps the text, Not saved, but nothing tries the save again: the editor never reaches the page",
    "a-leaving-save-that-fails-is-kept": "a save on leaving that fails is lost with the page",
    "leaving-while-its-save-is-answered-is-no-clash-with-itself":
        "leaving while an auto-save's answer is on its way: the save on leaving is refused against that save",
    "done-after-the-session-ended-is-saved-after-signing-in":
        "Done answered with the login page stops the auto-save: signed in again, the text is never saved",
    "a-section-whose-heading-changed":
        "a section whose heading someone else changed: its editor's next save is refused as a clash",
}

# Faults put into a copy of editsync.js, each to be caught by one rule
# within the default orders, or by a named case where the random orders
# rarely reach it: name -> (the texts replaced, each with its
# replacement; the rule[; the case]).
EDITSIM_PLANTS = {
    # Typing never saved: the timer is never set.
    "never-saves": ([("timer = clock.setTimeout(autoSave, 2000);", "timer = null;")], "2"),
    # A save sends the text without its first line's last token, and marks
    # the field saved: the token in no page and no field that says so.
    "sends-less": ([("const content = surface().getText();\n      if (content === null) return;\n      const sent",
                     "const content = surface().getText()?.replace(/ [a-z]\\d+\\n/, '\\n');\n"
                     "      if (content === null) return;\n      const sent")], "1"),
    # A plain save keeps the hash it had: the next save is refused against
    # the editor's own earlier one.
    "old-hash": ([("    sent.surface.markSaved?.(sent.rev);\n    setHash(json.file_hash, json.start_char, json.end_char);\n",
                   "    sent.surface.markSaved?.(sent.rev);\n")], "5"),
    # A merged answer taken without its hash.
    "merged-old-hash": ([("      lastSaved = mark(json.content);\n      setHash(json.file_hash, json.start_char, json.end_char);\n"
                          "      ui.dot(false);\n    } else if",
                          "      lastSaved = mark(json.content);\n      ui.dot(false);\n    } else if")], "5"),
    # A save answered with the login page counts as saved: the dot goes
    # off over a text the page never got.
    "login-page-saved": ([("      if (res.redirected || !isAnswer(body)) throw Object.assign(new Error('not the save API\\'s answer'), { res });\n",
                           "      if (res.redirected || !isAnswer(body)) return { ok: true, status: res.status, res, body: { file_hash: '' } };\n")],
                         "1"),
    # The other's lines taken while the banner is up (a left draft's,
    # on coming back: the polls take the page's changes then).
    "takes-under-the-banner": ([("const taking = !sectionConflict && !handMerge;", "const taking = !handMerge;"),
                                ("if (sectionConflict || handMerge ||", "if (handMerge ||")], "take",
                               "nothing-is-taken-under-a-left-drafts-banner"),
    # Merge by hand's markers saved: the auto-save doesn't wait for them.
    "mergehand-saves-markers": ([("if (!page.canSave || sectionConflict || formSubmitting || unresolved()) return;",
                                  "if (!page.canSave || sectionConflict || formSubmitting) return;")], "markers"),
    # Keep mine's answer taken without its hash: the next save is refused
    # against Keep mine's own overwrite.
    "keepmine-old-hash": ([("        conflictGone();\n        saved(got.body, sent);\n",
                            "        conflictGone();\n        saved({ ...got.body, file_hash: undefined }, sent);\n")], "5",
                          "keep-mine-type-at-once-save-before-a-poll"),
    # The other's lines taken while a composition is open.
    "takes-while-composing": ([("    if (surface().composing()) return false;\n", "")], "take"),
}


@pytest.fixture(scope="session")
def editsim_sync(tmp_path_factory) -> Path:
    """A folder with editsync.js as an .mjs file: an older Node only loads
    a file as an ES module by that extension (there is no package.json to
    say so); linediff.js beside it."""
    folder = tmp_path_factory.mktemp("editsim")
    editsim_copy(SYNC.read_text(encoding="utf-8"), folder / "editsync.mjs")
    return folder


def editsim_copy(text: str, path: Path) -> None:
    """editsync.js's text as the .mjs file path, its one import,
    linediff.js, beside it as an .mjs file too."""
    path.write_text(text.replace("'./linediff.js'", "'./linediff.mjs'"), encoding="utf-8")
    (path.parent / "linediff.mjs").write_text((SYNC.parent / "linediff.js").read_text(encoding="utf-8"),
                                             encoding="utf-8")


@pytest.fixture()
def editsim_server(monkeypatch, request, tmp_path_factory, editsim_sync):
    """The server on a git wiki with alice, bob and carol: its address and
    its folder."""
    monkeypatch.setattr(settings, "USERS", EDITSIM_USERS)
    wiki = request.getfixturevalue("git_wiki_dir")
    with GoClient(tmp_path_factory.mktemp("go") / "server.log") as c:
        server = c.live.ensure()
        yield {"base": f"http://{server.host}:{server.port}", "wiki": str(wiki),
               "sync": (editsim_sync / "editsync.mjs").as_uri()}


def editsim_run(server: dict, tmp_path: Path, timeout: float = 300, **cfg) -> tuple[list[dict], dict]:
    """Runs the driver with cfg (see its head comment): the lines of the
    orders that failed, and the summary."""
    cfg = {**server, "out": str(tmp_path / "editsim"),
           "users": {name: pw for name, (pw, _) in EDITSIM_USERS.items()}, "assistant": EDITSIM_TOKEN,
           "profiles": ["calm", "racy", "faulty", "sectioned"], "known": sorted(KNOWN),
           "seconds": max(timeout - 30, timeout / 2), **cfg}
    out = subprocess.run(["node", str(DRIVER), json.dumps(cfg)], capture_output=True, text=True,
                         cwd=REPO, timeout=timeout)
    assert out.returncode == 0, out.stderr
    lines = [json.loads(line) for line in out.stdout.splitlines() if line.strip()]
    return lines[:-1], lines[-1]["summary"]


def editsim_failures(lines: list[dict]) -> str:
    """The failed orders as a person reads them."""
    parts = []
    for f in lines:
        steps = os.path.relpath(f.get("stepsFile") or "/", REPO)
        steps = steps if not steps.startswith("..") else "<file>"
        parts.append(
            f"seed {f['seed']} order {f['order']} ({f['profile']}, {f['editors']} editors, {f['rounds']} rounds):\n"
            + "".join(f"  rule {x['rule']}: {json.dumps(x)}\n" for x in f["failures"])
            + f"  case: {json.dumps(f['case'])}\n  again: {f['replay']}\n"
            f"  or: SIM_STEPS={steps} ./run.sh quick tests/test_editsim.py -k replay")
    return "\n".join(parts)


def editsim_planted(name: str, folder: Path) -> str:
    """A copy of editsync.js in folder with the planted fault name
    (EDITSIM_PLANTS), as a file: URL."""
    text = SYNC.read_text(encoding="utf-8")
    for old, new in EDITSIM_PLANTS[name][0]:
        assert text.count(old) == 1, f"plant {name}: its text is no longer in editsync.js"
        text = text.replace(old, new)
    path = folder / f"editsync-{name}.mjs"
    editsim_copy(text, path)
    return path.as_uri()


def editsim_case_names() -> list[str]:
    if shutil.which("node") is None:
        return []
    out = subprocess.run(
        ["node", "--input-type=module", "-e",
         f"const {{ cases }} = await import({json.dumps((REPO / 'tests' / 'sim' / 'cases.mjs').as_uri())});"
         "process.stdout.write(JSON.stringify(cases.map(c => [c.name, c.expect, c.fails ?? null])));"],
        capture_output=True, text=True)
    assert out.returncode == 0, out.stderr
    return json.loads(out.stdout)


def editsim_default_orders():
    """The default run's seeds and order counts: three quarters seed 1's,
    a quarter the day's."""
    day = int(datetime.date.today().strftime("%Y%m%d"))
    ones = EDITSIM_ORDERS * 3 // 4
    return ((EDITSIM_SEED, ones), (day, EDITSIM_ORDERS - ones))


def test_the_rules_hold_over_random_orders(editsim_server, tmp_path):
    """Rules 1, 2 and 5 over random orders, calm, racy and faulty by turns.
    The summary says what they met: merged answers, live takes, refusals
    and rule 5's verdicts, faults, the other writers, and how many editors
    rule 2 checked, so a run that met none, or checked few, fails."""
    failed, summaries = [], []
    for seed, orders in editsim_default_orders():
        lines, summary = editsim_run(editsim_server, tmp_path, timeout=orders * 3 + 120, seed=seed, orders=orders,
                                     tag=f"s{seed}", out=str(REPO / "tests" / "sim" / "failed"))
        failed += lines
        summaries.append({"seed": seed, **summary})
    print(json.dumps(summaries))
    assert not failed, editsim_failures(failed)
    total = {k: sum(s[k] for s in summaries) for k in ("orders", "merged", "taken", "checked", "editorsAll", "writes")}
    verdicts = {k: sum(s["verdicts"].get(k, 0) for s in summaries) for k in ("apart", "clash", "touching")}
    statuses = {k: sum(s["statuses"].get(k, 0) for s in summaries)
                for k in ("save 409", "save 500 fail", "save 200 garbage", "save lost", "save 200 answer lost",
                          "hash 500 fail", "hash 0 garbage", "hash lost", "hash 200 answer lost")}
    assert total["orders"] == EDITSIM_ORDERS, summaries
    # The ways a tab ends met: Done, leaving, coming back to a left draft,
    # each of the banner's buttons; section editors; and rule 1 found
    # tokens beyond the page: in a set-aside version and a left draft.
    ends = {k: sum(s[k] for s in summaries) for k in ("done", "left", "visits", "offered", "sectionEditors")}
    choices = {k: sum(s["choices"].get(k, 0) for s in summaries) for k in ("theirs", "hand", "mine")}
    placed = {k: sum(s["placed"].get(k, 0) for s in summaries) for k in ("history", "left draft")}
    assert all(ends.values()) and all(choices.values()) and all(placed.values()), (ends, choices, placed, summaries)
    assert total["merged"] and total["taken"] and total["writes"], summaries
    assert all(verdicts.values()) and all(statuses.values()), summaries
    # Rule 2 checks about half the editors (56 % measured); one with the
    # banner is left to rules 1 and 5, and fewer would mean banners grew.
    assert total["checked"] >= 0.45 * total["editorsAll"], summaries


def test_the_same_seed_gives_the_same_trace(editsim_server, tmp_path):
    """One racy order run twice, on two pages of one server: the same
    requests, answers (but who else is editing, by the wall clock) and
    effects, entry for entry."""
    lines, _ = editsim_run(editsim_server, tmp_path, mode="twice", seed=EDITSIM_SEED, order=1)
    got = lines[0]
    assert got["same"], got["firstDiff"]
    assert got["requests"] > 5


@pytest.mark.parametrize("plant", sorted(EDITSIM_PLANTS) + ["merged-409"])
def test_a_planted_fault_fails_its_rule(editsim_server, tmp_path, plant):
    """A fault put into editsync.js (or, merged-409, into the server's
    answer: a clean merge refused) fails its rule within the default
    orders, seed 1's first, or in its named case."""
    rule = EDITSIM_PLANTS[plant][1] if plant in EDITSIM_PLANTS else "5"
    cfg = {"sync": editsim_planted(plant, tmp_path)} if plant in EDITSIM_PLANTS else {"plant": plant}
    (seed, orders), _ = editsim_default_orders()
    if plant in EDITSIM_PLANTS and len(EDITSIM_PLANTS[plant]) > 2:
        cfg.update(mode="case", names=[EDITSIM_PLANTS[plant][2]])
    lines, summary = editsim_run(editsim_server, tmp_path, seed=seed, orders=orders, stop=rule, tag=f"p-{plant}", **cfg)
    assert any(str(f["rule"]) == rule for line in lines for f in line["failures"]), json.dumps(summary) + editsim_failures(lines)
    print(plant, "failed rule", rule, "at order", summary["orders"] - 1)


def test_a_planted_fault_fails_rule_2_with_its_seed(editsim_server, tmp_path):
    """The driver hands one merged answer on with the text sent in place of
    the merged one (the other side's lines dropped): rule 2 fails, the
    failure names its seed and steps, and its steps fail again when run
    again, while the same steps without the fault pass."""
    lines, summary = editsim_run(editsim_server, tmp_path, seed=EDITSIM_SEED, orders=40, profile="racy",
                                 plant="merged-text", stop=2, tag="plant")
    # The order the run stopped at: rule 2 failed there (an earlier one may
    # fail on rule 5 alone: the editor's next save refused, as its field
    # lost the other side's lines).
    assert lines, summary
    first = lines[-1]
    assert any(f["rule"] == 2 for f in first["failures"]) and first["seed"] == EDITSIM_SEED and first["case"]["steps"], editsim_failures(lines)
    assert "SIM_SEED=1 " in first["replay"]
    again, _ = editsim_run(editsim_server, tmp_path, mode="steps", file=first["stepsFile"], plant="merged-text",
                           tag="plant-again")
    assert again and any(f["rule"] == 2 for f in again[0]["failures"])
    clean, summary = editsim_run(editsim_server, tmp_path, mode="steps", file=first["stepsFile"], tag="clean")
    assert not clean and summary["orders"] == 1, editsim_failures(clean)


class EditsimKnownFault(Exception):
    """A named case failed exactly as its known fault makes it (KNOWN)."""


def editsim_case_params():
    """The named cases, one of a fault not fixed yet (KNOWN) an expected
    failure, by EditsimKnownFault alone: a broken case or driver fails."""
    out = []
    for name, expect, fails in editsim_case_names():
        marks = []
        if name in KNOWN:
            assert fails, f"case {name} is KNOWN but names no rule it fails"
            marks = [pytest.mark.xfail(strict=True, raises=EditsimKnownFault, reason=KNOWN[name])]
        out.append(pytest.param(name, expect, fails, id=name, marks=marks))
    return out


@pytest.mark.parametrize("name, expect, fails", editsim_case_params())
def test_a_named_case(editsim_server, tmp_path, name, expect, fails):
    """A scripted order of tests/sim/cases.mjs: no rule fails, and as many
    editors end with the banner up as it says; one of a known fault fails
    only on the rule and editor its "fails" names."""
    lines, _ = editsim_run(editsim_server, tmp_path, mode="case", names=[name])
    got = lines[0]
    if name in KNOWN and got["failures"]:
        assert {(f["rule"], f.get("who")) for f in got["failures"]} == {(fails["rule"], fails["who"])}, got
        raise EditsimKnownFault(got["failures"])
    assert not got["failures"], json.dumps(got["failures"], indent=1)
    assert got["stats"]["banners"] == expect["banners"], got


def test_replay(editsim_server, tmp_path):
    """Runs one order again: SIM_STEPS=<file> (a failure's steps), or
    SIM_SEED with SIM_ORDER and SIM_PROFILE."""
    if os.environ.get("SIM_STEPS"):
        lines, summary = editsim_run(editsim_server, tmp_path, mode="steps", file=str(REPO / os.environ["SIM_STEPS"]))
    elif os.environ.get("SIM_SEED"):
        lines, summary = editsim_run(editsim_server, tmp_path, seed=int(os.environ["SIM_SEED"]),
                                     first=int(os.environ.get("SIM_ORDER", "0")), orders=1,
                                     profile=os.environ.get("SIM_PROFILE") or None)
    else:
        pytest.skip("nothing to replay: SIM_STEPS or SIM_SEED")
    assert summary["orders"] == 1
    assert not lines, editsim_failures(lines)
