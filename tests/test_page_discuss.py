"""Discussing a page (docs/spec/tasks.md, Discussing a page): a point on a
page is a task that links to it. The page's ⋯ menu has Discuss… for who can
make such a task and has someone to discuss with; the page lists its linked
tasks with how much was said on each, and opens them where the reader is;
and an assistant reading the page is told what is raised on it. The dialog
itself is the browser's: tests/e2e/test_discuss.py."""

import re

import pytest

from tests import said as say
from tests import layout
from tests import settings
from tests.conftest import bare, HOST, make_list, write_page

USERS = {name: (f"{name}-pw", f"{name}-token") for name in ("alice", "bob", "carol", "vera")}
USER_SETTINGS = {"alice": {"groups": "dev"}, "carol": {"groups": "dev"}, "vera": {"role": "viewer"}}


def login(client, name):
    assert client.post("/login", data={"username": name, "password": f"{name}-pw"}, headers=HOST).status_code == 302


@pytest.fixture()
def alice(client, wiki_dir, monkeypatch):
    """Signed in as alice, who is in the group dev with carol; bob is in no
    group and vera is a viewer. A shared page, a page of the group, a page
    of alice's own, and the shared list team."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", dict(USER_SETTINGS))
    write_page(wiki_dir, "main/garden", "# Garden\n\n## Beds\n\nSoil.\n\n## Paths\n\nGravel.\n")
    write_page(wiki_dir, layout.space("dev", "plan"), "# Plan\n\n## Goals\n\nShip.\n")
    write_page(wiki_dir, layout.own("alice", "diary"), "# Diary\n\nMine.\n")
    login(client, "alice")
    make_list(client, "team", headers=HOST)
    return client


def view(client, slug):
    resp = client.get(f"/page/{slug}", headers=HOST)
    assert resp.status_code == 200, slug
    return say.signs(resp.get_data(as_text=True))


def discuss_item(html):
    """The menu's Discuss… as (page, title, group, the page's space as a
    list's address names it), None without one."""
    m = re.search(r'<button type="button" role="menuitem" data-action="discuss" data-page="([^"]*)" '
                  r'data-title="([^"]*)" data-group="([^"]*)"(?: data-group-title="[^"]*")? data-list-home="([^"]*)">Discuss…</button>', html)
    return m and m.groups()


def new(client, **fields):
    resp = client.post("/api/tasks", json={"list": "team", **fields}, headers=HOST)
    assert resp.status_code == 201, resp.get_data(as_text=True)
    return resp.get_json()


def comment(client, task, text):
    assert client.post(f"/api/tasks/{task['id']}/comments", json={"text": text}, headers=HOST).status_code == 201


def linked(html, section_id='id="task-backlinks"'):
    """The items of the page's Linked tasks, as HTML."""
    if section_id not in html:
        return []
    return re.findall(r"<li>(.*?)</li>", html.split(section_id, 1)[1].split("</section>", 1)[0])


def tool(client, name, token="alice-token", **args):
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {token}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": name, "arguments": args}})
    result = resp.get_json()["result"]
    return result["content"][0]["text"], result["isError"]


# ── Discuss… in the page's menu ───────────────────────────────────────────────

def test_a_page_others_read_has_discuss_in_its_menu(alice):
    assert discuss_item(view(alice, "main/garden")) == ("main/garden", "Garden", "", "main")
    # A group's page names its group: the dialog says when a list is seen by
    # more people, offers its lists first and makes a new one there.
    assert discuss_item(view(alice, layout.space("dev", "plan"))) == (layout.space("dev", "plan"), "Plan", "dev", "dev")


def test_a_page_of_your_own_has_nobody_to_discuss_with(alice):
    assert discuss_item(view(alice, layout.own("alice", "diary"))) is None
    # Nor a note, which is yours alone.
    slug = alice.post("/api/notes", data={"title": "Idea"}, headers=HOST).get_json()["slug"]
    assert discuss_item(view(alice, slug)) is None


def test_a_viewer_makes_no_task_and_so_discusses_nothing(alice):
    login(alice, "vera")
    html = view(alice, "main/garden")
    assert discuss_item(html) is None and 'data-action="discuss"' not in html


# ── The page's linked tasks ───────────────────────────────────────────────────

def test_a_linked_task_says_how_much_was_said_and_opens_on_the_page(alice):
    point = new(alice, title="Is the soil still right?", description="[[garden#Beds]]\n\n> Soil.")
    quiet = new(alice, title="Rake [[garden]]")
    comment(alice, point, "It was changed in spring")
    comment(alice, point, "Then the page is wrong")
    html = view(alice, "main/garden")
    items = linked(html)
    said = next(i for i in items if "soil" in i)
    # Its id for the dialog on the page, its section, and the comments.
    assert f'data-task="{point["id"]}"' in said
    assert '<a class="task-bl-section" href="#beds">§ Beds</a>' in said
    assert '<span class="task-bl-comments" title="2 comments">[comments Comments] 2</span>' in said
    assert "task-bl-comments" not in next(i for i in items if "Rake" in i)
    assert f'data-task="{quiet["id"]}"' in next(i for i in items if "Rake" in i)
    # The right column's copy and the section's ☑ N say the same.
    assert linked(html, 'data-id="task-backlinks"') == items
    chip = html.split('<h2 id="beds">', 1)[1].split("</details>", 1)[0]
    assert "[tasks Linked tasks] 1" in chip and f'data-task="{point["id"]}"' in chip and 'title="2 comments">[comments Comments] 2</span>' in chip
    # One comment is one.
    comment(alice, quiet, "Done by Friday")
    assert 'title="1 comment">[comments Comments] 1</span>' in view(alice, "main/garden")


def test_a_viewers_linked_task_is_a_link_to_the_tasks(alice):
    point = new(alice, title="Is the soil still right? [[garden]]")
    login(alice, "vera")
    item, = linked(view(alice, "main/garden"))
    assert "data-task" not in item and f'href="/tasks?task={bare(point["id"])}' in item


def test_a_point_is_seen_by_who_sees_its_list_not_the_page(alice):
    # A point on the shared page, raised in the group's list: bob reads the page, not the point.
    resp = alice.post("/tasks/new-list", data={"name": "devs", "pin": "0", "for": "group:dev"}, headers=HOST)
    assert resp.status_code in (302, 303), resp.get_data(as_text=True)
    new(alice, list="dev/devs", title="Our take on the beds [[/main/garden#Beds]]")
    assert len(linked(view(alice, "main/garden"))) == 1
    login(alice, "bob")
    html = view(alice, "main/garden")
    assert linked(html) == [] and "Our take" not in html
    text, err = tool(alice, "read_page", token="bob-token", slug="main/garden")
    assert not err and "Our take" not in text and "Open tasks that link" not in text


# ── An assistant reading the page ─────────────────────────────────────────────

def test_read_page_says_what_is_raised_on_the_page(alice):
    point = new(alice, title="Is the soil still right?", description="[[garden#Beds]]")
    comment(alice, point, "It was changed in spring")
    new(alice, title="Rake [[garden]]")
    done = new(alice, title="Settled [[garden]]")
    assert alice.put(f"/api/tasks/{done['id']}", json={"completed": True}, headers=HOST).status_code == 200
    text, err = tool(alice, "read_page", slug="main/garden")
    assert not err
    raised = text.split("Open tasks that link to this page (points raised on it, not settled yet):\n", 1)[1].split("\n\n---", 1)[0]
    lines = raised.split("\n")
    assert len(lines) == 2 and "Settled" not in raised
    said = next(l for l in lines if "soil" in l)
    assert said.startswith(f"- [[task:{point['id'][:8]}]]: Is the soil still right? (open, on the section \"Beds\", 1 comment) ")
    assert f"/tasks?task={bare(point['id'])}" in said
    assert "(open) " in next(l for l in lines if "Rake" in l)
    # A section read alone still says what is raised on the page.
    text, err = tool(alice, "read_page", slug="main/garden", heading="Paths")
    assert not err and "Is the soil still right?" in text
    # A page nothing is raised on says nothing of it.
    text, err = tool(alice, "read_page", slug=layout.space("dev", "plan"))
    assert not err and "Open tasks that link" not in text


def test_read_page_lists_a_task_the_page_shows_once(alice, wiki_dir):
    point = new(alice, title="Is the soil still right? [[garden]]")
    write_page(wiki_dir, "main/garden", f"# Garden\n\nSee [[task:{point['id'][:8]}]].\n")
    text, err = tool(alice, "read_page", slug="main/garden")
    assert not err and "Tasks referenced on this page" in text and "Open tasks that link" not in text
