"""What only Firefox does. The browser tests run in Chromium; the ones here
run in Firefox, where the two differ in a way a bug hid in."""
import pytest

from test_tasks import press_below_an_open_card


@pytest.fixture(scope="module")
def browser(playwright_driver):
    b = playwright_driver.firefox.launch()
    yield b
    b.close()


def test_a_slow_click_below_an_open_card_moves_no_task(page, wiki):
    # Regression: Firefox drags the card that was pressed, whatever has slid
    # under the pointer since, and drops it there: a slow click on a card,
    # while the open one above closed, moved it ten places down.
    assert press_below_an_open_card(page) == {
        "open while held": True, "moved while held": False, "reorders": [], "titles": True}
