"""Math (KaTeX) and Mermaid diagrams, rendered in the browser from the
vendored copies (js/figures.js); the fixtures fail a test on a request to
another host or a Content-Security-Policy violation."""

import re

import pytest
from playwright.sync_api import expect

from editor_driver import page_editor

FIGURES = """# Figures

Euler: $e^{i\\pi} + 1 = 0$, and it costs $5 or $10.

$$
\\int_0^1 x^2\\,dx = \\frac{1}{3}
$$

```math
a^2 + b^2 = c^2
```

```mermaid
flowchart LR
  Write --> Commit --> Search
```

```python
print("still highlighted")
```
"""


def test_math_and_diagrams_render(page, wiki):
    wiki.write("main/figures", FIGURES)
    page.goto("/page/main/figures")
    article = page.locator("article.page-content")
    expect(article.locator(".math-inline .katex")).to_have_count(1)
    expect(article.locator(".math-display .katex-display")).to_have_count(2)   # $$ and ```math
    expect(article.locator(".math-inline").first).to_have_attribute("data-tex", "e^{i\\pi} + 1 = 0")
    expect(article).to_contain_text("it costs $5 or $10.")                    # prices stay text
    svg = article.locator(".mermaid-diagram svg")
    expect(svg).to_have_count(1)
    expect(svg).to_contain_text("Commit")
    expect(article.locator("code.language-mermaid")).to_have_count(0)
    expect(article.locator("pre code.language-python.hljs")).to_have_count(1)
    # KaTeX's fonts come from the vendored copy.
    assert page.evaluate("document.fonts.check('16px KaTeX_Main')")


def test_a_page_without_figures_loads_neither_library(page, wiki):
    wiki.write("main/plain", "# Plain\n\nJust text, $5 and $6.\n\n```js\nlet a = 1;\n```\n")
    loaded = []
    page.on("request", lambda r: loaded.append(r.url) if "/vendor/katex/" in r.url or "/vendor/mermaid/" in r.url else None)
    page.goto("/page/main/plain")
    expect(page.locator("pre code.hljs")).to_have_count(1)
    page.wait_for_load_state("networkidle")
    assert loaded == []


def test_a_broken_diagram_keeps_its_source(page, wiki):
    wiki.write("main/broken", "# Broken\n\n```mermaid\nflowchart LR\n  A --> \n  ((\n```\n\n$\\frac{1}{$\n")
    page.goto("/page/main/broken")
    article = page.locator("article.page-content")
    expect(article.locator(".mermaid-error")).to_contain_text("Diagram:")
    expect(article.locator("pre code.language-mermaid")).to_contain_text("flowchart LR")
    # KaTeX shows bad TeX as it is, in its error colour.
    expect(article.locator(".math .katex-error")).to_have_count(1)


def test_editor_preview_renders_figures(page, wiki):
    page.goto("/edit/main/preview-figures")
    page.keyboard.press("Control+End")
    page.keyboard.type("Area $\\pi r^2$\n\n```mermaid\nflowchart TD\n  A --> B\n```\n")
    preview = page.locator("#editor-preview")
    expect(preview.locator(".math-inline .katex")).to_have_count(1)
    expect(preview.locator(".mermaid-diagram svg")).to_have_count(1)


def test_task_notes_render_math(page, wiki):
    page.request.post("/api/tasks", data={"title": "Sums", "description": "Total: $\\sum x_i$"})
    page.goto("/tasks?view=open&group=none")
    desc = page.locator(".task-item").filter(has=page.get_by_text("Sums", exact=True)).locator(".task-desc")
    expect(desc.locator(".math-inline .katex")).to_have_count(1)


def test_presentation_shows_figures(page, wiki):
    wiki.write("main/deck", "# Deck\n\n## Formula\n\n$$\nE = mc^2\n$$\n\n## Flow\n\n```mermaid\nflowchart LR\n  A --> B\n```\n")
    page.goto("/page/main/deck")
    expect(page.locator("article .mermaid-diagram svg")).to_have_count(1)
    page.keyboard.press("p")
    overlay = page.locator(".presentation-overlay")
    expect(overlay).to_be_visible()
    page.keyboard.press("ArrowRight")
    expect(overlay.locator(".katex-display")).to_be_visible()
    page.keyboard.press("ArrowRight")
    expect(overlay.locator(".mermaid-diagram svg")).to_be_visible()


MATH_BOXES = "# Boxes\n\n- [ ] first\n\n$$\n- [ ] not a box\n## not a heading\n$$\n\n- [ ] second\n"


def test_display_math_is_no_checkbox_or_heading(page, wiki):
    # The preview's checkboxes and the page's agree with the source: a box
    # inside $$ is none, so the second box ticks "second".
    wiki.write("main/boxes", MATH_BOXES)
    page.goto("/edit/main/boxes")
    boxes = page.locator("#editor-preview .task-list-item-checkbox")
    expect(boxes).to_have_count(2)
    boxes.nth(1).click()
    ticked = re.escape(MATH_BOXES).replace(re.escape("- [ ] second"), re.escape("- [x] second") + " <!--d:[^>]*-->")
    page_editor(page).expect_text(re.compile("^" + ticked + "$"))   # its stamp: when it was ticked
    # The page view's (the server counts them).
    wiki.write("main/boxes2", MATH_BOXES)
    page.goto("/page/main/boxes2")
    expect(page.locator(".page-content h2")).to_have_count(0)
    box = page.locator(".page-content .task-list-item-checkbox").nth(1)
    box.click()
    expect(box).to_be_checked()
    page.wait_for_load_state("networkidle")
    assert wiki.read("main/boxes2").startswith(MATH_BOXES.replace("- [ ] second", "- [x] second").rstrip("\n"))


@pytest.mark.parametrize("before, drawn", [
    ("# Doc\n\nIntro\n\n$$\na\n\nb\n$$\n\n```mermaid\nflowchart LR\n  A --> B\n```\n\n", ".mermaid-diagram svg"),
    ("---\ntldr: Short\ntags: [x]\n---\n\n# Doc\n\n", ".page-frontmatter"),    # shown as one element
    ("---\nchat: false\n---\n\n# Doc\n\n> [!NOTE]\n> Look\n\n", ".markdown-alert"),    # its frontmatter not shown
], ids=["math and a diagram", "frontmatter", "a callout"])
def test_preview_marks_the_carets_block(page, wiki, before, drawn):
    text = before + "After para\n\nLast\n"
    wiki.write("main/doc", text)
    page.goto("/edit/main/doc")
    preview = page.locator("#editor-preview")
    expect(preview.locator(drawn)).to_have_count(1)
    page_editor(page).select(text.index("After para"), focus=True)
    page.evaluate("document.dispatchEvent(new Event('selectionchange'))")
    expect(preview.locator(".preview-hl")).to_have_text("After para")


def test_math_in_the_side_toc(new_page, wiki):
    wiki.write("main/toc", "# Toc\n\n## Energy $E=mc^2$\n\ntext\n\n## Two\n\ntext\n\n## Three\n\ntext\n")
    page = new_page(viewport={"width": 1600, "height": 900})
    page.goto("/page/main/toc")
    expect(page.locator(".rail-toc .math .katex")).to_have_count(1)
    expect(page.locator("article h2 .katex")).to_have_count(1)


def test_a_section_link_stays_in_view_as_figures_render(page, wiki):
    filler = "Some text that fills the page.\n\n" * 6
    wiki.write("main/long", "# Long\n\n```mermaid\nflowchart TD\n  A --> B --> C --> D --> E\n```\n\n$$\n\\sum_{i=1}^n \\frac{1}{i^2}\n$$\n\n"
               + filler + "## Target\n\n" + filler * 6)
    page.goto("/page/main/long#target")
    expect(page.locator("article .mermaid-diagram svg")).to_have_count(1)
    expect(page.locator("article .katex-display")).to_have_count(1)
    top = page.locator("#target").evaluate("h => h.getBoundingClientRect().top")
    assert -1 < top < 200, top                 # the window scrolls by whole pixels, the text has fractions


def test_task_comments_render_math(page, wiki):
    tid = page.request.post("/api/tasks", data={"title": "Proof"}).json()["id"]
    page.request.post(f"/api/tasks/{tid}/comments", data={"text": "since $a^2 \\ge 0$"})
    page.goto("/tasks?view=open&group=none")
    card = page.locator(".task-item").filter(has=page.get_by_text("Proof", exact=True))
    expect(card.locator(".task-card-comments .katex")).to_have_count(1)


def test_a_diagram_makes_no_form(page, wiki):
    # Mermaid's labels are HTML that strict cleans with DOMPurify's defaults,
    # which keep form controls: a form in a label posted to Zonewiki as the
    # reader with one click. A diagram's own %%{init}%% can't put them back,
    # and its labels keep the HTML they may have (bold, line breaks).
    wiki.write("main/victim", "# Victim\n\nkeep me\n")
    wiki.write("main/flow", "# Flow\n\n```mermaid\n"
               '%%{init: {"dompurifyConfig": {"ADD_TAGS": ["form", "button"]}, "securityLevel": "loose"}}%%\n'
               "flowchart TD\n"
               "  A[\"<form method='post' action='/delete/main/victim'><button id='go'>Approve</button></form>\"]"
               " --> B[\"<b>bold</b><br>two <input name='x' formaction='/delete/main/victim'>"
               " <span id='tasks-app' name='n'>s</span>\"]\n"
               "  B -- \"<button id='go2'>edge</button>\" --> C[\"<iframe srcdoc='x'></iframe>c\"]\n"
               "```\n")
    page.goto("/page/main/flow")
    svg = page.locator("article.page-content .mermaid-diagram svg")
    expect(svg).to_have_count(1)
    expect(svg).to_contain_text("Approve")
    expect(svg.locator("b")).to_have_text("bold")
    expect(svg.locator("form, input, button, iframe, [action], [formaction], [srcdoc]")).to_have_count(0)
    expect(page.locator("#go, #go2, #tasks-app, [name='n']")).to_have_count(0)
    assert (wiki.root / "main/victim.md").exists()


CHART = "# Chart\n\n```mermaid\ngraph LR\n  A[Seeds] --> B[Bed]\n```\n"


def expect_node_colours(page, on_paper=False):
    """The chart's first node has the look's colours, as the screen is or as on paper."""
    ground, frame = page.evaluate("""paper => {
        const probe = document.body.appendChild(document.createElement('i'));
        if (paper) probe.className = 'on-paper';
        const colours = ['--btn-bg', '--accent'].map(name => {
            probe.style.color = `var(${name})`;
            return getComputedStyle(probe).color; });
        probe.remove();
        return colours; }""", on_paper)
    node = page.locator(".mermaid-diagram .node rect").first
    expect(node).to_have_css("fill", ground)
    expect(node).to_have_css("stroke", frame)
    return ground


@pytest.mark.parametrize("scheme", ["light", "dark"])
def test_a_diagram_has_the_sheets_colours(new_page, wiki, scheme):
    wiki.write("main/chart", CHART)
    page = new_page(color_scheme=scheme)
    page.goto("/page/main/chart")
    expect_node_colours(page)


def test_diagrams_follow_the_systems_scheme(page, wiki):
    # The system turns dark in the evening while the page is open, and light again.
    wiki.write("main/chart", CHART)
    page.goto("/page/main/chart")
    light = expect_node_colours(page)
    page.emulate_media(color_scheme="dark")
    dark = expect_node_colours(page)
    page.emulate_media(color_scheme="light")
    assert expect_node_colours(page) == light != dark


def test_print_draws_light_diagrams_on_a_dark_screen(new_page, wiki):
    wiki.write("main/chart", CHART)
    page = new_page(color_scheme="dark")
    page.goto("/page/main/chart")
    dark = expect_node_colours(page)
    page.evaluate("window.print = () => { window.printed = true; }")
    page.locator(".page-menu-btn").click()
    page.get_by_role("menuitem", name="Print…").click()
    page.wait_for_function("window.printed")
    assert expect_node_colours(page, on_paper=True) != dark
    page.evaluate("window.dispatchEvent(new Event('afterprint'))")
    assert expect_node_colours(page) == dark
