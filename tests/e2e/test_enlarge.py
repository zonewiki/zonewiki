"""A click on an image or a Mermaid diagram, or Enter on it, opens it over the
window, to be zoomed and dragged (js/enlarge.js); the fixtures fail a test on a
JS error or a Content-Security-Policy violation."""

import pytest
from playwright.sync_api import expect

from conftest import LONG_PRESS_MS, PHONE, TOUCH_PHONE, box_of, quick_touch, still, wait_until
from tests import layout

DIAGRAM = "```mermaid\nflowchart LR\n" + "\n".join(
    f"  A{i}[Step number {i}] --> A{i + 1}[Step number {i + 1}]" for i in range(12)) + "\n```\n"


def _svg_file(wiki, name, w, h):
    assets = wiki.root / layout.uploads()
    assets.mkdir(exist_ok=True)
    (assets / name).write_text(f'<svg xmlns="http://www.w3.org/2000/svg" width="{w}" height="{h}">'
                               f'<rect width="{w}" height="{h}" fill="#48a"/></svg>')


def _page(page, wiki, text):
    _svg_file(wiki, "wide.svg", 2400, 1200)
    _svg_file(wiki, "icon.svg", 24, 24)
    wiki.write("main/fig", "# Fig\n\n" + text)
    page.goto("/page/main/fig")
    return page.locator("article.page-content")


def _viewer(page):
    return page.locator("#img-lightbox")


def _shown(page, what):
    """Where the enlarged figure is, its size settled."""
    return box_of(_viewer(page).locator(f".lightbox-stage > {what}"))


def _zoomed_is(page, what, test):
    wait_until(page, lambda: test(_shown(page, what)))


def test_an_image_opens_fitted_and_zooms(page, wiki):
    img = _page(page, wiki, "![Shed plan](/_assets/wide.svg)\n").locator("img")
    expect(img).to_have_accessible_name("Enlarge image: Shed plan")
    img.click()
    viewer = _viewer(page)
    expect(viewer).to_be_visible()
    expect(viewer).to_have_accessible_name("Enlarged image")
    expect(viewer.get_by_role("img", name="Shed plan")).to_be_visible()
    size = page.viewport_size
    fitted = _shown(page, "img")
    assert fitted["x"] >= 0 and fitted["x"] + fitted["width"] <= size["width"]
    assert fitted["y"] >= 0 and fitted["y"] + fitted["height"] <= size["height"]
    assert abs(fitted["width"] - (size["width"] - 32)) < 2          # fills the width
    viewer.get_by_role("button", name="Zoom in").click()
    _zoomed_is(page, "img", lambda b: abs(b["width"] - fitted["width"] * 1.4) < 2)
    viewer.get_by_role("button", name="Zoom out").click()
    _zoomed_is(page, "img", lambda b: abs(b["width"] - fitted["width"]) < 2)
    viewer.get_by_role("button", name="Zoom out").click()            # no smaller than fitted
    _zoomed_is(page, "img", lambda b: abs(b["width"] - fitted["width"]) < 2)
    for key in "++":
        page.keyboard.press(key)
    _zoomed_is(page, "img", lambda b: abs(b["width"] - fitted["width"] * 1.96) < 2)
    viewer.get_by_role("button", name="Fit to the window").click()
    _zoomed_is(page, "img", lambda b: abs(b["width"] - fitted["width"]) < 2)
    page.keyboard.press("+")
    page.keyboard.press("0")
    _zoomed_is(page, "img", lambda b: abs(b["width"] - fitted["width"]) < 2)
    viewer.get_by_role("button", name="Close").click()
    expect(viewer).to_be_hidden()
    expect(img).to_be_focused()


def test_the_wheel_zooms_at_the_pointer_and_a_drag_pans(page, wiki):
    _page(page, wiki, "![Plan](/_assets/wide.svg)\n\n" + "Filler.\n\n" * 80).locator("img").click()
    before = _shown(page, "img")
    at = (before["x"] + before["width"] * .25, before["y"] + before["height"] * .5)
    page.mouse.move(*at)
    page.mouse.wheel(0, -300)
    _zoomed_is(page, "img", lambda b: b["width"] > before["width"] * 1.2)
    zoomed = _shown(page, "img")
    assert abs((at[0] - zoomed["x"]) / zoomed["width"] - .25) < .02   # what was under the pointer still is
    assert page.evaluate("scrollY") == 0
    page.mouse.down()
    page.mouse.move(at[0] + 20, at[1])
    page.mouse.move(at[0] + 60, at[1], steps=3)
    page.mouse.up()
    expect(_viewer(page)).to_be_visible()                              # a drag's click closes nothing
    _zoomed_is(page, "img", lambda b: b["x"] > zoomed["x"] + 30)
    for _ in range(40):
        page.keyboard.press("ArrowLeft")                               # no further than its edge
    _zoomed_is(page, "img", lambda b: abs(b["x"] - 16) < 2)


def test_a_drag_that_ends_on_the_backdrop_keeps_it_open_and_a_click_there_closes(page, wiki):
    _page(page, wiki, "![Plan](/_assets/wide.svg)\n").locator("img").click()
    b = _shown(page, "img")
    page.mouse.move(b["x"] + 50, b["y"] + 20)
    page.mouse.down()
    page.mouse.move(b["x"] + 50, 5, steps=4)
    page.mouse.up()
    expect(_viewer(page)).to_be_visible()
    page.mouse.click(b["x"] + 50, b["y"] + 20)                         # nor does a click on the figure
    expect(_viewer(page)).to_be_visible()
    page.mouse.click(5, 5)
    expect(_viewer(page)).to_be_hidden()


@pytest.mark.parametrize("scheme", ["light", "dark"])
def test_a_diagram_opens_larger_and_the_page_stays_as_it_was(new_page, wiki, scheme):
    page = new_page(color_scheme=scheme)
    article = _page(page, wiki, DIAGRAM)
    diagram = article.locator(".mermaid-diagram")
    svg = diagram.locator("svg")
    expect(svg).to_be_visible()
    still(page)
    was, on_page = article.evaluate("a => a.innerHTML"), box_of(svg)
    look = """s => [...s.querySelectorAll('.node rect, .nodeLabel, .flowchart-link, marker path')]
        .map(e => { const c = getComputedStyle(e);
                    return [c.fill, c.stroke, c.color, c.fontFamily, c.markerEnd, c.lineHeight].join(); })"""
    colours = svg.evaluate(look)
    svg.click()
    viewer = _viewer(page)
    expect(viewer).to_have_accessible_name("Enlarged diagram")
    expect(viewer.locator("svg")).to_contain_text("Step number 12")
    big = _shown(page, "svg")
    assert big["width"] > on_page["width"] * 1.3
    assert big["x"] >= 0 and big["x"] + big["width"] <= page.viewport_size["width"]
    assert viewer.locator("svg").evaluate(look) == colours
    for _ in range(8):
        viewer.get_by_role("button", name="Zoom in").click()
    _zoomed_is(page, "svg", lambda b: b["width"] > big["width"] * 5)
    page.keyboard.press("Escape")
    expect(viewer).to_be_hidden()
    expect(viewer.locator("svg")).to_have_count(0)
    assert article.evaluate("a => a.innerHTML") == was
    assert abs(box_of(svg)["width"] - on_page["width"]) < 1


def test_the_keyboard_opens_and_closes_it(page, wiki):
    article = _page(page, wiki, "![One](/_assets/wide.svg)\n\n" + DIAGRAM + "\n[[tasks:]]\n")
    figures = [(article.locator("img"), "img", "Enter"), (article.locator("img"), "img", " "),
               (article.locator(".mermaid-diagram"), "svg", "Enter")]
    expect(article.locator(".mermaid-diagram svg")).to_be_visible()
    for el, what, key in figures:
        el.focus()
        page.keyboard.press(key)
        expect(_viewer(page).locator(f".lightbox-stage > {what}")).to_be_visible()
        page.keyboard.press("e")                                       # the page's keys wait
        page.keyboard.press("Escape")
        expect(_viewer(page)).to_be_hidden()
        expect(el).to_be_focused()
    assert page.url.endswith("/page/main/fig")
    article.locator("img").focus()
    page.keyboard.press("Tab")
    expect(article.locator(".mermaid-diagram")).to_be_focused()


def test_a_linked_image_and_an_icon_are_left_alone(page, wiki):
    wiki.write("main/there", "# There\n")
    article = _page(page, wiki, "[![linked](/_assets/wide.svg)](/page/main/there)\n\nAn ![icon](/_assets/icon.svg) here, "
                                "![small](/_assets/wide.svg) not.\n")
    expect(article.get_by_alt_text("small")).to_have_class("enlargeable")
    for alt in ("linked", "icon"):
        expect(article.get_by_alt_text(alt)).not_to_have_class("enlargeable")
        assert article.get_by_alt_text(alt).get_attribute("tabindex") is None
    article.get_by_alt_text("icon").click()
    expect(_viewer(page)).to_have_count(0)
    article.get_by_alt_text("linked").click()
    page.wait_for_url("**/page/main/there")


def test_a_link_in_a_diagram_stays_a_link(page, wiki):
    wiki.write("main/there", "# There\n")
    article = _page(page, wiki, '```mermaid\nflowchart LR\n  A[Go there] --> B\n  click A href "/page/main/there"\n```\n')
    article.locator(".mermaid-diagram svg a").first.click()
    page.wait_for_url("**/page/main/there")


@pytest.mark.parametrize("href", ["#far", "/page/main/fig#far"])
def test_a_link_to_a_section_in_an_enlarged_diagram_closes_it(page, wiki, href):
    _page(page, wiki, f'```mermaid\nflowchart LR\n  A[Go far] --> B\n  click A href "{href}"\n```\n\n'
                      + "Filler.\n\n" * 80 + "## Far\n\n" + "Filler.\n\n" * 80)
    page.locator(".mermaid-diagram.enlargeable").focus()
    page.keyboard.press("Enter")
    _viewer(page).locator("svg a").first.click()
    expect(_viewer(page)).to_be_hidden()
    expect(page.locator("article h2")).to_be_in_viewport()
    assert page.url.endswith("/page/main/fig#far")


def test_text_selected_elsewhere_keeps_no_figure_from_opening(page, wiki):
    article = _page(page, wiki, "Alpha beta.\n\n![Plan](/_assets/wide.svg)\n\n" + DIAGRAM)
    figures = (article.locator("img"), article.locator(".mermaid-diagram.enlargeable"))
    expect(figures[1]).to_be_visible()
    for el in figures:
        page.evaluate("getSelection().selectAllChildren(document.querySelector('article p'))")
        assert page.evaluate("getSelection().toString()") == "Alpha beta."
        el.click()
        expect(_viewer(page)).to_be_visible()
        page.keyboard.press("Escape")
        expect(_viewer(page)).to_be_hidden()
    # In a diagram, the click that ends a selection opens nothing.
    figures[1].evaluate("""d => { getSelection().selectAllChildren(d.querySelector('.nodeLabel'));
                                  d.dispatchEvent(new MouseEvent('click', { bubbles: true, detail: 1 })); }""")
    expect(_viewer(page)).to_be_hidden()


def test_keys_that_scroll_leave_the_page_behind_where_it_is(page, wiki):
    _page(page, wiki, "![Plan](/_assets/wide.svg)\n\n" + "Filler.\n\n" * 80).locator("img").click()
    expect(_viewer(page)).to_be_visible()
    page.evaluate("addEventListener('scroll', () => { window.scrolled = true; })")
    for key in ("PageDown", " ", "End"):
        page.keyboard.press(key)
        still(page)
    assert not page.evaluate("window.scrolled")
    zoom_in = _viewer(page).get_by_role("button", name="Zoom in")
    fitted = _shown(page, "img")
    zoom_in.focus()
    page.keyboard.press(" ")                                           # a button's Space is its own
    _zoomed_is(page, "img", lambda b: b["width"] > fitted["width"] * 1.3)


def test_a_double_tap_opens_it_and_leaves_it_open(new_page, wiki):
    page = new_page(**TOUCH_PHONE)
    b = box_of(_page(page, wiki, "![Plan](/_assets/wide.svg)\n\n" + "Filler.\n\n" * 80).locator("img"))
    page.evaluate("addEventListener('click', e => (window.clicks ??= []).push(e.detail), true)")
    for _ in range(2):                                                 # the second lands beside the fitted figure
        page.touchscreen.tap(b["x"] + 100, b["y"] + 10)
    wait_until(page, lambda: page.evaluate("window.clicks") == [1, 2])
    expect(_viewer(page)).to_be_visible()
    page.wait_for_timeout(600)                                         # past a double tap
    page.touchscreen.tap(b["x"] + 100, b["y"] + 10)
    expect(_viewer(page)).to_be_hidden()


def test_the_editors_preview_opens_nothing(page, wiki):
    _svg_file(wiki, "wide.svg", 2400, 1200)
    wiki.write("main/fig", "# Fig\n\n![Plan](/_assets/wide.svg)\n\n" + DIAGRAM)
    page.goto("/edit/main/fig")
    preview = page.locator("#editor-preview")
    expect(preview.locator(".mermaid-diagram svg")).to_be_visible()
    preview.locator(".mermaid-diagram").click()
    preview.locator("img").click()
    expect(_viewer(page)).to_have_count(0)
    expect(preview.locator(".enlargeable")).to_have_count(0)


def test_a_slides_image_opens_and_escape_goes_back_to_the_slide(page, wiki):
    _svg_file(wiki, "wide.svg", 2400, 1200)
    wiki.write("main/deck", "# Deck\n\n![Plan](/_assets/wide.svg)\n\n" + DIAGRAM)
    page.goto("/page/main/deck")
    expect(page.locator("article .mermaid-diagram.enlargeable")).to_have_count(1)
    page.keyboard.press("p")
    overlay = page.locator(".presentation-overlay")
    expect(overlay.locator(".mermaid-diagram svg")).to_have_count(1)
    expect(overlay.locator(".enlargeable, [tabindex]")).to_have_count(0)   # a slide's diagram as it was
    overlay.locator("img").click()
    expect(_viewer(page)).to_be_visible()
    page.keyboard.press("Escape")
    expect(_viewer(page)).to_be_hidden()
    expect(overlay).to_be_visible()


@pytest.mark.task_dialog
def test_a_tasks_notes_and_comments_have_it_too(page, wiki):
    _svg_file(wiki, "wide.svg", 2400, 1200)
    tid = page.request.post("/api/tasks", data={
        "title": "Draw", "description": "![Plan](/_assets/wide.svg)\n\n" + DIAGRAM}).json()["id"]
    page.request.post(f"/api/tasks/{tid}/comments", data={"text": "![Photo](/_assets/wide.svg)"})
    page.goto("/tasks?view=open&group=none")
    card = page.locator(".task-item").filter(has=page.get_by_text("Draw", exact=True))
    card.get_by_role("button", name="Has a description").click()
    for at in (".task-desc img", ".task-desc .mermaid-diagram", ".task-comment-body img"):
        el = card.locator(at)
        expect(el).to_be_visible()
        expect(el).to_have_class("enlargeable" if at.endswith("img") else "mermaid-diagram enlargeable")
        el.focus()
        page.keyboard.press("Enter")
        expect(_viewer(page)).to_be_visible()
        page.keyboard.press("Escape")
        expect(_viewer(page)).to_be_hidden()
        expect(page.locator(".task-edit-modal[open]")).to_have_count(0)    # not the list's Enter
    card.locator(".task-desc img").click()
    expect(_viewer(page)).to_be_visible()
    page.keyboard.press("Escape")
    # In the task's dialog: Escape closes the image alone.
    card.get_by_text("Draw", exact=True).dblclick()
    modal = page.locator(".task-edit-modal[open]")
    modal.locator(".task-comment-body img").click()
    expect(_viewer(page)).to_be_visible()
    page.keyboard.press("Escape")
    expect(_viewer(page)).to_be_hidden()
    expect(modal).to_be_visible()


def _card_with_figures(page, wiki):
    """A card whose notes and comments show figures, its details open."""
    _svg_file(wiki, "wide.svg", 2400, 1200)
    tid = page.request.post("/api/tasks", data={
        "title": "Draw", "description": "![Plan](/_assets/wide.svg)\n\n" + DIAGRAM}).json()["id"]
    page.request.post(f"/api/tasks/{tid}/comments", data={"text": "![Photo](/_assets/wide.svg)"})
    page.goto("/tasks?view=open&group=none")
    card = page.locator(".task-item").filter(has=page.get_by_text("Draw", exact=True))
    card.get_by_role("button", name="Has a description").click()
    expect(card.locator(".task-desc .mermaid-diagram.enlargeable svg")).to_be_visible()
    expect(card.locator("img.enlargeable")).to_have_count(2)
    return card


CARD_FIGURES = (".task-desc img", ".task-desc .mermaid-diagram", ".task-comment-body img")


@pytest.mark.parametrize("touch", [True, False])
def test_a_tap_or_click_on_a_cards_figure_opens_the_viewer_alone(new_page, wiki, touch):
    # On touch a tap on the selected card opens the task's dialog; with the
    # mouse a double click does.
    page = new_page(**(TOUCH_PHONE if touch else {}))
    card = _card_with_figures(page, wiki)
    for at in CARD_FIGURES:
        el = card.locator(at)
        el.tap() if touch else el.dblclick()
        expect(_viewer(page)).to_be_visible()
        expect(page.locator(".task-edit-modal[open]")).to_have_count(0)
        page.keyboard.press("Escape")
        expect(_viewer(page)).to_be_hidden()
        expect(page.locator(".task-edit-modal[open]")).to_have_count(0)
    if touch:                                                          # beside a figure it still does
        card.get_by_text("Draw", exact=True).tap()
        expect(page.locator(".task-edit-modal[open]")).to_be_visible()


@pytest.mark.parametrize("at", CARD_FIGURES)
def test_a_long_press_or_a_swipe_on_a_cards_figure_opens_nothing(new_page, wiki, at):
    page = new_page(**TOUCH_PHONE)
    el = _card_with_figures(page, wiki).locator(at)
    el.scroll_into_view_if_needed()
    still(page)
    b = box_of(el)
    x, y = b["x"] + b["width"] / 2, b["y"] + b["height"] / 2
    cdp = page.context.new_cdp_session(page)

    def finger(kind, *at):
        cdp.send("Input.dispatchTouchEvent", {"type": kind, "touchPoints": [{"x": px, "y": y} for px in at]})
    page.evaluate("addEventListener('touchend', e => (window.ends ??= []).push(e.defaultPrevented))")
    quick_touch(page, cdp, (x, y), (x - 15, y))                        # a swipe, let go short of its action
    finger("touchMove", x - 40)
    finger("touchEnd")
    wait_until(page, lambda: page.evaluate("window.ends") == [True])
    finger("touchStart", x)
    page.wait_for_timeout(LONG_PRESS_MS + 300)
    finger("touchEnd")
    expect(page.locator(".tasks-app")).to_contain_class("tasks-selecting")   # selection mode, as anywhere on a card
    expect(page.locator("#img-lightbox[open], .task-edit-modal[open]")).to_have_count(0)
    # There a tap drops the card, or adds it.
    el.tap()
    expect(page.locator("#img-lightbox[open], .task-edit-modal[open]")).to_have_count(0)


def test_a_diagram_in_a_task_with_a_form_posts_nothing_enlarged(page, wiki):
    # The copy is the cleaned nodes, and the stage is rendered text to js/forms.js.
    article = _page(page, wiki, "```mermaid\nflowchart LR\n"
                                "  A[\"<form method='post' action='/delete/main/fig'><button>Go</button></form>x\"] --> B\n```\n")
    article.locator(".mermaid-diagram svg").click()
    stage = _viewer(page).locator(".lightbox-stage[data-rendered]")
    expect(stage.locator("svg")).to_be_visible()
    expect(stage.locator("form, button, input, [action]")).to_have_count(0)


def test_a_pinch_zooms_on_a_phone(new_page, wiki):
    page = new_page(**TOUCH_PHONE)
    _page(page, wiki, DIAGRAM)
    diagram = page.locator(".mermaid-diagram.enlargeable")
    expect(diagram).to_be_visible()
    diagram.tap()
    expect(_viewer(page)).to_be_visible()
    before = _shown(page, "svg")
    w, h = page.viewport_size["width"], page.viewport_size["height"]
    cdp = page.context.new_cdp_session(page)

    def touch(kind, *points):
        cdp.send("Input.dispatchTouchEvent", {
            "type": kind, "touchPoints": [{"x": x, "y": y, "id": i} for i, (x, y) in enumerate(points)]})
        page.wait_for_timeout(30)                                      # a finger's pace: no flick, which eats the next tap
    touch("touchStart", (w / 2 - 20, h / 2), (w / 2 + 20, h / 2))
    for d in (40, 60, 80):
        touch("touchMove", (w / 2 - d, h / 2), (w / 2 + d, h / 2))
    touch("touchEnd")
    _zoomed_is(page, "svg", lambda b: b["width"] > before["width"] * 3)
    expect(_viewer(page)).to_be_visible()
    assert page.evaluate("visualViewport.scale") == 1                  # the page isn't zoomed
    x = _shown(page, "svg")["x"]
    touch("touchStart", (w / 2, h / 2))
    for d in (20, 40, 60):
        touch("touchMove", (w / 2 + d, h / 2))
    touch("touchEnd")
    _zoomed_is(page, "svg", lambda b: b["x"] > x + 30)
    for b in _viewer(page).get_by_role("button").all():               # the buttons are on the screen
        box = box_of(b)
        assert 0 <= box["x"] and box["x"] + box["width"] <= w and box["height"] >= 40
    _viewer(page).get_by_role("button", name="Close").tap()
    expect(_viewer(page)).to_be_hidden()


def test_a_turned_phone_fits_it_again(new_page, wiki):
    page = new_page(viewport=PHONE)
    img = _page(page, wiki, "![Plan](/_assets/wide.svg)\n").locator("img")
    img.click()
    narrow = _shown(page, "img")
    page.set_viewport_size({"width": PHONE["height"], "height": PHONE["width"]})
    _zoomed_is(page, "img", lambda b: b["width"] > narrow["width"] * 1.3)
    b = _shown(page, "img")
    assert b["x"] >= 0 and b["x"] + b["width"] <= PHONE["height"]


def test_paper_has_the_page_not_the_enlarged_figure(page, wiki):
    article = _page(page, wiki, "Some text.\n\n" + DIAGRAM)
    article.locator(".mermaid-diagram svg").click()
    expect(_viewer(page)).to_be_visible()
    page.emulate_media(media="print")
    expect(_viewer(page)).to_be_hidden()
    expect(article.locator(".mermaid-diagram svg")).to_be_visible()
