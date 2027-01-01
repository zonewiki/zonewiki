"""Watching pages (docs/spec/navigation.md, Watching pages): a user watches
a page or a folder and is told when someone else changes it: a count with
the tasks' counts, the changes in Changes (Only what I watch), a row marked
new until they look. What they watch is theirs, in .zone/watch/<user>.json:
no commit, nothing in the page. What a user may not see of it is probed
here too, and for each new route in test_places.py and test_roles.py."""

import json
import re

import pytest

from tests import said as say
from tests import layout, settings
from tests.conftest import HOST, move_yes
from tests.test_git import commit_messages, save
from tests.test_guide_proposals import git
from tests.test_task_notify import alice, login, smtp  # noqa: F401  (fixtures)


@pytest.fixture()
def wiki_dir(git_wiki_dir):
    return git_wiki_dir


def watch(client, on=True, back="", **what):
    return client.post("/watch", data={**what, "on": "1" if on else "0", "back": back}, headers=HOST)


def file_row(page):
    """The row above the page's title (file_row)."""
    return say.signs(page).split('<div class="page-file-row">', 1)[1].split('<header', 1)[0]


def count(client):
    return client.get("/api/tasks/due-count", headers=HOST).get_json().get("watched", 0)


def bell(client):
    """The number on the sidebar's bell: what is new for who is signed in."""
    return client.get("/api/tasks/due-count", headers=HOST).get_json().get("updates", 0)


def updates_rows(client):
    """Updates' Pages you watch: (the page's title, who changed it, where it leads)."""
    html = client.get("/updates", headers=HOST).get_data(as_text=True)
    return [(title, by, href) for href, title, by in re.findall(
        r'<li class="updates-row updates-watch"[^>]*><a class="updates-row-page" href="([^"]*)">([^<]*)</a>'
        r'(?: <span class="updates-row-folder"[^>]*>[^<]*</span>)? '
        r'<span class="updates-row-what"><strong>([^<]*)</strong> changed it', html)]


def watched_rows(client, **query):
    """The rows of the watched changes: (what, new, [page])."""
    resp = client.get("/changes", query_string={"watched": "1", **query}, headers=HOST)
    assert resp.status_code == 200
    rows = []
    for cls, row in re.findall(r'<li class="hist-row changes-row( changes-row-new)?">(.*?)</li>', resp.get_data(as_text=True), re.S):
        what = re.search(r'<span class="changes-what">(?:<span class="changes-new"[^>]*>new</span> )?([^<]*)', row).group(1)
        pages = re.findall(r'<a href="/diff/main/[^"]*">([^<]*)</a>', row)
        rows.append((what.strip(), bool(cls), pages))
    return rows


def kept(wiki_dir, name):
    path = wiki_dir / ".zone/watch" / f"{name}.json"
    return json.loads(path.read_text()) if path.exists() else None


def watching(wiki_dir, name):
    """What name watches, None for nothing: their file stays while they have a mail turned on (test_email.py)."""
    return (kept(wiki_dir, name) or {}).get("watch") or None


def as_user(client, name, slug, text):
    """name saves the page; alice is signed in afterwards."""
    login(client, name)
    assert save(client, slug, text).status_code in (200, 302)
    login(client, "alice")


def tool(client, name, token="alice-token", **args):
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {token}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": name, "arguments": args}})
    result = resp.get_json()["result"]
    return result["content"][0]["text"], result["isError"]


def test_watch_and_unwatch_are_the_users_and_no_commit(alice, wiki_dir):
    save(alice, "main/roadmap", "# Roadmap\n\nQ1.\n")
    before = commit_messages(wiki_dir)
    page = alice.get("/page/main/roadmap", headers=HOST).get_data(as_text=True)
    assert 'action="/watch"' in page and ">Watch</button>" in page
    resp = watch(alice, page="main/roadmap")
    assert resp.status_code == 303 and resp.headers["Location"] == "/page/main/roadmap"
    assert list(kept(wiki_dir, "alice")["watch"]) == ["main/roadmap"]
    page = alice.get("/page/main/roadmap", headers=HOST).get_data(as_text=True)
    assert ">Unwatch</button>" in page
    # The row above the title says so too, and unwatches at a click; the editor doesn't.
    row = file_row(page)
    assert 'class="page-watched" title="You are told when someone else changes this page. Click to unwatch it.">[watching] Watching</button>' in row and 'name="page" value="main/roadmap"' in row and 'name="on" value="0"' in row
    assert "page-watched" not in alice.get("/edit/main/roadmap", headers=HOST).get_data(as_text=True)
    assert commit_messages(wiki_dir) == before                   # nothing in the wiki changed
    assert "roadmap" not in (wiki_dir / "main/roadmap.md").read_text().replace("# Roadmap", "")
    assert watching(wiki_dir, "bob") is None                         # hers alone
    # Listed with the watched changes, where it is unwatched too.
    listed = alice.get("/changes?watched=1", headers=HOST).get_data(as_text=True)
    assert "You watch 1 thing" in listed and '<a href="/page/main/roadmap">main/roadmap</a>' in listed
    assert watch(alice, on=False, page="main/roadmap", back="/changes?watched=1").headers["Location"] == "/changes?watched=1"
    assert watching(wiki_dir, "alice") is None                       # gone with the last watch
    page = alice.get("/page/main/roadmap", headers=HOST).get_data(as_text=True)
    assert ">Watch</button>" in page and "page-watched" not in page
    # Back only to Zonewiki.
    assert watch(alice, page="main/roadmap", back="https://evil.example/").headers["Location"] == "/page/main/roadmap"


def test_someone_elses_change_is_news_until_you_look(alice, wiki_dir):
    save(alice, "main/roadmap", "# Roadmap\n\nQ1.\n")
    save(alice, "main/other", "# Other\n")
    watch(alice, page="main/roadmap")
    assert count(alice) == 0                                     # what was there before is no news
    save(alice, "main/roadmap", "# Roadmap\n\nQ1, Q2.\n")
    assert count(alice) == 0                                     # her own change is none either
    as_user(alice, "bob", "main/other", "# Other\n\nMore.\n")
    assert count(alice) == 0                                     # a page she doesn't watch
    as_user(alice, "bob", "main/roadmap", "# Roadmap\n\nQ1, Q2, Q3.\n")
    assert count(alice) == 1
    rows = watched_rows(alice)
    assert rows[0] == ("Update main/roadmap", True, ["main/roadmap"])      # bob's, marked new
    assert all(pages == ["main/roadmap"] for _, _, pages in rows)     # only the page she watches
    assert [new for _, new, _ in rows[1:]] == [False] * (len(rows) - 1)
    # The sidebar's bell says so on every page, and Updates lists it: who, and what the change did.
    home = alice.get("/page/main/index", headers=HOST).get_data(as_text=True)
    assert '<span class="top-updates-count menu-count">1</span>' in home
    assert 'class="menu-watched">Watched pages</a>' in home and "top-user-new" not in home     # no count of its own
    assert updates_rows(alice) == [("Roadmap", "bob", "/page/main/roadmap")]
    assert bell(alice) == 1
    # bob has no news of his own change, and watches nothing.
    login(alice, "bob")
    assert count(alice) == 0 and watched_rows(alice) == []
    login(alice, "alice")
    # She opens the page: read.
    assert alice.get("/page/main/roadmap", headers=HOST).status_code == 200
    assert count(alice) == 0
    assert watched_rows(alice)[0] == ("Update main/roadmap", False, ["main/roadmap"])
    home = alice.get("/page/main/index", headers=HOST).get_data(as_text=True)
    assert '<span class="top-updates-count menu-count" hidden></span>' in home
    assert updates_rows(alice) == [] and bell(alice) == 0
    assert "You're all caught up." in alice.get("/updates", headers=HOST).get_data(as_text=True)
    # Changed again, twice: one page with news; her own change after it takes the news away.
    as_user(alice, "bob", "main/roadmap", "# Roadmap\n\nQ1 to Q4.\n")
    as_user(alice, "bob", "main/roadmap", "# Roadmap\n\nQ1 to Q5.\n")
    assert count(alice) == 1
    assert [new for _, new, _ in watched_rows(alice)[:3]] == [True, True, False]
    save(alice, "main/roadmap", "# Roadmap\n\nAll of it.\n")
    assert count(alice) == 0
    assert not any(new for _, new, _ in watched_rows(alice))


def test_the_diff_of_the_last_change_and_mark_all_read(alice, wiki_dir):
    for slug in ("a", "b"):
        save(alice, f"main/{slug}", f"# {slug}\n")
        watch(alice, page=f"main/{slug}")
        as_user(alice, "bob", f"main/{slug}", f"# {slug}\n\nOne.\n")
        as_user(alice, "bob", f"main/{slug}", f"# {slug}\n\nTwo.\n")
    assert count(alice) == 2
    listed = alice.get("/changes?watched=1", headers=HOST).get_data(as_text=True)
    assert 'id="watch-read-btn"' in listed
    diffs = re.findall(r'<a href="(/diff/main/a/[0-9a-f]+)">main/a</a>', listed)
    # What an older change did is no look at the page as it is; the last one's is.
    assert alice.get(diffs[1], headers=HOST).status_code == 200
    assert count(alice) == 2
    assert alice.get(diffs[0], headers=HOST).status_code == 200
    assert count(alice) == 1
    resp = alice.post("/watch/read", data={"back": "/changes?watched=1"}, headers=HOST)
    assert resp.status_code == 303 and resp.headers["Location"] == "/changes?watched=1"
    assert count(alice) == 0
    listed = alice.get("/changes?watched=1", headers=HOST).get_data(as_text=True)
    assert 'id="watch-read-btn"' not in listed and "changes-row-new" not in listed


def test_a_watched_folder_has_its_pages_and_those_made_later(alice, wiki_dir):
    save(alice, "main/projects/leaf", "# Leaf\n")
    # A folder's changes offer to watch it.
    listed = alice.get("/changes?under=main/projects", headers=HOST).get_data(as_text=True)
    assert "Watch this folder" in listed
    assert watch(alice, folder="main/projects", back="/changes?under=main/projects").headers["Location"] == "/changes?under=main/projects"
    assert list(kept(wiki_dir, "alice")["watch"]) == ["main/projects/"]
    assert "You watch <code>main/projects/</code>" in alice.get("/changes?under=main/projects", headers=HOST).get_data(as_text=True)
    # The page says it is watched with its folder.
    page = alice.get("/page/main/projects/leaf", headers=HOST).get_data(as_text=True)
    assert '<a role="menuitem" class="menu-watch" href="/changes?watched=1" title="You watch the folder main/projects/, and this page with it">Watched with main/projects/</a>' in page
    row = file_row(page)
    assert '<a class="page-watched" href="/changes?watched=1" title="You watch the folder main/projects/, and this page with it">[watching] Watched with main/projects/</a>' in row
    assert count(alice) == 0
    as_user(alice, "bob", "main/projects/leaf", "# Leaf\n\nGrows.\n")
    as_user(alice, "bob", "main/projects/new/tree", "# Tree\n")       # made later, in a folder inside it
    as_user(alice, "bob", "main/elsewhere", "# Elsewhere\n")
    assert count(alice) == 2
    assert {tuple(pages) for _, new, pages in watched_rows(alice) if new} == {("main/projects/leaf",), ("main/projects/new/tree",)}
    # Within a folder of the watched one, the watched changes are that folder's.
    assert [pages for _, _, pages in watched_rows(alice, under="main/projects/new")] == [["main/projects/new/tree"]]
    assert alice.get("/page/main/projects/leaf", headers=HOST).status_code == 200
    assert count(alice) == 1
    watch(alice, on=False, folder="main/projects")
    assert count(alice) == 0 and watching(wiki_dir, "alice") is None


def test_a_watch_follows_a_rename_and_a_folders_move(alice, wiki_dir):
    save(alice, "main/roadmap", "# Roadmap\n")
    save(alice, "main/projects/leaf", "# Leaf\n")
    watch(alice, page="main/roadmap")
    watch(alice, page="main/projects/leaf")
    watch(alice, folder="main/projects")
    login(alice, "bob")
    assert alice.post("/rename/main/roadmap", data={"new_name": "main/plans/roadmap"}, headers=HOST).status_code == 302
    text, err = tool(alice, "rename_page", token="bob-token", slug="main/projects/", new_slug="main/work")
    assert not err, text
    login(alice, "alice")
    assert sorted(kept(wiki_dir, "alice")["watch"]) == ["main/plans/roadmap", "main/work/", "main/work/leaf"]
    # The move itself is bob's change of the pages: news, where they are now.
    assert count(alice) == 2
    assert alice.get("/page/main/plans/roadmap", headers=HOST).status_code == 200
    assert alice.get("/page/main/work/leaf", headers=HOST).status_code == 200
    assert count(alice) == 0
    as_user(alice, "bob", "main/plans/roadmap", "# Roadmap\n\nMoved and changed.\n")
    assert count(alice) == 1


def test_a_folders_move_carries_the_watches_of_what_moved(alice, wiki_dir):
    """Of the watches in a folder that moves, those follow whose pages moved:
    the folder's own, a page's, a folder's in it that held one. A watch of
    a folder in it that held none stays: nothing of it moved."""
    save(alice, "main/projects/leaf", "# Leaf\n")
    save(alice, "main/projects/deep/down/root", "# Root\n")
    save(alice, "main/projects/page/one", "# One\n")                 # a folder named as the route is
    save(alice, "main/projects/gone", "# Gone\n")
    watch(alice, page="main/projects/gone")
    as_user(alice, "bob", "main/projects/gone", "# Gone\n\nChanged.\n")
    assert alice.get("/page/main/projects/gone", headers=HOST).status_code == 200    # seen
    for folder in ("main/projects", "main/projects/deep", "main/projects/deep/down", "main/projects/page", "main/projects/later",
                   "main/projects/deep/later", "main/elsewhere"):
        assert watch(alice, folder=folder).status_code == 303
    assert alice.post("/delete/main/projects/gone", headers=HOST).status_code in (200, 302)
    text, err = tool(alice, "rename_page", token="bob-token", slug="main/projects/", new_slug="main/work")
    assert not err, text
    # A page that is no more keeps its watch where it would be restored.
    assert sorted(kept(wiki_dir, "alice")["watch"]) == [
        "main/elsewhere/", "main/projects/deep/later/", "main/projects/gone", "main/projects/later/", "main/work/",
        "main/work/deep/", "main/work/deep/down/", "main/work/page/"]
    assert "main/projects/gone" in kept(wiki_dir, "alice")["seen"] and "main/work/gone" not in kept(wiki_dir, "alice")["seen"]


def test_nothing_of_a_page_you_may_not_see(alice, wiki_dir):
    login(alice, "bob")
    save(alice, layout.own("bob", "diary"), "# Diary\n")
    save(alice, "main/plan", "# Plan\n")
    login(alice, "alice")
    # A page she doesn't see, and one that isn't there, answer alike.
    assert watch(alice, page=layout.own("bob", "diary")).status_code == 404
    assert watch(alice, page=layout.own("bob", "nothing")).status_code == 404
    assert watch(alice, page="main/no-such-page").status_code == 404
    assert watch(alice, page="main/../etc/passwd").status_code == 404
    assert watch(alice, folder=layout.tasks()).status_code == 404
    assert watching(wiki_dir, "alice") is None
    # A folder she doesn't see is none to watch, as one of no user.
    his, none = watch(alice, folder=layout.own("bob")), watch(alice, folder=layout.own("nobody"))
    assert (his.status_code, his.data) == (none.status_code, none.data) and his.status_code == 404
    assert watching(wiki_dir, "alice") is None
    watch(alice, page="main/plan")
    as_user(alice, "bob", layout.own("bob", "diary"), "# Diary\n\nDear diary.\n")
    assert count(alice) == 0 and [pages for _, _, pages in watched_rows(alice)] == [["main/plan"]]
    listed = alice.get("/changes?watched=1", headers=HOST).get_data(as_text=True)
    assert layout.own("bob") not in listed and "diary" not in listed
    # A watched page moved to where she doesn't see it: no news of it, nor that it went.
    login(alice, "bob")
    yes = move_yes(alice, "main/plan", layout.own("bob", "plan"))
    assert alice.post("/rename/main/plan", data={"new_name": layout.own("bob", "plan"), "confirmed": yes},
                      headers=HOST).headers["Location"] == f"/page/{layout.own('bob', 'plan')}"
    # Her watch of it is dropped: under its old name it would lead nowhere, under the new name a place not hers.
    assert not watching(wiki_dir, "alice")
    save(alice, layout.own("bob", "plan"), "# Plan\n\nSecret now.\n")
    login(alice, "alice")
    assert count(alice) == 0
    listed = alice.get("/changes?watched=1", headers=HOST).get_data(as_text=True)
    assert layout.own("bob") not in listed and "Secret" not in listed
    text, err = tool(alice, "history", watched=True)
    assert not err and layout.own("bob") not in text


def test_a_watch_kept_of_a_folder_you_may_not_see_tells_nothing(alice, wiki_dir):
    """A watch of bob's folder in alice's file, as one from when it was
    taken: what he writes there is no news of hers, and no door names it."""
    as_user(alice, "bob", layout.own("bob", "diary"), "# Diary\n")
    save(alice, "main/plan", "# Plan\n")
    watch(alice, page="main/plan")
    alice.live.stop()                                            # it keeps the watches in memory
    file, his = wiki_dir / ".zone/watch/alice.json", layout.own("bob") + "/"
    told = json.loads(file.read_text())
    told["watch"][his] = told["watch"]["main/plan"]
    file.write_text(json.dumps(told))
    login(alice, "alice")
    as_user(alice, "bob", layout.own("bob", "diary"), "# Diary\n\nDear diary.\n")
    assert his in watching(wiki_dir, "alice")
    assert count(alice) == 0
    listed = alice.get("/changes?watched=1", headers=HOST).get_data(as_text=True)
    assert "diary" not in listed.lower() and layout.own("bob") not in listed
    text, err = tool(alice, "history", watched=True)
    assert not err and "diary" not in text.lower()


def test_a_viewer_watches(alice, wiki_dir):
    save(alice, "main/handbook", "# Handbook\n")
    login(alice, "carol")                                        # a viewer: it changes nothing of the wiki
    assert watch(alice, page="main/handbook").status_code == 303
    as_user(alice, "bob", "main/handbook", "# Handbook\n\nNew rule.\n")
    login(alice, "carol")
    assert count(alice) == 1
    assert alice.post("/watch/read", headers=HOST).status_code == 303
    assert count(alice) == 0


def test_an_assistant_watches_for_its_user_and_its_changes_are_news(alice, wiki_dir):
    save(alice, "main/roadmap", "# Roadmap\n")
    text, err = tool(alice, "history", watched=True)
    assert not err and text.startswith("The user watches nothing")
    text, err = tool(alice, "watch_page", slug="main/roadmap")
    assert not err and text.startswith("The user watches the page main/roadmap now")
    text, err = tool(alice, "watch_page", slug="main/notes/")
    assert not err and "the folder main/notes/" in text
    assert sorted(kept(wiki_dir, "alice")["watch"]) == ["main/notes/", "main/roadmap"]
    assert tool(alice, "watch_page", slug=layout.own("bob", "diary"))[1]
    assert tool(alice, "watch_page", slug="main/no-such-page")[1]
    # What her own assistant writes is news to her: she sees what it did.
    text, err = tool(alice, "append_to_page", slug="main/roadmap", content="Q2 is planned.", summary="plan")
    assert not err, text
    assert count(alice) == 1
    text, err = tool(alice, "history", watched=True)
    assert not err and "to what the user watches" in text
    row = next(line for line in text.splitlines() if "roadmap" in line and " | " in line)
    assert row.endswith("| main/roadmap | new") and "new: a page the user watches" in text
    # The tool reading the page is no look of hers; her opening it is.
    assert not tool(alice, "read_page", slug="main/roadmap")[1]
    assert count(alice) == 1
    assert alice.get("/page/main/roadmap", headers=HOST).status_code == 200
    assert count(alice) == 0
    assert " | new" not in tool(alice, "history", watched=True)[0]
    text, err = tool(alice, "watch_page", slug="main/roadmap", watch=False)
    assert not err and text == "The user no longer watches the page main/roadmap."
    # A viewer's connection changes nothing, what they watch included: they watch in the browser.
    text, err = tool(alice, "watch_page", token="carol-token", slug="main/roadmap")
    assert err


def test_sharing_mode_shows_no_count(alice, wiki_dir):
    save(alice, "main/roadmap", "# Roadmap\n")
    watch(alice, page="main/roadmap")
    as_user(alice, "bob", "main/roadmap", "# Roadmap\n\nMore.\n")
    assert count(alice) == 1
    alice.set_cookie("zone-sharing", "1")
    assert count(alice) == 0
    assert "top-updates" not in alice.get("/page/main/index", headers=HOST).get_data(as_text=True)   # no bell in sharing mode


def test_updates_lists_the_watched_pages_and_mark_all_read_reads_them(alice, wiki_dir):
    """Updates has the watched pages someone else changed, the latest first,
    each with what the change did; Mark all read reads them, and who watches
    nothing is told how to."""
    page = lambda: alice.get("/updates", headers=HOST).get_data(as_text=True)
    assert "You're all caught up." in page()
    assert re.search(r'<section class="updates-section updates-watched"[^>]* hidden>', page())    # no section without news
    save(alice, "main/roadmap", "# Roadmap\n")
    save(alice, "main/projects/plan", "# Plan\n")
    watch(alice, page="main/roadmap")
    watch(alice, folder="main/projects")
    assert '<li class="updates-row' not in page()
    as_user(alice, "bob", "main/roadmap", "# Roadmap\n\nQ1.\n")
    as_user(alice, "bob", "main/projects/plan", "# Plan\n\nStep 1.\n")
    assert sorted(updates_rows(alice)) == [("Plan", "bob", "/page/main/projects/plan"), ("Roadmap", "bob", "/page/main/roadmap")]
    assert bell(alice) == 2 and count(alice) == 2
    html = page()
    assert re.search(r'<a class="updates-row-diff" href="/diff/main/roadmap/[0-9a-f]{7}">What changed</a>', html)
    assert "updates-about" not in html                # no explanation on the page: the rows say it
    assert 'id="updates-read-btn" title="Mark every update as read">' in html          # shown from the first paint
    assert '<h2 id="updates-watched-h">Pages you watch <span class="updates-count">2</span></h2>' in html
    assert '>Plan</a> <span class="updates-row-folder" title="The folder it is in">main/projects/</span>' in html
    # bob, who watches nothing and made the changes, has none of it.
    login(alice, "bob")
    assert updates_rows(alice) == [] and bell(alice) == 0
    login(alice, "alice")
    before = commit_messages(wiki_dir)
    assert alice.post("/updates/read", data={"watched": ["main/projects/plan", "main/roadmap"]}, headers=HOST).status_code == 204
    assert updates_rows(alice) == [] and bell(alice) == 0 and count(alice) == 0
    assert commit_messages(wiki_dir) == before
    assert list(kept(wiki_dir, "alice")["seen"]) == ["main/projects/plan", "main/roadmap"]


def test_updates_says_everything_since_you_looked(alice, wiki_dir):
    """A watched page several people changed since you looked is one row:
    who, how often, and What changed is all of it as one diff, from the
    version you saw; looking at that diff reads the page."""
    save(alice, "main/roadmap", "# Roadmap\n\nQ1.\n")
    watch(alice, page="main/roadmap")
    as_user(alice, "bob", "main/roadmap", "# Roadmap\n\nQ1, Q2.\n")
    as_user(alice, "dan", "main/roadmap", "# The plan\n\nQ1, Q2.\n")
    as_user(alice, "bob", "main/roadmap", "# The plan\n\nQ1, Q2, Q3.\n")
    html = alice.get("/updates", headers=HOST).get_data(as_text=True)
    assert '>The plan</a> <span class="updates-row-folder" title="The folder it is in">main/</span> <span class="updates-row-what"><strong>bob and dan</strong> changed it · 3 changes</span>' in html
    href, = re.findall(r'<a class="updates-row-diff" href="(/diff/main/roadmap/[0-9a-f]{7}\?since=[0-9a-f]{7})"', html)
    assert bell(alice) == 1
    diff = alice.get(href, headers=HOST).get_data(as_text=True)
    assert "What the 3 saves after the version of" in diff
    assert "-# Roadmap" in diff and "+# The plan" in diff and "-Q1." in diff and "+Q1, Q2, Q3." in diff and "Q1, Q2.\n" not in diff
    assert bell(alice) == 0                                           # a look at the page as it is
    # A version that is not an older one of the page: the last save's diff, as without it.
    last = href.split("?")[0]
    plain = alice.get(last + "?since=" + last.rsplit("/", 1)[1], headers=HOST).get_data(as_text=True)
    assert "What the save of" in plain and "+Q1, Q2, Q3." in plain and "-# Roadmap" not in plain
    assert alice.get(last + "?since=zzzz", headers=HOST).status_code == 200
    # One change alone: its row says no number, and its diff is the save's.
    as_user(alice, "bob", "main/roadmap", "# The plan\n\nQ4.\n")
    html = alice.get("/updates", headers=HOST).get_data(as_text=True)
    assert "<strong>bob</strong> changed it</span>" in html and "?since=" not in html


def test_a_watched_page_is_marked_read_and_unread_again(alice, wiki_dir):
    """Mark read on a row reads that page's news without opening it; Mark
    unread puts back what you had seen of it, so it is news again, the
    same news."""
    for slug in ("a", "b"):
        save(alice, f"main/{slug}", f"# {slug}\n")
        watch(alice, page=f"main/{slug}")
        as_user(alice, "bob", f"main/{slug}", f"# {slug}\n\nOne.\n")
    seen = dict(kept(wiki_dir, "alice")["seen"])
    post = lambda path, *slugs: alice.post(path, data={"watched": list(slugs)}, headers=HOST).status_code
    assert post("/updates/read", "main/a") == 204
    assert bell(alice) == 1 and [title for title, _, _ in updates_rows(alice)] == ["b"]
    assert post("/updates/unread", "main/a") == 204
    assert bell(alice) == 2 and kept(wiki_dir, "alice")["seen"] == seen and "read" not in kept(wiki_dir, "alice")
    # All of them, and back; a page read by opening it is not made unread.
    assert post("/updates/read", "main/a", "main/b") == 204 and bell(alice) == 0
    assert post("/updates/unread", "main/a", "main/b") == 204 and bell(alice) == 2
    assert alice.get("/page/main/a", headers=HOST).status_code == 200 and bell(alice) == 1
    assert post("/updates/unread", "main/a") == 204 and bell(alice) == 1


@pytest.fixture()
def guided(alice, monkeypatch):
    """alice, in a wiki whose admin bob, who writes its guides, is too."""
    monkeypatch.setattr(settings, "USER_SETTINGS", {**settings.USER_SETTINGS, "bob": {"role": "admin"}})
    return alice


def guide_rows(client):
    """Updates' guides: a row's space, and what it sends of each page (Mark read)."""
    html = client.get("/updates", headers=HOST).get_data(as_text=True)
    return {space: re.findall(r'data-guide="([^"]*)"', row) for space, row in re.findall(
        r'<li class="updates-row updates-guide-row" data-kind="guide" data-slug="([^"]*)"(.*?)>Mark read</button>', html, re.S)}


def test_a_changed_guide_is_told_to_everyone_and_marked_read(guided, wiki_dir):
    """A guide someone else changed is on Updates without a watch, a row a
    space, and counts as one on the bell, not as a watched page; Mark read
    reads up to the change shown, Mark unread takes it back. A name or a
    commit that isn't the row's reads nothing, and is told nothing."""
    alice = guided
    as_user(alice, "bob", "main/wiki-guide", "# How we write\n\nOne.\n")
    html = alice.get("/updates", headers=HOST).get_data(as_text=True)
    assert "You're all caught up.</p>" in html and 'id="updates-clear" hidden' in html
    assert '<a class="updates-row-page" href="/page/main/wiki-guide">The wiki\'s guide</a> <span class="updates-row-what">was changed by <strong>bob</strong></span>' in html
    assert re.search(r'<section class="updates-section updates-guides"[^>]*aria-labelledby="updates-guides-h">', html)
    assert 'title="Mark every update as read">' in html and "Unwatch" not in html
    (first,), post = guide_rows(alice)[""], lambda path, *guides: alice.post(path, data={"guide": list(guides)}, headers=HOST).status_code
    assert bell(alice) == 1 and count(alice) == 0
    # In the main space's folders, a row of its own, its pages folded in it.
    for folder in ("one", "two"):
        as_user(alice, "bob", f"main/{folder}/AGENTS", f"# {folder}\n")
    html = alice.get("/updates?rows=1", headers=HOST).get_data(as_text=True)
    assert re.search(r"<details class=\"updates-guides-of\"><summary>[^<]*: 2 guides changed</summary>", html)
    assert bell(alice) == 2 and {space: len(pages) for space, pages in guide_rows(alice).items()} == {"": 1, "main": 2}
    # What isn't the row's changes nothing.
    sha = first.split("@")[0]
    for wrong in ("main/wiki-guide", "@main/wiki-guide", f"{'0' * 40}@main/wiki-guide", f"{sha}@main/one/AGENTS", f"{sha}@~/bob/home/AGENTS", f"{sha}@main/none"):
        assert post("/updates/read", wrong) == 204 and bell(alice) == 2, wrong
    assert post("/updates/read") == 400
    # A change made since the row was shown stays news.
    as_user(alice, "bob", "main/wiki-guide", "# How we write\n\nTwo.\n")
    assert post("/updates/read", first) == 204 and bell(alice) == 2
    (second,), folders = guide_rows(alice)[""], guide_rows(alice)["main"]
    assert second != first
    assert post("/updates/read", second, *folders) == 204 and bell(alice) == 0 and guide_rows(alice) == {}
    assert post("/updates/unread", *folders) == 204 and list(guide_rows(alice)) == ["main"] and bell(alice) == 1
    assert post("/updates/unread", second) == 204 and bell(alice) == 2
    # Opened, it is read.
    alice.get("/page/main/wiki-guide", headers=HOST)
    assert list(guide_rows(alice)) == ["main"] and bell(alice) == 1
    # A row sends its guides past those it lists too.
    for n in range(31):
        (wiki_dir / f"main/f{n:02}").mkdir()
        (wiki_dir / f"main/f{n:02}/AGENTS.md").write_text("# Guide\n")
    git(wiki_dir, "add", "-A")
    git(wiki_dir, "commit", "-qm", "Write many guides")
    assert "And 3 more<" in alice.get("/updates", headers=HOST).get_data(as_text=True)
    many = guide_rows(alice)["main"]
    assert len(many) == 33 and post("/updates/read", *many) == 204 and guide_rows(alice) == {} and bell(alice) == 0


def test_changes_mark_all_read_leaves_a_watched_guide(guided):
    """The button shows for the watched pages that are no guides, and reads
    those: a watched guide's news stays on Updates."""
    alice = guided
    for page in ("main/wiki-guide", "main/plan"):
        as_user(alice, "bob", page, "# Page\n")
        watch(alice, page=page)
    button = lambda: 'id="watch-read-btn"' in alice.get("/changes?watched=1", headers=HOST).get_data(as_text=True)
    as_user(alice, "bob", "main/wiki-guide", "# Page\n\nOne.\n")
    assert not button() and bell(alice) == 1 and count(alice) == 0
    as_user(alice, "bob", "main/plan", "# Page\n\nOne.\n")
    assert button() and bell(alice) == 2 and count(alice) == 1
    assert alice.post("/watch/read", data={}, headers=HOST).status_code == 303
    assert not button() and bell(alice) == 1 and count(alice) == 0 and list(guide_rows(alice)) == [""]
