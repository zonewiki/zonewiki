"""The simulation of several editors on one page (docs/spec/editor.md,
What holds when a change lands): two or three editors, each the editor's
real save logic (public/js/editsync.js) under Node with fakes
(tests/sim/fakes.mjs), against the real server, in orders of typing,
saves, polls and answers drawn from a seed (tests/sim/driver.mjs). The
driver holds every request and answer, so the server sees one request at
a time, and moves the clock itself: an order is a function of its seed.

Rule 2 is checked at the end of every order: once everyone pauses, every
editor without the banner shows exactly the page's file. A failure
prints its seed, the steps, and how to run it again:

    SIM_SEED=<seed> SIM_ORDER=<n> SIM_PROFILE=<p> ./run.sh quick tests/test_editsim.py -k replay
    SIM_STEPS=<file> ./run.sh quick tests/test_editsim.py -k replay

(the file in the checkout, holding the failure's case as printed).

The random orders run for a fixed time (SIM_SECONDS, 20 s by default):
seed 1's orders, then the day's seed, which the summary names. They skip
without Node.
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

# The editors' users (tests/sim/driver.mjs's EDITORS): a, b and c.
EDITSIM_USERS = {"alice": ("pw-alice", ""), "bob": ("pw-bob", ""), "carol": ("pw-carol", "")}

# The fixed seed of the random orders, and the time they get.
EDITSIM_SEED = 1
EDITSIM_SECONDS = float(os.environ.get("SIM_SECONDS", "20"))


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
           "users": {name: pw for name, (pw, _) in EDITSIM_USERS.items()},
           "profiles": ["calm", "racy"], **cfg}
    out = subprocess.run(["node", str(DRIVER), json.dumps(cfg)], capture_output=True, text=True,
                         cwd=REPO, timeout=timeout)
    assert out.returncode == 0, out.stderr
    lines = [json.loads(line) for line in out.stdout.splitlines() if line.strip()]
    return lines[:-1], lines[-1]["summary"]


def editsim_failures(lines: list[dict]) -> str:
    """The failed orders as a person reads them."""
    parts = []
    for f in lines:
        parts.append(
            f"rule {f['rule']}, seed {f['seed']} order {f['order']} ({f['profile']}, {f['editors']} editors, "
            f"{f['rounds']} rounds): editor {f['who']} holds {f['text']!r}, dot {f['dot']}; the page {f['file']!r}\n"
            f"  case: {json.dumps(f['case'])}\n  again: {f['replay']}\n"
            f"  or, the case in a file of the checkout: SIM_STEPS=<file> ./run.sh quick tests/test_editsim.py -k replay")
    return "\n".join(parts)


def editsim_case_names() -> list[str]:
    if shutil.which("node") is None:
        return []
    out = subprocess.run(
        ["node", "--input-type=module", "-e",
         f"const {{ cases }} = await import({json.dumps((REPO / 'tests' / 'sim' / 'cases.mjs').as_uri())});"
         "process.stdout.write(JSON.stringify(cases.map(c => [c.name, c.expect])));"],
        capture_output=True, text=True)
    assert out.returncode == 0, out.stderr
    return json.loads(out.stdout)


def test_all_editors_show_the_page_once_everyone_pauses(editsim_server, tmp_path):
    """Rule 2 over random orders, calm and racy by turns, for the fixed
    time: three quarters seed 1's orders, a quarter the day's seed. The
    summary says how many ran, and how many merged answers and live takes
    they met, so a run that met none would show."""
    day = int(datetime.date.today().strftime("%Y%m%d"))
    failed, summaries = [], []
    for seed, share in ((EDITSIM_SEED, 0.75), (day, 0.25)):
        lines, summary = editsim_run(editsim_server, tmp_path, timeout=EDITSIM_SECONDS * 5 + 120,
                                     seed=seed, seconds=EDITSIM_SECONDS * share, tag=f"s{seed}")
        failed += lines
        summaries.append({"seed": seed, **summary})
    print(json.dumps(summaries))
    assert not failed, editsim_failures(failed)
    assert all(s["orders"] > 0 for s in summaries), summaries
    assert sum(s["merged"] for s in summaries) > 0 and sum(s["taken"] for s in summaries) > 0, summaries


def test_the_same_seed_gives_the_same_trace(editsim_server, tmp_path):
    """One racy order run twice, on two pages of one server: the same
    requests, answers (but who else is editing, by the wall clock) and
    effects, entry for entry."""
    lines, _ = editsim_run(editsim_server, tmp_path, mode="twice", seed=EDITSIM_SEED, order=1)
    got = lines[0]
    assert got["same"], got["firstDiff"]
    assert got["requests"] > 5


def test_a_planted_fault_fails_rule_2_with_its_seed(editsim_server, tmp_path):
    """The driver hands one merged answer on with the text sent in place of
    the merged one (the other side's lines dropped): rule 2 fails, the
    failure names its seed and steps, and its steps fail again when run
    again, while the same steps without the fault pass."""
    lines, summary = editsim_run(editsim_server, tmp_path, seed=EDITSIM_SEED, orders=40, profile="racy",
                                 plant="merged-text", tag="plant")
    assert lines, summary
    first = lines[0]
    assert first["rule"] == 2 and first["seed"] == EDITSIM_SEED and first["case"]["steps"]
    assert "SIM_SEED=1 " in first["replay"]
    again, _ = editsim_run(editsim_server, tmp_path, mode="steps", file=first["stepsFile"], plant="merged-text",
                           tag="plant-again")
    assert again and again[0]["rule"] == 2
    clean, summary = editsim_run(editsim_server, tmp_path, mode="steps", file=first["stepsFile"], tag="clean")
    assert not clean and summary["orders"] == 1, editsim_failures(clean)


@pytest.mark.parametrize("name, expect", editsim_case_names())
def test_a_named_case(editsim_server, tmp_path, name, expect):
    """A scripted order of tests/sim/cases.mjs: the rule it fails (none)
    and how many editors end with the banner up."""
    lines, _ = editsim_run(editsim_server, tmp_path, mode="case", names=[name])
    got = lines[0]
    assert (got["failure"] or {}).get("rule") == expect["rule"], got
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
