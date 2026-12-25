"""Tests for the MCP server: the /mcp endpoint with its auth, the tool
definitions, and the tools (search_wiki, search_tasks, read_page,
list_pages, grep_wiki, check_links, the writing tools). The protocol's
handling and the limits Zonewiki cuts long answers at have Go tests
(go/internal/mcp/mcp_test.go).
"""

import base64
import io
import json
from datetime import date, timedelta
import os
import re
import textwrap
import time

import pytest

from tests import layout
from tests import said as say
from tests import settings
from tests.conftest import HOST, confirm_of, content_hash, list_page, make_list, write_page
from tests.semantic import make_index


TOKEN = "test-token"
AUTH = {"Authorization": f"Bearer {TOKEN}"}
# A task the tests' user (settings.TEST_USER, whose token TOKEN is) made says so.
FROM_ME = f"from: {settings.TEST_USER} (the user)"
ME = re.escape(settings.TEST_USER)   # in a pattern


@pytest.fixture(autouse=True)
def mcp_token(monkeypatch):
    """/mcp is off without an MCP token: every test here has one."""
    monkeypatch.setattr(settings, "MCP_TOKEN", TOKEN)


def rpc(client, method, params=None, id_=1, headers=None):
    msg = {"jsonrpc": "2.0", "id": id_, "method": method}
    if params is not None:
        msg["params"] = params
    return client.post("/mcp", json=msg, headers={**HOST, **AUTH, **(headers or {})})


def call(client, tool, /, **args):
    resp = rpc(client, "tools/call", {"name": tool, "arguments": args})
    assert resp.status_code == 200
    result = resp.get_json()["result"]
    return result["content"][0]["text"], result["isError"]


# ── Protocol ─────────────────────────────────────────────────────────────────

class TestToolDefinitions:
    """tools/list: what every client session loads."""

    def tools(self, client):
        return rpc(client, "tools/list").get_json()["result"]["tools"]

    def test_names_and_hints(self, client):
        tools = self.tools(client)
        assert [t["name"] for t in tools] == [
            "search_wiki", "search_tasks", "grep_wiki", "read_page", "list_pages", "check_links",
            "list_tags", "history", "zone_help", "read_guides", "read_file",
            "write_page", "edit_page", "replace_in_pages", "append_to_page", "file_note", "upload_file", "rename_page",
            "delete_page", "restore_page", "undo_changes", "rename_task_tag", "create_task_list", "rename_task_list", "create_task", "update_task",
            "watch_page", "tell"]
        reading = {"search_wiki", "search_tasks", "grep_wiki", "read_page", "list_pages", "check_links",
                   "list_tags", "history", "zone_help", "read_guides", "read_file"}
        assert all(t["annotations"]["readOnlyHint"] == (t["name"] in reading) for t in tools)
        adding = {"append_to_page", "create_task", "create_task_list", "upload_file", "watch_page", "tell"}
        assert all(t["annotations"]["destructiveHint"] == (t["name"] not in adding)
                   for t in tools if t["name"] not in reading)
        assert all(t["inputSchema"]["type"] == "object" for t in tools)

    def test_they_stay_small(self, client):
        # Every session loads them all. Parameters many tools share keep
        # short descriptions; read_guides explains the gate once.
        tools = {t["name"]: t for t in self.tools(client)}
        # (29250 until rename_page got narrow, 29400 until undo_changes, 30200 until source,
        # 30750 until a task's place, 31400 until history's assistant and outside,
        # 31700 until update_task's mine, 31950 until watch_page and history's watched,
        # 32700 until watch_page's lists, 32750 until tell, 33650 until search_tasks' dates, 33750 until upload_file's HTML files; go/internal/mcp/mcp_test.go caps the file.)
        assert len(json.dumps(list(tools.values()))) < 33950
        props = tools["write_page"]["inputSchema"]["properties"]
        assert len(props["summary"]["description"]) < 100 and len(props["guides"]["description"]) < 100
        assert "refused until its id" in tools["read_guides"]["description"]
        assert "as create_task takes it" in tools["update_task"]["inputSchema"]["properties"]["due"]["description"]

    def test_the_writes_take_guides(self, client):
        writes = {"write_page", "edit_page", "replace_in_pages", "append_to_page", "rename_page",
                  "delete_page", "restore_page", "undo_changes", "read_guides", "file_note", "rename_task_tag", "rename_task_list"}
        for tool in self.tools(client):
            assert ("guides" in tool["inputSchema"]["properties"]) == (tool["name"] in writes), tool["name"]

    def test_a_plain_date_is_the_deadline(self, client):
        fields = next(t for t in self.tools(client) if t["name"] == "create_task")["inputSchema"]["properties"]
        assert "'tomorrow'" in fields["due"]["description"] and "not in start" in fields["due"]["description"]
        assert "a plain date is the deadline (due)" in fields["start"]["description"]


# ── HTTP transport and auth ──────────────────────────────────────────────────

class TestEndpoint:
    def test_initialize_over_http(self, client):
        resp = rpc(client, "initialize", {"protocolVersion": "2025-06-18", "capabilities": {},
                                          "clientInfo": {"name": "t", "version": "0"}})
        assert resp.status_code == 200
        assert resp.get_json()["result"]["serverInfo"]["name"] == "zonewiki"

    def test_notification_is_202(self, client):
        resp = client.post("/mcp", json={"jsonrpc": "2.0", "method": "notifications/initialized"},
                           headers={**HOST, **AUTH})
        assert resp.status_code == 202 and resp.data == b""

    def test_batch(self, client):
        resp = client.post("/mcp", headers={**HOST, **AUTH}, json=[
            {"jsonrpc": "2.0", "id": 1, "method": "ping"},
            {"jsonrpc": "2.0", "method": "notifications/initialized"},
        ])
        assert resp.get_json() == [{"jsonrpc": "2.0", "id": 1, "result": {}}]

    def test_a_batch_holds_at_most_twenty(self, client):
        """Each call in a batch runs in turn in one request (a grep up to its
        timeout, a write holding the page lock): a batch is capped."""
        pings = lambda n: [{"jsonrpc": "2.0", "id": i, "method": "ping"} for i in range(n)]
        assert len(client.post("/mcp", headers={**HOST, **AUTH}, json=pings(20)).get_json()) == 20
        resp = client.post("/mcp", headers={**HOST, **AUTH}, json=pings(21))
        assert resp.status_code == 400 and resp.get_json()["error"]["code"] == -32600
        assert "at most 20" in resp.get_json()["error"]["message"]

    def test_parse_error(self, client):
        resp = client.post("/mcp", data="{nope", content_type="application/json", headers={**HOST, **AUTH})
        assert resp.status_code == 400
        assert resp.get_json()["error"]["code"] == -32700

    def test_get_and_delete_not_offered(self, client):
        assert client.get("/mcp", headers={**HOST, **AUTH}).status_code == 405
        assert client.delete("/mcp", headers={**HOST, **AUTH}).status_code == 405

    def test_a_later_versions_probe_is_told_to_initialize(self, client):
        """A client of MCP 2026-07-28, which has no initialize, probes with
        server/discover: a 400 whose error is none of that version's has it
        fall back to initialize."""
        later = {"MCP-Protocol-Version": "2026-07-28", "Mcp-Method": "server/discover"}
        resp = rpc(client, "server/discover", {}, headers=later)
        assert resp.status_code == 400 and resp.get_json()["id"] == 1
        error = resp.get_json()["error"]
        assert error["code"] == -32000 and "begin with initialize" in error["message"]
        assert "2025-11-25" in error["message"] and "not 2026-07-28" in error["message"]
        resp = rpc(client, "initialize", {"protocolVersion": "2025-11-25", "capabilities": {}},
                   headers={"MCP-Protocol-Version": "2026-07-28"})
        assert resp.status_code == 200 and resp.get_json()["result"]["protocolVersion"] == "2025-11-25"
        assert rpc(client, "tools/list", headers=later).status_code == 200   # what Zonewiki knows needs no session
        # In a version it speaks, or without the header, an unknown method is as ever.
        for headers in ({}, {"MCP-Protocol-Version": "2025-11-25"}):
            resp = rpc(client, "server/discover", {}, headers=headers)
            assert resp.status_code == 200 and resp.get_json()["error"]["code"] == -32601

    def test_cross_site_post_refused(self, client):
        resp = client.post("/mcp", json={"jsonrpc": "2.0", "id": 1, "method": "ping"},
                           headers={**HOST, **AUTH, "Origin": "https://evil.example"})
        assert resp.status_code == 403


class TestAuth:
    def test_off_without_a_token(self, client, wiki_dir, monkeypatch):
        # The tools write, so /mcp is never open: with OAuth (users' default)
        # a client without a token is told to get one, and without it MCP is off.
        monkeypatch.setattr(settings, "MCP_TOKEN", "")
        for headers in ({}, {"Authorization": "Bearer "}, AUTH):
            assert rpc(client, "ping", headers=headers).status_code == 401
        monkeypatch.setattr(settings, "CONFIG_FILE", "mcp-oauth = no\n")
        for headers in ({}, {"Authorization": "Bearer "}, AUTH):
            resp = rpc(client, "ping", headers=headers)
            assert resp.status_code == 403
            error = resp.get_json()["error"]
            assert "a user makes their token at /assistant in the browser" in error and "zonewiki user token NAME" in error
            assert "config token" not in error
        resp = client.post("/mcp", headers=HOST, json={
            "jsonrpc": "2.0", "id": 1, "method": "tools/call",
            "params": {"name": "write_page", "arguments": {"slug": "main/x", "content": "# X"}}})
        assert resp.status_code == 403 and not (wiki_dir / "main/x.md").exists()

    def test_token_required(self, client):
        assert client.post("/mcp", json={"jsonrpc": "2.0", "id": 1, "method": "ping"},
                           headers=HOST).status_code == 401
        assert rpc(client, "ping", headers={"Authorization": "Bearer wrong"}).status_code == 401
        assert rpc(client, "ping", headers={"Authorization": TOKEN}).status_code == 401
        assert rpc(client, "ping").status_code == 200

    def test_token_works_with_a_login(self, client, monkeypatch):
        monkeypatch.setattr(settings, "USERS", {"alice": ("pw", TOKEN)})
        monkeypatch.setattr(settings, "MCP_TOKEN", "")   # with users, the token is a user's
        assert rpc(client, "ping").status_code == 200
        # and the rest of the wiki still wants a login
        assert client.get("/page/main/index", headers=HOST).status_code == 302

    def test_get_also_needs_auth(self, client):
        assert client.get("/mcp", headers=HOST).status_code == 401

    def test_wrong_tokens_are_throttled(self, client):
        for _ in range(5):
            assert rpc(client, "ping", headers={"Authorization": "Bearer guess"}).status_code == 401
        resp = rpc(client, "ping")
        assert resp.status_code == 429 and "Retry-After" in resp.headers
        assert "Try again in 1 minute" in resp.get_json()["error"]


# ── Tools ────────────────────────────────────────────────────────────────────

@pytest.fixture()
def pages(wiki_dir):
    write_page(wiki_dir, "main/git-remote",
               "# Git remote\n\n## Setup\n\nSet ZONE_GIT_REMOTE in .env.\n\n## Pushing\n\nRun git push to back up.\n")
    write_page(wiki_dir, "main/golf", "# Golf\n\n## Werkstatt\n\nTermin beim Mechaniker, Bremsen quietschen.\n")
    return wiki_dir


class TestSearchWiki:
    def test_returns_sections_with_full_text_and_links(self, client, pages):
        text, err = call(client, "search_wiki", query="git push")
        assert not err
        first = text.split("\n\n---\n\n")[0]
        assert first.startswith("[1] Git remote › Pushing")
        assert "slug: main/git-remote" in first
        assert "url: http://localhost:5000/page/main/git-remote#pushing" in first
        assert first.endswith("Run git push to back up.")

    def test_a_nested_section_shows_and_is_found_by_its_parent_headings(self, client, pages):
        write_page(pages, "main/rollout", "# Rollout\n\n## Problems\n\n### Windows\n\nCrashes at startup.\n")
        first = call(client, "search_wiki", query="rollout problems windows")[0].split("\n\n---\n\n")[0]
        assert first.startswith("[1] Rollout › Problems › Windows")
        assert "url: http://localhost:5000/page/main/rollout#windows" in first
        assert first.endswith("Crashes at startup.")

    def test_queries_are_logged_only_when_asked(self, client, pages, monkeypatch):
        log = pages / ".zone" / "queries.jsonl"
        call(client, "search_wiki", query="git push")
        assert not log.exists()
        monkeypatch.setattr(settings, "QUERY_LOG", True)
        call(client, "search_wiki", query="git push")
        call(client, "search_wiki", query="Mechaniker", under="main/golf")
        first, second = [json.loads(l) for l in log.read_text(encoding="utf-8").splitlines()]
        assert first["q"] == "git push" and "under" not in first
        assert first["results"][0] == "main/git-remote#pushing"
        assert second["under"] == "main/golf" and second["results"] == ["main/golf#werkstatt"]
        assert first["at"][:2] == "20"

    def test_last_edit_date(self, client, pages):
        os.utime(pages / "main/git-remote.md", (1_000_000_000, 1_000_000_000))
        first = call(client, "search_wiki", query="git push")[0].split("\n\n---\n\n")[0]
        assert "\nslug: main/git-remote\nedited: 2001-09-0" in first

    def test_several_sections_of_one_page(self, client, pages):
        text, _ = call(client, "search_wiki", query="git")
        assert "Git remote › Setup" in text and "Git remote › Pushing" in text

    def test_at_most_three_sections_of_one_page(self, client, pages):
        # Five sections say it; the other page's one still gets its place.
        write_page(pages, "main/stripes", "# Stripes\n\n" + "".join(
            f"## Part {n}\n\nA zebra has stripes, a zebra runs, zebra {n}.\n\n" for n in range(1, 6)))
        write_page(pages, "main/zoo", "# Zoo\n\nOne zebra lives here.\n")
        text, _ = call(client, "search_wiki", query="zebra")
        assert text.count("Stripes › Part") == 3 and "[4] Zoo" in text and "[5]" not in text

    def test_limit(self, client, pages):
        text, _ = call(client, "search_wiki", query="git", limit=1)
        assert "[1]" in text and "[2]" not in text

    def test_query_syntax(self, client, pages):
        text, _ = call(client, "search_wiki", query='"git push" -remote')
        assert text.startswith("No matching")      # the git-remote page has "remote"
        write_page(pages, "main/tagged", "---\ntags: ops\n---\n# Ops\n\nRun git push to back up.\n")
        task(client, title="git push the backup", tags=["ops"])
        text, _ = call(client, "search_wiki", query="git push #ops")
        assert "slug: main/tagged" in text and "Task: git push the backup" in text
        assert "slug: main/git-remote" not in text

    def test_exact_phrase_ranks_first(self, client, pages):
        write_page(pages, "main/prep", "# Zebra prep\n\nZebra, zebra, zebra. Then crossing, crossing.\n")
        write_page(pages, "main/exact", "# Notes\n\nAt the zebra   crossing.\n")
        assert call(client, "search_wiki", query="zebra crossing")[0].startswith("[1] Notes\nslug: main/exact")

    def test_date_filter(self, client, pages):
        os.utime(pages / "main/golf.md", (1_000_000_000, 1_000_000_000))   # 2001-09-09
        text, _ = call(client, "search_wiki", query="werkstatt edited:2001")
        assert "slug: main/golf" in text
        assert call(client, "search_wiki", query="werkstatt after:2002")[0].startswith("No matching")

    def test_found_by_file_name(self, client, pages):
        write_page(pages, "main/messages/2026-06-18_update-alex-robin", "# Roof status\n\nRevised timeline.\n")
        assert "slug: main/messages/2026-06-18_update-alex-robin" in call(client, "search_wiki", query="robin")[0]

    def test_no_match(self, client, pages):
        text, err = call(client, "search_wiki", query="xqzt")
        assert not err and text.startswith("No matching sections")

    def test_bad_arguments(self, client, pages):
        assert call(client, "search_wiki", query="  ")[1] is True
        assert call(client, "search_wiki")[1] is True
        assert call(client, "search_wiki", query="git", limit="many")[1] is True

    def test_sees_edits(self, client, pages):
        call(client, "search_wiki", query="git")
        path = pages / "main/golf.md"
        path.write_text("# Golf\n\nNow about git too.\n", encoding="utf-8")
        st = path.stat()
        os.utime(path, ns=(st.st_atime_ns, st.st_mtime_ns + 1_000_000_000))
        assert "Now about git too." in call(client, "search_wiki", query="git")[0]

    def test_finds_by_meaning_with_semantic_on(self, client, pages, monkeypatch):
        idx = make_index()
        idx.sync()
        monkeypatch.setattr(settings, "SEMANTIC", idx)
        text, _ = call(client, "search_wiki", query="car repair")
        assert text.startswith("[1] Golf › Werkstatt")
        assert "#werkstatt" in text

    def test_keywords_only_without_semantic(self, client, pages, monkeypatch):
        monkeypatch.setattr(settings, "SEMANTIC", None)
        assert call(client, "search_wiki", query="car repair")[0].startswith("No matching")


def task(client, **fields):
    resp = client.post("/api/tasks", json=fields, headers=HOST)
    assert resp.status_code == 201, resp.get_json()
    return resp.get_json()


def close(client, task_id, **fields):
    resp = client.put(f"/api/tasks/{task_id}", json=fields, headers=HOST)
    assert resp.status_code == 200, resp.get_json()


def entries(text):
    """A search_tasks/search_wiki answer split into its entries' first lines."""
    return [part.split("\n")[0] for part in text.split("\n\n---\n\n")]


class TestFolders:
    @pytest.fixture()
    def tree(self, pages):
        write_page(pages, "main/tickets/BUG-1_push", "# BUG-1\n\nThe git push failed on the server.\n")
        write_page(pages, "main/tickets/old/BUG-0", "# BUG-0\n\nAn old git issue.\n")
        write_page(pages, "main/ticketsarchive", "# Archive\n\nMore git notes.\n")
        return pages

    def test_search_under_a_folder(self, client, tree):
        task(client, title="git chores")
        text, err = call(client, "search_wiki", query="git", under="main/tickets")
        assert not err
        slugs = [line[6:] for line in text.splitlines() if line.startswith("slug: ")]
        assert set(slugs) == {"main/tickets/BUG-1_push", "main/tickets/old/BUG-0"}  # not ticketsarchive
        assert "Task:" not in text

    def test_a_query_is_a_few_words(self, client, tree):
        """The search tools take a query of at most 500 characters, as search
        cuts one (textsearch.MaxQueryChars), and say so."""
        for tool in ("search_wiki", "search_tasks"):
            text, err = call(client, tool, query="git " * 130)
            assert err and "at most 500 characters" in text, (tool, text)
            text, err = call(client, tool, query="git " * 120)
            assert not err, (tool, text)

    @pytest.mark.parametrize("under", ["main/tickets/", "/page/main/tickets", "main/TICKETS", "main/tickets/old"])
    def test_folder_spellings(self, client, tree, under):
        text, err = call(client, "search_wiki", query="git", under=under)
        assert not err and "slug: main/tickets/old/BUG-0" in text

    def test_unknown_folder_is_an_error(self, client, tree):
        text, err = call(client, "search_wiki", query="git", under="nope")
        assert err and "list_pages" in text

    def test_empty_under_means_everything(self, client, tree):
        assert "slug: main/ticketsarchive" in call(client, "search_wiki", query="git", under="")[0]

    def test_list_pages_under(self, client, tree):
        text, _ = call(client, "list_pages", under="main/tickets")
        assert text.splitlines()[0].startswith("Pages under main/tickets/, most recently edited first (all 2)")
        assert call(client, "list_pages", under="nope")[0] == 'No pages under "nope".'

    def test_bad_type(self, client, tree):
        assert call(client, "search_wiki", query="git", under=3)[1] is True


class TestTasksInSearchWiki:
    def test_task_is_a_result_with_its_facts(self, client, pages):
        t = task(client, title="Fix the leaf importer", tags=["leaf"], due_date="2026-10-10",
                 description="Crashes on empty files.")
        text, err = call(client, "search_wiki", query="importer")
        assert not err
        first = text.split("\n\n---\n\n")[0]
        assert first.startswith(f"[1] Task: Fix the leaf importer\nstatus: open · private · tags: #leaf · {FROM_ME} · due: 2026-10-10\n")
        assert f"url: http://localhost:5000/tasks?task={t['id']}&view=open" in first
        assert first.endswith("Crashes on empty files.")

    def test_tasks_and_sections_together(self, client, pages):
        task(client, title="Push the git remote again")
        text, _ = call(client, "search_wiki", query="git push")
        assert "Task: Push the git remote again" in text and "Git remote › Pushing" in text

    def test_done_task_links_to_completed(self, client, pages):
        t = task(client, title="Renew passport")
        close(client, t["id"], completed=True)
        text, _ = call(client, "search_wiki", query="passport")
        assert "status: done 20" in text and "view=closed" in text

    def test_with_semantic_on_tasks_still_found(self, client, pages, monkeypatch):
        idx = make_index()
        idx.sync()
        monkeypatch.setattr(settings, "SEMANTIC", idx)
        task(client, title="Call the mechaniker")
        text, _ = call(client, "search_wiki", query="mechaniker")
        assert "Task: Call the mechaniker" in text and "Golf › Werkstatt" in text


class TestTasksByMeaning:
    @pytest.fixture()
    def semantic_on(self, pages, monkeypatch):
        idx = make_index()
        monkeypatch.setattr(settings, "SEMANTIC", idx)
        return idx

    def test_search_wiki_finds_task_by_meaning(self, client, semantic_on):
        task(client, title="Book the Werkstatt")
        semantic_on.sync()
        assert "Task: Book the Werkstatt" in call(client, "search_wiki", query="car repair")[0]

    def test_not_under_a_folder(self, client, semantic_on, pages):
        write_page(pages, "main/tickets/car", "# Car\n\nMechaniker.\n")
        task(client, title="Book the Werkstatt")
        semantic_on.sync()
        assert "Task:" not in call(client, "search_wiki", query="car repair", under="main/tickets")[0]

    def test_search_tasks_query_by_meaning_within_the_filter(self, client, semantic_on):
        task(client, title="Book the Werkstatt", tags=["home"])
        task(client, title="Mechaniker for the van", tags=["work"])
        semantic_on.sync()
        text, _ = call(client, "search_tasks", query="car repair", tag="home")
        assert "1 matching tasks" in text and "Book the Werkstatt" in text


    def test_a_short_query_gives_the_word_matches_first(self, client, semantic_on, pages):
        # Found by meaning alone, the Werkstatt task and the garage page are
        # guesses for "golf": they follow what says the word.
        for n in "abc":
            task(client, title=f"Golf {n}, then the evening routine, bed when tired")
            write_page(pages, f"main/sport-{n}", f"# Sport {n}\n\nGolf on Sundays, then an evening routine and early bed when tired.\n")
        task(client, title="Book the Werkstatt")
        write_page(pages, "main/garage", "# Garage\n\nWerkstatt, Mechaniker, Bremsen, repair.\n")
        semantic_on.sync()
        text, _ = call(client, "search_tasks", query="golf")
        assert "4 matching tasks" in text
        assert max(text.index(f"Golf {n}") for n in "abc") < text.index("Book the Werkstatt")
        text, _ = call(client, "search_wiki", query="golf", limit=20)
        last = max(max(text.index(f"Golf {n}"), text.index(f"Sport {n}")) for n in "abc")
        assert last < text.index("Book the Werkstatt") and last < text.index("Garage")


class TestSearchTasks:
    def test_list_inbox_is_the_tasks_in_no_list(self, client, wiki_dir):
        make_list(client, "shop")
        task(client, title="Milk", list="shop")
        task(client, title="Loose end")
        # "inbox" names the Inbox, the tasks in no list; "none" named them before and still does.
        for name in ("inbox", "#Inbox", "none"):
            text, err = call(client, "search_tasks", list=name)
            assert not err and "1 matching task" in text and "Loose end" in text and "Milk" not in text, name
        text, err = call(client, "search_tasks", list="nothing")
        assert err and "No list #nothing" in text

    def test_open_by_tag_sorted_by_deadline(self, client, wiki_dir):
        task(client, title="Later", tags=["leaf"], due_date="2026-12-01")
        task(client, title="Soon", tags=["leaf", "bug"], due_date="2026-10-05")
        task(client, title="Undated", tags=["Leaf"])
        task(client, title="Other project", tags=["kb"], due_date="2026-10-01")
        text, err = call(client, "search_tasks", tag="leaf")
        assert not err
        assert text.startswith("Today is ")
        assert "3 matching tasks:" in text
        assert entries(text.split(":\n\n", 1)[1]) == ["Task: Soon", "Task: Later", "Task: Undated"]

    def test_open_in_the_users_order(self, client, wiki_dir):
        """order=manual: the manual order top to bottom, deadlines aside; a new task on top."""
        done = task(client, title="Done", tags=["leaf"])
        close(client, done["id"], completed=True)
        task(client, title="First", tags=["leaf"], position="bottom")
        task(client, title="Second", tags=["leaf"], position="bottom", due_date="2026-10-01")
        task(client, title="Third", tags=["leaf"], position="bottom")
        task(client, title="New", tags=["leaf"], due_date="2026-09-01")
        text, err = call(client, "search_tasks", tag="leaf", order="manual")
        assert not err
        assert entries(text.split(":\n\n", 1)[1]) == ["Task: New", "Task: First", "Task: Second", "Task: Third"]
        assert entries(call(client, "search_tasks", tag="leaf")[0].split(":\n\n", 1)[1])[0] == "Task: New"
        text, err = call(client, "search_tasks", order="priority")
        assert err and "order must be deadline or manual" in text
        # What was ranked in My tasks is the user's own order: as that view shows it.
        ids = {t["title"]: t["id"] for t in client.get("/api/tasks").get_json()}
        move = {"id": ids["Third"], "after": None, "before": ids["New"]}
        assert client.post("/api/tasks/reorder", json={"mine": True, "moves": [move]}).status_code == 204
        text, _ = call(client, "search_tasks", tag="leaf", order="manual")
        assert entries(text.split(":\n\n", 1)[1]) == ["Task: Third", "Task: New", "Task: First", "Task: Second"]
        # A task new to My tasks is on top there until it is placed, here as
        # in the browser (it was listed after everything ranked).
        task(client, title="Latest", tags=["leaf"], position="bottom")
        text, _ = call(client, "search_tasks", tag="leaf", order="manual")
        assert entries(text.split(":\n\n", 1)[1]) == ["Task: Latest", "Task: Third", "Task: New", "Task: First", "Task: Second"]

    def test_several_tags_must_all_match(self, client, wiki_dir):
        task(client, title="A", tags=["leaf", "bug"])
        task(client, title="B", tags=["leaf"])
        text, _ = call(client, "search_tasks", tag="#leaf, bug")
        assert "1 matching tasks" in text and "Task: A" in text and "Task: B" not in text

    def test_status(self, client, wiki_dir):
        open_ = task(client, title="Still open", tags=["x"])
        done = task(client, title="Finished", tags=["x"])
        dropped = task(client, title="Dropped", tags=["x"])
        close(client, done["id"], completed=True)
        close(client, dropped["id"], wont_do=True)
        assert "Finished" not in call(client, "search_tasks", tag="x")[0]
        text = call(client, "search_tasks", tag="x", status="closed")[0]
        assert "Still open" not in text and "status: done" in text and "status: won't do" in text
        text = call(client, "search_tasks", tag="x", status="all")[0]
        assert text.index("Still open") < text.index("Finished")
        assert open_["id"]

    def test_query_ranks_within_the_filter(self, client, wiki_dir):
        task(client, title="Write the importer", tags=["leaf"])
        task(client, title="Importer docs", tags=["kb"])
        text, _ = call(client, "search_tasks", query="importer", tag="leaf")
        assert "1 matching tasks" in text and "Write the importer" in text

    def test_list_label_and_link(self, client, wiki_dir):
        assert "Created the list groceries" in call(client, "create_task_list", name="Groceries")[0]
        task(client, title="Milk", list="groceries")
        task(client, title="Main task", tags=["groceries"])     # a tag of that name: not in the list
        text, _ = call(client, "search_tasks", list="Groceries")
        assert "Task: Milk" in text and "list: groceries" in text and "Main task" not in text
        assert "list=groceries" in text
        text, _ = call(client, "search_tasks", tag="groceries")
        assert "Task: Main task" in text and "Task: Milk" not in text
        text, err = call(client, "search_tasks", list="nosuch")
        assert err and "No list #nosuch" in text

    def test_repeat_keep_and_start(self, client, wiki_dir):
        task(client, title="Water plants", start_date="2026-10-04", due_date="2026-10-06",
             rec_type="weekly", rec_interval=2)
        task(client, title="Coffee", keep=True)
        text, _ = call(client, "search_tasks")
        assert "start: 2026-10-04 · due: 2026-10-06 · repeats every 2 weeks" in text
        assert "keep task (back to the list when done)" in text

    def test_query_syntax(self, client, wiki_dir):
        task(client, title="Write the importer docs")
        task(client, title="Write the importer")
        text, _ = call(client, "search_tasks", query="importer -docs")
        assert "1 matching tasks" in text and "Task: Write the importer\n" in text

    def test_limit_and_none(self, client, wiki_dir):
        for i in range(3):
            task(client, title=f"T{i}")
        text, _ = call(client, "search_tasks", limit=2)
        assert "3 matching tasks, the first 2 shown" in text
        assert call(client, "search_tasks", tag="nope")[0].endswith("No matching tasks.")

    def test_bad_arguments(self, client, wiki_dir):
        assert call(client, "search_tasks", status="later")[1] is True
        assert call(client, "search_tasks", tag=["leaf"])[1] is True


class TestBaseUrl:
    def test_links_use_request_address_by_default(self, client, pages, monkeypatch):
        monkeypatch.setattr(settings, "BASE_URL", "")
        resp = client.post("/mcp", headers={"Host": "host.containers.internal:5000", **AUTH}, json={
            "jsonrpc": "2.0", "id": 1, "method": "tools/call",
            "params": {"name": "read_page", "arguments": {"slug": "main/golf"}}})
        assert "url: http://host.containers.internal:5000/page/main/golf\n" in \
            resp.get_json()["result"]["content"][0]["text"]

    def test_links_are_https_behind_a_proxy_that_says_so(self, client, pages, monkeypatch):
        # A hosted wiki: Caddy ends TLS and reaches Zonewiki over a socket, saying
        # X-Forwarded-Proto: https. The links were http:// there until 2026-11.
        monkeypatch.setattr(settings, "BASE_URL", "")
        monkeypatch.setattr(settings, "HOSTS", frozenset({"wiki.example.org"}))
        resp = client.post("/mcp", headers={"Host": "wiki.example.org", "X-Forwarded-Proto": "https", **AUTH}, json={
            "jsonrpc": "2.0", "id": 1, "method": "tools/call",
            "params": {"name": "read_page", "arguments": {"slug": "main/golf"}}})
        assert "url: https://wiki.example.org/page/main/golf\n" in \
            resp.get_json()["result"]["content"][0]["text"]

    def test_base_url_wins(self, client, pages, monkeypatch):
        monkeypatch.setattr(settings, "BASE_URL", "http://wiki.example.org:5000")
        assert "url: http://wiki.example.org:5000/page/main/golf\n" in call(client, "read_page", slug="main/golf")[0]
        assert "url: http://wiki.example.org:5000/page/main/git-remote#pushing" in \
            call(client, "search_wiki", query="git push")[0]


class TestHostFile:
    def test_wiki_path_without_host_data(self, client, pages, monkeypatch):
        monkeypatch.setattr(settings, "ZONE_HOST_DATA", "")
        first = call(client, "search_wiki", query="git push")[0].split("\n\n---\n\n")[0]
        assert f"#pushing\nfile: {pages.resolve()}/main/git-remote.md\n\nRun git push" in first

    def test_host_data_wins(self, client, pages, monkeypatch):
        monkeypatch.setattr(settings, "ZONE_HOST_DATA", "/home/me/leaf")
        assert "\nfile: /home/me/leaf/main/git-remote.md\n" in call(client, "search_wiki", query="git push")[0]
        assert "\nfile: /home/me/leaf/main/golf.md\n" in call(client, "read_page", slug="main/golf")[0]

    def test_subfolder_and_odd_names_kept(self, client, pages, monkeypatch):
        monkeypatch.setattr(settings, "ZONE_HOST_DATA", "/home/me/leaf")
        write_page(pages, "main/notes/My Notes", "# My Notes\n\n## Part\n\nZebrafish facts.\n")
        assert "\nfile: /home/me/leaf/main/notes/My Notes.md\n" in \
            call(client, "search_wiki", query="zebrafish")[0]
        assert "\nfile: /home/me/leaf/main/notes/My Notes.md\n" in \
            call(client, "read_page", slug="main/notes/My Notes")[0]

    def test_tasks_have_no_file_line(self, client, pages):
        task(client, title="Buy zebrafish food")
        text = call(client, "search_wiki", query="zebrafish food")[0]
        assert "Task: Buy zebrafish food" in text and "file:" not in text


class TestReadPage:
    @pytest.mark.parametrize("slug", ["main/golf", "/page/main/golf", "http://localhost:5000/page/main/golf#werkstatt",
                                      "main/golf.md", "main/Golf"])
    def test_slug_forms(self, client, pages, slug):
        text, err = call(client, "read_page", slug=slug)
        assert not err
        golf = (pages / "main/golf.md").read_text()
        assert text.startswith("slug: main/golf\nurl: http://localhost:5000/page/main/golf\n"
                               f"file: {pages.resolve()}/main/golf.md\nhash: {content_hash(golf)}\n\n# Golf\n")

    def test_page_name_with_spaces(self, client, pages):
        assert call(client, "read_page", slug="main/Git Remote")[0].startswith("slug: main/git-remote")

    def test_frontmatter_included(self, client, pages):
        write_page(pages, "main/fm", "---\ntags: a\n---\n# FM\n\nBody.\n")
        assert "tags: a" in call(client, "read_page", slug="main/fm")[0]

    def test_missing_page(self, client, pages):
        text, err = call(client, "read_page", slug="main/nope")
        assert err and "search_wiki" in text

    def test_path_traversal_refused(self, client, pages):
        (pages.parent / "secret.md").write_text("top secret", encoding="utf-8")
        text, err = call(client, "read_page", slug="main/../secret")
        assert err and "top secret" not in text


class TestListPages:
    def test_newest_first_with_titles(self, client, pages):
        old = pages / "main/index.md"
        os.utime(old, (1_000_000_000, 1_000_000_000))
        text, err = call(client, "list_pages")
        assert not err
        lines = text.splitlines()
        assert lines[0].startswith("Pages, most recently edited first (all 3)")
        assert lines[-1].startswith("main/index | Home | edited 2001-09-")
        assert any(line.startswith("main/golf | Golf | edited ") for line in lines)

    def test_limit(self, client, pages):
        text, _ = call(client, "list_pages", limit=1)
        assert "(1 of 3)" in text and len(text.splitlines()) == 2

    def test_counts_pages_linking_to_each(self, client, pages):
        write_page(pages, "main/a", "# A\n\n[[golf]] and [[Git Remote]].\n")
        write_page(pages, "main/b", "# B\n\nSee [Golf](golf.md), and [[b]] itself.\n")
        lines = call(client, "list_pages")[0].splitlines()
        assert lines[0].endswith("slug | title | last edit | pages linking to it:")
        rows = {line.split(" | ")[0]: line.rsplit(" | ", 1)[1] for line in lines[1:]}
        assert rows == {"main/golf": "2", "main/git-remote": "1", "main/a": "0", "main/b": "0", "main/index": "0"}

    def test_orphans(self, client, pages):
        write_page(pages, "main/a", "# A\n\n[[golf]]\n")
        write_page(pages, layout.own(settings.TEST_USER, "2026-10-08_14-03-11_idea"), "# Idea\n")   # a note
        write_page(pages, "main/tasks", "# Tasks\n\n[[tasks:]]\n")           # a page with a task list is a page like any other
        text, err = call(client, "list_pages", orphans=True)
        assert not err and text.startswith("Pages no other page links to")
        assert sorted(line.split(" | ")[0] for line in text.splitlines()[1:]) == ["main/a", "main/git-remote", "main/tasks"]
        assert call(client, "list_pages", orphans=True, under="main/golf")[0] == \
            "Every page under main/golf/ is linked from another page."
        assert call(client, "list_pages", orphans="yes")[1]


class TestGuide:
    """The wiki-guide page: part of the instructions a client gets when it
    connects."""

    def instructions(self, client):
        return rpc(client, "initialize", {"protocolVersion": "2025-06-18"}).get_json()["result"]["instructions"]

    def test_what_every_session_needs_fits_before_a_clients_cut(self, client, wiki_dir):
        # Claude Code cuts a server's instructions at about 2 KB.
        text = self.instructions(client)
        assert len(text.encode()) < 1900
        for needed in ("search_wiki", "zone_help", "read_guides", "offer to add it",
                       "Write only when the user agrees", "one self-contained HTML file, which upload_file puts on a page"):
            assert needed in text
        write_page(wiki_dir, "main/wiki-guide", "# Wiki guide\n\n" + "x" * 5000)
        assert len(self.instructions(client).split("# Wiki guide")[0].encode()) < 1900

    def test_without_a_guide_a_nudge_to_start_one(self, client, wiki_dir):
        text = self.instructions(client)
        assert text.startswith("Zonewiki is the user's personal wiki")
        assert text.endswith("it is shown to you at the start of every session.")
        assert "This wiki has no guide yet" in text

    def test_the_guide_follows_the_instructions(self, client, wiki_dir):
        base = self.instructions(client).split("This wiki has no guide yet")[0]
        write_page(wiki_dir, "main/wiki-guide", "# Wiki guide\n\n- Tickets go in tickets/<id>.\n")
        text = self.instructions(client)
        assert text.startswith(base)
        assert "The user's guide for this wiki (the page 'main/wiki-guide'; read_guides gives it too" in text
        assert text.endswith("\n\n# Wiki guide\n\n- Tickets go in tickets/<id>.")
        # Read when a client connects: an edit shows in the next session.
        write_page(wiki_dir, "main/wiki-guide", "# Wiki guide\n\n- People notes stay private.\n")
        assert self.instructions(client).endswith("- People notes stay private.")

    def test_not_an_orphan(self, client, wiki_dir):
        write_page(wiki_dir, "main/wiki-guide", "# Wiki guide\n")
        assert call(client, "list_pages", orphans=True)[0] == "Every page is linked from another page."


def guide_ids(text):
    """The ids a guide refusal tells the model to pass."""
    return re.findall(r"\(id ([^)]+)\)", text)


class TestFolderGuides:
    """Guides (wiki-guide, a folder's CLAUDE.md or AGENTS.md): a page write
    under one is refused until the model passes its id."""

    @pytest.fixture()
    def guided(self, wiki_dir):
        write_page(wiki_dir, "main/tickets/CLAUDE", "# Tickets\n\nOne folder per ticket, summary.md in it.\n")
        write_page(wiki_dir, "main/tickets/bug-1", "# BUG-1\n\nOld.\n")
        return wiki_dir

    def test_a_write_without_guides_is_refused_with_the_guide(self, client, guided):
        text, err = call(client, "write_page", slug="main/tickets/bug-2", content="# BUG-2\n")
        assert err
        assert text.startswith("Nothing was written.")
        assert "=== guide main/tickets/CLAUDE (id main/tickets/CLAUDE:" in text
        assert "One folder per ticket, summary.md in it." in text
        assert not (guided / "main/tickets" / "bug-2.md").exists()

    def test_with_the_id_it_goes_through(self, client, guided):
        ids = guide_ids(call(client, "write_page", slug="main/tickets/bug-2", content="# BUG-2\n")[0])
        text, err = call(client, "write_page", slug="main/tickets/bug-2", content="# BUG-2\n", guides=ids)
        assert not err and text.startswith("Created page main/tickets/bug-2.")
        # Every page write is gated, and the same id keeps working.
        for name, args in [("edit_page", {"slug": "main/tickets/bug-1", "old_string": "Old.", "new_string": "New."}),
                           ("append_to_page", {"slug": "main/tickets/bug-1", "content": "More."}),
                           ("rename_page", {"slug": "main/tickets/bug-2", "new_slug": "main/tickets/bug-3"}),
                           ("delete_page", {"slug": "main/tickets/bug-3"})]:
            assert call(client, name, **args)[0].startswith("Nothing was written."), name
            text, err = call(client, name, **args, guides=ids)
            assert not err, (name, text)

    def test_ids_as_a_comma_separated_string(self, client, guided):
        ids = guide_ids(call(client, "append_to_page", slug="main/tickets/bug-1", content="x")[0])
        assert not call(client, "append_to_page", slug="main/tickets/bug-1", content="x", guides=", ".join(ids))[1]
        assert call(client, "append_to_page", slug="main/tickets/bug-1", content="x", guides=5)[1]

    def test_pages_elsewhere_are_not_gated(self, client, guided):
        assert not call(client, "write_page", slug="main/notes", content="# Notes\n")[1]
        assert not call(client, "write_page", slug="main/other/page", content="# Page\n")[1]

    def test_the_wiki_guide_and_parent_folders_apply(self, client, guided):
        write_page(guided, "main/wiki-guide", "# Wiki guide\n\nTags in lowercase.\n")
        write_page(guided, "main/tickets/bug-1/AGENTS", "# BUG-1\n\nOnly summary.md here.\n")
        text = call(client, "write_page", slug="main/tickets/bug-1/summary", content="# BUG-1\n")[0]
        ids = guide_ids(text)
        assert [i.split(":")[0] for i in ids] == ["main/wiki-guide", "main/tickets/CLAUDE", "main/tickets/bug-1/AGENTS"]
        # The ids known so far are passed: only the missing guide is shown.
        text, err = call(client, "write_page", slug="main/tickets/bug-1/summary", content="# BUG-1\n", guides=ids[:2])
        assert err and guide_ids(text) == ids[2:] and "Tags in lowercase" not in text
        assert not call(client, "write_page", slug="main/tickets/bug-1/summary", content="# BUG-1\n", guides=ids)[1]
        # The wiki's guide applies everywhere.
        assert guide_ids(call(client, "write_page", slug="main/notes", content="# Notes\n")[0]) == ids[:1]

    def test_a_changed_guide_needs_its_new_id(self, client, guided):
        ids = guide_ids(call(client, "append_to_page", slug="main/tickets/bug-1", content="x")[0])
        write_page(guided, "main/tickets/CLAUDE", "# Tickets\n\nNew rule: a TL;DR first.\n")
        text, err = call(client, "append_to_page", slug="main/tickets/bug-1", content="x", guides=ids)
        assert err and "New rule: a TL;DR first." in text and guide_ids(text) != ids

    def test_writing_a_guide_gives_its_new_id(self, client, guided):
        ids = guide_ids(call(client, "append_to_page", slug="main/tickets/CLAUDE", content="x")[0])
        text, err = call(client, "append_to_page", slug="main/tickets/CLAUDE", content="- A rule.", guides=ids)
        new = re.search(r"its id is now (\S+):", text).group(1)
        assert not err and new != ids[0]
        assert not call(client, "append_to_page", slug="main/tickets/bug-1", content="x", guides=[new])[1]

    def test_imports_are_resolved_once(self, client, guided):
        write_page(guided, "main/wiki-guide", "# Wiki guide\n\nTags in lowercase.\n")
        write_page(guided, "main/CLAUDE", "@wiki-guide.md\n")       # only the import: no second guide
        write_page(guided, "main/messages/shared", "# Shared\n\nSign as G.\n")
        write_page(guided, "main/messages/CLAUDE", "# Messages\n\n@shared.md\n@../outside.md\n@missing.md\n")
        text = call(client, "write_page", slug="main/messages/m1", content="# M1\n")[0]
        assert [i.split(":")[0] for i in guide_ids(text)] == ["main/wiki-guide", "main/messages/CLAUDE"]
        assert "# Messages\n\n# Shared\n\nSign as G.\n@../outside.md\n@missing.md" in text

    def test_a_pulled_page_is_read_where_it_is_nearest(self, client, guided):
        # p is one step from the guide, and three by x and y, which come
        # first: its lines are read as the one step away, so q is in place.
        write_page(guided, "main/messages/CLAUDE", "# Messages\n\n@x.md\n@p.md\n")
        write_page(guided, "main/messages/x", "# X\n\n@y.md\n")
        write_page(guided, "main/messages/y", "# Y\n\n@p.md\n")
        write_page(guided, "main/messages/p", "# P\n\n@q.md\n")
        write_page(guided, "main/messages/q", "# Q\n\nRule Q.\n")
        text = call(client, "write_page", slug="main/messages/m1", content="# M1\n")[0]
        assert "Rule Q." in text and "@" not in text.split("messages/CLAUDE")[-1]

    def test_replace_in_pages_is_gated_on_writing_only(self, client, guided):
        assert not call(client, "replace_in_pages", find="Old", replace="New")[1]     # a dry run
        text, err = call(client, "replace_in_pages", find="Old", replace="New", dry_run=False)
        assert err and guide_ids(text)
        assert not call(client, "replace_in_pages", find="Old", replace="New", dry_run=False,
                        guides=guide_ids(text))[1]
        assert "New." in (guided / "main/tickets" / "bug-1.md").read_text()

    def test_moving_into_a_guided_folder(self, client, guided):
        write_page(guided, "main/loose", "# Loose\n")
        assert guide_ids(call(client, "rename_page", slug="main/loose", new_slug="main/tickets/loose")[0])
        write_page(guided, "main/old/a", "# A\n")
        assert guide_ids(call(client, "rename_page", slug="main/old/", new_slug="main/tickets/old")[0])

class TestReadGuides:
    """read_guides: a page's or folder's guides before drafting, their ids
    good for the writes; the folders that have guides in its description."""

    @pytest.fixture()
    def guided(self, wiki_dir):
        write_page(wiki_dir, "main/wiki-guide", "# Wiki guide\n\nTags in lowercase.\n")
        write_page(wiki_dir, "main/messages/CLAUDE", "# Messages — Project Instructions\n\nSign as G.\n")
        write_page(wiki_dir, "main/messages/old", "# Old\n")
        return wiki_dir

    def tool_list(self, client):
        tools = rpc(client, "tools/list").get_json()["result"]["tools"]
        return {t["name"]: t for t in tools}

    def test_for_a_new_page(self, client, guided):
        text, err = call(client, "read_guides", slug="main/messages/2026-10-11_reply")
        assert not err
        assert text.startswith("Guides for main/messages/2026-10-11_reply, the whole wiki's first.")
        assert text.index("Tags in lowercase.") < text.index("Sign as G.")
        ids = guide_ids(text)
        assert [i.split(":")[0] for i in ids] == ["main/wiki-guide", "main/messages/CLAUDE"]
        # Reading them is enough: the write goes through at once.
        assert not call(client, "write_page", slug="main/messages/2026-10-11_reply", content="# R\n", guides=ids)[1]

    def test_for_a_folder_an_existing_page_and_the_wiki(self, client, guided):
        for slug in ("main/messages/", "main/messages", "/page/main/messages/old", "main/messages/old.md"):
            assert len(guide_ids(call(client, "read_guides", slug=slug)[0])) == 2, slug
        assert call(client, "read_guides", slug="main/messages")[0].startswith("Guides for main/messages/,")
        assert [i.split(":")[0] for i in guide_ids(call(client, "read_guides")[0])] == ["main/wiki-guide"]

    def test_known_guides_are_named_not_repeated(self, client, guided):
        ids = guide_ids(call(client, "read_guides")[0])
        text = call(client, "read_guides", slug="main/messages/", guides=ids)[0]
        assert f"=== guide main/wiki-guide (id {ids[0]}): you have it ===" in text
        assert "Tags in lowercase." not in text and "Sign as G." in text

    def test_no_guides(self, client, wiki_dir):
        assert call(client, "read_guides", slug="main/notes/x")[0] == \
            "No guides apply to main/notes/x: write as the conversation and the wiki suggest."

    def test_the_description_lists_the_guided_folders(self, client, guided):
        write_page(guided, "main/tickets/bug-1/AGENTS", "Only summary.md here.\n")
        write_page(guided, "main/_tasks/CLAUDE", "# Not a page\n")
        desc = self.tool_list(client)["read_guides"]["description"]
        assert desc.endswith(" Guides in this wiki:\n- the whole wiki: Wiki guide\n"
                             "- main/messages/: Messages — Project Instructions\n- main/tickets/bug-1/: main/tickets/bug-1/AGENTS")
        # Other tools as they are.
        defined = json.loads((settings.REPO / "go" / "internal" / "mcp" / "mcp_tools.json").read_text(encoding="utf-8"))
        assert self.tool_list(client)["read_page"] == next(t for t in defined if t["name"] == "read_page")

    def test_read_page_of_a_guide_gives_its_id(self, client, guided):
        text = call(client, "read_page", slug="main/messages/CLAUDE")[0]
        gid = re.search(r"guide id: (\S+) \(pass it as guides with writes under main/messages\)", text).group(1)
        root = re.search(r"guide id: (\S+)", call(client, "read_page", slug="main/wiki-guide")[0]).group(1)
        assert not call(client, "write_page", slug="main/messages/x", content="# X\n", guides=[root, gid])[1]
        assert "\nguide" not in call(client, "read_page", slug="main/messages/old")[0].split("\n\n")[0]
        # Through Zonewiki, which has the guides read anew at once (by hand,
        # what they pull in counts, and is shown, within a second).
        assert not call(client, "edit_page", slug="main/messages/CLAUDE", old_string="Sign as G.", new_string="@old.md",
                        guides=[root, gid])[1]
        assert "guide: yes; it imports other pages" in call(client, "read_page", slug="main/messages/CLAUDE")[0]

    def test_a_page_another_top_guide_pulls_in_nearer_is_given_with_what_it_pulls_in(self, client, guided):
        # p is three steps from wiki-guide and one from the root CLAUDE.md:
        # the write checks read p's lines, so q is the guide's, and the
        # assistant is given q's text, not a bare "@q.md".
        write_page(guided, "main/wiki-guide", "# Wiki guide\n\n@a.md\n")
        write_page(guided, "main/a", "# A\n\n@b.md\n")
        write_page(guided, "main/b", "# B\n\n@p.md\n")
        write_page(guided, "main/CLAUDE", "# Root\n\n@p.md\n")
        write_page(guided, "main/p", "# P\n\n@q.md\n")
        write_page(guided, "main/q", "# Q\n\nRule Q.\n")
        text = call(client, "read_guides")[0]
        assert "Rule Q." in text and "@q.md" not in text, text


class TestReadSection:
    @pytest.fixture()
    def long(self, pages):
        write_page(pages, "main/long", "# Long\n\nIntro.\n\n## Setup\n\nSteps.\n\n### Detail\n\nMore.\n"
                                  "\n```\n## not a heading\n```\n\n## Usage\n\nUse [[Nowhere]].\n")
        return pages

    def test_one_section_with_its_subsections(self, client, long):
        text, err = call(client, "read_page", slug="main/long", heading="setup")
        assert not err
        head, _, rest = text.partition("\n\n")
        assert head.endswith("\nsection: lines 5–16 of 19")
        assert rest.startswith("## Setup\n\nSteps.\n\n### Detail\n\nMore.\n\n```\n## not a heading\n```\n")
        assert "## Usage" not in rest and "Broken links" not in rest

    def test_heading_with_hashes_and_its_links(self, client, long):
        text = call(client, "read_page", slug="main/long", heading="## Usage")[0]
        assert "\n\n## Usage\n\nUse [[Nowhere]].\n" in text
        assert text.endswith("Broken links (no such page): [[Nowhere]]")

    def test_missing_heading_lists_headings(self, client, long):
        text, err = call(client, "read_page", slug="main/long", heading="Install")
        assert err and '"Setup", "Detail", "Usage"' in text


class TestListTags:
    def test_pages_and_tasks_most_used_first(self, client, pages):
        write_page(pages, "main/a", "---\ntags: [Backend, infra]\n---\n# A\n")
        write_page(pages, "main/b", "---\ntags: backend\n---\n# B\n")
        list_page(client, pages, "main/shop", "# Shop\n\n[[tasks: list=shopping pin=1]]\n")
        make_list(client, "work", private=True, headers=HOST)          # the user's own: one they may leave out of My tasks
        task(client, title="t1", tags=["backend"])
        close(client, task(client, title="t2", tags=["backend", "infra"])["id"], completed=True)
        task(client, title="milk", list="shopping", tags=["shopping"])      # a tag may be called as a list is
        text, err = call(client, "list_tags")
        assert not err
        # The tags, then the lists apart: a list is where a task is, no tag.
        assert text.splitlines()[1:] == ["backend | 2 | 1 | 1", "infra | 1 | 0 | 1", "shopping | 0 | 1 | 0", "",
                                         "Task lists (a task is in one list, its list, not a tag; a new task without a list is in the user's Inbox, "
                                         "which only they see; a list's tasks are seen by who is in its space):",
                                         "- private/work (0 open; private: only the user sees it)",
                                         "- shopping (1 open; the space Wiki, the main space)"]
        # A list left out of My tasks says so.
        assert client.post("/api/tasks/settings", json={"list": "private/work", "set": {"home": "off"}}, headers=HOST).status_code == 200
        assert call(client, "list_tags")[0].splitlines()[-2] == "- private/work (0 open; private: only the user sees it; left out of My tasks)"

    def test_none(self, client, pages):
        assert call(client, "list_tags")[0].startswith("No tags yet")


class TestRelatedByMeaning:
    """With semantic search: read_page names pages close in meaning that
    aren't linked, and a new page names the pages closest in content."""

    @pytest.fixture()
    def semantic_on(self, pages, monkeypatch):
        write_page(pages, "main/brakes", "# Brakes\n\nThe bremsen need the mechaniker.\n")
        write_page(pages, "main/budget", "# Budget\n\nRent and savings.\n")
        idx = make_index()
        idx.sync()
        monkeypatch.setattr(settings, "SEMANTIC", idx)
        return idx

    def test_read_page_lists_related_not_linked(self, client, pages, semantic_on):
        assert call(client, "read_page", slug="main/golf")[0].endswith(
            "\nRelated, not linked (close in meaning): main/brakes")
        write_page(pages, "main/golf", "# Golf\n\n## Werkstatt\n\nTermin beim Mechaniker, [[brakes]].\n")
        semantic_on.sync()
        assert "Related, not linked" not in call(client, "read_page", slug="main/golf")[0]

    def test_new_page_names_pages_close_in_content(self, client, semantic_on):
        text, err = call(client, "write_page", slug="main/car-trouble",
                         content="# Car trouble\n\nThe car needs a repair, bremsen again.")
        assert not err
        # Both score the same (ties come in the wiki's order: the listing's, or A–Z in Go).
        note = re.search(r"\nNote: the pages closest to it in content: (.*?)\. If one already covers", text)
        assert note and sorted(note.group(1).split(", ")) == ["main/brakes", "main/golf"]
        assert "car-trouble" not in text.split("closest")[1]          # not itself
        text = call(client, "write_page", slug="main/sleep", content="# Sleep\n\nTired every evening.")[0]
        assert "closest to it in content" not in text                 # nothing close enough

    def test_linked_pages_left_out(self, client, semantic_on):
        text = call(client, "write_page", slug="main/car-trouble",
                    content="# Car trouble\n\nThe car needs a repair, see [[golf]].")[0]
        assert "closest to it in content: main/brakes." in text

    def test_without_semantic_nothing(self, client, pages):
        assert "Related" not in call(client, "read_page", slug="main/golf")[0]
        assert "closest" not in call(client, "write_page", slug="main/x", content="# X\n\ncar repair")[0]


class TestReadPageLinks:
    def test_linked_from_and_broken_links(self, client, pages):
        write_page(pages, "main/a", "# A\n\n[[golf]], [[Nowhere]], [[golf#Werkstatt|the garage]]\n"
                               "\n`[[In Code]]`\n\n[[tasks:]]\n")
        write_page(pages, "main/b", "# B\n\n[Golf](golf.md)\n")
        text = call(client, "read_page", slug="main/golf")[0]
        assert text.endswith("\n\n---\nLinked from (2): main/a, main/b")
        text = call(client, "read_page", slug="main/a")[0]
        assert text.endswith("\n\n---\nLinked from (0): no other page\n"
                             "Broken links (no such page): [[Nowhere]]")

class TestCheckLinks:
    def test_reports_broken_links_with_a_guess(self, client, pages):
        write_page(pages, "main/a", "# A\n\n[[Golff]] and [[Nowhere At All]] and [[golf]]\n")
        write_page(pages, "main/tickets/t", "# T\n\n[[Missing]]\n\n```\n[[In Code]]\n```\n")
        text, err = call(client, "check_links")
        assert not err
        assert text.splitlines() == [
            "3 links point to pages that don't exist, on 2 pages (fix the link, or create the page):",
            "main/a: [[Golff]] (maybe [[golf]]?), [[Nowhere At All]]",
            "main/tickets/t: [[Missing]]"]
        assert call(client, "check_links", under="main/tickets")[0].endswith("\nmain/tickets/t: [[Missing]]")

    def test_the_one_page_of_the_same_name_is_the_guess(self, client, pages):
        # A page moved into a folder: links to its old place find it by its last path part,
        # wikilinks and markdown links alike, though its slug is far from the link's.
        write_page(pages, "main/journal/2026/standup-notes", "# Standup notes\n")
        write_page(pages, "main/a", "# A\n\n[[Standup Notes]], [[old/standup-notes]], [s](meetings/Standup-Notes.md)\n")
        text, err = call(client, "check_links")
        assert not err
        assert text.splitlines()[1:] == [
            "main/a: [[Standup Notes]] (maybe [[journal/2026/standup-notes]]?), "
            "[[old/standup-notes]] (maybe [[journal/2026/standup-notes]]?), "
            "[s](meetings/Standup-Notes.md) (maybe [[journal/2026/standup-notes]]?)"]

    def test_several_pages_of_the_same_name_fall_back_to_the_closest_slug(self, client, pages):
        # Two pages named golf: neither is the guess by its name; the slug close to the link's is.
        write_page(pages, "main/cars/golf", "# Golf\n")
        write_page(pages, "main/a", "# A\n\n[[car/golf]] and [[sports/golf]]\n")
        text, err = call(client, "check_links")
        assert not err
        assert text.splitlines()[1:] == ["main/a: [[car/golf]] (maybe [[cars/golf]]?), [[sports/golf]]"]

    def test_relative_markdown_links_are_checked_too(self, client, pages):
        # Relative to the page's folder, absolute /page/ links too; files, folders, anchors and external links are not pages.
        write_page(pages, "main/notes/index", "# Notes\n")
        write_page(pages, "main/knowledge/nginx/b", "# B\n")
        write_page(pages, "main/knowledge/nginx/a", (
            "# A\n\n[ok](b.md) [up](../../notes/index.md) [gone](../../notes/nope.md) [bare](b) "
            "[gone2](/page/main/nowhere) [file](_assets/x.pdf) [folder](../../notes/) "
            "[web](https://example.com/z.md) [anchor](#top) [raw](../../_raw/x.md) [daily](/page/_daily)\n"))
        text, err = call(client, "check_links")
        assert not err
        assert text.splitlines() == [
            "2 links point to pages that don't exist, on 1 pages (fix the link, or create the page):",
            "main/knowledge/nginx/a: [gone2](/page/main/nowhere), [gone](../../notes/nope.md)"]

    def test_a_write_notes_the_new_broken_links(self, client, pages):
        write_page(pages, "main/knowledge/nginx/b", "# B\n")
        text, err = call(client, "write_page", slug="main/knowledge/nginx/c",
                         content="# C\n\n[b](b.md) [gone](../notes/nope.md)\n")
        assert not err
        assert text.endswith(
            "Note: these new links point to pages that don't exist (yet): [gone](../notes/nope.md)")

    def test_none(self, client, pages):
        assert call(client, "check_links")[0] == "No broken links."
        assert call(client, "check_links", under="main/golf")[0] == "No broken links under main/golf/."


class TestGrepWiki:
    @pytest.fixture()
    def notes(self, pages):
        write_page(pages, "main/tickets/bug-1", "# BUG-1\n\nSee BUG-12345 and bug-777.\n- [ ] follow up\n")
        write_page(pages, "main/log", "# Log\n\nBUG-99 is old, BUG-12345 again.\n")
        write_page(pages, "main/_assets/notes", "BUG-55555 in an asset folder\n")
        return pages

    def test_regex_lines_by_page(self, client, notes):
        text, err = call(client, "grep_wiki", pattern=r"BUG-\d{4,}")
        assert not err
        assert text == ("2 matching lines on 2 pages:\n"
                        "main/log\n  3: BUG-99 is old, BUG-12345 again.\n\n"
                        "main/tickets/bug-1\n  3: See BUG-12345 and bug-777.")

    def test_ignore_case_and_under(self, client, notes):
        text = call(client, "grep_wiki", pattern=r"\bbug-\d+", ignore_case=True, under="main/tickets")[0]
        assert text.startswith("2 matching lines on 1 pages under main/tickets/:")
        assert "log" not in text
        assert call(client, "grep_wiki", pattern=r"^- \[ \]")[0].endswith("  4: - [ ] follow up")

    def test_limit_says_how_many_more(self, client, notes):
        text = call(client, "grep_wiki", pattern="BUG", limit=2)[0]
        assert text.startswith("3 matching lines on 2 pages, the first 2 shown")
        assert len([line for line in text.splitlines() if line.startswith("  ")]) == 2

    def test_long_lines_are_cut(self, client, pages):
        write_page(pages, "main/long", "x" * 500 + " needle\n")
        assert call(client, "grep_wiki", pattern="x+")[0].endswith("x" * 300 + " …")

    def test_no_match_and_bad_pattern(self, client, notes):
        assert call(client, "grep_wiki", pattern="zebra")[0] == 'No line matches "zebra".'
        text, err = call(client, "grep_wiki", pattern="(unclosed")
        assert err and text.startswith("grep_wiki: ")
        assert call(client, "grep_wiki", pattern=" ")[1]
        assert call(client, "grep_wiki", pattern="a", ignore_case="no")[1]

    def test_finds_uncommitted_pages(self, client, git_wiki_dir):
        write_page(git_wiki_dir, "main/fresh", "# Fresh\n\nnot committed yet\n")
        assert "main/fresh\n  3: not committed yet" in call(client, "grep_wiki", pattern="committed")[0]

    def test_without_git_go_regexp(self, client, notes, monkeypatch):
        monkeypatch.setattr(settings, "GIT_ENABLED", False)
        text = call(client, "grep_wiki", pattern="bug-12345", ignore_case=True)[0]
        assert text.startswith("2 matching lines on 2 pages; the pattern was matched as a Go regexp (RE2):")
        assert call(client, "grep_wiki", pattern=r"BUG-\d{4,}")[0].startswith("2 matching lines on 2 pages;")
        text, err = call(client, "grep_wiki", pattern="BUG(?=-)")
        assert err and text.startswith("grep_wiki: ")


class TestTaskComments:
    def test_task_text_lists_comments(self, client):
        tid = client.post("/api/tasks", json={"title": "Plan on-call", "tags": ["task"],
                                             "description": "the notes"},
                          headers=HOST).get_json()["id"]
        client.post(f"/api/tasks/{tid}/comments", json={"text": "asked alex: 6 people"}, headers=HOST)
        text, err = call(client, "search_tasks", tag="task")
        assert not err
        assert "the notes\n\nComments:\n- " in text
        assert re.search(rf"- \d{{4}}-\d{{2}}-\d{{2}} \d{{2}}:\d{{2}} \({ME}\): asked alex: 6 people", text)

    def test_comment_of_several_lines(self, client):
        # Its following lines go under the first, so the list still reads as one.
        tid = _task_id(call(client, "create_task", title="Paint the fence")[0])
        text, err = call(client, "update_task", id=tid, comment="Bought:\n\n- brushes\n- primer")
        assert not err
        assert re.search(rf"- \d{{4}}-\d{{2}}-\d{{2}} \d{{2}}:\d{{2}} \({ME}\): Bought:\n  \n  - brushes\n  - primer", text)


# ── Files ────────────────────────────────────────────────────────────────────

PNG = base64.b64decode("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==")


def content(client, tool, /, **args):
    """A tool's whole answer: its parts, and whether it is an error."""
    result = rpc(client, "tools/call", {"name": tool, "arguments": args}).get_json()["result"]
    return result["content"], result["isError"]


class TestUploadFile:
    def test_a_text_file_and_its_link(self, client, git_wiki_dir):
        text, err = call(client, "upload_file", filename="My Notes (v2).txt", text="first line\n")
        assert not err and text.startswith(f"Uploaded My Notes (v2).txt (11 bytes; {say.EVERYONE_OPENS}).")
        assert text.endswith("\n[My Notes (v2).txt](/_assets/My%20Notes%20%28v2%29.txt)")
        assert (git_wiki_dir / layout.uploads(layout.MAIN, "My Notes (v2).txt")).read_text() == "first line\n"
        assert self_log(git_wiki_dir)[0] == "Upload My Notes (v2).txt (MCP)"
        # The link works on a page.
        url = text.rsplit("(", 1)[1][:-1]
        assert client.get(url, headers=HOST).data == b"first line\n"

    def test_an_image_from_base64_is_linked_as_an_image(self, client, wiki_dir):
        text, err = call(client, "upload_file", filename="dot.png", content_base64=base64.b64encode(PNG).decode())
        assert not err and text.endswith("\n![dot.png](/_assets/dot.png)")
        assert (wiki_dir / layout.uploads(layout.MAIN, "dot.png")).read_bytes() == PNG
        # Line breaks in the base64, and no padding, are fine.
        wrapped = "\n".join(textwrap.wrap(base64.b64encode(PNG).decode().rstrip("="), 20))
        text, err = call(client, "upload_file", filename="dot.png", content_base64=wrapped)
        assert not err and "![dot-2.png](/_assets/dot-2.png)" in text            # a taken name gets a number
        assert (wiki_dir / layout.uploads(layout.MAIN, "dot-2.png")).read_bytes() == PNG and (wiki_dir / layout.uploads(layout.MAIN, "dot.png")).read_bytes() == PNG

    def test_what_is_refused(self, client, wiki_dir):
        for args in ({"filename": "a.txt", "text": "x", "content_base64": "eA=="},
                     {"filename": "a.txt", "text": ""}, {"filename": "a.txt", "content_base64": "not base64!"},
                     {"filename": "..", "text": "x"}, {"filename": ".env", "text": "x"}, {"text": "x"}):
            assert call(client, "upload_file", **args)[1], args
        text, err = call(client, "upload_file", filename="a/b/../../etc/passwd", text="x")
        assert not err and (wiki_dir / layout.uploads(layout.MAIN, "passwd")).read_text() == "x"       # a path's last part is the name
        assert sorted(p.name for p in (wiki_dir / layout.uploads()).iterdir()) == ["passwd"]
        # Too big for a tool call: told how to send it instead.
        text, err = call(client, "upload_file", filename="big.bin", content_base64=base64.b64encode(b"x" * (1 << 20) + b"y").decode())
        assert err and "at most 1 MB" in text and "call upload_file with the filename (and page) alone" in text
        assert not (wiki_dir / layout.uploads(layout.MAIN, "big.bin")).exists()

    def test_a_full_wiki_takes_no_file(self, client, wiki_dir, monkeypatch):
        monkeypatch.setattr(settings, "CONFIG_FILE", "storage-max = 10KB\n")
        (wiki_dir / layout.uploads() / "big.bin").write_bytes(b"x" * 20_000)
        text, err = call(client, "upload_file", filename="more.txt", text="x")
        assert err and "The wiki is full" in text and not (wiki_dir / layout.uploads(layout.MAIN, "more.txt")).exists()


class TestUploadTicket:
    """upload_file without content: a ticket for one upload over HTTP, for an
    assistant that has the file on disk and no token (docs/spec/mcp.md,
    Upload tickets)."""

    @pytest.fixture(autouse=True)
    def login(self, monkeypatch):
        monkeypatch.setattr(settings, "USERS", {"alice": ("pw", TOKEN)})
        monkeypatch.setattr(settings, "MCP_TOKEN", "")   # with users, the token is a user's

    def ticket(self, client, **args):
        text, err = call(client, "upload_file", **args)
        assert not err and text.startswith("Nothing uploaded yet."), text
        found = re.search(r"^curl -H 'Authorization: Bearer (upload-[0-9a-f]{64})' -F file=@PATH http://localhost:5000/api/upload$", text, re.M)
        assert found, text
        return found[1]

    def send(self, client, ticket, data, name="IMG_0001.PNG", **form):
        return client.post("/api/upload", data={"file": (io.BytesIO(data), name), **form},
                           content_type="multipart/form-data", headers={**HOST, "Authorization": f"Bearer {ticket}"})

    def test_it_sends_a_file_from_disk(self, client, git_wiki_dir):
        ticket = self.ticket(client, filename="loaf.png")
        assert not (git_wiki_dir / layout.uploads(layout.MAIN, "loaf.png")).exists()
        big = PNG + b"x" * (1 << 20)                       # more than a tool call takes
        resp = self.send(client, ticket, big)
        assert resp.get_json() == {"url": layout.upload_url(layout.MAIN, "loaf.png"),
                                   "markdown": f"![loaf.png]({layout.upload_url(layout.MAIN, 'loaf.png')})"}
        assert (git_wiki_dir / layout.uploads(layout.MAIN, "loaf.png")).read_bytes() == big
        # An assistant's upload, as the tool's is.
        assert self_log(git_wiki_dir)[0] == "Upload loaf.png (MCP)"

    def test_the_answer_says_what_it_is_for(self, client, wiki_dir):
        text, _ = call(client, "upload_file", filename="deck.pdf")
        assert "within 5 minutes" in text and "works once" in text and "saved as deck.pdf" in text
        assert say.EVERYONE_OPENS in text and "at most 100 MB" in text

    def test_it_works_once(self, client, wiki_dir):
        ticket = self.ticket(client, filename="a.txt")
        assert self.send(client, ticket, b"one").status_code == 200
        resp = self.send(client, ticket, b"two")
        assert resp.status_code == 401 and "used or ran out" in resp.get_json()["error"]
        assert "invalid_token" in resp.headers["WWW-Authenticate"]
        assert sorted(p.name for p in (wiki_dir / layout.uploads()).iterdir()) == ["a.txt"]
        made_up = self.send(client, "upload-" + "0" * 64, b"x")
        assert made_up.status_code == 401 and "used or ran out" in made_up.get_json()["error"]

    def test_the_file_and_place_are_the_tickets(self, client, wiki_dir):
        """Nothing in the form names another file or place, or replaces one."""
        (wiki_dir / layout.uploads(layout.MAIN, "a.txt")).write_text("kept")
        ticket = self.ticket(client, filename="a.txt")
        resp = self.send(client, ticket, b"new", name="other.bin", filename="evil.txt", overwrite="1",
                         unique="1", page=layout.own("alice", "diary"), task="0" * 8)
        assert resp.get_json()["url"] == layout.upload_url(layout.MAIN, "a-2.txt")   # a taken name gets a number, when it is sent
        assert (wiki_dir / layout.uploads(layout.MAIN, "a.txt")).read_text() == "kept"
        assert sorted(p.name for p in (wiki_dir / layout.uploads()).iterdir()) == ["a-2.txt", "a.txt"]

    def test_it_opens_nothing_else(self, client, wiki_dir):
        (wiki_dir / layout.uploads(layout.MAIN, "a.txt")).write_text("x")
        ticket = self.ticket(client, filename="b.txt")
        bearer = {**HOST, "Authorization": f"Bearer {ticket}"}
        assert client.get(layout.upload_url(layout.MAIN, "a.txt"), headers=bearer).status_code == 401
        assert rpc(client, "tools/list", headers=bearer).status_code == 401
        for method, path in (("GET", "/page/main/index"), ("POST", "/api/tasks"), ("POST", "/api/save/main/index")):
            resp = client.open(path, method=method, headers=bearer, json={"title": "x"} if method == "POST" else None)
            assert resp.status_code == 302 and "/login" in resp.headers["Location"], path
        # None of that spent it.
        assert self.send(client, ticket, b"x").status_code == 200

    def test_what_gets_no_ticket(self, client, wiki_dir):
        for args in ({"filename": ".."}, {"filename": ".env"}, {}):
            assert call(client, "upload_file", **args)[1], args

    def test_a_file_over_the_wikis_limit_is_refused(self, client, wiki_dir, monkeypatch):
        monkeypatch.setattr(settings, "CONFIG_FILE", "upload-max = 10KB\n")
        ticket = self.ticket(client, filename="big.bin")
        assert self.send(client, ticket, b"x" * 20_000).status_code == 413
        assert not (wiki_dir / layout.uploads(layout.MAIN, "big.bin")).exists()
        # Refused by its size, before the ticket was looked at: a smaller file still goes.
        assert self.send(client, ticket, b"x").status_code == 200


class TestReadFile:
    def test_an_image_comes_as_an_image(self, client, wiki_dir):
        (wiki_dir / layout.uploads(layout.MAIN, "My Shot.png")).write_bytes(PNG)
        for url in ("/_assets/My%20Shot.png", "/_assets/My Shot.png", "http://localhost:5000/_assets/My%20Shot.png?x=1#y"):
            parts, err = content(client, "read_file", url=url)
            assert not err and parts[0] == {"type": "text", "text": f"My Shot.png (image/png, {len(PNG)} bytes)"}
            assert parts[1] == {"type": "image", "data": base64.b64encode(PNG).decode(), "mimeType": "image/png"}

    def test_a_text_file_comes_as_text(self, client, wiki_dir):
        (wiki_dir / layout.uploads(layout.MAIN, "data.csv")).write_text("a,b\n1,2\n")
        (wiki_dir / layout.uploads(layout.MAIN, "drawing.svg")).write_text("<svg></svg>")
        assert call(client, "read_file", url=layout.upload_url(layout.MAIN, "data.csv")) == ("data.csv (text/csv, 8 bytes):\n\na,b\n1,2\n", False)
        assert "<svg></svg>" in call(client, "read_file", url=layout.upload_url(layout.MAIN, "drawing.svg"))[0]      # SVG is text
        # A long one is cut off, at a character, and says so.
        (wiki_dir / layout.uploads(layout.MAIN, "long.txt")).write_text("ä" * 150_000)
        text, err = call(client, "read_file", url=layout.upload_url(layout.MAIN, "long.txt"))
        assert not err and text.count("ä") == 102_400 and "[cut off after 200 KB." in text

    def test_other_files_are_named_with_the_way_to_fetch_them(self, client, wiki_dir):
        (wiki_dir / layout.uploads(layout.MAIN, "deck.pdf")).write_bytes(b"%PDF-1.4\x00\xff\xfe binary")
        text, err = call(client, "read_file", url=layout.upload_url(layout.MAIN, "deck.pdf"))
        assert not err and text.startswith("deck.pdf (application/pdf, ")
        assert "can't be shown here" in text and "curl -H 'Authorization: Bearer <token>' -o NAME http://localhost:5000<url>" in text
        assert "binary" not in text

    def test_only_uploads_are_read(self, client, wiki_dir):
        (wiki_dir / layout.uploads(layout.MAIN, ".hidden")).write_text("x")
        (wiki_dir / layout.uploads(layout.MAIN, "sub")).mkdir()
        (wiki_dir / layout.uploads(layout.MAIN, "sub/a.txt")).write_text("x")
        for url in ("/_assets/missing.png", "/_assets/../index.md", "/_assets/..%2Findex.md", "/index.md", "/page/main/index",
                    "/_assets/.hidden", "/_assets/sub/a.txt", "/_assets/sub", "/_assets/", "/_tasks/tasks.json",
                    "/spaces/~x/_assets/a.txt"):
            text, err = call(client, "read_file", url=url)
            assert err and text.startswith("No such file"), url
        assert call(client, "read_file", url="")[1] and call(client, "read_file")[1]


class TestFileRoutesWithTheToken:
    """An assistant with a shell sends and fetches files over HTTP, its MCP
    token in place of a session (docs/spec/mcp.md, Files)."""

    @pytest.fixture(autouse=True)
    def login(self, monkeypatch):
        monkeypatch.setattr(settings, "USERS", {"alice": ("pw", TOKEN)})
        monkeypatch.setattr(settings, "MCP_TOKEN", "")   # with users, the token is a user's

    def upload(self, client, name, data, headers=AUTH, **form):
        return client.post("/api/upload", data={"file": (io.BytesIO(data), name), **form},
                           content_type="multipart/form-data", headers={**HOST, **headers})

    def test_upload_and_download(self, client, wiki_dir):
        assert self.upload(client, "deck.pdf", b"%PDF-1").get_json() == {"url": layout.upload_url(layout.MAIN, "deck.pdf")}
        assert (wiki_dir / layout.uploads(layout.MAIN, "deck.pdf")).read_bytes() == b"%PDF-1"
        # Nobody to ask about a taken name: it gets a number, and overwrite counts for nothing.
        assert self.upload(client, "deck.pdf", b"%PDF-2").get_json() == {"url": layout.upload_url(layout.MAIN, "deck-2.pdf")}
        assert self.upload(client, "deck.pdf", b"%PDF-3", overwrite="1").get_json() == {"url": layout.upload_url(layout.MAIN, "deck-3.pdf")}
        assert (wiki_dir / layout.uploads(layout.MAIN, "deck.pdf")).read_bytes() == b"%PDF-1"
        got = client.get(layout.upload_url(layout.MAIN, "deck-2.pdf"), headers={**HOST, **AUTH})
        assert got.status_code == 200 and got.data == b"%PDF-2"

    def test_without_the_token_it_is_the_login_as_ever(self, client, wiki_dir):
        (wiki_dir / layout.uploads(layout.MAIN, "a.txt")).write_text("x")
        assert client.get(layout.upload_url(layout.MAIN, "a.txt"), headers=HOST).status_code == 302
        assert self.upload(client, "b.txt", b"x", headers={}).status_code == 302
        wrong = {"Authorization": "Bearer nope"}
        assert client.get(layout.upload_url(layout.MAIN, "a.txt"), headers={**HOST, **wrong}).status_code == 401
        resp = self.upload(client, "b.txt", b"x", headers=wrong)
        assert resp.status_code == 401 and "invalid_token" in resp.headers["WWW-Authenticate"]
        assert not (wiki_dir / layout.uploads(layout.MAIN, "b.txt")).exists()

    def test_the_token_opens_nothing_else(self, client, wiki_dir):
        for method, path in (("GET", "/page/main/index"), ("GET", "/api/tasks"), ("POST", "/api/tasks"),
                             ("GET", "/edit/main/index"), ("POST", "/api/save/main/index"), ("GET", "/_tasks/tasks.json")):
            resp = client.open(path, method=method, headers={**HOST, **AUTH}, json={"title": "x"} if method == "POST" else None)
            assert resp.status_code == 302 and "/login" in resp.headers["Location"], path


# ── Writing pages ────────────────────────────────────────────────────────────

class TestWritePage:
    def test_creates_a_page(self, client, wiki_dir):
        text, err = call(client, "write_page", slug="main/Tickets/BUG 1234", content="# BUG-1234\n\nCrash on start.")
        assert not err
        assert text.startswith("Created page main/tickets/bug-1234.")
        assert "url: http://localhost:5000/page/main/tickets/bug-1234" in text
        assert f"file: {wiki_dir.resolve()}/main/tickets/bug-1234.md" in text
        assert (wiki_dir / "main/tickets" / "bug-1234.md").read_text() == "# BUG-1234\n\nCrash on start.\n"

    def test_refuses_an_existing_page_without_overwrite(self, client, pages):
        text, err = call(client, "write_page", slug="main/golf", content="# Golf\n\nnew")
        assert err and "already exists" in text and "edit_page" in text
        assert "Werkstatt" in (pages / "main/golf.md").read_text()

    def test_overwrite_replaces_the_page(self, client, pages):
        text, err = call(client, "write_page", slug="main/golf", content="# Golf\n\nnew", overwrite=True)
        assert not err and text.startswith("Replaced page main/golf.")
        assert (pages / "main/golf.md").read_text() == "# Golf\n\nnew\n"

    PLANS = "# Plans\n\n## One\n\nFirst.\n\n## Two\n\nSecond.\n"

    def read_hash(self, client, wiki_dir):
        write_page(wiki_dir, "main/plans", self.PLANS)
        text, _ = call(client, "read_page", slug="main/plans")
        found = re.search(r"^hash: (\w+)$", text, re.M)
        assert found and found[1] == content_hash(self.PLANS)
        return found[1]

    def test_overwrite_from_an_older_read_merges(self, client, git_wiki_dir):
        """The page changed since read_page (the user edited another line):
        the overwrite with base_hash keeps that change."""
        hash_ = self.read_hash(client, git_wiki_dir)
        (git_wiki_dir / "main/plans.md").write_text(self.PLANS.replace("Second.", "Second, by the user."))
        text, err = call(client, "write_page", slug="main/plans", overwrite=True, base_hash=hash_,
                         content=self.PLANS.replace("First.", "First, by the model."))
        assert not err and "were merged" in text
        assert (git_wiki_dir / "main/plans.md").read_text() == \
            self.PLANS.replace("First.", "First, by the model.").replace("Second.", "Second, by the user.")

    def test_overwrite_clashing_with_a_change_writes_nothing(self, client, git_wiki_dir):
        hash_ = self.read_hash(client, git_wiki_dir)
        theirs = self.PLANS.replace("First.", "First, by the user.")
        (git_wiki_dir / "main/plans.md").write_text(theirs)
        text, err = call(client, "write_page", slug="main/plans", overwrite=True, base_hash=hash_,
                         content=self.PLANS.replace("First.", "First, by the model."))
        assert err and "Nothing written" in text
        assert "<<<<<<< yours\nFirst, by the model.\n=======\nFirst, by the user.\n>>>>>>> theirs" in text
        assert "## Two" not in text                    # only where they clash
        assert (git_wiki_dir / "main/plans.md").read_text() == theirs

    def test_overwrite_from_a_version_leaf_doesnt_have_writes_nothing(self, client, git_wiki_dir):
        self.read_hash(client, git_wiki_dir)
        text, err = call(client, "write_page", slug="main/plans", overwrite=True, base_hash="0123456789abcdef",
                         content="# Plans\n\nNew.\n")
        assert err and "no longer has that version" in text
        assert (git_wiki_dir / "main/plans.md").read_text() == self.PLANS

    def test_overwrite_with_the_current_hash_just_writes(self, client, git_wiki_dir):
        hash_ = self.read_hash(client, git_wiki_dir)
        text, err = call(client, "write_page", slug="main/plans", overwrite=True, base_hash=hash_, content="# Plans\n\nNew.")
        assert not err and "merged" not in text and (git_wiki_dir / "main/plans.md").read_text() == "# Plans\n\nNew.\n"

    def test_names_pages_with_similar_names(self, client, pages):
        text, err = call(client, "write_page", slug="main/notes/git-remotes", content="# Git Remotes\n")
        assert not err
        assert "pages with similar names exist" in text and "- main/git-remote | Git remote" in text
        text, _ = call(client, "write_page", slug="main/cooking", content="# Cooking\n")
        assert "similar names" not in text

    def test_warns_about_wikilinks_to_missing_pages(self, client, pages):
        text, _ = call(client, "write_page", slug="main/hub",
                       content="# Hub\n\n[[Golf]] [[Nowhere]] [[task:abcd1234]] `[[Code]]`")
        assert "point to pages that don't exist (yet): [[Nowhere]]" in text
        assert "[[Golf]]" not in text.split("Note:")[1] and "Code" not in text

    def test_refuses_folders_leaf_skips_and_stays_inside(self, client, wiki_dir):
        for slug in ("main/_tasks/tasks", "main/_assets/x", "main/a/_b/c"):
            text, err = call(client, "write_page", slug=slug, content="# X")
            assert err and "folders starting with '_'" in text, slug
        assert not (wiki_dir / layout.tasks() / "tasks.md").exists()
        # A name Windows reads as a device is no page's, and the tool says why.
        for slug in ("main/aux", "main/notes/NUL", "main/Com1"):
            text, err = call(client, "write_page", slug=slug, content="# X")
            assert err and "device's name" in text and "Pick another name" in text, slug
        assert not (wiki_dir / "main/aux.md").exists()
        # A climb is refused, never cleaned into another page's name.
        text, err = call(client, "write_page", slug="main/../outside", content="# X")
        assert err and "is not a usable page name" in text
        assert not [p for p in (wiki_dir.parent, wiki_dir, wiki_dir / "main") if (p / "outside.md").exists()]

    def test_needs_content(self, client, wiki_dir):
        text, err = call(client, "write_page", slug="main/empty", content="  ")
        assert err and "content" in text


class TestEditPage:
    def test_replaces_unique_text(self, client, pages):
        text, err = call(client, "edit_page", slug="main/golf", old_string="Bremsen quietschen.",
                         new_string="Bremsen getauscht.")
        assert not err and text.startswith("Edited page main/golf: replaced 1 occurrence.")
        assert "Bremsen getauscht." in (pages / "main/golf.md").read_text()

    def test_not_found(self, client, pages):
        text, err = call(client, "edit_page", slug="main/golf", old_string="Reifen", new_string="x")
        assert err and "not found" in text and "read_page" in text

    def test_ambiguous_needs_replace_all(self, client, pages):
        write_page(pages, "main/twice", "# Twice\n\nfoo and foo\n")
        text, err = call(client, "edit_page", slug="main/twice", old_string="foo", new_string="bar")
        assert err and "occurs 2 times" in text
        assert (pages / "main/twice.md").read_text() == "# Twice\n\nfoo and foo\n"
        text, err = call(client, "edit_page", slug="main/twice", old_string="foo", new_string="bar",
                         replace_all=True)
        assert not err and "replaced 2 occurrences" in text
        assert (pages / "main/twice.md").read_text() == "# Twice\n\nbar and bar\n"

    def test_empty_new_string_deletes(self, client, pages):
        _, err = call(client, "edit_page", slug="main/git-remote", old_string="## Setup\n\nSet ZONE_GIT_REMOTE in .env.\n\n",
                      new_string="")
        assert not err
        assert (pages / "main/git-remote.md").read_text() == "# Git remote\n\n## Pushing\n\nRun git push to back up.\n"

    def test_several_edits_all_or_nothing(self, client, pages):
        text, err = call(client, "edit_page", slug="main/golf", edits=[
            {"old_string": "Werkstatt", "new_string": "Garage"},
            {"old_string": "## Garage", "new_string": "## Garage (Mai)"},   # sees the edit before it
            {"old_string": "quietschen", "new_string": "neu"}])
        assert not err and text.startswith("Edited page main/golf: applied 3 edits, 3 occurrences.")
        assert (pages / "main/golf.md").read_text() == "# Golf\n\n## Garage (Mai)\n\nTermin beim Mechaniker, Bremsen neu.\n"
        text, err = call(client, "edit_page", slug="main/golf", edits=[
            {"old_string": "Golf", "new_string": "Polo"}, {"old_string": "Reifen", "new_string": "x"}])
        assert err and text.startswith("Edit 2: old_string was not found")
        assert "Polo" not in (pages / "main/golf.md").read_text()

    def test_edits_arguments(self, client, pages):
        assert call(client, "edit_page", slug="main/golf", edits=[])[1]
        assert call(client, "edit_page", slug="main/golf", edits=["x"])[1]
        assert "not both" in call(client, "edit_page", slug="main/golf", old_string="Golf", new_string="x",
                                  edits=[{"old_string": "a", "new_string": "b"}])[0]
        assert call(client, "edit_page", slug="main/golf")[1]

    def test_crlf_in_arguments_matches_lf_files(self, client, pages):
        _, err = call(client, "edit_page", slug="main/git-remote", old_string="## Setup\r\n\r\nSet",
                      new_string="## Setup\r\n\r\nPut")
        assert not err and "## Setup\n\nPut ZONE_GIT_REMOTE" in (pages / "main/git-remote.md").read_text()

    def test_unknown_page_and_no_op(self, client, pages):
        text, err = call(client, "edit_page", slug="main/nope", old_string="a", new_string="b")
        assert err and 'No page "main/nope"' in text
        text, err = call(client, "edit_page", slug="main/golf", old_string="Golf", new_string="Golf")
        assert err and "nothing to change" in text

    def test_only_new_broken_links_are_named(self, client, pages):
        write_page(pages, "main/links", "# Links\n\n[[Old Missing]]\n")
        text, _ = call(client, "edit_page", slug="main/links", old_string="# Links", new_string="# Links [[New Missing]]")
        assert "[[New Missing]]" in text and "Old Missing" not in text


class TestAppendToPage:
    def test_appends_at_the_end(self, client, pages):
        text, err = call(client, "append_to_page", slug="main/golf", content="## Reifen\n\nWinterreifen drauf.")
        assert not err and text.startswith("Appended to page main/golf.")
        assert (pages / "main/golf.md").read_text().endswith(
            "Bremsen quietschen.\n\n## Reifen\n\nWinterreifen drauf.\n")

    def test_under_heading_goes_to_the_end_of_that_section(self, client, pages):
        _, err = call(client, "append_to_page", slug="main/git-remote", content="- also: git pull",
                      under_heading="setup")
        assert not err
        assert (pages / "main/git-remote.md").read_text() == (
            "# Git remote\n\n## Setup\n\nSet ZONE_GIT_REMOTE in .env.\n\n- also: git pull\n\n"
            "## Pushing\n\nRun git push to back up.\n")

    def test_subsections_belong_to_the_section(self, client, wiki_dir):
        write_page(wiki_dir, "main/log", "# Log\n\n## 2026\n\n### Oct\n\na\n\n```\n## not a heading\n```\n\n## 2025\n\nold\n")
        call(client, "append_to_page", slug="main/log", content="b", under_heading="## 2026")
        assert (wiki_dir / "main/log.md").read_text() == (
            "# Log\n\n## 2026\n\n### Oct\n\na\n\n```\n## not a heading\n```\n\nb\n\n## 2025\n\nold\n")

    def test_last_section(self, client, pages):
        call(client, "append_to_page", slug="main/git-remote", content="more", under_heading="Pushing")
        assert (pages / "main/git-remote.md").read_text().endswith("Run git push to back up.\n\nmore\n")

    def test_missing_heading_lists_the_headings(self, client, pages):
        text, err = call(client, "append_to_page", slug="main/git-remote", content="x", under_heading="Nope")
        assert err and '"Setup", "Pushing"' in text


QUICKNOTE = "2026-10-15_09-30-00_alex-prep"
MY_NOTE = layout.own(settings.TEST_USER, QUICKNOTE)   # the user's notes are in their own space


def git(wiki, *args, space=layout.MAIN):
    """git in a space's repository (main's unless named)."""
    import subprocess
    return subprocess.run(["git", *args], cwd=wiki / space, capture_output=True, text=True, check=True,
                          env=settings.GIT_ENV).stdout


def subjects(wiki, space=layout.MAIN):
    """The commit subjects of a space's repository, newest first."""
    import subprocess
    return subprocess.run(["git", "log", "--format=%s"], cwd=wiki / space, capture_output=True,
                          text=True, check=True, env=settings.GIT_ENV).stdout.splitlines()


class TestQuicknoteNotes:
    """Notes over MCP: write_page's note, list_pages' and
    search_wiki's notes filter, file_note (quicknotes.go)."""

    def test_write_page_makes_a_quicknote(self, client, git_wiki_dir):
        text, err = call(client, "write_page", slug="Alex prep", content="Ask about the roadmap.",
                         note=True, summary="for Friday")
        assert not err
        slug = re.search(r"Created note (\S+) ", text).group(1)
        assert re.fullmatch(rf"~/{ME}/home/\d{{4}}-\d{{2}}-\d{{2}}_\d{{2}}-\d{{2}}-\d{{2}}_alex-prep", slug)   # the user's own
        assert "file_note" in text
        # No title in the content: the name becomes it.
        assert (git_wiki_dir / f"{slug}.md").read_text() == "# Alex prep\n\nAsk about the roadmap.\n"
        assert subjects(git_wiki_dir, layout.own(settings.TEST_USER))[0] == f"Create {slug}: for Friday (MCP)"

    def test_the_contents_title_names_it_and_frontmatter_stays_first(self, client, wiki_dir):
        text, _ = call(client, "write_page", slug="", content="# Idea: a/b test\n\nbody", note=True)
        slug = re.search(r"Created note (\S+) ", text).group(1)
        assert slug.endswith("_idea-a-b-test") and "/" not in slug.removeprefix(layout.own(settings.TEST_USER) + "/")
        text, _ = call(client, "write_page", slug="Tagged", content="---\ntags: [x]\n---\nbody", note=True)
        slug = re.search(r"Created note (\S+) ", text).group(1)
        assert (wiki_dir / f"{slug}.md").read_text() == "---\ntags: [x]\n---\n# Tagged\n\nbody\n"

    def test_same_name_in_the_same_second_makes_two_notes(self, client, wiki_dir):
        slugs = {re.search(r"Created note (\S+) ", call(client, "write_page", slug="Twin",
                                                                  content="x", note=True)[0]).group(1)
                 for _ in range(3)}
        assert len(slugs) == 3

    def test_quicknote_refusals(self, client, wiki_dir):
        text, err = call(client, "write_page", slug="", content="no title", note=True)
        assert err and "title" in text
        text, err = call(client, "write_page", slug="x", content="# X", note=True, overwrite=True)
        assert err and "always a new one" in text

    def test_list_and_search_only_quicknotes(self, client, pages):
        note = layout.own(settings.TEST_USER, QUICKNOTE)                  # the user's notes are in their own space
        write_page(pages, note, "# Alex prep\n\nBremsen beim Golf ansprechen.\n")
        text, _ = call(client, "list_pages", notes=True)
        assert text.startswith("Notes") and f"\n{note} | " in text and "main/golf |" not in text
        text, _ = call(client, "search_wiki", query="Bremsen", notes=True)
        assert f"slug: {note}\n" in text and "slug: main/golf" not in text
        assert f"slug: main/golf" in call(client, "search_wiki", query="Bremsen")[0]
        (pages / f"{note}.md").unlink()
        assert call(client, "list_pages", notes=True)[0] == "No notes."

    def test_move_to_the_wiki(self, client, git_wiki_dir):
        write_page(git_wiki_dir, MY_NOTE, "# Alex prep\n\nnotes\n")
        write_page(git_wiki_dir, "main/hub", f"# Hub\n\n[[/{MY_NOTE}]]\n")
        args = {"slug": MY_NOTE, "name": "Alex Sam debrief", "folder": "main/conversations", "keep_date": True}
        text, err = call(client, "file_note", **args)
        assert err and (git_wiki_dir / f"{MY_NOTE}.md").exists()   # into the main space: asked first
        text, err = call(client, "file_note", **args, confirm=confirm_of(text))
        assert not err, text
        new = "main/conversations/2026-10-15_alex-sam-debrief"
        assert text.startswith(f"Moved note {MY_NOTE} into the wiki as {new};")
        assert (git_wiki_dir / f"{new}.md").exists() and not (git_wiki_dir / f"{MY_NOTE}.md").exists()
        assert (git_wiki_dir / "main/hub.md").read_text() == f"# Hub\n\n[[/{new}]]\n"
        assert subjects(git_wiki_dir)[0] == f"{say.page_moved_here(new)} (MCP)"   # never the note's name

    def test_append_to_a_page(self, client, git_wiki_dir):
        write_page(git_wiki_dir, MY_NOTE, "---\ntags: [people]\n---\n# Alex prep\n\n## Topics\n\nRoadmap\n")
        write_page(git_wiki_dir, "main/people/alex", "# Alex\n\nLead.\n")
        write_page(git_wiki_dir, "main/hub", f"# Hub\n\n[[/{MY_NOTE}]]\n")
        args = {"slug": MY_NOTE, "page": "main/people/alex", "summary": "1:1"}
        text, err = call(client, "file_note", **args)
        assert err and (git_wiki_dir / f"{MY_NOTE}.md").exists()   # into the main space: asked first
        text, err = call(client, "file_note", **args, confirm=confirm_of(text))
        assert not err, text
        assert "as the section “Alex prep (2026-10-15)”" in text
        assert "url: http://localhost:5000/page/main/people/alex#alex-prep-2026-10-15" in text
        page = (git_wiki_dir / "main/people" / "alex.md").read_text()
        assert page.startswith("---\ntags: people\n---\n# Alex\n")
        assert page.endswith("## Alex prep (2026-10-15)\n\n### Topics\n\nRoadmap\n")
        assert not (git_wiki_dir / f"{MY_NOTE}.md").exists()
        assert "[[/main/people/alex#Alex prep (2026-10-15)" in (git_wiki_dir / "main/hub.md").read_text()
        assert subjects(git_wiki_dir)[0] == "Append a note to main/people/alex (MCP)"   # neither the note's name nor the summary

    def test_file_refusals(self, client, pages):
        write_page(pages, MY_NOTE, "# Alex prep\n")
        for args, words in [({"slug": "main/golf", "name": "x"}, "not a note"),
                            ({"slug": MY_NOTE}, "either name"),
                            ({"slug": MY_NOTE, "name": "x", "page": "main/golf"}, "either name"),
                            ({"slug": MY_NOTE, "page": "main/nowhere"}, 'No page "main/nowhere"'),
                            ({"slug": MY_NOTE, "folder": layout.MAIN, "name": "golf"}, "already exists"),
                            ({"slug": MY_NOTE, "folder": layout.own(settings.TEST_USER), "name": "2026-01-01_10-00-00_x"},
                             "still be a note"),
                            ({"slug": MY_NOTE, "page": "main/golf", "heading": "Werkstatt"}, "already has a section")]:
            text, err = call(client, "file_note", **args)
            assert err and words in text, (args, text)
        assert (pages / f"{MY_NOTE}.md").exists()


class TestRenamePage:
    def test_moves_the_page_and_its_links(self, client, pages):
        write_page(pages, "main/hub", "# Hub\n\nSee [[golf]] and [car](golf).\n")
        # The task is in the own space: its link to main's page names main.
        tid = client.post("/api/tasks", json={"title": "Fix [[/main/golf]]"}, headers=HOST).get_json()["id"]
        text, err = call(client, "rename_page", slug="main/golf", new_slug="main/cars/golf")
        assert not err and text.startswith("Renamed page main/golf to main/cars/golf. Links to it were updated in 2 files.")
        assert not (pages / "main/golf.md").exists() and (pages / "main/cars" / "golf.md").exists()
        assert (pages / "main/hub.md").read_text() == "# Hub\n\nSee [[cars/golf]] and [car](cars/golf).\n"
        assert call(client, "search_tasks", query="Fix")[0].count("[[/main/cars/golf]]") == 1
        assert tid

    def test_a_moved_page_keeps_its_own_relative_links(self, client, pages):
        write_page(pages, "main/golf", "# Golf\n\nSee [hub](hub.md), [bug](tickets/bug-1) and [[hub]].\n")
        write_page(pages, "main/hub", "# Hub\n")
        write_page(pages, "main/tickets/bug-1", "# Bug 1\n")
        text, err = call(client, "rename_page", slug="main/golf", new_slug="main/cars/golf")
        assert not err
        assert (pages / "main/cars" / "golf.md").read_text() == (
            "# Golf\n\nSee [hub](../hub.md), [bug](../tickets/bug-1) and [[hub]].\n")

    def test_refusals(self, client, pages):
        assert call(client, "rename_page", slug="main/index", new_slug="main/home")[1]
        text, err = call(client, "rename_page", slug="main/golf", new_slug="main/git-remote")
        assert err and "already exists" in text
        assert call(client, "rename_page", slug="main/golf", new_slug="main/golf")[1]


class TestRenameFolder:
    @pytest.fixture()
    def tree(self, wiki_dir):
        write_page(wiki_dir, "main/tickets/bug-1", "# Bug 1\n\nSee [[tickets/sub/bug-2]].\n")
        write_page(wiki_dir, "main/tickets/sub/bug-2", "# Bug 2\n")
        write_page(wiki_dir, "main/tickets-old", "# Not in the folder\n")
        write_page(wiki_dir, "main/hub", "# Hub\n\n[[tickets/bug-1]] and [two](/page/main/tickets/sub/bug-2)\n")
        (wiki_dir / "main/tickets" / "shot.png").write_bytes(b"png")
        return wiki_dir

    def test_moves_every_page_and_their_links(self, client, tree):
        tid = client.post("/api/tasks", json={"title": "Fix [[/main/tickets/bug-1]]"}, headers=HOST).get_json()["id"]
        text, err = call(client, "rename_page", slug="main/tickets/", new_slug="main/work/tickets")
        assert not err and text.startswith("Moved folder main/tickets/ to main/work/tickets/: 2 pages.")
        assert "- main/tickets/sub/bug-2 → main/work/tickets/sub/bug-2" in text
        assert (tree / "main/work/tickets/bug-1.md").read_text() == "# Bug 1\n\nSee [[work/tickets/sub/bug-2]].\n"
        assert (tree / "main/work/tickets/sub/bug-2.md").exists()
        assert (tree / "main/hub.md").read_text() == (
            "# Hub\n\n[[work/tickets/bug-1]] and [two](/page/main/work/tickets/sub/bug-2)\n")
        assert (tree / "main/tickets-old.md").exists()
        assert call(client, "search_tasks", query="Fix")[0].count("[[/main/work/tickets/bug-1]]") == 1 and tid
        # Other files stay, so the folder does; emptied subfolders go.
        assert (tree / "main/tickets" / "shot.png").exists() and not (tree / "main/tickets" / "sub").exists()

    def test_moved_pages_relative_links_still_reach_their_targets(self, client, tree):
        write_page(tree, "main/tickets/bug-3", "# Bug 3\n\n[up](../hub.md) and [sib](sub/bug-2.md)\n")
        text, err = call(client, "rename_page", slug="main/tickets/", new_slug="main/work/tickets")
        assert not err
        assert (tree / "main/work/tickets/bug-3.md").read_text() == (
            "# Bug 3\n\n[up](../../hub.md) and [sib](sub/bug-2.md)\n")

    def test_a_folder_without_the_slash_when_no_page_has_its_name(self, client, tree):
        text, err = call(client, "rename_page", slug="main/tickets", new_slug="main/Archive/Tickets")
        assert not err and "to main/archive/tickets/" in text
        assert (tree / "main/archive/tickets/bug-1.md").exists()

    def test_a_page_of_the_folders_name_wins_without_the_slash(self, client, tree):
        write_page(tree, "main/tickets", "# Tickets\n")
        text, err = call(client, "rename_page", slug="main/tickets", new_slug="main/ticket-list")
        assert not err and text.startswith("Renamed page main/tickets to main/ticket-list.")
        assert (tree / "main/tickets/bug-1.md").exists()

    def test_refusals(self, client, tree):
        write_page(tree, "main/done/bug-1", "# Taken\n")
        text, err = call(client, "rename_page", slug="main/tickets/", new_slug="main/done")
        assert err and "done/bug-1" in text and (tree / "main/tickets/sub/bug-2.md").exists()
        assert not (tree / "main/done/sub").exists()
        text, err = call(client, "rename_page", slug="main/tickets/", new_slug="main/tickets/inner")
        assert err and "inside itself" in text
        assert call(client, "rename_page", slug="main/tickets/", new_slug="main/tickets")[1]
        assert call(client, "rename_page", slug="main/tickets/", new_slug="main/_hidden")[1]
        assert call(client, "rename_page", slug="main/nothing/", new_slug="main/x")[1]


class TestReplaceInPages:
    @pytest.fixture()
    def notes(self, wiki_dir):
        write_page(wiki_dir, "main/a", "# A\n\nBUG-12 and bug-13 here.\n\n```\nBUG-12 in a block\n```\n\nand `BUG-12` inline\n")
        write_page(wiki_dir, "main/tickets/b", "# B\n\nFixed BUG-99.\n")
        write_page(wiki_dir, "main/c", "# C\n\nnothing\n")
        return wiki_dir

    def test_dry_run_shows_and_writes_nothing(self, client, notes):
        before = (notes / "main/a.md").read_text()
        text, err = call(client, "replace_in_pages", find="BUG-", replace="ONE-")
        assert not err and text.startswith("Dry run, nothing written: would replace 2 occurrences on 2 pages outside code.")
        assert "\nmain/a\n  3: - BUG-12 and bug-13 here.\n  3: + ONE-12 and bug-13 here." in text
        assert "main/tickets/b\n  3: - Fixed BUG-99." in text
        assert (notes / "main/a.md").read_text() == before

    def test_writes_outside_code(self, client, notes):
        text, err = call(client, "replace_in_pages", find="BUG-", replace="ONE-", ignore_case=True, dry_run=False)
        assert not err and text.startswith("Replaced 3 occurrences on 2 pages outside code, in one commit: main/a, main/tickets/b")
        assert (notes / "main/a.md").read_text() == (
            "# A\n\nONE-12 and ONE-13 here.\n\n```\nBUG-12 in a block\n```\n\nand `BUG-12` inline\n")
        assert (notes / "main/tickets/b.md").read_text() == "# B\n\nFixed ONE-99.\n"

    def test_include_code(self, client, notes):
        call(client, "replace_in_pages", find="BUG-12", replace="X", include_code=True, dry_run=False)
        assert (notes / "main/a.md").read_text().count("X") == 3

    def test_regex_groups_and_under(self, client, notes):
        text, err = call(client, "replace_in_pages", find=r"BUG-(\d+)", replace=r"[[tickets/bug-\1]]",
                         regex=True, under="main/tickets", dry_run=False)
        assert not err and (notes / "main/tickets/b.md").read_text() == "# B\n\nFixed [[tickets/bug-99]].\n"
        assert "BUG-12 and" in (notes / "main/a.md").read_text()
        assert "don't exist (yet): [[tickets/bug-99]]" in text

    def test_max_pages_guards_the_write(self, client, notes):
        text, err = call(client, "replace_in_pages", find="BUG-", replace="X", max_pages=1)
        assert not err and "more pages than max_pages (1)" in text
        text, err = call(client, "replace_in_pages", find="BUG-", replace="X", max_pages=1, dry_run=False)
        assert err and "2 pages, more than max_pages (1)" in text
        assert "BUG-99" in (notes / "main/tickets/b.md").read_text()

    def test_dry_run_limit(self, client, notes):
        text, _ = call(client, "replace_in_pages", find="#", replace="##", limit=1)
        assert "the first 1 of 4 changed lines shown" in text and "tickets/b" not in text

    def test_no_match_and_errors(self, client, notes):
        assert call(client, "replace_in_pages", find="zzz", replace="y")[0] == 'Nothing matches "zzz" outside code.'
        assert call(client, "replace_in_pages", find="a\nb", replace="y")[1]
        assert call(client, "replace_in_pages", find="(", replace="y", regex=True)[1]
        text, err = call(client, "replace_in_pages", find="BUG-(\\d+)", replace=r"\2", regex=True)
        assert err and "replace:" in text
        assert call(client, "replace_in_pages", find="OA", replace="y", under="nope")[1]
        assert call(client, "replace_in_pages", find="OA", replace="y", dry_run="no")[1]

    def test_a_regex_re2_cant_take_is_refused(self, client, notes):
        # Lookarounds and backreferences can backtrack without end: RE2 has none.
        for find in ("BUG(?=-12)", r"(BUG)-\1"):
            text, err = call(client, "replace_in_pages", find=find, replace="y", regex=True)
            assert err and "no lookarounds or backreferences" in text, text
        assert "BUG-12" in (notes / "main/a.md").read_text()

    def test_literal_is_not_a_regex(self, client, notes):
        write_page(notes, "main/d", "# D\n\ncost $5 (approx.)\n")
        call(client, "replace_in_pages", find="$5 (approx.)", replace=r"\1 €5", dry_run=False)
        assert (notes / "main/d.md").read_text() == "# D\n\ncost \\1 €5\n"


class TestDeletePage:
    def test_deletes_and_names_pages_still_linking(self, client, pages):
        write_page(pages, "main/hub", "# Hub\n\n[[Golf]]\n")
        text, err = call(client, "delete_page", slug="main/golf")
        assert not err and text.startswith("Deleted page main/golf.")
        assert "still link to it: main/hub" in text
        assert not (pages / "main/golf.md").exists()

    def test_home_page_stays(self, client, pages):
        text, err = call(client, "delete_page", slug="main/index")
        assert err and (pages / "main/index.md").exists()


@pytest.mark.skipif(not settings.GIT_ENABLED, reason="git not installed")
class TestWritesCommit:
    def test_each_write_is_a_commit_marked_mcp(self, client, git_wiki_dir, monkeypatch):
        import subprocess
        def subjects(space=layout.MAIN):
            return subprocess.run(["git", "log", "--format=%s"], cwd=git_wiki_dir / space, capture_output=True,
                                  text=True, check=True, env=settings.GIT_ENV).stdout.splitlines()

        call(client, "write_page", slug="main/mcp-notes", content="# MCP notes\n\nfirst", summary="start notes")
        call(client, "append_to_page", slug="main/mcp-notes", content="second")
        call(client, "edit_page", slug="main/mcp-notes", old_string="first", new_string="1st",
             summary="  shorten\n wording ")
        call(client, "rename_page", slug="main/mcp-notes", new_slug="main/notes/mcp")
        tid = call(client, "create_task", title="Ship it", summary="from chat")[0]
        short = re.search(r"\nid: (\w+)", tid).group(1)
        call(client, "update_task", id=short, status="done")
        call(client, "replace_in_pages", find="1st", replace="first", dry_run=False, summary="spell out")
        call(client, "rename_page", slug="main/notes/", new_slug="main/old-notes")
        call(client, "delete_page", slug="main/old-notes/mcp")
        assert subjects(layout.own(settings.TEST_USER))[:2] == ["Complete task (MCP)", "Create task: from chat (MCP)"]   # the user's own task
        assert subjects()[:7] == [
            "Delete main/old-notes/mcp (MCP)",
            "Move main/notes/ to main/old-notes/ (MCP)",
            'Replace "1st": spell out (MCP)',
            "Rename main/mcp-notes to main/notes/mcp (MCP)",
            "Update main/mcp-notes: shorten wording (MCP)",
            "Append to main/mcp-notes (MCP)",
            "Create main/mcp-notes: start notes (MCP)",
        ]
        for space in (layout.MAIN, layout.own(settings.TEST_USER)):
            status = subprocess.run(["git", "status", "--porcelain"], cwd=git_wiki_dir / space, capture_output=True,
                                    text=True, env=settings.GIT_ENV).stdout
            assert status == "", space


@pytest.mark.skipif(not settings.GIT_ENABLED, reason="git not installed")
class TestOpenInTheEditor:
    """The editor auto-saves without committing. A model's write must neither
    take that draft into its own commit nor lose it."""

    @pytest.fixture()
    def draft(self, client, git_wiki_dir):
        call(client, "write_page", slug="main/p", content="# P\n\nline one")
        resp = client.post("/api/save/main/p", data={"content": "# P\n\nline one\nMY DRAFT\n"}, headers=HOST)
        assert resp.status_code == 200
        return git_wiki_dir

    def log(self, wiki):
        import subprocess
        return subprocess.run(["git", "log", "--format=%s"], cwd=wiki / layout.MAIN, capture_output=True, text=True,
                              env=settings.GIT_ENV).stdout.splitlines()

    def test_draft_committed_as_the_users_first(self, client, draft):
        text, err = call(client, "edit_page", slug="main/p", old_string="line one", new_string="line ONE")
        assert not err and 'committed first, as "Save main/p", and kept' in text
        assert self.log(draft)[:2] == ["Update main/p (MCP)", "Save main/p"]
        diff = git(draft, "show", "--format=", "HEAD", "--", "p.md")
        assert "+line ONE" in diff and "+MY DRAFT" not in diff

    def test_overwrite_keeps_the_draft_in_history(self, client, draft):
        call(client, "write_page", slug="main/p", content="# P\n\nreplaced", overwrite=True)
        assert self.log(draft)[1] == "Save main/p"
        assert "MY DRAFT" in git(draft, "show", "HEAD~1:p.md")

    def test_delete_keeps_the_draft_in_history(self, client, draft):
        call(client, "delete_page", slug="main/p")
        assert self.log(draft)[:2] == ["Delete main/p (MCP)", "Save main/p"]

    def test_editor_then_sees_a_conflict(self, client, draft):
        hash_before = content_hash("# P\n\nline one\nMY DRAFT\n")
        call(client, "append_to_page", slug="main/p", content="from the model")
        resp = client.post("/api/save/main/p", data={"content": "# P\n\nmine\n", "file_hash": hash_before},
                           headers=HOST)
        assert resp.status_code == 409          # the editor shows "File was modified" instead of overwriting
        assert "from the model" in (draft / "main/p.md").read_text()

    def test_nothing_pending_no_note(self, client, git_wiki_dir):
        call(client, "write_page", slug="main/q", content="# Q")
        text, _ = call(client, "edit_page", slug="main/q", old_string="# Q", new_string="# Q2")
        assert "Note" not in text and self.log(git_wiki_dir)[0] == "Update main/q (MCP)"


@pytest.mark.skipif(not settings.GIT_ENABLED, reason="git not installed")
class TestHistory:
    @pytest.fixture()
    def versions(self, client, git_wiki_dir):
        call(client, "write_page", slug="main/notes/p", content="# P\n\nv1", summary="first")
        call(client, "edit_page", slug="main/notes/p", old_string="v1", new_string="v2")
        call(client, "write_page", slug="main/other", content="# Other")
        # The task commits into the user's own repository: a second later, so
        # history's order across the two repositories is told (it orders them
        # by the second; Y08's tie-break red would make this sleep needless).
        time.sleep(1.05)
        call(client, "create_task", title="A task")
        return git_wiki_dir

    def test_recent_changes(self, client, versions):
        text, err = call(client, "history")
        assert not err
        rows = text.splitlines()
        assert rows[0].startswith("Changes, newest first ("), text
        # Each space's commits name it; the task is the user's own, in their space.
        own = re.escape(layout.own(settings.TEST_USER))
        assert re.fullmatch(rf"\d{{4}}-\d\d-\d\d \d\d:\d\d \| [0-9a-f]{{7}}@{own} \| Create task \(by {ME} through an assistant\) \| \"A task\" \(task [0-9a-f]{{8}}\)", rows[1]), text
        assert "@main | " in rows[2] and rows[2].endswith(f"| Create main/other (by {settings.TEST_USER} through an assistant) | main/other"), text
        assert "@main | " in rows[4] and rows[4].endswith(f"| Create main/notes/p: first (by {settings.TEST_USER} through an assistant) | main/notes/p"), text
        assert call(client, "history", under="main/notes")[0].count("\n") == 2
        from datetime import date, timedelta
        tomorrow = (date.today() + timedelta(days=1)).isoformat()
        assert call(client, "history", since=tomorrow)[0] == f"No changes since {tomorrow}."
        assert call(client, "history", since="yesterday")[1]

    def test_lists_uncommitted(self, client, versions):
        (versions / "main/other.md").write_text("# Other\n\nedited on disk\n")
        text = call(client, "history")[0]
        assert text.startswith("Not committed yet (edited in the browser or on disk): main/other (")

    def test_says_when_git_cant_tell_what_is_uncommitted(self, client, versions):
        (versions / "main/other.md").write_text("# Other\n\nedited on disk\n")
        (versions / "main/.git" / "index").write_bytes(b"not an index")
        text = call(client, "history")[0]
        assert text.startswith("Couldn't tell which files aren't committed yet (see Zonewiki's log).\n")

    def test_page_versions_and_a_diff(self, client, versions):
        text, err = call(client, "history", slug="main/notes/p")
        assert not err
        rows = text.splitlines()
        assert rows[0].startswith("Versions of main/notes/p, newest first (all 2)")
        assert rows[1].endswith(f"| +1 -1 | Update main/notes/p (by {settings.TEST_USER} through an assistant)")
        sha = rows[2].split(" | ")[0]
        diff = call(client, "history", slug="main/notes/p", version=sha)[0]
        assert diff.startswith(f"main/notes/p, version {sha} of ") and "+v1" in diff
        assert call(client, "history", slug="main/notes/p", version="deadbeef")[1]
        assert call(client, "history", version=sha)[1]
        assert call(client, "history", slug="main/nope")[1]

    def test_restore_a_version(self, client, versions):
        sha = call(client, "history", slug="main/notes/p")[0].splitlines()[2].split(" | ")[0]
        text, err = call(client, "restore_page", slug="main/notes/p", version=sha, summary="undo")
        assert not err and text.startswith(f"Restored main/notes/p as of version {sha}")
        assert (versions / "main/notes" / "p.md").read_text() == "# P\n\nv1\n"
        assert self_log(versions)[0] == f"Restore main/notes/p to {sha}: undo (MCP)"
        assert "already reads as" in call(client, "restore_page", slug="main/notes/p", version=sha)[0]

    def test_bring_back_a_deleted_page(self, client, versions):
        call(client, "delete_page", slug="main/other")
        rows = call(client, "history", slug="main/other")[0].splitlines()
        assert "(deleted" in rows[0]
        deleted_sha, created_sha = rows[1].split(" | ")[0], rows[2].split(" | ")[0]
        assert "pick the version before it" in call(client, "restore_page", slug="main/other", version=deleted_sha)[0]
        text, err = call(client, "restore_page", slug="main/other", version=created_sha)
        assert not err and text.startswith("Brought back the deleted page main/other")
        assert (versions / "main/other.md").read_text() == "# Other\n"

    def test_without_git(self, client, pages, monkeypatch):
        monkeypatch.setattr(settings, "GIT_ENABLED", False)
        text = call(client, "history")[0]
        assert "keeps no history" in text and "git" not in text


def self_log(wiki, space=layout.MAIN):
    """The commit subjects of a space's repository (main's unless named), newest first."""
    import subprocess
    return subprocess.run(["git", "log", "--format=%s"], cwd=wiki / space, capture_output=True, text=True,
                          env=settings.GIT_ENV).stdout.splitlines()


# ── Writing tasks ────────────────────────────────────────────────────────────

# The user's Inbox (tasks in no list) and My tasks' order are kept in their
# own space, so their commits are in its repository.
INBOX = layout.own(settings.TEST_USER)


def _task_id(text: str) -> str:
    return re.search(r"\nid: (\w+)", text).group(1)


class TestCreateTask:
    def test_suggests_the_tags_of_similar_tasks(self, client, wiki_dir):
        task(client, title="Call the plumber about the boiler", tags=["home", "calls"])
        done = task(client, title="Boiler service appointment", tags=["home"])
        close(client, done["id"], completed=True)
        task(client, title="Quarterly report", tags=["work"])
        text, err = call(client, "create_task", title="Boiler pressure check", tags=["calls"])
        assert not err
        hint = text.split("Tags on similar tasks")[1]
        assert "#home (2)" in hint and "#work" not in hint and "#calls" not in hint
        assert "New tags" not in text
        # Nothing alike: no suggestion.
        assert "similar tasks" not in call(client, "create_task", title="Zebra crossing")[0]

    def test_names_tags_used_nowhere_else(self, client, wiki_dir):
        write_page(wiki_dir, "main/notes", "---\ntags: [meetings]\n---\n# Notes\n")
        task(client, title="Standup", tags=["work"])
        text, _ = call(client, "create_task", title="Sync", tags=["meeting", "work"])
        assert "New tags, used nowhere else yet: #meeting." in text

    def test_creates_with_fields(self, client, wiki_dir):
        text, err = call(client, "create_task", title="Renew passport", description="at the Bürgeramt",
                         tags=["admin", "#home"], due="2026-11-01", start="2026-10-20")
        assert not err and text.startswith(f"Created (today is {date.today()}).\n\nTask: Renew passport\n")
        assert f"status: open · private · tags: #admin #home · {FROM_ME} · start: 2026-10-20 · due: 2026-11-01" in text
        assert re.search(r"\nid: [0-9a-f]{8}\n", text)
        assert "at the Bürgeramt" in text

    def test_repeat_and_keep(self, client, wiki_dir):
        text, _ = call(client, "create_task", title="Water plants", due="2026-10-10",
                       repeat="weekly", repeat_every=2, repeat_from="completion")
        assert "repeats every 2 weeks after completion" in text
        text, _ = call(client, "create_task", title="Milk", keep=True, repeat="daily")
        assert "keep task" in text and "repeats" not in text

    def test_date_words_use_zones_today(self, client, wiki_dir):
        # "tomorrow" is resolved by Zonewiki, so a client without the date (or
        # with a wrong one) still gets it right.
        today = date.today()
        text, err = call(client, "create_task", title="Call Bob", due="tomorrow", start="today")
        assert not err
        assert f"start: {today} · due: {today + timedelta(days=1)}" in text
        tid = _task_id(text)
        text, _ = call(client, "update_task", id=tid, due="+2w")
        assert f"due: {today + timedelta(weeks=2)}" in text
        friday = today + timedelta(days=(4 - today.weekday() + 6) % 7 + 1)
        assert f"due: {friday}" in call(client, "update_task", id=tid, due="Fri")[0]

    def test_a_new_task_goes_to_the_inbox_unless_it_names_a_list(self, client, wiki_dir):
        # No list takes a new task by being pinned first, nor gives it its tags:
        # without a list it is in the Inbox, in no list: the user's own, private.
        list_page(client, wiki_dir, "main/my-tasks", "# My tasks\n\n[[tasks: list=task new=work view=today pin=1]]\n")
        make_list(client, "groceries", headers=HOST)
        text = call(client, "create_task", title="Report")[0]
        assert "list:" not in text and "list=" not in text and "#work" not in text and "status: open · private · " in text
        assert "tags: #urgent" in call(client, "create_task", title="Fix", tags=["urgent"])[0]
        assert "tags: #x" in call(client, "create_task", title="Y", tags="x")[0]
        # Put in a list: there, with just its tags.
        text = call(client, "create_task", title="Milk", list="Groceries", tags=["weekly"])[0]
        assert "tags: #weekly" in text and "list: groceries" in text and "#work" not in text
        assert "list: task" in call(client, "create_task", title="Listed", list="task")[0]
        for none in ("", "inbox", " #Inbox ", "none"):
            text, err = call(client, "create_task", title="Loose", list=none)
            assert not err and "list:" not in text and "#work" not in text, none
        # A list's name as a tag is a tag; a list that isn't there is said.
        text = call(client, "create_task", title="Tagged", tags=["groceries"])[0]
        assert "tags: #groceries" in text and "list:" not in text
        text, err = call(client, "create_task", title="Nowhere", list="nosuch")
        assert err and "No list #nosuch" in text
        # The Inbox is the user's alone: nobody else is assigned a task there.
        text, err = call(client, "create_task", title="For bob", assignee="bob")
        assert err and "A task assigned to someone else has to be in a shared list" in text
        # The Inbox by its name has them, and not a list's.
        text = call(client, "search_tasks", list="inbox")[0]
        assert all(f"Task: {t}" in text for t in ("Report", "Fix", "Y", "Loose", "Tagged"))
        assert "Task: Milk" not in text and "Task: Listed" not in text and "Task: For bob" not in text
        files = json.loads((wiki_dir / layout.tasks_file(layout.own(settings.TEST_USER))).read_text())
        main = wiki_dir / layout.tasks_file()                              # none in the main space's
        assert {t["title"]: t.get("list") for t in files}["Report"] is None and json.loads(main.read_text()) == []
        # Moved with update_task into a list of the main space (asked first: everyone sees it there), and back
        # into the Inbox only while it is no one else's: a shared task stays in a shared list.
        tid = _task_id(call(client, "create_task", title="Moves")[0])
        text, err = call(client, "update_task", id=tid, list="groceries")
        assert err and "moves to the main space" in text
        assert "list: groceries" in call(client, "update_task", id=tid, list="groceries", confirm=confirm_of(text))[0]
        for none in ("", "inbox"):
            text, err = call(client, "update_task", id=tid, list=none)
            assert err and "A shared task is always in a list" in text, none
        # A task in one's own list goes back into the Inbox by its name, or by none.
        assert make_list(client, "errands", private=True, headers=HOST).status_code == 302
        tid = _task_id(call(client, "create_task", title="Own", list="private/errands")[0])
        inbox = wiki_dir / layout.tasks_file(layout.own(settings.TEST_USER))
        for none in ("", "inbox"):
            assert "Own" not in [t["title"] for t in json.loads(inbox.read_text())]
            text, err = call(client, "update_task", id=tid, list=none)
            assert not err and "list:" not in text, (none, text)
            assert {t["title"]: t.get("list") for t in json.loads(inbox.read_text())}["Own"] is None
            assert "list: private/errands" in call(client, "update_task", id=tid, list="private/errands")[0]

    def test_a_task_list_is_made_once(self, client, wiki_dir):
        text, err = call(client, "create_task_list", name="#Shop runs", summary="for the weekend")
        assert not err and "Created the list shop-runs, seen with its tasks by the space Wiki, the main space " in text
        assert "/tasks?list=shop-runs" in text
        assert f'{{"name": "shop-runs", "owners": ["{settings.TEST_USER}"], "tabs": [' in (wiki_dir / layout.lists_file()).read_text()
        # An assistant's list is pinned as one made in the browser is: last, a pill of the switcher, the user's pin.
        own = wiki_dir / layout.lists_file(layout.own(settings.TEST_USER))
        assert '"pinned": ["shop-runs"]' in own.read_text() and "pinned" not in (wiki_dir / layout.lists_file()).read_text()
        assert "Created the list later" in call(client, "create_task_list", name="later")[0]
        assert '"pinned": ["shop-runs", "later"]' in own.read_text()
        # inbox and none name the Inbox: no list is called so.
        for name in ("inbox", " #Inbox", "none"):
            text, err = call(client, "create_task_list", name=name)
            assert err and "names the Inbox" in text, name
        text, err = call(client, "rename_task_list", list="later", new_name="inbox")
        assert err and "names the Inbox" in text
        text, err = call(client, "create_task_list", name="shop-runs")
        assert err and "There is a list #shop-runs already" in text
        assert call(client, "create_task_list", name="a,b")[1] and call(client, "create_task_list", name=" ")[1]
        # A private list is the user's own.
        text, err = call(client, "create_task_list", name="errands", space="private")
        assert not err and text.startswith(f"Created the list private/errands, seen with its tasks by only {settings.TEST_USER} ")

    def test_bad_input_is_a_tool_error(self, client, wiki_dir):
        text, err = call(client, "create_task", title="x", due="next week")
        assert err and "YYYY-MM-DD, today, tomorrow" in text
        assert call(client, "create_task", title="x", due="2026-02-30")[1]
        # A day of one digit is no date here, as in quick-add: nothing is kept as typed (no task, below).
        text, err = call(client, "create_task", title="x", due="2026-1-5")
        assert err and "YYYY-MM-DD" in text
        text, err = call(client, "create_task", title="  ")
        assert err and "title" in text
        text, err = call(client, "create_task", title="x", repeat="hourly")
        assert err and "repeat must be" in text
        assert call(client, "search_tasks", status="all")[0].endswith("No matching tasks.")


class TestTaskImportance:
    def test_set_shown_and_cleared(self, client):
        text, err = call(client, "create_task", title="Tax return", importance="high")
        assert not err and f"status: open · private · {FROM_ME} · importance: high" in text
        tid = _task_id(text)
        assert "importance: low" in call(client, "update_task", id=tid, importance="low")[0]
        text, err = call(client, "update_task", id=tid, importance="normal")
        assert not err and "importance" not in text
        assert "importance" not in call(client, "create_task", title="Plain")[0]
        text, err = call(client, "update_task", id=tid, importance="urgent")
        assert err and text == "importance must be high, normal or low"
        assert call(client, "create_task", title="X", importance=1)[1]


class TestUpdateTask:
    def test_changes_only_given_fields(self, client, wiki_dir):
        tid = _task_id(call(client, "create_task", title="Report", tags=["work"], due="2026-10-15",
                            description="draft")[0])
        text, err = call(client, "update_task", id=tid, due="2026-10-20", add_tags=["urgent", "WORK"])
        assert not err
        assert f"tags: #work #urgent · {FROM_ME} · due: 2026-10-20" in text and "draft" in text
        # The field's name before it was "description": refused, not dropped without a word.
        text, err = call(client, "update_task", id=tid, notes="lost?")
        assert err and "give it as description, not notes" in text
        assert call(client, "create_task", title="X", notes="lost?")[1]
        text, err = call(client, "update_task", id=tid, description="final")
        assert not err and "final" in text and "draft" not in text
        text, _ = call(client, "update_task", id=tid, remove_tags=["work"], due="", description="")
        assert "tags: #urgent" in text and "due:" not in text and "draft" not in text

    def test_status_done_spawns_the_next_occurrence(self, client, wiki_dir):
        # Due 3 days ago: the next week's date is still to come (a date
        # already past would be skipped, see tasks.md The next occurrence).
        due = (date.today() - timedelta(days=3)).isoformat()
        nxt = (date.today() + timedelta(days=4)).isoformat()
        tid = _task_id(call(client, "create_task", title="Backup", due=due, repeat="weekly")[0])
        text, err = call(client, "update_task", id=tid, status="done")
        assert not err and "status: done" in text
        assert f"Next occurrence:\n\nTask: Backup\nstatus: open · private · {FROM_ME} · due: {nxt}" in text
        text, _ = call(client, "update_task", id=tid, status="open")
        assert "status: open" in text
        assert call(client, "search_tasks")[0].count("Task: Backup") == 1

    def test_wont_do_and_skip(self, client, wiki_dir):
        a = _task_id(call(client, "create_task", title="Maybe")[0])
        assert "status: won't do" in call(client, "update_task", id=a, status="wont_do")[0]
        b = _task_id(call(client, "create_task", title="Gym", due="2026-10-10", repeat="daily")[0])
        text, _ = call(client, "update_task", id=b, status="skip")
        assert "status: won't do" in text and "Next occurrence" in text

    def test_a_closed_task_takes_no_other_closed_status(self, client, wiki_dir):
        """A tool error, not "Updated.", and the comment beside it isn't written."""
        tid = _task_id(call(client, "create_task", title="Maybe")[0])
        call(client, "update_task", id=tid, status="done")
        text, err = call(client, "update_task", id=tid, status="wont_do", comment="Not after all")
        assert err and "The task is already done: reopen it first" in text
        text, err = call(client, "update_task", id=tid, status="done")
        assert not err and "status: done" in text and "Not after all" not in text
        call(client, "update_task", id=tid, status="open")
        assert "status: won't do" in call(client, "update_task", id=tid, status="wont_do")[0]

    def test_ids_links_and_refs_name_the_task(self, client, wiki_dir):
        full = client.post("/api/tasks", json={"title": "By id"}, headers=HOST).get_json()["id"]
        for ref in (full, full[:8], f"[[task:{full[:8]}]]", f"http://localhost:5000/tasks?task={full}",
                    f"http://localhost:5000/deck?task={full}"):   # a link from before the rename
            text, err = call(client, "update_task", id=ref, description=ref)
            assert not err, ref

    def test_errors(self, client, wiki_dir):
        tid = _task_id(call(client, "create_task", title="T")[0])
        assert "No task with id" in call(client, "update_task", id="deadbeef", title="x")[0]
        assert "not a task id" in call(client, "update_task", id="hello", title="x")[0]
        text, err = call(client, "update_task", id=tid)
        assert err and "Nothing to change" in text
        assert "status must be" in call(client, "update_task", id=tid, status="finished")[0]
        assert call(client, "update_task", id=tid, title="")[1]

    def test_ambiguous_prefix(self, client, wiki_dir):
        import json
        tasks = [{"id": f"abcd{i}000-0000-0000-0000-000000000000", "title": f"T{i}"} for i in (1, 2)]
        (wiki_dir / layout.tasks_file()).write_text(json.dumps(tasks))
        text, err = call(client, "update_task", id="abcd", title="x")
        assert err and "Several tasks" in text
        assert not call(client, "update_task", id="abcd1", title="x")[1]


class TestTagTasks:
    """update_task with ids: tags on several tasks in one commit."""
    def _tasks(self, client):
        return {t["title"]: t for t in client.get("/api/tasks", headers=HOST).get_json()}

    def test_adds_and_removes_on_several_in_one_commit(self, client, git_wiki_dir):
        a = _task_id(call(client, "create_task", title="Nails", tags=["old", "Work"])[0])
        b = _task_id(call(client, "create_task", title="Glue")[0])
        c = _task_id(call(client, "create_task", title="Saw")[0])
        call(client, "update_task", id=c, status="done")          # completed tasks too
        before = len(self_log(git_wiki_dir, INBOX))
        text, err = call(client, "update_task", ids=[a, f"[[task:{b}]]", c],
                         add_tags=["#work", "diy"], remove_tags=["OLD"], summary="sort the shed")
        assert not err
        assert text.startswith("Tags changed on 3 of 3 tasks.\n\n")
        assert f"- Nails ({a}): #Work #diy" in text and f"- Glue ({b}): #work #diy" in text
        assert self._tasks(client)["Nails"]["tags"] == ["Work", "diy"]
        assert self._tasks(client)["Glue"]["tags"] == ["work", "diy"]
        done = client.get("/api/tasks/closed", headers=HOST).get_json()
        assert done[0]["tags"] == ["work", "diy"]
        log = self_log(git_wiki_dir, INBOX)
        assert len(log) == before + 1 and log[0] == "Tag tasks: sort the shed (MCP)"

    def test_says_which_had_it_already(self, client, wiki_dir):
        a = _task_id(call(client, "create_task", title="A", tags=["x"])[0])
        b = _task_id(call(client, "create_task", title="B")[0])
        text, _ = call(client, "update_task", ids=[a, b], add_tags="x")
        assert text.startswith("Tags changed on 1 of 2 tasks (the others had them so already).")

    def test_errors_change_nothing(self, client, wiki_dir):
        a = _task_id(call(client, "create_task", title="A")[0])
        text, err = call(client, "update_task", ids=[a, "deadbeef"], add_tags=["x"])
        assert err and "No task with id" in text
        assert self._tasks(client)["A"]["tags"] == []
        assert "Give add_tags, remove_tags or a position" in call(client, "update_task", ids=[a])[0]
        assert "ids must be" in call(client, "update_task", ids=[], add_tags=["x"])[0]
        assert "ids must be" in call(client, "update_task", ids=a, add_tags=["x"])[0]
        assert "add_tags must be" in call(client, "update_task", ids=[a], add_tags=[3])[0]
        assert "At most" in call(client, "update_task", ids=[a] * 201, add_tags=["x"])[0]

    def test_ids_take_only_tags(self, client, wiki_dir):
        a = _task_id(call(client, "create_task", title="A")[0])
        text, err = call(client, "update_task", id=a, ids=[a], add_tags=["x"])
        assert err and "Give id or ids, not both" in text
        text, err = call(client, "update_task", ids=[a], add_tags=["x"], status="done", due="today")
        assert err and "only add_tags, remove_tags and a position (position, after, before) work, not due, status" in text
        assert self._tasks(client)["A"]["tags"] == [] and not self._tasks(client)["A"]["due_date"]


class TestTaskPosition:
    """create_task's and update_task's position, after and before: a task's
    place in the manual order, as a drop in a list's view gives it (the
    moves of POST /api/tasks/reorder: placeTasks)."""

    def _order(self, client, list_=None):
        """The open tasks' titles in search_tasks' manual order."""
        text, err = call(client, "search_tasks", order="manual", **({"list": list_} if list_ else {}))
        assert not err, text
        return [e.removeprefix("Task: ") for e in entries(text.split(":\n\n", 1)[1])]

    def _tasks(self, client):
        return {t["title"]: t for t in client.get("/api/tasks", headers=HOST).get_json()}

    def _ranked(self, client, *titles):
        """Tasks in the Inbox, in this manual order (each made at the bottom)."""
        for title in titles:
            task(client, title=title, position="bottom")
        return {t: v["id"] for t, v in self._tasks(client).items()}

    def test_bottom_keeps_tasks_in_the_order_made(self, client, git_wiki_dir):
        """The assistant that made a list most important first: without a
        position each new task goes on top, newest first, so the list came
        out the wrong way round."""
        make_list(client, "plan", headers=HOST)
        before = len(self_log(git_wiki_dir))
        for title in ("First", "Second", "Third"):
            text, err = call(client, "create_task", title=title, list="plan", position="bottom")
            assert not err, text
        assert text.startswith("Created (today is ") and \
            "). In the manual order of plan it comes last, after “Second”.\n\nTask: Third" in text
        assert self._order(client, "plan") == ["First", "Second", "Third"]
        log = self_log(git_wiki_dir)
        assert len(log) == before + 3 and log[0] == "Create task (MCP)"   # one commit each, as without
        call(client, "create_task", title="Newest", list="plan")
        tasks = self._tasks(client)
        assert tasks["Newest"]["sort_order"] < tasks["First"]["sort_order"]   # placed on top, as made
        text, _ = call(client, "create_task", title="Zeroth", list="plan", position="top")
        assert "it comes first, before “Newest”." in text
        call(client, "create_task", title="After first", list="plan", after=tasks["First"]["id"][:8])
        call(client, "create_task", title="Before third", list="plan", before=f"[[task:{tasks['Third']['id'][:8]}]]")
        assert self._order(client, "plan") == ["Zeroth", "Newest", "First", "After first", "Second", "Before third", "Third"]

    def test_update_task_moves_one_as_a_drop_does(self, client, git_wiki_dir):
        ids = self._ranked(client, "A", "B", "C", "D")
        before = {t: v["sort_order"] for t, v in self._tasks(client).items()}
        text, err = call(client, "update_task", id=ids["D"][:8], after=ids["A"][:8], summary="D next")
        assert not err, text
        assert text.startswith("Moved. In the manual order of the Inbox it comes after “A” and before “B”.\n\nTask: D")
        assert self_log(git_wiki_dir, INBOX)[0] == "Reorder tasks: D next (MCP)"
        # The number between its two that the browser's move gives it; no other task written.
        after = {t: v["sort_order"] for t, v in self._tasks(client).items()}
        assert after["D"] == 0.5 and {t for t in after if after[t] != before[t]} == {"D"}
        assert self._order(client) == ["A", "D", "B", "C"]
        call(client, "update_task", id=ids["A"], position="bottom")
        assert self._order(client) == ["D", "B", "C", "A"]
        call(client, "update_task", id=ids["A"], before=ids["B"])
        assert self._order(client) == ["D", "A", "B", "C"]
        text, _ = call(client, "update_task", id=ids["C"], position="top")
        assert "it comes first, before “D”." in text
        assert self._order(client) == ["C", "D", "A", "B"]
        # With fields and a comment, in their commit.
        n = len(self_log(git_wiki_dir, INBOX))
        text, err = call(client, "update_task", id=ids["B"], title="Bee", after=ids["C"], comment="first things first")
        assert not err and text.startswith("Updated, comment added. In the manual order of the Inbox it comes after “C” and before “D”.")
        assert self_log(git_wiki_dir, INBOX)[0] == "Update task (MCP)" and len(self_log(git_wiki_dir, INBOX)) == n + 1
        assert self._order(client) == ["C", "Bee", "D", "A"]
        # Reopened by the same change, a task has its place again.
        call(client, "update_task", id=ids["A"], status="done")
        text, err = call(client, "update_task", id=ids["A"], status="open", position="top")
        assert not err and self._order(client)[0] == "A"

    def test_several_take_their_order(self, client, git_wiki_dir):
        """ids with a position: the tasks one after the other, as given, in
        one commit: a whole list ordered by one call."""
        titles = [f"Step {i}" for i in range(1, 7)]
        made = [_task_id(call(client, "create_task", title=t)[0]) for t in titles]
        before = len(self_log(git_wiki_dir, INBOX))
        text, err = call(client, "update_task", ids=made + [made[0]], position="top", summary="in order")
        assert not err, text
        assert text == "Moved 6 tasks in the manual order, now in this order:\n" + \
            "\n".join(f"- {t} ({i})" for t, i in zip(titles, made))
        assert self._order(client) == titles
        assert self_log(git_wiki_dir, INBOX)[0] == "Reorder tasks: in order (MCP)" and len(self_log(git_wiki_dir, INBOX)) == before + 1
        # After one: between it and the next, in the order given.
        call(client, "update_task", ids=[made[5], made[4]], after=made[0])
        assert self._order(client) == ["Step 1", "Step 6", "Step 5", "Step 2", "Step 3", "Step 4"]
        call(client, "update_task", ids=[made[1], made[2]], before=made[5])
        assert self._order(client) == ["Step 1", "Step 2", "Step 3", "Step 6", "Step 5", "Step 4"]
        # With tags: the move, then the tags, each in its commit.
        text, err = call(client, "update_task", ids=[made[3], made[4]], position="bottom", add_tags=["late"])
        assert not err and text.startswith("Moved 2 tasks in the manual order, now in this order:\n- Step 4")
        assert "\n\nTags changed on 2 of 2 tasks." in text
        assert self._order(client)[-2:] == ["Step 4", "Step 5"] and self._tasks(client)["Step 4"]["tags"] == ["late"]
        assert self_log(git_wiki_dir, INBOX)[:2] == ["Tag tasks (MCP)", "Reorder tasks (MCP)"]

    def test_my_tasks_own_order_stays_and_a_list_reads_back(self, client, wiki_dir):
        """A position is in the shared manual order, as a drop in a list's
        view; what the user ranked in My tasks stays as it is, and
        search_tasks with the list reads back the list's order."""
        ids = self._ranked(client, "A", "B", "C", "D")
        mine = lambda: [t for i in client.get("/api/tasks?with=order", headers=HOST).get_json()["order"] for t in ids if ids[t] == i]
        move = {"id": ids["C"], "after": None, "before": ids["A"]}
        assert client.post("/api/tasks/reorder", json={"mine": True, "moves": [move]}, headers=HOST).status_code == 204
        call(client, "update_task", id=ids["D"], position="top")
        assert mine() == ["C", "A", "B", "D"]
        assert self._order(client, "inbox") == ["D", "A", "B", "C"]
        assert self._order(client) == ["C", "A", "B", "D"]      # without a list: My tasks' own order

    def test_mine_puts_a_task_in_the_users_own_order(self, client, git_wiki_dir):
        """update_task's mine: the position is in My tasks' own order, the
        one the user ranks in the browser ("put this first for me"); no
        list's order moves, and no task is written."""
        ids = self._ranked(client, "A", "B", "C", "D")
        mine = lambda: [t for i in client.get("/api/tasks?with=order", headers=HOST).get_json()["order"] for t in ids if ids[t] == i]
        places = {t: v["sort_order"] for t, v in self._tasks(client).items()}
        text, err = call(client, "update_task", id=ids["D"][:8], position="top", mine=True, summary="D first")
        assert not err and text.startswith("Moved. In the user's own order of My tasks it comes first, before “A”.\n\nTask: D")
        assert mine() == ["D", "A", "B", "C"] and self._order(client) == ["D", "A", "B", "C"]
        assert self_log(git_wiki_dir, INBOX)[0] == "Reorder My tasks: D first (MCP)"
        text, err = call(client, "update_task", id=ids["A"], after=ids["C"], mine=True)
        assert not err and "it comes last, after “C”." in text and mine() == ["D", "B", "C", "A"]
        text, err = call(client, "update_task", id=ids["A"], before=ids["B"], mine=True)
        assert not err and "it comes after “D” and before “B”." in text and mine() == ["D", "A", "B", "C"]
        # Several, in the order given; with fields, the fields in their own commit.
        text, err = call(client, "update_task", ids=[ids["C"], ids["B"]], position="top", mine=True)
        assert not err and text == f"Moved 2 tasks in the user's own order of My tasks, now in this order:\n- C ({ids['C'][:8]})\n- B ({ids['B'][:8]})"
        assert mine() == ["C", "B", "D", "A"]
        text, err = call(client, "update_task", id=ids["A"], title="Ay", position="top", mine=True)
        assert not err and text.startswith("Updated. In the user's own order of My tasks it comes first, before “C”.")
        assert mine() == ["A", "C", "B", "D"]
        assert self_log(git_wiki_dir, INBOX)[:2] == ["Reorder My tasks (MCP)", "Update task (MCP)"]
        # The lists' order is as it was.
        assert {t: v["sort_order"] for t, v in self._tasks(client).items()} == {"Ay" if t == "A" else t: n for t, n in places.items()}
        assert self._order(client, "inbox") == ["Ay", "B", "C", "D"]
        # A task new to My tasks is on top there, for the assistant as in the browser.
        task(client, title="New", position="bottom")
        assert self._order(client) == ["New", "Ay", "C", "B", "D"]
        # Refused: mine without a position, and a task that is not in My tasks' order.
        done = task(client, title="Done")["id"]
        close(client, done, completed=True)
        n = len(self_log(git_wiki_dir, INBOX))
        for args, why in (({"id": ids["B"], "mine": True}, "mine goes with a position"),
                          ({"id": ids["B"], "title": "Bee", "mine": True}, "mine goes with a position"),
                          ({"ids": [ids["B"]], "add_tags": ["x"], "mine": True}, "mine goes with a position"),
                          ({"id": ids["B"], "after": ids["B"], "mine": True}, "can't be put after or before itself"),
                          ({"id": done, "position": "top", "mine": True}, "Only an open task that is in My tasks")):
            text, err = call(client, "update_task", **args)
            assert err and why in text, (args, text)
        assert len(self_log(git_wiki_dir, INBOX)) == n and mine() == ["A", "C", "B", "D"]

    def test_what_is_refused_changes_nothing(self, client, git_wiki_dir):
        ids = self._ranked(client, "A", "B")
        loose = task(client, title="Loose")["id"]
        done = task(client, title="Done")["id"]
        close(client, done, completed=True)
        state = lambda: ({t: v["sort_order"] for t, v in self._tasks(client).items()}, len(self_log(git_wiki_dir, INBOX)))
        before = state()
        for args, says in (
            ({"id": ids["A"], "after": ids["B"], "before": ids["B"]}, "Give one of position, after and before, not after and before"),
            ({"id": ids["A"], "position": "middle"}, "position must be top or bottom"),
            ({"id": ids["A"], "after": "deadbeef"}, 'No task with id "deadbeef"'),
            ({"id": ids["A"], "after": done}, "“Done” is closed: only open tasks have a position"),
            ({"id": ids["A"], "after": ids["A"]}, "A task can't be put after or before itself"),
            ({"id": done, "position": "top"}, "Only an open task has a position in the manual order"),
            ({"id": done, "title": "Done!", "position": "top"}, "Only an open task has a position in the manual order"),
            ({"ids": [ids["A"], done], "position": "top", "add_tags": ["x"]}, "“Done” is closed"),
            ({"ids": [ids["A"], ids["B"]], "after": ids["B"], "add_tags": ["x"]}, "A task can't be put after or before itself"),
        ):
            text, err = call(client, "create_task" if "title" in args and "id" not in args else "update_task", **args)
            assert err and says in text, (args, text)
            assert state() == before, args
        assert self._tasks(client)["A"]["tags"] == [] and "New" not in self._tasks(client)


class TestCommentAndDeleteTask:
    """update_task's comment, and that no status deletes."""
    def test_comment(self, client, git_wiki_dir):
        tid = _task_id(call(client, "create_task", title="Call Bob")[0])
        text, err = call(client, "update_task", id=tid, comment="left a voicemail", summary="bob")
        assert not err and text.startswith("Comment added.")
        assert re.search(rf"Comments:\n- \d{{4}}-\d{{2}}-\d{{2}} \d{{2}}:\d{{2}} \({ME}\): left a voicemail", text)
        assert self_log(git_wiki_dir, INBOX)[0] == "Comment on task: bob (MCP)"
        assert call(client, "update_task", id=tid, comment=" ")[1]

    def test_comment_with_changes(self, client, git_wiki_dir):
        tid = _task_id(call(client, "create_task", title="Call Bob")[0])
        text, err = call(client, "update_task", id=tid, status="done", comment="reached him")
        assert not err and text.startswith("Updated, comment added.")
        assert "status: done" in text and "reached him" in text
        log = self_log(git_wiki_dir, INBOX)
        assert log[0] == "Complete task (MCP)" and "Comment on task (MCP)" not in log

    def test_bad_comment_changes_nothing(self, client, wiki_dir):
        tid = _task_id(call(client, "create_task", title="Call Bob")[0])
        text, err = call(client, "update_task", id=tid, status="done", comment=" ")
        assert err and "comment must be" in text
        assert call(client, "search_tasks", status="open")[0].count("Call Bob") == 1

    def test_a_task_cant_be_deleted(self, client, wiki_dir):
        """No status deletes: a task made by mistake is closed with wont_do."""
        tid = _task_id(call(client, "create_task", title="Oops")[0])
        text, err = call(client, "update_task", id=tid, status="deleted")
        assert err and "can't be deleted" in text and "wont_do" in text
        assert "Oops" in call(client, "search_tasks")[0]
        tool = next(t for t in rpc(client, "tools/list").get_json()["result"]["tools"] if t["name"] == "update_task")
        assert "deleted" not in tool["inputSchema"]["properties"]["status"]["enum"]
        assert not call(client, "update_task", id=tid, status="wont_do")[1]
        assert "Oops" in call(client, "search_tasks", status="closed")[0]

    def test_old_tools_are_gone(self, client, wiki_dir):
        for name in ("tag_tasks", "comment_task", "delete_task"):
            r = rpc(client, "tools/call", {"name": name, "arguments": {}}).get_json()
            assert "Unknown tool" in json.dumps(r)


# ── Zonewiki's documentation ─────────────────────────────────────────────────────

class TestZoneHelp:
    @pytest.fixture
    def docs(self, tmp_path, monkeypatch):
        """A docs root like the checkout's: README.md and docs/spec/."""
        spec = tmp_path / "docs" / "spec"
        spec.mkdir(parents=True)
        (tmp_path / "README.md").write_text("# Zonewiki\n\nA wiki.\n\n## Quick start\n\nRun ./run.sh.\n")
        (spec / "tasks.md").write_text(
            "# Tasks\n\n## Views\n\nOpen, Plan and Focus.\n\n### Labels\n\n"
            "`labels=Catalogue,Plan,Shopping` gives the tabs other names.\n\n"
            "```\n# not a heading\n```\n\n## Dates\n\nDue and start dates.\n")
        (spec / "testing.md").write_text("# Testing\n\nFixtures and labels.\n")
        monkeypatch.setattr(settings, "DOCS", tmp_path)
        return tmp_path

    def test_instructions_point_to_it(self, client):
        res = rpc(client, "initialize", {"protocolVersion": "2025-06-18"}).get_json()["result"]
        assert "zone_help" in res["instructions"]

    def test_query_finds_passages(self, client, docs):
        text, err = call(client, "zone_help", query="tab labels")
        assert not err
        assert text.startswith("[1] Tasks › Labels\ntopic: tasks\nheading: Labels\n\n`labels=Catalogue")
        assert "Testing" not in text  # how Zonewiki is tested is left out
        assert "zone_help with its topic and heading" in text

    def test_query_limit(self, client, docs):
        text, _ = call(client, "zone_help", query="dates views labels wiki", limit=1)
        assert "[1]" in text and "[2]" not in text

    def test_nothing_matches(self, client, docs):
        text, err = call(client, "zone_help", query="xylophone")
        assert not err and text.startswith("Nothing in Zonewiki's documentation matches")

    def test_topic_and_section(self, client, docs):
        text, err = call(client, "zone_help", topic="tasks")
        assert not err and text.startswith("topic: tasks\n\n# Tasks\n") and "## Dates" in text
        text, err = call(client, "zone_help", topic="Tasks.md", heading="views")
        assert not err
        assert text == ("topic: tasks\n\n## Views\n\nOpen, Plan and Focus.\n\n### Labels\n\n"
                        "`labels=Catalogue,Plan,Shopping` gives the tabs other names.\n\n"
                        "```\n# not a heading\n```\n")

    def test_bad_topic_or_heading(self, client, docs):
        text, err = call(client, "zone_help", topic="testing")
        assert err and text == 'No topic "testing". Topics: readme, tasks.'
        text, err = call(client, "zone_help", topic="tasks", heading="Nope")
        assert err and '"Views", "Labels", "Dates"' in text and "not a heading" not in text
        text, err = call(client, "zone_help", heading="Views")
        assert err and text == "heading needs a topic."

    def test_list_of_topics(self, client, docs):
        text, err = call(client, "zone_help")
        assert not err
        assert "\nreadme: Zonewiki\n  Quick start\n" in text
        assert "\ntasks: Tasks\n  Views\n    Labels\n  Dates" in text

    def test_without_docs(self, client, monkeypatch):
        monkeypatch.setattr(settings, "DOCS", None)
        text, err = call(client, "zone_help", query="tasks")
        assert err and "isn't installed" in text

    def test_the_real_docs(self, client):
        """The checkout's manual (in the order of its contents), README and
        spec, every spec file but testing.md."""
        spec = settings.REPO / "docs" / "spec"
        contents = (settings.REPO / "docs" / "manual" / "README.md").read_text()
        manual = list(dict.fromkeys(re.findall(r"\]\(([a-z-]+)\.md\)", contents)))
        topics = re.findall(r"^(\w[\w/-]*): ", call(client, "zone_help")[0], re.M)
        assert topics == (["manual"] + ["manual/" + m for m in manual] + ["readme"]
                          + sorted(p.stem for p in spec.glob("*.md") if p.stem != "testing"))
        text, err = call(client, "zone_help", query="tasks tab names catalogue shopping")
        assert not err and "topic: manual/tasks" in text

