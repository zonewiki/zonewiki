"""Where people find the guides (docs/spec/users.md, Finding a guide): the
user menu, a space's own folder view, the Admin page's Wiki tab and Manage…
on Spaces; each as a member, an owner, an admin who isn't in the space and,
on a public wiki, a visitor. A guide that can't be read is
go/internal/web/guidelinksweb_test.go's."""

import re
import shutil

import pytest

from tests import settings
from tests.conftest import HOST
from tests.test_guide_proposals import GUIDE, git, page, propose, sign_in
from tests.test_spaces_own import write_space

MENU = f'<a href="/page/{GUIDE}" role="menuitem" class="menu-guide">Wiki guide</a>'
SPACE = "how this space is kept"
WAITS = "An assistant proposed a change of a guide of this space"
OWNER, MEMBER, ADMIN = "bob", "carol", "alice"


@pytest.fixture()
def wiki(git_wiki_dir, monkeypatch):
    """garden is bob's, carol is in it, and alice, an admin, isn't."""
    monkeypatch.setattr(settings, "MCP_TOKEN", "")
    monkeypatch.setattr(settings, "USERS", {u: (f"{u}-pw", f"{u}-token") for u in (ADMIN, OWNER, MEMBER)})
    monkeypatch.setattr(settings, "USER_SETTINGS", {ADMIN: {"role": "admin"}})
    write_space(git_wiki_dir, "garden", "title = Garden beds\nmembers = bob:owns, carol\n")
    for slug, text in ((GUIDE, "# Guide\n\nWrite plumbly.\n"), ("main/index", "# Home\n"), ("garden/index", "# Garden\n")):
        (git_wiki_dir / f"{slug}.md").parent.mkdir(exist_ok=True)
        (git_wiki_dir / f"{slug}.md").write_text(text)
    git(git_wiki_dir, "add", "-A")
    git(git_wiki_dir, "commit", "-qm", "Write the guide")
    return git_wiki_dir


def row(body, name="garden"):
    """A space's row on Spaces."""
    return re.search(rf'<li data-space="{name}">(.*?)\n  </li>', body, re.S).group(1)


def test_the_menu_leads_every_user_to_the_wikis_guide(client, wiki):
    write_space(wiki, "main", "members = alice:owns\n")   # bob is outside the main space
    for who in (ADMIN, OWNER):
        sign_in(client, who)
        assert MENU in page(client, "/spaces")
        assert "plumbly" in page(client, f"/page/{GUIDE}")
    client.set_cookie("zone-sharing", "1")   # a name is no content: the line stays, as its neighbours
    assert MENU in page(client, "/spaces")
    client.delete_cookie("zone-sharing")
    (wiki / f"{GUIDE}.md").unlink()
    git(wiki, "commit", "-qam", "Delete the guide")
    assert "Wiki guide" not in page(client, "/spaces")


def test_a_visitor_is_led_to_no_guide(client, wiki, monkeypatch):
    monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": "view"})
    write_space(wiki, "main", "members = everyone\n")
    client.post("/logout", headers=HOST)
    for path in ("/page/main/index", "/folder/main"):
        body = page(client, path)
        assert "Wiki guide" not in body and "how this wiki is kept" not in body


def test_a_spaces_folder_leads_its_members_to_its_guide(client, wiki):
    sign_in(client, MEMBER)
    assert SPACE not in page(client, "/folder/garden")
    (wiki / "garden/AGENTS.md").write_text("# Beds\n")
    (wiki / "garden/beds").mkdir()
    (wiki / "garden/beds/CLAUDE.md").write_text("# Roses\n")
    line = f'Guide: <a href="/page/garden/AGENTS">{SPACE}</a>, for everyone who writes here and their assistants.'
    for who in (MEMBER, OWNER):
        sign_in(client, who)
        assert line in page(client, "/folder/garden")
        assert SPACE not in page(client, "/folder/garden/beds"), "only the space's own folder"
    client.set_cookie("zone-sharing", "1")
    assert SPACE not in page(client, "/folder/garden")
    client.delete_cookie("zone-sharing")
    (wiki / "garden/CLAUDE.md").write_text("# More\n")
    body = page(client, "/folder/garden")
    assert all(f'<a href="/page/garden/{name}">{name}</a>' in body for name in ("AGENTS", "CLAUDE"))
    assert f'<a href="/page/{GUIDE}">how this wiki is kept</a>' in page(client, "/folder/main")
    (wiki / f"~/{MEMBER}/home").mkdir(parents=True, exist_ok=True)
    (wiki / f"~/{MEMBER}/home/AGENTS.md").write_text("# Mine\n")
    sign_in(client, MEMBER)
    body = page(client, f"/folder/~/{MEMBER}/home")
    assert f'href="/page/~/{MEMBER}/home/AGENTS"' in body and SPACE not in body, "a private space's has no line"
    sign_in(client, ADMIN)
    assert "AGENTS" not in page(client, "/folder/garden", status=404)


def test_manage_offers_its_owners_the_guide(client, wiki):
    sign_in(client, OWNER)
    shown = row(page(client, "/spaces"))
    assert 'href="/edit/garden/AGENTS">Write one</a>' in shown and "for everyone who writes here" in shown
    page(client, "/edit/garden/AGENTS")
    sign_in(client, ADMIN)
    bare = row(page(client, "/spaces"))
    assert "Manage…" in bare and "guide" not in bare.lower()

    (wiki / "garden/CLAUDE.md").write_text("# Beds\n\nWrite plumbly.\n")
    (wiki / "garden/beds").mkdir()
    (wiki / "garden/beds/AGENTS.md").write_text("# Roses\n\nWrite plumbly.\n")
    sign_in(client, OWNER)
    shown = row(page(client, "/spaces"))
    assert 'href="/edit/garden/CLAUDE">Edit</a>' in shown and "Write one" not in shown and WAITS not in shown
    propose(client, slug="garden/beds/AGENTS", who=OWNER, old_string="plumbly", new_string="plainly")
    body = page(client, "/spaces")
    assert WAITS in row(body) and WAITS not in row(body, "main")
    client.set_cookie("zone-sharing", "1")
    assert "guide" not in row(page(client, "/spaces")).lower()
    client.delete_cookie("zone-sharing")
    for who in (MEMBER, ADMIN):
        sign_in(client, who)
        assert "guide" not in row(page(client, "/spaces")).lower()

    write_space(wiki, "garden", "title = Garden beds\nmembers = bob:owns, carol\narchived = yes\n")
    sign_in(client, OWNER)
    shown = row(page(client, "/spaces"))
    assert "Unarchive" in shown and "guide" not in shown.lower()


def test_the_main_spaces_row_tells_its_owners_of_a_folders_guide(client, wiki):
    """The guides at its top are the wiki's: no Edit here."""
    (wiki / "main/plans").mkdir()
    (wiki / "main/plans/AGENTS.md").write_text("# Plans\n\nWrite plumbly.\n")
    write_space(wiki, "main", "members = bob:owns, alice\n")
    sign_in(client, OWNER)
    propose(client, slug="main/plans/AGENTS", who=OWNER, old_string="plumbly", new_string="plainly")
    shown = row(page(client, "/spaces"), "main")
    assert WAITS in shown and "/edit/" not in shown and "<strong>Guide</strong>" not in shown
    sign_in(client, ADMIN)
    assert "guide" not in row(page(client, "/spaces"), "main").lower()
    assert "/guide-proposals" not in page(client, "/admin/wiki"), "the wiki's own has none"


def test_the_wiki_tab_edits_the_wikis_guide(client, wiki):
    sign_in(client, ADMIN)
    body = page(client, "/admin/wiki")
    assert "for everyone who writes here, and their assistants follow it" in body
    assert f'href="/edit/{GUIDE}">Edit</a>' in body and "/guide-proposals" not in body
    propose(client, old_string="plumbly", new_string="plainly")
    assert "An assistant proposed a change of this guide" in page(client, "/admin/wiki")
    client.set_cookie("zone-sharing", "1")
    assert "/guide-proposals" not in page(client, "/admin/wiki")
    client.delete_cookie("zone-sharing")
    (wiki / f"{GUIDE}.md").unlink()
    write = f'href="/edit/{GUIDE}">Write one</a>'
    assert write in page(client, "/admin/wiki")
    (wiki / "main/AGENTS.md").write_text("# Agents\n")   # a guide of the wiki's too, but not the one the menu leads to
    body = page(client, "/admin/wiki")
    assert 'href="/edit/main/AGENTS">Edit AGENTS</a>' in body and write in body
    (wiki / f"{GUIDE}.md").write_text("# Guide\n")
    body = page(client, "/admin/wiki")
    assert f'href="/edit/{GUIDE}">Edit wiki-guide</a>' in body and ">Edit AGENTS</a>" in body and "Write one" not in body


def test_proposals_that_cant_be_listed_are_said(client, wiki):
    """One that alone can't be read waits all the same."""
    kept = wiki / f".zone/guide-proposals/{OWNER}/garden/agents.json"
    kept.parent.mkdir(parents=True)
    kept.write_text("{")
    sign_in(client, OWNER)
    assert WAITS in row(page(client, "/spaces"))
    shutil.rmtree(wiki / ".zone/guide-proposals")
    (wiki / ".zone/guide-proposals").write_text("")
    sign_in(client, ADMIN)
    assert "Whether a proposed change of this guide waits couldn't be read" in page(client, "/admin/wiki")
    assert "couldn't be read" not in row(page(client, "/spaces"))
    sign_in(client, OWNER)
    assert "Whether a proposed change of a guide of this space waits couldn't be read" in row(page(client, "/spaces"))
