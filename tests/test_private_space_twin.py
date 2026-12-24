"""Another user's private space answers as the same folder without its
file (docs/spec/spaces.md, Private spaces): every probe of alice's
private space journal in tests/test_places.py, asked as bob with
.zone/spaces/~alice/journal there and again with it taken away, gets the
same answer, commit ids aside. The probes share a wiki, so none may
change it: a write of bob's own that goes through (OWN_WRITES) says
nothing here, and has a wiki of its own."""
import re
import time

import pytest

from tests import layout
from tests.asked import FAILURES, served, wiki_files
from tests.conftest import HOST
from tests.goserver import GoClient
from tests.test_places import (MCP_READS, JOURNAL, MCP_WRITES, PRIVATE_SPACE_PLACE as PLACE, PlaceWiki, READS, WRITES,
                               _answer, _in_journal_routes, _in_journal_tools, sign_in, start_with)

# Besides the probes of tests/test_places.py, Move folder… on the space's own
# folder, which alice may move and bob is refused as any space's top.
ROUTES = [probe[1:] for probe in _in_journal_routes(READS) + _in_journal_routes(WRITES)] + [
    ("POST", f"/move-folder/{JOURNAL}", {"data": {"space": "", "path": "out"}}),
    ("GET", f"/folder/{JOURNAL}", {"query_string": {"move_to": "out"}})]
TOOLS = _in_journal_tools(MCP_READS) + _in_journal_tools(MCP_WRITES)
# upload_file keeps a file's name alone, not the way up to alice's folder: it goes into main.
OWN_WRITES = [(tool, args) for tool, args in TOOLS if tool == "upload_file" and "/../" in args["filename"]]
SPACE_FILE = layout.private_space_file("alice", "journal")
RELOAD = 1.1   # Zonewiki looks at the spaces' files once a second (ReloadEvery): nothing bob asks can tell when


def _bobs_wiki(path, web):
    """The wiki with alice's private space, its probes asked as bob, routes'
    (web) or tools', and with a note of bob's own, which some of them file
    into the space."""
    return served(lambda client, path, patch: PlaceWiki(
        PLACE, "bob", client, start_with(PLACE, client, path, patch), web, note=True), path)


def _said(at, probe):
    """What bob is answered to a route's or a tool's probe, commit ids aside."""
    said = at.ask(*probe) if len(probe) == 2 else _answer(at.client, at.open(*probe))
    return re.sub(r"\b[0-9a-f]{7,40}\b", "…", str(said))


def _ask_each(at, probes, times, failed):
    """What each probe (by its name) is answered, asked so many times in a
    row; one that can't be asked, or changes the wiki, goes to failed (what
    is asked after it may then answer otherwise for that alone)."""
    said, files = {}, wiki_files(at.wiki)
    for name, probe in probes.items():
        try:
            said[name] = [_said(at, probe) for _ in range(times)]
        except FAILURES as e:
            failed.append(f"{name}: {type(e).__name__}: {str(e)[:2000]}")
        if (now := wiki_files(at.wiki)) != files:
            failed.append(f"{name}: changed {sorted(f for f in {*now, *files} if now.get(f) != files.get(f))}")
            files = now
    return said


def _opens(at, who, path):
    """The status of a page asked for by who, signed in anew."""
    client = GoClient.beside(at.client)
    sign_in(client, PLACE, who)
    return client.get(path, headers=HOST).status_code


@pytest.mark.parametrize(("web", "probes"), [pytest.param(True, ROUTES, id="routes"),
                                             pytest.param(False, [p for p in TOOLS if p not in OWN_WRITES], id="tools")])
def test_another_users_private_space_answers_as_a_folder_without_its_file(tmp_path, web, probes):
    """Every probe asked twice with the file, then, after one wait, all
    again without it. Each that fails is named."""
    failed, probes = [], {f"{' '.join(map(str, probe[:-1]))} {i}": probe for i, probe in enumerate(probes)}
    with _bobs_wiki(tmp_path / "wiki", web) as at:
        there = _ask_each(at, probes, 2, failed)
        seen = [_opens(at, "alice", f"/page/{PLACE.diary}")]
        (at.wiki / SPACE_FILE).unlink()
        time.sleep(RELOAD)
        gone = _ask_each(at, probes, 1, failed)
        seen.append(_opens(at, "alice", f"/page/{PLACE.diary}"))
        if web:   # with the cookies the routes were asked with
            seen.append(at.open("GET", "/tasks", {}).status_code)
    for name in [name for name in probes if name in there and name in gone]:
        first, again, without = *there[name], *gone[name]
        if first != again:
            failed.append(f"{name}: asked again with the file:\n  {first[:2000]}\n  {again[:2000]}")
        if again != without:
            failed.append(f"{name}: with the file, and without:\n  {again[:2000]}\n  {without[:2000]}")
    assert not failed, f"{len(failed)} failed:\n" + "\n".join(failed)
    assert seen == [200, 404, 200][:len(seen)], "alice's page with the file and without, and bob still signed in"


@pytest.mark.parametrize(("tool", "args"), OWN_WRITES)
def test_a_write_of_bobs_own_goes_through_and_leaves_hers(tmp_path, tool, args):
    """Why OWN_WRITES are not asked above: the answer changes when asked again."""
    with _bobs_wiki(tmp_path / "wiki", web=False) as at:
        assert _said(at, (tool, args)) != _said(at, (tool, args))
        assert wiki_files(at.wiki) != at.files and at.kept() == at.kept_first


# What lists alice's pages: each of her journal's pages (diary, the deleted
# old, the draft) is in it with the file, none without.
HER_LISTS = [("/api/search", {"q": "zebracorn"}), ("/api/search", {"q": "in:private zebracorn"}), ("/api/pages", {}),
             ("/api/pages-list", {}), ("/page/_deleted", {}), ("/changes", {}),
             ("/changes", {"under": JOURNAL}), (f"/history/{JOURNAL}/diary", {}), (f"/folder/{JOURNAL}", {})]


def test_her_pages_are_listed_only_with_the_file(client, git_wiki_dir, monkeypatch):
    """The file names the space's repository: without it the folder is no
    one's, and no list, search, history or folder shows alice its pages,
    while the files stay on disk; written again, it gives them back."""
    wiki = PLACE.wiki(git_wiki_dir, monkeypatch)
    sign_in(client, PLACE, "alice")

    def found():
        said = {}
        for path, query in HER_LISTS:
            resp = client.get(path, query_string=query, headers=HOST)
            said[f"{path} {query}"] = resp.status_code, len(re.findall(rf"{JOURNAL}/(?:diary|old|draft)\b", resp.data.decode(errors="replace")))
        return said

    there = found()
    assert not {name: said for name, said in there.items() if said[0] != 200 or not said[1]}
    file = wiki / SPACE_FILE
    text = file.read_bytes()
    file.unlink()
    time.sleep(RELOAD)
    assert found() == {f"{path} {query}": (200 if JOURNAL not in path else 404, 0) for path, query in HER_LISTS}
    assert (wiki / JOURNAL / "diary.md").exists()
    file.write_bytes(text)
    time.sleep(RELOAD)
    assert found() == there
