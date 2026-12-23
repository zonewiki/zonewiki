"""The signs the stylesheet draws beside a text, as masks: who sees the page
a link goes to, an image not loaded, tldr's caret."""
import re

import pytest
from playwright.sync_api import expect

from conftest import box_of
from tests import layout
from tests import settings

SIGNS = layout.space("dev", "signs")
TEXT = f"""---
tags: [garden]
tldr: What the garden needs.
---
# Garden

A plain [[/main/open|open]] link, [[/{layout.own("alice", "diary")}|diary]], [[/{layout.space("ops", "rota")}|rota]],
[[/main/idea|idea]] and ![a cat](https://elsewhere.example/cat.png) in one text.
"""
LINKS = {"diary": ("::after", "lock", "Private page"), "rota": ("::after", "people", "A space's page"),
         "idea": ("::after", "everyone", "Shared page"), "a cat": ("::before", "image", "Image")}


@pytest.fixture()
def css_signs_page(new_page, wiki, monkeypatch):
    """open(**options): the page with every sign, seen by alice, who is in dev and ops."""
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    monkeypatch.setattr(settings, "USER_SETTINGS", {"alice": {"groups": "dev, ops"}})
    wiki.write("main/open", "# Open\n")
    wiki.write(layout.own("alice", "diary"), "# Diary\n")
    wiki.write(layout.space("ops", "rota"), "# Rota\n")
    wiki.write(SIGNS, TEXT)

    def open_page(path=f"/page/{SIGNS}", **options):
        page = new_page(**options)
        page.request.post("/login", form={"username": "alice", "password": "pw"})
        page.goto(path)
        return page
    return open_page


def css_signs_drawn(link, pseudo):
    """How the sign is drawn: its mask and the drawing of each --sign-… it may be, its ground, ink and size."""
    return link.evaluate("""(e, pseudo) => {
      const s = getComputedStyle(e, pseudo), root = getComputedStyle(document.documentElement);
      const plain = v => v.replace(/\\\\?["']/g, '').replace(/\\s+/g, ' ').trim();
      const name = ['lock', 'people', 'everyone', 'image', 'caret', 'edit']
        .filter(n => plain(root.getPropertyValue('--sign-' + n)) === plain(s.maskImage));
      return { name: name.join(), ground: s.backgroundImage.match(/^linear-gradient\\((rgb.*\\)), \\1\\)$/)?.[1] ?? s.backgroundColor, ink: getComputedStyle(e).color, content: s.content,
               display: s.display,
               size: parseFloat(s.display === 'inline' ? s.paddingLeft : s.width)
                 / parseFloat(getComputedStyle(e).fontSize), print: s.printColorAdjust };
    }""", pseudo)


def css_signs_check(root):
    for text, (pseudo, name, _) in LINKS.items():
        link = root.locator("a", has_text=re.compile(f"^{text}$"))
        expect(link).to_have_count(1)
        sign = css_signs_drawn(link, pseudo)
        assert sign["name"] == name, (text, sign)
        assert sign["ground"] == sign["ink"], (text, sign)
        assert sign["size"] == pytest.approx(.875, abs=.01) and sign["print"] == "exact", (text, sign)
    plain = root.locator("a", has_text=re.compile("^open$"))
    assert css_signs_drawn(plain, "::after")["content"] == css_signs_drawn(plain, "::before")["content"] == "none"


@pytest.mark.parametrize("scheme", ["light", "dark"])
def test_a_links_mark_is_the_drawing_of_who_sees_its_page(css_signs_page, scheme):
    page = css_signs_page(color_scheme=scheme)
    css_signs_check(page.locator("article.page-content"))
    page.emulate_media(media="print")
    css_signs_check(page.locator("article.page-content"))
    for text, (pseudo, *_) in LINKS.items():      # the ground within the mask, else a PDF has a hairline at the sign's edge
        link = page.locator("article.page-content a", has_text=re.compile(f"^{text}$"))
        assert link.evaluate("""(e, pseudo) => { const s = getComputedStyle(e, pseudo);
          return s.display === 'inline' ? parseFloat(s.maskSize) - parseFloat(s.backgroundSize)
            : s.backgroundClip === 'padding-box' && s.maskOrigin === 'border-box' && 2 * parseFloat(s.borderTopWidth); }""", pseudo) == 2, text


def test_the_editors_preview_has_a_links_mark_too(css_signs_page):
    css_signs_check(css_signs_page(f"/edit/{SIGNS}").locator("#editor-preview"))


def test_a_sign_shows_in_forced_colours(css_signs_page):
    page = css_signs_page()
    page.emulate_media(forced_colors="active")
    system = page.evaluate("""() => ['LinkText', 'CanvasText'].map(c => {
      const e = document.body.appendChild(document.createElement('i')); e.style.color = c;
      const seen = getComputedStyle(e).color; e.remove(); return seen; })""")
    for text, (pseudo, name, _) in LINKS.items():
        sign = css_signs_drawn(page.locator("article.page-content a", has_text=re.compile(f"^{text}$")), pseudo)
        assert (sign["name"], sign["ground"]) == (name, system[0]), text
    assert css_signs_drawn(page.locator(".tldr-label"), "::before")["ground"] == system[1]
    # Painted too: a browser lays a plate behind inline text there, over the ground.
    drawn = {text: page.locator("article.page-content a", has_text=re.compile(f"^{text}$")).screenshot() for text in LINKS}
    page.evaluate("""() => { const none = new CSSStyleSheet();
      none.replaceSync('.page-content a::before, .page-content a::after { background: none !important; }');
      document.adoptedStyleSheets = [none]; }""")
    for text, before in drawn.items():
        assert page.locator("article.page-content a", has_text=re.compile(f"^{text}$")).screenshot() != before, text


@pytest.mark.parametrize("scheme", ["light", "dark"])
def test_a_sections_pencil_is_the_icon(new_page, wiki, scheme):
    """Drawn in the link's colour at a small icon's size; its name, title and
    Enter are the link's."""
    wiki.write("main/parts", "# Parts\n\n## First\n\nText.\n")
    page = new_page(color_scheme=scheme)
    page.goto("/page/main/parts")
    pencil = page.locator(".section-edit-btn")
    drawn = css_signs_drawn(pencil, "::before")
    assert (drawn["name"], drawn["ground"]) == ("edit", drawn["ink"])
    expect(pencil).to_have_css("font-size", "0px")      # the character isn't drawn beside it
    assert pencil.evaluate("e => getComputedStyle(e, '::before').width") == "14px"
    expect(pencil).to_have_attribute("title", "Edit section")
    expect(pencil).to_have_accessible_name("✎")
    page.emulate_media(forced_colors="active")
    assert css_signs_drawn(pencil, "::before")["ground"] == css_signs_drawn(pencil, "::before")["ink"]
    pencil.focus()
    page.keyboard.press("Enter")
    page.wait_for_url("**/edit/main/parts?section=1*")


def test_a_sign_is_read_in_words(css_signs_page):
    page = css_signs_page()
    tree = page.context.new_cdp_session(page).send("Accessibility.getFullAXTree")["nodes"]
    names = [n["name"]["value"] for n in tree if n.get("role", {}).get("value") == "link"]
    for text, (pseudo, _, words) in LINKS.items():
        said = [n for n in names if text in n]
        assert len(said) == 1 and words in said[0], (text, said)
    assert "tldr" in [n["name"]["value"] for n in tree if n.get("role", {}).get("value") == "checkbox"]


def test_a_sign_makes_its_line_no_higher(css_signs_page):
    for width in (1280, 390):      # the text at 18px and at 16px
        text = css_signs_page(viewport={"width": width, "height": 900}).locator("article.page-content p", has_text="A plain")
        text.evaluate("p => { p.style.whiteSpace = 'nowrap'; }")      # the same line with and without
        before = box_of(text)["height"]
        text.evaluate("p => p.querySelectorAll('a').forEach(a => { a.className = ''; })")
        assert before == pytest.approx(box_of(text)["height"], abs=.1), width


def test_a_comma_stays_on_its_marks_line(css_signs_page):
    text = css_signs_page().locator("article.page-content p", has_text="A plain")
    apart = text.evaluate("""(p, names) => names.flatMap(name => {
      const link = [...p.querySelectorAll('a')].find(a => a.textContent === name).cloneNode(true);
      const line = document.createElement('p'), rest = document.createTextNode(', then on.'), comma = document.createRange();
      line.append('We asked ', link, rest);
      p.after(line);
      comma.setStart(rest, 0); comma.setEnd(rest, 1);
      const found = [];
      for (let width = 90; width < 330; width++) {
        line.style.width = width + 'px';
        if (comma.getBoundingClientRect().top >= [...link.getClientRects()].at(-1).bottom) found.push(`${name} ${width}`);
      }
      return found;
    })""", ["diary", "rota", "idea"])
    assert apart == []
    for name in ("diary", "rota", "idea"):      # Safari's engine needs the word joiner, Chromium doesn't
        link = text.locator("a", has_text=re.compile(f"^{name}$"))
        assert "\u2060" in css_signs_drawn(link, "::after")["content"], name


def test_tldrs_caret_turns_when_open(css_signs_page):
    label = css_signs_page().locator(".tldr-label")

    def turned():
        assert css_signs_drawn(label, "::before")["name"] == "caret"
        return label.evaluate("e => getComputedStyle(e, '::before').transform")

    assert turned() == "matrix(0, -1, 1, 0, 0, 0)"      # to the right
    label.click()
    expect(label.page.locator(".page-tldr")).to_be_visible()
    assert turned() == "none"
