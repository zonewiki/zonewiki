"""Tests for the interface's signs: public/js/icons.js, the sign_… templates
of partials/icons.html and the stylesheet's --sign-… variables.

Each of the browser's is markup made by html`` (public/js/html.js), so it
goes into a template as it is while the text beside it is still escaped;
the three places draw a sign alike; and no other module, template or Go
file of the web package writes a sign as a character, but where only text
can stand (ALLOWED). The modules import in Node, as in test_js_html.py;
those tests skip without it.
"""

import functools
import html
import json
import re
import shutil
import subprocess
import unicodedata
from pathlib import Path
from urllib.parse import unquote

import pytest

REPO = Path(__file__).resolve().parent.parent
JS = REPO / "public" / "js"
WEB = REPO / "go" / "internal" / "web"
TEMPLATE = WEB / "templates" / "partials" / "icons.html"
CHARACTERS = set("!↓×↑‹›")     # one-coloured, or what one types


def _in_node(tmp: Path, code: str) -> object:
    """What code leaves in `out`, with html.js's exports as H and icons.js's as I."""
    # As .mjs files: an older Node only loads a file as an ES module by that extension.
    (tmp / "html.mjs").write_text((JS / "html.js").read_text(encoding="utf-8"), encoding="utf-8")
    (tmp / "icons.mjs").write_text((JS / "icons.js").read_text(encoding="utf-8").replace("./html.js", "./html.mjs"), encoding="utf-8")
    script = (f"const H = await import({json.dumps((tmp / 'html.mjs').as_uri())});"
              f"const I = await import({json.dumps((tmp / 'icons.mjs').as_uri())});"
              f"let out; {code}; process.stdout.write(JSON.stringify(out));")
    run = subprocess.run(["node", "--input-type=module", "-e", script], capture_output=True, text=True)
    assert run.returncode == 0, run.stderr
    return json.loads(run.stdout)


@functools.cache
def _icons(tmp: Path) -> dict:
    """Every icon by its name, as it stands in a template beside a text that needs escaping."""
    return _in_node(tmp, "const all = [...Object.entries(I.ICONS), ...Object.entries(I.FORMAT_ICONS).map(([k, v]) => ['format ' + k, v])];"
                    "out = Object.fromEntries(all.map(([k, v]) =>"
                    " [k, v instanceof H.Html ? String(H.html`<b title=\"${'<i>'}\">${v}${'<i>'}</b>`) : 'not html``']))")


@pytest.fixture(scope="module")
def icons(tmp_path_factory):
    if shutil.which("node") is None:
        pytest.skip("node not installed")
    before, after = '<b title="&lt;i&gt;">', "&lt;i&gt;</b>"
    found = _icons(tmp_path_factory.mktemp("jsicons"))
    odd = {k: v for k, v in found.items() if not (v.startswith(before) and v.endswith(after))}
    assert not odd
    return {k: v[len(before):-len(after)] for k, v in found.items()}


def test_an_icon_is_one_hidden_svg_or_a_character_that_stays(icons):
    # Its name is said by who shows it: an svg that spoke would say it twice.
    odd = {k: v for k, v in icons.items()
           if v not in CHARACTERS and not re.fullmatch(r'<svg [^>]*aria-hidden="true"[^>]*>(?:(?!<svg).)+</svg>', v)}
    assert icons and not odd


def _drawings(text: str) -> dict:
    """The signs in text: {name: (viewBox, what is drawn)}."""
    return {name: (box, drawn) for name, box, drawn in
            re.findall(r'<svg class="ic" data-ic="(\w+)"[^>]*? viewBox="([^"]+)"[^>]*>(.*?)</svg>', text)}


def test_the_server_and_the_stylesheet_draw_a_sign_as_the_browser_does(icons):
    browser = _drawings("".join(icons.values()))
    server = _drawings(re.sub(r"\{\{template.*?\}\}", "", TEMPLATE.read_text(encoding="utf-8")))
    assert set(server) - set(browser) == {"everyone", "folder", "clear"}, "the server's alone"
    assert set(browser) - set(server) == {"skip", "description", "warning", "edit", "caretFolded"}, "the browser's alone"
    assert {k: v for k, v in server.items() if k in browser} == {k: v for k, v in browser.items() if k in server}

    css = (REPO / "public" / "style.css").read_text(encoding="utf-8")
    masks = {name: re.search(r"viewBox='([^']+)'[^>]*>(.*)</svg>", unquote(url)).groups()
             for name, url in re.findall(r'--sign-(\w+): url\("data:image/svg\+xml,([^"]+)"\)', css)}
    image = re.search(r'eq \. "image"\}\}(.*)', TEMPLATE.read_text(encoding="utf-8")).group(1)
    wanted = {"lock": browser["private"], "people": browser["people"], "everyone": server["everyone"],
              "image": ("0 0 16 16", image), "caret": browser["caret"]}
    assert {k: (box, drawn.replace("'", '"')) for k, (box, drawn) in masks.items()} == wanted


def test_a_named_sign_is_an_image_with_that_name(icons, tmp_path):
    said = _in_node(tmp_path, "out = String(I.named('due', 'Due \"<b>'))")
    assert 'role="img" aria-label="Due &quot;&lt;b&gt;"' in said and "aria-hidden" not in said
    assert _drawings(said)["due"] == _drawings(icons["due"])["due"]


@pytest.mark.parametrize(("label", "sign", "name", "rest"), [
    ("🔒 <b>My</b> & co", "private", "Private", "&lt;b&gt;My&lt;/b&gt; &amp; co"),
    ("👥 <img src=x>", "people", "Shared", "&lt;img src=x&gt;"),
    ("🔒 Private", "private", "", "Private"),
    ("🔒 Private/<i>", "private", "", "Private/&lt;i&gt;"),
    ("🔒 Private · edited today", "private", "", "Private · edited today"),
    ("🔒 Privateers", "private", "Private", "Privateers"),
    ("<b>x</b> 🔒 y", None, None, "&lt;b&gt;x&lt;/b&gt; 🔒 y"),
    ("🔒", None, None, "🔒"),
    ("", None, None, ""),
])
def test_a_label_with_a_leading_sign_has_it_drawn_and_the_rest_escaped(icons, tmp_path, label, sign, name, rest):
    said = _in_node(tmp_path, f"out = String(H.html`${{I.marked({json.dumps(label)})}}`)")
    if sign is None:
        assert said == rest
        return
    drawn, text = said.split("</svg> ", 1)
    assert text == rest and f'data-ic="{sign}"' in drawn
    assert (f'role="img" aria-label="{name}"' if name else 'aria-hidden="true"') in drawn


# ── No sign written as a character anywhere else ────────────────────────────

# (files, the text around the sign, why it is one): a sign only text can
# hold, or no sign of the interface at all. Each has to occur.
ALLOWED = [
    (r"\.html", r"<option[^>]*>(🔒|👥) ", "an <option> holds text alone"),
    (r"web/listsweb\.go", r'"🔒 " \+ sp\.Label', "an <option> of New list…'s For"),
    (r"js/tasklistfield\.js", r"new Option\(\(app\.inboxPrivate \? '🔒 '", "an <option>: the Inbox"),
    (r"public/tasks\.js", r"label: \(inboxPrivate \? '🔒 '", "a section's label, in titles too; its heading draws it (marked)"),
    (r"js/completion\.js", r"`👥 \$\{rel\}`", "a completion's label: text, beside the emoji one picks there"),
    (r"js/taskmenu\.js", r"' ✓'", "a menu item's label is text"),
    (r"js/(copyline|pagemenu)\.js", r"'Copied ✓'", "a button's passing words"),
    (r"js/visual/nodes\.js", r"`✓ \$\{stamp\.done\}", "the Done stamp chip's text"),
    (r"js/icons\.js", r"html`[!↓×↑‹›]`", "the characters that stay"),
    (r"js/icons\.js", r"\^\(🔒\|👥\)|sign === '👥'", "marked takes them off a label"),
    (r"web/views\.go", r'CutPrefix\(label, "(🔒|👥) "\)', "markOf takes them off a label"),
    (r"partials/icons\.html", r'"sign_close"\}\}×', "the character that stays"),
    (r"\.html|\.js", r"[←↑] (?=[\w{$])|(?<=[\w}\)]) →", "an arrow in words"),
    (r"shortcuts\.html", r"<kbd>[^<]*</kbd>", "the names of keys"),
    (r"js/actions\.js", r"'⌘P'", "the name of a key"),
    (r"\.html", r" ⋯ menu", "words about the menu"),
    (r"breadcrumb\.html", r'breadcrumb-sep">›<', "typography between crumbs"),
    (r"js/mdtext\.js", r"\} › \$", "typography between a page and its section"),
    (r"web/views\.go", r'"diff-hunk", "⋯"', "text of a diff"),
    (r"edit\.html", r'id="save-dot" class="save-dot">●<', "a dot CSS colours"),
    (r"js/visual/nodes\.js", r"\w+: '.'", "the characters HTML entities stand for"),
]

COMMENTS = {   # a string first, so that what looks like a comment in one stays
    ".js": r"""'(?:\\.|[^'\\\n])*'|"(?:\\.|[^"\\\n])*"|(?<![:\w\\])//[^\n]*|/\*.*?\*/""",
    ".go": r"""'(?:\\.|[^'\\\n])+'|"(?:\\.|[^"\\\n])*"|`[^`]*`|//[^\n]*|/\*.*?\*/""",
    ".html": r"\{\{-? ?/\*.*?\*/ ?-?\}\}|<!--.*?-->",
}


def _signs(text: str) -> list[int]:
    """Where text has a sign: a symbol, by its code point, that isn't ASCII, a minus or U+FFFC and U+FFFD, which stand for no sign."""
    return [i for i, c in enumerate(text) if not c.isascii() and c not in "−\ufffc\ufffd"
            and (unicodedata.category(c) in ("So", "Sm") or c in "‹›")]


def _written(text: str, kind: str) -> list[str]:
    """The lines of a file (kind: its suffix) without comments, a sign written as an escape or an entity as itself."""
    def gone(m):
        return "\n" * m[0].count("\n") if m[0].startswith(("/", "{{", "<!--")) else m[0]
    text = re.sub(COMMENTS[kind], gone, text, flags=re.S)
    text = re.sub(r"\\u\{([0-9a-fA-F]+)\}|\\u([0-9a-fA-F]{4})|\\U([0-9a-fA-F]{8})",
                  lambda m: c if _signs(c := chr(int(m[1] or m[2] or m[3], 16))) else m[0], text)
    text = re.sub(r"&#?\w+;", lambda m: c if len(c := html.unescape(m[0])) == 1 and _signs(c) else m[0], text)
    return text.split("\n")


def _own_signs(name: str, text: str, used: set) -> list[str]:
    """The places of the file name that write a sign themselves; used takes what allowed the others."""
    found = []
    for n, line in enumerate(_written(text, Path(name).suffix), 1):
        spans = [(m.span(), i) for i, (files, around, _) in enumerate(ALLOWED)
                 if re.search(rf"(?:{files})$", name) for m in re.finditer(around, line)]
        for at in _signs(line):
            by = {i for (start, end), i in spans if start <= at < end}
            used |= by
            if not by:
                found.append(f"{name}:{n}: {line[at]} in {line[max(0, at - 40):at + 40].strip()}")
    return found


def test_no_sign_is_written_beside_the_icons():
    files = [*sorted((REPO / "public").glob("*.js")), *sorted(JS.rglob("*.js")), *sorted(WEB.rglob("*.html")),
             *(p for p in sorted(WEB.rglob("*.go")) if not p.name.endswith("_test.go"))]
    used: set = set()
    found = [f for p in files for f in _own_signs(p.relative_to(REPO).as_posix(), p.read_text(encoding="utf-8"), used)]
    assert not found, "Take the sign from js/icons.js or partials/icons.html, or say in ALLOWED why it is text:\n" + "\n".join(found)
    assert not [e for i, e in enumerate(ALLOWED) if i not in used], "allowed, but gone"


def test_no_other_module_draws_an_svg():
    own = [p.name for p in sorted(JS.rglob("*.js")) if p.name != "icons.js"
           and any("<svg" in line for line in _written(p.read_text(encoding="utf-8"), ".js"))]
    assert not own, f"Take the icon from public/js/icons.js, or add it there: {own}"


@pytest.mark.parametrize(("name", "text"), [
    ("js/a.js", "x.textContent = '×';"),
    ("js/a.js", "const w = `⚠ ${words}`;"),
    ("js/a.js", "putHtml(more, html`More ▾`);"),
    ("js/a.js", r"b.title = '\u{1f512} x';"),
    ("js/a.js", r"b.title = '\u2716';"),
    ("js/a.js", "const u = 'https://x'; b.textContent = '✎'; // no"),
    ("js/a.js", "html`<b>&times;</b>`"),
    ("web/templates/a.html", "<strong>🔒 {{.Title}}</strong>"),
    ("web/templates/a.html", "{{/* no 🔒 */}}<b>👁 Watching</b>"),
    ("web/a.go", 'return "<b>💬 " + n + "</b>" // no'),
    ("web/a.go", "s := `<b>☑</b>`"),
])
def test_the_search_finds_a_sign(name, text):
    assert len(_own_signs(name, text, set())) == 1


@pytest.mark.parametrize(("name", "text"), [
    ("js/a.js", "// a 🔒\nx(); /* 👥 */"),
    ("web/a.go", "// a 🔒\nx()"),
    ("web/templates/a.html", '{{- /* a 🔒\n and 👥 */ -}}<option value="x">🔒 {{.T}}</option>'),
])
def test_the_search_passes_a_comment_and_an_option(name, text):
    assert not _own_signs(name, text, set())
