"""Every write of the page scripts (writes.py) under the same four faults.
Refused, or without an answer: the page says so, keeps what was typed and can
do the write again. Refused, or taken, once its dialog is closed and another
is open: that one stays as it is."""

import re
from urllib.parse import urlsplit

import pytest
from playwright.sync_api import expect

from conftest import WAIT_MS, more_menu, settle, wait_until
from editor_driver import MarkdownField
from test_task_inbox import alice, task  # noqa: F401 (the fixture)
from writes import WRITES, button

REFUSAL = "Not now"
FAULTS = {
    "refused": lambda route: route.fulfill(status=409, json={"error": REFUSAL}),
    "no answer": lambda route: route.abort(),
}


def runs(faults, writes=WRITES):
    """A test's runs, a row under a fault each; a known bug has to fail."""
    return pytest.mark.parametrize("write, fault", [
        pytest.param(w, fault, id=f"{w.name}, {fault}",
                     marks=[pytest.mark.xfail(reason=w.bugs[fault], raises=AssertionError, strict=True)] if fault in w.bugs else [])
        for w in writes for fault in faults])


def patience(write, fault):
    """How long the page's words are waited for: not long where they are
    known not to come."""
    return 2000 if fault in write.bugs else WAIT_MS


# What the open dialog holds: its fields, the errors it shows, and where the
# focus is. Not the notices, which are put into it.
HOLDS_JS = """() => {
  const dialog = [...document.querySelectorAll('dialog[open]')].at(-1);
  if (!dialog) return null;
  return {
    fields: [...dialog.querySelectorAll('input, select, textarea, [contenteditable=true]')]
      .map(f => [f.id, f.type === 'checkbox' || f.type === 'radio' ? f.checked : f.value ?? f.textContent]),
    errors: [...dialog.querySelectorAll('[role=alert], .rename-error')].filter(e => !e.hidden).map(e => e.textContent),
    focus: document.activeElement.id,
  };
}"""


def held_write(page, write):
    """The requests of this write, held back; reading the same address goes
    on as ever."""
    held = []
    path = re.escape(write.to or write.route).replace(r"\*", "[^?]*")
    page.route(re.compile(rf"^[^/]+//[^/]+{path}(\?|$)"),
               lambda route: route.fallback() if route.request.method == "GET" else held.append(route))
    return held


def started(page, wiki, write):
    """The write one press away: what the browser's own boxes say from then
    on (each is agreed to), and its requests, held back."""
    if write.page:
        wiki.write("main/shopping", write.page)
    boxes = []
    page.on("dialog", lambda box: (boxes.append(box.message), box.accept()))
    write.ready(page)
    return boxes, held_write(page, write)


def heard(page, write, fault, words, boxes, said):
    """The words are there: in said, or in a box where the write says it so."""
    if write.alert:
        wait_until(page, lambda: any(words in text for text in boxes), settled=False)
    else:
        expect(said).to_be_visible(timeout=patience(write, fault))


def pressed(page, write, held):
    """The write made: its requests, which wait for their answer."""
    write.press(page)
    wait_until(page, lambda: len(held) == write.sends, settled=False)
    sent = held[:]
    held.clear()
    return sent


def nothing_said_done(page, but=None, undo=False):
    """No notice (but those with these words) and no Undo: a write that has
    no answer yet, or failed, isn't said as done. undo: the one Undo that
    was refused, there again, on a notice of its own or with these words.
    Looked at once: an expect() waits until a wrong one has gone by itself."""
    said = page.locator(".raw-toast").all_inner_texts()
    assert not [t for t in said if not (but and but in t or undo and "Undo" in t)], said
    assert page.get_by_role("button", name="Undo", exact=True).count() == undo


@runs(FAULTS)
@pytest.mark.task_dialog
def test_a_write_that_fails_says_so_and_can_be_made_again(alice, wiki, write, fault):  # noqa: F811
    boxes, held = started(alice, wiki, write)
    sent = pressed(alice, write, held)
    nothing_said_done(alice)
    for route in sent:
        FAULTS[fault](route)
    words = REFUSAL if fault == "refused" else write.lost
    said = alice.get_by_text(words).first
    heard(alice, write, fault, words, boxes, said)
    settle(alice)
    # With a dialog open, said in it: beside it, the words are under its backdrop.
    assert write.alert or said.evaluate("e => !document.querySelector('dialog[open]') || !!e.closest('dialog[open]')")
    if write.typed is not None:
        field = write.field(alice)
        if isinstance(field, MarkdownField):
            field.expect_text(write.typed)
        else:
            expect(field).to_be_visible()
            expect(field).to_have_value(write.typed)
    nothing_said_done(alice, but=words, undo=write.undo)

    again = pressed(alice, write, held)
    for route in again:
        route.continue_()
    assert all(route.request.response().status < 400 for route in again)   # a form's route answers with a redirect


@runs(["refused late", "taken late"], [w for w in WRITES if w.other])
@pytest.mark.task_dialog
def test_a_late_answer_leaves_the_next_dialog_alone(alice, wiki, write, fault):  # noqa: F811
    boxes, held = started(alice, wiki, write)
    sent = pressed(alice, write, held)
    nothing_said_done(alice)
    if alice.locator("dialog[open]").count():
        cancel = alice.locator("dialog[open]").get_by_role("button", name="Cancel", exact=True)
        cancel.last.click() if cancel.count() else alice.keyboard.press("Escape")
    expect(alice.locator("dialog[open]")).to_have_count(0)
    write.other(alice)
    before = alice.evaluate(HOLDS_JS)
    assert before and before["fields"]
    if fault == "refused late":
        for route in sent:
            FAULTS["refused"](route)
        heard(alice, write, fault, REFUSAL, boxes, alice.locator(".raw-toast", has_text=REFUSAL))
    else:
        for route in sent:
            route.continue_()
        assert all(route.request.response().status < 400 for route in sent)
        if write.taken:
            expect(alice.get_by_text(write.taken)).to_be_visible(timeout=patience(write, fault))
    settle(alice)
    assert alice.evaluate(HOLDS_JS) == before
    if write.then:
        alice.unroute_all()   # no longer held back
        sends = []
        alice.on("request", lambda r: sends.append((urlsplit(r.url).path, r.post_data)) if r.method == "POST" else None)
        with alice.expect_navigation():
            button("Save")(alice)
        assert tuple(sends) == write.then


@pytest.mark.parametrize("leave", ["Cancel", "Back"])
def test_a_list_made_after_its_dialog_was_left_takes_no_task(alice, wiki, leave):  # noqa: F811
    """Cancel, or Back to the lists, while New list… is out: the list is
    made, and the task stays where it was."""
    write = next(w for w in WRITES if w.name == "a new list")
    _, held = started(alice, wiki, write)
    [route] = pressed(alice, write, held)
    dialog = alice.locator("dialog[open]")
    dialog.get_by_role("button", name="Back").click()
    if leave == "Cancel":
        dialog.get_by_role("button", name="Cancel").click()
    route.continue_()
    expect(alice.get_by_text(write.taken)).to_be_visible()
    settle(alice)
    assert task(alice, "First")["list"] == "team"


def test_a_note_cancelled_while_it_is_made_stays_on_the_page(alice, wiki):  # noqa: F811
    """The note is made, and said; its editor doesn't open."""
    write = next(w for w in WRITES if w.name == "a new note")
    _, held = started(alice, wiki, write)
    [route] = pressed(alice, write, held)
    alice.locator("#new-note-cancel").click()
    was = alice.url
    route.continue_()
    expect(alice.get_by_text(write.taken)).to_be_visible()
    settle(alice)
    assert alice.url == was


@pytest.mark.xfail(reason="the save sends the settings’ text as the page was loaded, and the route doesn’t answer the new one",
                   raises=AssertionError, strict=True)
def test_my_tasks_settings_are_saved_after_a_late_save(alice):  # noqa: F811
    """The dialog open by the time another save of it is answered can save
    too, as a list's settings can."""
    def choose(field, value):
        more_menu(alice)
        alice.get_by_role("menuitem", name="List settings…").click()
        dialog.locator(f"[name={field}]").select_option(value)

    alice.goto("/tasks?list=mine")
    dialog, held = alice.locator("#task-settings-modal"), []
    choose("view", "open")
    alice.route("**/api/tasks/settings", lambda route: route.continue_() if held else held.append(route))   # the first waits
    button("Save")(alice)
    wait_until(alice, lambda: held, settled=False)
    button("Cancel")(alice)
    choose("group", "none")
    held[0].continue_()
    expect(alice.get_by_text("The settings are saved: reload the page to see them.")).to_be_visible()
    with alice.expect_response("**/api/tasks/settings") as answer:
        button("Save")(alice)
    assert answer.value.ok
