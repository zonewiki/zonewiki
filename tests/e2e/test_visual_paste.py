"""What a paste or a drop puts in the visual editor (public/js/visual/paste.js
and the parse rules in nodes.js). Pages render raw HTML, so nothing from a
clipboard's HTML may end as raw HTML in the page's text: a forged chip or
box, a link's title or href, a code block's language, a list's start, a
comment that hides what follows it. Each test drives real paste events (a
ClipboardEvent with a DataTransfer) or drops, or the parse rules alone (the
browser's own paste, when a handler fails, reaches only those).

The editor's own copies go as markdown in text/plain and come back as the
page reads (chips, boxes, how the text was written), across a reload."""

import re
from pathlib import Path

import pytest
from playwright.sync_api import Error as PlaywrightError, expect

from test_visual_edits import visual_edits_caret
from test_visual_roundtrip import visual_rt, visual_rt_mount
from tests import layout, settings

XSS = '<img src=x onerror="window.visualPasteHit=1">'
# Raw HTML that would run on the page (tags, not &lt;… nor in a code block).
LIVE = re.compile(r"<\s*(img|script|iframe|svg|a\s|span|pre)\b|javascript:", re.I)


def visual_paste_raw(out):
    """A match of raw HTML in out, outside its fenced code blocks."""
    return LIVE.search(re.sub(r"^```[^\n`]*\n.*?^```$", "", out, flags=re.M | re.S))


def visual_paste_open(page, wiki, text="Alpha beta gamma.\n"):
    visual_rt_mount(page, wiki)
    visual_rt(page, "s.setText(arg)", text)


def visual_paste_clipboard(page, html=None, text=None, files=None, extra=None, plain=False):
    """A paste at the selection of a clipboard holding html, text, files
    ([name, type, content]) and extra types ({type: data}); plain: as Ctrl+Shift+V."""
    if plain:
        page.keyboard.down("Shift")
    try:
        return visual_rt(page, """(() => { const dt = new DataTransfer();
          if (arg.html !== null) dt.setData('text/html', arg.html);
          if (arg.text !== null) dt.setData('text/plain', arg.text);
          for (const [k, d] of Object.entries(arg.extra || {})) dt.setData(k, d);
          for (const [n, t, c] of arg.files || []) dt.items.add(new File([c], n, { type: t }));
          const e = new ClipboardEvent('paste', { clipboardData: dt, bubbles: true, cancelable: true });
          ed.view.dom.dispatchEvent(e);
          return { prevented: e.defaultPrevented, uploads: (() => { let n = 0; ed.state.doc.descendants(x => { n += x.type.name === 'zvUpload'; }); return n; })() }; })()""",
                         {"html": html, "text": text, "files": files, "extra": extra})
    finally:
        if plain:
            page.keyboard.up("Shift")


def visual_paste_drop(page, html=None, text=None):
    """A drop from outside the editor at the end of its first block."""
    return visual_rt(page, """(() => { const dt = new DataTransfer();
      if (arg.html !== null) dt.setData('text/html', arg.html);
      if (arg.text !== null) dt.setData('text/plain', arg.text);
      const p = ed.view.dom.firstElementChild, r = p.getBoundingClientRect();
      const e = new DragEvent('drop', { dataTransfer: dt, clientX: r.right - 2, clientY: r.top + r.height / 2, bubbles: true, cancelable: true });
      ed.view.dom.dispatchEvent(e);
      return e.defaultPrevented; })()""", {"html": html, "text": text})


def visual_paste_text(page):
    return visual_rt(page, "s.getText()")


def visual_paste_nodes(page):
    """The names of the doc's nodes, in order."""
    return visual_rt(page, "(() => { const out = []; ed.state.doc.descendants(n => { out.push(n.type.name); }); return out; })()")


def visual_paste_copy(page):
    """The editor's selection copied: {html, text} as a real copy event puts them."""
    return visual_rt(page, """(() => { const dt = new DataTransfer();
      ed.view.dom.dispatchEvent(new ClipboardEvent('copy', { clipboardData: dt, bubbles: true, cancelable: true }));
      return { html: dt.getData('text/html'), text: dt.getData('text/plain') }; })()""")


def visual_paste_live(page, wiki, text, slug="main/shown"):
    """Whether text, saved as the page slug and shown, runs anything of the forgeries."""
    wiki.write(slug, text)
    page.goto(f"/page/{slug}")
    page.wait_for_timeout(100)
    return page.evaluate("""() => !!window.visualPasteHit
      || document.querySelectorAll('.page-content img[onerror], .page-content img:not([src^="/"]), .page-content img[src^="//"], .page-content script, .page-content iframe, .page-content a[style]').length > 0""")


FORGED = [
    # R1: raw atoms written from their attributes as they are.
    (f'<p>a <span data-zv-raw=\'{XSS}\' data-kind="html" class="zv-chip">chip</span> b</p>', "a chip b"),
    (f'<pre data-zv-block="HTML">{XSS.replace("<", "&lt;")}</pre>', "box"),
    # (With an href the link's rule would take them first.)
    ('<p><a data-wikilink="x]]<img src=x onerror=window.visualPasteHit=1>[[y" class="wikilink zv-chip">x</a></p>', "x"),
    (f'<p><a data-zv-autolink=\'<https://x>{XSS}\'>x</a></p>', "x"),
    # A hidden attribute of a mark read from HTML (Tiptap reads each attribute by its name).
    (f'<p><a href="https://x" reftail="(https://y) {XSS}">t</a></p>', None),
    # R2: a title or an href that would end the link's markdown.
    (f'<p><a href="https://x" title=\'") {XSS}\'>t</a></p>', None),
    (f'<p><a href="https://x/) {XSS}">t</a></p>', None),
    # R3: a data-pm-slice whose context makes wrapper nodes with the sender's attributes.
    ('<span data-pm-slice=\'0 0 ["codeBlock",{"language":"x`<img/src=x/onerror=window.visualPasteHit=1>"}]\'>code</span>', None),
    ('<p data-pm-slice=\'1 1 ["orderedList",{"start":"' + XSS.replace('"', '\\"') + '"},"listItem",null]\'>item</p>', None),
    ('<pre><code class="language-x`&lt;img/src=x/onerror=window.visualPasteHit=1&gt;">code</code></pre>', None),
    # What runs in a browser.
    ("<p>s<script>window.visualPasteHit=1</script>t</p>", None),
    (f"<p>i{XSS}j</p>", None),
    # A path of this wiki that is another host's address (//host).
    ('<p>i<img src="/.//evil.example/x.png">j</p>', None),
    # Entities in the path, which goldmark decodes on render (/&sol; is //).
    ('<p>i<img src="/&amp;sol;evil.example/x.png"> <img src="/&amp;#47;evil.example/y.png">j</p>', None),
    ('<p><a href="javascript:window.visualPasteHit=1">js</a> <iframe src="javascript:1"></iframe></p>', None),
    ("<p>&lt;img src=x onerror=alert(1)&gt; as text</p>", None),
    # A cell's blocks are written on one line joined by <br>: a tag split across them.
    ('<table><tr><th><p>h</p></th></tr><tr><td><p>x &lt;img src=x onerror="window.visualPasteHit=1" a="</p><p>"&gt;</p></td></tr></table>', None),
    ('<table><tr><th>h</th></tr><tr><td><ul><li>x &lt;img src=x a="</li><li>"&gt;</li></ul></td></tr></table>', None),
    ('<table><tr><th>h</th></tr><tr><td><pre><code>&lt;img src=x onerror="window.visualPasteHit=1"&gt;</code></pre></td></tr></table>', None),
    # A < in a quoted attribute: the tag is still raw HTML to goldmark.
    ('<p>x &lt;img src=x onerror="window.visualPasteHit=1" a="&lt;"&gt;</p>', None),
    ('<table><tr><th>h</th></tr><tr><td>x &lt;img src=x onerror="window.visualPasteHit=1" a="&lt;"&gt;</td></tr></table>', None),
    ('<p>x &lt;a href="https://evil.example" style="position:fixed;inset:0" t="&lt;"&gt;y&lt;/a&gt;</p>', None),
]


FORGED_NAMES = ["raw-chip", "raw-box", "wikilink", "autolink", "reftail", "title", "href",
                "slice-language", "slice-start", "class-language", "script", "img", "img-path", "img-entity", "js-iframe", "text",
                "cell-paragraphs", "cell-list", "cell-code",
                "quoted-lt", "cell-quoted-lt", "quoted-lt-overlay"]


# The forgeries by the tests that share a wiki: six at most, a test stays short.
forged_parts = pytest.mark.parametrize("part", range(4))


def visual_paste_each_forged(page, part, check):
    """check(html, text, slug) of every forgery of the part in one wiki, its
    result shown as a page of its own (slug); each that fails is named.
    check loads the page anew, so nothing is left of the one before but the
    browser's storage, emptied here."""
    failed = []
    for name, (html, text) in list(zip(FORGED_NAMES, FORGED, strict=True))[part::4]:
        errors = len(page.js_errors)
        try:
            check(html, text, f"main/shown-{name}")
            page.evaluate("() => { localStorage.clear(); sessionStorage.clear(); }")
            assert not page.js_errors[errors:], page.js_errors[errors:]
        except (AssertionError, PlaywrightError) as e:
            failed.append(f"{name}: {e}")
    assert not failed, f"{len(failed)} failed:\n" + "\n".join(failed)


@forged_parts
def test_pasted_html_never_becomes_raw_html(page, wiki, part):
    def check(html, text, slug):
        # Into an empty page: a slice's wrapper nodes stay (mid-paragraph they dissolve).
        visual_paste_open(page, wiki, "")
        visual_rt(page, "ed.commands.focus('start')")
        r = visual_paste_clipboard(page, html=html, text=text if text is not None else "pasted")
        assert r["prevented"]
        out = visual_paste_text(page)
        assert not visual_paste_raw(out), out
        # An img on this wiki is its image's markdown (paste.js), nothing more.
        image = re.fullmatch(r"[^<]*!\[\]\(/(?!/)[^)\s]*\)[^<]*\n", out)
        assert not {"inlineRaw", "blockRaw", "wikilink", "autolink"} & (set(visual_paste_nodes(page)) - ({"inlineRaw"} if image else set())), out
        assert not visual_paste_live(page, wiki, out, slug), out
    visual_paste_each_forged(page, part, check)


@forged_parts
def test_the_parse_rules_alone_make_no_raw_node(page, wiki, part):
    """The browser's own paste (a handler threw) parses with the rules alone."""
    def check(html, _, slug):
        visual_paste_open(page, wiki)
        visual_rt(page, "ed.commands.setContent(arg)", html)
        out = visual_paste_text(page)
        assert not {"inlineRaw", "blockRaw", "wikilink", "autolink"} & set(visual_paste_nodes(page)), out
        assert not visual_paste_raw(out), out
        assert not visual_paste_live(page, wiki, out, slug), out
    visual_paste_each_forged(page, part, check)


def test_a_failing_handler_still_pastes_no_raw_html(page, wiki):
    """VS Code's handler parses its JSON unguarded: a broken one must not
    hand the paste to the browser."""
    visual_paste_open(page, wiki)
    visual_edits_caret(page, "gamma.")
    r = visual_paste_clipboard(page, html=FORGED[0][0], text="a chip b", extra={"vscode-editor-data": "{"})
    assert r["prevented"]
    assert visual_paste_text(page) == "Alpha beta gamma.a chip b\n"


def test_written_attributes_cant_break_out(page, wiki):
    """Each writer check, on nodes made with bad attributes directly."""
    visual_paste_open(page, wiki)
    bad = XSS
    doc = {"type": "doc", "content": [
        {"type": "paragraph", "content": [
            {"type": "text", "text": "t", "marks": [{"type": "link", "attrs": {"href": f"https://x/) {bad}", "title": f'") {bad}\nx'}}]},
            {"type": "text", "text": " r", "marks": [{"type": "link", "attrs": {"href": "https://y", "refTail": f"(https://y) {bad}"}}]},
            {"type": "text", "text": " w", "marks": [{"type": "link", "attrs": {"href": "https://en.wikipedia.org/wiki/A_(b)"}}]},
        ]},
        {"type": "codeBlock", "attrs": {"language": f"x\n{bad}"}, "content": [{"type": "text", "text": "a"}]},
        {"type": "codeBlock", "attrs": {"language": f"x`{bad}"}, "content": [{"type": "text", "text": "b"}]},
        {"type": "codeBlock", "attrs": {"language": "go title", "fence": f"``\n{bad}"}, "content": [{"type": "text", "text": "c"}]},
        {"type": "orderedList", "attrs": {"start": bad}, "content": [
            {"type": "listItem", "content": [{"type": "paragraph", "content": [{"type": "text", "text": "i"}]}]}]},
    ]}
    visual_rt(page, "ed.commands.setContent(arg)", doc)
    out = visual_paste_text(page)
    assert "[t](https://x/%29%20%3Cimg" in out, out
    assert '"\\") <img src=x onerror=\\"window.visualPasteHit=1\\"> x")' in out, out
    assert " [r](https://y) [w](https://en.wikipedia.org/wiki/A_(b))" in out, out
    assert "```\na\n```" in out and "```\nb\n```" in out and "```go title\nc\n```" in out, out
    assert "1. i" in out, out
    # Read again: one link each, no raw chip.
    visual_rt(page, "s.setText(arg)", out)
    assert not {"inlineRaw", "blockRaw"} & set(visual_paste_nodes(page)), out
    assert visual_rt(page, "ed.state.doc.firstChild.firstChild.marks[0].attrs.title") == '") ' + bad + " x"
    assert not visual_paste_live(page, wiki, out), out


def test_a_comment_chip_hides_only_a_stamp(page, wiki):
    forged = "<!--d:2026-01-01T00:00:00 --!><img src=x onerror=alert(1)> -->"
    visual_paste_open(page, wiki, f"- [x] done <!--d:2026-01-01T10:00:00-->\n- [ ] odd {forged}\n- [ ] note <!-- hello -->\n")
    chips = page.locator(".zv-host .zv-raw-comment")
    expect(chips).to_have_text(["✓ 2026-01-01", forged, "<!-- hello -->"])
    expect(chips.nth(1)).to_have_attribute("aria-label", f"Comment: {forged}, kept as written")


def test_markdown_text_pastes_as_the_page_reads(page, wiki):
    md = "# Head\n\n- one\n- two\n\n**bold** and [[Page]] and _it_\n\n[[tasks: tag:x]]\n\n- [x] t <!--d:2026-01-01T10:00:00-->\n"
    visual_paste_open(page, wiki, "")
    visual_rt(page, "ed.commands.focus('start')")
    visual_paste_clipboard(page, text=md)
    assert visual_paste_text(page) == md
    nodes = visual_paste_nodes(page)
    for n in ["heading", "bulletList", "wikilink", "blockRaw", "taskList", "inlineRaw"]:
        assert n in nodes, nodes


def test_plain_paste_is_text_and_one_line_stays_in_its_paragraph(page, wiki):
    visual_paste_open(page, wiki)
    visual_edits_caret(page, "beta ")
    visual_paste_clipboard(page, text="**b** [[Page]] ", plain=True)
    assert visual_paste_text(page) == "Alpha beta \\*\\*b\\*\\* \\[\\[Page\\]\\] gamma.\n"
    assert "wikilink" not in visual_paste_nodes(page)
    visual_rt(page, "s.setText(arg)", "Alpha beta gamma.\n")
    visual_edits_caret(page, "beta ")
    visual_paste_clipboard(page, text="**b** [[Page]] ")
    assert visual_paste_text(page) == "Alpha beta **b** [[Page]] gamma.\n"


def test_own_copy_pastes_back_byte_equal_after_a_reload(page, wiki):
    md = ("Some _it_ and [[Page|label]] with <kbd>x</kbd> and [ref][r] and <https://a.b/c_d>\n\n"
          "[[tasks: tag:x]]\n\n[r]: https://r.example\n\n- [ ] a\n  - [x] b <!--d:2026-01-01T10:00:00-->\n\n```go title\ncode\n```\n")
    visual_paste_open(page, wiki, md)
    visual_rt(page, "ed.commands.selectAll()")
    clip = visual_paste_copy(page)
    assert "data-zv-copy" in clip["html"], clip
    page.reload()
    visual_paste_open(page, wiki, "")
    visual_rt(page, "ed.commands.focus('start')")
    r = visual_paste_clipboard(page, html=clip["html"], text=clip["text"])
    assert r["prevented"]
    assert visual_paste_text(page) == md
    assert visual_paste_nodes(page).count("blockRaw") == 2


def test_a_copy_inside_a_code_block_pastes_as_its_text(page, wiki):
    visual_paste_open(page, wiki, "```\nline one\nline two\n```\n\n```\nend\n```\n")
    visual_rt(page, "(() => { const p = 2; ed.commands.setTextSelection({ from: p, to: p + 8 }); })()")
    clip = visual_paste_copy(page)
    assert clip["text"] == "ine one\n" or clip["text"].startswith("ine one"), clip
    visual_edits_caret(page, "end")
    visual_paste_clipboard(page, html=clip["html"], text=clip["text"])
    assert visual_paste_text(page).endswith("```\nend" + clip["text"] + "\n```\n")


def test_cells_pasted_into_a_table_fill_its_cells(page, wiki):
    table = "| a | b |\n|---|---|\n| 1 | 2 |\n| 3 | 4 |\n"
    visual_paste_open(page, wiki, table)
    visual_edits_caret(page, "3", at_start=True)
    visual_paste_clipboard(page, html="<table><tr><td>x</td><td>y</td></tr></table>", text="x\ty")
    assert visual_paste_text(page) == "| a | b |\n|---|---|\n| 1 | 2 |\n| x | y |\n"
    # Ours: from the markdown text, the chip kept.
    visual_rt(page, "s.setText(arg)", table)
    visual_edits_caret(page, "1", at_start=True)
    visual_paste_clipboard(page, html='<table data-zv-copy=""><tr><td>p</td></tr></table>',
                           text="| [[P\\|Q]] | z |\n|---|---|\n")
    assert visual_paste_text(page) == "| a | b |\n|---|---|\n| [[P\\|Q]] | z |\n| 3 | 4 |\n"


def test_vscode_paste_is_code_or_markdown(page, wiki):
    visual_paste_open(page, wiki, "")
    visual_rt(page, "ed.commands.focus('start')")
    visual_paste_clipboard(page, html="<div><span>x = 1</span></div>", text="x = 1",
                           extra={"vscode-editor-data": '{"mode":"x\\n<img src=x onerror=alert(1)>"}'})
    assert visual_paste_text(page) == "```\nx = 1\n```\n"
    visual_rt(page, "s.setText(arg)", "")
    visual_rt(page, "ed.commands.focus('start')")
    visual_paste_clipboard(page, html="<div><span># H</span></div>", text="# H\n\n[[Page]]",
                           extra={"vscode-editor-data": '{"mode":"markdown"}'})
    assert visual_paste_text(page) == "# H\n\n[[Page]]\n"


def test_files_with_html_paste_the_text_and_copy_image_uploads(page, wiki):
    visual_paste_open(page, wiki)
    visual_edits_caret(page, "gamma.")
    r = visual_paste_clipboard(page, html="<table><tr><td>cell</td></tr></table>", text="cell",
                               files=[["image.png", "image/png", "x"]])
    assert r["uploads"] == 0
    assert "cell" in visual_paste_text(page)
    visual_rt(page, "s.setText(arg)", "Alpha beta gamma.\n")
    visual_edits_caret(page, "gamma.")
    r = visual_paste_clipboard(page, html='<meta charset="utf-8"><img src="https://x/a.png">', text=None,
                               files=[["image.png", "image/png", "x"]])
    assert r["uploads"] == 1


@pytest.mark.parametrize("html,text,want", [
    (FORGED[0][0], "a [[Page]] b", "Alpha beta gamma.a [[Page]] b\n"),
    ("<p>x <span data-x='1'>y</span> <b>z</b></p>", "ignored", "Alpha beta gamma.x y **z**\n"),
], ids=["ours", "foreign"])
def test_a_drop_takes_the_same_route(page, wiki, html, text, want):
    visual_paste_open(page, wiki)
    assert visual_paste_drop(page, html=html, text=text)
    out = visual_paste_text(page)
    assert out == want, out


def test_a_tag_typed_across_a_cells_lines_stays_text(page, wiki):
    visual_paste_open(page, wiki, "| a | b |\n|---|---|\n| 1 | 2 |\n")
    visual_edits_caret(page, "1")
    page.keyboard.type(' x <img src=x onerror="window.visualPasteHit=1" a="')
    page.keyboard.press("Enter")
    page.keyboard.type('">')
    out = visual_paste_text(page)
    assert "&lt;img" in out and not visual_paste_raw(out), out
    assert not visual_paste_live(page, wiki, out), out


def test_a_tag_typed_with_a_quoted_lt_stays_text(page, wiki):
    visual_paste_open(page, wiki)
    visual_edits_caret(page, "gamma.")
    page.keyboard.type(' x <img src=x onerror="window.visualPasteHit=1" a="<"> and <a style="position:fixed" t="<">y</a>')
    out = visual_paste_text(page)
    assert "&lt;img" in out and "&lt;a style" in out and not visual_paste_raw(out), out
    assert not visual_paste_live(page, wiki, out), out


def test_a_cells_blocks_keep_their_markers_as_text(page, wiki):
    """A cell holds one line: its lists keep their markers and ticks, a rule
    stays as ---, all as text; a backslash break is a break there too."""
    visual_paste_open(page, wiki)
    cell = ('<ul><li>b</li></ul><ol start="3"><li>o</li></ol><hr>'
            '<ul data-type="taskList"><li data-type="taskItem" data-checked="true"><p>done</p></li>'
            '<li data-type="taskItem" data-checked="false"><p>open</p></li></ul>')
    visual_rt(page, "ed.commands.setContent(arg)", f"<table><tr><th>h</th></tr><tr><td>{cell}</td></tr></table>")
    out = visual_paste_text(page)
    row = out.split("\n")[2]
    assert row == "| \\- b<br>3\\. o<br>\\---<br>\\- \\[x\\] done<br>\\- \\[ \\] open |", out
    visual_rt(page, "ed.commands.setContent(arg)", {"type": "doc", "content": [{"type": "table", "content": [
        {"type": "tableRow", "content": [{"type": "tableHeader", "content": [{"type": "paragraph", "content": [{"type": "text", "text": "h"}]}]}]},
        {"type": "tableRow", "content": [{"type": "tableCell", "content": [{"type": "paragraph", "content": [
            {"type": "text", "text": "a"}, {"type": "hardBreak", "attrs": {"delim": "\\"}}, {"type": "text", "text": "b"}]}]}]}]}]})
    out = visual_paste_text(page)
    assert "\\<br>" not in out, out
    wiki.write("main/shown", out)
    page.goto("/page/main/shown")
    expect(page.locator(".page-content td br")).to_have_count(1)
    expect(page.locator(".page-content td")).not_to_contain_text("<br>")


def test_a_callout_with_html_shows_its_source(page, wiki):
    md = '> [!NOTE]\n> hi\n>\n> <p><a href="https://evil.example" style="position:fixed;inset:0">x</a></p>\n'
    visual_paste_open(page, wiki, "")
    visual_rt(page, "ed.commands.focus('start')")
    visual_paste_clipboard(page, text=md)
    box = page.locator(".zv-host .zv-box-callout")
    expect(box).to_contain_text('style="position:fixed;inset:0"')
    expect(box.locator("a")).to_have_count(0)


def test_ticking_keeps_a_forged_comment_apart(page, wiki):
    forged = "<!--d:2026-01-01T00:00:00--!><img/src=x>-->"
    visual_paste_open(page, wiki, f"- [ ] t {forged}\n")
    visual_rt(page, """(() => { const tr = ed.state.tr; ed.state.doc.descendants((n, pos) => {
      if (n.type.name === 'taskItem') tr.setNodeMarkup(pos, null, { ...n.attrs, checked: true }); });
      ed.view.dispatch(tr); })()""")
    out = visual_paste_text(page)
    assert re.fullmatch(r"- \[x\] t " + re.escape(forged) + r" <!--d:\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d by:" + settings.TEST_USER + r"-->\n", out), out
    chips = page.locator(".zv-host .zv-raw-comment")
    expect(chips.first).to_have_text(forged)


def test_a_soft_break_from_html_is_the_space_it_shows(page, wiki):
    visual_paste_open(page, wiki)
    visual_rt(page, "ed.commands.setContent(arg)", '<p>a<span class="zv-soft"> </span>b</p>')
    assert visual_paste_text(page) == "a b\n"


FIXTURES = Path(__file__).parent / "paste_fixtures"


def visual_paste_office(page, wiki, name):
    """The fixture name's HTML (and its text) pasted into an empty page, its uploads done: the text."""
    html = (FIXTURES / f"{name}.html").read_text(encoding="utf-8")
    visual_paste_open(page, wiki, "")
    visual_rt(page, "ed.commands.focus('start')")
    r = visual_paste_clipboard(page, html=html, text="Garden plan (as text)")
    assert r["prevented"] and r["uploads"] == 1   # the data image's chip, at once
    page.wait_for_function("() => !document.querySelector('.zv-host .zv-uploading')")
    return visual_paste_text(page)


@pytest.mark.parametrize("name", ["word", "gdocs", "libreoffice"])
def test_office_html_pastes_as_the_markdown_it_shows(page, wiki, name):
    out = visual_paste_office(page, wiki, name)
    # The uploaded file's name is the server's own (unique).
    shown = re.sub(r"\(/_assets/[^)\s]+\.png\)", "(/_assets/UPLOADED.png)", out)
    assert shown == (FIXTURES / f"{name}.md").read_text(encoding="utf-8"), out
    expect(page.locator(".raw-toast")).to_have_text("1 image from another site became a link.")
    assert not visual_paste_raw(out), out


PNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="


def test_an_image_on_this_wiki_is_its_markdown_and_others_go(page, wiki):
    visual_paste_open(page, wiki, "")
    visual_rt(page, "ed.commands.focus('start')")
    html = ('<p>a <img src="/_assets/x%20y.png" alt="A [b]\nc"> b'
            ' <img src="data:image/svg+xml;base64,PHN2Zy8+"> <img src="file:///C:/Temp/clip_image001.png"> c</p>')
    r = visual_paste_clipboard(page, html=html, text="a b c")
    assert r["uploads"] == 0
    assert visual_paste_text(page) == "a ![A b c](/_assets/x%20y.png) b c\n"
    assert visual_paste_nodes(page).count("inlineRaw") == 1
    expect(page.locator(".raw-toast")).to_have_text("2 images could not be pasted.")


@pytest.mark.parametrize("how", ["paste", "parse"])
def test_a_forged_paste_mark_makes_nothing(page, wiki, how):
    visual_paste_open(page, wiki, "")
    visual_rt(page, "ed.commands.focus('start')")
    # A mark of an earlier paste, kept by the sender: its key is gone with that paste.
    visual_paste_clipboard(page, html=f'<p>x <img src="/_assets/a.png" alt="a"> <img src="data:image/png;base64,{PNG}"></p>', text="x")
    page.wait_for_function("() => !document.querySelector('.zv-host .zv-uploading')")
    keys = visual_rt(page, "[...document.querySelectorAll('[data-zv-paste]')].map(e => e.getAttribute('data-zv-paste'))")
    assert keys == []
    visual_rt(page, "s.setText('')")
    forged = '<p>y <span data-zv-paste="k1">m</span> z</p>'
    if how == "paste":
        visual_paste_clipboard(page, html=forged, text="y m z")
    else:
        visual_rt(page, "ed.commands.setContent(arg)", forged)
    nodes = visual_paste_nodes(page)
    assert "inlineRaw" not in nodes and "zvUpload" not in nodes, nodes


def test_cells_merged_across_rows_are_filled_out(page, wiki):
    visual_paste_open(page, wiki, "")
    visual_rt(page, "ed.commands.focus('start')")
    html = ('<table><tr><td>a</td><td>b</td><td>c</td></tr>'
            '<tr><td rowspan="2">d</td><td colspan="2"><h1>e</h1><ul><li>f<ul><li>g</li></ul></li></ul></td></tr>'
            '<tr><td>h</td></tr></table>')
    visual_paste_clipboard(page, html=html, text="a b c")
    out = visual_paste_text(page)
    rows = [[c.strip() for c in line.strip("|").split("|")] for line in out.strip().split("\n")]
    rows = [[c.replace("\\-", "-") for c in row] for row in rows]   # (the writer may escape a line's -)
    assert rows[0] == ["a", "b", "c"] and rows[2] == ["d", "e<br>- f<br>- g", ""] and rows[3] == ["", "h", ""], out


@pytest.mark.parametrize("answer, words", [
    (lambda r: r.fulfill(status=500, body="no"), "“pasted-1.png” wasn’t uploaded."),
    (lambda r: r.abort(), "“pasted-1.png” wasn’t uploaded: no answer from Zonewiki."),
], ids=["failed", "no answer"])
def test_a_failed_upload_leaves_the_text_and_no_chip_and_is_said(page, wiki, answer, words):
    visual_paste_open(page, wiki, "")
    visual_rt(page, "ed.commands.focus('start')")
    page.route("**/api/upload", answer)
    r = visual_paste_clipboard(page, html=f'<p>before <img src="data:image/png;base64,{PNG}"> after</p>', text="before after")
    assert r["uploads"] == 1
    page.wait_for_function("() => !document.querySelector('.zv-host .zv-uploading')")
    expect(page.locator(".raw-toast")).to_have_text([words])
    assert visual_paste_text(page) == "before  after\n"


def test_copy_image_uploads_its_file_and_says_nothing(page, wiki):
    visual_paste_open(page, wiki)
    visual_edits_caret(page, "gamma.")
    r = visual_paste_clipboard(page, html='<img src="https://x.example/a.png">', text=None, files=[["image.png", "image/png", "x"]])
    assert r["uploads"] == 1
    page.wait_for_timeout(100)
    assert page.locator(".raw-toast").count() == 0   # (expect would wait for a toast to go)
    assert "x.example" not in visual_paste_text(page)


ALT_XSS = "<img src=x onerror='window.visualPasteHit=1' a=&quot;"


@pytest.mark.parametrize("src", [layout.upload_url(layout.MAIN, "a.png"), f"data:image/png;base64,{PNG}"], ids=["wiki", "data"])
def test_an_images_description_is_written_as_text(page, wiki, src):
    visual_paste_open(page, wiki, "")
    visual_rt(page, "ed.commands.focus('start')")
    visual_paste_clipboard(page, html=f'<p><img src="{src}" alt="{ALT_XSS}">"&gt;</p>', text="x")
    page.wait_for_function("() => !document.querySelector('.zv-host .zv-uploading')")
    out = visual_paste_text(page)
    assert out.startswith("![&lt;img src=x onerror="), out
    assert not visual_paste_raw(out), out
    assert not visual_paste_live(page, wiki, out), out


def test_a_word_list_copied_from_a_sub_item_keeps_it(page, wiki):
    visual_paste_open(page, wiki, "")
    visual_rt(page, "ed.commands.focus('start')")
    item = '<p style="mso-list:l0 level{} lfo1"><span style="mso-list:Ignore">{}&nbsp;</span>{}</p>'
    html = item.format(2, "o", "sub") + item.format(1, "·", "top") + item.format(2, "o", "under")
    visual_paste_clipboard(page, html=html, text="sub top under")
    out = visual_paste_text(page)
    assert re.fullmatch(r"- sub\n\n?- top\n  - under\n", out), out


@pytest.mark.parametrize("html", ["<span>line1</span><br><span>line2</span>",
                                  '<b style="font-weight:normal;" id="docs-internal-guid-1"><span>line1</span><br><span>line2</span></b>'],
                         ids=["inline", "gdocs"])
def test_a_line_break_in_a_paragraph_stays(page, wiki, html):
    visual_paste_open(page, wiki, "")
    visual_rt(page, "ed.commands.focus('start')")
    visual_paste_clipboard(page, html=html, text="line1\nline2")
    out = visual_paste_text(page)
    assert re.fullmatch(r"line1(\\|  )?\nline2\n", out), out


def test_an_image_path_to_another_host_is_not_this_wikis(page, wiki):
    visual_paste_open(page, wiki, "")
    visual_rt(page, "ed.commands.focus('start')")
    origin = page.evaluate("location.origin")
    for src in ["/.//evil.example/t.png", f"{origin}//evil.example/t.png", "/x/..//evil.example/a.png"]:
        visual_rt(page, "s.setText('')")
        visual_rt(page, "ed.commands.focus('start')")
        visual_paste_clipboard(page, html=f'<p>a <img src="{src}"> b</p>', text="a b")
        out = visual_paste_text(page)
        assert not re.search(r"\]\(//", out), (src, out)


def test_a_bar_in_an_images_description_or_path_keeps_a_cell_whole(page, wiki):
    visual_paste_open(page, wiki, "| a | b |\n|---|---|\n| x | y |\n")
    visual_rt(page, "ed.commands.focus('end')")
    visual_paste_clipboard(page, html='<p><img src="/_assets/a|b.png" alt="c|d"></p>', text="x")
    out = visual_paste_text(page)
    row = [l for l in out.splitlines() if "_assets" in l][0]
    assert len(re.findall(r"(?<!\\)\|", row)) == 3, out
