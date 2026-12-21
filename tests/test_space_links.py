"""A save of a page in a space points its bare links to missing pages
into that space (Links in docs/spec/spaces.md): through the editor and
through the assistant's write tools; a link to a page there, one from the
top ([[/x]]), one in code and every link of a shared page stay."""

import re

import pytest

from tests import layout
from tests.conftest import HOST
from tests.test_group_pages import mcp, sign_in
from tests.test_group_pages import wiki  # noqa: F401  (the fixture)

DEV = layout.space("dev")
OWN = layout.own("alice")
TEXT = "# Notes\n\n[[idea]] [[plans]] [[/fresh]] [[Big Idea#Top|there]] `[[coded]]`\n"


def space_links_want(folder):
    """TEXT as a save on a page in folder writes it."""
    return (f"# Notes\n\n[[{folder}/idea|idea]] [[plans]] [[/fresh]] [[{folder}/big-idea#Top|there]]"
            " `[[coded]]`\n")


def space_links_guides(client, who, slug):
    return re.findall(r"[\w/~-]+:[0-9a-f]{8}", mcp(client, who, "read_guides", slug=slug))


@pytest.mark.parametrize("folder", [DEV, OWN])
def test_the_editors_save_points_links_into_the_pages_space(client, wiki, folder):  # noqa: F811
    sign_in(client, "alice")
    slug = f"{folder}/notes"
    assert client.post(f"/edit/{slug}", data={"content": TEXT}, headers=HOST).status_code == 302
    assert (wiki / f"{slug}.md").read_text() == space_links_want(folder)
    assert not (wiki / f"{folder}/idea.md").exists()


def test_a_shared_pages_save_keeps_its_links(client, wiki):  # noqa: F811
    sign_in(client, "alice")
    assert client.post("/edit/main/shared-notes", data={"content": TEXT}, headers=HOST).status_code == 302
    assert (wiki / layout.MAIN / "shared-notes.md").read_text() == TEXT


def test_the_assistants_writes_point_links_into_the_pages_space(client, wiki):  # noqa: F811
    slug = f"{DEV}/howto"
    out = mcp(client, "alice", "write_page", slug=slug, content=TEXT, guides=space_links_guides(client, "alice", slug))
    assert (wiki / f"{slug}.md").read_text() == space_links_want(DEV), out
    assert f"point into their page's space: {DEV}/idea, {DEV}/big-idea" in out
    out = mcp(client, "alice", "edit_page", slug=slug, old_string="[[plans]]", new_string="[[plans]] [[later]]",
              guides=space_links_guides(client, "alice", slug))
    assert f"[[{DEV}/later|later]]" in (wiki / f"{slug}.md").read_text(), out
    assert f"point into their page's space: {DEV}/later" in out
    out = mcp(client, "alice", "write_page", slug=f"{OWN}/mine", content="[[todo]]\n",
              guides=space_links_guides(client, "alice", f"{OWN}/mine"))
    assert (wiki / f"{OWN}/mine.md").read_text() == f"[[{OWN}/todo|todo]]\n", out


def test_append_and_replace_say_what_they_pointed(client, wiki):  # noqa: F811
    slug = f"{DEV}/howto"
    (wiki / f"{slug}.md").write_text("# How to\n\nold\n")
    out = mcp(client, "alice", "append_to_page", slug=slug, content="[[next]]",
              guides=space_links_guides(client, "alice", slug))
    assert f"[[{DEV}/next|next]]" in (wiki / f"{slug}.md").read_text(), out
    assert f"point into their page's space: {DEV}/next" in out
    out = mcp(client, "alice", "replace_in_pages", find="old", replace="[[later]]", under=DEV, dry_run=False,
              guides=space_links_guides(client, "alice", slug))
    assert f"[[{DEV}/later|later]]" in (wiki / f"{slug}.md").read_text(), out
    assert f"point into their page's space: {DEV}/later" in out
