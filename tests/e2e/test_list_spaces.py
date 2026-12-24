"""Task lists in a space, in the browser (docs/spec/tasks.md, A list's
address and Making a list): every list but the main space's reads with its
space, New list… asks which space the list is for, a new task's #word is a
tag, and Discuss… offers the page's space's lists first."""

import re

import pytest
from playwright.sync_api import expect

from conftest import has_icon, wait_until

from tests import layout
from tests import said as say
from tests import settings


@pytest.fixture()
def bob(page, wiki, monkeypatch):
    """The browser, signed in as bob; alice and carol are users too. bob
    owns the space recipes (titled Recipes), with alice in it; carol is in
    none."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2"), "carol": ("pw", "t3")})
    page.request.post("/login", form={"username": "bob", "password": "pw"})
    resp = page.request.post("/spaces", form={"name": "recipes", "title": "Recipes", "members": "alice"})
    assert resp.ok, resp.text()
    return page


def new_list(page, name, place):
    """The list name made for place ("": the main space, group:<space>,
    private) as New list… on the Tasks page makes it."""
    resp = page.request.post("/tasks/new-list", form={"name": name, "for": place, "pin": "0"}, max_redirects=0)
    assert resp.status == 302 and "newlist_name=" not in resp.headers.get("location", ""), resp.headers
    return resp


def new_task(page, title, ref):
    resp = page.request.post("/api/tasks", data={"title": title, "list": ref})
    assert resp.status == 201, resp.text()
    return resp.json()


def card(page, title):
    return page.locator(".task-item").filter(has=page.get_by_text(title, exact=True))


def open_edit(page, title):
    card(page, title).locator(".task-title").click(button="right")
    page.get_by_role("menuitem", name="Edit…").click()
    modal = page.locator("#task-edit-modal")
    expect(modal).to_be_visible()
    return modal


def three_todos(page):
    """A list todo in the main space, in recipes and bob's own, a task in
    each."""
    for place in ("", "group:recipes", "private"):
        new_list(page, "todo", place)
    new_task(page, "Main thing", "todo")
    new_task(page, "Soup", "recipes/todo")
    new_task(page, "Own thing", "private/todo")


@pytest.mark.task_dialog
def test_lists_of_one_name_read_with_their_spaces(bob, wiki):
    """All tasks names each task's list with its space but the main
    space's; the List field, the dialog that moves tasks and More tell the
    three lists called todo apart, the space by its title."""
    three_todos(bob)
    bob.goto("/tasks?view=open&group=none")
    expect(card(bob, "Main thing").locator(".task-tag-list")).to_have_text("todo")
    has_icon(card(bob, "Soup").locator(".task-tag-list"), "people", "Shared")
    expect(card(bob, "Soup").locator(".task-tag-list")).to_have_text("Recipes / todo")
    expect(card(bob, "Own thing").locator(".task-tag-list")).to_have_text("Private / todo")
    expect(card(bob, "Soup").locator(".task-tag-list")).to_have_attribute("href", "/tasks?list=recipes/todo")
    expect(card(bob, "Soup").locator(".task-tag-list")).to_have_attribute(
        "title", say.group_list("Recipes", "alice", "bob"))
    modal = open_edit(bob, "Own thing")
    expect(modal.locator("#task-edit-list option")).to_have_text(
        ["🔒 Inbox", "todo", "Private / todo: only you", say.members_see("Recipes / todo"), "New list…"])
    expect(modal.locator("#task-edit-list")).to_have_value("private/todo")
    bob.keyboard.press("Escape")
    # More lists them as the cards do (bob's own and his space's first:
    # he has nothing in the main space's).
    expect(bob.locator(".lists-more-item .lists-more-name")).to_have_text(
        ["Private / todo", "Recipes / todo", "todo", "All tasks"])
    expect(bob.locator('.lists-more-item[data-place="list:recipes/todo"]')).to_have_attribute(
        "title", f"List Recipes / todo {say.space_list_mark('Recipes')}")
    # The dialog that moves tasks, and what it says when they moved.
    card(bob, "Main thing").locator(".task-title").click(button="right")
    bob.get_by_role("menuitem", name="Move to list…").click()
    rows = bob.locator(".bulk-list-modal .bulk-list-row .task-tag-list")
    expect(rows).to_have_text(["todo", "Private / todo", "Recipes / todo"])
    rows.nth(2).click()
    ask = bob.locator("#task-share-modal")                  # to another space: asked first
    expect(ask).to_contain_text(say.loses("carol", say.quoted("Main thing"), say.MAIN))
    ask.locator("#task-share-confirm").click()
    expect(bob.get_by_text("1 task moved to list “Recipes / todo”")).to_be_visible()
    # A list's own page is headed with its space.
    bob.goto("/tasks?list=recipes/todo")
    expect(bob.locator("h1")).to_contain_text("List: Recipes / todo")


def test_a_list_reads_with_the_spaces_new_title(bob, wiki):
    """A space retitled: its lists read with the new title."""
    new_list(bob, "todo", "group:recipes")
    new_task(bob, "Soup", "recipes/todo")
    assert bob.request.post("/spaces/recipes/title", form={"title": "Kitchen"}).ok
    bob.goto("/tasks?view=open&group=none")
    expect(card(bob, "Soup").locator(".task-tag-list")).to_have_text("Kitchen / todo")


def test_a_new_tasks_hash_word_is_a_tag(bob, wiki):
    """#todo in a new task's title is a tag, though lists are called todo:
    the List field keeps what it had, the completion offers no list, and
    the task is made in bob's Inbox with the tag."""
    three_todos(bob)
    bob.goto("/tasks?view=open&group=none")
    bob.locator("#task-add-btn").click()
    modal = bob.locator("#task-edit-modal")
    title = modal.locator("#task-edit-title")
    title.type("Stock #to")
    expect(modal.locator(".tag-ac-item")).to_have_count(0)
    title.fill("Stock #todo")
    expect(modal.locator("#task-edit-list")).to_have_value("")
    expect(modal.locator("#task-edit-target")).to_have_text(say.adds_to(say.ONLY_YOU))
    expect(modal.locator("#task-edit-quick")).to_have_text("#todo")
    title.press("Enter")
    expect(card(bob, "Stock")).to_be_visible()
    made = next(t for t in bob.request.get("/api/tasks").json() if t["title"] == "Stock")
    assert (made.get("list") or "", made["tags"]) == ("", ["todo"])


def test_new_list_in_the_list_field_asks_for_which_space(bob, wiki):
    """New list… in the List field offers the spaces bob writes in, by
    their titles, starting on the space of the view: on the Tasks page of
    recipes' list, recipes. The list is made there and the field names it."""
    new_list(bob, "todo", "group:recipes")
    bob.goto("/tasks?list=recipes/todo&view=open")
    bob.locator("#task-add-btn").click()
    modal = bob.locator("#task-edit-modal")
    modal.locator("#task-edit-list").select_option(label="New list…")
    space = bob.locator("#task-new-list-for")
    expect(space.locator("option")).to_have_text(
        [say.members_see("The main space"), say.members_see("Recipes (recipes)"), "Only you"])
    expect(space).to_have_value("group:recipes")
    bob.locator("#task-new-list-name").fill("stock")
    bob.locator("#task-new-list-create").click()
    expect(modal.locator("#task-edit-list")).to_have_value("recipes/stock")
    expect(modal.locator("#task-edit-list option:checked")).to_have_text(say.members_see("Recipes / stock"))
    expect(modal.locator("#task-edit-target")).to_have_text(say.adds_to(say.space_sees("Recipes"), "Recipes / stock"))


@pytest.mark.parametrize("then", ["small closed", "Add task", "Mine"])
@pytest.mark.parametrize("start", ["Add task", "Mine"])
@pytest.mark.task_dialog
def test_a_list_made_after_its_dialog_closed_is_put_nowhere(bob, wiki, start, then):
    """New list…'s answer after its dialog was closed (Esc on the small one;
    or both, and Add task or the private task Mine opened again): the list
    is made, but no List field names it, so the task stays where it was,
    seen by bob only; a notice says so."""
    new_list(bob, "todo", "")                     # a list there is: the List field shows
    new_task(bob, "Mine", "")
    bob.goto("/tasks?view=open&group=none")
    held = []
    bob.route("**/api/tasks/lists", lambda route: held.append(route) if route.request.method == "POST" else route.fallback())
    modal = bob.locator("#task-edit-modal")
    field = modal.locator("#task-edit-list")

    def open_dialog(which):
        if which == "Mine":
            return open_edit(bob, "Mine")
        bob.locator("#task-add-btn").click()
        expect(modal).to_be_visible()

    open_dialog(start)
    field.select_option(label="New list…")
    bob.locator("#task-new-list-name").fill("shop")
    bob.locator("#task-new-list-create").click()
    wait_until(bob, lambda: held, settled=False)
    bob.keyboard.press("Escape")
    expect(bob.locator(".list-new-modal")).to_have_count(0)
    which = start
    if then != "small closed":
        modal.get_by_role("button", name="Cancel").last.click()
        expect(modal).to_be_hidden()
        open_dialog(then)
        which = then
    held[0].continue_()
    expect(bob.get_by_text("The list “shop” was made; no task was put in it.")).to_be_visible()
    expect(field).to_have_value("")
    if which == "Add task":
        expect(modal.locator("#task-edit-target")).to_have_text(say.adds_to(say.ONLY_YOU))
        modal.locator("#task-edit-title").fill("Secret")
    else:
        modal.locator("#task-edit-title").fill("Mine, still")
    modal.locator(".task-edit-actions").get_by_role("button", name="Save").click()
    expect(modal).to_be_hidden()
    # The dialog closes before its save is answered: wait for the task.
    saved = lambda: [t for t in bob.request.get("/api/tasks").json() if t["title"] in ("Secret", "Mine, still")]
    wait_until(bob, saved)
    made = saved()[0]
    assert (made.get("list") or "", made["private"]) == ("", True)


def test_new_list_in_the_move_dialog_asks_for_which_space(bob, wiki):
    """The dialog that moves tasks: New list… starts on the main space on
    All tasks, and makes the list in the space chosen."""
    new_list(bob, "todo", "")
    new_task(bob, "Soup", "todo")
    bob.goto("/tasks?view=open&group=none")
    card(bob, "Soup").locator(".task-title").click(button="right")
    bob.get_by_role("menuitem", name="Move to list…").click()
    dlg = bob.locator(".bulk-list-modal")
    dlg.get_by_role("button", name="New list…").click()
    space = dlg.locator("#bulk-list-for")
    expect(space).to_have_value("")
    expect(space.locator("option[value=private]")).to_have_js_property("disabled", True)     # a shared task stays shared
    space.select_option("group:recipes")
    dlg.locator("#bulk-list-name").fill("soups")
    dlg.get_by_role("button", name="Create and move").click()
    bob.locator("#task-share-confirm").click()           # to another space: asked first
    expect(card(bob, "Soup").locator(".task-tag-list")).to_have_text("Recipes / soups")
    assert next(t for t in bob.request.get("/api/tasks").json() if t["title"] == "Soup")["list"] == "recipes/soups"


def test_new_list_on_a_spaces_page_starts_on_that_space(bob, wiki):
    """An embed on a page of recipes, and Discuss… on it: New list… is for
    recipes unless bob chooses otherwise (for a task in a list others see:
    a private one's, in his Inbox chosen over recipes' general, starts on
    his own); the Tasks page's own New list…
    on a view of no one list is for the main space."""
    new_list(bob, "todo", "")                     # a list there is: the List field shows
    wiki.write(layout.space("recipes", "menu"), "# Menu\n\n## Soups\n\n[[tasks: tag=soup]]\n")
    bob.goto("/page/recipes/menu")
    bob.locator("#task-add-btn").click()
    expect(bob.locator("#task-edit-list")).to_have_value("recipes/general")    # the page's space's general
    bob.locator("#task-edit-list").select_option("")
    bob.locator("#task-edit-list").select_option(label="New list…")
    expect(bob.locator("#task-new-list-for")).to_have_value("private")     # the new task is in his Inbox
    bob.keyboard.press("Escape")
    expect(bob.locator(".list-new-modal")).to_have_count(0)
    bob.locator("#task-edit-list").select_option("todo")
    bob.locator("#task-edit-list").select_option(label="New list…")
    expect(bob.locator("#task-new-list-for")).to_have_value("group:recipes")
    bob.keyboard.press("Escape")
    bob.keyboard.press("Escape")
    bob.goto("/page/recipes/menu")
    bob.locator(".page-header-actions .page-menu-btn").click()
    bob.locator('#page-menu [data-action="discuss"]').click()
    modal = bob.locator(".task-edit-modal[open]")
    expect(modal).to_be_visible()
    modal.locator("select[id^=task-edit-list]").select_option(label="New list…")
    expect(bob.locator("#task-new-list-for")).to_have_value("group:recipes")
    bob.keyboard.press("Escape")
    bob.keyboard.press("Escape")
    bob.goto("/tasks")
    bob.locator(".page-header .page-menu-btn").click()
    bob.locator("#list-new-btn").click()
    expect(bob.locator("#list-new-for")).to_have_value("")


def test_a_new_task_on_a_spaces_page_goes_to_its_general(bob, wiki):
    """An embed of no list on a page of recipes starts a new task in
    recipes' general, which isn't there yet: the List field and the line
    under the title say so before Save, the line in the warning's colour,
    and neither the move dialog nor an existing task's List field offers a
    general that isn't there (the server makes it for a new task). Saved, the
    task is in the embed, and alice, in recipes too, sees it there. On
    alice's own page the embed's new task goes to her Inbox."""
    new_list(bob, "todo", "group:recipes")
    new_task(bob, "Soup", "recipes/todo")
    wiki.write(layout.space("recipes", "menu"), "# Menu\n\n[[tasks: view=open group=none]]\n")
    bob.goto("/page/recipes/menu")
    card(bob, "Soup").locator(".task-title").click(button="right")
    bob.get_by_role("menuitem", name="Move to list…").click()
    expect(bob.locator('.bulk-list-modal .bulk-list-row[data-list="recipes/todo"]')).to_be_visible()
    expect(bob.locator('.bulk-list-modal .bulk-list-row[data-list="recipes/general"]')).to_have_count(0)
    bob.keyboard.press("Escape")
    modal = open_edit(bob, "Soup")
    expect(modal.locator('#task-edit-list option[value="recipes/todo"]')).to_have_count(1)
    expect(modal.locator('#task-edit-list option[value="recipes/general"]')).to_have_count(0)
    modal.locator("#task-edit-cancel").click()
    bob.locator("#task-add-btn").click()
    modal = bob.locator("#task-edit-modal")
    expect(modal.locator("#task-edit-list")).to_have_value("recipes/general")
    target = modal.locator("#task-edit-target")
    expect(target).to_have_text(say.adds_to(say.space_sees("Recipes"), "Recipes / general"))
    expect(target).to_have_class(re.compile(r"\btask-edit-target-warn\b"))
    modal.locator("#task-edit-title").fill("Buy saffron")
    modal.get_by_role("button", name="Save").click()
    expect(card(bob, "Buy saffron")).to_be_visible()
    made = next(t for t in bob.request.get("/api/tasks").json() if t["title"] == "Buy saffron")
    assert made["list"] == "recipes/general" and not made["private"], made
    bob.request.post("/logout")
    bob.request.post("/login", form={"username": "alice", "password": "pw"})
    bob.goto("/page/recipes/menu")
    expect(card(bob, "Buy saffron")).to_be_visible()
    wiki.write(layout.own("alice", "mine"), "# Mine\n\n[[tasks:]]\n")
    bob.goto("/page/~/alice/home/mine")
    bob.locator("#task-add-btn").click()
    expect(modal.locator("#task-edit-list")).to_have_value("")
    expect(target).to_have_text(say.adds_to(say.ONLY_YOU))
    expect(target).not_to_have_class(re.compile(r"\btask-edit-target-warn\b"))


def test_discuss_offers_the_pages_spaces_lists_first(bob, wiki):
    """Discuss… on a page of recipes: its List field has recipes' lists
    first, then the others, each with its space."""
    three_todos(bob)
    new_list(bob, "zoo", "")
    wiki.write(layout.space("recipes", "menu"), "# Menu\n\nSoups.\n")
    bob.goto("/page/recipes/menu")
    bob.locator(".page-header-actions .page-menu-btn").click()
    bob.locator('#page-menu [data-action="discuss"]').click()
    modal = bob.locator(".task-edit-modal[open]")
    expect(modal.locator("select[id^=task-edit-list] option")).to_have_text(
        ["🔒 Inbox", say.members_see("Recipes / todo"), "todo", "zoo", "Private / todo: only you", "New list…"])
    bob.keyboard.press("Escape")
    # Elsewhere the main space's come first.
    bob.goto("/tasks?view=open&group=none")
    bob.locator("#task-add-btn").click()
    expect(bob.locator("#task-edit-list option")).to_have_text(
        ["🔒 Inbox", "todo", "zoo", "Private / todo: only you", say.members_see("Recipes / todo"), "New list…"])


MARKUP = 'Soup <b id="x">&amp; "co"</b>'    # a space's title, as its owner writes it: text, never markup


@pytest.mark.task_dialog
def test_a_spaces_title_is_text_in_every_dialog(bob, wiki):
    """recipes titled with < " and &: the move dialog's line for private
    tasks, the cards, tooltips, the List field and its line, New list…'s
    For in the dialogs and on the Tasks page, More, the sidebar and
    Discuss… show the title as it was written, and nowhere as markup."""
    assert bob.request.post("/spaces/recipes/title", form={"title": MARKUP}).ok
    new_list(bob, "todo", "group:recipes")
    new_task(bob, "Soup", "recipes/todo")
    new_list(bob, "zoo", "")
    for title in ("Mine one", "Mine two"):                              # private: in his Inbox
        assert bob.request.post("/api/tasks", data={"title": title}).json()["private"]
    label, tip = f"{MARKUP} / todo", say.group_list(MARKUP, "alice", "bob")
    bob.goto("/tasks?view=open&group=none")
    expect(card(bob, "Soup").locator(".task-tag-list")).to_have_text(label)
    expect(card(bob, "Soup").locator(".task-tag-list")).to_have_attribute("title", tip)
    # The move dialog: the line says the title, the row and its tooltip too.
    card(bob, "Mine one").locator(".task-title").click(button="right")
    bob.get_by_role("menuitem", name="Move to list…").click()
    dlg = bob.locator(".bulk-list-modal")
    row = dlg.locator('.bulk-list-row[data-list="recipes/todo"]')
    expect(row.locator(".task-tag-list")).to_have_text(label)
    expect(row.locator(".task-tag-list")).to_have_attribute("title", tip)
    expect(row.locator(".bulk-tag-count")).to_have_text(f"shares it with the space {MARKUP}, assigned to you")
    dlg.get_by_role("button", name="New list…").click()
    expect(dlg.locator("#bulk-list-for option[value='group:recipes']")).to_have_text(say.members_see(f"{MARKUP} (recipes)"))
    expect(dlg.locator("#x")).to_have_count(0)
    bob.keyboard.press("Escape")
    # The List field, its line, and its New list….
    modal = open_edit(bob, "Mine two")
    modal.locator("#task-edit-list").select_option("recipes/todo")
    expect(modal.locator("#task-edit-list option:checked")).to_have_text(say.members_see(label))
    expect(modal.locator("#task-edit-list-note")).to_have_text(
        f"The members of the space {MARKUP} will see and change this task. It can’t be made private again.")
    modal.locator("#task-edit-list").select_option(label="New list…")
    expect(bob.locator("#task-new-list-for option[value='group:recipes']")).to_have_text(say.members_see(f"{MARKUP} (recipes)"))
    bob.keyboard.press("Escape")
    bob.keyboard.press("Escape")
    # A new task's line under its title.
    bob.locator("#task-add-btn").click()
    bob.locator("#task-edit-list").select_option("recipes/todo")
    expect(bob.locator("#task-edit-target")).to_have_text(say.adds_to(say.space_sees(MARKUP), label))
    bob.keyboard.press("Escape")
    # The Tasks page: New list…'s For, More, the sidebar, the heading.
    bob.locator(".page-header .page-menu-btn").click()
    expect(bob.locator("#list-new-for option[value='group:recipes']")).to_have_text(say.members_see(f"{MARKUP} (recipes)"))
    expect(bob.locator(".lists-more-item[data-place='list:recipes/todo'] .lists-more-name")).to_have_text(label)
    bob.goto("/tasks?list=recipes/todo")
    expect(bob.locator("h1")).to_contain_text(label)
    # Discuss… on a page of recipes: its line names the space by its title.
    wiki.write(layout.space("recipes", "menu"), "# Menu\n\nSoups.\n")
    bob.goto("/page/recipes/menu")
    bob.locator(".page-header-actions .page-menu-btn").click()
    bob.locator('#page-menu [data-action="discuss"]').click()
    discuss = bob.locator(".task-edit-modal[open]")
    discuss.locator("select[id^=task-edit-list]").select_option("zoo")
    expect(discuss.locator("[id^=task-edit-target]")).to_contain_text(f"(the space {MARKUP})")
    assert bob.locator("#x").count() == 0


@pytest.mark.task_dialog
def test_a_move_to_another_space_asks_the_servers_question(bob, wiki):
    """A task moved to another space is asked first, in the server's words,
    the space's title as text (an owner's free text, here with < " and &):
    from the move dialog, by Save in the edit dialog, and several at once
    one by one. Cancel moves nothing; the yes moves it."""
    assert bob.request.post("/spaces/recipes/title", form={"title": MARKUP}).ok
    new_list(bob, "todo", "")
    new_list(bob, "todo", "group:recipes")
    for title in ("One", "Two", "Three", "Four"):
        new_task(bob, title, "todo")
    where = lambda title: next(t for t in bob.request.get("/api/tasks").json() if t["title"] == title).get("list")
    ask = bob.locator("#task-share-modal")
    said = say.leaving(say.MAIN, space=MARKUP)
    bob.goto("/tasks?list=todo&view=open")
    # The move dialog.
    card(bob, "One").locator(".task-title").click(button="right")
    bob.get_by_role("menuitem", name="Move to list…").click()
    bob.locator('.bulk-list-modal .bulk-list-row[data-list="recipes/todo"]').click()
    expect(ask).to_contain_text(say.loses("carol", say.quoted("One"), say.MAIN, space=MARKUP))
    expect(ask.locator(".modal-label")).to_have_text("Move it to another space?")
    assert bob.locator("#x").count() == 0
    ask.locator("#task-share-cancel").click()
    assert where("One") == "todo"
    card(bob, "One").locator(".task-title").click(button="right")
    bob.get_by_role("menuitem", name="Move to list…").click()
    bob.locator('.bulk-list-modal .bulk-list-row[data-list="recipes/todo"]').click()
    ask.locator("#task-share-confirm").click()
    expect(bob.get_by_text("1 task moved to list")).to_be_visible()
    assert where("One") == "recipes/todo"
    # The edit dialog's List: Save asks.
    modal = open_edit(bob, "Two")
    modal.locator("#task-edit-list").select_option("recipes/todo")
    modal.get_by_role("button", name="Save").click()
    expect(ask).to_contain_text(say.loses("carol", say.quoted("Two"), say.MAIN, space=MARKUP))
    assert bob.locator("#x").count() == 0
    ask.locator("#task-share-confirm").click()
    expect(ask).to_be_hidden()
    for _ in range(50):
        if where("Two") == "recipes/todo":
            break
        bob.wait_for_timeout(100)
    assert where("Two") == "recipes/todo"
    # Two at once: each its own question; Cancel on the second moves neither.
    bob.reload()
    card(bob, "Three").locator(".task-title").click()
    card(bob, "Four").locator(".task-title").click(modifiers=["Control"])
    bob.locator("#task-selbar [data-sel='list']").click()
    bob.locator('.bulk-list-modal .bulk-list-row[data-list="recipes/todo"]').click()
    expect(ask).to_contain_text(said)
    first = ask.locator("#task-share-text").text_content()
    ask.locator("#task-share-confirm").click()
    expect(ask).to_be_visible()
    expect(ask.locator("#task-share-text")).not_to_have_text(first)
    ask.locator("#task-share-cancel").click()
    assert where("Three") == "todo" and where("Four") == "todo"
    bob.locator("#task-selbar [data-sel='list']").click()
    bob.locator('.bulk-list-modal .bulk-list-row[data-list="recipes/todo"]').click()
    expect(ask.locator("#task-share-text")).to_have_text(first)
    ask.locator("#task-share-confirm").click()
    expect(ask.locator("#task-share-text")).not_to_have_text(first)
    ask.locator("#task-share-confirm").click()
    expect(bob.get_by_text("2 tasks moved to list")).to_be_visible()
    assert where("Three") == "recipes/todo" and where("Four") == "recipes/todo"


@pytest.mark.task_dialog
def test_the_edit_dialogs_undo_of_a_move_asks_too(bob, wiki):
    """Undo after a Save that moved a task to another space moves it back,
    which is a move to another space too: asked first, as the move was."""
    new_list(bob, "todo", "")
    new_list(bob, "todo", "group:recipes")
    new_task(bob, "Two", "todo")
    where = lambda: next(t for t in bob.request.get("/api/tasks").json() if t["title"] == "Two").get("list")
    ask = bob.locator("#task-share-modal")
    bob.goto("/tasks?list=todo&view=open")
    modal = open_edit(bob, "Two")
    modal.locator("#task-edit-list").select_option("recipes/todo")
    modal.get_by_role("button", name="Save").click()
    ask.locator("#task-share-confirm").click()
    undo = bob.locator(".task-undo-toast .task-undo-btn")
    undo.click()
    expect(ask).to_contain_text(say.gains(say.quoted("Two"), "everyone and admins", say.MAIN))
    ask.locator("#task-share-confirm").click()
    expect(ask).to_be_hidden()
    for _ in range(50):
        if where() == "todo":
            break
        bob.wait_for_timeout(100)
    assert where() == "todo"


@pytest.mark.task_dialog
def test_a_title_with_a_lock_is_never_drawn_as_one(bob, wiki):
    """bob's shared space titled "🔒 Team" (in its file: from before a
    lock was refused there) and his private one titled "👥
    Mine": By list's sections have no drawn sign but the Inbox's lock,
    the List field, a menu of text alone, says who sees each list, and
    the search dialog's visited views each the sign of what the space is,
    the title's own staying text."""
    new_list(bob, "todo", "group:recipes")
    file = wiki.root / layout.member_list("recipes")
    file.write_text(file.read_text().replace("title = Recipes", "title = 🔒 Team"))
    wait_until(bob, lambda: "🔒 Team" in bob.request.get("/spaces").text())
    assert bob.request.post("/spaces", form={"for": "me", "name": "journal", "title": "👥 Mine"}).ok
    new_list(bob, "own", "private:journal")
    new_task(bob, "Soup", "recipes/todo")
    new_task(bob, "Diary", "private/journal/own")
    new_task(bob, "Stray", "")
    wiki.write(layout.own("bob", "plan"), "# Plan\n")
    bob.goto("/tasks?view=open&group=list")
    lists = open_edit(bob, "Diary").locator("#task-edit-list option")
    expect(lists).to_have_text(["🔒 Inbox", "👥 Mine / own: only you", say.members_see("🔒 Team / todo"), "New list…"])
    bob.keyboard.press("Escape")
    sections = bob.locator(".board-day-label .board-day-fold")
    expect(sections.filter(has_text="Team")).to_have_text("🔒 Team / todo")
    expect(sections.filter(has_text="Mine")).to_have_text("👥 Mine / own")
    expect(sections.locator("svg.ic")).to_have_count(1)
    has_icon(sections.filter(has_text="Inbox"), "private", "Private")
    for url in ("/folder/recipes", "/folder/~/bob/journal", "/folder/~/bob/home", "/folder/main", "/tasks"):
        bob.goto(url)
    bob.keyboard.press("Control+p")
    visited = bob.locator("#modal-page-list .page-list-visited a")
    expect(visited).to_have_text(["The main space", " Private", " 👥 Mine", " 🔒 Team"])
    expect(visited.nth(0).locator("svg")).to_have_count(0)
    has_icon(visited.nth(1), "private")
    has_icon(visited.nth(2), "private", "Private")
    has_icon(visited.nth(3), "people", "Shared")
