"""Task references: [[task:<id>]] in a page renders the task as a live
chip, and search, Linked tasks and MCP know them.
"""

import json
import re
from datetime import date, timedelta

from tests import said as say
from tests import settings
from tests.conftest import bare, HOST, own_tasks_file, make_list, write_page


def task(client, **fields):
    resp = client.post("/api/tasks", json=fields, headers=HOST)
    assert resp.status_code == 201, resp.get_json()
    return resp.get_json()


def put(client, task_id, **fields):
    resp = client.put(f"/api/tasks/{task_id}", json=fields, headers=HOST)
    assert resp.status_code == 200, resp.get_json()
    return resp.get_json()


def view(client, slug="main/notes"):
    resp = client.get(f"/page/{slug}", headers=HOST)
    assert resp.status_code == 200
    return resp.data.decode()


def day(offset: int) -> str:
    return (date.today() + timedelta(days=offset)).isoformat()


class TestRendering:
    def test_short_id_renders_a_chip_linking_to_the_task(self, client, wiki_dir):
        t = task(client, title="Call the plumber")
        write_page(wiki_dir, "main/notes", f"# Notes\n\nRemember [[task:{t['id'][:8]}]] today.\n")
        body = view(client)
        assert f'<span class="task-ref" data-task-id="{bare(t["id"])}">' in body
        assert f'href="/tasks?task={bare(t["id"])}&amp;view=open"' in body
        assert ">Call the plumber</a>" in body
        assert 'aria-label="Done: Call the plumber">' in body   # not checked
        assert "[[task:" not in body

    def test_full_id_and_uppercase_work(self, client, wiki_dir):
        t = task(client, title="Full")
        write_page(wiki_dir, "main/notes", f"# N\n\n[[task:{bare(t['id'])}]] and [[task:{t['id'][:8].upper()}]]\n")
        assert view(client).count(f'data-task-id="{bare(t["id"])}"') == 2

    def test_unknown_id_is_marked_missing(self, client, wiki_dir):
        write_page(wiki_dir, "main/notes", "# N\n\nGone: [[task:abcd1234]]\n")
        body = view(client)
        assert 'class="task-ref task-ref-missing"' in body and "task abcd1234?" in body

    def test_done_and_wont_do(self, client, wiki_dir):
        a, b = task(client, title="Finished"), task(client, title="Dropped")
        put(client, a["id"], completed=True)
        put(client, b["id"], wont_do=True)
        write_page(wiki_dir, "main/notes", f"# N\n\n[[task:{a['id'][:8]}]] [[task:{b['id'][:8]}]]\n")
        body = view(client)
        assert f'<span class="task-ref task-ref-done" data-task-id="{bare(a["id"])}">' in body
        assert 'aria-label="Done: Finished" checked>' in body
        assert f'href="/tasks?task={bare(a["id"])}&amp;view=closed"' in body
        assert f'<span class="task-ref task-ref-wontdo" data-task-id="{bare(b["id"])}">' in body
        assert 'aria-label="Done: Dropped" disabled>' in body
        assert "won&#x27;t do" in body or "won't do" in body

    def test_completed_recurring_task_shows_the_current_occurrence(self, client, wiki_dir):
        t = task(client, title="Water plants", due_date=day(0), rec_type="weekly", rec_interval=1)
        put(client, t["id"], completed=True)
        write_page(wiki_dir, "main/notes", f"# N\n\n- [[task:{t['id'][:8]}]]\n")
        body = view(client)
        m = re.search(r'class="task-ref" data-task-id="([^"]+)"', body)
        assert m and m.group(1) != t["id"], "should be the spawned next occurrence, open"
        assert f'[due Due] <time class="local-date" datetime="{day(7)}">' in say.signs(body)

    def test_dates_from_the_file_are_escaped(self, client, wiki_dir):
        # tasks.json is read leniently: a hand edit or a pull can put
        # anything in a date, which the chip's title must not turn into markup.
        t = task(client, title="Hand edited", due_date=day(1), start_date=day(2))
        path = own_tasks_file(wiki_dir)
        bad = '"><form action="/delete/main/index"><button>x'
        data = json.loads(path.read_text(encoding="utf-8"))
        items = data if isinstance(data, list) else data["tasks"]
        for item in items:
            if item["id"] == bare(t["id"]):
                item["due_date"] = day(1) + bad
                item["start_date"] = day(2) + bad
        path.write_text(json.dumps(data), encoding="utf-8")
        write_page(wiki_dir, "main/notes", f"# N\n\n[[task:{t['id'][:8]}]]\n")
        body = view(client)
        assert "Hand edited" in body
        assert '<form action="/delete/main/index">' not in body and "<button>x" not in body
        assert 'title="Due ' + day(1) + '&#34;&gt;&lt;form' in body

    def test_badges(self, client, wiki_dir):
        late = task(client, title="Late", due_date=day(-2))
        soon = task(client, title="Soon", start_date=day(3), due_date=day(0))
        now = task(client, title="Now", start_date=day(0))
        keep = task(client, title="Milk", keep=True, tags=["shop"])
        put(client, keep["id"], completed=True)          # keep: stays open, ✓ today
        make_list(client, "groceries", headers=HOST)
        listed = task(client, title="Eggs", list="groceries")
        write_page(wiki_dir, "main/notes", "# N\n\n" + " ".join(
            f"[[task:{t['id'][:8]}]]" for t in (late, soon, now, keep, listed)) + "\n")
        body = view(client)
        signed = say.signs(body)
        assert 'class="task-ref-badge task-ref-due overdue"' in body
        assert 'class="task-ref-badge task-ref-due due-today"' in body
        assert 'class="task-ref-badge task-ref-start"' in body   # no state: only a due date has a colour
        assert f'[keep Comes back when ticked off] [done Last done] <time class="local-date" datetime="{day(0)}">' in signed
        assert f'[overdue Overdue] <time class="local-date" datetime="{day(-2)}">' in signed
        assert "[due Due] Today</span>" in signed and "[start Start] Today</span>" in signed   # as a row says it
        assert f'[start Start] <time class="local-date" datetime="{day(3)}">' in signed
        assert f'href="/tasks?task={bare(listed["id"])}&amp;view=open&amp;list=groceries"' in body
        assert '<span class="task-ref-badge task-ref-list">groceries</span>' in body

    def test_alone_in_a_list_item_is_a_row(self, client, wiki_dir):
        t = task(client, title="Row")
        ref = f"[[task:{t['id'][:8]}]]"
        write_page(wiki_dir, "main/notes", f"# N\n\n- {ref}\n- text and {ref}\n")
        body = view(client)
        assert body.count('<li class="task-ref-item">') == 1
        assert "<li>text and <span" in body

    def test_title_is_plain_and_escaped(self, client, wiki_dir):
        t = task(client, title="Read [[Design Doc]] <b>now</b>")
        write_page(wiki_dir, "main/notes", f"# N\n\n[[task:{t['id'][:8]}]]\n")
        body = view(client)
        assert ">Read Design Doc &lt;b&gt;now&lt;/b&gt;</a>" in body

    def test_code_stays_literal(self, client, wiki_dir):
        t = task(client, title="Coded")
        ref = f"[[task:{t['id'][:8]}]]"
        write_page(wiki_dir, "main/notes", f"# N\n\n`{ref}`\n\n```\n{ref}\n```\n")
        body = view(client)
        assert "task-ref" not in body.split('<article', 1)[1].split('</article>')[0]
        assert body.count(ref) == 2

    def test_preview_renders_chips(self, client, wiki_dir):
        t = task(client, title="Previewed")
        resp = client.post("/api/preview", data=f"[[task:{bare(t['id'])}]]", headers=HOST)
        assert f'data-task-id="{bare(t["id"])}"' in resp.data.decode()


class TestLinkedTasks:
    def test_inline_task_is_not_repeated_under_linked_tasks(self, client, wiki_dir):
        shown = task(client, title="Shown inline", description="see [[/main/notes]]")
        other = task(client, title="Only linked", description="see [[/main/notes]]")
        write_page(wiki_dir, "main/notes", f"# Notes\n\n[[task:{shown['id'][:8]}]]\n")
        linked = view(client).split('id="task-backlinks"', 1)[1]
        assert "Only linked" in linked and "Shown inline" not in linked
        assert other["id"] in linked


class TestItsList:
    """A task is in one list: a link to it opens it there, whatever lists
    the linking page shows and whatever its tags are called."""

    def _setup(self, client, wiki_dir):
        for name in ("presentideas", "task"):
            make_list(client, name, headers=HOST)
        t = task(client, title="Lego for Sam", list="presentideas", tags=["task"], description="see [[todo]]")
        write_page(wiki_dir, "main/todo", f"# Todo\n\n[[tasks: list=task]]\n\n[[task:{t['id'][:8]}]]\n")
        return t

    def test_chip_links_to_the_tasks_list(self, client, wiki_dir):
        t = self._setup(client, wiki_dir)
        body = view(client, "main/todo")     # a page that shows another list, of the name of its tag
        assert f'href="/tasks?task={bare(t["id"])}&amp;view=open&amp;list=presentideas"' in body
        assert '<span class="task-ref-badge task-ref-list">presentideas</span>' in body

    def test_linked_tasks_link_to_the_tasks_list(self, client, wiki_dir):
        t = self._setup(client, wiki_dir)
        write_page(wiki_dir, "main/todo", "# Todo\n\n[[tasks: list=task]]\n")   # no chip: Linked tasks
        linked = view(client, "main/todo").split('id="task-backlinks"', 1)[1]
        assert f'href="/tasks?task={bare(t["id"])}&amp;view=open&amp;list=presentideas"' in linked

    def test_a_task_in_no_list_links_to_all_tasks(self, client, wiki_dir):
        t = task(client, title="Loose", tags=["task"])
        write_page(wiki_dir, "main/notes", f"# N\n\n[[task:{t['id'][:8]}]]\n")
        body = view(client)
        assert f'href="/tasks?task={bare(t["id"])}&amp;view=open"' in body and "task-ref-list" not in body

    def test_the_preview_of_a_chip_alone_links_alike(self, client, wiki_dir):
        t = self._setup(client, wiki_dir)
        chip = client.post("/api/preview?lists=Task", data=f"[[task:{bare(t['id'])}]]", headers=HOST).data.decode()
        assert "list=presentideas" in chip      # ?lists= (an older page's script) counts for nothing


class TestSearch:
    def test_page_is_found_by_the_task_title_and_follows_renames(self, client, wiki_dir):
        make_list(client, "papers", headers=HOST)     # a shared task: the page's readers see it
        t = task(client, title="Renew passport", list="papers")
        write_page(wiki_dir, "main/notes", f"# Notes\n\nTodo: [[task:{t['id'][:8]}]]\n")

        def found(q):
            res = client.get(f"/api/search?q={q}", headers=HOST).get_json()
            return [r["slug"] for r in res if r.get("type") != "task"]
        assert "main/notes" in found("passport")
        put(client, t["id"], title="Renew driving licence")
        assert "main/notes" in found("licence")
        assert "main/notes" not in found("passport")

    def test_the_pages_section_follows_the_rename_too(self, client, wiki_dir, monkeypatch):
        """A result opens the section that matched, and search_wiki gives
        sections: both read the page's sections, which say the task's title
        as the page does, the one it has now."""
        monkeypatch.setattr(settings, "MCP_TOKEN", "t")
        make_list(client, "papers", headers=HOST)     # a shared task: the page's readers see it
        t = task(client, title="Renew passport", list="papers")
        write_page(wiki_dir, "main/notes", f"# Notes\n\nIntro.\n\n## Papers\n\nTodo: [[task:{t['id'][:8]}]]\n\n## Other\n\nNothing.\n")

        def href(q):
            res = client.get(f"/api/search?q={q}", headers=HOST).get_json()
            return next((r["href"] for r in res if r.get("slug") == "main/notes"), None)

        def sections(q):
            resp = client.post("/mcp", headers={**HOST, "Authorization": "Bearer t"}, json={
                "jsonrpc": "2.0", "id": 1, "method": "tools/call",
                "params": {"name": "search_wiki", "arguments": {"query": q}}})
            return resp.get_json()["result"]["content"][0]["text"]
        assert href("passport").endswith("#papers") and "/page/main/notes#papers" in sections("passport")
        put(client, t["id"], title="Renew driving licence")
        assert href("licence").endswith("#papers") and "/page/main/notes#papers" in sections("licence")
        assert href("passport") is None and "/page/main/notes" not in sections("passport")


class TestMcp:
    def test_read_page_lists_the_referenced_tasks(self, client, wiki_dir, monkeypatch):
        monkeypatch.setattr(settings, "MCP_TOKEN", "t")
        t = task(client, title="Book flights", due_date="2030-01-02")
        write_page(wiki_dir, "main/notes", f"# N\n\n[[task:{t['id'][:8]}]] and [[task:deadbeef]]\n")
        resp = client.post("/mcp", headers={**HOST, "Authorization": "Bearer t"}, json={
            "jsonrpc": "2.0", "id": 1, "method": "tools/call",
            "params": {"name": "read_page", "arguments": {"slug": "main/notes"}}})
        text = resp.get_json()["result"]["content"][0]["text"]
        assert f"[[task:{t['id'][:8]}]] and [[task:deadbeef]]" in text      # raw page kept
        assert f"- [[task:{t['id'][:8]}]]: Book flights (open, due 2030-01-02) " in text
        assert f"/tasks?task={bare(t['id'])}&view=open" in text
        assert "- [[task:deadbeef]]: no such task (deleted)" in text


class TestMakeTask:
    def test_editor_has_the_button_and_the_quick_add_parser(self, client, wiki_dir):
        write_page(wiki_dir, "main/notes", "# N\n")
        body = client.get("/edit/main/notes", headers=HOST).data.decode()
        assert 'data-fmt="maketask"' in body and 'data-fmt="taskref"' in body
        # A hidden task app: its edit modal for one item, and tasks-core.js
        # (imported by the editor) parses `tomorrow #work due:fri` for
        # several lines.
        assert 'data-headless="1" style="display:none"' in body
        assert 'id="task-edit-modal"' in body
