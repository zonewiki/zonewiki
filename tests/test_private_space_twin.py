"""Another user's private space answers as the same folder without its
file (docs/spec/spaces.md, Private spaces): every probe of alice's
private space journal in tests/test_places.py, asked as bob with
.zone/spaces/~alice/journal there and again with it taken away, gets the
same answer, commit ids aside. A probe whose answer changes when asked
twice alike (a write of bob's own that goes through) says nothing here."""
import re
import time

import pytest

from tests import layout
from tests.conftest import HOST
from tests.test_places import (MCP_READS, JOURNAL, MCP_WRITES, PRIVATE_SPACE_PLACE as PLACE, READS, WRITES,
                               _answer, _in_journal_routes, _in_journal_tools, ask, sign_in)

# Besides the probes of tests/test_places.py, Move folder… on the space's own
# folder, which alice is refused as a space's top and bob as a folder that
# isn't there.
ROUTES = _in_journal_routes(READS) + _in_journal_routes(WRITES) + [
    ("POST /move-folder/<path>", "POST", f"/move-folder/{JOURNAL}", {"data": {"space": "", "path": "out"}}),
    ("GET /folder/<path>", "GET", f"/folder/{JOURNAL}", {"query_string": {"move_to": "out"}})]
TOOLS = _in_journal_tools(MCP_READS) + _in_journal_tools(MCP_WRITES)


def _same(asked, wiki):
    """asked() with the file, again with it, then without it: the last two
    (a probe whose first two answers differ, a write of bob's own going
    through, is skipped)."""
    first, there = (re.sub(r"\b[0-9a-f]{7,40}\b", "…", str(asked())) for _ in range(2))
    if first != there:
        pytest.skip("bob's own write: its answer changes when asked again")
    (wiki / layout.private_space_file("alice", "journal")).unlink()
    time.sleep(1.1)  # Zonewiki looks at the spaces' files once a second (ReloadEvery): nothing bob asks can tell when
    gone = re.sub(r"\b[0-9a-f]{7,40}\b", "…", str(asked()))
    return there, gone


@pytest.mark.parametrize(("method", "path", "kwargs"), [pytest.param(m, p, k, id=f"{m} {p} {i}")
                                                        for i, (_, m, p, k) in enumerate(ROUTES)])
def test_another_users_private_space_answers_as_a_folder_without_its_file(client, git_wiki_dir, monkeypatch, method, path, kwargs):
    wiki = PLACE.wiki(git_wiki_dir, monkeypatch)
    sign_in(client, PLACE, "bob")
    there, gone = _same(lambda: _answer(client, client.open(PLACE.fill(path, wiki), method=method, headers=HOST, **{
        k: v() if callable(v) else v for k, v in kwargs.items()})), wiki)
    assert there == gone


@pytest.mark.parametrize(("tool", "args"), [pytest.param(t, a, id=f"{t} {i}") for i, (t, a) in enumerate(TOOLS)])
def test_another_users_private_space_answers_an_assistant_as_a_folder_without_its_file(client, git_wiki_dir, monkeypatch, tool, args):
    wiki = PLACE.wiki(git_wiki_dir, monkeypatch)
    filled = {k: PLACE.fill(v, wiki) if isinstance(v, str) else v for k, v in args.items()}
    there, gone = _same(lambda: ask(client, PLACE, "bob", tool, **filled), wiki)
    assert there == gone


# What lists alice's pages: each of her journal's pages (diary, the deleted
# old, the draft) is in it with the file, none without.
HER_LISTS = [("/api/search", {"q": "zebracorn"}), ("/api/search", {"q": "in:private zebracorn"}), ("/api/pages", {}),
             ("/api/pages-list", {}), ("/page/_deleted", {}), ("/changes", {}),
             ("/changes", {"under": JOURNAL}), (f"/history/{JOURNAL}/diary", {}), (f"/folder/{JOURNAL}", {})]


@pytest.mark.parametrize(("path", "query"), [pytest.param(p, q, id=f"{p} {q}") for p, q in HER_LISTS])
def test_her_pages_are_listed_only_with_the_file(client, git_wiki_dir, monkeypatch, path, query):
    """The file names the space's repository: without it the folder is no
    one's, and no list, search, history or folder shows alice its pages,
    while the files stay on disk; written again, it gives them back."""
    wiki = PLACE.wiki(git_wiki_dir, monkeypatch)
    sign_in(client, PLACE, "alice")

    def found():
        resp = client.get(path, query_string=query, headers=HOST)
        return resp.status_code, len(re.findall(rf"{JOURNAL}/(?:diary|old|draft)\b", resp.data.decode(errors="replace")))

    there = found()
    assert there[0] == 200 and there[1] > 0
    file = wiki / layout.private_space_file("alice", "journal")
    text = file.read_bytes()
    file.unlink()
    time.sleep(1.1)
    asked = 200 if JOURNAL not in path else 404
    assert found() == (asked, 0) and (wiki / JOURNAL / "diary.md").exists()
    file.write_bytes(text)
    time.sleep(1.1)
    assert found() == there
