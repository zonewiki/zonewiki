"""What only Firefox does. The browser tests run in Chromium; the ones here
run in Firefox, where the two differ in a way a bug hid in."""
import pytest

from test_page_user import alices, reloaded_form_is_saved  # noqa: F401 (a fixture)
from test_tasks import press_below_an_open_card
from test_undo_mine import undo_mine_core
from test_visual_editor import LIST_PAGE, visual_uploads_open, visual_uploads_text


@pytest.fixture(scope="module")
def browser(firefox_browser):
    return firefox_browser


def test_a_slow_click_below_an_open_card_moves_no_task(page, wiki):
    # Regression: Firefox drags the card that was pressed, whatever has slid
    # under the pointer since, and drops it there: a slow click on a card,
    # while the open one above closed, moved it ten places down.
    assert press_below_an_open_card(page) == {
        "open while held": True, "moved while held": False, "reorders": [], "titles": True}


def test_text_typed_on_a_clicked_task_list_goes_before_it(page, wiki):
    # Regression: a click on a task list's box selects it, and a letter
    # typed then replaced the whole box.
    box = visual_uploads_open(page, wiki, "main/shop", LIST_PAGE)
    box.locator(".zv-block", has_text="[[tasks:").click()
    page.keyboard.type("milk")
    head, rest = LIST_PAGE.split("[[tasks:", 1)
    assert visual_uploads_text(page) == head + "milk\n\n[[tasks:" + rest


def test_undo_takes_back_my_typing_not_their_change(page, wiki):
    # Firefox, too, sends a beforeinput for Ctrl+Z, and runs its own undo
    # for execCommand('undo') with only an input after it.
    undo_mine_core(page, wiki, "above")


def test_a_refused_form_is_saved_by_a_reload_once_its_user_is_back(alices, wiki):  # noqa: F811
    # Firefox makes a form's data and sends it again on a reload by code of its own.
    reloaded_form_is_saved(alices, wiki)
