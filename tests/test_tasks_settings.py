"""The task app's settings dialog (docs/spec/tasks.md, Settings): where a
task app has its settings, and POST /api/tasks/settings, which rewrites a
page's [[tasks: …]], a list's own settings or those of All tasks."""

import json
import re

from tests import layout, settings
from tests.goserver import LiveServer
from tests.conftest import HOST, own_tasks_file, list_page, make_list, preview, rendered, tabs_of_labels, write_page


def save(client, **body):
    return client.post("/api/tasks/settings", json=body, headers=HOST)


class TestListSettings:
    def test_a_page_view_has_the_settings_and_names_where_its_params_are(self, client, wiki_dir):
        make_list(client, "shop", headers=HOST)
        html = rendered(client, wiki_dir, "[[tasks: tag=a]]\n\n[[tasks: list=shop  view=open]]\n", slug="main/lists")
        assert 'data-settings-page="main/lists" data-settings-index="0" data-settings-raw="tag=a" data-settings-embed="1">' in html
        # An embed of a list: the page's own params, and the list whose settings are its own.
        assert ('data-settings-page="main/lists" data-settings-index="1" data-settings-raw="list=shop  view=open" '
                'data-settings-embed="1" data-settings-list="shop" data-settings-list-set="{}">') in html   # no home: a shared list is in My tasks by assignee
        assert 'id="task-settings-modal"' in html and 'id="task-settings-modal-1"' in html
        # The list's ⋯ menu opens it (List settings…, then Export, Import…); the toolbar has no gear.
        assert 'id="task-more-btn"' in html and 'id="task-more-btn-1"' in html and 'id="task-import-modal-1"' in html
        assert "task-settings-btn" not in html

    def test_a_preview_has_none(self, client, wiki_dir):
        html = preview(client, "[[tasks: tag=a]]\n")
        assert 'id="task-settings-modal"' not in html and "data-settings" not in html
        assert "task-more-btn" not in html and "task-import" not in html

    def test_tasks_page_all_and_a_list(self, client, wiki_dir):
        list_page(client, wiki_dir, "main/shopping", "# Shopping\n\ntext\n\n[[tasks: tag=x]]\n\n[[tasks: list=shop keep=1 pin=1]]\n")
        html = client.get("/tasks?list=shop", headers=HOST).get_data(as_text=True)
        # A list: its own settings (no page's), and how the user pinned it.
        assert ('data-settings-page="" data-settings-index="-1" data-settings-raw="" data-settings-list="shop" '
                'data-settings-list-set="{&#34;keep&#34;:&#34;1&#34;}">') in html     # shared: no home
        # One's own list: its tasks can be left out of My tasks (home).
        assert make_list(client, "todo", private=True, headers=HOST).status_code == 302
        html = client.get("/tasks?list=private/todo", headers=HOST).get_data(as_text=True)
        assert ('data-settings-page="" data-settings-index="-1" data-settings-raw="" data-settings-list="private/todo" '
                'data-settings-list-set="{}" data-settings-home="1">') in html
        html = client.get("/tasks", headers=HOST).get_data(as_text=True)
        # All tasks: its own marker, where it saves (the main space's owner).
        assert 'data-settings-page="" data-settings-index="-1" data-settings-raw="" data-settings-all="1">' in html
        # A name no list has: nothing to set.
        html = client.get("/tasks?list=other", headers=HOST).get_data(as_text=True)
        assert "task-settings" not in html

    def test_the_headless_app_has_none(self, client, wiki_dir):
        assert "task-settings" not in client.get("/api/tasks/headless", headers=HOST).get_data(as_text=True)


class TestViewAndGroup:
    def test_view_says_the_tab_and_group_what_the_open_tab_shows(self, client, wiki_dir):
        """view= (open, closed, a tab's name) says which tasks, group= (none, day,
        person, list) how the Open tab shows them; each reaches the app as
        written, and neither says anything of the other."""
        assert 'data-init-view="" data-init-group="person"' in preview(client, "[[tasks: group=person]]\n")
        assert 'data-init-view="" data-init-group=""' in preview(client, "[[tasks: group=week]]\n")
        assert 'data-init-view="open" data-init-group=""' in preview(client, "[[tasks: view=open]]\n")
        assert 'data-init-view="open" data-init-group="list"' in preview(client, "[[tasks: view=open group=list]]\n")
        assert 'data-init-view="open" data-init-group="none"' in preview(client, "[[tasks: view=Open group=NONE]]\n")
        assert 'data-init-view="closed" data-init-group="day"' in preview(client, "[[tasks: view=closed group=day]]\n")

    def test_the_names_of_before_are_unknown(self, client, wiki_dir):
        """view=focus, view=plan and plan=on|off said this until 2026-11:
        they are names no view has."""
        for old in ("view=focus", "view=plan", "plan=off", "plan=on", "view=plan plan=off"):
            assert 'data-init-view="" data-init-group=""' in preview(client, f"[[tasks: {old}]]\n"), old


class TestSave:
    def test_rewrites_the_embed_and_nothing_else(self, client, wiki_dir):
        text = "# Lists\n\n```\n[[tasks: tag=code]]\n```\n\n[[tasks: tag=a]]\n\nBetween.\n\n[[tasks: tag=shop keep=1]]\n"
        path = write_page(wiki_dir, "main/lists", text)
        resp = save(client, page="main/lists", index=1, was="tag=shop keep=1",
                    set={"view": "open", "group": "none", "assignee": "me"})
        assert resp.status_code == 200 and resp.get_json() == {"ok": True}
        assert path.read_text() == text.replace(
            "[[tasks: tag=shop keep=1]]", "[[tasks: tag=shop keep=1 assignee=me view=open group=none]]")
        # What the tasks shown are isn't the page's to say: a new task's tags
        # are All tasks' here, its tabs' names and WIP limits All tasks' tabs'.
        for own in ({"limit": "5"}, {"labels": "To_buy,Cart"}, {"new": "weekly"}):
            assert save(client, page="main/lists", index=1, was="tag=shop keep=1 assignee=me view=open group=none", set=own).status_code == 400
        registry = wiki_dir / layout.lists_file()
        old = json.loads(registry.read_text()) if registry.exists() else {"lists": []}
        registry.write_text(json.dumps({**old, "all_tabs": tabs_of_labels("To_buy,Cart", "5")}))
        html = client.get("/page/main/lists", headers=HOST).get_data(as_text=True)
        assert ">To buy</button>" in html and ">Cart</button>" in html and 'data-tab-limit="5"' in html

    def test_an_empty_value_takes_the_param_out(self, client, wiki_dir):
        path = write_page(wiki_dir, "main/lists", "[[tasks: tag=a view=open group=day]]\n")
        assert save(client, page="main/lists", index=0, was="tag=a view=open group=day", set={"view": "", "group": ""}).status_code == 200
        assert path.read_text() == "[[tasks: tag=a]]\n"

    def test_a_changed_page_is_refused(self, client, wiki_dir):
        path = write_page(wiki_dir, "main/lists", "[[tasks: tag=a]]\n")
        resp = save(client, page="main/lists", index=0, was="tag=b", set={"view": "open"})
        assert resp.status_code == 409 and "Reload" in resp.get_json()["error"]
        assert save(client, page="main/lists", index=3, was="", set={"view": "open"}).status_code == 409
        assert path.read_text() == "[[tasks: tag=a]]\n"

    def test_bad_values_and_pages(self, client, wiki_dir):
        path = write_page(wiki_dir, "main/lists", "[[tasks:]]\n")
        # (pin is no param: a pin is the user's, of a list.)
        for bad in ({"limit": "5"}, {"tag": "a]] x"}, {"keep": "1"}, {"list": "other"}, {"plan": "off"}, {"view": "focus"}, {"group": "week"}, {"pin": "1"}):
            resp = save(client, page="main/lists", index=0, was="", set=bad)
            assert resp.status_code == 400 and resp.get_json()["error"], bad
        assert save(client, page="main/nope", index=0, was="", set={"view": "open"}).status_code == 404
        assert save(client, page="main/../x", index=0, was="", set={"view": "open"}).status_code == 404
        assert path.read_text() == "[[tasks:]]\n"

    def test_a_list_keeps_its_settings_in_the_registry(self, client, wiki_dir):
        make_list(client, "shop", headers=HOST)
        text = "# Lists\n\n[[tasks: list=shop view=open]]\n"
        path = write_page(wiki_dir, "main/lists", text)
        resp = save(client, list="Shop", set={"keep": "yes", "new": "#weekly", "group": "none"})
        assert resp.status_code == 200 and resp.get_json() == {"ok": True}
        # Its tabs' names and limits are its tabs', saved as a set.
        for own in ({"limit": "5"}, {"labels": "To_buy,Cart"}):
            assert save(client, list="shop", set=own).status_code == 400
        assert save(client, list="shop", was_tabs=[{"name": "Open", "open": "1"}], tabs=tabs_of_labels("To_buy,Cart", "5")).status_code == 200
        registry = wiki_dir / layout.lists_file()
        assert ('    {"name": "shop", "group": "none", "keep": "1", "new": "weekly", '
                f'"owners": ["{settings.TEST_USER}"], "tabs": [\n') in registry.read_text()
        assert path.read_text() == text             # no page is written
        # Wherever the list shows: its page, with the page's own tab, and /tasks?list=.
        for url in ("/page/main/lists", "/tasks?list=shop"):
            html = client.get(url, headers=HOST).get_data(as_text=True)
            assert ">To buy</button>" in html and ">Cart</button>" in html, url
            assert 'data-tab-limit="5"' in html and 'data-init-keep="1"' in html and 'data-new-tags="weekly"' in html, url
        html = client.get("/page/main/lists", headers=HOST).get_data(as_text=True)
        assert 'data-init-view="open" data-init-group="none"' in html
        # "" takes a setting out; hiding in sharing mode is one too.
        assert save(client, list="shop", set={"new": "", "noshare": "1"}).status_code == 200
        assert ('{"name": "shop", "group": "none", "keep": "1", "noshare": "1", '
                f'"owners": ["{settings.TEST_USER}"], "tabs": [') in registry.read_text()
        # What is no setting of a list, and a list that isn't there.
        before = registry.read_text()
        for bad in ({"tag": "x"}, {"assignee": "me"}, {"pin": "1"}, {"limit": "5"}, {"list": "other"}, {"keep": "maybe"}):
            resp = save(client, list="shop", set=bad)
            assert resp.status_code == 400 and resp.get_json()["error"], bad
        assert save(client, list="nosuch", set={"keep": "1"}).status_code == 404
        assert registry.read_text() == before

    def test_all_tasks_keeps_its_settings_in_the_registry(self, client, wiki_dir):
        # The tabs' names and limits are the tabs' (all_tabs); a labels or
        # limit of before format 3 is a key read by nothing, which a save
        # of the others leaves as it is.
        assert save(client, all=True, was="", set={"limit": "4"}).status_code == 400
        assert save(client, all=True, was="", set={"labels": "Backlog,Now"}).status_code == 400
        registry = wiki_dir / layout.lists_file()
        old = json.loads(registry.read_text()) if registry.exists() else {"lists": []}
        registry.write_text(json.dumps({**old, "all": {"limit": "4", "labels": "Backlog,Now"}}))
        resp = save(client, all=True, was="", set={"view": "open"})
        assert resp.status_code == 200
        assert '  "all": {"view": "open", "labels": "Backlog,Now", "limit": "4"}\n' in registry.read_text()
        html = client.get("/tasks", headers=HOST).get_data(as_text=True)
        assert 'data-settings-raw="view=open"' in html
        # All tasks' Opens on is its source's, apart from an embed's own view=.
        assert 'data-init-view="" data-source-view="open" data-init-group="" data-init-limit=""' in html and ">Backlog</button>" not in html
        # Saved from what it was; a filter isn't All tasks'.
        assert save(client, all=True, was="", set={"view": "today"}).status_code == 409
        assert save(client, all=True, was="view=open", set={"tag": "a"}).status_code == 400
        assert save(client, all=True, was="view=open", set={"view": ""}).status_code == 200
        assert '  "all": {"labels": "Backlog,Now", "limit": "4"}\n' in registry.read_text()
        # The tasks are as they were.
        assert client.get("/api/tasks", headers=HOST).get_json() == []

    def test_a_wrong_value_leaves_the_others(self, client, wiki_dir):
        # A registry's settings of My tasks or All tasks with a value that
        # is none (a name from before, written by hand): that one is left
        # out, not every setting beside it.
        make_list(client, "shop", headers=HOST)
        registry = wiki_dir / layout.lists_file()
        data = json.loads(registry.read_text())
        data["all"] = {"group": "week", "view": "open"}
        registry.write_text(json.dumps(data))
        registry = own_tasks_file(wiki_dir, "lists.json")      # My tasks' are the user's own
        data = json.loads(registry.read_text()) if registry.exists() else {}
        data["mine"] = {"view": "focus", "group": "day"}
        registry.write_text(json.dumps(data))
        html = client.get("/tasks?list=mine", headers=HOST).get_data(as_text=True)
        assert 'data-settings-raw="group=day"' in html
        html = client.get("/tasks", headers=HOST).get_data(as_text=True)
        assert 'data-settings-raw="view=open"' in html
        # Saved from what the dialog saw, the wrong one goes from the file.
        assert save(client, mine=True, was="group=day", set={"group": "none"}).status_code == 200
        assert json.loads(registry.read_text())["mine"] == {"group": "none"}

    def test_a_set_of_open_alone_is_a_set(self, client, wiki_dir):
        """No filter tab is a set: deleting the last filter tab of a list or
        of My tasks saves Open alone, which is read back as it is, after a
        start too (My tasks' Today isn't given again: mine_tabs is there)."""
        tab = lambda html: re.findall(r'<button type="button" role="tab" [^>]*>([^<]*)</button>', html)
        open_alone = [{"name": "Open", "open": "1"}]
        today = [*open_alone, {"name": "Today", "filter": "by:today"}]
        make_list(client, "shop", headers=HOST)
        assert save(client, list="shop", was_tabs=open_alone, tabs=today).status_code == 200
        assert tab(client.get("/tasks?list=shop", headers=HOST).get_data(as_text=True)) == ["Open", "Today"]
        assert save(client, list="shop", was_tabs=today, tabs=open_alone).status_code == 200
        assert save(client, mine=True, was_tabs=today, tabs=open_alone).status_code == 200
        shared = json.loads((wiki_dir / layout.lists_file()).read_text())
        assert next(l for l in shared["lists"] if l["name"] == "shop")["tabs"] == open_alone
        assert json.loads(own_tasks_file(wiki_dir, "lists.json").read_text())["mine_tabs"] == open_alone
        LiveServer.stop_on(str(wiki_dir))   # the next request starts Zonewiki again
        for url in ("/tasks?list=shop", "/tasks?list=mine"):
            assert tab(client.get(url, headers=HOST).get_data(as_text=True)) == ["Open"], url
        assert json.loads(own_tasks_file(wiki_dir, "lists.json").read_text())["mine_tabs"] == open_alone

    def test_the_inbox_keeps_its_settings_and_tabs_in_ones_registry(self, client, wiki_dir):
        # {inbox: true, was, set} and {inbox: true, was_tabs, tabs}: the
        # user's own registry's inbox and inbox_tabs, as My tasks' are.
        assert save(client, inbox=True, was="", set={"view": "open", "group": "none"}).status_code == 200
        assert save(client, inbox=True, was_tabs=[{"name": "Open", "open": "1"}],
                    tabs=[{"name": "Open", "open": "1", "limit": "20"}, {"name": "Soon", "filter": "by:+7"}]).status_code == 200
        data = json.loads(own_tasks_file(wiki_dir, "lists.json").read_text())
        assert data["inbox"] == {"view": "open", "group": "none"} and data["inbox_tabs"][1] == {"name": "Soon", "filter": "by:+7"}
        shared = wiki_dir / layout.lists_file()
        assert not shared.exists() or "inbox" not in json.loads(shared.read_text())
        html = client.get("/tasks?list=inbox", headers=HOST).get_data(as_text=True)
        assert ">Soon</button>" in html and 'data-tabs-whose="inbox"' in html and 'data-init-limit="20"' in html
        for bad in ({"limit": "5"}, {"labels": "In"}, {"new": "x"}):
            assert save(client, inbox=True, was="view=open group=none", set=bad).status_code == 400


def test_a_save_is_one_commit(client, git_wiki_dir):
    import subprocess

    def log():
        return subprocess.run(["git", "log", "--format=%s", "--name-only"], cwd=git_wiki_dir / layout.MAIN, capture_output=True,
                              text=True, check=True, env=settings.GIT_ENV).stdout.split()

    write_page(git_wiki_dir, "main/lists", "[[tasks: tag=a]]\n")
    assert save(client, page="main/lists", index=0, was="tag=a", set={"group": "none"}).status_code == 200
    assert " ".join(log()).startswith("Change the task list's settings on main/lists lists.md")
    assert save(client, all=True, was="", set={"group": "none"}).status_code == 200
    assert " ".join(log()).startswith("Change the settings of All tasks _tasks/lists.json")
    make_list(client, "shop", headers=HOST)
    assert save(client, list="shop", set={"keep": "1"}).status_code == 200
    assert " ".join(log()).startswith("Change the settings of list #shop _tasks/lists.json Create list #shop _tasks/lists.json")
    # Nothing changed: nothing written, no commit.
    head = log()
    assert save(client, page="main/lists", index=0, was="tag=a group=none", set={"group": "none"}).status_code == 200
    assert log() == head
