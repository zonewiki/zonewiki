"""The simulation of several editors on one page (docs/spec/editor.md,
What holds when a change lands): two or three editors, each the editor's
real save logic (public/js/editsync.js) under Node with fakes
(tests/sim/fakes.mjs), against the real server, in orders of typing,
saves, polls and answers drawn from a seed (tests/sim/driver.mjs). The
driver holds every request and answer, so the server sees one request at
a time, and moves the clock itself: an order is a function of its seed.

Besides the editors: faults of the network (requests and answers lost,
a 500, the login page for an answer) and other writers (the assistant
over MCP as carol, the hand writing the file). At the end of every order,
once everyone pauses: rule 2, every editor without the banner shows
exactly the page's file, nothing left pending; rule 1, every token typed
is in the page or in its typist's field that says it isn't saved; rule 5,
every banner stands on a base line both sides changed, one of them
someone else (judged as the save reached the server); S7, no merged note
over a field that lacks the merge. A failure prints its seed, the steps,
and how to run it again:

    SIM_SEED=<seed> SIM_ORDER=<n> SIM_PROFILE=<p> ./run.sh quick tests/test_editsim.py -k replay
    SIM_STEPS=tests/sim/failed/<file> ./run.sh quick tests/test_editsim.py -k replay

(the random orders write a failure's case there; the folder is ignored
by git).

The random orders are a fixed count (SIM_ORDERS, EDITSIM_ORDERS by
default; a longer run: SIM_ORDERS=2000): three quarters seed 1's, a
quarter the day's seed, which the summary names. Suspects not fixed yet
(KNOWN) are named cases that fail as expected, and the steps that reach
them are left out of the random orders; a fix removes its entry. They
skip without Node.
"""

import datetime
import json
import os
import shutil
import subprocess
import tempfile
from pathlib import Path

import pytest

from tests import settings
from tests.goserver import GoClient

REPO = Path(__file__).resolve().parent.parent
DRIVER = REPO / "tests" / "sim" / "driver.mjs"
SYNC = REPO / "public" / "js" / "editsync.js"

pytestmark = pytest.mark.skipif(shutil.which("node") is None, reason="node not installed")

# editsync.js as an .mjs file: an older Node only loads a file as an ES
# module by that extension (there is no package.json to say so).
SYNC_MJS = Path(tempfile.mkdtemp(prefix="editsim_")) / "editsync.mjs"
SYNC_MJS.write_text(SYNC.read_text(encoding="utf-8"), encoding="utf-8")

# The editors' users (tests/sim/driver.mjs's EDITORS): a, b and c; carol's
# MCP token is the assistant's.
EDITSIM_TOKEN = "sim-token-carol"
EDITSIM_USERS = {"alice": ("pw-alice", ""), "bob": ("pw-bob", ""), "carol": ("pw-carol", EDITSIM_TOKEN)}

# The fixed seed of the random orders, and how many.
EDITSIM_SEED = 1
EDITSIM_ORDERS = int(os.environ.get("SIM_ORDERS", "120"))

# The suspects (named cases in tests/sim/cases.mjs) still standing: their
# case fails as expected (strict: a fix makes it pass, and the run says
# so), and the random orders leave out the steps that reach them (a save's
# fault for S1 and S2; S7's check is only counted). A fix removes its line.
KNOWN = {
    "S1": "a save that failed (500, lost) is not tried again: the editor never reaches the page",
    "S2": "a save after the session ended gets the login page and is not tried again after signing in",
    "S4": "a poll whose answer never comes holds every later save in the queue",
    "S7": "a merged answer while typing on shows the merged note over a field without the merge",
}

# Faults put into a copy of editsync.js, each to be caught by one rule
# within the default orders: name -> (the text replaced, its replacement,
# the rule).
EDITSIM_PLANTS = {
    # Typing never saved: the timer is never set.
    "never-saves": ("timer = clock.setTimeout(autoSave, 2000);", "timer = null;", "2"),
    # A save sends the text without its first line's last token, and marks
    # the field saved: the token in no page and no field that says so.
    "sends-less": ("const content = surface().getText();\n      if (content === null) return;\n      const sent",
                   "const content = surface().getText()?.replace(/ [a-z]\\d+\\n/, '\\n');\n"
                   "      if (content === null) return;\n      const sent", "1"),
    # A plain save keeps the hash it had (the review's old-hash): the next
    # save is refused against the editor's own earlier one.
    "old-hash": ("    if (json) setHash(json.file_hash, json.start_char, json.end_char);\n  }",
                 "  }", "5"),
    # A merged answer taken without its hash (merged-old-hash).
    "merged-old-hash": ("      setHash(json.file_hash, json.start_char, json.end_char);\n      ui.dot(false);\n    } else {",
                        "      ui.dot(false);\n    } else {", "5"),
}


@pytest.fixture()
def editsim_server(monkeypatch, request, tmp_path_factory):
    """The server on a git wiki with alice, bob and carol: its address and
    its folder."""
    monkeypatch.setattr(settings, "USERS", EDITSIM_USERS)
    wiki = request.getfixturevalue("git_wiki_dir")
    with GoClient(tmp_path_factory.mktemp("go") / "server.log") as c:
        server = c.live.ensure()
        yield {"base": f"http://{server.host}:{server.port}", "wiki": str(wiki)}


def editsim_run(server: dict, tmp_path: Path, timeout: float = 300, **cfg) -> tuple[list[dict], dict]:
    """Runs the driver with cfg (see its head comment): the lines of the
    orders that failed, and the summary."""
    cfg = {**server, "sync": SYNC_MJS.as_uri(), "out": str(tmp_path / "editsim"),
           "users": {name: pw for name, (pw, _) in EDITSIM_USERS.items()}, "assistant": EDITSIM_TOKEN,
           "profiles": ["calm", "racy", "faulty"], "known": sorted(KNOWN), **cfg}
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


def editsim_planted(name: str) -> str:
    """A copy of editsync.js with the planted fault name (EDITSIM_PLANTS),
    as a file: URL."""
    old, new, _ = EDITSIM_PLANTS[name]
    text = SYNC.read_text(encoding="utf-8")
    assert text.count(old) == 1, f"plant {name}: its text is no longer in editsync.js"
    path = SYNC_MJS.parent / f"editsync-{name}.mjs"
    path.write_text(text.replace(old, new), encoding="utf-8")
    return path.as_uri()


def editsim_case_names() -> list[str]:
    if shutil.which("node") is None:
        return []
    out = subprocess.run(
        ["node", "--input-type=module", "-e",
         f"const {{ cases }} = await import({json.dumps((REPO / 'tests' / 'sim' / 'cases.mjs').as_uri())});"
         "process.stdout.write(JSON.stringify(cases.map(c => [c.name, c.expect, c.suspect ?? null])));"],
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
                for k in ("save 409", "hash 500 fail", "hash 200 garbage", "hash lost", "hash 200 answer lost")}
    assert total["orders"] == EDITSIM_ORDERS, summaries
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
    orders, seed 1's first."""
    rule = EDITSIM_PLANTS[plant][2] if plant in EDITSIM_PLANTS else "5"
    cfg = {"sync": editsim_planted(plant)} if plant in EDITSIM_PLANTS else {"plant": plant}
    (seed, orders), _ = editsim_default_orders()
    lines, summary = editsim_run(editsim_server, tmp_path, seed=seed, orders=orders, stop=rule, tag=f"p-{plant}", **cfg)
    assert any(str(f["rule"]) == rule for line in lines for f in line["failures"]), json.dumps(summary) + editsim_failures(lines)


def test_a_planted_fault_fails_rule_2_with_its_seed(editsim_server, tmp_path):
    """The driver hands one merged answer on with the text sent in place of
    the merged one (the other side's lines dropped): rule 2 fails, the
    failure names its seed and steps, and its steps fail again when run
    again, while the same steps without the fault pass."""
    lines, summary = editsim_run(editsim_server, tmp_path, seed=EDITSIM_SEED, orders=40, profile="racy",
                                 plant="merged-text", stop=2, tag="plant")
    assert lines, summary
    first = lines[0]
    assert first["rule"] == 2 and first["seed"] == EDITSIM_SEED and first["case"]["steps"]
    assert "SIM_SEED=1 " in first["replay"]
    again, _ = editsim_run(editsim_server, tmp_path, mode="steps", file=first["stepsFile"], plant="merged-text",
                           tag="plant-again")
    assert again and again[0]["rule"] == 2
    clean, summary = editsim_run(editsim_server, tmp_path, mode="steps", file=first["stepsFile"], tag="clean")
    assert not clean and summary["orders"] == 1, editsim_failures(clean)


def editsim_case_params():
    """The named cases, a suspect still standing (KNOWN) as an expected
    failure."""
    out = []
    for name, expect, suspect in editsim_case_names():
        marks = [pytest.mark.xfail(strict=True, reason=f"{suspect}: {KNOWN[suspect]}")] if suspect in KNOWN else []
        out.append(pytest.param(name, expect, id=name, marks=marks))
    return out


@pytest.mark.parametrize("name, expect", editsim_case_params())
def test_a_named_case(editsim_server, tmp_path, name, expect):
    """A scripted order of tests/sim/cases.mjs: no rule fails, and as many
    editors end with the banner up as it says."""
    lines, _ = editsim_run(editsim_server, tmp_path, mode="case", names=[name])
    got = lines[0]
    assert not got["failures"], got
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
