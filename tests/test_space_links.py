"""A save of a page in a space keeps its links as written (Links in
docs/spec/spaces.md): a bare link names a page of the page's own space
already, so neither the editor nor the assistant's write tools change one,
and one to a page not there leads to that space, never to a shared page."""

import re

import pytest

from tests import layout
from tests.conftest import HOST, sign_in
from tests.test_group_pages import mcp
from tests.test_group_pages import wiki  # noqa: F401  (the fixture)

DEV = layout.space("dev")
OWN = layout.own("alice")
TEXT = "# Notes\n\n[[idea]] [[plans]] [[/main/fresh]] [[Big Idea#Top|there]] `[[coded]]`\n"


def space_links_guides(client, who, slug):
    return re.findall(r"[\w/~-]+:[0-9a-f]{8}", mcp(client, who, "read_guides", slug=slug))


def space_links_missing(client, slug):
    """Where the links to pages not there on the page slug lead, by their text."""
    body = client.get(f"/page/{slug}", headers=HOST).get_data(as_text=True)
    return {text: href.split("?")[0] for href, text in re.findall(r'<a href="([^"]*)" class="wikilink wikilink-missing[^>]*>([^<]*)</a>', body)}


@pytest.mark.parametrize("folder", [DEV, OWN, layout.MAIN])
def test_the_editors_save_keeps_the_links_which_name_the_pages_space(client, wiki, folder):  # noqa: F811
    """plans is a page of main's alone: [[plans]] on another space's page
    is that space's own, not there yet, and leads nowhere else."""
    sign_in(client, "alice")
    slug = f"{folder}/notes"
    assert client.post(f"/api/save/{slug}", data={"done": "1", "content": TEXT}, headers=HOST).status_code == 200
    assert (wiki / f"{slug}.md").read_text() == TEXT
    leads = {"idea": f"/page/{folder}/idea", "there": f"/page/{folder}/big-idea", "/main/fresh": "/page/main/fresh"}
    if folder != layout.MAIN:
        leads["plans"] = f"/page/{folder}/plans"
    assert space_links_missing(client, slug) == leads
    assert not (wiki / f"{folder}/idea.md").exists()


def test_the_assistants_writes_keep_the_links(client, wiki):  # noqa: F811
    """write_page, edit_page, append_to_page and replace_in_pages write the
    links they are given, on a group's page and a private one."""
    slug, text = f"{DEV}/howto", "# How to\n\nold [[idea]] [[Big Idea#Top|there]]\n"
    guides = lambda: space_links_guides(client, "alice", slug)
    out = [mcp(client, "alice", "write_page", slug=slug, content=text, guides=guides()),
           mcp(client, "alice", "edit_page", slug=slug, old_string="[[idea]]", new_string="[[idea]] [[later]]", guides=guides()),
           mcp(client, "alice", "append_to_page", slug=slug, content="[[next]]", guides=guides()),
           mcp(client, "alice", "replace_in_pages", find="old", replace="[[older]]", under=DEV, dry_run=False, guides=guides())]
    assert (wiki / f"{slug}.md").read_text() == "# How to\n\n[[older]] [[idea]] [[later]] [[Big Idea#Top|there]]\n\n[[next]]\n", out
    out = mcp(client, "alice", "write_page", slug=f"{OWN}/mine", content="[[todo]]\n",
              guides=space_links_guides(client, "alice", f"{OWN}/mine"))
    assert (wiki / f"{OWN}/mine.md").read_text() == "[[todo]]\n", out
    sign_in(client, "alice")
    assert set(space_links_missing(client, slug).values()) == {f"/page/{DEV}/{name}" for name in ("older", "idea", "later", "big-idea", "next")}
    assert space_links_missing(client, f"{OWN}/mine") == {"todo": f"/page/{OWN}/todo"}
