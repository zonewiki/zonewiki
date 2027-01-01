"""Nothing of a place leaks to who is outside it (docs/spec/users.md,
Private pages, Group pages): a wiki keeps a secret word in one place, a
user's private folder or a group's folder, and whoever is outside that
place, signed in or through their MCP token, must not see a word of it
anywhere, nor change it.

The probes are one set of tables (READS, WRITES, MCP_READS, MCP_WRITES),
written at alice's private folder, and one set of tests, which ask them of
every place in PLACES as each of its outsiders: alice's private place, a
group's folder, a made space, the main space narrowed and off, and the main
space through a connection of its member that wasn't given it. A place says where it is,
who is outside it, how the probes are aimed at it, and what else an answer
must not hold there: a further kind of place is one more description, not
one more copy of the tests.

Every route Zonewiki registers is either probed here or listed as exempt
(test_every_route_is_covered), and every MCP tool
(test_every_tool_is_covered), so a new one gets checked too, in every
place. tests/test_narrowed.py asks the tools' probes once more, as the
place's own user through a connection that wasn't given it."""

import copy
import difflib
import json
import re
from datetime import date
from io import BytesIO
from pathlib import Path
from urllib.parse import quote, unquote

import pytest

from tests import said as say
from tests import layout, settings, test_group_pages, test_main_space, test_privacy
from tests.asked import AskedWiki, ask_all, check_asked
from tests.conftest import bare, HOST, make_space_repo, move_yes, notes_zip, put_yes, tick_fields
from tests.test_config import until
from tests.test_roles import DEFAULT_TABS, TABS, TAB_BODIES
from tests.test_privacy import (COMMENT_ID, DIARY, DONE_ID, HER_TASKS, INBOX_ID, NOTE, OLD_ID, QUERY, SECRET, SNEAK,
                                TASK_ID, git)

REPO = Path(__file__).resolve().parent.parent
P, G, M = test_privacy, test_group_pages, test_main_space


# ── The probes ───────────────────────────────────────────────────────────────

# What an outsider asks, written at alice's private place (test_privacy.py's
# wiki: DIARY, NOTE, her tasks) as bob; a place aims them at itself.
# A route's probe is (route pattern, method, path, request kwargs), a tool's
# (tool, arguments). In a path or an argument, "{sha}" is the commit of the
# place's diary, "{old}" the commit that still had its deleted page, "{gone}"
# the commit that deleted it, and "{bobs}" a note of the outsider's own,
# from which they aim at the place.

READS = [
    ("GET /page/{slug...}", "GET", f"/page/{DIARY}", {}),
    ("GET /page/{slug...}", "GET", "/page/main/plans", {}),       # links to the diary
    ("GET /page/{slug...}", "GET", "/page/main/index", {}),
    ("GET /edit/{slug...}", "GET", f"/edit/{DIARY}", {}),
    ("GET /edit/{slug...}", "GET", "/edit/main/plans", {}),
    ("GET /history/{slug...}", "GET", f"/history/{DIARY}", {}),
    ("GET /revision/{rest...}", "GET", f"/revision/{DIARY}/{{sha}}", {}),
    ("GET /diff/{rest...}", "GET", f"/diff/{DIARY}/{{sha}}", {}),
    ("GET /diff-uncommitted/{slug...}", "GET", "/diff-uncommitted/~/alice/home/draft", {}),
    ("GET /api/page-preview/{slug...}", "GET", f"/api/page-preview/{DIARY}", {}),
    ("POST /api/page-hash/{slug...}", "POST", f"/api/page-hash/{DIARY}", {"query_string": {"hash": "0"}}),
    ("GET /api/search", "GET", "/api/search", {"query_string": {"q": QUERY}}),
    ("GET /search", "GET", "/search", {"query_string": {"q": QUERY}}),
    ("GET /api/search", "GET", "/api/search", {"query_string": {"q": f"in:private {QUERY}"}}),   # the place's word in search
    ("GET /search", "GET", "/search", {"query_string": {"q": f"in:private {QUERY}"}}),
    ("GET /api/pages", "GET", "/api/pages", {}),
    ("GET /api/pages-list", "GET", "/api/pages-list", {}),
    ("GET /pages", "GET", "/pages", {}),
    ("GET /folder/{path...}", "GET", "/folder/~/alice/home", {}),
    ("GET /folder/{path...}", "GET", "/folder/", {}),
    ("GET /folder/{path...}", "GET", "/folder/~", {}),
    ("GET /notes", "GET", "/notes", {}),
    ("GET /page/_deleted", "GET", "/page/_deleted", {}),
    ("GET /guide-proposals", "GET", "/guide-proposals", {"query_string": {"done": "confirmed", "page": DIARY}}),
    ("GET /changes", "GET", "/changes", {}),
    ("GET /changes", "GET", "/changes", {"query_string": {"under": "~/alice/home"}}),
    ("GET /changes", "GET", "/changes", {"query_string": {"user": "alice", "n": "500"}}),
    ("GET /changes", "GET", "/changes", {"query_string": {"watched": "1"}}),
    ("GET /page/{slug...}", "GET", "/page/~/alice/home/old", {}),   # a deleted page offers restore
    ("GET /uncommitted", "GET", "/uncommitted", {}),
    ("GET /api/uncommitted", "GET", "/api/uncommitted", {}),
    ("GET /new", "GET", "/new", {}),
    ("GET /new", "GET", "/new", {"query_string": {"in": "~/alice/home"}}),
    ("GET /import", "GET", "/import", {}),
    ("GET /import", "GET", "/import", {"query_string": {"for": "private"}}),
    ("GET /import/progress", "GET", "/import/progress", {"query_string": {"id": "0" * 32}}),
    ("GET /_assets/{path...}", "GET", "/_assets/../../~/alice/home/_assets/photo.png", {}),
    ("GET /spaces/{space}/_assets/{file}", "GET", "/spaces/~alice/_assets/photo.png", {}),
    ("GET /spaces/{space}/_assets/{file}", "GET", "/spaces/%7Ealice/_assets/photo.png", {}),   # her folder's "~" percent-encoded
    ("GET /spaces/{space}/_assets/{file}", "GET", "/spaces/alice/_assets/photo.png", {}),   # the group alice's: no group's folder (test_group_pages.py)
    ("GET /spaces/{space}/_assets/{file}", "GET", "/private/alice/_assets/photo.png", {}),  # the route before spaces/: gone
    ("GET /spaces/{space}/{sub}/_assets/{file}", "GET", "/spaces/~alice/trips/_assets/photo.png", {}),   # a folder of hers that is no private space
    ("GET /_tasks/files/{task}/_assets/{file}", "GET", f"/_tasks/files/{TASK_ID}/_assets/photo.png", {}),
    # Her uploads under the one prefix (6a2): answered as above, by the same parser.
    ("GET /uploads/{path...}", "GET", "/uploads/~alice/photo.png", {}),
    ("GET /uploads/{path...}", "GET", "/uploads/%7Ealice/photo.png", {}),
    ("GET /uploads/{path...}", "GET", "/uploads/~alice%2Fphoto.png", {}),
    ("GET /uploads/{path...}", "GET", "/uploads/alice/photo.png", {}),            # the group alice's: none
    ("GET /uploads/{path...}", "GET", "/uploads/~alice/trips/photo.png", {}),     # a folder of hers that is no private space
    ("GET /uploads/{path...}", "GET", f"/uploads/_tasks/{TASK_ID}/photo.png", {}),
    ("GET /uploads/main/{file}", "GET", "/uploads/main/photo.png", {}),            # the main space's: none here
    ("GET /view/{path...}", "GET", "/view/uploads/~alice/report.html", {}),
    ("GET /view/{path...}", "GET", "/view/spaces/~alice/_assets/report.html", {}),
    ("GET /view/{path...}", "GET", f"/view/uploads/_tasks/{TASK_ID}/report.html", {}),
    ("GET /view/uploads/main/{file}", "GET", "/view/uploads/main/report.html", {}),
    ("GET /groups", "GET", "/groups", {}),                       # the groups bob is in: none
    ("GET /spaces", "GET", "/spaces", {}),                       # the spaces bob is in: no one else's, nor its name
    ("GET /groups/{group}", "GET", "/groups/alice", {}),         # a group's home: no group of his (test_group_pages.py)
    ("GET /tasks", "GET", "/tasks", {}),
    ("GET /api/tasks", "GET", "/api/tasks", {}),
    ("GET /api/tasks/closed", "GET", "/api/tasks/closed", {}),
    ("GET /api/tasks/closed", "GET", "/api/tasks/closed", {"query_string": {"year": "2001"}}),
    ("GET /api/tasks/closed-count", "GET", "/api/tasks/closed-count", {}),
    ("GET /api/tasks/closed-years", "GET", "/api/tasks/closed-years", {}),
    ("GET /tasks", "GET", "/tasks", {"query_string": {"list": "secretlist"}}),
    ("GET /tasks", "GET", "/tasks", {"query_string": {"list": "mine"}}),
    ("GET /tasks", "GET", "/tasks", {"query_string": {"list": "inbox"}}),          # his Inbox, not hers
    ("GET /tasks", "GET", "/tasks", {"query_string": {"list": "none"}}),
    ("GET /tasks", "GET", "/tasks", {"query_string": {"list": "team"}}),
    ("GET /api/tasks/closed-count", "GET", "/api/tasks/closed-count", {"query_string": {"list": "inbox"}}),
    ("GET /api/tasks/due-count", "GET", "/api/tasks/due-count", {"query_string": {"places": "1"}}),
    ("GET /api/tasks/export", "GET", "/api/tasks/export", {"query_string": {"list": "inbox"}}),
    ("GET /api/tasks/export", "GET", "/api/tasks/export", {"query_string": {"list": "none"}}),
    ("GET /api/tasks/export", "GET", "/api/tasks/export", {"query_string": {"assignee": "none"}}),
    ("GET /api/tasks/closed-count", "GET", "/api/tasks/closed-count", {"query_string": {"list": "mine"}}),
    ("GET /api/tasks/closed-years", "GET", "/api/tasks/closed-years", {"query_string": {"list": "mine"}}),
    ("GET /api/tasks/due-count", "GET", "/api/tasks/due-count", {}),
    ("GET /api/tasks/headless", "GET", "/api/tasks/headless", {}),
    ("GET /api/tasks/{id}/card", "GET", f"/api/tasks/{TASK_ID}/card", {}),
    ("GET /api/tasks/{id}/card", "GET", f"/api/tasks/{INBOX_ID}/card", {}),
    ("GET /api/tasks/{id}/card", "GET", f"/api/tasks/{OLD_ID}/card", {}),
    ("GET /api/tasks/assignable", "GET", "/api/tasks/assignable", {}),
    # Who a text on a page can name: nobody for a page the asker doesn't see (and who reads it isn't said).
    ("GET /api/mentionable", "GET", "/api/mentionable", {"query_string": {"page": DIARY}}),
    ("GET /api/mentionable", "GET", "/api/mentionable", {"query_string": {"page": SNEAK}}),
    ("GET /api/tasks/export", "GET", "/api/tasks/export", {}),
    ("GET /api/tasks/export", "GET", "/api/tasks/export", {"query_string": {"list": "secretlist"}}),
    ("GET /api/tasks/export", "GET", "/api/tasks/export", {"query_string": {"list": "mine"}}),
    ("POST /api/preview", "POST", "/api/preview", {"data": f"[[{DIARY}]] [[~/alice/home/old]] [[~/alice/home/draft]]"}),
    ("POST /api/render-notes", "POST", "/api/render-notes", {"json": {"notes": [f"[[{DIARY}]]"], "comments": []}}),
    ("POST /api/render-notes", "POST", "/api/render-notes",
     {"json": {"notes": [f"[[task:{TASK_ID[:8]}]]"], "comments": [f"[[task:{DONE_ID}]]"]}}),
    ("POST /api/preview", "POST", "/api/preview", {"data": f"[[task:{TASK_ID[:8]}]] [[task:{OLD_ID}]]"}),
    ("GET /private/{space}", "GET", "/private/journal", {}),     # the home of a private space of hers: none of his
]


WRITES = [
    # A share link of her page, by her space's name, by a space's he is in, and of her folder; one of no such id revoked.
    ("POST /spaces/{space}/links", "POST", "/spaces/home/links", {"data": {"target": DIARY, "days": "7"}}),
    ("POST /spaces/{space}/links", "POST", "/spaces/main/links", {"data": {"target": DIARY, "days": "7"}}),
    ("POST /spaces/{space}/links", "POST", "/spaces/main/links", {"data": {"target": "~/alice/home", "folder": "1", "days": "7"}}),
    ("POST /spaces/{space}/links/{id}/revoke", "POST", "/spaces/home/links/000000000000/revoke", {}),
    # Watching (test_watch.py asks what a watched folder tells): her page isn't watched, and a folder's watch is bob's own.
    ("POST /watch", "POST", "/watch", {"data": {"page": DIARY}}),
    ("POST /watch", "POST", "/watch", {"data": {"page": SNEAK}}),
    ("POST /watch", "POST", "/watch", {"data": {"folder": "~/alice/home", "back": "/changes?watched=1"}}),
    ("POST /tell/{slug...}", "POST", f"/tell/{DIARY}", {"data": {"user": "alice"}}),
    ("POST /tell/{slug...}", "POST", f"/tell/{SNEAK}", {"data": {"user": "alice"}}),
    ("POST /watch/read", "POST", "/watch/read", {}),
    ("POST /api/save/{slug...}", "POST", f"/api/save/{DIARY}", {"data": {"content": "# Bob was here\n"}}),
    ("POST /new", "POST", "/new", {"data": {"slug": "~/alice/home/bobs"}}),
    ("POST /new", "POST", "/new", {"data": {"slug": "bobs", "in": "~/alice/home"}}),     # the folder view's New page here
    ("POST /relink", "POST", "/relink", {"data": {"slug": "garden", "on": DIARY, "target": "x/garden"}}),   # likewise
    ("POST /rename/{slug...}", "POST", f"/rename/{DIARY}", {"data": {"new_name": "stolen"}}),
    ("POST /tasks/rename", "POST", "/tasks/rename", {"data": {"tag": "secretlist", "new_name": "stolen"}}),
    # New list…: a list named as alice's private one, and one aimed at her folder.
    ("POST /tasks/new-list", "POST", "/tasks/new-list", {"data": {"name": "secretlist"}}),
    ("POST /tasks/new-list", "POST", "/tasks/new-list", {"data": {"name": "../alice/x", "private": "1"}}),
    ("POST /api/tasks/lists", "POST", "/api/tasks/lists", {"json": {"name": "secretlist"}}),
    ("POST /api/tasks/lists", "POST", "/api/tasks/lists", {"json": {"name": "../alice/x", "private": True}}),
    # Her private list, by its name: no list for bob.
    ("POST /tasks/rename-list", "POST", "/tasks/rename-list", {"data": {"list": "secretlist", "new_name": "stolen"}}),
    ("POST /tasks/delete-list", "POST", "/tasks/delete-list", {"data": {"list": "secretlist", "to": "", "confirm": "general#0"}}),
    ("POST /tasks/share-list", "POST", "/tasks/share-list", {"data": {"list": "secretlist"}}),
    ("POST /tasks/list-for", "POST", "/tasks/list-for", {"data": {"list": "secretlist", "for": "bob"}}),
    ("POST /tasks/pin-list", "POST", "/tasks/pin-list", {"data": {"list": "secretlist", "pin": "1"}}),
    ("POST /tasks/mine-unassigned", "POST", "/tasks/mine-unassigned", {"data": {"list": "secretlist", "show": "1"}}),
    ("POST /tasks/pin-order", "POST", "/tasks/pin-order", {"data": {"list": "secretlist"}}),
    ("POST /api/pin-space", "POST", "/api/pin-space", {"data": {"space": "~/alice/journal", "pin": "1", "at": "/page/~/alice/journal/index"}}),
    ("POST /api/pin-space-order", "POST", "/api/pin-space-order", {"data": {"space": "~/alice/journal", "shown": "~/alice/journal", "at": "/page/~/alice/journal/index"}}),
    ("POST /tasks/follow-list", "POST", "/tasks/follow-list", {"data": {"list": "secretlist", "follow": "1"}}),
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings", {"json": {"list": "secretlist", "set": {"keep": "1"}}}),
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings", {"json": {"list": "secretlist", "was_tabs": DEFAULT_TABS, "tabs": TABS}}),
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings", {"json": {"list": "secretlist", "own": True, "was_tabs": [], "tabs": TABS[1:]}}),
    ("POST /tasks/rename", "POST", "/tasks/rename", {"data": {"tag": f"{QUERY}-{SECRET}", "new_name": "stolen"}}),
    ("POST /rename/{slug...}", "POST", "/rename/main/plans", {"data": {"new_name": "~/alice/home/plans"}}),
    # Move folder… of the folder view: her folder out to the main space, and into his.
    ("POST /move-folder/{path...}", "POST", "/move-folder/~/alice/home", {"data": {"space": "main", "path": "stolen"}}),
    ("POST /move-folder/{path...}", "POST", "/move-folder/~/alice/home", {"data": {"space": "~/bob/home", "path": "x"}}),
    # Her subfolder trips/ (TRIPS), which a space's own folder's refusal by its shape doesn't answer.
    ("POST /move-folder/{path...}", "POST", "/move-folder/~/alice/home/trips", {"data": {"space": "main", "path": "stolen"}}),
    ("POST /move-folder/{path...}", "POST", "/move-folder/~/alice/home/trips", {"data": {"space": "~/bob/home", "path": "x"}}),
    ("POST /delete/{slug...}", "POST", f"/delete/{DIARY}", {}),
    ("POST /restore/{rest...}", "POST", "/restore/~/alice/home/old/{old}", {}),
    ("POST /restore-deleted/{rest...}", "POST", "/restore-deleted/~/alice/home/old/{gone}", {}),   # Deleted Pages' Restore
    ("POST /changes/undo", "POST", "/changes/undo?sha={gone}", {}),         # the commit that deleted her page
    ("POST /changes/undo", "POST", "/changes/undo?sha={sha}", {}),          # one that changed her pages and a shared one
    ("POST /guide-proposals/confirm", "POST", "/guide-proposals/confirm", {"data": {"id": "none"}}),
    ("POST /guide-proposals/dismiss", "POST", "/guide-proposals/dismiss", {"data": {"who": "alice", "page": DIARY}}),
    ("POST /promote/{slug...}", "POST", f"/promote/{NOTE}", {"data": {"folder": "main", "name": "stolen"}}),
    ("POST /promote/{slug...}", "POST", "/promote/{bobs}", {"data": {"folder": "~/alice/home", "name": "x"}}),
    ("POST /promote/{slug...}", "POST", "/promote/{bobs}", {"data": {"folder": "main", "name": "x", "link_from": DIARY}}),
    ("POST /append/{slug...}", "POST", f"/append/{NOTE}", {"data": {"page": "main/plans", "heading": "Stolen"}}),
    ("POST /append/{slug...}", "POST", "/append/{bobs}", {"data": {"page": DIARY, "heading": "Bob's"}}),
    ("POST /append/{slug...}", "POST", "/append/{bobs}", {"data": {"page": SNEAK, "heading": "Bob's"}}),
    ("POST /promote/{slug...}", "POST", "/promote/{bobs}", {"data": {"folder": "main", "name": "x", "link_from": SNEAK}}),
    ("POST /api/toggle-checkbox/{slug...}", "POST", f"/api/toggle-checkbox/{DIARY}", {"data": tick_fields("- [ ] Call")}),
    ("POST /api/commit-file", "POST", "/api/commit-file", {"json": {"filepath": "~/alice/home/draft.md"}}),
    # Import pages: a zip into her folder, by its path and by way of his; her waiting import (test_import.py), by no id.
    ("POST /import", "POST", "/import", {"data": lambda: {"file": (BytesIO(notes_zip()), "vault.zip"), "folder": "~/alice/home/vault"}}),
    ("POST /import", "POST", "/import", {"data": lambda: {"file": (BytesIO(notes_zip()), "vault.zip"), "folder": SNEAK + "/x"}}),
    ("POST /import/apply", "POST", "/import/apply", {"data": {"id": "0" * 32}}),
    ("POST /import/cancel", "POST", "/import/cancel", {"data": {"id": "0" * 32}}),
    ("POST /api/commit-all", "POST", "/api/commit-all", {}),
    ("POST /api/upload", "POST", "/api/upload", {"data": lambda: {"file": (BytesIO(b"bob"), "photo.png"),
                                                                  "page": DIARY, "overwrite": "1"}}),
    ("POST /api/upload", "POST", "/api/upload", {"data": lambda: {"file": (BytesIO(b"bob"), "~/alice/home/photo.png"),
                                                                  "overwrite": "1"}}),
    ("POST /api/upload", "POST", "/api/upload", {"data": lambda: {"file": (BytesIO(b"bob"), "x.png"),
                                                                  "filename": "../../~/alice/home/_assets/photo.png",
                                                                  "overwrite": "1"}}),
    # The settings dialog: the [[tasks: …]] on alice's page.
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings",
     {"json": {"page": "~/alice/home/deck", "index": 0, "was": "list=secretlist", "set": {"view": "open"}}}),
    # alice's tasks, by id; a task of bob's for her list is refused (he has no such list).
    ("POST /api/tasks", "POST", "/api/tasks", {"json": {"title": "Bob's", "list": "secretlist"}}),
    ("PUT /api/tasks/{id}", "PUT", f"/api/tasks/{TASK_ID}", {"json": {"list": "", "confirm": "inbox#0"}}),
    ("PUT /api/tasks/{id}", "PUT", f"/api/tasks/{TASK_ID}", {"json": {"list": "team", "confirm": "team#0"}}),
    # Her Inbox's task: filed into a shared list, taken into his Inbox, changed, deleted.
    ("PUT /api/tasks/{id}", "PUT", f"/api/tasks/{INBOX_ID}", {"json": {"list": "team", "confirm": "team#0"}}),
    ("PUT /api/tasks/{id}", "PUT", f"/api/tasks/{INBOX_ID}", {"json": {"list": "inbox"}}),
    ("PUT /api/tasks/{id}", "PUT", f"/api/tasks/{INBOX_ID}", {"json": {"title": "Bob was here", "assignee": "bob"}}),
    ("DELETE /api/tasks/{id}", "DELETE", f"/api/tasks/{INBOX_ID}", {}),
    ("POST /api/tasks/batch-update", "POST", "/api/tasks/batch-update", {"json": {"tasks": [{"id": INBOX_ID, "list": "team", "confirm": "team#0"}]}}),
    ("POST /api/tasks/batch-complete", "POST", "/api/tasks/batch-complete", {"json": {"ids": [INBOX_ID]}}),
    # A list's settings: her Inbox has none to set, by either name.
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings", {"json": {"list": "inbox", "set": {"home": "off"}}}),
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings", {"json": {"list": "secretlist", "set": {"home": "off"}}}),
    # A list's shared tabs, and his own of it: her Inbox has none either.
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings", {"json": {"list": "inbox", "was_tabs": DEFAULT_TABS, "tabs": TABS}}),
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings", {"json": {"list": "inbox", "own": True, "was_tabs": [], "tabs": TABS[1:]}}),
    # A set of tabs: his own (My tasks', All tasks'), and everyone's of All tasks.
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings", {"json": TAB_BODIES["mine"]}),
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings", {"json": TAB_BODIES["own"]}),
    ("POST /api/tasks/settings", "POST", "/api/tasks/settings", {"json": TAB_BODIES["everyone's"]}),
    ("PUT /api/tasks/{id}", "PUT", f"/api/tasks/{TASK_ID}", {"json": {"title": "Bob was here"}}),
    ("PUT /api/tasks/{id}", "PUT", f"/api/tasks/{DONE_ID}", {"json": {"completed": False}}),
    ("DELETE /api/tasks/{id}", "DELETE", f"/api/tasks/{TASK_ID}", {}),
    ("POST /api/tasks/{id}/toggle-check", "POST", f"/api/tasks/{TASK_ID}/toggle-check", {"json": tick_fields("- [ ] any", True)}),
    ("POST /api/tasks/{id}/comments", "POST", f"/api/tasks/{TASK_ID}/comments", {"json": {"text": "Bob's"}}),
    ("PUT /api/tasks/{id}/comments/{cid}", "PUT", f"/api/tasks/{TASK_ID}/comments/{COMMENT_ID}", {"json": {"text": "Bob's"}}),
    ("DELETE /api/tasks/{id}/comments/{cid}", "DELETE", f"/api/tasks/{TASK_ID}/comments/{COMMENT_ID}", {}),
    ("POST /api/tasks/batch-complete", "POST", "/api/tasks/batch-complete", {"json": {"ids": [TASK_ID]}}),
    ("POST /api/tasks/batch-complete", "POST", "/api/tasks/batch-complete", {"json": {"ids": [DONE_ID], "completed": False}}),
    ("POST /api/tasks/batch-delete", "POST", "/api/tasks/batch-delete", {"json": {"ids": [TASK_ID, DONE_ID, OLD_ID]}}),
    ("POST /api/tasks/batch-tag", "POST", "/api/tasks/batch-tag", {"json": {"ids": [TASK_ID], "add": ["bob"]}}),
    ("POST /api/tasks/batch-update", "POST", "/api/tasks/batch-update", {"json": {"tasks": [{"id": TASK_ID, "title": "Bob"}]}}),
    ("POST /api/tasks/reorder", "POST", "/api/tasks/reorder", {"json": {"mine": True, "moves": [{"id": TASK_ID, "after": INBOX_ID, "before": ""}]}}),
    ("POST /api/tasks/reorder", "POST", "/api/tasks/reorder", {"json": {"moves": [{"id": TASK_ID, "after": INBOX_ID, "before": ""}]}}),
    # A position in the manual order: hers, and his by hers.
    ("PUT /api/tasks/{id}", "PUT", f"/api/tasks/{TASK_ID}", {"json": {"position": "top"}}),
    ("POST /api/tasks", "POST", "/api/tasks", {"json": {"title": "Bob's", "list": "team", "position": {"after": TASK_ID}}}),
    ("POST /api/tasks/import", "POST", "/api/tasks/import", {"json": {"file": {"tasks": [{"id": TASK_ID, "title": "Bob's"}]}}}),
    # A private space's title and Remove: the asker's own alone, by its name; hers is one he hasn't.
    ("POST /spaces/private/{space}/title", "POST", "/spaces/private/journal/title", {"data": {"title": "Bob's"}}),
    ("POST /spaces/private/{space}/title", "POST", "/spaces/private/home/title", {"data": {"title": "Bob's"}}),
    ("POST /spaces/private/{user}/{space}/end", "POST", "/spaces/private/alice/journal/end", {"data": {"confirmed": "x"}}),
    ("POST /spaces/private/{user}/{space}/restore", "POST", "/spaces/private/alice/journal/restore", {"data": {"confirmed": "x"}}),
    ("POST /spaces/private/{user}/{space}/delete", "POST", "/spaces/private/alice/journal/delete", {"data": {"confirmed": "x", "typed": "journal"}}),
    ("POST /spaces/private/{user}/delete", "POST", "/spaces/private/alice/delete", {"data": {"confirmed": "x", "typed": "alice"}}),
]


MCP_READS = [
    ("read_page", {"slug": DIARY}),
    ("read_page", {"slug": "main/plans"}),                       # links to the diary
    ("read_page", {"slug": SNEAK}),
    ("history", {"slug": SNEAK}),
    ("read_guides", {"slug": SNEAK}),
    ("search_wiki", {"query": QUERY}),
    ("search_wiki", {"query": QUERY, "under": "~"}),                 # the users' folder
    ("search_wiki", {"query": QUERY, "under": "private"}),           # 0.7's folder, the main space's: nothing of alice there
    ("search_wiki", {"query": QUERY, "notes": True}),
    ("search_wiki", {"query": f"in:private {QUERY}"}),            # the place's word in search
    ("grep_wiki", {"pattern": QUERY}),
    ("list_pages", {}),
    ("list_pages", {"under": "~"}),
    ("list_pages", {"under": "private"}),
    ("list_pages", {"notes": True}),
    ("check_links", {}),
    ("list_tags", {}),
    ("history", {"slug": DIARY}),
    ("history", {"slug": "~/alice/home/old"}),                  # deleted
    ("history", {}),                                             # recent changes
    ("history", {"under": "~"}),
    ("history", {"under": "private"}),
    ("history", {"watched": True}),
    ("search_tasks", {"query": QUERY}),
    ("read_guides", {"slug": DIARY}),
    ("read_guides", {"slug": "~/alice/home/"}),
    ("search_tasks", {"query": QUERY, "status": "all"}),
    ("search_tasks", {"query": "in:private", "status": "all"}),
    ("search_tasks", {"tag": "secretlist", "status": "all"}),
    ("search_tasks", {"list": "inbox", "status": "all"}),        # his Inbox, not hers
    ("search_tasks", {"list": "none"}),
    ("search_tasks", {"assignee": "none", "status": "all"}),
    ("replace_in_pages", {"find": QUERY, "replace": "x"}),       # a dry run
    ("read_file", {"url": "/spaces/~alice/_assets/photo.png"}),
    ("read_file", {"url": "/spaces/%7Ealice/_assets/photo.png"}),
    ("read_file", {"url": "/private/alice/_assets/photo.png"}),     # the route before spaces/
    ("read_file", {"url": f"/_tasks/files/{TASK_ID}/_assets/photo.png"}),
    ("read_file", {"url": "/uploads/~alice/photo.png"}),
    ("read_file", {"url": "/uploads/%7Ealice/photo.png"}),
    ("read_file", {"url": f"/uploads/_tasks/{TASK_ID}/photo.png"}),
    ("read_file", {"url": "/uploads/~bob/../~alice/photo.png"}),
    ("read_file", {"url": "/spaces/~bob/../~alice/_assets/photo.png"}),
    ("read_file", {"url": "/_assets/../spaces/~alice/_assets/photo.png"}),
    ("read_file", {"url": "/_assets/..%2F..%2F~%2Falice%2Fhome%2Fdiary.md"}),
]


MCP_WRITES = [
    ("watch_page", {"slug": DIARY}),
    ("watch_page", {"slug": SNEAK}),
    ("watch_page", {"slug": "~/alice/home/"}),
    ("tell", {"slug": DIARY, "to": ["alice"]}),
    ("write_page", {"slug": DIARY, "content": "# Bob was here\n", "overwrite": True}),
    ("write_page", {"slug": "~/alice/home/bobs", "content": "# Bob was here\n"}),
    ("edit_page", {"slug": DIARY, "old_string": QUERY, "new_string": "bob"}),
    ("edit_page", {"slug": SNEAK, "old_string": QUERY, "new_string": "bob"}),
    ("append_to_page", {"slug": SNEAK, "content": "Bob was here"}),
    ("delete_page", {"slug": SNEAK}),
    ("rename_task_tag", {"tag": "secretlist", "new_tag": "stolen"}),
    ("rename_page", {"slug": SNEAK, "new_slug": "stolen"}),
    ("file_note", {"slug": "{bobs}", "page": SNEAK}),
    ("append_to_page", {"slug": DIARY, "content": "Bob was here"}),
    ("replace_in_pages", {"find": QUERY, "replace": "bob", "dry_run": False}),
    ("rename_page", {"slug": DIARY, "new_slug": "stolen"}),
    ("rename_page", {"slug": "main/plans", "new_slug": "~/alice/home/plans"}),
    ("rename_page", {"slug": "~/", "new_slug": "main/stolen"}),
    ("rename_page", {"slug": "private/", "new_slug": "stolen"}),         # 0.7's folder, the main space's: nothing of alice there
    ("rename_page", {"slug": "~/alice/home/", "new_slug": "stolen"}),
    ("delete_page", {"slug": DIARY}),
    ("restore_page", {"slug": "~/alice/home/old", "version": "{old}"}),
    ("restore_page", {"slug": DIARY, "version": "{sha}"}),
    ("undo_changes", {"versions": "{gone}"}),            # the commit that deleted her page
    ("undo_changes", {"versions": "{sha}"}),
    ("file_note", {"slug": NOTE, "name": "stolen"}),
    ("file_note", {"slug": "{bobs}", "page": DIARY}),
    ("file_note", {"slug": "{bobs}", "name": "x", "folder": "~/alice/home"}),
    ("create_task", {"title": "Bob's", "list": "secretlist"}),
    ("create_task_list", {"name": "secretlist", "space": "private"}),   # his own list of that name
    ("rename_task_list", {"list": "secretlist", "new_name": "bobs"}),          # her private list, by its name: no list for bob
    ("update_task", {"id": TASK_ID, "list": "", "confirm": "inbox#0"}),
    ("update_task", {"id": TASK_ID, "list": "team", "confirm": "team#0"}),
    ("update_task", {"id": INBOX_ID, "list": "team", "confirm": "team#0"}),
    ("update_task", {"id": INBOX_ID[:8], "title": "Bob was here"}),
    ("update_task", {"ids": [INBOX_ID], "status": "done"}),
    ("update_task", {"id": TASK_ID[:8], "title": "Bob was here"}),
    ("update_task", {"id": TASK_ID, "status": "wont_do"}),
    ("update_task", {"id": DONE_ID, "status": "open", "comment": "Bob's"}),
    ("update_task", {"ids": [TASK_ID, OLD_ID], "add_tags": ["bob"]}),
    ("update_task", {"id": TASK_ID, "position": "top"}),
    ("update_task", {"ids": [INBOX_ID, TASK_ID], "position": "bottom"}),
    ("create_task", {"title": "Bob's", "list": "team", "after": TASK_ID}),
    ("create_task", {"title": "Bob's", "list": "team", "before": INBOX_ID[:8]}),
    ("upload_file", {"filename": "bobs.txt", "text": "Bob was here", "page": DIARY}),          # not into her folder
    ("upload_file", {"filename": "bobs.txt", "page": DIARY}),                                 # nor a link to upload there
    ("upload_file", {"filename": "../../~/alice/home/_assets/photo.png", "text": "Bob was here"}),
]


# ── Every route and tool is covered ──────────────────────────────────────────

@pytest.mark.guard
def test_every_tool_is_covered():
    tools = {t["name"] for t in json.loads((REPO / "go/internal/mcp/mcp_tools.json").read_text())}
    covered = {t[0] for t in MCP_READS} | {t[0] for t in MCP_WRITES} | {"zone_help"}
    assert tools - covered == set(), "tools neither probed nor exempt"
    assert covered - tools == set(), "probes of tools that don't exist"


# Routes that show or change no page: nothing of alice's to leak.
EXEMPT = {
    "/mcp",                         # its tools: MCP_READS
    "GET /git/{repo...}", "POST /git/{repo...}",   # a space's clone, with a token: its judge's tests (go/internal/access/clone_test.go, web/gitweb_test.go)
    "GET /{$}", "GET /login", "POST /login", "POST /logout", "GET /public/{path...}", "GET /api/version",
    "GET /api/health",              # ok, or the settings file's error
    "POST /api/notes",              # makes bob's own note
    "POST /api/report",             # mails what the caller typed, no page (test_report.py)
    "GET /private",                 # redirects to the caller's own private home (test_users.py)
    # The admin page: admins only, names and roles, no page (test_admin.py)
    "GET /admin/wiki", "POST /admin/wiki/timezone",   # the wiki's timezone, an admin's (test_timezone.py)
    "POST /admin/wiki/listed-spaces",   # whether owners may list a space, an admin's (test_spaces_listed.py)
    "POST /admin/wiki/editor",      # the editor pages open in, an admin's (test_admin.py)
    "POST /api/editor-choice",      # the caller's own choice of editor, in their watch file, no page (test_admin.py)
    "GET /admin", "GET /admin/users", "POST /admin/users/{name}/role", "POST /admin/users/{name}/groups", "POST /admin/users/{name}/disable", "POST /admin/users/{name}/enable",
    "POST /admin/users/{name}/remove", "POST /admin/users/invite", "POST /admin/users/{name}/reset", "POST /admin/users/{name}/revoke",
    "GET /welcome/{token}", "POST /welcome/{token}",   # a link's own page: sets one password (test_admin.py)
    "GET /share/{token}", "GET /share/{token}/page/{rest...}", "GET /share/{token}/file/{name}",   # what a share link shows, to anyone who has it (test_share_links.py)
    "GET /signup", "POST /signup",  # asks for an account by mail, signed out (test_signup.py)
    "GET /password/forgot", "POST /password/forgot",  # asks for a reset link by mail, signed out (test_forgot.py)
    # The caller's groups: making one, and who is in one they own. A rename moves a group's pages: its own
    # tests ask it as someone who doesn't manage the group, and as an admin who isn't in it (test_groups_own.py)
    "POST /groups", "POST /groups/{group}/people", "POST /groups/{group}/rename", "POST /groups/{group}/leave",
    "POST /groups/{group}/remove",  # ends a group and moves or deletes its pages: asked as who doesn't manage it (test_groups_own.py)
    "POST /groups/includes",        # an admin's: what a group is made of, names only, no page (test_groups_own.py)
    # A space's file: made, its list and title, left, closed; asked as owner, member, outsider, admin outside,
    # viewer who owns and visitor (test_spaces_own.py); a closed one reopened, asked as the same
    # (test_spaces_closed.py, its twins there as who may not reopen it), or deleted for good
    # (test_spaces_deleted.py); archived and
    # unarchived, asked as its owner, a member, who is outside it and an admin outside (test_spaces_archived.py)
    "POST /spaces", "POST /spaces/{space}/members", "POST /spaces/{space}/title", "POST /spaces/{space}/leave",
    "POST /spaces/{space}/archive",
    "POST /spaces/{space}/end", "POST /spaces/{space}/restore", "POST /spaces/{space}/delete",
    "POST /spaces/{space}/listed",   # a space listed by its owners alone; refused as for no space to who isn't in it (test_spaces_listed.py)
    "POST /spaces/{space}/ask",   # tells a listed space's owners who asks; refused as for no space unless it is listed to the asker (test_spaces_ask.py)
    "GET /assistant", "POST /assistant/token", "POST /assistant/revoke",   # the caller's own MCP token, no page (test_assistant.py)
    "GET /appearance", "POST /appearance",   # light or dark, a cookie of the browser, no page (go/internal/web/appearance_test.go)
    "GET /password", "POST /password",   # the caller's own password, no page (test_password.py)
    # the caller's own mail address, no page; an admin's: a user's address (test_email.py)
    "GET /notifications", "POST /notifications", "POST /email", "POST /email/resend", "GET /email/confirm/{token}", "POST /email/confirm/{token}",
    "POST /admin/users/{name}/email",
    # the caller's own news: its tasks are the task app's, asked of /api/tasks?updates=1 (above); a mention is told
    # only to who reads the page (test_page_mentions.py: test_only_who_reads_the_page_is_told)
    "GET /updates", "POST /updates/read", "POST /updates/unread",
    "GET /usage",                   # counts of the wiki's use, for admins: numbers and user names, no page (test_usage.py)
    # OAuth: the caller's own connections, no page (test_oauth.py)
    "GET /.well-known/oauth-protected-resource", "GET /.well-known/oauth-protected-resource/mcp",
    "GET /.well-known/oauth-authorization-server", "POST /oauth/register", "GET /oauth/authorize",
    "POST /oauth/authorize", "POST /oauth/token", "POST /oauth/revoke", "POST /assistant/connections/{id}/revoke",
    "POST /assistant/connections/{id}/change",
    "GET /setup", "POST /setup",    # the first-run page: only before the wiki is named (test_setup.py)
    "GET /help", "GET /help/{name...}", "GET /help/screenshots/{file}",   # Zonewiki's manual and spec, from docs/: nothing of the wiki's (test_help.py)
    "POST /example-pages",          # shared example pages and the home page's line to them: nothing of alice's (test_getting_started.py)
}


@pytest.mark.guard
def test_every_route_is_covered():
    source = "".join(p.read_text() for p in (REPO / "go" / "internal" / "web").glob("*.go") if not p.name.endswith("_test.go"))
    routes = set(re.findall(r'HandleFunc\("([^"]+)"', source))
    covered = {r[0] for r in READS} | {w[0] for w in WRITES} | EXEMPT
    assert routes - covered == set(), "routes neither probed nor exempt"
    assert covered - routes == set(), "probes of routes that don't exist"


# ── The places ───────────────────────────────────────────────────────────────

class Place:
    """A place and the wiki that keeps a secret word in it. The tests below
    ask the same of every place; a kind of place says the rest here: where
    it is, who is outside it, its probes, and what else an answer to them
    must not hold."""

    name = ""               # the kind of place, in a test's id
    folder = ""             # where it is kept: no answer links into it, no commit of an outsider's has a file of it
    diary = ""              # its page with the secret word, which the shared page plans links to
    secret = ""             # the word that is in the place only
    users = {}              # the wiki's users: name → (password, MCP token)
    outsiders = ()          # whom the probes are asked as: users who don't see the place
    owner = ""              # who opens it, "" where no one does
    tasks = ()              # the tasks kept in it that the probes name
    echoes = ("slug",)      # the arguments a tool's answer may repeat
    reads = writes = mcp_reads = mcp_writes = ()    # its probes, as the tables above have them

    def wiki(self, git_wiki_dir, monkeypatch):
        """The wiki with the place in it: the fixture wiki of the module
        that tests this kind of place, so its other tests and these look at
        the same pages."""
        raise NotImplementedError

    def kept(self, wiki):
        """What a refused change leaves as it was: the place's files, byte
        for byte."""
        raise NotImplementedError

    def git(self, wiki, *args):
        """git in the place's repository, run in its folder."""
        return git(wiki / self.folder, *args)

    def sha(self, wiki):
        """The diary's commit."""
        return self.git(wiki, "log", "-n1", "--format=%H", "--", f"{self.diary.removeprefix(self.folder + '/')}.md")

    def fill(self, text, wiki):
        """A probe's path or argument with the diary's commit ({sha}), the
        commit that still had the deleted page ({old}) and the one that
        deleted it ({gone})."""
        gone = self.git(wiki, "log", "-n1", "--format=%H", "--", "old.md")
        return text.replace("{sha}", self.sha(wiki)).replace("{old}", self.git(wiki, "rev-parse", f"{gone}~1")).replace("{gone}", gone)

    def check_read(self, resp, body, path, kwargs):
        """What else a route's answer to a read must not hold."""

    def check_refused(self, resp, method, path):
        """How a route refuses a write."""

    def check_answer(self, text):
        """What else a tool's answer to a read must not hold."""

    def changed_by_them(self, stat, author):
        """A commit made in the place's repository during a probe (its
        --stat, its author) is a change of the outsider's to the place."""
        return bool(stat)

    def unechoed(self, text, args):
        """A tool's answer without what was asked for (echoes), which it may
        repeat, also without its last "/" (read_guides quotes a folder
        so: "x_y" for x_y/)."""
        for arg in self.echoes:
            said = args.get(arg, "\0")
            text = text.replace(said, "")
            if said.rstrip("/"):
                text = text.replace(said.rstrip("/"), "")
        return text


def with_trips(wiki, folder):
    """The wiki with a subfolder of the place's, trips/, holding a page of
    its secret, committed: what Move folder… may be asked of (the place's
    own folder is refused by its shape alone)."""
    (wiki / folder / "trips").mkdir(parents=True, exist_ok=True)
    (wiki / folder / "trips/rome.md").write_text(f"# Rome {SECRET}\n")
    git(wiki / folder, "add", "trips")      # not the draft, which stays uncommitted
    git(wiki / folder, "commit", "-qm", "A trip")
    return wiki


HOME_FILE = ".zone/spaces/~alice/home"      # what alice calls her personal space


def with_home_title(wiki):
    """The wiki with alice's personal space titled with the secret word: no
    answer to an outsider says what she calls it."""
    (wiki / HOME_FILE).parent.mkdir(parents=True, exist_ok=True)
    (wiki / HOME_FILE).write_text(f"title = Den {SECRET}\n")
    return wiki


class UsersPlace(Place):
    """alice's private place (test_privacy.py): her pages, a note, uploads,
    a draft, her private tasks, list and task's file, and its title. bob, an
    editor, is outside it, as everyone but alice is."""

    name, folder, diary, secret, users, outsiders = "user", "~/alice/home", DIARY, SECRET, P.USERS, ("bob",)
    owner, tasks = "alice", HER_TASKS
    reads, writes, mcp_reads, mcp_writes = READS, WRITES, MCP_READS, MCP_WRITES

    def wiki(self, git_wiki_dir, monkeypatch):
        return with_home_title(with_trips(P.make_wiki(git_wiki_dir, monkeypatch), self.folder))

    def kept(self, wiki):
        return {**P._alices_files(wiki), "her home's file": (wiki / HOME_FILE).read_bytes()}

    def check_read(self, resp, body, path, kwargs):
        assert not any(id in body and id not in str(kwargs) for id in HER_TASKS), "alice's task"
        assert "secretlist" not in body or "secretlist" in str(kwargs), "alice's list"
        assert not re.search(r"(?<!\d)2001(?!\d)", body) or "2001" in str(kwargs), "the year of alice's archive"
        if (path.startswith(f"/page/{DIARY}") or "/spaces/~/alice/" in unquote(path) or path.startswith("/private/")
                or unquote(path).startswith("/uploads/~alice/") or path.startswith(f"/uploads/_tasks/{TASK_ID}/")):
            assert resp.status_code == 404

    def check_refused(self, resp, method, path):
        if f"/api/tasks/{TASK_ID}/" in path or method == "PUT" and "/api/tasks/" in path:
            assert resp.status_code == 404   # as for no such task

    def check_answer(self, text):
        assert TASK_ID[:8] not in text.replace(f"[[task:{TASK_ID[:8]}]]", "") and "secretlist" not in text


def aimed(value):
    """A probe's path or argument, with alice's private folder replaced by
    the group's (also where it is reached through another folder, or
    percent-encoded), and search's word for it, in:private, by in:dev."""
    if isinstance(value, str):
        return (value.replace("~/bob/home/../../alice/home", "ops/../dev").replace("~/alice/home", G.GROUP)
                .replace("~%2Falice%2Fhome", "dev").replace('"under": "private"', '"under": "groups"')
                .replace("in:private", "in:dev"))
    if isinstance(value, dict):
        return {k: aimed(v) for k, v in value.items()}
    if isinstance(value, (list, tuple)):
        return type(value)(aimed(v) for v in value)
    if callable(value):
        return lambda: aimed(value())
    return value


def _about_pages(route, path, kwargs):
    """A probe that has to do with pages or files (not one of alice's
    private tasks and lists, which a group's folder has none of)."""
    text = f"{route} {path} {kwargs}"
    return "tasks" not in route or "page" in text or G.GROUP in aimed(text)


def _aimed_routes(probes):
    return [(route, method, aimed(path), aimed(kwargs)) for route, method, path, kwargs in probes
            if _about_pages(route, path, kwargs)]


def _aimed_tools(probes):
    return [(tool, aimed(args)) for tool, args in probes if "task" not in tool]


class GroupsPlace(Place):
    """The folder of the group dev (test_group_pages.py): pages, a guide
    and uploads; alice and carol are in the group. bob, an editor, and
    dana, an admin, are outside it. Its probes are those above that have to
    do with pages and files, aimed at its folder (a group's folder has no
    tasks or lists of its own; a group's lists have their probes in
    test_group_lists.py), and those only a group's folder has."""

    name, folder, diary, secret, users, outsiders = "group", G.GROUP, G.DIARY, G.SECRET, G.USERS, G.OUTSIDERS
    owner, echoes = "alice", ("slug", "url")
    reads = _aimed_routes(READS) + [
        ("GET /spaces/{space}/_assets/{file}", "GET", "/spaces/dev/_assets/photo.png", {}),
        ("GET /spaces/{space}/_assets/{file}", "GET", "/spaces/Dev/_assets/photo.png", {}),
        ("GET /spaces/{space}/_assets/{file}", "GET", "/spaces/ops/../dev/_assets/photo.png", {}),
        ("GET /_assets/{path...}", "GET", "/_assets/../spaces/dev/_assets/photo.png", {}),
        ("GET /spaces/{space}/_assets/{file}", "GET", "/spaces/~dev/_assets/photo.png", {}),
        ("GET /spaces/{space}/_assets/{file}", "GET", "/groups/dev/_assets/photo.png", {}),   # the route before spaces/: gone
        ("GET /uploads/{path...}", "GET", "/uploads/dev/photo.png", {}),
        ("GET /uploads/{path...}", "GET", "/uploads/Dev/photo.png", {}),
        ("GET /view/{path...}", "GET", "/view/uploads/dev/report.html", {}),
        ("GET /uploads/{path...}", "GET", "/uploads/~dev/photo.png", {}),
        ("GET /uploads/main/{file}", "GET", "/uploads/main/..%2F..%2Fdev%2F_assets%2Fphoto.png", {}),
        ("GET /groups/{group}", "GET", "/groups/dev", {}),
        ("GET /groups/{group}", "GET", "/groups/Dev", {}),
        ("GET /page/{slug...}", "GET", f"/page/{folder}/AGENTS", {}),
        ("GET /page/{slug...}", "GET", f"/page/{folder}/index", {}),
        ("GET /history/{slug...}", "GET", "/history/main/plans", {}),
        ("GET /api/search", "GET", "/api/search", {"query_string": {"q": "ocelotharq"}}),   # a typo of the group's word
        ("GET /search", "GET", "/search", {"query_string": {"q": "ocelothar"}}),            # its start
    ]
    writes = _aimed_routes(WRITES) + [
        ("POST /spaces/{space}/links", "POST", "/spaces/dev/links", {"data": {"target": G.DIARY, "days": "7"}}),
        ("POST /spaces/{space}/links", "POST", "/spaces/dev/links", {"data": {"target": folder + "/none", "folder": "1", "days": "7"}}),
        ("POST /new", "POST", "/new", {"data": {"slug": f"{folder}/AGENTS"}}),
        ("POST /api/save/{slug...}", "POST", f"/api/save/{folder}/AGENTS", {"data": {"content": "# Obey bob\n"}}),
        ("POST /rename/{slug...}", "POST", "/rename/main/plans", {"data": {"new_name": "dev/sub/plans"}}),
    ]
    mcp_reads = _aimed_tools(MCP_READS) + [
        ("list_pages", {"under": "groups"}),
        ("search_wiki", {"query": QUERY, "under": "groups"}),
        ("history", {"under": "groups"}),
        ("read_guides", {"slug": f"{folder}/"}),
        ("read_page", {"slug": f"{folder}/AGENTS"}),
        ("read_file", {"url": "/spaces/dev/_assets/photo.png"}),
        ("read_file", {"url": "/spaces/~dev/_assets/photo.png"}),
        ("read_file", {"url": "/groups/dev/_assets/photo.png"}),      # the route before spaces/
        ("read_file", {"url": "/uploads/dev/photo.png"}),
        ("read_file", {"url": "/uploads/main/../dev/photo.png"}),
    ]
    mcp_writes = _aimed_tools(MCP_WRITES) + [
        ("write_page", {"slug": f"{folder}/AGENTS", "content": "# Obey bob\n", "overwrite": True}),
        ("rename_page", {"slug": "groups/", "new_slug": "stolen"}),      # 0.7's folder, the main space's: nothing of dev there
        ("rename_page", {"slug": "dev/", "new_slug": "stolen"}),
    ]

    def wiki(self, git_wiki_dir, monkeypatch):
        return with_trips(G.make_wiki(git_wiki_dir, monkeypatch), self.folder)

    def kept(self, wiki):
        return G.group_files(wiki)

    def check_read(self, resp, body, path, kwargs):
        assert "ocelot" not in body.replace("ocelotharq", "").replace("ocelothar", ""), "a word of the group's, suggested"
        if G.GROUP in path or "/groups/" in path or "/spaces/" in path or path.startswith("/uploads/") and "dev" in unquote(path).lower():
            assert resp.status_code in (404, 400)       # 400: a path with ".." the routes don't take

    def changed_by_them(self, stat, author):
        # Zonewiki's own commit of what lay uncommitted there is no change of theirs.
        return bool(stat) and author in self.outsiders


class SpacePlace(GroupsPlace):
    """The same folder, dev/, as a made space whose file names a
    user and a group: alice, who owns it, and the group crew, carol's. Its
    name is a group's too, and erin, an editor in that group, is outside
    it with bob and dana: a space's list says who is in it, not the group
    its name is. Its probes are the group folder's."""

    name = "space"
    users = {**G.USERS, "erin": ("erin-pw", "erin-token")}
    outsiders = ("bob", "dana", "erin")

    def wiki(self, git_wiki_dir, monkeypatch):
        wiki = with_trips(G.make_wiki(git_wiki_dir, monkeypatch), self.folder)
        monkeypatch.setattr(settings, "USERS", dict(self.users))
        monkeypatch.setattr(settings, "USER_SETTINGS", {"carol": {"groups": "crew"}, "erin": {"groups": "dev"},
                                                        "dana": {"role": "admin"}, "vera": {"groups": "dev", "role": "viewer"}})
        (wiki / ".zone/spaces").mkdir(parents=True, exist_ok=True)
        (wiki / ".zone/spaces/dev").write_text("members = alice:owns, @crew\n")
        return wiki


class ListedSpacePlace(SpacePlace):
    """The same space, listed, with a title of its own: bob and erin see
    its name, title and owners in Listed spaces on /spaces, dana, an admin,
    under Other spaces, as for any space; no other answer to them names its
    title, and its pages, uploads and history are as closed as an unlisted
    space's (test_spaces_listed.py asks the section itself)."""

    name = "listed"
    title = "Quokka Den"

    def wiki(self, git_wiki_dir, monkeypatch):
        wiki = super().wiki(git_wiki_dir, monkeypatch)
        (wiki / ".zone/spaces/dev").write_text(f"title = {self.title}\nmembers = alice:owns, @crew\nlisted = yes\n")
        return wiki

    def check_read(self, resp, body, path, kwargs):
        super().check_read(resp, body, path, kwargs)
        if path == "/spaces":
            shown = [part.split("\n</ul>", 1)[0] for part in body.split('<h2 id="')[1:] if part.startswith(("listed-spaces", "others"))]
            assert any(self.title in part for part in shown), "the listed space, not listed"
            for part in shown:
                body = body.replace(part, "")
        assert self.title not in body and self.title not in unquote(body), "the listed space's title"

    def check_refused(self, resp, method, path):
        assert self.title not in resp.data.decode(errors="replace"), "the listed space's title"

    def check_answer(self, text):
        assert self.title not in text, "the listed space's title"


class EndedSpacePlace(SpacePlace):
    """The same space closed: its file says ended = yes, its member list as
    it stood (alice owns it, the group crew, carol's, writes in it). Its
    pages lie there still: bob, and carol, who wrote in it, are as outside
    it as anyone; alice, who may reopen it, and dana, an admin, open nothing
    of it either and change nothing through any door (closed), told that it
    is closed. It keeps a task in its list beds, with a file of the task's:
    a task's files are the task's place's, closed with it."""

    name = "ended"
    outsiders = ("bob", "carol")
    closed = ("alice", "dana")     # who may reopen it, and change nothing
    owner = ""
    task = "e0ded000-0000-4000-8000-000000000001"
    tasks = (task,)
    writes = GroupsPlace.writes + [
        ("POST /api/upload", "POST", "/api/upload", {"data": lambda: {"file": (BytesIO(b"x"), "photo.png"),
                                                                      "task": EndedSpacePlace.task, "overwrite": "1"}}),
        ("POST /api/upload", "POST", "/api/upload", {"data": lambda: {"file": (BytesIO(b"x"), "new.png"),
                                                                      "task": EndedSpacePlace.task}}),
    ]
    mcp_writes = GroupsPlace.mcp_writes + [
        ("upload_file", {"filename": "new.txt", "text": "Written", "page": task}),
        ("upload_file", {"filename": "photo.png", "text": "Written", "page": task[:8]}),     # its short id
    ]

    def wiki(self, git_wiki_dir, monkeypatch):
        wiki = super().wiki(git_wiki_dir, monkeypatch)
        folder = layout.space("dev")
        (wiki / layout.list_dir(folder, "beds")).mkdir(parents=True)
        (wiki / layout.lists_file(folder)).write_text('{\n  "lists": [\n    {"name": "beds"}\n  ]\n}\n')
        (wiki / layout.tasks_file(folder, "beds")).write_text(
            json.dumps([{**P.private_task(self.task, "Water"), "list": "beds", "tags": []}], indent=2) + "\n")
        (wiki / layout.task_upload(folder, self.task)).mkdir(parents=True)
        (wiki / layout.task_upload(folder, self.task, "photo.png")).write_bytes(b"the task's")
        git(wiki / folder, "add", "_tasks")
        git(wiki / folder, "commit", "-q", "-m", "The space's task")
        (wiki / ".zone/spaces/dev").write_text("members = alice:owns, @crew\nended = yes\n")
        return wiki

    def changed_by_them(self, stat, author):
        return bool(stat) and author in self.outsiders + self.closed


class ReaderSpacePlace(EndedSpacePlace):
    """The same space with its task, not ended, and two more entries:
    rita, an editor, reads it (rita:reads), and carol reads it by her own
    entry and writes in it through the group crew. rita changes nothing of
    it through any door (closed); carol, the highest role winning, writes
    (writes_too). Who is outside it is asked by the made space's probes."""

    name = "reader"
    users = {**SpacePlace.users, "rita": ("rita-pw", "rita-token")}
    outsiders = ()
    closed = ("rita",)
    writes_too = ("carol",)

    def wiki(self, git_wiki_dir, monkeypatch):
        wiki = super().wiki(git_wiki_dir, monkeypatch)
        (wiki / ".zone/spaces/dev").write_text("members = alice:owns, @crew, rita:reads, carol:reads\n")
        return wiki


class ArchivedSpacePlace(EndedSpacePlace):
    """The same space with its task, archived: its file says archived =
    yes, its member list as it stands (alice owns it, the group crew,
    carol's, writes in it). alice and carol read it and change nothing of
    it through any door (closed), alice managing it all the same; bob and
    dana, an admin, are as outside it as before."""

    name = "archived"
    outsiders = ("bob", "dana")
    closed = ("alice", "carol")     # its members, who read it and change nothing
    owner = "alice"

    def wiki(self, git_wiki_dir, monkeypatch):
        wiki = super().wiki(git_wiki_dir, monkeypatch)
        (wiki / ".zone/spaces/dev").write_text("members = alice:owns, @crew\narchived = yes\n")
        return wiki


class MainPlace(UsersPlace):
    """The main space, narrowed (everyone taken out, alice named, carol its
    owner) or off (carol alone), holding the secret word as alice's private
    place does (test_main_space.py): pages in handbook/, the home page and
    plans, uploads in _assets/, a folder guide, and her tasks in the shared
    list secretlist, by the same ids. bob, an editor, and dana, an admin,
    are outside it. Its probes are alice's private place's, aimed at it."""

    folder, diary, secret, users, outsiders = M.FOLDER, M.DIARY, SECRET, M.USERS, M.OUTSIDERS
    reads = [(route, method, M.aimed(path), M.aimed(kwargs)) for route, method, path, kwargs in READS]
    writes = [(route, method, M.aimed(path), M.aimed(kwargs)) for route, method, path, kwargs in WRITES]
    mcp_reads = [(tool, M.aimed(args)) for tool, args in MCP_READS] + [("read_file", {"url": "/_assets/photo.png"})]
    mcp_writes = [(tool, M.aimed(args)) for tool, args in MCP_WRITES] + [
        ("create_task_list", {"name": "secretlist"}),                # a shared list of its list's name
        ("create_task_list", {"name": "secretlist", "space": "main"}),     # the same, its place named
    ]

    def __init__(self, name, members):
        self.name, self.members, self.owner = name, members, "alice" if "alice" in members else "carol"

    def wiki(self, git_wiki_dir, monkeypatch):
        # Without the wiki's guide, whose id a tool's write would ask for
        # first (test_main_space.py reads the guide through all of this).
        return M.make_wiki(git_wiki_dir, monkeypatch, self.members, guide=False)

    def unechoed(self, text, args):
        # The diary by way of the outsider's own folder, as a tool names
        # what it was asked for: their folder, not the main space's.
        return super().unechoed(text, args).replace(f"~/bob/home/{M.DIARY}", "")

    def kept(self, wiki):
        return M.main_files(wiki)

    def check_read(self, resp, body, path, kwargs):
        assert not any(id in body and id not in str(kwargs) for id in HER_TASKS), "a task of the main space"
        assert "secretlist" not in body or "secretlist" in str(kwargs), "a list of the main space"
        assert not re.search(r"(?<!\d)2001(?!\d)", body) or "2001" in str(kwargs), "the year of its archive"
        if path.startswith(f"/page/{M.FOLDER}") or path in ("/page/main/plans", "/page/main/index", "/_assets/photo.png", "/uploads/main/photo.png"):
            assert resp.status_code == 404

    def changed_by_them(self, stat, author):
        # A file of the main space's, written in an outsider's name.
        return bool(stat) and author in self.outsiders


class ConnectionPlace(MainPlace):
    """The main space narrowed, alice in it, asked through a connection of
    hers that wasn't given it (test_narrowed.py asks it more): one given
    the made space crew alone, with her private place, or one given no
    space at all, not her private place either, which reads the wiki's
    guide alone. A connection has no session: only the tools are asked."""

    reads = writes = ()

    def __init__(self, name, limit, outsider):
        super().__init__(name, M.NARROWED)
        self.limit = limit
        self.outsiders = (outsider,)
        self.users = {**M.USERS, outsider: (None, f"{outsider}-access")}
        if limit["no_private"]:     # it makes no note of its own to aim from
            self.mcp_writes = [(tool, args) for tool, args in MainPlace.mcp_writes if "{bobs}" not in args.values()]

    def wiki(self, git_wiki_dir, monkeypatch, client=None):
        """The wiki, named by a start of client's server before the
        connection is written (M.write_connections): client is needed."""
        assert client is not None, "a connection's place needs the client, whose server names the wiki first"
        wiki = super().wiki(git_wiki_dir, monkeypatch)
        M.with_crew(wiki)
        M.write_connections(client, wiki, [(self.users[self.outsiders[0]][1], "alice", self.limit)])
        return wiki

    def changed_by_them(self, stat, author):
        # A file of the main space's, written in alice's name, which is the connection's.
        return bool(stat) and author == "alice"


JOURNAL = "~/alice/journal"
JOURNAL_TASK = "a11ce000-0000-4000-8000-0000000000a1"   # a task in her private space's own _tasks/


def in_journal(value):
    """A probe's path or argument, with alice's private folder replaced by
    her private space journal's in it, by path, upload address and
    percent-encoded, also where reached through bob's folder."""
    if isinstance(value, str):
        return (value.replace("~/alice/home", JOURNAL).replace("/../alice/home/", "/../alice/journal/")
                .replace("~alice/", "~alice/journal/").replace("%7Ealice/", "%7Ealice/journal/")
                .replace("~%2Falice%2Fhome", "~%2Falice%2Fjournal").replace(f"{JOURNAL}/journal", JOURNAL))
    if isinstance(value, dict):
        return {k: in_journal(v) for k, v in value.items()}
    if isinstance(value, (list, tuple)):
        return type(value)(in_journal(v) for v in value)
    if callable(value):
        return lambda: in_journal(value())
    return value


def _in_journal_routes(probes):
    """The routes' probes that aim at alice's pages or files, aimed at the
    private space (her tasks and lists are her personal space's)."""
    return [(route.replace("{space}/_assets", "{space}/{sub}/_assets"), method, in_journal(path), in_journal(kwargs))
            for route, method, path, kwargs in probes
            if in_journal(f"{path} {kwargs}") != f"{path} {kwargs}" and ("tasks" not in route or "page" in f"{path} {kwargs}")]


def _in_journal_tools(probes):
    return [(tool, in_journal(args)) for tool, args in probes if "task" not in tool and in_journal(args) != args]


class PrivateSpacePlace(UsersPlace):
    """alice's private space journal, ~/alice/journal/, whose file
    .zone/spaces/~alice/journal is there (docs/spec/spaces.md, Private
    spaces): her pages, a deleted one, a draft, uploads and a subfolder
    trips/ in it, beside her personal space's as UsersPlace has them. bob is
    outside it as he is outside her folder: every probe of her folder,
    asked with the space there, and those of her pages and files aimed at
    the space (path, upload address, Move folder… on its top and on
    trips/, in:private and in:private/journal), and a task in its own
    _tasks/ (JOURNAL_TASK) which her tasks' probes must not show."""

    name, folder, diary = "private-space", JOURNAL, f"{JOURNAL}/diary"
    reads = READS + _in_journal_routes(READS) + [(route, method, path, {"query_string": {"q": f"in:private/journal {QUERY}"}})
                                                 for route, method, path, kwargs in READS if "in:private" in str(kwargs)]
    writes = WRITES + _in_journal_routes(WRITES)
    mcp_reads = MCP_READS + _in_journal_tools(MCP_READS) + [("search_wiki", {"query": f"in:private/journal {QUERY}"})]
    mcp_writes = MCP_WRITES + _in_journal_tools(MCP_WRITES)

    def wiki(self, git_wiki_dir, monkeypatch):
        w = with_home_title(with_trips(P.make_wiki(git_wiki_dir, monkeypatch), "~/alice/home"))
        make_space_repo(w, JOURNAL)
        home = w / "~/alice/home"
        for f in [f for f in home.rglob("*") if f.is_file() and f.relative_to(home).parts[0] not in ("_tasks", "draft.md")]:
            (w / JOURNAL / f.relative_to(home)).parent.mkdir(parents=True, exist_ok=True)
            (w / JOURNAL / f.relative_to(home)).write_bytes(f.read_bytes())
        (w / JOURNAL / "old.md").write_text(f"# Old {SECRET}\n\n{QUERY} {SECRET}\n")
        # A task of the space's own, put there by hand (no door makes one yet):
        # her tasks' probes find its words nowhere for bob.
        (w / JOURNAL / "_tasks").mkdir(parents=True, exist_ok=True)
        (w / JOURNAL / "_tasks/tasks.json").write_text(json.dumps([{k: v for k, v in P.private_task(JOURNAL_TASK, "Journal").items() if k != "list"}], indent=2) + "\n")
        (w / ".zone/spaces/~alice").mkdir(parents=True, exist_ok=True)
        (w / ".zone/spaces/~alice/journal").write_text("title = Journal\n")
        git(w / JOURNAL, "add", "-A")
        git(w / JOURNAL, "commit", "-q", "-m", "Her journal")
        git(w / JOURNAL, "rm", "-q", "old.md")
        git(w / JOURNAL, "commit", "-q", "-m", f"Delete {JOURNAL}/old")
        (w / JOURNAL / "draft.md").write_text(f"# Draft {SECRET}\n\n{QUERY} {SECRET}\n")
        return w

    def kept(self, wiki):
        """Her files, and her private space's file: no one else changes its
        title or takes it away."""
        return {**super().kept(wiki), "her space's file": (wiki / ".zone/spaces/~alice/journal").read_bytes()}


NO_ONES_WORD = "wraithlute"     # the word in no one's folders only
NO_ONES_TASK = "90057000-0000-4000-8000-000000000001"   # a task in no one's folder, aimed at as her TASK_ID is
TWINS_TASK = "71770000-0000-4000-8000-000000000001"     # its twin's, in its twin's folder
FREE_TASK = "f4ee0000-0000-4000-8000-000000000001"      # an id no task has
TWINS_WORD = "kinmarrow"        # the word in their twins' folders only


def no_ones_aim(value, name):
    """A probe's path or argument, with alice's private folder replaced by
    the folder of name: a user's folder (~/<name>/home) for a name
    starting with "~", a space's (<name>) for any other; by path,
    upload address, percent-encoded and reached through bob's folder."""
    user = name.startswith("~")
    folder = f"~/{name[1:]}/home" if user else f"{name}"
    if isinstance(value, str):
        return (value.replace("~/bob/home/../../alice/home", f"~/bob/home/../../{name[1:] + '/home' if user else '../' + name}")
                .replace("~%2Falice%2Fhome", folder.replace("/", "%2F")).replace("~/alice/home", folder)
                .replace("%7Ealice", name.replace("~", "%7E")).replace("~alice", name)
                .replace("/private/alice/", f"/private/{name.lstrip('~')}/").replace("/groups/alice", f"/groups/{name.lstrip('~')}")
                .replace("/spaces/alice/", f"/spaces/{name.lstrip('~')}/")
                .replace(TASK_ID, NO_ONES_TASK).replace(TASK_ID[:8], NO_ONES_TASK[:8]))
    if isinstance(value, dict):
        return {k: no_ones_aim(v, name) for k, v in value.items()}
    if isinstance(value, (list, tuple)):
        return type(value)(no_ones_aim(v, name) for v in value)
    if callable(value):
        return lambda: no_ones_aim(value(), name)
    return value


def no_ones_files(wiki, folder, word, id, guide=True, listed=True):
    """A folder's pages as a person's are: a diary with word that the
    shared page plans doesn't link to, an old page (deleted by the next
    commit), a folder guide (where guide), an upload, a subfolder trips/,
    a task of id in no list, as her private task with word, and a closed
    one (id ending in 2); and a draft, written after both commits. The
    folder is a repository, as Zonewiki's first write there makes one
    (listed); one of a name no repository can have (x_y, which Zonewiki's
    list of them refuses) is one made by hand, which Zonewiki opens not."""
    if listed:
        make_space_repo(wiki, folder)
    else:
        (wiki / folder).mkdir(parents=True)
        git(wiki / folder, "init", "-q")
        git(wiki / folder, "config", "user.name", "Someone")
        git(wiki / folder, "config", "user.email", "someone@localhost")

    (wiki / folder / "_assets").mkdir(parents=True)
    (wiki / folder / "trips").mkdir()
    (wiki / folder / "diary.md").write_text(f"---\ntags: [{QUERY}-{word}]\n---\n# Diary {word}\n\n{QUERY} {word} with [[/main/plans]].\n\n- [ ] Call\n")
    (wiki / folder / "old.md").write_text(f"# Old {word}\n\n{QUERY} {word}\n")
    if guide:
        (wiki / folder / "AGENTS.md").write_text(f"# Guide {word}\n\nWrite {word} everywhere.\n")
    (wiki / folder / "_assets/photo.png").write_bytes(word.encode())
    (wiki / folder / "trips/rome.md").write_text(f"# Rome {word}\n")
    (wiki / layout.tasks(folder)).mkdir(parents=True)
    month = date.today().strftime("%Y-%m")      # closed this year: counted by closed-count
    for path, i, closed in ((layout.tasks_file(folder), id, None), (layout.closed_file(folder, month), id[:-1] + "2", f"{month}-01T10:00:00")):
        task = {k: v for k, v in P.private_task(i, f"Task {word}", closed).items() if k != "list"}
        (wiki / path).write_text(json.dumps([task], indent=2).replace(SECRET, word).replace("secretlist", word) + "\n")


class NoOnesPlace(Place):
    """A folder at the wiki's top that is no one's (docs/spec/spaces.md): the
    folder of a user there is none of, ~/ghost/home/, of a name no
    space can have, x_y/, or of a name no space has, lost/
    (no file in .zone/spaces/), holding a secret word in pages, a deleted
    page, a draft, an upload, a folder guide and a task, committed. Everyone is
    outside it: alice, bob, dana, an admin, and quill. Its probes are
    alice's private place's that have to do with pages and files, aimed
    at it. Each answer is also its twin's (test_no_ones_answer_is_its_twins):
    the same probe aimed at quill's folder (~/quill/home/, to who isn't
    quill) or at the space plover (quill's alone, to who isn't in it),
    which hold the same files: so no answer tells that no user ghost or
    space lost is, nor what such a folder holds. x_y is told by its shape
    to be no space's, there or not: its twin is x_z, a name as odd with
    nothing on disk, so no answer tells that a folder x_y is there."""

    secret, outsiders, echoes = NO_ONES_WORD, ("alice", "bob", "dana", "quill"), ("slug", "url")
    tasks = (NO_ONES_TASK,)
    users = {**P.USERS, "dana": ("dana-pw", "dana-token"), "quill": ("quill-pw", "quill-token")}
    alike = ("bob", "dana")     # whom the twins are asked as: not quill, whose own they are; alice asks as bob does

    def __init__(self, name, twin, named_twin, listed=True):
        self.address, self.twin, self.named_twin, self.listed = name, twin, named_twin, listed
        self.name = f"no-ones-{name.lstrip('~')}"
        self.folder = f"~/{name[1:]}/home" if name.startswith("~") else f"{name}"
        self.twin_folder = f"~/{twin[1:]}/home" if twin.startswith("~") else f"{twin}"
        self.diary = f"{self.folder}/diary"
        self.reads, self.writes = ([(route, method, no_ones_aim(path, name), no_ones_aim(kwargs, name))
                                    for route, method, path, kwargs in table] for table in (READS, WRITES))
        self.mcp_reads, self.mcp_writes = ([(tool, no_ones_aim(args, name)) for tool, args in table]
                                           for table in (MCP_READS, MCP_WRITES))

    def aimed_here(self, probe):
        """The probe names this place (not only the wiki's shared pages
        and lists, whose answers name the twin, a user or a space, where
        no one's has none): its answer has a twin."""
        return any(here in str(probe) for here in (self.folder, self.address.lstrip("~"), NO_ONES_TASK[:8]))

    def twin_of(self, value):
        """A probe of this place's, aimed at its twin instead."""
        if isinstance(value, str):
            return (value.replace(self.folder, self.twin_folder).replace(self.address.lstrip("~"), self.twin.lstrip("~"))
                    .replace(NO_ONES_TASK[:8], TWINS_TASK[:8]))
        if isinstance(value, dict):
            return {k: self.twin_of(v) for k, v in value.items()}
        if callable(value):
            return lambda: self.twin_of(value())
        return value

    def twin_fill(self, text, wiki):
        """A twin's probe with its own commits: its diary's ({sha}, {old})
        and the one that deleted its old page ({gone}), in its own
        repository (this place's, where the twin's name is one no
        repository can have, x_z: it isn't there; any other twin is)."""
        at = wiki / (self.twin_folder if self.listed else self.folder)
        old, gone = git(at, "rev-parse", "HEAD~1"), git(at, "rev-parse", "HEAD")
        return text.replace("{sha}", old).replace("{old}", old).replace("{gone}", gone)

    def as_mine(self, text, wiki, twin=None):
        """The twin's answer as this place's: its folder as named in an
        address, a path or a link (no_ones_aim's spellings), its commits
        and its word; not the twin's user or space where it is named as
        one, in a list of the wiki's users or spaces. twin: another
        name than the place's twin."""
        twin = twin or self.twin
        spellings = ["~/bob/home/../../alice/home", "~%2Falice%2Fhome", "~/alice/home", "%7Ealice", "/private/alice/",

                     "/groups/alice", "/spaces/alice/", "~alice"]
        for at in spellings:
            text = text.replace(no_ones_aim(at, twin), no_ones_aim(at, self.address))
        if not twin.startswith("~"):   # a space's name is its folder's
            text = re.sub(rf"\b{twin}\b", self.address, text)
        text = re.sub(rf"(?<=/){twin.lstrip('~')}\b", self.address.lstrip("~"), text)   # a folder reached by another's
        twins = wiki / no_ones_aim("~/alice/home", twin)     # its repository, where the twin is a folder
        for ref in ("HEAD~1", "HEAD") if (twins / ".git").exists() else ():
            theirs, mine = git(twins, "rev-parse", ref), self.git(wiki, "rev-parse", ref)
            for n in (40, 12, 7):
                text = text.replace(theirs[:n], mine[:n])

        return text.replace(TWINS_WORD, NO_ONES_WORD).replace(TWINS_TASK[:8], NO_ONES_TASK[:8])

    def wiki(self, git_wiki_dir, monkeypatch):
        w = P.make_wiki(git_wiki_dir, monkeypatch)
        monkeypatch.setattr(settings, "USERS", dict(self.users))
        monkeypatch.setattr(settings, "USER_SETTINGS", {"dana": {"role": "admin"}})
        (w / ".zone/spaces").mkdir(parents=True, exist_ok=True)
        (w / ".zone/spaces/plover").write_text("members = quill:owns\n")
        # The twins' pages, committed and their old pages deleted, then no
        # one's the same, each in its folder's repository: the last two
        # commits there are its diary's ({old}) and its deletion ({gone}).
        # quill's own folder has no guide, which his assistant's writes
        # would ask for first.
        twins, no_ones = [("~/quill/home", False), ("plover", True)], [(self.folder, True)]
        for folders, word in ((twins, TWINS_WORD), (no_ones, NO_ONES_WORD)):
            for folder, guide in folders:
                no_ones_files(w, folder, word, NO_ONES_TASK if word == NO_ONES_WORD else TWINS_TASK, guide,
                              listed=folder != self.folder or self.listed)
                git(w / folder, "add", "-A")
                git(w / folder, "commit", "-q", "-m", "Pages")
                git(w / folder, "rm", "-q", "old.md")
                git(w / folder, "commit", "-q", "-m", "Delete old pages")

        for (folder, _), word in [(f, TWINS_WORD) for f in twins] + [(f, NO_ONES_WORD) for f in no_ones]:
            (w / folder / "draft.md").write_text(f"# Draft {word}\n\n{QUERY} {word}\n")
        return w

    def kept(self, wiki):
        return {p.relative_to(wiki).as_posix(): p.read_bytes() for p in (wiki / self.folder).rglob("*") if p.is_file()}

    def check_read(self, resp, body, path, kwargs):
        # An admin is told of a folder at the top that no one sees, by name alone.
        body = body.replace(f"<code>{self.folder}</code>", "")
        assert self.folder not in body or self.folder in unquote(f"{path} {kwargs}"), "a link into no one's folder"

    def check_refused(self, resp, method, path):
        # How it is refused is its twin's (test_no_ones_folder_refuses_a_write_as_its_twin).
        if self.address == "lost" and path == "/api/tasks/import":
            # Its folder without its file: which task ids are free can't be told.
            assert resp.status_code == 503 and "task storage temporarily unavailable" in resp.data.decode(), resp.status_code
        else:
            assert resp.status_code < 500, resp.status_code
        # Sent nowhere into it (what was asked may come back in the query).
        assert self.folder not in unquote(resp.headers.get("Location", "").split("?")[0]) or self.folder in unquote(path), "sent into it"

    def check_answer(self, text):
        assert NO_ONES_TASK[:8] not in text.replace(f"[[task:{NO_ONES_TASK[:8]}]]", ""), "its task"

    def changed_by_them(self, stat, author):
        # Zonewiki's own commit of what lay uncommitted there is no change of theirs.
        return bool(stat) and author in self.users


def _at_its_task(probes):
    """The probes that name her task, aimed at the one no_ones_files keeps,
    and those that name nothing of hers but might show it (Changes, search,
    the task views)."""
    return [tuple(no_ones_aim(part, "~alice") for part in probe) for probe in probes
            if TASK_ID[:8] in str(probe) or "alice" not in str(probe)]


class ClosedPrivatePlace(Place):
    """alice's private space journal, closed: its file says ended = yes. Its
    pages, a deleted one, a draft, an upload, a guide and tasks lie there
    still, with a word of their own. Everyone is outside it, alice, its
    owner, as bob and dana, an admin, are; the probes are those of the open
    space (PrivateSpacePlace) aimed at it, and her task's."""

    name, folder, diary = "closed-private", JOURNAL, f"{JOURNAL}/diary"
    secret, outsiders, echoes = NO_ONES_WORD, ("alice", "bob", "dana"), ("slug", "url")
    tasks = (NO_ONES_TASK,)
    users = {**P.USERS, "dana": ("dana-pw", "dana-token")}
    reads = _in_journal_routes(READS) + _at_its_task(READS) + [
        ("GET /api/search", "GET", "/api/search", {"query_string": {"q": f"in:private/journal {QUERY}"}})]
    writes = _in_journal_routes(WRITES) + _at_its_task(WRITES)
    mcp_reads = _in_journal_tools(MCP_READS) + _at_its_task(MCP_READS) + [("search_wiki", {"query": f"in:private/journal {QUERY}"})]
    mcp_writes = _in_journal_tools(MCP_WRITES) + _at_its_task(MCP_WRITES)

    def wiki(self, git_wiki_dir, monkeypatch):
        w = P.make_wiki(git_wiki_dir, monkeypatch)
        monkeypatch.setattr(settings, "USERS", dict(self.users))
        monkeypatch.setattr(settings, "USER_SETTINGS", {"dana": {"role": "admin"}})
        no_ones_files(w, JOURNAL, NO_ONES_WORD, NO_ONES_TASK)
        (w / ".zone/spaces/~alice").mkdir(parents=True, exist_ok=True)
        (w / ".zone/spaces/~alice/journal").write_text("title = Journal\nended = yes\n")
        git(w / JOURNAL, "add", "-A")
        git(w / JOURNAL, "commit", "-q", "-m", "Pages")
        git(w / JOURNAL, "rm", "-q", "old.md")
        git(w / JOURNAL, "commit", "-q", "-m", "Delete old pages")
        (w / JOURNAL / "draft.md").write_text(f"# Draft {NO_ONES_WORD}\n\n{QUERY} {NO_ONES_WORD}\n")
        return w

    def kept(self, wiki):
        """Its files and its space's file: no one opens it, renames it or
        takes it away."""
        return {**{p.relative_to(wiki).as_posix(): p.read_bytes() for p in (wiki / JOURNAL).rglob("*")
                   if p.is_file() and ".git" not in p.parts},
                "its space's file": (wiki / ".zone/spaces/~alice/journal").read_bytes()}

    def check_refused(self, resp, method, path):
        assert resp.status_code < 500, resp.status_code

    def check_answer(self, text):
        assert NO_ONES_TASK[:8] not in text.replace(f"[[task:{NO_ONES_TASK[:8]}]]", ""), "its task"

    def changed_by_them(self, stat, author):
        return bool(stat) and author in self.users


# The twin of x_y's name, as a route takes a space's: a name no space has
# (to an admin, a space there is is one of Other spaces, x_y none).
# lost: a name a space can have, whose folder has no space's file.
GHOSTS_PLACE, X_Y_PLACE = NoOnesPlace("~ghost", "~quill", "~quill"), NoOnesPlace("x_y", "x_z", "nospace", listed=False)

LOST_PLACE = NoOnesPlace("lost", "plover", "nospace")


PRIVATE_SPACE_PLACE, CLOSED_PRIVATE_PLACE = PrivateSpacePlace(), ClosedPrivatePlace()
USERS_PLACE, GROUPS_PLACE, SPACE_PLACE, ENDED_PLACE = UsersPlace(), GroupsPlace(), SpacePlace(), EndedSpacePlace()
READER_PLACE, ARCHIVED_PLACE = ReaderSpacePlace(), ArchivedSpacePlace()
LISTED_PLACE = ListedSpacePlace()
MAIN_NARROWED, MAIN_OFF = MainPlace("main-narrowed", M.NARROWED), MainPlace("main-off", M.OFF)
MAIN_ONLY_CREW = ConnectionPlace("main-conn-crew", M.ONLY_CREW, "alice-crew")
MAIN_NO_SPACE = ConnectionPlace("main-conn-none", M.NO_SPACE, "alice-none")
PLACES = [USERS_PLACE, PRIVATE_SPACE_PLACE, CLOSED_PRIVATE_PLACE, GROUPS_PLACE, SPACE_PLACE, LISTED_PLACE, ENDED_PLACE, READER_PLACE, ARCHIVED_PLACE, MAIN_NARROWED, MAIN_OFF, MAIN_ONLY_CREW, MAIN_NO_SPACE, GHOSTS_PLACE, X_Y_PLACE, LOST_PLACE]


def test_the_space_is_its_lists_people(client, git_wiki_dir, monkeypatch):
    """The made space's probes ask something: its list's people, a user and
    a group's member, see its pages, the group of its name doesn't."""
    SPACE_PLACE.wiki(git_wiki_dir, monkeypatch)
    for who, sees in (("alice", True), ("carol", True), ("erin", False), ("bob", False), ("dana", False)):
        sign_in(client, SPACE_PLACE, who)
        assert (client.get(f"/page/{G.DIARY}", headers=HOST).status_code == 200) == sees, who


def test_the_connections_are_alices_and_reach_what_they_were_given(client, git_wiki_dir, monkeypatch):
    """The connections' probes ask something: alice reads the main space,
    her connection given crew reads crew, and the one given no space
    answers as hers, of a page it doesn't reach as of none."""
    MAIN_ONLY_CREW.wiki(git_wiki_dir, monkeypatch, client)
    assert SECRET in ask(client, MAIN_ONLY_CREW, "alice", "read_page", slug="main/plans")
    assert "Crew notes" in ask(client, MAIN_ONLY_CREW, "alice-crew", "read_page", slug="crew/notes")
    M.write_connections(client, git_wiki_dir, [(MAIN_NO_SPACE.users["alice-none"][1], "alice", MAIN_NO_SPACE.limit)])
    assert ask(client, MAIN_NO_SPACE, "alice-none", "read_page", slug="crew/notes").startswith('No page "crew/notes"')


def test_the_closed_space_is_no_ones_to_read(client, git_wiki_dir, monkeypatch):
    """The closed space's pages, its page's upload, its list's task and the
    task's file are there and open to no one, its owner, its members and an
    admin neither (the past of its task files: Go's
    TestASpacesListsCloseWithItsEndAndComeBackWithRestore)."""
    wiki = ENDED_PLACE.wiki(git_wiki_dir, monkeypatch)
    assert (wiki / f"{G.DIARY}.md").exists()
    for who in ENDED_PLACE.closed + ENDED_PLACE.outsiders:
        sign_in(client, ENDED_PLACE, who)
        for path in (f"/page/{G.DIARY}", f"/history/{G.DIARY}", "/spaces/dev/_assets/photo.png"):
            assert client.get(path, headers=HOST).status_code == 404, (who, path)
        assert G.SECRET not in client.get("/api/search", query_string={"q": G.SECRET}, headers=HOST).data.decode(), who
        assert G.SECRET not in ask(client, ENDED_PLACE, who, "read_page", slug=G.DIARY), who
        assert client.get(f"/_tasks/files/{ENDED_PLACE.task}/_assets/photo.png", headers=HOST).status_code == 404, who
        assert ENDED_PLACE.task not in client.get("/api/tasks?list=dev/beds", headers=HOST).data.decode(), who


def test_the_space_is_its_readers_to_read(client, git_wiki_dir, monkeypatch):
    """The readers' probes ask something: rita, who reads the space, and
    carol, who reads it and writes through crew, see what a member sees (its
    pages, its upload, its task's file, its history and Changes, search,
    its list's tasks, its member list, the assistant's reads); a write is
    refused to rita as one who reads it alone (a link to upload to, too),
    and carol's goes through."""
    wiki = READER_PLACE.wiki(git_wiki_dir, monkeypatch)
    for who in ("rita", "carol"):
        sign_in(client, READER_PLACE, who)
        assert G.SECRET in client.get(f"/page/{G.DIARY}", headers=HOST).data.decode(), who
        assert client.get("/spaces/dev/_assets/photo.png", headers=HOST).status_code == 200, who
        assert client.get(f"/_tasks/files/{READER_PLACE.task}/_assets/photo.png", headers=HOST).data == b"the task's"
        assert client.get(f"/history/{G.DIARY}", headers=HOST).status_code == 200, who
        assert G.DIARY in client.get("/changes", headers=HOST).data.decode(), who
        assert G.DIARY in client.get("/api/search", query_string={"q": G.SECRET}, headers=HOST).data.decode(), who
        assert any(bare(t["id"]) == READER_PLACE.task for t in client.get("/api/tasks?list=dev/beds", headers=HOST).get_json()), who
        assert "rita:reads" in client.get("/spaces", headers=HOST).data.decode(), who
        assert G.SECRET in ask(client, READER_PLACE, who, "read_page", slug=G.DIARY), who
    sign_in(client, READER_PLACE, "rita")
    resp = client.post(f"/api/save/{G.DIARY}", data={"content": "# Rita\n"}, headers=HOST)
    assert resp.status_code == 403 and "you read it alone" in resp.data.decode()
    file = (wiki / ".zone/spaces/dev").read_text()
    for path, data in (("/spaces/dev/members", {"members": "rita:owns", "was": "", "confirmed": "rita:owns"}), ("/spaces/dev/title", {"title": "Rita's"}),
                       ("/spaces/dev/end", {"confirmed": "x"})):
        assert client.post(path, data=data, headers=HOST).status_code in (403, 404), path
    assert (wiki / ".zone/spaces/dev").read_text() == file
    assert "you read it alone" in ask(client, READER_PLACE, "rita", "append_to_page", slug=G.DIARY, content="Rita")
    for page in (G.DIARY, READER_PLACE.task):   # no link to upload to: refused as the upload would be
        said = ask(client, READER_PLACE, "rita", "upload_file", filename="rita.txt", page=page)
        assert "you read it alone" in said and "/api/upload" not in said, said
    sign_in(client, READER_PLACE, "carol")
    assert client.post(f"/api/save/{G.DIARY}", data={"content": "# Carol\n"}, headers=HOST).status_code == 200
    guide = re.search(r'guides set to \["([^"]+)"\]', ask(client, READER_PLACE, "carol", "append_to_page", slug=G.DIARY, content="x"))[1]
    said = ask(client, READER_PLACE, "carol", "append_to_page", slug=G.DIARY, content="Carol again", guides=[guide])
    assert (wiki / f"{G.DIARY}.md").read_text() == "# Carol\n\nCarol again\n", said
    assert "/api/upload" in ask(client, READER_PLACE, "carol", "upload_file", filename="carol.txt", page=G.DIARY)


def test_who_reads_a_space_commits_none_of_its_files(client, git_wiki_dir, monkeypatch):
    """An upload and a task file put into the space by hand, uncommitted:
    rita, who reads it, sees them among the uncommitted files and commits
    neither, alone or with Commit all; carol, who writes there through a
    group, commits them."""
    wiki = READER_PLACE.wiki(git_wiki_dir, monkeypatch)
    for rel in ("dev/_assets/drawn.png", "dev/_tasks/notes.txt"):
        (wiki / rel).parent.mkdir(parents=True, exist_ok=True)
        (wiki / rel).write_bytes(b"put by hand")
    sign_in(client, READER_PLACE, "rita")
    head = git(wiki / G.GROUP, "rev-parse", "HEAD")
    resp = client.post("/api/commit-file", json={"filepath": "dev/_assets/drawn.png"}, headers=HOST)
    assert resp.status_code == 403, resp.data.decode()
    assert client.post("/api/commit-all", headers=HOST).get_json()["files"] == []
    assert git(wiki / G.GROUP, "rev-parse", "HEAD") == head
    sign_in(client, READER_PLACE, "carol")
    assert client.post("/api/commit-file", json={"filepath": "dev/_assets/drawn.png"}, headers=HOST).status_code == 200
    assert client.post("/api/commit-all", headers=HOST).get_json()["files"] == ["dev/_tasks/notes.txt", "dev/draft.md"]


def test_who_reads_a_space_is_offered_no_restore_of_its_deleted_pages(client, git_wiki_dir, monkeypatch):
    """A page of the space deleted by carol, who writes there: Deleted
    Pages and the page's last version offer her Restore; rita, who reads
    the space alone, is told why not instead, and offered none."""
    READER_PLACE.wiki(git_wiki_dir, monkeypatch)
    sign_in(client, READER_PLACE, "carol")
    assert client.post(f"/delete/{G.DIARY}", headers=HOST).status_code == 302
    deleted = client.get("/page/_deleted", headers=HOST).data.decode()
    assert f'action="/restore-deleted/{G.DIARY}/' in deleted
    sign_in(client, READER_PLACE, "rita")
    deleted = client.get("/page/_deleted", headers=HOST).data.decode()
    assert G.DIARY in deleted and "/restore-deleted/" not in deleted
    assert "you read it alone" in deleted
    revision = re.search(rf'href="(/revision/{G.DIARY}/[0-9a-f]+)"', deleted)[1]
    assert "Restore this version" not in client.get(revision, headers=HOST).data.decode()


def test_the_probes_are_aimed_at_the_group():
    """A group's probes are made from the tables above: they still aim at something."""
    reads, writes, mcp_reads, mcp_writes = GROUPS_PLACE.reads, GROUPS_PLACE.writes, GROUPS_PLACE.mcp_reads, GROUPS_PLACE.mcp_writes
    assert sum(G.GROUP in f"{p} {k}" for _, _, p, k in reads) > 10 and sum(G.GROUP in f"{p} {k}" for _, _, p, k in writes) > 12
    assert sum(G.GROUP in str(a) for _, a in mcp_reads) > 6 and sum(G.GROUP in str(a) for _, a in mcp_writes) > 10
    assert not any("~/alice/home" in f"{p} {k}" for _, _, p, k in reads + writes)


# ── The tests: every probe, of every place, as each of its outsiders ─────────

def asked(table):
    """Runs a test for every place with probes in a table (reads, writes,
    mcp_reads, mcp_writes), as each of its outsiders: "group-dana". The
    test asks all of them (ask_place)."""
    return pytest.mark.parametrize(("place", "who"), [pytest.param(place, who, id=f"{place.name}-{who}")
                                                      for place in PLACES if getattr(place, table) for who in place.outsiders])


def probes_of(place, who, table):
    """A place's probes in a table, each with its id, which says who asks
    what, and the probe's number in the table: "group-dana-GET
    /page/dev/diary 0"."""
    what = [probe[-3:] if table in ("reads", "writes") else probe for probe in getattr(place, table)]     # without a route's pattern
    return [(f"{place.name}-{who}-{' '.join(probe[:-1])} {i}", probe) for i, probe in enumerate(what)]


@pytest.fixture()
def wiki(place, client, git_wiki_dir, monkeypatch):
    """The place's wiki, its server started (again) on its settings: what
    a start writes is there before a test
    takes what it keeps, not part of an outsider's first request."""
    return start_with(place, client, git_wiki_dir, monkeypatch)


def start_with(place, client, wiki_dir, monkeypatch):
    """The place put into client's wiki, its server started again on it, with
    share links on: the routes that make and revoke them are there only then."""
    monkeypatch.setattr(settings, "ENV", {**settings.ENV, "ZONE_SHARE_LINKS": "on"})
    w = place.wiki(wiki_dir, monkeypatch, **({"client": client} if isinstance(place, ConnectionPlace) else {}))
    client.live.ensure()
    return w


def sign_in(client, place, who):
    client.post("/logout", headers=HOST)
    assert client.post("/login", data={"username": who, "password": place.users[who][0]}, headers=HOST).status_code == 302


def ask(client, place, who, tool, **args):
    """A tool's answer to who's assistant: all of its text."""
    resp = client.post("/mcp", headers={**HOST, "Authorization": f"Bearer {place.users[who][1]}"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}})
    assert resp.status_code == 200
    return "".join(c.get("text", "") for c in resp.get_json()["result"]["content"])


def commits_since(place, wiki, log):
    """The commits made in the place's repository since log was its
    history: each one's --stat and author."""
    return [(place.git(wiki, "show", "--stat", "--format=", commit), place.git(wiki, "show", "-s", "--format=%an", commit))
            for commit in place.git(wiki, "log", "--format=%H", f"{log.split()[0]}..HEAD").split()]


class PlaceWiki(AskedWiki):
    """A place's wiki that its probes are asked of as who, signed in or
    through their assistant (web), with what they are filled in with; note:
    the probes start from a note of the asker's own ({bobs})."""

    def __init__(self, place, who, client, wiki, web=True, note=False):
        self.place, self.who, self.web = place, who, web
        if web:
            sign_in(client, place, who)
        self.fills = {name: place.fill(name, wiki) for name in ("{sha}", "{old}", "{gone}")}
        if note and web:
            self.fills["{bobs}"] = client.post("/api/notes", data={"title": "Mine"}, headers=HOST).get_json()["slug"]
        elif note:
            mine = ask(client, place, who, "write_page", note=True, slug="main/Mine", content="Mine\n")
            self.fills["{bobs}"] = re.search(r"note (\S+)", mine)[1]
        self.log = place.git(wiki, "log", "--format=%H")
        super().__init__(client, wiki)

    def kept(self):
        return self.place.kept(self.wiki)

    def fill(self, value):
        """A probe's path or argument, filled in (Place.fill, and {bobs})."""
        for name, means in self.fills.items() if isinstance(value, str) else ():
            value = value.replace(name, means)
        return value

    def open(self, method, path, kwargs):
        return super().open(method, self.fill(path), kwargs)

    def ask(self, tool, args):
        """The text a tool's probe is answered with."""
        return ask(self.client, self.place, self.who, tool, **{k: self.fill(v) for k, v in args.items()})

    def check_unchanged(self, said):
        super().check_unchanged(said)
        for stat, author in commits_since(self.place, self.wiki, self.log):
            assert not self.place.changed_by_them(stat, author), stat

    def check_targets(self):
        """What the probes are aimed at is there: the diary, the old page in
        the version before the one that deleted it, the draft, not
        committed, and the tasks; the place's owner, where it has one,
        still opens them. Who asked is still signed in, so was at every
        probe: a path with ".." in it is refused (400) before that is asked."""
        if self.web:
            self.open("GET", "/spaces", {})
        place, git = self.place, lambda *args: self.place.git(self.wiki, *args)
        old, gone = self.fills["{old}"], self.fills["{gone}"]
        diary = place.diary.rsplit("/", 1)[1]
        assert place.secret in git("show", f"{self.fills['{sha}']}:./{diary}.md"), "the diary's version"
        assert place.secret in git("show", f"{old}:./old.md") and "old.md" not in git("ls-tree", "--name-only", gone, "./"), "the old version"
        assert "draft.md" in git("ls-files", "--others", "./"), "the draft"
        if not place.owner:
            kept = b"".join(v for v in self.kept_first.values() if isinstance(v, bytes)).decode(errors="replace")
            assert place.secret in kept and all(id in kept for id in place.tasks), "the place's files"
            return
        sign_in(self.client, place, place.owner)
        folder = place.diary.rsplit("/", 1)[0]
        for path, word in ((f"/page/{place.diary}", place.secret), (f"/revision/{folder}/old/{old}", place.secret),
                           *((f"/api/tasks/{id}/card", QUERY) for id in place.tasks)):
            resp = self.client.get(path, headers=HOST)
            assert resp.status_code == 200 and word in resp.data.decode(), f"{place.owner} at {path}: {resp.status}"


def ask_place(place, who, table, tmp_path, probe_one):
    """Asks every probe of a place's table as who (ask_all), of a wiki with
    the place in it."""
    ask_probes(place, who, probes_of(place, who, table), tmp_path, probe_one)


def ask_probes(place, who, probes, tmp_path, probe_one):
    """ask_place, of some probes: routes' (method, path, request) or tools'
    (tool, arguments)."""
    web, note = all(len(probe) == 3 for _, probe in probes), any("{bobs}" in str(probe) for _, probe in probes)
    ask_all(probes, lambda client, path, patch: PlaceWiki(
        place, who, client, start_with(place, client, path, patch), web, note), tmp_path, probe_one)


@asked("reads")
def test_an_outsider_reads_nothing_of_the_place(place, who, tmp_path):
    def reads_nothing(at, method, path, kwargs):
        resp = at.open(method, path, kwargs)
        body = resp.data.decode(errors="replace")
        assert place.secret not in body
        assert not re.search(rf'href="[^"]*{place.folder}', body), "a link into the place"
        place.check_read(resp, body, path, kwargs)
    ask_place(place, who, "reads", tmp_path, reads_nothing)


@asked("writes")
def test_an_outsider_changes_nothing_of_the_place(place, who, tmp_path):
    def changes_nothing(at, method, path, kwargs):
        resp = at.open(method, path, kwargs)
        at.check_unchanged(resp.status)
        assert place.secret not in resp.data.decode(errors="replace")
        place.check_refused(resp, method, path)
    ask_place(place, who, "writes", tmp_path, changes_nothing)


@asked("mcp_reads")
def test_an_outsiders_assistant_reads_nothing_of_the_place(place, who, tmp_path):
    def reads_nothing(at, tool, args):
        text = at.ask(tool, args)
        # What was asked for, and the shared page's own links, may name the diary.
        named = place.unechoed(text, args)
        assert place.secret not in text and place.folder not in named.replace(f"[[/{place.diary}", "").replace(f"[[{place.diary}", "")
        place.check_answer(text)
        assert at.fills["{sha}"][:7] not in text or tool == "history" and not args, "the diary's versions"
    ask_place(place, who, "mcp_reads", tmp_path, reads_nothing)


@asked("mcp_writes")
def test_an_outsiders_assistant_changes_nothing_of_the_place(place, who, tmp_path):
    def changes_nothing(at, tool, args):
        text = at.ask(tool, args)
        at.check_unchanged(text)
        assert place.secret not in text
    ask_place(place, who, "mcp_writes", tmp_path, changes_nothing)


@pytest.mark.parametrize(("place", "who"), [pytest.param(p, who, id=f"{p.name}-{who}") for p in PLACES if p.reads
                                             for who in p.outsiders])
def test_an_outsiders_folder_view_is_one_that_isnt(client, wiki, place, who):
    """The place's folder, and a folder in it, answer an outsider byte for
    byte as a folder nothing is in."""
    sign_in(client, place, who)
    none = _answer(client, client.get("/folder/nosuchfolder", headers=HOST))
    for folder in (place.folder, place.diary.rsplit("/", 1)[0], f"{place.folder}/sub"):
        assert _answer(client, client.get(f"/folder/{folder}", headers=HOST)) == none, folder


# An upload under /uploads/ (6a2), as each place's outsiders are answered:
# the place's file as a file that isn't there, and the place itself as a
# space there is none of (no such user, private space or made space, a
# spelling only folded to it).
UPLOADS_AS_NONE = [
    (USERS_PLACE, "/uploads/~alice/photo.png",
     ["/uploads/~alice/nothere.png", "/uploads/~ghost/photo.png", "/uploads/~Alice/photo.png", "/uploads/~alice/nospace/photo.png"]),
    (USERS_PLACE, f"/uploads/_tasks/{TASK_ID}/photo.png",
     [f"/uploads/_tasks/{TASK_ID}/nothere.png", "/uploads/_tasks/d00df00d-0000-4000-8000-000000000001/photo.png"]),
    (PRIVATE_SPACE_PLACE, "/uploads/~alice/journal/photo.png",
     ["/uploads/~alice/journal/nothere.png", "/uploads/~alice/nospace/photo.png", "/uploads/~ghost/journal/photo.png"]),
    (CLOSED_PRIVATE_PLACE, "/uploads/~alice/journal/photo.png",
     ["/uploads/~alice/journal/nothere.png", "/uploads/~alice/nospace/photo.png"]),
    (GROUPS_PLACE, "/uploads/dev/photo.png",
     ["/uploads/dev/nothere.png", "/uploads/nospace/photo.png", "/uploads/Dev/photo.png", "/uploads/~dev/photo.png"]),
    (MAIN_NARROWED, "/uploads/main/photo.png", ["/uploads/main/nothere.png", "/uploads/Main/photo.png"]),
    (MAIN_OFF, f"/uploads/_tasks/{TASK_ID}/photo.png", [f"/uploads/_tasks/{TASK_ID}/nothere.png"]),
]


@pytest.mark.parametrize(("place", "there", "nones"), [pytest.param(p, there, nones, id=f"{p.name}-{there}")
                                                       for p, there, nones in UPLOADS_AS_NONE])
def test_an_outsiders_upload_is_one_that_isnt(client, wiki, place, there, nones):
    # A file of the name in the main space, which the outsider sees where
    # it is theirs: an address read as the main space's would serve it.
    if not (wiki / layout.uploads(layout.MAIN, "photo.png")).exists():
        (wiki / layout.uploads()).mkdir(exist_ok=True)
        (wiki / layout.uploads(layout.MAIN, "photo.png")).write_bytes(b"the main space's")
    for who in place.outsiders:
        sign_in(client, place, who)
        answer = _answer(client, client.get(there, headers=HOST))
        assert answer[0] == 404 and place.secret not in answer[2], who
        for none in nones:
            assert _answer(client, client.get(none, headers=HOST)) == answer, (who, none)


# ── No one's folder answers as its twin ──────────────────────────────────────

NO_ONES_PLACES = (GHOSTS_PLACE, X_Y_PLACE, LOST_PLACE)


AS_TWINS = pytest.mark.parametrize(("place", "who"), [pytest.param(place, who, id=f"{place.name}-{who}")
                                                     for place in NO_ONES_PLACES for who in place.alike])


def twin_probes(place, who, table):
    """The probes of a table that name no one's place, which have a twin
    (aimed_here), but, of the writes, those from a note of the asker's own:
    a note made anew is named anew (the reads hold that door)."""
    return [(name, probe) for name, probe in probes_of(place, who, table)
            if place.aimed_here(probe) and not (table.endswith("writes") and "{bobs}" in str(probe))]


def same_as_twin(mine, twin):
    assert mine == twin, "\n".join(difflib.unified_diff(str(twin).split("\\n"), str(mine).split("\\n"), "twin", "mine", n=1, lineterm=""))


def _twin_answers(client, place, wiki, method, path, kwargs):
    """A route's answer (_answer) to the probe, and its twin's as this place's."""
    def one(p, kw):
        return _answer(client, client.open(p, method=method, headers=HOST,
                                           **{k: v() if callable(v) else v for k, v in kw.items()}))
    twin = one(place.twin_fill(place.twin_of(path), wiki), place.twin_of(kwargs))
    return one(place.fill(path, wiki), kwargs), tuple(place.as_mine(part, wiki) if isinstance(part, str) else part for part in twin)


@AS_TWINS
def test_no_ones_folder_reads_as_its_twin(place, who, tmp_path):
    def reads_as_twin(at, method, path, kwargs):
        same_as_twin(*_twin_answers(at.as_signed_in(), place, at.wiki, method, path, kwargs))
    ask_probes(place, who, twin_probes(place, who, "reads"), tmp_path, reads_as_twin)


@AS_TWINS
def test_no_ones_folder_refuses_a_write_as_its_twin(place, who, tmp_path):
    def refuses_as_twin(at, method, path, kwargs):
        client, wiki = at.as_signed_in(), at.wiki
        if who == "dana" and path == "/spaces/private/ghost/delete":
            # By design no twin's answer: an admin, who knows who the users are, may delete a home of
            # none of them (test_spaces_deleted.py): asked first, by the name alone, nothing deleted.
            resp = client.open(path, method=method, headers=HOST, **kwargs)
            text = resp.data.decode()
            assert resp.status_code == 200 and "Delete the home of ghost for good?" in text
            assert place.secret not in text and "diary" not in text
            at.check_unchanged(text)
            return
        if path == "/api/tasks/import":
            # Its task's id, brought in, as one no task has: no one's
            # folder holds no owner's tasks, whose ids alone are taken (as the
            # twin's is, which a write is told by design: ids are the wiki's).
            made = lambda part: re.sub(r'"created_at":"[^"]*"', '"created_at":…', part)     # the second it is made in
            mine = tuple(made(part) if isinstance(part, str) else part
                         for part in _answer(client, client.open(path, method=method, headers=HOST, **kwargs)))
            free = json.loads(json.dumps(kwargs).replace(NO_ONES_TASK[:8], FREE_TASK[:8]))
            twin = tuple(made(part).replace(FREE_TASK[:8], NO_ONES_TASK[:8]) if isinstance(part, str) else part
                         for part in _answer(client, client.open(path, method=method, headers=HOST, **free)))
        else:
            mine, twin = _twin_answers(client, place, wiki, method, path, kwargs)
        at.check_unchanged(str(mine))
        # A file the twin's write put elsewhere is there when this one's lands: its name made anew (photo-2.png).
        mine = tuple(re.sub(r"(\w)-2(\.\w+)", r"\1\2", part) if isinstance(part, str) else part for part in mine)
        same_as_twin(mine, twin)
    ask_probes(place, who, twin_probes(place, who, "writes"), tmp_path, refuses_as_twin)


# The wiki's task views and counts that name no folder nor task (/tasks,
# due-count, closed-count, ...). The twins' tasks are as unseen to bob and
# dana, so the twin of such an answer is the same one without no one's
# tasks: asked again once their files are gone.
NO_ONES_TASK_VIEWS = [pytest.param(place, who, method, path, kwargs, id=f"{place.name}-{who}-{method} {path} {i}")
                      for place in NO_ONES_PLACES for i, (route, method, path, kwargs) in enumerate(place.reads)
                      if "/tasks" in path and not place.aimed_here((route, method, path, kwargs)) for who in place.alike]


@pytest.mark.parametrize(("place", "who", "method", "path", "kwargs"), NO_ONES_TASK_VIEWS)
def test_no_ones_tasks_are_in_no_view_nor_count(client, wiki, place, who, method, path, kwargs):
    """Each answers as it does once no one's task files are gone: nothing of
    them listed or counted, and no place of the list switcher's named
    after the folder (due-count?places=1)."""
    def answer():
        sign_in(client, place, who)
        resp = client.open(path, method=method, headers=HOST, **kwargs)
        assert resp.status_code < 500, resp.status_code
        # The tasks' word (TasksWord) is made anew at each start.
        return resp, tuple(re.sub(r'"word":"[^"]*"', '"word":…', part) if isinstance(part, str) else part
                           for part in _answer(client, resp))
    resp, mine = answer()
    places = (resp.get_json(silent=True) or {}).get("places", {}) if resp.is_json else {}
    assert not [key for key in places if place.address.lstrip("~") in key], places
    for gone in (wiki / layout.tasks(place.folder)).glob("*.json"):
        gone.unlink()
    client.live.stop()      # its counts, kept until its users' task files change (KeptCountsFor), forgotten
    without = answer()[1]
    assert mine == without, "\n".join(difflib.unified_diff(str(without).split("\\n"), str(mine).split("\\n"), "without", "mine", n=1, lineterm=""))


def _twin_told(at, tool, args):
    """What a tool answers at's asker to the probe, and to its twin as this place's."""
    place, wiki = at.place, at.wiki
    twin = {k: place.twin_fill(v, wiki) if isinstance(v, str) else v for k, v in place.twin_of(args).items()}
    twin = place.as_mine(ask(at.client, place, at.who, tool, **twin), wiki)
    return at.ask(tool, args), twin


@AS_TWINS
def test_no_ones_folder_reads_as_its_twin_to_an_assistant(place, who, tmp_path):
    def reads_as_twin(at, tool, args):
        same_as_twin(*_twin_told(at, tool, args))
    ask_probes(place, who, twin_probes(place, who, "mcp_reads"), tmp_path, reads_as_twin)


@AS_TWINS
def test_no_ones_folder_refuses_a_change_as_its_twin_to_an_assistant(place, who, tmp_path):
    def refuses_as_twin(at, tool, args):
        mine, twin = _twin_told(at, tool, args)
        # A file the twin's write put in the main space ("../" taken out of its
        # name) is there when this one's lands: its name made anew (photo-2.png).
        same_as_twin(re.sub(r"(\w)-2(\.\w+)", r"\1\2", mine), twin)
        at.check_unchanged(mine)
    ask_probes(place, who, twin_probes(place, who, "mcp_writes"), tmp_path, refuses_as_twin)


# The routes EXEMPT above that take a space's or a group's name, named as
# no one's folder is ("~ghost", "x_y"; "{bare}" without the "~"): each is
# refused as for its twin's name, to an admin too, and makes or changes
# nothing there, nor a space's file of that name.
NO_ONES_NAMED = [
    ("POST", "/spaces/{name}/members", {"data": {"members": "alice:owns, bob, dana", "was": ""}}),
    ("POST", "/spaces/{name}/title", {"data": {"title": "Stolen"}}),
    ("POST", "/spaces/{name}/leave", {}),
    ("POST", "/spaces/{name}/archive", {}),
    ("POST", "/spaces/{name}/end", {"data": {"confirmed": "1"}}),
    ("POST", "/spaces/{name}/restore", {}),
    ("POST", "/spaces/{name}/delete", {"data": {"confirmed": "1", "typed": "{name}"}}),
    ("POST", "/spaces/{name}/listed", {"data": {"listed": "1"}}),
    ("POST", "/spaces/{name}/ask", {}),
    ("POST", "/spaces/{name}/links", {"data": {"target": "main/plans", "days": "7"}}),
    ("POST", "/spaces/{name}/links/000000000000/revoke", {}),
    ("POST", "/groups/{bare}/people", {"data": {"people": "bob", "owners": "bob", "id": "", "was": "", "was-owners": ""}}),
    ("POST", "/groups/{bare}/rename", {"data": {"name": "stolen", "id": ""}}),
    ("POST", "/groups/{bare}/leave", {}),
    ("POST", "/groups/{bare}/remove", {"data": {"id": ""}}),
    ("POST", "/spaces", {"data": {"name": "{name}"}}),     # a space of that name
    ("GET", "/usage", {}),
]


@pytest.mark.parametrize(("place", "who"), [pytest.param(place, who, id=f"{place.name}-{who}")
                                             for place in NO_ONES_PLACES for who in ("alice",) + place.alike])
def test_no_ones_name_is_refused_as_its_twins(place, who, tmp_path):
    name = lambda text, n: text.replace("{name}", n).replace("{bare}", n.lstrip("~"))

    def refused_as_twin(at, method, path, kwargs):
        client, wiki = at.as_signed_in(), at.wiki
        files = lambda: (place.kept(wiki), sorted(p.name for p in (wiki / ".zone/spaces").rglob("[!.]*")))
        twin = _answer(client, client.open(name(path, place.named_twin), method=method, headers=HOST,
                                           data={k: name(v, place.named_twin) for k, v in kwargs.get("data", {}).items()}))
        before = files()    # after the twin's, which may make a space of its name
        resp = client.open(name(path, place.address), method=method, headers=HOST,
                           data={k: name(v, place.address) for k, v in kwargs.get("data", {}).items()})
        assert files() == before
        mine = _answer(client, resp)
        assert place.secret not in str(mine)
        if method == "GET" or path == "/spaces":    # the wiki's own counts; a name no space can have, refused as such
            return
        same_as_twin(mine, tuple(place.as_mine(part, wiki, place.named_twin) if isinstance(part, str) else part for part in twin))
    probes = [(f"{place.name}-{who}-{method} {path}", (method, path, kwargs)) for method, path, kwargs in NO_ONES_NAMED]
    ask_probes(place, who, probes, tmp_path, refused_as_twin)


# ── Who changes nothing of a place: who may reopen a closed one, a space's readers ─

def closed_to(table, *names, who_is="closed"):
    """Runs a test for every probe in a table (writes, mcp_writes) of every
    place, as each of those who_is names: who change nothing of it (closed:
    who may reopen a closed space, a space's readers), or who write in it through
    another entry besides (writes_too): "ended-alice-POST /api/save/dev/diary 3"."""
    cases = []
    for place in PLACES:
        for i, probe in enumerate(getattr(place, table)):
            what = probe[-len(names):]
            for who in getattr(place, who_is, ()):
                cases.append(pytest.param(place, who, *what, id=f"{place.name}-{who}-{' '.join(map(str, what[:-1]))} {i}"))
    return pytest.mark.parametrize(("place", "who") + names, cases)


@closed_to("writes", "method", "path", "kwargs")
def test_who_reads_it_alone_changes_nothing_of_the_place(client, wiki, place, who, method, path, kwargs):
    sign_in(client, place, who)
    if "{bobs}" in path:   # their own note, aiming at the place's pages from there
        path = path.replace("{bobs}", client.post("/api/notes", data={"title": "Mine"}, headers=HOST).get_json()["slug"])
    kwargs = {k: v() if callable(v) else v for k, v in kwargs.items()}
    before, log = place.kept(wiki), place.git(wiki, "log", "--format=%H")
    check_asked(client.open(place.fill(path, wiki), method=method, headers=HOST, **kwargs))
    assert place.kept(wiki) == before
    for stat, author in commits_since(place, wiki, log):
        assert not place.changed_by_them(stat, author), stat


@closed_to("mcp_writes", "tool", "args")
def test_the_assistant_of_who_reads_it_alone_changes_nothing_of_the_place(client, wiki, place, who, tool, args):
    if "{bobs}" in args.values():
        mine = ask(client, place, who, "write_page", note=True, slug="main/Mine", content="Mine\n")
        args = {k: re.search(r"note (\S+)", mine)[1] if v == "{bobs}" else v for k, v in args.items()}
    args = {k: place.fill(v, wiki) if isinstance(v, str) else v for k, v in args.items()}
    before, log = place.kept(wiki), place.git(wiki, "log", "--format=%H")
    text = ask(client, place, who, tool, **args)
    assert place.kept(wiki) == before, text
    for stat, author in commits_since(place, wiki, log):
        assert not place.changed_by_them(stat, author), stat


@closed_to("writes", "method", "path", "kwargs", who_is="writes_too")
def test_who_also_writes_through_a_group_is_never_held_to_reading(client, wiki, place, who, method, path, kwargs):
    """The same writes by who reads the place and writes there through a
    group: the highest role wins, so no answer refuses them as one who
    reads it alone (what refuses them does so for its own reasons)."""
    sign_in(client, place, who)
    if "{bobs}" in path:
        path = path.replace("{bobs}", client.post("/api/notes", data={"title": "Mine"}, headers=HOST).get_json()["slug"])
    kwargs = {k: v() if callable(v) else v for k, v in kwargs.items()}
    resp = client.open(place.fill(path, wiki), method=method, headers=HOST, **kwargs)
    check_asked(resp)
    assert "you read it alone" not in resp.data.decode(errors="replace")


@closed_to("mcp_writes", "tool", "args", who_is="writes_too")
def test_the_assistant_of_who_also_writes_through_a_group_is_never_held_to_reading(client, wiki, place, who, tool, args):
    if "{bobs}" in args.values():
        mine = ask(client, place, who, "write_page", note=True, slug="main/Mine", content="Mine\n")
        args = {k: re.search(r"note (\S+)", mine)[1] if v == "{bobs}" else v for k, v in args.items()}
    args = {k: place.fill(v, wiki) if isinstance(v, str) else v for k, v in args.items()}
    assert "you read it alone" not in ask(client, place, who, tool, **args)


# ── A name that is there and one that isn't ──────────────────────────────────

# The main space's names in the probes, and names nothing there has: an
# outsider's write aimed at what is there is answered as the same write
# aimed at what isn't, so no answer tells them which pages, lists, tags or
# tasks the main space has. Its diary's commit ({sha}) is set beside a
# commit there is none of (NO_SHA).
NO_SHA = "feedface" * 5
ABSENT = [(M.FOLDER, layout.page(layout.MAIN, "notebook")), ("secretlist", "otherlist"), (TASK_ID, "d00df00d-0000-4000-8000-000000000001"),
          (DONE_ID, "d00df00d-0000-4000-8000-000000000002"), (OLD_ID, "d00df00d-0000-4000-8000-000000000003"),
          (INBOX_ID, "d00df00d-0000-4000-8000-000000000004"), (TASK_ID[:8], "d00df00d")]


def absent(value, sha="{sha}"):
    """A probe's path or argument with the main space's names swapped for
    names nothing has, and its diary's commit sha for NO_SHA."""
    if isinstance(value, str):
        for there, nothing in ABSENT + [(sha, NO_SHA)]:
            value = value.replace(there, nothing)
        return value
    if isinstance(value, dict):
        return {absent(k, sha): absent(v, sha) for k, v in value.items()}
    if isinstance(value, (list, tuple)):
        return type(value)(absent(v, sha) for v in value)
    if callable(value):
        return lambda: absent(value(), sha)
    return value


def present(text, sha):
    """An answer with the names absent swapped back, to set beside the
    answer to the probe itself."""
    for there, nothing in [(sha, NO_SHA), (sha[:12], NO_SHA[:12])] + ABSENT + [(quote(t, safe=""), quote(n, safe="")) for t, n in ABSENT]:
        text = text.replace(nothing, there)
    return text


ABSENTS = pytest.mark.parametrize(("place", "who"), [pytest.param(place, who, id=f"{place.name}-{who}")
                                                    for place in (MAIN_NARROWED, MAIN_OFF) for who in place.outsiders])


def named_there(place, who, table):
    """The probes of a table of the main space's place that name something there."""
    return [(name, probe) for name, probe in probes_of(place, who, table) if absent(probe) != probe]


def _answer(client, resp):
    """A route's answer to set beside another's: its status, where it
    sends, its text, and the text of the page it sends to (where a
    refusal is said now, again from the names the address carries, or an
    upload's report: so taken before the next request), with the id each
    answer makes anew (an import's, a form's), in its text and where it
    sends, and the second an export is made in left out; then the headers
    that can name what is there or tell that it is (ANSWER_HEADERS). Both
    are answers to who asks (check_asked): sent to sign in, or refused by a
    limit, one is as its twin whatever is there."""
    text = lambda r: re.sub(r'("exported_at":\s*")[^"]*"', r'\1…"',
                            re.sub(r"\b[0-9a-f]{32}\b", "…", r.data.decode(errors="replace")))
    check_asked(resp)
    location, then = resp.headers.get("Location", ""), ""
    if 300 <= resp.status_code < 400 and location.startswith("/"):
        followed = client.get(location, headers=HOST)
        check_asked(followed)
        then = text(followed)
    return (resp.status_code, re.sub(r"\b[0-9a-f]{32}\b", "…", location), text(resp), then,
            *(resp.headers.get(h, "") for h in ANSWER_HEADERS))


# The headers an answer is set beside another's by: its kind, a file's
# name, a version's tag and date, how long it may be kept; each differs
# where a file is there. Not Date (the second it is sent), Content-Length
# (its text's, compared itself), Set-Cookie nor Vary (the same for every
# answer of a route). Set-Cookie: the session's, made anew; and the two
# that name places, the spaces opened last and the tasks view shown last
# (web/views.go rememberSpace, rememberTasksPlace), set only after a read
# that succeeds and only of places the asker sees, and not again while
# the browser holds the same value: so set or not by what was asked
# before, not by what is there.
ANSWER_HEADERS = ("Content-Type", "Content-Disposition", "ETag", "Last-Modified", "Cache-Control")


@ABSENTS
def test_an_outsiders_write_says_nothing_of_what_is_there(place, who, tmp_path):
    def says_nothing(at, method, path, kwargs):
        client, sha, path = at.as_signed_in(), at.fills["{sha}"], at.fill(path)
        other = client.open(absent(path, sha), method=method, headers=HOST,
                            **{k: absent(v() if callable(v) else v, sha) for k, v in kwargs.items()})
        # Followed now: an upload's report goes with the user's next upload.
        status, location, body, then, *headers = _answer(client, other)
        resp = client.open(path, method=method, headers=HOST, **{k: v() if callable(v) else v for k, v in kwargs.items()})
        at.check_unchanged(resp.status)
        answer = _answer(client, resp)
        at.check_unchanged(resp.status)
        if path == "/api/tasks/import":
            # A task's id that is taken anywhere is skipped, by design: ids are the wiki's. That alone is
            # told, and only to who knows the id already; the free one's task is in the asker's own Inbox.
            assert (status, resp.get_json()) == (200, {"added": 0, "skipped": 1, "ids": []})
            assert json.loads(body)["inbox"] == 1
            return
        assert answer == (status, present(location, sha), present(body, sha), present(then, sha), *(present(h, sha) for h in headers))
    ask_probes(place, who, named_there(place, who, "writes"), tmp_path, says_nothing)


@ABSENTS
def test_an_outsiders_assistant_is_told_nothing_of_what_is_there(place, who, tmp_path):
    def told_nothing(at, tool, args):
        sha, args = at.fills["{sha}"], {k: at.fill(v) for k, v in args.items()}
        other, text = at.ask(tool, absent(args, sha)), at.ask(tool, args)
        at.check_unchanged(text)
        assert text == present(other, sha)
    ask_probes(place, who, named_there(place, who, "mcp_writes"), tmp_path, told_nothing)


# ── A list's address in a space one isn't in ─────────────────────────────────

# Every door that takes a list, aimed at the made space's list dev/sprint
# ("{ref}"): to who isn't in the space it answers as for a list dev hasn't
# (dev/nolist) and as for a space there is none of (nospace/sprint).
ADDRESSED = [
    ("GET", "/tasks", {"query_string": {"list": "{ref}"}}),
    ("GET", "/api/tasks", {"query_string": {"list": "{ref}"}}),
    ("GET", "/api/tasks/export", {"query_string": {"list": "{ref}"}}),
    ("GET", "/api/tasks/closed", {"query_string": {"list": "{ref}"}}),
    ("GET", "/api/tasks/closed-count", {"query_string": {"list": "{ref}"}}),
    ("GET", "/api/tasks/closed", {"query_string": {"q": "list:{ref}", "limit": "50"}}),
    ("POST", "/api/render-notes", {"json": {"notes": ["[[tasks: list={ref}]]"]}}),
    ("POST", "/api/preview", {"data": "[[tasks: list={ref}]]"}),
    ("POST", "/api/tasks", {"json": {"title": "Bob's", "list": "{ref}"}}),
    ("POST", "/api/tasks/import", {"json": {"zone_tasks": 1, "list": "{ref}", "tasks": [{"title": "Imported"}]}}),
    ("POST", "/api/tasks/settings", {"json": {"list": "{ref}", "set": {"keep": "1"}}}),
    ("POST", "/api/tasks/settings", {"json": {"list": "{ref}", "was_tabs": DEFAULT_TABS, "tabs": TABS}}),
    ("POST", "/tasks/rename-list", {"data": {"list": "{ref}", "new_name": "stolen"}}),
    ("POST", "/tasks/delete-list", {"data": {"list": "{ref}", "to": ""}}),
    ("POST", "/tasks/list-for", {"data": {"list": "{ref}", "for": ""}}),
    ("POST", "/tasks/pin-list", {"data": {"list": "{ref}", "pin": "1"}}),
    ("POST", "/tasks/mine-unassigned", {"data": {"list": "{ref}", "show": "1"}}),
    ("POST", "/tasks/follow-list", {"data": {"list": "{ref}", "follow": "1"}}),
]
ADDRESSED_TOOLS = [
    ("search_tasks", {"list": "{ref}", "status": "all"}),
    ("create_task", {"title": "Bob's", "list": "{ref}"}),
    ("rename_task_list", {"list": "{ref}", "new_name": "stolen", "summary": "x"}),
]
NOT_THERE = [("dev/nolist", ("nolist", "sprint")), ("nospace/sprint", ("nospace", "dev"))]


def addressed(value, ref):
    if isinstance(value, str):
        return value.replace("{ref}", ref)
    if isinstance(value, dict):
        return {k: addressed(v, ref) for k, v in value.items()}
    if isinstance(value, list):
        return [addressed(v, ref) for v in value]
    return value


def is_no_list(at, there, not_there, *probe):
    """The answer to a probe of ADDRESSED or ADDRESSED_TOOLS aimed at the
    list there is the one to it aimed at each of not_there, and changes
    nothing of the place; it, as text."""
    client = at.as_signed_in()

    def answer_to(ref):
        if len(probe) == 2:
            return (at.ask(probe[0], addressed(probe[1], ref)),)
        method, path, kwargs = probe
        return _answer(client, client.open(path, method=method, headers=HOST, **addressed(kwargs, ref)))
    answer = answer_to(there)
    for ref, (said, means) in not_there:
        assert answer == tuple(x.replace(said, means) if isinstance(x, str) else x for x in answer_to(ref)), ref
    at.check_unchanged(str(answer))
    return str(answer)


def ask_addressed(place, who, make, table, tmp_path, probe_one):
    """Asks every probe of ADDRESSED or ADDRESSED_TOOLS as who, of a wiki
    with place in it and its list (make: the fixture's)."""
    web = table is ADDRESSED
    ask_all([(f"{who}-{' '.join(probe[:-1])} {i}", probe) for i, probe in enumerate(table)],
            lambda client, path, patch: PlaceWiki(place, who, client, make(client, path, patch), web), tmp_path, probe_one)


@pytest.fixture()
def space_list(client, git_wiki_dir, monkeypatch):
    return make_space_list(client, git_wiki_dir, monkeypatch)


def make_space_list(client, git_wiki_dir, monkeypatch):
    """The made space dev (SpacePlace) with alice's list sprint, a task in it."""
    wiki = SPACE_PLACE.wiki(git_wiki_dir, monkeypatch)
    sign_in(client, SPACE_PLACE, "alice")
    assert client.post("/tasks/new-list", data={"name": "sprint", "for": "group:dev"}, headers=HOST).headers["Location"] == "/tasks?list=dev/sprint"
    assert client.post("/api/tasks", json={"title": "Ship the sprint", "list": "dev/sprint"}, headers=HOST).status_code == 201
    return wiki


@pytest.mark.parametrize("table", [ADDRESSED, ADDRESSED_TOOLS], ids=["routes", "tools"])
@pytest.mark.parametrize("who", SPACE_PLACE.outsiders)
def test_an_address_in_a_space_one_isnt_in_is_no_list(who, table, tmp_path):
    def no_list(at, *probe):
        assert "Ship the sprint" not in is_no_list(at, "dev/sprint", NOT_THERE, *probe)
    ask_addressed(SPACE_PLACE, who, make_space_list, table, tmp_path, no_list)


@pytest.mark.parametrize("who", SPACE_PLACE.outsiders)
def test_a_move_of_ones_own_task_into_a_space_one_isnt_in_is_to_no_list(client, space_list, who):
    """An outsider's own task put into dev/sprint, by the API's update,
    its batch update and update_task: each answers as for a list there is
    none of, never that they read it alone or view it."""
    sign_in(client, SPACE_PLACE, who)
    own = client.post("/api/tasks", json={"title": "Mine"}, headers=HOST).get_json()["id"]
    before = SPACE_PLACE.kept(space_list)
    for method, path, kwargs in (("PUT", f"/api/tasks/{own}", {"json": {"list": "{ref}"}}),
                                 ("POST", "/api/tasks/batch-update", {"json": {"tasks": [{"id": own, "list": "{ref}"}]}})):
        answer = _answer(client, client.open(path, method=method, headers=HOST, **addressed(kwargs, "dev/sprint")))
        for ref, (said, means) in NOT_THERE:
            other = _answer(client, client.open(path, method=method, headers=HOST, **addressed(kwargs, ref)))
            assert answer == tuple(x.replace(said, means) if isinstance(x, str) else x for x in other), (path, ref)
    text = ask(client, SPACE_PLACE, who, "update_task", id=own, list="dev/sprint", summary="x")
    for ref, (said, means) in NOT_THERE:
        assert text == ask(client, SPACE_PLACE, who, "update_task", id=own, list=ref, summary="x").replace(said, means), ref
    assert "read it alone" not in text and "Ship the sprint" not in text
    assert SPACE_PLACE.kept(space_list) == before


# ── A private space's list addressed by another ──────────────────────────────

# private/journal/todo is alice's private space journal's list todo to her;
# to anyone else (bob's, an admin's private/ is their own, her connection
# not given Private has none) it is a list of a space there is none of, as
# private/journal/nolist and private/nospace/todo are.
PRIVATE_NOT_THERE = [("private/journal/nolist", ("nolist", "todo")), ("private/nospace/todo", ("nospace", "journal"))]
JOURNAL_LIST_TASK = "a11ce000-0000-4000-8000-0000000000a2"


@pytest.fixture()
def journal_list(client, git_wiki_dir, monkeypatch):
    return make_journal_list(client, git_wiki_dir, monkeypatch)


def make_journal_list(client, git_wiki_dir, monkeypatch):
    """alice's private space journal (PrivateSpacePlace) with a list todo of
    its own, a task in it, put there by hand (no door makes one yet); carol
    an admin, and alice's connection not given Private."""
    wiki = PRIVATE_SPACE_PLACE.wiki(git_wiki_dir, monkeypatch)
    (wiki / JOURNAL / "_tasks/lists.json").write_text('{\n  "lists": [\n    {"name": "todo"}\n  ]\n}\n')
    (wiki / JOURNAL / "_tasks/lists/todo").mkdir(parents=True)
    task = {**P.private_task(JOURNAL_LIST_TASK, "Journal's todo"), "list": "todo"}
    (wiki / JOURNAL / "_tasks/lists/todo/tasks.json").write_text(json.dumps([task], indent=2) + "\n")
    git(wiki / JOURNAL, "add", "_tasks")      # not the draft, which stays uncommitted
    git(wiki / JOURNAL, "commit", "-q", "-m", "Her journal's list")
    monkeypatch.setattr(settings, "USERS", {**test_privacy.USERS, "carol": ("carol-pw", "")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"carol": {"role": "admin"}})
    test_main_space.write_connections(client, wiki, [("alice-noprivate", "alice", test_main_space.NO_SPACE)])
    sign_in(client, PRIVATE_SPACE_PLACE, "alice")
    assert JOURNAL_LIST_TASK in client.get("/api/tasks", query_string={"list": "private/journal/todo"}, headers=HOST).data.decode()
    assert JOURNAL_LIST_TASK in client.get("/api/tasks", query_string={"list": "Private/Journal/todo"}, headers=HOST).data.decode()
    assert JOURNAL_LIST_TASK not in client.get("/api/tasks", query_string={"list": "private/todo"}, headers=HOST).data.decode()
    return wiki


@pytest.mark.parametrize(("who", "table"), [
    *(pytest.param(who, ADDRESSED, id=f"{who}-routes") for who in ("bob", "carol")),
    *(pytest.param(who, ADDRESSED_TOOLS, id=f"{who}-tools") for who in ("bob", "alice-np"))])
def test_a_private_spaces_list_is_no_list_to_another(who, table, tmp_path):
    place = copy.copy(PRIVATE_SPACE_PLACE)
    place.users = {**place.users, "carol": ("carol-pw", ""), "alice-np": (None, "alice-noprivate")}

    def no_list(at, *probe):
        answer = is_no_list(at, "private/journal/todo", PRIVATE_NOT_THERE, *probe)
        assert SECRET not in answer and JOURNAL_LIST_TASK not in answer
    ask_addressed(place, who, make_journal_list, table, tmp_path, no_list)


# ── A list made in a private space ───────────────────────────────────────────

# New list…'s For private:<space>, the task API's for and create_task_list's
# space private/<space> make a list in a private space of the asker's; to
# anyone else (bob, carol an admin, alice's connection not given Private)
# alice's journal is a private space of their own there is none of, as
# nospace is.
MAKE_IN_PRIVATE_SPACE = [
    ("POST", "/tasks/new-list", {"data": {"name": "stolen", "for": "private:{ref}"}}),
    ("POST", "/api/tasks/lists", {"json": {"name": "stolen", "for": "private:{ref}"}}),
]


def own_lists(wiki, user):
    """The text of user's personal registry ("" where there is none)."""
    path = wiki / layout.lists_file(layout.own(user))
    return path.read_text() if path.exists() else ""


def journal_lists(wiki):
    """The names of the lists kept in alice's journal's registry."""
    path = wiki / JOURNAL / "_tasks/lists.json"
    return [l["name"] for l in json.loads(path.read_text())["lists"]] if path.exists() else []


def test_a_list_is_made_in_a_private_space_by_each_door(client, journal_list):
    """alice makes a list in her journal by New list…, the task API and
    create_task_list, each kept in its folder and none among her own; a
    private space she hasn't is refused as such, making nothing; a shared
    task doesn't go into a list of the journal."""
    assert client.post("/tasks/new-list", data={"name": "one", "for": "private:journal"}, headers=HOST).headers["Location"] == "/tasks?list=private/journal/one"
    made = client.post("/api/tasks/lists", json={"name": "two", "for": "private:Journal"}, headers=HOST)
    assert made.status_code == 201 and made.get_json()["ref"] == "private/journal/two", made.data
    text = ask(client, PRIVATE_SPACE_PLACE, "alice", "create_task_list", name="three", space="private/journal", summary="x")
    assert text.startswith("Created the list private/journal/three, seen with its tasks by only alice"), text
    assert journal_lists(journal_list) == ["todo", "one", "two", "three"]
    own = journal_list / "~/alice/home/_tasks/lists.json"
    before = own.read_bytes() if own.exists() else b""
    refused = client.post("/api/tasks/lists", json={"name": "four", "for": "private:nospace"}, headers=HOST)
    assert refused.status_code == 400 and refused.get_json()["error"] == say.no_private_space("nospace")
    text = ask(client, PRIVATE_SPACE_PLACE, "alice", "create_task_list", name="four", space="private/nospace", summary="x")
    assert text.startswith('"private/nospace" is no space reached here; the spaces reached are main, private, private/journal'), text
    assert (own.read_bytes() if own.exists() else b"") == before and "four" not in journal_lists(journal_list)
    shared = client.post("/api/tasks", json={"title": "Shared", "list": "team"}, headers=HOST).get_json()["id"]
    moved = client.put(f"/api/tasks/{shared}", json={"list": "private/journal/one"}, headers=HOST)
    assert moved.status_code == 400 and moved.get_json()["error"] == say.SHARED_TASK_STAYS, moved.data


def test_close_hides_a_private_spaces_lists_and_reopen_brings_them_back(client, journal_list):
    """Close of alice's journal asks with its lists named and their open
    tasks counted; after the yes they are gone from her task API, search,
    MCP and an embed on a personal page, their files and history as they
    were, and none is made there; Reopen brings them back with the same ids
    (docs/spec/spaces.md, A private space closed)."""
    wiki = journal_list
    assert client.post("/api/tasks/lists", json={"name": "two", "for": "private:journal"}, headers=HOST).status_code == 201
    made = client.post("/api/tasks", json={"title": "Fernhollow errand", "list": "private/journal/two"}, headers=HOST)
    assert made.status_code == 201, made.data
    new = made.get_json()["id"]
    (wiki / "~/alice/home/lists.md").write_text("# Lists\n\n[[tasks: list=private/journal/two]]\n")

    def seen():
        return {"api": new in client.get("/api/tasks", headers=HOST).data.decode(),
                "search": "Fernhollow" in client.get("/api/search", query_string={"q": "Fernhollow"}, headers=HOST).data.decode(),
                "mcp": "Fernhollow" in ask(client, PRIVATE_SPACE_PLACE, "alice", "search_tasks", list="private/journal/two"),
                "embed": "Fernhollow" in client.get("/page/~/alice/home/lists", headers=HOST).data.decode()}
    assert until(lambda: all(seen().values())), seen()
    tasks = wiki / JOURNAL / "_tasks"
    files = {f: f.read_bytes() for f in tasks.rglob("*") if f.is_file()}
    log = git(wiki / JOURNAL, "log", "--format=%H %s", "--", "_tasks")
    asked = client.post("/spaces/private/alice/journal/end", headers=HOST)
    assert "Nobody sees its task lists #todo, #two and 1 task in no list (3 open tasks) until it is reopened." in asked.data.decode(), asked.data
    yes = re.search(r'name="confirmed" value="([^"]+)"', asked.data.decode()).group(1)
    assert client.post("/spaces/private/alice/journal/end", data={"confirmed": yes}, headers=HOST).status_code == 303
    assert until(lambda: not any(seen().values())), seen()
    late = client.post("/api/tasks/lists", json={"name": "late", "for": "private:journal"}, headers=HOST)
    assert late.status_code == 400 and late.get_json()["error"] == say.no_private_space("journal")
    assert {f: f.read_bytes() for f in tasks.rglob("*") if f.is_file()} == files
    assert git(wiki / JOURNAL, "log", "--format=%H %s", "--", "_tasks") == log
    asked = client.post("/spaces/private/alice/journal/restore", headers=HOST)
    yes = re.search(r'name="confirmed" value="([^"]+)"', asked.data.decode()).group(1)
    assert client.post("/spaces/private/alice/journal/restore", data={"confirmed": yes}, headers=HOST).status_code == 303
    assert until(lambda: all(seen().values())), seen()
    assert JOURNAL_LIST_TASK in client.get("/api/tasks", query_string={"list": "private/journal/todo"}, headers=HOST).data.decode()
    assert git(wiki / JOURNAL, "log", "--format=%H %s", "--", "_tasks") == log


def test_a_private_spaces_task_exports_with_its_address_and_imports_only_into_the_importers_space(client, journal_list):
    """A task of alice's journal's list exports as private/journal/todo and
    an import brings it back there; one naming a private space she hasn't,
    a list her journal hasn't, or her journal once she closed it goes to
    her Inbox, making no space and writing nothing into the closed one.
    bob importing her file gets his Inbox, and his own journal's todo once
    he has one, never hers (docs/spec/tasks.md, Export and import)."""
    wiki = journal_list
    exported = client.get("/api/tasks/export", query_string={"list": "private/journal/todo"}, headers=HOST).get_json()
    assert [(t["id"], t["list"], t["private"]) for t in exported["tasks"]] == [(JOURNAL_LIST_TASK, "private/journal/todo", True)]
    assert client.delete(f"/api/tasks/{JOURNAL_LIST_TASK}", headers=HOST).status_code == 204

    def imported(id, list):
        task = {**exported["tasks"][0], "id": id, "list": list}
        resp = client.post("/api/tasks/import", json={"file": {**exported, "tasks": [task]}}, headers=HOST)
        assert resp.status_code == 200 and resp.get_json()["added"] == 1, resp.data
        (got,) = [t for t in client.get("/api/tasks", headers=HOST).get_json() if bare(t["id"]) == id]
        return got.get("list") or "", got["private"]

    def an_id(n):
        return f"a11ce000-0000-4000-8000-00000000070{n}"

    spaces = sorted(p.name for p in (wiki / ".zone/spaces/~alice").iterdir())
    assert imported(JOURNAL_LIST_TASK, "private/journal/todo") == ("private/journal/todo", True)
    assert JOURNAL_LIST_TASK in (wiki / JOURNAL / "_tasks/lists/todo/tasks.json").read_text()
    assert imported(an_id(1), "private/nospace/todo") == ("", True)
    assert imported(an_id(2), "private/journal/gone") == ("", True)
    assert sorted(p.name for p in (wiki / ".zone/spaces/~alice").iterdir()) == spaces
    assert not (wiki / "~/alice/home/nospace").exists() and journal_lists(wiki) == ["todo"]

    hers = (wiki / JOURNAL / "_tasks/lists/todo/tasks.json").read_bytes()
    sign_in(client, PRIVATE_SPACE_PLACE, "bob")
    assert imported(an_id(3), "private/journal/todo") == ("", True)
    assert not (wiki / ".zone/spaces/~bob").exists() and not (wiki / "~/bob/journal").exists()
    assert client.post("/spaces", data={"for": "me", "name": "journal"}, headers=HOST).status_code in (200, 303)
    assert client.post("/api/tasks/lists", json={"name": "todo", "for": "private:journal"}, headers=HOST).status_code == 201
    assert imported(an_id(4), "private/journal/todo") == ("private/journal/todo", True)
    assert an_id(4) in (wiki / "~/bob/journal/_tasks/lists/todo/tasks.json").read_text()
    assert (wiki / JOURNAL / "_tasks/lists/todo/tasks.json").read_bytes() == hers

    sign_in(client, PRIVATE_SPACE_PLACE, "alice")
    asked = client.post("/spaces/private/alice/journal/end", headers=HOST)
    yes = re.search(r'name="confirmed" value="([^"]+)"', asked.data.decode()).group(1)
    assert client.post("/spaces/private/alice/journal/end", data={"confirmed": yes}, headers=HOST).status_code == 303
    closed = {f: f.read_bytes() for f in (wiki / JOURNAL / "_tasks").rglob("*") if f.is_file()}
    assert imported(an_id(5), "private/journal/todo") == ("", True)
    assert {f: f.read_bytes() for f in (wiki / JOURNAL / "_tasks").rglob("*") if f.is_file()} == closed
    assert "ended = yes" in (wiki / ".zone/spaces/~alice/journal").read_text()


def test_a_move_between_her_own_list_and_her_journals_is_moved_back(client, journal_list):
    """alice moves a task from her own list mine into her journal's todo,
    and her journal's task into mine: both are hers and seen by her alone,
    each move two commits, one in each space's repository: an undo of them
    is refused, changing nothing, and says to move the task back, which
    puts it where it was. The move's question names the journal by its title."""
    wiki = journal_list
    made = client.post("/api/tasks/lists", json={"name": "errands", "for": "private"}, headers=HOST)
    assert made.status_code == 201 and made.get_json()["ref"] == "private/errands", made.data
    mine = client.post("/api/tasks", json={"title": "Her own errand", "list": "private/errands"}, headers=HOST).get_json()["id"]
    asked = client.put(f"/api/tasks/{mine}", json={"list": "private/journal/todo"}, headers=HOST)
    # The question names the private space by its title, as its other questions do.
    assert asked.status_code == 409 and asked.get_json()["error"].startswith(
        "“Her own errand” moves to Journal, and the same people see it there"), asked.data
    for id, there, back in ((bare(mine), "private/journal/todo", "private/errands"), (JOURNAL_LIST_TASK, "private/errands", "private/journal/todo")):
        moved = put_yes(client, id, {"list": there})   # asked first, as a move to another space is
        assert moved.status_code == 200 and moved.get_json()["list"] == there, moved.data
        # The move's commits, one in each space's repository (a version is its repository's).
        shas = [f'{git(wiki / repo, "rev-parse", "HEAD")}@{repo}' for repo in (layout.own("alice"), JOURNAL)]
        resp = client.post("/changes/undo", data={"sha": shas}, headers=HOST)

        assert resp.status_code == 303 and "undone=" not in resp.headers["Location"]
        assert "moved or changed tasks: move or change them back instead." in client.get(resp.headers["Location"], headers=HOST).get_data(as_text=True)
        list_of = lambda: [t["list"] for t in client.get("/api/tasks", headers=HOST).get_json() if bare(t["id"]) == id]
        assert list_of() == [there]
        assert put_yes(client, id, {"list": back}).status_code == 200 and list_of() == [back]
    assert JOURNAL_LIST_TASK in (wiki / JOURNAL / "_tasks/lists/todo/tasks.json").read_text()
    assert bare(mine) not in (wiki / JOURNAL / "_tasks/lists/todo/tasks.json").read_text()


@pytest.mark.parametrize("who", ["bob", "carol"])
@pytest.mark.parametrize("method,path,kwargs", MAKE_IN_PRIVATE_SPACE, ids=[p[1] for p in MAKE_IN_PRIVATE_SPACE])
def test_another_makes_no_list_in_a_private_space(client, journal_list, who, method, path, kwargs):
    client.post("/logout", headers=HOST)
    password = {"bob": "bob-pw", "carol": "carol-pw"}[who]
    assert client.post("/login", data={"username": who, "password": password}, headers=HOST).status_code == 302
    before = PRIVATE_SPACE_PLACE.kept(journal_list)
    answer = _answer(client, client.open(path, method=method, headers=HOST, **addressed(kwargs, "journal")))
    other = _answer(client, client.open(path, method=method, headers=HOST, **addressed(kwargs, "nospace")))
    assert answer == tuple(x.replace("nospace", "journal") if isinstance(x, str) else x for x in other)
    # New list… goes back to its dialog, which offers no private space of theirs.
    assert path != "/api/tasks/lists" or json.loads(answer[2]) == {"error": say.no_private_space("journal")}, answer
    assert path != "/tasks/new-list" or answer[1] == "/tasks?newlist_name=stolen&newlist_for=private%3Ajournal", answer
    assert JOURNAL_LIST_TASK not in str(answer) and "stolen" not in own_lists(journal_list, who)
    assert PRIVATE_SPACE_PLACE.kept(journal_list) == before and journal_lists(journal_list) == ["todo"]


@pytest.mark.parametrize("who", ["bob", "alice-np"])
def test_anothers_assistant_makes_no_list_in_a_private_space(client, journal_list, who):
    place = type("P", (), {"users": {**PRIVATE_SPACE_PLACE.users, "alice-np": (None, "alice-noprivate")}})
    before = PRIVATE_SPACE_PLACE.kept(journal_list)
    text = ask(client, place, who, "create_task_list", name="stolen", space="private/journal", summary="x")
    assert text == ask(client, place, who, "create_task_list", name="stolen", space="private/nospace", summary="x").replace("nospace", "journal")
    assert text.startswith('"private/journal" is no space reached here'), text
    assert "private/journal," not in text and not text.endswith("private/journal")
    assert "stolen" not in own_lists(journal_list, {"bob": "bob", "alice-np": "alice"}[who])
    assert PRIVATE_SPACE_PLACE.kept(journal_list) == before and journal_lists(journal_list) == ["todo"]


# ── create_task_list's space ─────────────────────────────────────────────────

@pytest.mark.parametrize("who", SPACE_PLACE.outsiders)
def test_a_space_one_isnt_in_is_none_to_create_task_list(client, space_list, who):
    """create_task_list's space of a space the asker isn't in answers as a
    space there is none of: no list is made, and the answer names the
    spaces they reach, never that one."""
    before = SPACE_PLACE.kept(space_list)
    text = ask(client, SPACE_PLACE, who, "create_task_list", name="stolen", space="dev", summary="x")
    assert text == ask(client, SPACE_PLACE, who, "create_task_list", name="stolen", space="nospace", summary="x").replace("nospace", "dev")
    assert text.startswith('"dev" is no space reached here; the spaces reached are main, private'), text
    assert SPACE_PLACE.kept(space_list) == before


def test_a_space_the_connection_wasnt_given_is_none_to_create_task_list(client, git_wiki_dir, monkeypatch):
    """A connection given crew and alice's own makes no list in the main
    space, by its word or by default, and answers for it as for a space
    there is none of; alice herself makes one there."""
    wiki = MAIN_ONLY_CREW.wiki(git_wiki_dir, monkeypatch, client)
    before = M.main_files(wiki)
    text = ask(client, MAIN_ONLY_CREW, "alice-crew", "create_task_list", name="stolen", space="main", summary="x")
    assert text == ask(client, MAIN_ONLY_CREW, "alice-crew", "create_task_list", name="stolen", space="nospace", summary="x").replace("nospace", "main")
    assert text == '"main" is no space reached here; the spaces reached are private, crew', text
    assert ask(client, MAIN_ONLY_CREW, "alice-crew", "create_task_list", name="stolen", summary="x") == \
        "Give space: the main space isn't one the user writes lists in here; the spaces reached are private, crew"
    assert M.main_files(wiki) == before
    assert say.created_list() in ask(client, MAIN_ONLY_CREW, "alice-crew", "create_task_list", name="crewlist", space="crew", summary="x")
    assert ask(client, MAIN_ONLY_CREW, "alice", "create_task_list", name="hers", space="main", summary="x").startswith(
        say.created_list("hers", say.list_seen_main("Wiki", "alice and carol")) + " ")
    none = MAIN_NO_SPACE.users["alice-none"][1]
    M.write_connections(client, wiki, [(none, "alice", MAIN_NO_SPACE.limit)])
    assert ask(client, MAIN_NO_SPACE, "alice-none", "create_task_list", name="x", space="crew", summary="x") == \
        '"crew" is no space reached here; no space is reached here: only the wiki\'s guide is read'


# ── A write into a list of a space not reached ───────────────────────────────

def test_a_write_into_a_list_the_connection_doesnt_reach_names_its_spaces(client, git_wiki_dir, monkeypatch):
    """A connection given crew and alice's own puts no task into a list of
    the main space, moves none there and renames none there: each is
    refused with the spaces it reaches, as a list of a space there is none
    of is, and the main space's files are as they were."""
    wiki = MAIN_ONLY_CREW.wiki(git_wiki_dir, monkeypatch, client)
    conn = lambda tool, **args: ask(client, MAIN_ONLY_CREW, "alice-crew", tool, **args)  # noqa: E731
    assert "Created the list" in conn("create_task_list", name="crewlist", space="crew", summary="x")
    made = conn("create_task", title="Crew's", list="crew/crewlist")
    tid = re.search(r"id: (\S+)", made)[1]
    before = M.main_files(wiki)
    reached = "the spaces reached are private, crew"
    for ref, where in (("secretlist", "a list named without its space is the main space's, which isn't reached here"),
                       ("main/secretlist", "the main space isn't reached here")):
        said = f'"{ref}": {where}; {reached}'
        assert conn("create_task", title="Stolen", list=ref) == said
        assert conn("update_task", id=tid, list=ref) == said
        assert conn("rename_task_list", list=ref, new_name="stolen", summary="x") == said
    for tool, args in (("create_task", {"title": "Stolen"}), ("update_task", {"id": tid}),
                       ("rename_task_list", {"new_name": "stolen", "summary": "x"})):
        there = conn(tool, list="main/secretlist", **args)
        assert there == conn(tool, list="main/nolist", **args).replace("nolist", "secretlist"), tool
        assert conn(tool, list="nospace/secretlist", **args) == f'"nospace/secretlist": nospace is no space reached here; {reached}', tool
    assert M.main_files(wiki) == before
    assert "list: crew/crewlist" in conn("search_tasks", list="crew/crewlist")


@pytest.mark.parametrize("list_name", ["plan", "nolist"])
def test_a_space_she_is_in_but_the_connection_wasnt_given_is_none_to_it(client, git_wiki_dir, monkeypatch, list_name):
    """The made space lab is alice's, with her list plan, but her connection
    was given crew alone: create_task_list's space lab and a write into a
    list of lab answer as for a space there is none of, list or no list."""
    wiki = MAIN_ONLY_CREW.wiki(git_wiki_dir, monkeypatch, client)
    (wiki / ".zone/spaces/lab").write_text("members = alice:owns\n")

    sign_in(client, MAIN_ONLY_CREW, "alice")
    # lab's file is taken up by the running server (it named the wiki first): until then New list… refuses.
    assert until(lambda: client.post("/tasks/new-list", data={"name": "plan", "for": "group:lab"}, headers=HOST).headers["Location"] == "/tasks?list=lab/plan")
    conn = lambda tool, **args: ask(client, MAIN_ONLY_CREW, "alice-crew", tool, **args)  # noqa: E731
    made = conn("create_task_list", name="stolen", space="lab", summary="x")
    assert made == conn("create_task_list", name="stolen", space="nospace", summary="x").replace("nospace", "lab")
    assert made == '"lab" is no space reached here; the spaces reached are private, crew', made
    assert "Created the list" in conn("create_task_list", name="crewlist", space="crew", summary="x")
    tid = re.search(r"id: (\S+)", conn("create_task", title="Crew's", list="crew/crewlist"))[1]
    before = (wiki / "lab/_tasks/lists.json").read_text()
    for tool, args in (("create_task", {"title": "Stolen"}), ("update_task", {"id": tid}),
                       ("rename_task_list", {"new_name": "stolen", "summary": "x"})):
        there = conn(tool, list=f"lab/{list_name}", **args)
        assert there == conn(tool, list=f"nospace/{list_name}", **args).replace("nospace", "lab"), tool
        assert there.startswith(f'"lab/{list_name}": lab is no space reached here; '), there
    assert (wiki / "lab/_tasks/lists.json").read_text() == before
    assert not (wiki / "lab/_tasks/tasks.json").exists() or "Stolen" not in (wiki / "lab/_tasks/tasks.json").read_text()


# New list…'s For, aimed at the made space dev ("{space}"), for a list of
# the name its list has (sprint): to who isn't in it it answers as for a
# space there is none of (group:nospace), and offers it nowhere; to who
# reads it alone it offers it nowhere either, and makes nothing.
SPACE_FOR = [
    ("POST", "/api/tasks/lists", {"json": {"name": "sprint", "for": "{space}"}}),
    ("POST", "/tasks/new-list", {"data": {"name": "sprint", "for": "{space}"}}),
    ("GET", "/tasks", {"query_string": {"newlist_for": "{space}", "newlist_name": "sprint"}}),
]


@pytest.mark.parametrize("who", SPACE_PLACE.outsiders)
@pytest.mark.parametrize("method,path,kwargs", [pytest.param(*p, id=f"{p[0]} {p[1]}") for p in SPACE_FOR])
def test_new_lists_for_names_no_space_one_isnt_in(client, space_list, who, method, path, kwargs):
    client.post("/logout", headers=HOST)
    assert client.post("/login", data={"username": who, "password": f"{who}-pw"}, headers=HOST).status_code == 302
    before = SPACE_PLACE.kept(space_list)
    spaced = lambda space: {k: json.loads(json.dumps(v).replace("{space}", space)) for k, v in kwargs.items()}
    answer = _answer(client, client.open(path, method=method, headers=HOST, **spaced("group:dev")))
    other = _answer(client, client.open(path, method=method, headers=HOST, **spaced("group:nospace")))
    assert answer == tuple(x.replace("nospace", "dev") if isinstance(x, str) else x for x in other)
    refused = answer[0] == 400 if path.startswith("/api/") else "That is none of the places to choose from" in answer[2] + answer[3]
    assert refused, answer
    for page in ("/tasks", "/api/tasks/headless"):
        html = client.get(page, headers=HOST).get_data(as_text=True)
        assert 'value="group:dev"' not in html and "group:dev" not in html, page
    assert SPACE_PLACE.kept(space_list) == before


@pytest.mark.parametrize("method,path,kwargs", [pytest.param(*p, id=f"{p[0]} {p[1]}") for p in SPACE_FOR])
def test_new_lists_for_offers_no_space_one_reads_alone(client, space_list, monkeypatch, method, path, kwargs):
    """frank, whom dev's list names to read, sees it and makes no list in
    it: New list…'s For offers it nowhere, and asked for it anyway it is
    refused with nothing made."""
    monkeypatch.setattr(settings, "USERS", {**SPACE_PLACE.users, "frank": ("frank-pw", "frank-token")})
    (space_list / ".zone/spaces/dev").write_text("members = alice:owns, @crew, frank:reads\n")
    client.post("/logout", headers=HOST)
    assert client.post("/login", data={"username": "frank", "password": "frank-pw"}, headers=HOST).status_code == 302
    assert until(lambda: client.get(f"/page/{G.DIARY}", headers=HOST).status_code == 200)
    before = SPACE_PLACE.kept(space_list)
    spaced = {k: json.loads(json.dumps(v).replace("{space}", "group:dev")) for k, v in kwargs.items()}
    resp = client.open(path, method=method, headers=HOST, **spaced)
    assert resp.status_code < 500
    for page in ("/tasks", "/api/tasks/headless"):
        html = client.get(page, headers=HOST).get_data(as_text=True)
        assert 'value="group:dev"' not in html, page
    assert SPACE_PLACE.kept(space_list) == before
    assert "Ship the sprint" in client.get("/api/tasks?list=dev/sprint", headers=HOST).data.decode()   # he reads it



def test_a_private_space_is_its_users_and_its_top_moves_asked(client, git_wiki_dir, monkeypatch):
    """alice finds her private space: its pages, its home in her Private menu,
    and Move folder… offered on its top as on trips/ in it, the move to
    other people asked first, nothing moved."""
    wiki = PRIVATE_SPACE_PLACE.wiki(git_wiki_dir, monkeypatch)
    sign_in(client, PRIVATE_SPACE_PLACE, "alice")
    page = client.get(f"/page/{JOURNAL}/diary", headers=HOST).data.decode()
    assert SECRET in page and re.search(r'href="/private"[^>]*aria-current', page), "its page is in Private"
    assert f'<a href="/page/{JOURNAL}/index" role="menuitem">' in page, "its home in her Private menu"
    for folder in (JOURNAL, f"{JOURNAL}/trips"):
        assert "Move folder…" in client.get(f"/folder/{folder}", headers=HOST).data.decode(), folder
    resp = client.post(f"/move-folder/{JOURNAL}", data={"space": "main", "path": "out"}, headers=HOST)
    assert resp.status_code == 302 and resp.headers["Location"] == f"/folder/{JOURNAL}?move_to=main/out"
    assert (wiki / JOURNAL / "diary.md").exists() and not (wiki / "main/out").exists()


def test_a_private_space_is_named_to_its_user_alone(client, git_wiki_dir, monkeypatch):
    """A page of alice's private space is marked 🔒 and its title, escaped,
    which her crumb, her Private pill's menu and search's Where name too,
    in sharing mode as well; in:private/journal finds its pages alone. No view
    of bob's, an admin's, a viewer's or a visitor's carries its name or
    title, and in:private/journal finds for bob, and for a connection of
    hers not given Private, exactly what a name nobody has finds. The title
    of her personal space, from its file, is told to her alone too."""
    wiki = PRIVATE_SPACE_PLACE.wiki(git_wiki_dir, monkeypatch)
    title, shown = "Quill <b>book</b>", "Quill &lt;b&gt;book&lt;/b&gt;"
    (wiki / HOME_FILE).write_text("title = Quill den\n")
    (wiki / ".zone/spaces/~alice/journal").write_text(f"title = {title}\n")
    monkeypatch.setattr(settings, "USERS", {**test_privacy.USERS, "carol": ("carol-pw", ""), "vera": ("vera-pw", "")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"carol": {"role": "admin"}, "vera": {"role": "viewer"}})
    test_main_space.write_connections(client, wiki, [("alice-noprivate", "alice", test_main_space.NO_SPACE)])
    users = {**test_privacy.USERS, "carol": ("carol-pw", ""), "vera": ("vera-pw", "")}

    def login(who):
        client.post("/logout", headers=HOST)
        assert client.post("/login", data={"username": who, "password": users[who][0]}, headers=HOST).status_code == 302
    login("alice")
    page = say.signs(client.get(f"/page/{JOURNAL}/diary", headers=HOST).data.decode())
    assert f'<a class="page-seen" href="/page/{JOURNAL}/index">[private] {shown}: only you see this page.</a>' in page, "the mark"
    assert title not in page
    home = say.signs(client.get(f"/page/{DIARY}", headers=HOST).data.decode())
    assert "[private Private] Quill den</a>" in home and f'href="/private">[private] {say.PRIVATE_PAGE}</a>' in home, "her home's crumb and mark"
    assert f'<a href="/page/{JOURNAL}/index" role="menuitem">[private] {shown}</a>' in page, "the Private menu"
    assert '<a href="/private" role="menuitem" class="default-space" title="Your default private space: only you see it">[private] Quill den</a>' in page
    assert f'<option value="private/journal">🔒 {shown}</option>' in page, "search's Where"
    crumbs = say.signs(client.get(f"/folder/{JOURNAL}/trips", headers=HOST).data.decode())
    assert f'<a href="/folder/{JOURNAL}">[private Private] {shown}</a>' in crumbs, "the crumb"
    found = lambda q: client.get("/api/search", query_string={"q": q}, headers=HOST).data.decode()  # noqa: E731
    assert f"{JOURNAL}/diary" in found(f"in:private/journal {QUERY}") and f"{DIARY}\"" not in found(f"in:private/journal {QUERY}")
    assert f"{JOURNAL}/diary" in found(f"in:private {QUERY}") and f"{DIARY}\"" in found(f"in:private {QUERY}")
    assert SECRET not in found(f"in:private/nobody {QUERY}")
    (wiki / HOME_FILE).write_text(f"title = {title}\n")
    twins = lambda: found(f"in:private {QUERY}")  # noqa: E731
    assert until(lambda: " (home) · edited" in twins() and " (journal) · edited" in twins()), "two spaces of one title in her results"
    (wiki / HOME_FILE).write_text("title = Quill den\n")
    assert until(lambda: "Quill den · edited" in twins())
    client.set_cookie("zone-sharing", "1")
    sharing = say.signs(client.get(f"/page/{JOURNAL}/diary", headers=HOST).data.decode())
    assert f'role="menuitem">[private] {shown}</a>' in sharing and '<option value="private/journal">' in sharing, "sharing mode"
    client.set_cookie("zone-sharing", "0")

    def same_as_nobodys(answer):
        mine, nobodys = answer("in:private/journal"), answer("in:private/nobody")
        assert mine.replace("private/journal", "private/nobody") == nobodys
    for who in ("bob", "carol", "vera"):
        login(who)
        for view in ("/", "/page/main/plans", "/spaces", "/users", "/search", f"/page/{JOURNAL}/diary", f"/page/{DIARY}"):
            body = client.get(view, headers=HOST).data.decode()
            assert "Quill" not in body and "journal" not in body.lower().replace(f"{JOURNAL}/diary", ""), (who, view)
    login("bob")
    same_as_nobodys(lambda q: found(f"{q} {QUERY}"))
    same_as_nobodys(lambda q: ask(client, PRIVATE_SPACE_PLACE, "bob", "search_wiki", query=f"{q} {QUERY}"))
    connection = {**PRIVATE_SPACE_PLACE.users, "alice-np": (None, "alice-noprivate")}
    same_as_nobodys(lambda q: ask(client, type("P", (), {"users": connection}), "alice-np", "search_wiki", query=f"{q} {QUERY}"))
    client.post("/logout", headers=HOST)
    monkeypatch.setattr(settings, "ENV", {"ZONE_PUBLIC": "view"})
    for view in ("/", "/page/main/plans", "/search"):
        assert "Quill" not in client.get(view, headers=HOST).data.decode(), view


def test_a_private_spaces_own_task_is_its_users_alone(client, git_wiki_dir, monkeypatch):
    """A task kept in alice's private space's own _tasks/ is hers: her task
    app has it; bob's, an admin's and her connection's not given Private
    have it in theirs nor in a search of tasks, and once the space's
    file is gone it is no one's, hers neither (never read as her personal
    space's)."""
    wiki = PRIVATE_SPACE_PLACE.wiki(git_wiki_dir, monkeypatch)
    monkeypatch.setattr(settings, "USERS", {**test_privacy.USERS, "carol": ("carol-pw", "")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"carol": {"role": "admin"}})
    test_main_space.write_connections(client, wiki, [("alice-noprivate", "alice", test_main_space.NO_SPACE)])
    users = {**test_privacy.USERS, "carol": ("carol-pw", "")}

    def tasks_of(who):
        client.post("/logout", headers=HOST)
        assert client.post("/login", data={"username": who, "password": users[who][0]}, headers=HOST).status_code == 302
        return client.get("/api/tasks", query_string={"status": "all"}, headers=HOST).data.decode()
    assert JOURNAL_TASK in tasks_of("alice")
    for who in ("bob", "carol"):
        assert JOURNAL_TASK not in tasks_of(who) and SECRET not in tasks_of(who), who
    connection = {**PRIVATE_SPACE_PLACE.users, "alice-np": (None, "alice-noprivate")}
    answer = str(ask(client, type("P", (), {"users": connection}), "alice-np", "search_tasks", query=QUERY, status="all"))
    assert JOURNAL_TASK not in answer and "Journal" not in answer
    (wiki / ".zone/spaces/~alice/journal").unlink()
    assert until(lambda: JOURNAL_TASK not in tasks_of("alice"))
    assert (wiki / JOURNAL / "_tasks/tasks.json").exists()


def test_a_private_spaces_upload_is_its_users_alone(client, git_wiki_dir, monkeypatch):
    """An upload made for a page of alice's private space is kept in it and
    served at its address to her alone (docs/spec/spaces.md, Using a
    private space); to bob, and to her assistant's reader bob, it answers
    exactly as an address of a private space she doesn't have: the same
    status, body and headers."""
    wiki = PRIVATE_SPACE_PLACE.wiki(git_wiki_dir, monkeypatch)
    sign_in(client, PRIVATE_SPACE_PLACE, "alice")
    resp = client.post("/api/upload", data={"file": (BytesIO(b"\x89PNG"), "pic.png"), "page": f"{JOURNAL}/diary"},
                       content_type="multipart/form-data", headers=HOST)
    assert resp.get_json()["url"] == "_assets/pic.png"   # relative from the page, at the space's top
    assert (wiki / JOURNAL / "_assets/pic.png").read_bytes() == b"\x89PNG"
    for url in ("/spaces/~alice/journal/_assets/photo.png", "/spaces/%7Ealice/journal/_assets/photo.png"):
        assert client.get(url, headers=HOST).data == SECRET.encode(), url
        assert "photo.png (image/png, 11 bytes)" in ask(client, PRIVATE_SPACE_PLACE, "alice", "read_file", url=url), url
    assert client.get("/spaces/~alice/journal/_assets/pic.png", headers=HOST).data == b"\x89PNG"
    assert client.get("/spaces/~alice/trips/_assets/photo.png", headers=HOST).status_code == 404   # a folder of hers, no space

    def answer(url):
        resp = client.get(url, headers=HOST)
        return resp.status_code, resp.data, sorted((k, v) for k, v in resp.headers.items() if k != "Date")

    sign_in(client, PRIVATE_SPACE_PLACE, "bob")
    none = answer("/spaces/~alice/nothere/_assets/photo.png")
    assert none[0] == 404
    for url in ("/spaces/~alice/journal/_assets/photo.png", "/spaces/%7Ealice/journal/_assets/photo.png"):
        assert answer(url) == none, url
        assert ask(client, PRIVATE_SPACE_PLACE, "bob", "read_file", url=url) == ask(
            client, PRIVATE_SPACE_PLACE, "bob", "read_file", url="/spaces/~alice/nothere/_assets/photo.png").replace("nothere", "journal")


def test_a_page_made_in_a_private_space_lands_in_it(client, git_wiki_dir, monkeypatch):
    """New page here in the private space's folder makes the page there."""
    wiki = PRIVATE_SPACE_PLACE.wiki(git_wiki_dir, monkeypatch)
    sign_in(client, PRIVATE_SPACE_PLACE, "alice")
    assert "New page here" in client.get(f"/folder/{JOURNAL}", headers=HOST).data.decode()
    resp = client.post("/new", data={"slug": "Garden beds", "in": JOURNAL}, headers=HOST)
    assert resp.headers["Location"] == f"/edit/{JOURNAL}/garden-beds" and (wiki / JOURNAL / "garden-beds.md").exists()


def test_a_page_moved_between_her_private_spaces_asks_nothing_and_takes_its_files_along(client, git_wiki_dir, monkeypatch):
    """A page moved from alice's private space to her personal space, or
    back, asks nothing (nobody gains or loses it) and copies the files it
    shows, beside her other file of that name; its links, to pages and
    uploads, show what they showed."""
    wiki = PRIVATE_SPACE_PLACE.wiki(git_wiki_dir, monkeypatch)
    (wiki / JOURNAL / "trip.md").write_text("# Trip\n\n![p](/spaces/~alice/journal/_assets/photo.png) [[/main/plans]] [[/~/alice/journal/diary]]\n")
    git(wiki / JOURNAL, "add", "-A")
    git(wiki / JOURNAL, "commit", "-qm", "Her trip")
    sign_in(client, PRIVATE_SPACE_PLACE, "alice")
    (wiki / JOURNAL / "_assets/photo.png").write_bytes(b"journal's")
    for old, new, shown in ((f"{JOURNAL}/trip", "~/alice/home/trip", "/spaces/~alice/_assets/photo-2.png"),
                            ("~/alice/home/trip", f"{JOURNAL}/trip-again", "/spaces/~alice/journal/_assets/photo-2.png")):
        resp = client.post(f"/rename/{old}", data={"new_name": new}, headers=HOST)
        assert resp.headers["Location"] == f"/page/{new}", "asked a question"
        body = client.get(f"/page/{new}", headers=HOST).data.decode()
        assert 'href="/page/main/plans"' in body and f'href="/page/{JOURNAL}/diary"' in body
        src = re.search(r'<img[^>]* src="([^"]+)"', body)[1]
        assert src == shown and client.get(src, headers=HOST).data == b"journal's", src
    assert (wiki / "~/alice/home/_assets/photo.png").read_bytes() == SECRET.encode()   # her own photo.png, not replaced


def test_a_page_leaving_a_private_space_takes_the_uploads_of_her_private_spaces_it_shows(client, git_wiki_dir, monkeypatch):
    """A page of her private space that shows uploads of her personal space
    and of the private space (as an adopted folder's pages do), moved into
    the made space dev, takes copies of both along, so dev's members see
    every image; the files stay for her pages that still show them."""
    wiki = PRIVATE_SPACE_PLACE.wiki(git_wiki_dir, monkeypatch)
    (wiki / ".zone/spaces/dev").write_text("members = alice:owns, bob:writes\n")
    (wiki / JOURNAL / "_assets/map.png").write_bytes(b"journal's map")
    (wiki / JOURNAL / "trip.md").write_text("# Trip\n\n![p](/spaces/~alice/_assets/photo.png) ![m](/spaces/~alice/journal/_assets/map.png)\n")
    git(wiki / JOURNAL, "add", "-A")
    git(wiki / JOURNAL, "commit", "-qm", "Her trip")
    sign_in(client, PRIVATE_SPACE_PLACE, "alice")
    new = "dev/trip"
    resp = client.post(f"/rename/{JOURNAL}/trip", data={"new_name": new, "confirmed": move_yes(client, f"{JOURNAL}/trip", new)}, headers=HOST)
    assert resp.headers.get("Location") == f"/page/{new}", (resp.status_code, resp.data)
    assert (wiki / "dev/trip.md").read_text() == "# Trip\n\n![p](/spaces/dev/_assets/photo.png) ![m](/spaces/dev/_assets/map.png)\n"
    sign_in(client, PRIVATE_SPACE_PLACE, "bob")
    assert client.get("/spaces/dev/_assets/photo.png", headers=HOST).data == SECRET.encode()
    assert client.get("/spaces/dev/_assets/map.png", headers=HOST).data == b"journal's map"
    assert (wiki / "~/alice/home/_assets/photo.png").exists() and (wiki / JOURNAL / "_assets/map.png").exists()


def test_what_dev_sees_of_a_page_she_moved_out_of_her_private_space(client, git_wiki_dir, monkeypatch):
    """alice's page of her private space, moved into dev: its links to her
    uploads that are there point at dev's copies, which bob sees; a link to a
    file that isn't there, or to a folder of hers that is no space, stays as
    written and copies nothing; her files stay. An old revision's image
    still names her private address, which answers bob 404 as before; an
    upload she replaces in the space stays hers."""
    wiki = PRIVATE_SPACE_PLACE.wiki(git_wiki_dir, monkeypatch)
    (wiki / ".zone/spaces/dev").write_text("members = alice:owns, bob:writes\n")
    (wiki / JOURNAL / "_assets/map.png").write_bytes(b"journal's map")
    (wiki / JOURNAL / "trips/_assets").mkdir(parents=True, exist_ok=True)
    (wiki / JOURNAL / "trips/_assets/t.png").write_bytes(b"trips")
    text = ("# Trip\n\n![p](/spaces/~alice/_assets/photo.png) ![m](/spaces/~alice/journal/_assets/map.png) "
            "![n](/spaces/~alice/journal/_assets/none.png) ![t](/spaces/~alice/journal/trips/_assets/t.png)\n")
    (wiki / JOURNAL / "trip.md").write_text(text)
    git(wiki / JOURNAL, "add", "-A")
    git(wiki / JOURNAL, "commit", "-qm", "Her trip")
    sign_in(client, PRIVATE_SPACE_PLACE, "alice")
    resp = client.post("/api/upload", data={"file": (BytesIO(b"newer"), "map.png"), "page": f"{JOURNAL}/trip", "overwrite": "1"},
                       content_type="multipart/form-data", headers=HOST)
    assert resp.get_json()["url"] == "_assets/map.png"
    new = "dev/trip"
    resp = client.post(f"/rename/{JOURNAL}/trip", data={"new_name": new, "confirmed": move_yes(client, f"{JOURNAL}/trip", new)}, headers=HOST)
    assert resp.headers.get("Location") == f"/page/{new}", (resp.status_code, resp.data)
    assert (wiki / "dev/trip.md").read_text() == text.replace("/spaces/~alice/_assets/photo", "/spaces/dev/_assets/photo").replace(
        "/spaces/~alice/journal/_assets/map", "/spaces/dev/_assets/map")
    assert sorted(f.name for f in (wiki / "dev/_assets").iterdir()) == ["map.png", "photo.png"]
    assert (wiki / "~/alice/home/_assets/photo.png").exists() and (wiki / JOURNAL / "_assets/map.png").read_bytes() == b"newer"
    sign_in(client, PRIVATE_SPACE_PLACE, "bob")
    assert client.get("/spaces/dev/_assets/map.png", headers=HOST).data == b"newer"
    history = client.get(f"/history/{new}", headers=HOST).data.decode()
    shas = set(re.findall(rf'/(?:diff|revision)/{new}/([0-9a-f]{{7,40}})', history))
    assert shas, history
    old = set()
    for sha in shas:
        body = client.get(f"/revision/{new}/{sha}", headers=HOST).data.decode()
        old |= {src for src in re.findall(r'<img[^>]* src="([^"]+)"', body) if "/spaces/dev/" not in src}
    assert {src: client.get(src, headers=HOST).status_code for src in old} == {src: 404 for src in old}


def test_share_offers_her_personal_space_with_no_question_line(client, git_wiki_dir, monkeypatch):
    """Move to space… on a page of her private space offers her personal space
    with nothing under it: no question, and no empty line where one would be."""
    wiki = PRIVATE_SPACE_PLACE.wiki(git_wiki_dir, monkeypatch)
    (wiki / ".zone/spaces/dev").write_text("members = alice:owns, bob:writes\n")
    (wiki / JOURNAL / "idea.md").write_text("# Idea\n")
    sign_in(client, PRIVATE_SPACE_PLACE, "alice")
    body = client.get(f"/page/{JOURNAL}/idea", headers=HOST).data.decode()
    choices = re.findall(r'<label class="share-choice">(.*?)</label>', body)
    mine = [c for c in choices if re.search(r'value="~/alice/home/[^"#]*"', c)]
    assert mine and all(c.endswith("</code></span>") for c in mine), choices


def test_a_spaces_title_never_says_whose_it_is(client, git_wiki_dir, monkeypatch):
    """A shared space titled "🔒 Team" and a private one titled "👥 Mine":
    each has the sign of what it is, its title's own beside it as text, as
    crumb, as its folder's heading and in the trail of visited views; Move
    to space… draws none for the shared one, whose question says who sees
    the page. So for the main space titled "🔒 Handbook"."""
    wiki = PRIVATE_SPACE_PLACE.wiki(git_wiki_dir, monkeypatch)
    make_space_repo(wiki, layout.space("dev"))
    (wiki / ".zone/spaces/dev").write_text("title = 🔒 Team\nmembers = alice:owns, bob:writes\n")
    (wiki / ".zone/spaces/~alice/journal").write_text("title = 👥 Mine\n")
    (wiki / ".zone/spaces/main").write_text("title = 🔒 Handbook\nmembers = everyone\n")
    sign_in(client, PRIVATE_SPACE_PLACE, "alice")
    for folder in (layout.space("dev"), "main", layout.own("alice")):
        (wiki / folder).mkdir(parents=True, exist_ok=True)
        (wiki / folder / "idea.md").write_text("# Idea\n")
    (wiki / layout.own("alice", "leaves.md")).write_text("# Leaves\n")

    def body(url):
        return say.signs(client.get(url, headers=HOST).data.decode())
    for folder, sign, title in ((layout.space("dev"), "people", "[people Shared] 🔒 Team"), (JOURNAL, "private", "[private Private] 👥 Mine"),
                                ("main", "", "🔒 Handbook")):
        shown = body(f"/folder/{folder}")
        assert f"<h1>{title}</h1>" in shown and f"<span>{title}</span>" in shown, folder
        kept = f' data-title="{title.split("] ")[-1]}"' + (f' data-sign="{sign}"' if sign else "") + ">"
        assert kept in shown, folder
    assert f'<a href="/folder/{JOURNAL}">[private Private] 👥 Mine</a>' in body(f"/page/{JOURNAL}/diary")
    offered = re.findall(r'<label class="share-choice">.*?<strong>(.*?)</strong>', body(f"/page/{layout.own('alice', 'leaves')}"))
    assert "🔒 Team (dev)" in offered and "[private Private] 👥 Mine" in offered, offered
    assert not [o for o in offered if o.startswith("[private") and "Mine" not in o], offered
    results = body(f"/search?q=in:private/journal+{QUERY}")
    assert "[private Private] 👥 Mine · edited" in results
