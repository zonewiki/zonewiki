"""A list's address (docs/spec/tasks.md, A list's address): a list's name
is unique in its space only, and a list is named with its space by a slash.
The main space, the spaces recipes and dev and alice's own space each have
a list todo: todo is the main space's where there is no page and the page's
space's on a page, recipes/todo the space's, private/todo hers, main/todo
the main space's from anywhere. A plain name never falls back to another
space's list."""

import html
import json
import re

import pytest

from tests import layout
from tests import said as say
from tests import settings
from tests.conftest import HOST, form_yes, space_of, write_page
from tests.test_list_owners import write_space
from tests.test_git import git
from tests.test_tasks_core import run_core

USERS = {"alice": ("alice-pw", "alice-token"), "bob": ("bob-pw", "bob-token")}
LISTS = {"todo": "Main todo", "recipes/todo": "Recipes todo", "dev/todo": "Dev todo", "private/todo": "Own todo"}


def mcp(client, tool, **args):
    resp = client.post("/mcp", headers={**HOST, "Authorization": "Bearer alice-token"}, json={
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}})
    return "".join(c["text"] for c in resp.get_json()["result"]["content"])


def titles(client, **query):
    return sorted(t["title"] for t in client.get("/api/tasks", query_string=query, headers=HOST).get_json())


def list_address_commit(wiki, message, *rels):
    """The pages at these wiki rels (written, not committed) committed in their spaces."""
    for space in dict.fromkeys(space_of(rel) for rel in rels):
        git(wiki, "add", "-A", space=space)
        git(wiki, "commit", "-qm", message, space=space)


def init_list(body):
    """The embed's list and the space it reads a plain name in."""
    m = re.search(r'data-init-list="([^"]*)"(?: data-list-home="([^"]*)")?', body)
    return m and (m.group(1), m.group(2))


@pytest.fixture()
def wiki(client, git_wiki_dir, monkeypatch):
    """alice in the spaces recipes and dev; a list todo in each of the four
    spaces, with a task; pages in the main space and in recipes that show
    todo."""
    monkeypatch.setattr(settings, "USERS", dict(USERS))
    (git_wiki_dir / ".zone/spaces").mkdir(parents=True, exist_ok=True)
    for space in ("recipes", "dev"):
        (git_wiki_dir / layout.member_list(space)).write_text("members = alice:owns\n")
    write_page(git_wiki_dir, "main/board", "# Board\n\n[[tasks: list=todo]]\n\n[[tasks: list=recipes/todo]]\n\n[go](/tasks?list=todo)\n")
    write_page(git_wiki_dir, "recipes/menu",
        "# Menu\n\n[[tasks: list=todo]]\n\n[[tasks: list=main/todo]]\n\n[go](/tasks?list=recipes/todo)\n")
    write_page(git_wiki_dir, "dev/plan", "# Plan\n\n[[tasks: list=todo]]\n")
    list_address_commit(git_wiki_dir, "Pages", "main/board", "recipes/menu", "dev/plan")
    client.post("/login", data={"username": "alice", "password": "alice-pw"}, headers=HOST)
    for ref, form in (("todo", {}), ("recipes/todo", {"for": "group:recipes"}), ("dev/todo", {"for": "group:dev"}),
                      ("private/todo", {"private": "1"})):
        resp = client.post("/tasks/new-list", data={"name": "todo", **form}, headers=HOST)
        assert resp.headers["Location"] == f"/tasks?list={ref}", ref
        made = client.post("/api/tasks", json={"title": LISTS[ref], "list": ref}, headers=HOST)
        assert made.status_code == 201 and made.get_json()["list"] == ref, made.get_json()
    return git_wiki_dir


def test_each_space_has_its_own_list_of_one_name(client, wiki):
    """Made in each space, the four are four lists; a second one in a space
    is refused there alone."""
    for form in ({}, {"for": "group:recipes"}, {"private": "1"}):
        resp = client.post("/tasks/new-list", data={"name": "Todo", **form}, headers=HOST)
        assert "newlist_name=" in resp.headers["Location"], form
    choices = json.loads(html.unescape(re.search(r'data-lists="([^"]*)"', client.get("/tasks", headers=HOST)
                                                 .get_data(as_text=True)).group(1)))
    todos = {c["ref"]: (c["name"], c["space"], c["private"]) for c in choices if c["name"] == "todo"}
    assert todos == {"todo": ("todo", "main", False), "recipes/todo": ("todo", "recipes", False),
                     "dev/todo": ("todo", "dev", False), "private/todo": ("todo", "private", True)}


def test_the_api_and_its_filter_take_the_address(client, wiki):
    """?list= and a list: filter word name one list each; a plain name is
    the main space's, never another space's."""
    for ref, title in LISTS.items():
        assert titles(client, list=ref) == [title], ref
    assert titles(client, list="main/todo") == ["Main todo"]
    assert {t["title"]: t["list"] for t in client.get("/api/tasks", headers=HOST).get_json()} == {v: k for k, v in LISTS.items()}
    for t in client.get("/api/tasks", headers=HOST).get_json():
        assert client.put(f"/api/tasks/{t['id']}", json={"completed": True}, headers=HOST).status_code == 200
    closed = lambda q: sorted(t["title"] for t in client.get("/api/tasks/closed", query_string={"q": q, "limit": "50"}, headers=HOST).get_json()["tasks"])
    assert closed("list:recipes/todo") == ["Recipes todo"]
    assert closed("list:todo") == ["Main todo"]
    assert closed("list:dev/todo|private/todo") == ["Dev todo", "Own todo"]
    assert closed("-list:todo") == ["Dev todo", "Own todo", "Recipes todo"]


def test_an_embed_reads_a_plain_name_in_its_pages_space(client, wiki):
    board = client.get("/page/main/board", headers=HOST).get_data(as_text=True)
    menu = client.get("/page/recipes/menu", headers=HOST).get_data(as_text=True)
    assert init_list(board) == ("todo", "main")
    assert init_list(menu) == ("recipes/todo", "recipes")
    assert 'data-init-list="todo"' in menu.split('data-init-list="recipes/todo"', 1)[1]     # main/todo: the main space's


def test_a_rename_re_points_only_what_names_that_list(client, wiki):
    """Renaming recipes/todo rewrites the recipes page's plain todo and
    link; the main space's todo and dev's, and the pages that name them,
    stay, and so does the main page's recipes/todo, which bob reads, who
    isn't in recipes: text names a list anew only where every reader sees
    it."""
    board = (wiki / "main/board.md").read_text()
    assert client.post("/tasks/rename-list", data={"list": "recipes/todo", "new_name": "dishes"},
                       headers=HOST).headers["Location"] == "/tasks?list=recipes/dishes"
    assert (wiki / "main/board.md").read_text() == board
    assert (wiki / layout.space("recipes", "menu.md")).read_text() == \
        "# Menu\n\n[[tasks: list=dishes]]\n\n[[tasks: list=main/todo]]\n\n[go](/tasks?list=recipes/dishes)\n"
    assert (wiki / layout.space("dev", "plan.md")).read_text() == "# Plan\n\n[[tasks: list=todo]]\n"
    assert titles(client, list="recipes/dishes") == ["Recipes todo"] and titles(client, list="todo") == ["Main todo"]
    # The main space's renamed: its own page and the recipes page's main/todo.
    assert client.post("/tasks/rename-list", data={"list": "todo", "new_name": "chores"}, headers=HOST).status_code == 302
    assert "[[tasks: list=chores]]" in (wiki / "main/board.md").read_text() and "(/tasks?list=chores)" in (wiki / "main/board.md").read_text()
    assert "[[tasks: list=main/chores]]" in (wiki / layout.space("recipes", "menu.md")).read_text()
    assert (wiki / layout.space("dev", "plan.md")).read_text() == "# Plan\n\n[[tasks: list=todo]]\n"


def test_a_delete_takes_only_that_list(client, wiki):
    """Deleting dev/todo sends its tasks to dev's general; the other todos
    and what names them stay."""
    assert client.post("/tasks/delete-list", data={"list": "dev/todo", "to": ""}, headers=HOST).status_code == 302
    assert titles(client, list="dev/general") == ["Dev todo"]
    for ref in ("todo", "recipes/todo", "private/todo"):
        assert titles(client, list=ref) == [LISTS[ref]], ref
    assert "[[tasks: list=todo]]" in (wiki / "main/board.md").read_text()
    assert "[[tasks: list=todo]]" in (wiki / layout.space("recipes", "menu.md")).read_text()


def test_an_assistant_names_a_list_by_its_address(client, wiki):
    found = mcp(client, "search_tasks", list="recipes/todo")
    assert "Recipes todo" in found and "Main todo" not in found and "Dev todo" not in found
    found = mcp(client, "search_tasks", list="todo")
    assert "Main todo" in found and "Recipes todo" not in found
    assert "Created" in mcp(client, "create_task", title="Fix the oven", list="recipes/todo")
    assert titles(client, list="recipes/todo") == ["Fix the oven", "Recipes todo"]
    assert "renamed" in mcp(client, "rename_task_list", list="dev/todo", new_name="backlog", summary="x").lower()
    assert titles(client, list="dev/backlog") == ["Dev todo"] and titles(client, list="todo") == ["Main todo"]


def test_a_rename_follows_in_a_space_the_renamer_isnt_in(client, wiki):
    """A page of ops, whose readers (bob alone now) all see recipes, names
    recipes/todo anew when alice's assistant renames it, though she isn't
    in ops: in Zonewiki's commit, and her answer doesn't name the page."""
    write_space(wiki, "ops", "members = alice:owns\n")
    shelf = "# Shelf\n\n[[tasks: list=recipes/todo]]\n"
    assert client.post(f"/api/save/{layout.space('ops', 'shelf')}", data={"content": shelf}, headers=HOST).status_code == 200
    write_space(wiki, "recipes", "members = alice:owns, bob:writes\n")
    write_space(wiki, "ops", "members = bob:owns\n")
    said = mcp(client, "rename_task_list", list="recipes/todo", new_name="dishes", summary="x")
    assert "Renamed" in said and "shelf" not in said
    assert (wiki / layout.space("ops", "shelf.md")).read_text() == shelf.replace("todo", "dishes")
    assert git(wiki, "log", "-1", "--format=%an %s", "--", "shelf.md", space="ops").strip().endswith(say.REPOINT_RENAMED_LIST)


def test_an_assistants_list_move_asks_the_guides_of_the_pages_it_re_points(client, wiki):
    """Moved by rename_task_list, alice's own jam re-points her page under
    the wiki's guide: the move asks for the guide's id as the rename does,
    writes nothing until it is given, and its answer says the move alone."""
    assert client.post("/tasks/new-list", data={"name": "jam", "private": "1"}, headers=HOST).status_code == 302
    pantry = "# Pantry\n\n[[tasks: list=jam]]\n"
    write_page(wiki, layout.own("alice", "pantry"), pantry)
    write_page(wiki, "main/wiki-guide", "# Guide\n\nWrite well.\n")
    list_address_commit(wiki, "Guide", layout.own("alice", "pantry"), "main/wiki-guide")
    asked = mcp(client, "rename_task_list", list="private/jam", new_name="recipes/jam")
    yes = re.search(r'confirm="([^"]+)"', asked).group(1)
    head = git(wiki, "rev-parse", "HEAD", space=layout.own("alice"))
    refused = mcp(client, "rename_task_list", list="private/jam", new_name="recipes/jam", confirm=yes)
    assert refused.startswith("Nothing was written"), refused
    assert git(wiki, "rev-parse", "HEAD", space=layout.own("alice")) == head and (wiki / layout.own("alice", "pantry.md")).read_text() == pantry
    ids = json.loads(refused.split("guides set to ", 1)[1].split("]", 1)[0] + "]")
    moved = mcp(client, "rename_task_list", list="private/jam", new_name="recipes/jam", confirm=yes, guides=ids)
    assert moved.startswith("Moved the list private/jam to recipes/jam") and "one commit" not in moved, moved
    assert (wiki / layout.own("alice", "pantry.md")).read_text() == "# Pantry\n\n[[tasks: list=recipes/jam]]\n"


def test_a_list_shared_into_a_space_is_followed_where_its_readers_see_it(client, wiki):
    """alice's own jam made recipes': her own page's plain jam names
    recipes/jam, in Zonewiki's commit apart from the move's; the main
    space's page, which bob reads, keeps private/jam. Her pin follows in
    her registry, which the move writes, and its task's text names it there."""
    assert client.post("/tasks/new-list", data={"name": "jam", "private": "1", "pin": "1"}, headers=HOST).status_code == 302
    made = client.post("/api/tasks", json={"title": "Plums", "list": "private/jam", "description": "[all](/tasks?list=private/jam)"},
                       headers=HOST)
    assert made.status_code == 201
    for slug, text in ((layout.own("alice", "pantry"), "# Pantry\n\n[[tasks: list=jam]]\n"),
                       ("main/shelf", "# Shelf\n\n[[tasks: list=private/jam]]\n")):
        assert client.post(f"/api/save/{slug}", data={"content": text}, headers=HOST).status_code == 200
    assert form_yes(client, "/tasks/share-list", {"list": "private/jam", "for": "group:recipes"}).status_code == 302
    jam = client.get("/api/tasks", query_string={"list": "recipes/jam"}, headers=HOST).get_json()
    assert [t["description"] for t in jam] == ["[all](/tasks?list=recipes/jam)"]     # its own task, moved with it
    assert (wiki / layout.own("alice", "pantry.md")).read_text() == "# Pantry\n\n[[tasks: list=recipes/jam]]\n"
    assert (wiki / "main/shelf.md").read_text() == "# Shelf\n\n[[tasks: list=private/jam]]\n"
    assert git(wiki, "log", "-2", "--format=%s", "--name-only", space=layout.own("alice")).startswith(
        f"{say.REPOINT_MOVED_LIST}\n\npantry.md\nMove list #jam out to another space\n\n_tasks/lists/jam/tasks.json\n")


def editor_lists(client, slug):
    """The lists the editor's Task list dialog offers for list= on slug."""
    body = client.get(f"/edit/{slug}", headers=HOST).get_data(as_text=True)
    m = re.search(r'<datalist id="task-settings-lists-editor">(.*?)</datalist>', body, re.S)
    return sorted(html.unescape(v) for v in re.findall(r'<option value="([^"]*)">', m.group(1)))


def test_the_editor_offers_lists_as_the_page_names_them(client, wiki):
    """The Task list dialog offers each list by the address its page reads
    it by: on a page of dev, todo is dev's and the main space's is
    main/todo, so what it writes into [[tasks: list=…]] shows the list
    picked."""
    assert editor_lists(client, layout.space("dev", "plan")) == ["main/todo", "private/todo", "recipes/todo", "todo"]
    assert editor_lists(client, "main/board") == ["dev/todo", "private/todo", "recipes/todo", "todo"]


def create_form(body):
    """The fields of the button that makes the list an embed names, None
    where there is none."""
    form = re.search(r'<div class="tasks-no-list".*?<form method="post" action="/tasks/new-list">(.*?)</form>', body, re.S)
    return form and dict(re.findall(r'<input type="hidden" name="([^"]+)" value="([^"]*)">', form.group(1)))


@pytest.mark.parametrize("page,written,made", [
    (layout.space("recipes", "shop"), "shopping", "recipes/shopping"),
    (layout.space("recipes", "shop"), "dev/shopping", "dev/shopping"),
    (layout.space("recipes", "shop"), "main/shopping", "shopping"),
    ("main/board", "shopping", "shopping"),
    ("main/board", "private/shopping", "private/shopping"),
])
def test_the_button_of_a_missing_list_makes_the_list_the_embed_names(client, wiki, page, written, made):
    """[[tasks: list=…]] that no list has offers to make it: the list its
    address names on that page (a plain name in the page's space), so the
    embed then shows it."""
    write_page(wiki, page, f"# Shop\n\n[[tasks: list={written}]]\n")
    list_address_commit(wiki, "Shop page", page)
    fields = create_form(client.get(f"/page/{page}", headers=HOST).get_data(as_text=True))
    assert fields, "the embed offers to make the list"
    resp = client.post("/tasks/new-list", data=fields, headers=HOST)
    assert resp.headers["Location"] == f"/tasks?list={made}"
    body = client.get(f"/page/{page}", headers=HOST).get_data(as_text=True)
    assert "There is no list" not in body and init_list(body)[0] == made


def test_the_tasks_page_of_a_missing_address_makes_that_list(client, wiki):
    """/tasks?list=recipes/shopping, no such list: its button makes
    recipes' shopping, not the main space's."""
    fields = create_form(client.get("/tasks", query_string={"list": "recipes/shopping"}, headers=HOST).get_data(as_text=True))
    assert client.post("/tasks/new-list", data=fields, headers=HOST).headers["Location"] == "/tasks?list=recipes/shopping"


def test_no_button_makes_a_list_in_a_space_one_isnt_in(client, wiki):
    """bob, in no made space, reads an embed of recipes/shopping on a main
    page as one of a space there is none of: no button, the same words."""
    write_page(wiki, "main/shop", "# Shop\n\n[[tasks: list=recipes/shopping]]\n\n[[tasks: list=nospace/shopping]]\n\n[[tasks: list=shopping]]\n")
    list_address_commit(wiki, "Shop page", "main/shop")
    client.post("/logout", headers=HOST)
    client.post("/login", data={"username": "bob", "password": "bob-pw"}, headers=HOST)
    body = client.get("/page/main/shop", headers=HOST).get_data(as_text=True)
    missing = re.findall(r'<div class="tasks-no-list"[^>]*>(.*?)</div>', body, re.S)
    assert len(missing) == 3
    assert missing[0] == missing[1].replace("nospace", "recipes") and "<form" not in missing[0]
    assert "<form" in missing[2], "a list bob may make in the main space is offered"


def test_a_lists_hash_reads_alike_on_closed_and_in_the_browser(client, wiki):
    """list:#todo is the list todo, the # being a tag's and no part of an
    address: the Closed view, which the server filters, and Open, which the
    browser filters, show the same."""
    assert run_core("TasksCore.matchesFilter({title: 'x', list: 'todo'}, TasksCore.parseFilter('list:#todo'))") is True
    for t in client.get("/api/tasks", headers=HOST).get_json():
        assert client.put(f"/api/tasks/{t['id']}", json={"completed": True}, headers=HOST).status_code == 200
    closed = client.get("/api/tasks/closed", query_string={"q": "list:#todo", "limit": "50"}, headers=HOST).get_json()["tasks"]
    assert [t["title"] for t in closed] == ["Main todo"]


@pytest.mark.parametrize("args,made", [({}, "shopping"), ({"space": "recipes"}, "recipes/shopping"),
                                       ({"space": "private"}, "private/shopping")])
def test_the_assistant_is_given_an_embed_that_shows_the_list_on_any_page(client, wiki, args, made):
    """create_task_list's answer gives the [[tasks: …]] that shows the list
    made, with its space, so on a page of dev too it is that list: the main
    space's as main/<name>."""
    out = mcp(client, "create_task_list", name="shopping", summary="x", **args)
    embed = re.search(r"\[\[tasks: list=[^\]]*\]\]", out).group(0)
    for page in (layout.space("dev", "shop"), "main/shop", layout.own("alice", "shop")):
        write_page(wiki, page, f"# Shop\n\n{embed}\n")
        list_address_commit(wiki, "Shop page", page)
        assert init_list(client.get(f"/page/{page}", headers=HOST).get_data(as_text=True))[0] == made, (page, embed)


def closed_titles(client, q):
    return sorted(t["title"] for t in client.get("/api/tasks/closed", query_string={"q": q, "limit": "50"},
                                                 headers=HOST).get_json()["tasks"])


@pytest.mark.parametrize("q,want", [("list:#", False), ("list:todo-", True), ("list:#-todo", True)])
def test_a_list_word_is_cleaned_alike_on_closed_and_in_the_browser(client, wiki, q, want):
    """A list word is cleaned as a list's name, in the browser (Open) and on
    the server (Closed, sent as filterAddresses writes it): list:# names no
    list and finds nothing, not the tasks with "list:" in their title, and
    list:todo- is list:todo."""
    assert client.post("/api/tasks", json={"title": "Read the list: soon", "list": "todo"}, headers=HOST).status_code == 201
    for t in client.get("/api/tasks", headers=HOST).get_json():
        assert client.put(f"/api/tasks/{t['id']}", json={"completed": True}, headers=HOST).status_code == 200
    browser = run_core(f"TasksCore.matchesFilter({{title: 'Main todo', list: 'todo'}}, TasksCore.parseFilter({q!r}))")
    sent = run_core(f"TasksCore.filterAddresses({q!r})")
    assert browser is want
    assert closed_titles(client, sent) == (["Main todo", "Read the list: soon"] if want else []), sent


ODD_WORDS = ["list:", "list:#", "list:-", "list:#-", "list:INBOX", "list:#none", "list:none-", "list:dev/", "list:main/",
             "list:/todo", "list:dev/#todo", "list:dev/todo-", "-list:#todo", 'list:"todo"', "list:todo list:dev/todo",
             "list:TODO", "list:Recipes/Todo", "list:todo|main/", "-list:main/", "list:private/", "list:#/todo"]


@pytest.mark.parametrize("home", ["", "dev"])
def test_odd_list_words_read_alike_open_and_closed(client, wiki, home):
    """Each odd list word finds the same tasks in the browser (Open, which
    reads it in the embed's space) as on the server (Closed, sent as
    filterAddresses writes it)."""
    assert client.post("/api/tasks", json={"title": "Read the list: soon"}, headers=HOST).status_code == 201
    for t in client.get("/api/tasks", headers=HOST).get_json():
        assert client.put(f"/api/tasks/{t['id']}", json={"completed": True}, headers=HOST).status_code == 200
    tasks = client.get("/api/tasks/closed", query_string={"limit": "50"}, headers=HOST).get_json()["tasks"]
    assert len(tasks) == 5
    words = json.dumps(ODD_WORDS)
    open_ = run_core(f"{words}.map(q => {json.dumps(tasks)}.filter(t => TasksCore.matchesFilter(t, "
                     f"TasksCore.parseFilter(q, null, {home!r}))).map(t => t.title).sort())")
    sent = run_core(f"{words}.map(q => TasksCore.filterAddresses(q, {home!r}))")
    wrong = [(q, s, o, closed_titles(client, s)) for q, s, o in zip(ODD_WORDS, sent, open_) if closed_titles(client, s) != o]
    assert not wrong


def test_the_assistant_is_told_a_private_lists_embed_shows_each_reader_their_own(client, wiki):
    """private/<name> names each reader's own list: on a page others read,
    the answer for a private list says it shows them theirs, not this one;
    a shared list's says nothing of the kind."""
    out = mcp(client, "create_task_list", name="shopping", summary="x", space="private")
    assert "[[tasks: list=private/shopping]] shows it on a page to the user alone; another reader of the page sees " \
           "their own list private/shopping there, not this one" in out, out
    assert "another reader" not in mcp(client, "create_task_list", name="errands", summary="x", space="recipes")


@pytest.mark.parametrize("args", [{"private": True}, {"group": "recipes"}, {"private": False, "space": "recipes"}])
def test_create_task_list_takes_space_not_private_or_group(client, wiki, args):
    """A list's space is create_task_list's space: private and group are
    no longer taken, and the refusal says to use space."""
    out = mcp(client, "create_task_list", name="shopping", summary="x", **args)
    assert out == "create_task_list takes space (main, private, private/<name> or a space's name), not private or group", out
    assert "shopping" not in mcp(client, "list_tags")


@pytest.mark.parametrize("args,said", [
    ({}, say.created_list("shopping", say.list_seen_main("Wiki", say.EVERYONE))),
    ({"space": "recipes"}, say.created_list("recipes/shopping", say.list_seen_space("recipes", "alice", "alice"))),
    ({"space": "private"}, say.created_list("private/shopping", say.list_seen_own("alice", layout.own("alice"))))])
def test_a_new_lists_answer_names_it_by_its_address_and_its_space(client, wiki, args, said):
    """create_task_list names the list by its address, never by #, and says
    who sees it by its space, the main space's too, as a page's seen by
    does."""
    assert mcp(client, "create_task_list", name="shopping", summary="x", **args).startswith(said + " ")


def test_the_lists_answers_name_them_by_their_addresses_and_spaces(client, wiki):
    """list_tags names each list by its address with its space; a rename
    and a follow name the list by its address, with no #."""
    mcp(client, "create_task", title="Tagged", tags=["errand"])     # list_tags says nothing of lists without a tag
    lines = mcp(client, "list_tags").split("Task lists")[1]
    assert f"- todo (1 open; {say.list_space_main('Wiki')})" in lines, lines
    assert f"- recipes/todo (1 open; {say.list_space('recipes')})" in lines
    assert f"- private/todo (1 open; {say.LIST_SPACE_OWN})" in lines
    assert "a list's tasks are seen by who is in its space" in lines
    assert mcp(client, "rename_task_list", list="recipes/todo", new_name="menu", summary="x").startswith(
        "Renamed the list recipes/todo to recipes/menu, in one commit: 1 task")
    assert mcp(client, "watch_page", slug="#recipes/menu").startswith("The user follows the task list recipes/menu now")
