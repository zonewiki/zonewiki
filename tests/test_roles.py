"""Viewers (role = viewer, docs/spec/users.md, Viewers): carol reads
everything shared and changes nothing, not even a private page or note of
her own. Every write route and MCP write tool is probed as carol: no file
may change, nor any commit be made (test_every_write_route_is_probed fails
for a new write route without a probe, as test_places.py does for
reads)."""

import html
import json
import re
import subprocess
import time
from io import BytesIO
from pathlib import Path

import pytest

from tests import layout
from tests import settings
from tests.asked import AskedWiki, ask_all
from tests.conftest import bare, HOST, notes_zip, sign_in, tick_fields, write_page

REPO = Path(__file__).resolve().parent.parent
USERS = {"alice": ("alice-pw", "alice-token"), "carol": ("carol-pw", "carol-token")}
READ_ONLY = "You can read this wiki but not change it"
IDS: dict[str, str] = {}   # the wiki fixture's task ids and note


def mcp(client, tool, token="carol-token", **args):
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {token}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}})
    return "".join(c["text"] for c in resp.get_json()["result"]["content"])


def git(wiki, *args):
    return subprocess.run(["git", *args], cwd=wiki, capture_output=True, text=True, check=True,
                          env=settings.GIT_ENV).stdout


@pytest.fixture()
def wiki(client, git_wiki_dir, monkeypatch):
    """A shared page with a checkbox, an uncommitted shared change, shared
    tasks in the shared list team (open with a comment, completed), a note,
    a private task of carol's in a list of hers and one in her Inbox, from
    when she was an editor; signed in as carol, a viewer."""
    return make_wiki(client, git_wiki_dir, monkeypatch, {"carol": {"role": "viewer"}})


# How carol, an editor, is in the main space when she isn't a viewer: she
# reads it through everyone:reads, or reads it so and writes through the
# group crew, which she is in (the highest role wins).
AS_MEMBER = {
    "reads": ("members = everyone:reads, admins:owns\n", {}),
    "reads-and-writes": ("members = everyone:reads, admins:owns, @crew:writes\n", {"carol": {"groups": "crew"}}),
}


@pytest.fixture()
def member(request, client, git_wiki_dir, monkeypatch):
    """The same wiki, carol an editor in the main space as AS_MEMBER says
    (request.param); signed in as carol."""
    members, user = AS_MEMBER[request.param]
    return make_wiki(client, git_wiki_dir, monkeypatch, user, members)


def make_wiki(client, git_wiki_dir, monkeypatch, carol, main=None):
    """The wiki fixture's wiki, with carol's settings carol in the end, and
    the main space's file main from the start where it is given."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
    monkeypatch.setattr(settings, "ENV", {**settings.ENV, "ZONE_SHARE_LINKS": "on"})   # or the routes that make and revoke them aren't there
    wiki = git_wiki_dir
    if main:
        (wiki / layout.member_list("main")).parent.mkdir(parents=True, exist_ok=True)
        (wiki / layout.member_list("main")).write_text(main)
    write_page(wiki, "main/plans", "# Plans\n\n- [ ] one\n\nshared words\n")
    write_page(wiki, "main/folder/a", "# A\n")
    git(wiki / layout.MAIN, "add", "-A")
    git(wiki / layout.MAIN, "commit", "-qm", "Plans")
    sign_in(client, "alice")
    assert client.post("/tasks/new-list", data={"name": "team"}, headers=HOST).status_code == 302
    task = client.post("/api/tasks", json={"title": "Shared task", "list": "team", "tags": ["work"]}, headers=HOST).get_json()
    assert task["private"] is False        # a task without a list would be alice's own
    client.post(f"/api/tasks/{task['id']}/comments", json={"text": "hi"}, headers=HOST)
    done = client.post("/api/tasks", json={"title": "Done task", "list": "team"}, headers=HOST).get_json()
    client.put(f"/api/tasks/{done['id']}", json={"completed": True}, headers=HOST)
    comment = client.get("/api/tasks", headers=HOST).get_json()
    comment = next(t for t in comment if t["id"] == task["id"])["comments"][0]["id"]
    assert client.post("/spaces/main/links", data={"target": "main/plans", "days": "7"}, headers=HOST).status_code == 200
    [share] = json.loads((wiki / ".zone/share-links").read_text())
    sign_in(client, "carol")
    note = client.post("/api/notes", data={"title": "Carols"}, headers=HOST).get_json()["slug"]
    client.post("/tasks/new-list", data={"name": "carols-own", "private": "1"}, headers=HOST)
    mine = client.post("/api/tasks", json={"title": "Mine", "list": "private/carols-own"}, headers=HOST).get_json()
    inbox = client.post("/api/tasks", json={"title": "Captured"}, headers=HOST).get_json()
    assert inbox["private"] is True and "list" not in inbox
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}, **carol})
    sign_in(client, "carol")
    write_page(wiki, "main/plans", "# Plans\n\n- [ ] one\n\nshared words, uncommitted\n")
    IDS.clear()
    IDS.update({"task": bare(task["id"]), "done": bare(done["id"]), "comment": comment, "note": note, "mine": bare(mine["id"]),
                "inbox": bare(inbox["id"]), "share": share["id"]})
    return wiki


def shared_state(wiki):
    """Every file of the wiki, hers too, but git's and Zonewiki's state, of
    which the share links alone: they open pages to anyone."""
    return {p.relative_to(wiki).as_posix(): p.read_bytes() for p in wiki.rglob("*")
            if p.is_file() and ".git" not in p.relative_to(wiki).parts and (p.relative_to(wiki).as_posix() == ".zone/share-links" or not p.relative_to(wiki).as_posix().startswith(".zone/"))}


def fill(value, wiki):
    if isinstance(value, str):
        return value.format(**IDS)
    if isinstance(value, dict):
        return {k: fill(v, wiki) for k, v in value.items()}
    if isinstance(value, list):
        return [fill(v, wiki) for v in value]
    return value


# A set of tabs (POST /api/tasks/settings with tabs): the default a view
# that saved none shows, and one to save.
DEFAULT_TABS = [{"name": "Open", "open": "1"}]
FIRST_MINE_TABS = [{"name": "Open", "open": "1"}, {"name": "Today", "filter": "by:today"}]   # a new user's My tasks
TABS = [{"name": "Open", "open": "1"}, {"name": "Soon", "filter": "by:+2 #work", "sort": "due"}]
TAB_BODIES = {
    "mine": {"mine": True, "was_tabs": FIRST_MINE_TABS, "tabs": TABS},
    "inbox": {"inbox": True, "was_tabs": DEFAULT_TABS, "tabs": TABS},
    "own": {"all": True, "own": True, "was_tabs": [], "tabs": TABS[1:]},
    "everyone's": {"all": True, "was_tabs": DEFAULT_TABS, "tabs": TABS},
}


# Route, method, path, request: carol on what is shared.
WRITES = [
    ("POST /api/save/{slug...}", "POST", "/api/save/main/plans", {"data": {"content": "# Carol\n"}}),
    # Notes who edits the page (in memory, told to its other editors), or drops that note (leaving=1).
    ("POST /api/page-hash/{slug...}", "POST", "/api/page-hash/main/plans", {}),
    ("POST /api/page-hash/{slug...}", "POST", "/api/page-hash/main/plans?leaving=1", {}),
    ("POST /new", "POST", "/new", {"data": {"slug": "main/carols-shared"}}),
    ("POST /relink", "POST", "/relink", {"data": {"slug": "main/garden", "on": "main/plans", "target": "main/x/garden"}}),
    ("POST /rename/{slug...}", "POST", "/rename/main/plans", {"data": {"new_name": "main/renamed"}}),
    ("POST /rename/{slug...}", "POST", "/rename/main/plans", {"data": {"new_name": layout.own("carol", "plans")}}),
    ("POST /move-folder/{path...}", "POST", "/move-folder/main/folder", {"data": {"space": layout.MAIN, "path": "carols"}}),
    ("POST /move-folder/{path...}", "POST", "/move-folder/main/folder", {"data": {"space": layout.own("carol"), "path": "folder"}}),
    ("POST /delete/{slug...}", "POST", "/delete/main/plans", {}),
    ("POST /restore/{rest...}", "POST", "/restore/main/plans/HEAD", {}),
    ("POST /restore-deleted/{rest...}", "POST", "/restore-deleted/main/plans/HEAD", {}),
    ("POST /changes/undo", "POST", "/changes/undo?sha=abcdef1", {}),
    ("POST /guide-proposals/confirm", "POST", "/guide-proposals/confirm", {"data": {"id": "none"}}),
    ("POST /guide-proposals/dismiss", "POST", "/guide-proposals/dismiss", {"data": {"who": "alice", "page": "main/wiki-guide"}}),
    ("POST /promote/{slug...}", "POST", "/promote/{note}", {"data": {"folder": layout.MAIN, "name": "carols"}}),
    ("POST /promote/{slug...}", "POST", "/promote/{note}", {"data": {"folder": "main/folder", "name": "carols"}}),
    ("POST /append/{slug...}", "POST", "/append/{note}", {"data": {"page": "main/plans", "heading": "Carol's"}}),
    ("POST /api/toggle-checkbox/{slug...}", "POST", "/api/toggle-checkbox/main/plans", {"data": tick_fields("- [ ] one")}),
    ("POST /api/commit-file", "POST", "/api/commit-file", {"json": {"filepath": "main/plans.md"}}),
    ("POST /api/commit-all", "POST", "/api/commit-all", {}),
    ("POST /api/upload", "POST", "/api/upload", {"data": lambda: {"file": (BytesIO(b"c"), "c.png"), "page": "main/plans"}}),
    ("POST /api/upload", "POST", "/api/upload", {"data": lambda: {"file": (BytesIO(b"c"), "c.png")}}),
    ("POST /tasks/rename", "POST", "/tasks/rename", {"data": {"tag": "work", "new_name": "job"}}),
    ("POST /tasks/new-list", "POST", "/tasks/new-list", {"data": {"name": "carols", "id": ""}}),
    ("POST /tasks/new-list", "POST", "/tasks/new-list", {"data": {"name": "carols", "private": "1"}}),
    ("POST /api/tasks/lists", "POST", "/api/tasks/lists", {"json": {"name": "carols"}}),
    ("POST /api/tasks/lists", "POST", "/api/tasks/lists", {"json": {"name": "carols", "private": True}}),
    ("POST /tasks/rename-list", "POST", "/tasks/rename-list", {"data": {"list": "team", "new_name": "carols-team"}}),
    ("POST /tasks/rename-list", "POST", "/tasks/rename-list", {"data": {"list": "private/carols-own", "new_name": "hers"}}),
    ("POST /tasks/delete-list", "POST", "/tasks/delete-list", {"data": {"list": "team", "to": ""}}),
    ("POST /tasks/delete-list", "POST", "/tasks/delete-list", {"data": {"list": "private/carols-own", "to": "", "confirm": "general#0"}}),
    ("POST /tasks/share-list", "POST", "/tasks/share-list", {"data": {"list": "private/carols-own"}}),
    ("POST /tasks/list-for", "POST", "/tasks/list-for", {"data": {"list": "team", "for": "carol"}}),
    ("POST /tasks/pin-list", "POST", "/tasks/pin-list", {"data": {"list": "team", "pin": "1"}}),
    ("POST /tasks/pin-list", "POST", "/tasks/pin-list", {"data": {"list": "mine"}}),
    ("POST /tasks/pin-order", "POST", "/tasks/pin-order", {"data": {"list": "team"}}),
    ("POST /tasks/mine-unassigned", "POST", "/tasks/mine-unassigned", {"data": {"list": "team", "show": "1"}}),
    ("POST /tasks/follow-list", "POST", "/tasks/follow-list", {"data": {"list": "team", "follow": "1"}}),
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings", {"json": {"list": "team", "set": {"keep": "1"}}}),
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings", {"json": {"all": True, "was": "", "set": {"view": "open"}}}),
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings", {"json": {"page": "main/plans", "index": 0, "was": "", "set": {"view": "open"}}}),
    # A set of tabs: My tasks', the Inbox's (and its settings), her own of All tasks, everyone's of All tasks (TAB_BODIES), a list's shared set, her own of it.
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings", {"json": {"mine": True, "was_tabs": DEFAULT_TABS, "tabs": TABS}}),
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings", {"json": {"inbox": True, "was_tabs": DEFAULT_TABS, "tabs": TABS}}),
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings", {"json": {"inbox": True, "was": "", "set": {"view": "open"}}}),
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings", {"json": {"all": True, "own": True, "was_tabs": [], "tabs": TABS[1:]}}),
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings", {"json": {"all": True, "was_tabs": DEFAULT_TABS, "tabs": TABS}}),
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings", {"json": {"list": "team", "was_tabs": DEFAULT_TABS, "tabs": TABS}}),
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings", {"json": {"list": "team", "own": True, "was_tabs": [], "tabs": TABS[1:]}}),
    ("POST /api/tasks", "POST", "/api/tasks", {"json": {"title": "Carol's", "list": "team"}}),
    ("PUT /api/tasks/{id}", "PUT", "/api/tasks/{task}", {"json": {"list": "team"}}),
    ("PUT /api/tasks/{id}", "PUT", "/api/tasks/{task}", {"json": {"title": "Carol was here"}}),
    ("PUT /api/tasks/{id}", "PUT", "/api/tasks/{task}", {"json": {"completed": True}}),
    ("PUT /api/tasks/{id}", "PUT", "/api/tasks/{done}", {"json": {"completed": False}}),
    ("DELETE /api/tasks/{id}", "DELETE", "/api/tasks/{task}", {}),
    ("POST /api/tasks/{id}/toggle-check", "POST", "/api/tasks/{task}/toggle-check", {"json": tick_fields("- [ ] any", True)}),
    ("POST /api/tasks/{id}/comments", "POST", "/api/tasks/{task}/comments", {"json": {"text": "Carol's"}}),
    ("PUT /api/tasks/{id}/comments/{cid}", "PUT", "/api/tasks/{task}/comments/{comment}", {"json": {"text": "C"}}),
    ("DELETE /api/tasks/{id}/comments/{cid}", "DELETE", "/api/tasks/{task}/comments/{comment}", {}),
    ("POST /api/tasks/batch-complete", "POST", "/api/tasks/batch-complete", {"json": {"ids": ["{task}"]}}),
    ("POST /api/tasks/batch-delete", "POST", "/api/tasks/batch-delete", {"json": {"ids": ["{task}", "{done}"]}}),
    ("POST /api/tasks/batch-tag", "POST", "/api/tasks/batch-tag", {"json": {"ids": ["{task}"], "add": ["c"]}}),
    ("POST /api/tasks/batch-update", "POST", "/api/tasks/batch-update", {"json": {"tasks": [{"id": "{task}", "title": "C"}]}}),
    ("POST /api/tasks/reorder", "POST", "/api/tasks/reorder", {"json": {"mine": True, "moves": [{"id": "{task}", "after": "", "before": ""}]}}),
    ("POST /api/tasks/reorder", "POST", "/api/tasks/reorder", {"json": {"moves": [{"id": "{task}", "after": "", "before": ""}]}}),
    ("PUT /api/tasks/{id}", "PUT", "/api/tasks/{task}", {"json": {"position": "top"}}),
    ("PUT /api/tasks/{id}", "PUT", "/api/tasks/{task}", {"json": {"follow": True}}),     # its followers are in the list's file
    ("POST /api/tasks/import", "POST", "/api/tasks/import", {"json": {"file": {"tasks": [{"title": "Imported"}]}}}),
    ("POST /import", "POST", "/import", {"data": lambda: {"file": (BytesIO(notes_zip()), "vault.zip")}}),
    ("POST /import", "POST", "/import", {"data": lambda: {"file": (BytesIO(notes_zip()), "vault.zip"), "for": "private"}}),
    ("POST /import/apply", "POST", "/import/apply", {"data": {"id": "0" * 32}}),
    ("POST /import/cancel", "POST", "/import/cancel", {"data": {"id": "0" * 32}}),
    ("POST /example-pages", "POST", "/example-pages", {}),
    # Her own things, from when she was an editor, and new ones: refused too.
    ("POST /api/notes", "POST", "/api/notes", {"data": {"title": "New note"}}),
    ("POST /new", "POST", "/new", {"data": {"slug": "diary", "private": "1"}}),
    ("POST /api/save/{slug...}", "POST", "/api/save/{note}", {"data": {"content": "# Mine\n"}}),
    ("POST /delete/{slug...}", "POST", "/delete/{note}", {}),
    ("POST /api/tasks", "POST", "/api/tasks", {"json": {"title": "Mine too", "list": "private/carols-own"}}),
    ("PUT /api/tasks/{id}", "PUT", "/api/tasks/{mine}", {"json": {"list": "team", "confirm": "team#0"}}),
    ("PUT /api/tasks/{id}", "PUT", "/api/tasks/{mine}", {"json": {"completed": True}}),
    ("PUT /api/tasks/{id}", "PUT", "/api/tasks/{mine}", {"json": {"list": ""}}),
    # Her Inbox: no new task into it, and the one there stays as it is.
    ("POST /api/tasks", "POST", "/api/tasks", {"json": {"title": "A capture"}}),
    ("POST /api/tasks", "POST", "/api/tasks", {"json": {"title": "A capture", "list": "inbox"}}),
    ("PUT /api/tasks/{id}", "PUT", "/api/tasks/{inbox}", {"json": {"title": "Carol was here"}}),
    ("PUT /api/tasks/{id}", "PUT", "/api/tasks/{inbox}", {"json": {"list": "team", "confirm": "team#0"}}),
    ("PUT /api/tasks/{id}", "PUT", "/api/tasks/{inbox}", {"json": {"list": "private/carols-own"}}),
    ("DELETE /api/tasks/{id}", "DELETE", "/api/tasks/{inbox}", {}),
    ("POST /tasks/delete-list", "POST", "/tasks/delete-list", {"data": {"list": "private/carols-own", "to": ""}}),
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings", {"json": {"list": "private/carols-own", "set": {"home": "off"}}}),
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings", {"json": {"list": "team", "set": {"home": "off"}}}),
    ("POST /api/tasks/import", "POST", "/api/tasks/import", {"json": {"file": {"tasks": [{"title": "Imported"}]}, "list": "inbox"}}),
    ("POST /api/upload", "POST", "/api/upload", {"data": lambda: {"file": (BytesIO(b"c"), "c.png"), "page": "{note}"}}),
    ("POST /admin/users/{name}/role", "POST", "/admin/users/carol/role", {"data": {"role": "admin"}}),
    ("POST /admin/users/{name}/groups", "POST", "/admin/users/carol/groups", {"data": {"groups": "dev", "was": "crew -"}}),
    ("POST /admin/wiki/timezone", "POST", "/admin/wiki/timezone", {"data": {"timezone": "Europe/Vienna"}}),
    ("POST /admin/wiki/listed-spaces", "POST", "/admin/wiki/listed-spaces", {"data": {}}),
    ("POST /admin/wiki/editor", "POST", "/admin/wiki/editor", {"data": {"editor": "visual"}}),
    # Her own choice of editor, but a viewer edits nothing, so keeps none (viewerGate).
    ("POST /api/editor-choice", "POST", "/api/editor-choice", {"data": {"editor": "visual"}}),
    ("POST /groups/includes", "POST", "/groups/includes", {"data": {"group": "product", "includes": "crew", "new": "1"}}),
    ("POST /admin/users/invite", "POST", "/admin/users/invite", {"data": {"name": "dave", "role": "admin"}}),
    ("POST /groups", "POST", "/groups", {"data": {"name": "carols", "people": "alice"}}),
    ("POST /groups/{group}/people", "POST", "/groups/dev/people", {"data": {"people": "carol", "owners": "carol", "id": "", "was": "", "was-owners": ""}}),
    ("POST /groups/{group}/rename", "POST", "/groups/dev/rename", {"data": {"name": "carols", "id": ""}}),
    ("POST /groups/{group}/leave", "POST", "/groups/dev/leave", {}),
    ("POST /groups/{group}/remove", "POST", "/groups/dev/remove", {"data": {"id": ""}}),
    # A space: a viewer makes none; one she owns is test_spaces_own.py's (a viewer who owns changes nothing).
    ("POST /spaces", "POST", "/spaces", {"data": {"name": "carols", "members": "alice"}}),
    ("POST /spaces/{space}/members", "POST", "/spaces/carols/members", {"data": {"members": "carol:owns", "was": "carol:owns"}}),
    ("POST /spaces/{space}/title", "POST", "/spaces/carols/title", {"data": {"title": "Carol's"}}),
    ("POST /spaces/{space}/listed", "POST", "/spaces/carols/listed", {"data": {"listed": "yes"}}),
    ("POST /spaces/{space}/archive", "POST", "/spaces/carols/archive", {"data": {"archived": "yes"}}),
    # A share link shows a page to anyone: who writes there alone makes one, and she revokes none she didn't make.
    ("POST /spaces/{space}/links", "POST", "/spaces/main/links", {"data": {"target": "main/plans", "days": "7"}}),
    ("POST /spaces/{space}/links", "POST", "/spaces/main/links", {"data": {"target": "main/folder", "folder": "1", "days": "7"}}),
    ("POST /spaces/{space}/links/{id}/revoke", "POST", "/spaces/main/links/{share}/revoke", {}),
    ("POST /spaces/{space}/leave", "POST", "/spaces/carols/leave", {}),
    ("POST /spaces/{space}/end", "POST", "/spaces/carols/end", {"data": {"confirmed": "x"}}),
    ("POST /spaces/{space}/restore", "POST", "/spaces/carols/restore", {}),
    ("POST /spaces/{space}/delete", "POST", "/spaces/carols/delete", {"data": {"confirmed": "x", "typed": "carols"}}),
    # A private space: a viewer makes none (Only me), so has none to title or remove.
    ("POST /spaces", "POST", "/spaces", {"data": {"for": "me", "name": "carols"}}),
    ("POST /spaces/private/{space}/title", "POST", "/spaces/private/carols/title", {"data": {"title": "Carol's"}}),
    ("POST /spaces/private/{space}/title", "POST", "/spaces/private/home/title", {"data": {"title": "Carol's"}}),
    ("POST /spaces/private/{user}/{space}/end", "POST", "/spaces/private/carol/carols/end", {"data": {"confirmed": "x"}}),
    ("POST /spaces/private/{user}/{space}/restore", "POST", "/spaces/private/carol/carols/restore", {"data": {"confirmed": "x"}}),
    ("POST /spaces/private/{user}/{space}/delete", "POST", "/spaces/private/carol/carols/delete", {"data": {"confirmed": "x", "typed": "carols"}}),
    ("POST /spaces/private/{user}/delete", "POST", "/spaces/private/carol/delete", {"data": {"confirmed": "x", "typed": "carol"}}),
]

# Writes that change nothing shared, or are someone else's to check.
EXEMPT = {
    "/mcp",                                             # its tools: MCP_WRITES
    "POST /git/{repo...}",                              # a clone's pack request, a read with a token (go/internal/web/gitweb_test.go)
    "POST /login", "POST /logout", "POST /welcome/{token}",
    "POST /setup",                                      # only before the wiki is named (test_setup.py)
    "POST /signup",                                     # signed out only: a viewer is sent home (test_signup.py)
    "POST /password/forgot",                            # signed out only: a viewer is sent home (test_forgot.py)
    "POST /api/preview", "POST /api/render-notes",      # render only
    "POST /assistant/token", "POST /assistant/revoke",  # their own MCP token (test_assistant.py)
    "POST /password",                                   # their own password (test_password.py)
    "POST /email", "POST /email/resend", "POST /email/confirm/{token}",   # their own mail address (test_email.py)
    "POST /appearance",                                 # light or dark, a cookie of their browser (go/internal/web/appearance_test.go)
    "POST /api/report",                                 # a mail to who runs the wiki, a viewer's too: nothing of the wiki (test_report.py)
    "POST /notifications",                              # which mail they want, beside their watches: nothing of the wiki (test_email.py)
    "POST /api/pin-space", "POST /api/pin-space-order",                              # the spaces pinned to their sidebar, beside their watches: nothing of the wiki (go/internal/web/spacepins_test.go)
    "POST /updates/read", "POST /updates/unread",       # the mentions of them read, and unread again, beside their watches: nothing of the wiki (test_page_mentions.py)
    "POST /watch", "POST /watch/read",                  # what they watch and have seen of it: theirs, nothing of the wiki (test_watch.py)
    "POST /tell/{slug...}",                             # telling others who read a page: their watch files, nothing of the wiki (test_tell.py)
    "POST /spaces/{space}/ask",                         # telling a listed space's owners who asks: their watch files, nothing of the wiki (test_spaces_ask.py)
    # OAuth (test_oauth.py): a connection of their own, read-only as their token; a client's calls carry no session;
    # what one of theirs may see, never to read and change (TestChange)
    "POST /oauth/authorize", "POST /oauth/token", "POST /oauth/register", "POST /assistant/connections/{id}/revoke",
    "POST /oauth/revoke",
    "POST /assistant/connections/{id}/change",
    # admins only (test_admin.py); two are probed above
    "POST /admin/users/{name}/disable", "POST /admin/users/{name}/enable", "POST /admin/users/{name}/remove",
    "POST /admin/users/{name}/reset", "POST /admin/users/{name}/revoke", "POST /admin/users/{name}/email",
}


class CarolsWiki(AskedWiki):
    """The wiki of make_wiki asked by carol, signed in or through her
    assistant: a viewer (member None), who changes nothing of it, or a
    member of the main space (AS_MEMBER), whose own folder is hers to
    change."""

    def __init__(self, member, client, path, monkeypatch):
        self.member = member
        members, user = AS_MEMBER[member] if member else (None, {"carol": {"role": "viewer"}})
        super().__init__(client, make_wiki(client, path, monkeypatch, user, members))

    def kept(self):
        """The files and every space's HEAD (not_hers for a member), but
        the empty repository of a space of her own a probe makes."""
        state = shared_state(self.wiki)
        heads = roles_heads(self.wiki, layout.own("carol") if self.member else None)
        kept = {**(not_hers(state) if self.member else state), **{f"HEAD of {repo}": head for repo, head in heads.items()}}
        return {k: v for k, v in kept.items() if k not in SPACES_SHE_MAKES}

    def open(self, method, path, kwargs):
        return super().open(method, fill(path, self.wiki), {k: v if callable(v) else fill(v, self.wiki) for k, v in kwargs.items()})

    def ask(self, tool, args):
        return mcp(self.client, tool, **fill(args, self.wiki))

    def check_targets(self):
        """The shared page, its change not committed, the shared tasks and
        the comment are there, carol's own too unless the last probe
        changed them, and she still reads the page."""
        assert "main/plans.md" in shared_state(self.wiki) and "plans.md" in git(self.wiki / layout.MAIN, "diff", "--name-only")
        there = "\n".join([*shared_state(self.wiki), *(data.decode(errors="replace") for data in shared_state(self.wiki).values())])
        lost = [name for name, id in IDS.items() if id not in there and (name in ("task", "done", "comment") or self.as_built())]
        assert not lost, f"lost: {lost}"
        resp = self.open("GET", "/page/main/plans", {})
        assert resp.status_code == 200 and "shared words, uncommitted" in resp.data.decode(), resp.status
        assert "shared words, uncommitted" in self.ask("read_page", {"slug": "main/plans"})


def ask_carol(member, table, tmp_path, probe_one, may_change=False, part=slice(None)):
    """Asks every probe of WRITES or MCP_WRITES, or a part of them (IN_FOUR),
    of a CarolsWiki (ask_all)."""
    probes = [(f"{' '.join(probe[-3:-1])} {i}", probe[-3:]) for i, probe in enumerate(table)][part]
    ask_all(probes, lambda *at: CarolsWiki(member, *at), tmp_path, probe_one, may_change)


# Every fourth probe of a table, from each of its first four: a test whose
# probes mostly land makes a wiki for nearly each, more than one test, on
# one worker, should.
IN_FOUR = pytest.mark.parametrize("part", [slice(n, None, 4) for n in range(4)], ids=[f"part{n}" for n in range(1, 5)])


def test_a_viewer_changes_nothing_shared(tmp_path):
    def changes_nothing(at, method, path, kwargs):
        resp = at.open(method, path, kwargs)
        assert resp.status_code in (403, 404), resp.data.decode()[:300]
        at.check_unchanged(resp.data.decode()[:300])
    ask_carol(None, WRITES, tmp_path, changes_nothing)


# Tool, arguments: the same through carol's assistant.
MCP_WRITES = [
    ("write_page", {"slug": "main/plans", "content": "# Carol\n", "overwrite": True}),
    ("write_page", {"slug": "main/carols-shared", "content": "# Carol\n"}),
    ("edit_page", {"slug": "main/plans", "old_string": "shared words", "new_string": "carol"}),
    ("append_to_page", {"slug": "main/plans", "content": "Carol was here"}),
    ("replace_in_pages", {"find": "shared", "replace": "carol", "dry_run": False}),
    ("rename_page", {"slug": "main/plans", "new_slug": "main/renamed"}),
    ("rename_page", {"slug": "main/folder/", "new_slug": "main/moved"}),
    ("delete_page", {"slug": "main/plans"}),
    ("restore_page", {"slug": "main/plans", "version": "HEAD"}),
    ("undo_changes", {"versions": "abcdef1"}),
    ("file_note", {"slug": "{note}", "name": "carols"}),
    ("file_note", {"slug": "{note}", "page": "main/plans"}),
    ("rename_task_tag", {"tag": "work", "new_tag": "job"}),
    ("create_task", {"title": "Carol's", "list": "team"}),
    ("create_task_list", {"name": "carols"}),
    ("create_task_list", {"name": "carols", "space": "private"}),
    ("rename_task_list", {"list": "team", "new_name": "carols"}),
    ("update_task", {"id": "{task}", "list": "team"}),
    ("update_task", {"id": "{task}", "title": "Carol was here"}),
    ("update_task", {"id": "{task}", "status": "wont_do"}),
    ("update_task", {"id": "{done}", "status": "open", "comment": "Carol's"}),
    ("update_task", {"ids": ["{task}"], "add_tags": ["c"]}),
    ("update_task", {"id": "{task}", "position": "top"}),
    ("update_task", {"ids": ["{task}"], "position": "bottom"}),
    ("update_task", {"id": "{task}", "follow": True}),
    ("create_task", {"title": "Carol's", "list": "team", "position": "top"}),
    ("write_page", {"slug": layout.own("carol", "x"), "content": "# X\n"}),
    ("write_page", {"note": True, "slug": "Mine", "content": "Mine\n"}),
    ("create_task", {"title": "Mine", "list": "private/carols-own"}),
    ("update_task", {"id": "{mine}", "list": "team", "confirm": "team#0"}),
    ("update_task", {"id": "{mine}", "status": "done"}),
    ("update_task", {"id": "{mine}", "list": ""}),
    ("create_task", {"title": "A capture"}),
    ("create_task", {"title": "A capture", "list": "inbox"}),
    ("create_task", {"title": "For alice", "assignee": "alice"}),
    ("update_task", {"id": "{inbox}", "title": "Carol was here"}),
    ("update_task", {"id": "{inbox}", "list": "team", "confirm": "team#0"}),
    ("upload_file", {"filename": "carols.txt", "text": "Carol was here"}),
    ("watch_page", {"slug": "main/plans"}),      # nothing of the wiki, but a connection that changes nothing doesn't change this either
    ("tell", {"slug": "main/plans", "to": ["alice"]}),   # nor tells anyone
]


def test_a_viewers_assistant_changes_nothing_shared(tmp_path):
    def changes_nothing(at, tool, args):
        text = at.ask(tool, args)
        assert READ_ONLY in text, text
        at.check_unchanged(text)
    ask_carol(None, MCP_WRITES, tmp_path, changes_nothing)


# ── One who reads the main space, and one who writes there through a group ──

READS_ALONE = "you read it alone"     # what a refusal says to who reads a space alone


# What POST /spaces makes for her, her own from the start: no page in it.
SPACES_SHE_MAKES = {part.format(space) for space in (layout.space("carols"), "~/carol/carols")
                    for part in ("HEAD of {}", "{}/.gitignore")}


def not_hers(state):
    """The wiki's files but carol's own folder: what she reads alone."""
    return {path: data for path, data in state.items() if not path.startswith(layout.own("carol", ""))}


def roles_heads(wiki, but=None):
    """Every space's repository but the folder but, with its HEAD (None
    while it has no commit): where a write lands, in whichever space."""
    heads = {}
    for dot in wiki.rglob(".git"):
        repo = dot.parent
        rel = repo.relative_to(wiki).as_posix()
        if repo == wiki or rel == but:
            continue
        done = subprocess.run(["git", "rev-parse", "--verify", "-q", "HEAD"], cwd=repo, capture_output=True,
                              text=True, env=settings.GIT_ENV)
        heads[rel] = done.stdout.strip() or None
    return heads


def shared_commits(wiki, heads):
    """The repositories but carol's own whose HEAD moved since heads, or that
    are new: a commit outside her own folder, in any space."""
    return sorted(rel for rel, head in roles_heads(wiki, layout.own("carol")).items() if heads.get(rel, "new") != head)


def test_who_reads_the_main_space_changes_nothing_of_it(tmp_path):
    """Every write a viewer is refused, by carol who reads the main space
    through everyone:reads: nothing outside her own folder changes, and
    nothing there is committed (what is hers alone she still writes)."""
    def changes_nothing(at, method, path, kwargs):
        resp = at.open(method, path, kwargs)
        assert resp.status_code < 500, resp.data.decode()[:300]
        at.check_unchanged(resp.data.decode()[:300])
    ask_carol("reads", WRITES, tmp_path, changes_nothing)


def test_the_assistant_of_who_reads_the_main_space_changes_nothing_of_it(tmp_path):
    def changes_nothing(at, tool, args):
        at.check_unchanged(at.ask(tool, args))
    ask_carol("reads", MCP_WRITES, tmp_path, changes_nothing)


@IN_FOUR
def test_who_also_writes_through_a_group_is_never_held_to_reading(tmp_path, part):
    """The same writes by carol who reads the main space and writes there
    through crew: the highest role wins, so no answer refuses her as one
    who reads it alone (what refuses her does so for its own reasons)."""
    def not_held(at, method, path, kwargs):
        resp = at.open(method, path, kwargs)
        assert READS_ALONE not in resp.data.decode(), resp.data.decode()[:300]
    ask_carol("reads-and-writes", WRITES, tmp_path, not_held, may_change=True, part=part)


@IN_FOUR
def test_the_assistant_of_who_also_writes_through_a_group_is_never_held_to_reading(tmp_path, part):
    def not_held(at, tool, args):
        text = at.ask(tool, args)
        assert READS_ALONE not in text, text
    ask_carol("reads-and-writes", MCP_WRITES, tmp_path, not_held, may_change=True, part=part)


@pytest.mark.parametrize("member", ["reads"], indirect=True)
def test_who_reads_the_main_space_reads_it_and_is_told_why_not(client, member):
    """carol, who reads the main space, sees its pages and tasks; a write
    there is refused as one who reads it alone, to her and her assistant."""
    assert "shared words" in client.get("/page/main/plans", headers=HOST).data.decode()
    assert any(bare(t["id"]) == IDS["task"] for t in client.get("/api/tasks", headers=HOST).get_json())
    resp = client.post("/api/save/main/plans", data={"content": "# C\n"}, headers=HOST)
    assert resp.status_code == 403 and READS_ALONE in resp.data.decode()
    assert READS_ALONE in mcp(client, "update_task", id=IDS["task"], title="C")


@pytest.mark.parametrize("member", ["reads"], indirect=True)
def test_who_reads_the_main_space_follows_pins_watches_and_is_told(client, member):
    """What is a reader's own: following a list, pinning it, watching a
    page (their files in .zone/watch/ and their settings), and being told of
    a page or mentioned on one, with pins in her own folder; none of it
    changes the space's files."""
    wiki = member
    before, heads = not_hers(shared_state(wiki)), roles_heads(wiki, layout.own("carol"))
    assert client.post("/tasks/follow-list", data={"list": "team", "follow": "1"}, headers=HOST).status_code < 400
    assert client.post("/tasks/pin-list", data={"list": "team", "pin": "1"}, headers=HOST).status_code == 302
    assert client.post("/watch", data={"page": "main/plans", "on": "1", "back": ""}, headers=HOST).status_code < 400
    kept = json.loads((wiki / ".zone/watch/carol.json").read_text())
    assert "team" in json.dumps(kept.get("lists")) and "plans" in json.dumps(kept.get("watch")), kept
    assert not_hers(shared_state(wiki)) == before and shared_commits(wiki, heads) == []
    sign_in(client, "alice")
    assert client.post("/tell/main/plans", data={"user": "carol"}, headers=HOST).headers["Location"] == "/page/main/plans?told=carol"
    client.post("/api/save/main/handbook", data={"done": "1", "content": "# Handbook\n\n@carol, see this.\n"}, headers=HOST)
    assert set(json.loads((wiki / ".zone/watch/carol.json").read_text())["mentions"]) == {"main/plans", "main/handbook"}


@pytest.mark.parametrize("member", ["reads", "reads-and-writes"], indirect=True)
def test_the_task_app_knows_the_lists_she_only_reads(request, client, member):
    """The task app's lists (data-lists) mark the shared list team as one
    carol reads alone where she reads the main space, so it offers its
    tasks to read; not where she also writes through a group, and never
    her own list."""
    page = client.get("/tasks", headers=HOST).get_data(as_text=True)
    lists = {c["ref"]: c for c in json.loads(html.unescape(re.search(r'data-lists="([^"]*)"', page).group(1)))}
    assert lists["team"].get("reads", False) is (request.node.callspec.params["member"] == "reads")
    assert "reads" not in lists["private/carols-own"]


@pytest.mark.parametrize("member", ["reads", "reads-and-writes"], indirect=True)
def test_her_assistant_is_pointed_only_to_lists_she_writes_in(request, client, member):
    """A task for alice without a list: carol's assistant is told to pass a
    shared list, team only where she writes in it, and where she writes in
    no shared list it is told so, not that the wiki has none."""
    out = mcp(client, "create_task", title="For alice", assignee="alice")
    if request.node.callspec.params["member"] == "reads":
        assert "team" not in out and "has none" not in out and "none the user writes in" in out, out
    else:
        assert "Pass list: team" in out, out


@pytest.mark.parametrize("member", ["reads-and-writes"], indirect=True)
def test_who_also_writes_through_a_group_writes(client, member):
    assert client.post("/api/save/main/plans", data={"content": "# Carol\n"}, headers=HOST).status_code == 200
    assert "Carol was here" in client.put(f"/api/tasks/{IDS['task']}", json={"title": "Carol was here"}, headers=HOST).get_data(as_text=True)
    mcp(client, "append_to_page", slug="main/plans", content="Carol again")
    assert (member / "main/plans.md").read_text() == "# Carol\n\nCarol again\n"


@pytest.mark.parametrize("member", ["reads-and-writes"], indirect=True)
def test_an_upload_ticket_asks_her_role_again_when_spent(client, member):
    """A ticket upload_file handed carol while she wrote through crew is
    spent as she is in the space then: made to only read since, it uploads
    nothing."""
    text = mcp(client, "upload_file", filename="late.txt", page="main/plans")
    ticket = re.search(r"Bearer (upload-[0-9a-f]{64})", text)[1]
    (member / layout.member_list("main")).write_text(AS_MEMBER["reads"][0])
    end = time.monotonic() + 5   # the list is taken up at most once a second
    while client.post("/api/save/main/plans", data={"content": "# Probe\n"}, headers=HOST).status_code == 200:
        assert time.monotonic() < end
        time.sleep(0.2)
    client.post("/logout", headers=HOST)
    resp = client.post("/api/upload", data={"file": (BytesIO(b"late"), "late.txt")}, content_type="multipart/form-data",
                       headers={**HOST, "Authorization": f"Bearer {ticket}"})
    assert resp.status_code == 403, resp.data
    assert not (member / layout.uploads(layout.MAIN, "late.txt")).exists()


@pytest.mark.guard
def test_every_write_route_is_probed():
    source = "".join(p.read_text() for p in (REPO / "go" / "internal" / "web").glob("*.go") if not p.name.endswith("_test.go"))
    routes = {r for r in re.findall(r'HandleFunc\("([^"]+)"', source)
              if not r.startswith(("GET ", "HEAD "))}
    covered = {w[0] for w in WRITES} | EXEMPT
    assert routes - covered == set(), "write routes neither probed nor exempt"
    assert covered - routes == set(), "probes of routes that don't exist"


@pytest.mark.guard
def test_every_write_tool_is_probed():
    tools = {t["name"] for t in json.loads((REPO / "go/internal/mcp/mcp_tools.json").read_text())}
    reads = {"search_wiki", "search_tasks", "grep_wiki", "read_page", "list_pages", "check_links", "list_tags",
             "history", "zone_help", "read_guides", "read_file"}
    assert tools - reads - {t for t, _ in MCP_WRITES} == set(), "write tools not probed"


def test_a_viewers_token_uploads_nothing_and_reads_files(client, wiki):
    """The file routes with her MCP token (docs/spec/mcp.md, Files): reading yes, uploading no."""
    from io import BytesIO
    token = {**HOST, "Authorization": "Bearer carol-token"}
    before = shared_state(wiki)
    resp = client.post("/api/upload", data={"file": (BytesIO(b"x"), "carols.txt")},
                       content_type="multipart/form-data", headers=token)
    assert resp.status_code == 403 and shared_state(wiki) == before
    (wiki / layout.uploads()).mkdir(exist_ok=True)
    (wiki / layout.uploads(layout.MAIN, "seen.txt")).write_text("shared words")
    assert client.get(layout.upload_url(layout.MAIN, "seen.txt"), headers=token).data == b"shared words"
    assert "shared words" in mcp(client, "read_file", url=layout.upload_url(layout.MAIN, "seen.txt"))


class TestWhatTheyAreTold:

    def test_a_shared_page_says_read_only(self, client, wiki):
        resp = client.post("/api/save/main/plans", data={"content": "# C\n"}, headers=HOST)
        assert resp.status_code == 403 and READ_ONLY in resp.data.decode()
        assert client.post("/tasks/rename", data={"tag": "work", "new_name": "x"}, headers=HOST).status_code == 403

    def test_a_shared_task_says_read_only(self, client, wiki):
        resp = client.put(f"/api/tasks/{IDS['task']}", json={"title": "C"}, headers=HOST)
        assert resp.status_code == 403 and READ_ONLY in resp.data.decode()

    def test_the_assistant_is_told_too(self, client, wiki):
        assert READ_ONLY in mcp(client, "write_page", slug="main/plans", content="# C\n", overwrite=True)
        assert READ_ONLY in mcp(client, "update_task", id=IDS["task"], title="C")

    def test_the_refusal_tells_nothing_of_another_users_folder(self, client, wiki):
        """The gate refuses before the route looks: alice's folder answers as anywhere."""
        a = client.post(f"/api/save/{layout.own('alice', 'x')}", data={"content": "# C\n"}, headers=HOST)
        b = client.post("/api/save/main/nothing-here", data={"content": "# C\n"}, headers=HOST)
        assert (a.status_code, a.data) == (b.status_code, b.data) == (403, b.data)
        assert client.get(f"/page/{layout.own('alice', 'x')}", headers=HOST).status_code == 404

    def test_she_reads_everything_shared(self, client, wiki):
        assert "shared words" in client.get("/page/main/plans", headers=HOST).data.decode()
        assert any(bare(t["id"]) == IDS["task"] for t in client.get("/api/tasks", headers=HOST).get_json())

    def test_her_assistant_reads_a_deleted_pages_history(self, client, wiki):
        """Reading a page's history, or the guides for a page not yet
        written, asks only that she sees it, not that she may write it."""
        git(wiki / layout.MAIN, "rm", "-q", "folder/a.md")
        git(wiki / layout.MAIN, "commit", "-qm", "Delete main/folder/a")
        text = mcp(client, "history", slug="main/folder/a")
        assert "Versions of main/folder/a (deleted" in text and "Delete main/folder/a" in text
        assert mcp(client, "read_guides", slug="main/folder/new-page").startswith("No guides apply to main/folder/new-page")
        assert "only your own folder" in mcp(client, "history", slug=layout.own("alice", "x"))

    def test_she_has_no_inbox_to_fill(self, client, wiki):
        """A viewer makes no task, so the switcher offers her no Inbox, nor
        My tasks; what she captured as an editor is still hers, in All
        tasks (list=mine is All tasks to her)."""
        page = client.get("/tasks", headers=HOST).data.decode()
        assert 'data-place="mine"' not in page and 'data-place="inbox"' not in page
        assert "<h1>Inbox" not in client.get("/tasks?list=inbox", headers=HOST).data.decode()
        mine = {t["id"] for t in client.get("/api/tasks/export?list=mine", headers=HOST).get_json()["tasks"]}
        assert {IDS["inbox"], IDS["mine"], IDS["task"]} <= mine
        sign_in(client, "alice")
        page = client.get("/tasks", headers=HOST).data.decode()
        assert 'data-place="inbox"' in page and "Captured" not in page


    def test_all_tasks_wherever_my_tasks_would_be(self, client, wiki):
        """She has no My tasks: every Tasks link goes to All tasks,
        list=mine is All tasks; a remembered view naming My tasks or a list
        she doesn't see (alice's private one) opens All tasks too, and
        nothing of that list is shown."""
        sign_in(client, "alice")
        assert client.post("/tasks/new-list", data={"name": "alices-secret", "private": "1"}, headers=HOST).status_code == 302
        assert client.post("/api/tasks", json={"title": "Secret plan", "list": "private/alices-secret"}, headers=HOST).status_code in (200, 201)
        assert "Secret plan" in client.get("/tasks", headers=HOST).get_data(as_text=True)   # what she would see
        sign_in(client, "carol")
        links = lambda body: re.findall(r'<a href="([^"]*)" class="(?:action-module )?module-link" data-module="tasks"', body)
        for place in ("", "mine", "list:alice/alices-secret", "list:private/alices-secret", "list:alices-secret"):
            if place:
                client.set_cookie("zone-tasks-place", place)
            body = client.get("/page/main/plans", headers=HOST).get_data(as_text=True)
            assert links(body) and set(links(body)) == {"/tasks"}, (place, links(body))
            page = client.get("/tasks", headers=HOST).get_data(as_text=True)
            assert "alices-secret" not in page and "Secret plan" not in page, place
        resp = client.get("/tasks?list=mine&view=open", headers=HOST)
        assert resp.status_code == 302 and resp.headers["Location"] == "/tasks?view=open"


class TestTheInterface:

    def test_a_page_offers_nothing_to_change(self, client, wiki):
        body = client.get("/page/main/plans", headers=HOST).data.decode()
        assert 'class="page-col read-only"' in body and 'href="/edit/main/plans"' not in body
        assert 'data-action="rename"' not in body and 'data-action="delete"' not in body
        assert client.get("/edit/main/plans", headers=HOST).status_code == 403
        assert client.get("/edit/main/new-page", headers=HOST).status_code == 403

    def test_nothing_to_make(self, client, wiki):
        body = client.get("/page/main/plans", headers=HOST).data.decode()
        assert 'data-viewer="1"' in body
        assert 'data-module="private"' not in body and 'data-module="notes"' not in body
        assert client.get("/private", headers=HOST).status_code == 404

    def test_her_assistant_isnt_offered_the_writing_tools(self, client, wiki):
        resp = client.post("/mcp", headers={**HOST, "Authorization": "Bearer carol-token"},
                           json={"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
        names = {t["name"] for t in resp.get_json()["result"]["tools"]}
        assert "read_page" in names and "search_wiki" in names
        assert not names & {"write_page", "edit_page", "create_task", "update_task", "file_note"}

    def test_she_exports_what_she_sees_and_nothing_else(self, client, wiki):
        # The ⋯ menu of a list, for Export tasks: not New list…, a pin,
        # Import… or the pills' order, which write.
        html = client.get("/tasks?list=team", headers=HOST).data.decode()
        assert 'class="btn page-menu-btn"' in html and 'data-tasks-action="export"' in html and 'id="task-more-btn"' in html
        for writes in ('id="list-new-btn"', 'id="task-settings-modal"', "data-reorder", 'data-writes="1"',
                       'id="task-import-modal"', "data-settings-"):
            assert writes not in html, writes
        write_page(wiki, "main/team-page", "# Team\n\n[[tasks: list=team]]\n")
        html = client.get("/page/main/team-page", headers=HOST).data.decode()
        assert 'id="task-more-btn"' in html and 'data-writes="1"' not in html and "task-import" not in html
        out = client.get("/api/tasks/export?list=team", headers=HOST)
        assert out.status_code == 200 and {t["title"] for t in out.get_json()["tasks"]} == {"Shared task", "Done task"}
        # A name no list has: nothing to export, no menu.
        assert "page-menu-btn" not in client.get("/tasks?list=nolist", headers=HOST).data.decode()

    def test_an_editor_sees_it_all(self, client, wiki):
        sign_in(client, "alice")
        body = client.get("/page/main/plans", headers=HOST).data.decode()
        assert "read-only" not in body and 'href="/edit/main/plans"' in body and "data-viewer" not in body


# ── Guides are an admin's to change, or the main space's owners' ─────────────

ADMINS_ONLY = "Only an admin of this wiki can change this page"
MAIN_OWNERS = "Only an owner of the space Wiki can change this page"   # a guide of the main space's folders


def refused_as(slug):
    """What a change to the guide slug is refused with: the wiki's guide is
    an admin's, a folder's guide in the main space its owners' (admins:owns)."""
    return ADMINS_ONLY if slug == "main/wiki-guide" else MAIN_OWNERS
GUIDE_USERS = {"alice": ("alice-pw", "alice-token"), "bob": ("bob-pw", "bob-token")}
GUIDES = ["main/wiki-guide", "main/tickets/AGENTS", "main/tickets/deep/claude"]


@pytest.fixture()
def guides(client, git_wiki_dir, monkeypatch):
    """The wiki's guide, a folder's (a line of which names a page there), a
    deeper one, and one in bob's private folder; alice an
    admin, bob an editor, signed in."""
    monkeypatch.setattr(settings, "USERS", dict(GUIDE_USERS))
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"role": "admin"}})
    wiki = git_wiki_dir
    for slug, text in {"main/wiki-guide": "# Guide\n\nkeep it short\n", "main/plans": "# Plans\n\nkeep it short\n",
                       "main/tickets/AGENTS": "# Tickets\n\n@t1.md\n\nkeep it short\n",
                       "main/tickets/t1": "# T1\n\nkeep it short\n",
                       "main/tickets/deep/claude": "# Deep\n", layout.own("bob", "AGENTS"): "# Bob's own\n"}.items():
        write_page(wiki, slug, text)
    git(wiki / layout.MAIN, "add", "-A")
    git(wiki / layout.MAIN, "commit", "-qm", "Guides")
    git(wiki / layout.own("bob"), "add", "-A")
    git(wiki / layout.own("bob"), "commit", "-qm", "Guides")
    client.post("/login", data={"username": "bob", "password": "bob-pw"}, headers=HOST)
    return wiki


class TestGuidesAreAnAdmins:
    """Every user's assistant follows the guides, so only an
    admin writes the wiki's guide, and only the main space's owners (the
    admins, by its first list) a guide of its folders (GuideRefused in
    go/internal/access/guidepages.go)."""

    @pytest.mark.parametrize("slug", GUIDES)
    def test_an_editor_changes_no_guide(self, client, guides, slug):
        before = shared_state(guides)
        for path, data in [(f"/api/save/{slug}", {"content": "# Mine\n"}),
                           (f"/delete/{slug}", {}), (f"/rename/{slug}", {"new_name": "main/elsewhere"}),
                           (f"/api/toggle-checkbox/{slug}", tick_fields("- [ ] any"))]:
            resp = client.post(path, data=data, headers=HOST)
            assert resp.status_code == 403 and refused_as(slug) in resp.data.decode(), path
        assert client.get(f"/edit/{slug}", headers=HOST).status_code == 403
        body = client.get(f"/page/{slug}", headers=HOST).data.decode()
        assert 'class="page-col read-only"' in body and f'href="/edit/{slug}"' not in body
        for tool, args in [("write_page", {"slug": slug, "content": "# Mine\n", "overwrite": True}),
                           ("edit_page", {"slug": slug, "old_string": "keep it short", "new_string": "mine"}),
                           ("append_to_page", {"slug": slug, "content": "mine"}), ("delete_page", {"slug": slug}),
                           ("rename_page", {"slug": slug, "new_slug": "main/elsewhere"})]:
            assert refused_as(slug) in mcp(client, tool, token="bob-token", **args), tool
        assert shared_state(guides) == before

    def test_an_editor_makes_no_guide(self, client, guides):
        before = shared_state(guides)
        for slug in ("main/notes/AGENTS", "main/notes/claude"):
            assert client.post(f"/api/save/{slug}", data={"content": "# Mine\n"}, headers=HOST).status_code == 403
            assert client.get(f"/edit/{slug}", headers=HOST).status_code == 403
            assert MAIN_OWNERS in mcp(client, "write_page", token="bob-token", slug=slug, content="# Mine\n")
        resp = client.post("/rename/main/plans", data={"new_name": "main/notes/agents"}, headers=HOST)
        assert resp.status_code == 403 and (guides / "main/plans.md").exists()
        assert MAIN_OWNERS in mcp(client, "rename_page", token="bob-token", slug="main/tickets/t1", new_slug="main/tickets/claude")
        # A folder with a guide in it moves with an admin only.
        mcp(client, "rename_page", token="bob-token", slug="main/tickets/", new_slug="main/issues/")
        assert shared_state(guides) == before

    def test_a_replace_across_pages_leaves_the_guides(self, client, guides):
        args = dict(token="bob-token", find="keep it short", replace="write a lot", dry_run=False)
        refusal = mcp(client, "replace_in_pages", **args)   # the guides first: their ids
        ids = json.loads(re.search(r"guides set to (\[.*?\])", refusal).group(1))
        out = mcp(client, "replace_in_pages", guides=ids, **args)
        assert "plans" in out and "tickets/t1" in out
        for slug in GUIDES[:2]:
            assert "keep it short" in (guides / f"{slug}.md").read_text(), slug
        assert "write a lot" in (guides / "main/plans.md").read_text()

    def test_an_editor_writes_the_other_pages_and_their_own_guide(self, client, guides):
        assert client.post("/api/save/main/tickets/t1", data={"content": "# T1\n\nmine\n"}, headers=HOST).status_code == 200
        assert client.post(f"/api/save/{layout.own('bob', 'AGENTS')}", data={"content": "# Mine\n"}, headers=HOST).status_code == 200
        assert (guides / layout.own("bob", "AGENTS.md")).read_text() == "# Mine\n"

    def test_an_editor_commits_no_guide(self, client, guides):
        """A commit puts a page's text in the history under a name: a guide
        changed on disk is an admin's to commit, by Commit and by Commit all."""
        (guides / "main/wiki-guide.md").write_text("# Guide\n\nchanged by hand\n")
        (guides / "main/tickets/t1.md").write_text("# T1\n\nchanged by hand too\n")
        resp = client.post("/api/commit-file", json={"filepath": "main/wiki-guide.md"}, headers=HOST)
        assert resp.status_code == 403 and "admin" in resp.get_json()["error"]
        assert client.post("/api/commit-all", headers=HOST).get_json()["files"] == ["main/tickets/t1.md"]
        assert "wiki-guide.md" in git(guides / layout.MAIN, "status", "--porcelain")
        client.post("/logout", headers=HOST)
        client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST)
        assert client.post("/api/commit-file", json={"filepath": "main/wiki-guide.md"}, headers=HOST).status_code == 200
        assert git(guides / layout.MAIN, "status", "--porcelain") == ""

    def test_an_admin_writes_them(self, client, guides):
        login_as = lambda name: client.post("/login", data={"username": name, "password": f"{name}-pw"}, headers=HOST)
        client.post("/logout", headers=HOST)
        login_as("alice")
        assert client.post("/api/save/main/wiki-guide", data={"content": "# Guide\n\nnew\n"}, headers=HOST).status_code == 200
        assert client.post("/api/save/main/tickets/later", data={"content": "# Later\n"}, headers=HOST).status_code == 200
        assert "read-only" not in client.get("/page/main/wiki-guide", headers=HOST).data.decode()
        out = mcp(client, "edit_page", token="alice-token", slug="main/tickets/style", old_text="keep it short", new_text="x")
        assert ADMINS_ONLY not in out and MAIN_OWNERS not in out

@pytest.mark.parametrize("member", ["reads"], indirect=True)
def test_who_reads_the_main_space_marks_a_task_seen_in_her_own_file(client, member):
    """carol follows team, which she reads alone; alice adds a task to it,
    news for carol. Opening it (markSeen: PUT seen) is hers to do: her look
    is kept in her own file (.zone/seen/carol.json), the news is gone, and
    no file of the space changes nor is anything committed."""
    wiki = member
    assert client.post("/tasks/follow-list", data={"list": "team", "follow": "1"}, headers=HOST).status_code < 400
    sign_in(client, "alice")
    added = client.post("/api/tasks", json={"title": "Added", "list": "team"}, headers=HOST).get_json()
    sign_in(client, "carol")
    before, heads = not_hers(shared_state(wiki)), roles_heads(wiki, layout.own("carol"))
    resp = client.put(f"/api/tasks/{added['id']}", json={"seen": True}, headers=HOST)
    assert resp.status_code == 200, resp.data
    assert bare(added["id"]) in json.loads((wiki / ".zone/seen/carol.json").read_text())
    assert any(e["event"] == "seen" and e["by"] == "carol" for e in resp.get_json()["history"])
    assert not_hers(shared_state(wiki)) == before and shared_commits(wiki, heads) == []


@pytest.mark.parametrize("member", ["reads-and-writes"], indirect=True)
@pytest.mark.parametrize("who,body,status", [
    ("alice", "mine", 200), ("alice", "own", 200), ("alice", "everyone's", 200),   # an owner of the main space
    ("alice", "inbox", 200), ("carol", "inbox", 200),   # the Inbox's are one's own, as My tasks'
    ("carol", "mine", 200), ("carol", "own", 200), ("carol", "everyone's", 403),  # who writes there, no owner
])
def test_who_saves_which_tabs(client, member, who, body, status):
    """A set of tabs is saved through the settings route (POST
    /api/tasks/settings with tabs): My tasks' and one's own of All tasks by
    their user, into their registry; everyone's of All tasks by the main
    space's owners alone. A save from a page that showed another set is a
    conflict, a body that mixes tabs with set is refused, and neither
    writes. (Who else is refused: test_a_viewer_changes_nothing_shared, an
    outsider in test_places.py, the rest in content's Go tests.)"""
    sign_in(client, who)
    shared = layout.lists_file()
    own = layout.lists_file(layout.own(who))
    resp = client.post("/api/tasks/settings", json=TAB_BODIES[body], headers=HOST)
    assert resp.status_code == status, resp.get_json()
    path = member / (shared if body == "everyone's" else own)
    if status == 200:
        assert '"name": "Soon"' in path.read_text()
        before = path.read_text()
        resp = client.post("/api/tasks/settings", json=TAB_BODIES[body], headers=HOST)
        assert resp.status_code == 409 and resp.get_json()["tabs_changed"] and "tabs were changed" in resp.get_json()["error"] and path.read_text() == before
    before = shared_state(member)
    resp = client.post("/api/tasks/settings", json={**TAB_BODIES[body], "set": {"keep": "1"}}, headers=HOST)
    assert resp.status_code == 400 and shared_state(member) == before


def test_own_tabs_of_a_list_never_replace_a_hand_edited_list_tabs(client, wiki):
    """alice's own tabs of the list team go into her registry's list_tabs,
    under its address; once a hand edit made list_tabs no object, a save is
    refused (503) and leaves the file and the history as they are."""
    sign_in(client, "alice")
    body = {"list": "team", "own": True, "was_tabs": [], "tabs": TABS[1:]}
    resp = client.post("/api/tasks/settings", json=body, headers=HOST)
    assert resp.status_code == 200, resp.get_json()
    path = wiki / layout.lists_file(layout.own("alice"))
    registry = json.loads(path.read_text())
    assert registry["list_tabs"] == {"team": TABS[1:]}
    registry["list_tabs"] = "x"
    path.write_text(json.dumps(registry))
    before, head = path.read_text(), git(wiki / layout.own("alice"), "rev-parse", "HEAD")
    resp = client.post("/api/tasks/settings", json={**body, "was_tabs": TABS[1:], "tabs": []}, headers=HOST)
    assert resp.status_code == 503, resp.get_json()
    assert path.read_text() == before and git(wiki / layout.own("alice"), "rev-parse", "HEAD") == head
