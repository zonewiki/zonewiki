"""The browser's code (public/*.js, public/js/) is held to eight things no
other test sees.

ESLint: a name that isn't there, a class used above its definition, == and
what is left over are found when the file is read, not when a browser runs
the line. Its rules and the browser's names are in tests/eslint/; the tools
image installs it (Containerfile.tools), so ./run.sh test runs it. Without
ESLint (a pytest run outside the image) the test skips.

TypeScript's check (tsc, which writes nothing here: the files are served as
they are): the files tests/eslint/tsconfig.json names say with JSDoc what
they are handed, and a misspelled field of a task, or a null nobody asked
about, is found the same way. The tools image has it beside ESLint.

HTML put together as text: `el.innerHTML = …` shows what the text says, so
every value in it has to be escaped by hand, and one forgotten esc() is
someone else's markup on the page. Today's places are counted, file by
file, and may only get fewer: new code builds its elements
(document.createElement, textContent), or its HTML with html`` and
putHtml (public/js/html.js), which escape what they are handed. Its
trusted(), HTML let in as it is, and pages parsed with DOMParser are
counted the same way.

The markdown fields (the page editor, a task's notes, its comment) are
reached through markdownSurface (public/js/surface-markdown.js), so that
a visual editor surface can take the textarea's place: no other file
names their ids, and the files that hand a field to the surface don't
read or change it as a textarea.

What is kept in the browser's storage has a key that starts with "zone",
and is read only after another user's was removed (js/editcopy.js).

Every write has a row in tests/e2e/writes.py, which is run refused and
unanswered, or a reason why not (WRITES_WITHOUT_A_ROW).

The modules' imports have no cycle: in one, a module runs before what it
imports, and a call made while it is set up throws.
"""

import ast
import json
import os
import re
import shutil
import subprocess
from collections import Counter

import pytest

from tests.settings import REPO

# Left out of ./run.sh test in CI (Guards in docs/spec/testing.md).
pytestmark = pytest.mark.guard

PUBLIC = REPO / "public"
SOURCES = (sorted(PUBLIC.glob("*.js")) + sorted((PUBLIC / "js").glob("*.js"))
           + sorted((PUBLIC / "js" / "visual").glob("*.js")))

# Where the tools image has ESLint (Containerfile.tools); ZONE_ESLINT names
# another, and one on the PATH is taken too.
IMAGE_ESLINT = "/opt/zonewiki-lint/node_modules/.bin/eslint"


def _eslint() -> str | None:
    for path in (os.environ.get("ZONE_ESLINT"), IMAGE_ESLINT):
        if path and os.path.exists(path):
            return path
    return shutil.which("eslint")


def _lint(*args, text=None) -> subprocess.CompletedProcess:
    eslint = _eslint()
    if eslint is None:
        pytest.skip("ESLint not installed (the tools image has it: ./run.sh test)")
    return subprocess.run([eslint, "--no-config-lookup", "-c", "tests/eslint/eslint.config.mjs", "--max-warnings", "0", *args],
                          cwd=REPO, input=text, capture_output=True, text=True)


def test_the_browsers_code_passes_eslint():
    out = _lint(*[str(p.relative_to(REPO)) for p in SOURCES])
    assert out.returncode == 0, out.stdout + out.stderr


# A write past js/pagewrite.js names no user of its page, and one that takes
# options the rule can't read may be one.
@pytest.mark.parametrize("line, name, refused", [
    ("fetch('/x', { method: 'POST' });", "git.js", True), ("fetch('/x', { 'method': 'PUT' });", "git.js", True),
    ("window.fetch('/x', { method: 'POST' });", "git.js", True), ("globalThis.fetch('/x', { body, method });", "git.js", True),
    ("fetch('/x', opts);", "git.js", True), ("fetch('/x', { ...opts });", "git.js", True), ("fetch(...opts);", "git.js", True),
    ("fetch('/x', { [method]: body });", "git.js", True),
    ("fetch(new Request('/x', { method: 'POST' }));", "git.js", True), ("fetch(new window.Request('/x', opts));", "importform.js", True),
    ("new window.XMLHttpRequest();", "git.js", True), ("navigator.sendBeacon('/x', body);", "git.js", True),
    ("fetch('/x', { method: 'POST' });", "importform.js", True), ("new window.XMLHttpRequest();", "importform.js", False),
    ("fetch('/x', { method, ...opts });", "pagewrite.js", False),
    ("fetch('/x');", "git.js", False), ("fetch('/x', { headers: opts });", "git.js", False),
    ("fetch('/x', { cache: 'no-store', signal: opts });", "git.js", False)])
def test_eslint_refuses_a_write_that_names_no_user(line, name, refused):
    planted = "const [body, method, opts] = [1, 'POST', {}];\nexport const used = [body, method, opts];\n" + line + "\n"
    out = _lint("--stdin", "--stdin-filename", f"public/js/{name}", text=planted)
    assert (out.returncode != 0) is refused, out.stdout + out.stderr
    assert not refused or "sendWrite" in out.stdout and "no-restricted-syntax" in out.stdout, out.stdout


# TypeScript's check, beside ESLint in the tools image; ZONE_TSC names another.
IMAGE_TSC = "/opt/zonewiki-lint/node_modules/.bin/tsc"
TSCONFIG = REPO / "tests" / "eslint" / "tsconfig.json"


def _tsc() -> str:
    """Where tsc is; a test without one skips, but not in the tools image,
    where it belongs beside ESLint: an image without it would check nothing."""
    for path in (os.environ.get("ZONE_TSC"), IMAGE_TSC, shutil.which("tsc")):
        if path and os.path.exists(path):
            return path
    if os.path.exists(IMAGE_ESLINT):
        pytest.fail(f"the tools image has ESLint but no tsc ({IMAGE_TSC}): build it anew")
    pytest.skip("TypeScript not installed (the tools image has it: ./run.sh test)")


def _type_check(config) -> subprocess.CompletedProcess:
    return subprocess.run([_tsc(), "-p", str(config), "--pretty", "false"],
                          cwd=REPO, capture_output=True, text=True)


def test_the_task_files_pass_the_type_check():
    out = _type_check(TSCONFIG)
    assert out.returncode == 0, out.stdout + out.stderr


def test_the_task_files_ask_for_the_type_check():
    # tsc reads a file of its list without this first line but says nothing
    # of it, and passes.
    files = [(TSCONFIG.parent / name).resolve() for name in json.loads(TSCONFIG.read_text(encoding="utf-8"))["files"]]
    assert set(files) >= {PUBLIC / "tasks-core.js", PUBLIC / "js" / "taskdata.js", PUBLIC / "js" / "tasklistrules.js", PUBLIC / "js" / "tasknames.js",
                          PUBLIC / "js" / "taskutil.js", PUBLIC / "js" / "html.js"}
    for path in files:
        text = path.read_text(encoding="utf-8")
        assert text.startswith("// @ts-check\n") and "@ts-nocheck" not in text, path.name


@pytest.mark.parametrize("use, error", [
    ("due_date", None), ("due_date?.length", None),
    ("due_dat", "'due_dat'"), ("due_date.length", "possibly 'null'")])
def test_the_type_check_finds_a_misspelled_task_field_and_a_null(tmp_path, use, error):
    # With the config's own settings: a check switched off by them, or no
    # longer strict about null, would pass every file.
    (tmp_path / "planted.js").write_text(
        "// @ts-check\n"
        f"/** @param {{import('{PUBLIC}/tasks-core.js').Task}} task */\n"
        f"export const due = task => task.{use};\n", encoding="utf-8")
    config = tmp_path / "tsconfig.json"
    config.write_text(json.dumps({"extends": str(TSCONFIG), "files": ["planted.js"]}), encoding="utf-8")
    out = _type_check(config)
    assert (out.returncode == 0) is (error is None), out.stdout + out.stderr
    assert error is None or "planted.js(3," in out.stdout and error in out.stdout, out.stdout


def test_every_script_is_linted():
    # The config names the files by pattern: one in a new folder of public/
    # would be read by nobody.
    found = {p for p in PUBLIC.rglob("*.js") if "vendor" not in p.relative_to(PUBLIC).parts}
    assert found == set(SOURCES), sorted(str(p.relative_to(REPO)) for p in found ^ set(SOURCES))


# HTML set from text: an assignment to innerHTML or outerHTML (= or +=,
# also el['innerHTML']), insertAdjacentHTML, document.write,
# createContextualFragment, setHTMLUnsafe, parseHTMLUnsafe and an iframe's
# srcdoc (a document of the page's own origin). Not
# counted: the empty text, which clears an element; nor html.js's
# putHtml, the one setter, which takes HTML that html`` escaped.
HTML_FROM_TEXT = re.compile(
    r"(?:\.(?:innerHTML|outerHTML)|\[\s*['\"`](?:innerHTML|outerHTML)['\"`]\s*\])\s*\+?=(?!=)(?=\s*(?P<value>[^\n]*))"
    r"|\.insertAdjacentHTML\s*\(|\bdocument\.write(?:ln)?\s*\(|\.createContextualFragment\s*\("
    r"|\b(?:setHTMLUnsafe|parseHTMLUnsafe)\s*\(|\.srcdoc\s*=(?!=)|['\"`]srcdoc['\"`]\s*,")
FIXED = re.compile(r"(''|\"\"|``)\s*;")
SETTER = PUBLIC / "js" / "html.js"

# Today's count per file. A number only goes down: lower it with the code,
# take the line out at zero. Empty now (every place builds with html`` and
# putHtml), and kept: the check refuses a new place.
HTML_FROM_TEXT_TODAY: dict[str, int] = {}

# trusted(): someone else's HTML (the server's, a library's) let in as it
# is, the call saying beside it who sanitized it. Counted the same way:
# the list grows only in the commit that moves a place off
# HTML_FROM_TEXT_TODAY onto it, and goes down after.
TRUSTED = re.compile(r"\btrusted\s*\(")
TRUSTED_TODAY = {
    "js/actions.js": 1,
    "js/editor.js": 1,
    "js/figures.js": 1,
    "js/pagemenu.js": 1,   # a share link made: its address and the links, as the server's template draws them
    "js/search.js": 3,
    "js/taskcomments.js": 1,
    "js/tasknotes.js": 1,
    "js/taskrender.js": 1,
    "js/tasktexts.js": 1,
    "js/taskutil.js": 2,
}

# A whole page of the server's parsed to take nodes from (DOMParser): Go's
# html/template escaped it, but a new one is another door for HTML.
PARSED = re.compile(r"\.parseFromString\s*\(")
PARSED_TODAY = {
    # The sidebar's lines after a pin (pinned_lines, lists_drawn), which only the server's template draws.
    "js/navedit.js": 1,
    "js/discuss.js": 1,
    "js/notifications.js": 1,
    "js/page.js": 1,
    "js/updates.js": 1,
    # Clipboard HTML comes as text: parsed inert to clean it (cleanPastedHTML)
    # and to see whether it holds text (htmlHasText). Nothing of it is put in the page.
    "js/visual/paste.js": 1,
    "js/visual/htmltext.js": 1,
}


def _code(text: str) -> str:
    return re.sub(r"^\s*//.*$", "", text, flags=re.M)


def _html_from_text(text: str) -> int:
    return sum(1 for m in HTML_FROM_TEXT.finditer(_code(text))
               if m.group("value") is None or not FIXED.match(m.group("value")))


def _counted(pattern: re.Pattern):
    return lambda text: len(pattern.findall(_code(text)))


@pytest.mark.parametrize("what, count, today, fix", [
    ("HTML set from text (innerHTML =, outerHTML =, insertAdjacentHTML, document.write)", _html_from_text,
     HTML_FROM_TEXT_TODAY, "Build the elements (document.createElement, textContent) or the HTML with "
     "html`` and putHtml (public/js/html.js), which escape what they are handed."),
    ("trusted() HTML", _counted(TRUSTED), TRUSTED_TODAY,
     "Pass text to html``; trusted() is for HTML the server or a library made safe, moved here "
     "off HTML_FROM_TEXT_TODAY."),
    ("A page parsed from text (DOMParser)", _counted(PARSED), PARSED_TODAY,
     "Fetch what is needed as JSON, or build it with html``."),
], ids=["html_from_text", "trusted", "parsed"])
def test_html_is_put_together_as_text_no_more_than_today(what, count, today, fix):
    found = {str(p.relative_to(PUBLIC)): n for p in SOURCES
             if p != SETTER and (n := count(p.read_text(encoding="utf-8")))}
    if os.environ.get("ZONE_GUARD_LIST"):
        print("\n".join(f'    "{name}": {n},' for name, n in sorted(found.items())))
    more = {name: (n, today.get(name, 0)) for name, n in found.items() if n > today.get(name, 0)}
    assert not more, f"{what} in more places than today, as file: (now, today): {more}. {fix}"
    fewer = {name: (found.get(name, 0), n) for name, n in today.items() if found.get(name, 0) < n}
    assert not fewer, (
        f"{what}: fewer than the list says, as file: (now, listed): {fewer}. "
        f"The numbers only go down: lower them here, and take a file out at zero.")


def test_the_count_tells_fixed_markup_from_text():
    count = _html_from_text
    assert count("el.innerHTML = '';\n// el.innerHTML = x;\n") == 0
    assert count("el.innerHTML = CHECK_ICON;\n") == 1
    assert count("if (el.innerHTML === html) return;\nconst was = el.innerHTML;\n") == 0
    assert count("el.innerHTML = '<b>' + name + '</b>';") == 1
    assert count("el.innerHTML = `<b>${name}</b>`;\nel.innerHTML += html;\nel.outerHTML = html;\n") == 3
    assert count("el.insertAdjacentHTML('beforeend', html);\nel.innerHTML =\n  rows.join('');\n") == 2
    assert count("el.innerHTML = ''; el.innerHTML = html;") == 1
    assert count("document.write(x);\ndocument.writeln(x);\nrange.createContextualFragment(x);\n") == 3
    assert count("el['innerHTML'] = x;\nel[\"outerHTML\"] += x;\nel.setHTMLUnsafe(x);\nDocument.parseHTMLUnsafe(x);\n"
                 "frame.srcdoc = x;\nframe.setAttribute('srcdoc', x);\n") == 6
    assert count("putHtml(el, html`<b>${name}</b>`);\nputHtml(el, trusted(text));\n") == 0
    trusted = _counted(TRUSTED)
    assert trusted("putHtml(el, trusted(text));\n// trusted(x)\nconst untrusted = 1;\n") == 1
    assert _counted(PARSED)("new DOMParser().parseFromString(text, 'text/html');") == 1


# The ids of the three markdown fields, in any spelling that writes one
# whole: a selector, getElementById, a string the dialog's suffix is
# added to ('task-edit-desc' + sfx). Not their neighbours'
# (task-edit-comment-box).
SURFACE_FIELD_IDS = re.compile(r"(?<![\w-])(editor-textarea|task-edit-desc|task-edit-comment)(?![\w-])")
# The files that may name an id: the surface, and the helpers it hands
# the textarea to.
SURFACE_FIELD_ID_OWNERS = {"js/surface-markdown.js", "js/mdedit.js", "js/completion.js"}
# The files that may use the textarea as one: those, and the element
# helpers they call with it (named by none of the field variables).
SURFACE_FIELD_OWNERS = SURFACE_FIELD_ID_OWNERS | {"js/util.js", "js/tasklist.js"}
# The files that look a field up to hand it to markdownSurface (tasks.js
# hands the notes on as app.descTextarea), and taskfields.js, which has
# the notes as app.notesSurface, with taskedit.js, which saves them: no
# execCommand there at all.
SURFACE_FIELD_CALLERS = {"tasks.js", "js/editor.js", "js/tasknotes.js", "js/taskcomments.js",
                         "js/taskfields.js", "js/taskedit.js"}
# The lines that may name an id, each whole (stripped): the lookup alone.
# An entry that matches no line fails, so the list keeps to today's.
SURFACE_FIELD_IDS_ALLOWED = {
    ("js/editor.js", "const editorTextarea = document.getElementById('editor-textarea');"),
    ("tasks.js", "const descTextarea = document.getElementById('task-edit-desc' + sfx);"),
    ("js/taskcomments.js",
     "const commentSurface = markdownSurface(document.getElementById('task-edit-comment' + app.sfx), "
     "{ tabIndents: false, page: () => app.taskTextPage(), "
     "...app.formUploads });"),
}
# The field as a textarea, outside its owners: the variable that holds it
# (editorTextarea, descTextarea, app.descTextarea) or a surface's element,
# then (across a line break too) a textarea's property, by its name or in
# brackets; that value handed to another name (=, =>), so no alias can
# start, or the element destructured from a surface.
FIELD_HOLDER = r"(?:\b(?:editorTextarea|descTextarea)\b|\.\s*element\b)"
FIELD_PROPERTY = r"(?:value|selectionStart|selectionEnd|setSelectionRange|setRangeText|readOnly|disabled)"
SURFACE_FIELD_AS_TEXTAREA = re.compile(
    FIELD_HOLDER + r"\s*\??\.?\s*(?:\.\s*" + FIELD_PROPERTY + r"\b|\[\s*['\"`]" + FIELD_PROPERTY + r"['\"`]\s*\])"
    r"|(?<![=!<>])=>?\s*[\w$.?]*?" + FIELD_HOLDER + r"(?!\s*(?:\??\.|\[|\())"
    r"|\{[^{}]*\belement\b[^{}]*\}\s*=(?![=>])")
EXEC_COMMAND = re.compile(r"\bexecCommand\b")


def _surface_field_reaches(name: str, text: str) -> list[str]:
    code = _code(text)   # comment lines blanked, the line numbers kept
    lines = code.splitlines()
    allowed = {part for f, part in SURFACE_FIELD_IDS_ALLOWED if f == name}
    hits = []
    if name not in SURFACE_FIELD_ID_OWNERS:
        hits += [m.start() for m in SURFACE_FIELD_IDS.finditer(code)]
    if name not in SURFACE_FIELD_OWNERS:
        hits += [m.start() for m in SURFACE_FIELD_AS_TEXTAREA.finditer(code)]
    if name in SURFACE_FIELD_CALLERS:
        hits += [m.start() for m in EXEC_COMMAND.finditer(code)]
    found = {}
    for at in hits:
        n = code.count("\n", 0, at)
        line = lines[n].strip()
        if not (SURFACE_FIELD_IDS.search(line) and line in allowed and not SURFACE_FIELD_AS_TEXTAREA.search(line)):
            found[n] = f"{name}:{n + 1}: {line}"
    return [found[n] for n in sorted(found)]


def test_the_markdown_fields_are_reached_through_the_surface():
    """Outside the surface and its helpers no file names the page editor's,
    the task notes' or the comment's id, but where it looks the field up to
    hand it to markdownSurface; and the files that do (with taskfields.js and taskedit.js)
    use the surface's getText, setText, setReadOnly, disabled …, never the
    textarea's value, selection, execCommand, readOnly or disabled."""
    texts = {str(p.relative_to(PUBLIC)): p.read_text(encoding="utf-8") for p in SOURCES}
    # Nothing found to read is no pass.
    assert SURFACE_FIELD_OWNERS | SURFACE_FIELD_CALLERS <= texts.keys() and len(texts) > 50, sorted(texts)
    found = [line for name, text in texts.items() for line in _surface_field_reaches(name, text)]
    assert not found, (
        "reach the markdown fields through markdownSurface (public/js/surface-markdown.js): getText, "
        "setText, applyText, setReadOnly, disabled …; add a member there if one is missing:\n"
        + "\n".join(found))
    stale = [(f, part) for f, part in SURFACE_FIELD_IDS_ALLOWED
             if not any(line.strip() == part for line in texts[f].splitlines())]
    assert not stale, f"SURFACE_FIELD_IDS_ALLOWED names lines that are gone; take them out: {stale}"


def test_the_surface_guard_tells_a_reach_from_its_neighbours():
    reach = _surface_field_reaches
    assert reach("js/page.js", "q('#editor-textarea').focus();")
    assert reach("js/page.js", 'el.querySelector("[id=task-edit-desc]");')
    assert reach("js/page.js", "document.getElementById('task-edit-comment' + sfx);")
    assert reach("js/editor.js", "const x = document.getElementById('editor-textarea').value;")
    assert not reach("js/page.js", "byId('task-edit-comment-box' + sfx); byId('task-edit-description');")
    assert not reach("js/page.js", "  // the editor-textarea\n")
    assert not reach("js/mdedit.js", "q('#editor-textarea'); textarea.value = x;")
    for line in ("editorTextarea.value = t;", "app.descTextarea.selectionStart", "descTextarea?.readOnly",
                 "surface.element.setSelectionRange(0, 0);", "s.element.disabled = true;",
                 "document.execCommand('insertText', false, t);"):
        assert reach("js/taskfields.js", line), line
    assert not reach("js/taskfields.js", "commentSurface.disabled = true; app.notesSurface.setReadOnly(r);")
    assert not reach("js/page.js", "input.value = x; document.execCommand('copy');")
    # Any file but the surface's own, an alias, brackets, a line break.
    for line in ("app.descTextarea.value = '';", "const ta = notesSurface.element;", "let ta; ta = app.descTextarea;",
                 "const { element } = app.notesSurface;", "const { element: ta } = s;", "x.element['value']",
                 'editorTextarea["selectionStart"]', "app.descTextarea\n  .value", "f = () => s.element;"):
        assert reach("js/taskkeys.js", line), line
    assert reach("js/util.js", "q('#editor-textarea');")
    assert not reach("js/util.js", "textarea.value = x; ta.setSelectionRange(0, 0);")
    # An allowed line is allowed whole, nothing added to it.
    assert reach("js/editor.js", "const editorTextarea = document.getElementById('editor-textarea'); q('#task-edit-desc');")
    assert not reach("js/editor.js", "  const editorTextarea = document.getElementById('editor-textarea');")
    for line in ("isCommentField = node => commentSurface.element.contains(node);", "if (a === editorTextarea) b();",
                 "notesSurface = markdownSurface(app.descTextarea, {", "get descTextarea() { return descTextarea; },",
                 "notesSurface.element.hidden = show;"):
        assert not reach("js/tasknotes.js", line), line


def _keys_not_ours(source: str) -> list[str]:
    """What source writes to localStorage or sessionStorage under a key that
    isn't seen to start with "zone": there, or in the const that names it.
    And any use but a plain getItem, setItem or removeItem (the storage under
    another name, storage[key]): its key isn't seen. js/editcopy.js alone
    hands the storage on."""
    ours = re.findall(r"const (\w+) = (?:\([^=]*(?:= [\w.]+)?\) => )?['\"`]zone", source)
    unseen = re.findall(r"\b(?:local|session)Storage\b(?!\.(?:get|set|remove)Item\().{0,20}", re.sub(r"//.*", "", source))
    return unseen + [arg for arg in re.findall(r"\b(?:local|session)Storage\.setItem\(\s*(['\"`]?[\w$-]*)", source)
                     if not re.match(r"['\"`]zone", arg) and arg not in ours]


# A module named by import or export … from, at a statement's start; what
# stands in the braces may be anything, a comment too.
IMPORTED = re.compile(r"""(?:^|;|\*/)[ \t]*(?:import|export)\b\s*
                          (?:(?:[\w\s,*$]|\{[^}]*\}|/\*.*?\*/)+?(?<![\w$])from\s*)?
                          ['"](\.[^'"]+)['"]""", re.M | re.X)


def _imports(path) -> list:
    """The modules path imports, in their order (not import(), which runs later)."""
    return [(path.parent / name).resolve() for name in IMPORTED.findall(path.read_text())]


def _storage_before_emptied(entry) -> list[str] | None:
    """The modules using the browser's storage that run before
    js/editcopy.js, in the order the browser runs entry's imports; None
    where entry's don't reach it."""
    order: list = []
    walking: set = set()

    def run(path):
        if path in order or path in walking:
            return
        walking.add(path)
        for imported in _imports(path):
            run(imported)
        order.append(path)

    run(entry.resolve())
    editcopy = (PUBLIC / "js" / "editcopy.js").resolve()
    if editcopy not in order:
        return None
    return [p.name for p in order[:order.index(editcopy)] if re.search(r"\b(?:local|session)Storage\.", p.read_text())]


def test_what_the_browser_keeps_goes_with_its_user():
    """Sign out and the next user's first page remove the keys that start
    with "zone" (js/editcopy.js), before another module reads the storage:
    so every key does, and no module that uses the storage runs earlier."""
    assert _keys_not_ours("const A = 'zone-a';\nconst b = () => 'x' + 1;\n"
                          "localStorage.setItem(A, 1); sessionStorage.setItem(b(), 1); localStorage.setItem('seen', 1)") == ["b", "'seen"]
    for line in ("localStorage['seen'] = 1;", "localStorage.seen = 1;", "const s = window.localStorage;", "sessionStorage?.setItem('seen', 1);"):
        assert _keys_not_ours(line), line
    assert _keys_not_ours("// localStorage, one key\nlocalStorage.removeItem('zone-a'); sessionStorage.getItem(k);") == []
    assert {p.name: keys for p in SOURCES if p.name != "editcopy.js" and (keys := _keys_not_ours(p.read_text()))} == {}
    assert _storage_before_emptied(PUBLIC / "zonewiki.js") == []


def _import_cycle(sources) -> list:
    """The files along one cycle of the modules' imports, its first again
    at the end; [] without one."""
    done: set = set()

    def walk(path, trail):
        if path in trail:
            return [*trail[trail.index(path):], path]
        if path in done or path.is_relative_to(PUBLIC / "vendor"):
            return []
        cycle = next((c for q in _imports(path) if (c := walk(q, [*trail, path]))), [])
        done.add(path)
        return cycle

    return next((c for p in sources if (c := walk(p.resolve(), []))), [])


def test_the_modules_imports_have_no_cycle(tmp_path):
    """In a cycle one module runs before another it imports: a page with
    tasks once threw before it drew. What two modules need of each other
    goes to a third that imports neither (js/sharing.js)."""
    for name, text in {"a": "import './b.js';", "b": "import {\n  c,\n} from './c.js';", "c": "export { b } from './b.js';", "d": ""}.items():
        (tmp_path / f"{name}.js").write_text(text)
    assert [p.name for p in _import_cycle([tmp_path / "d.js", tmp_path / "a.js"])] == ["b.js", "c.js", "b.js"]
    (tmp_path / "c.js").write_text("import './d.js';")
    assert _import_cycle([tmp_path / "a.js"]) == []
    for line in ("import {\n  d,   // it's d; not e\n} from './d.js';", "import{d}from'./d.js';", "  import d, { e } from \"./d.js\";",
                 "import 'x'; import * as d from './d.js';", "import /* d */ d from './d.js';", "/* d */ import './d.js';", "export * from './d.js';"):
        (tmp_path / "a.js").write_text(line)
        assert _imports(tmp_path / "a.js") == [(tmp_path / "d.js").resolve()], line
    for line in ("// import './d.js';", "const d = await import('./d.js');", "/** @typedef {import('./d.js').D} D */", "export const from = './d.js';"):
        (tmp_path / "a.js").write_text(line)
        assert _imports(tmp_path / "a.js") == [], line
    cycle = _import_cycle(SOURCES)
    assert not cycle, "an import cycle: " + " -> ".join(str(p.relative_to(PUBLIC)) for p in cycle)


# Every write of a page script is tried refused, unanswered, and refused or
# taken once another dialog is open (tests/e2e/writes.py): a call has a row
# there, or stands here with its reason.
# By file and route: the path as written, * for what is put in, no query;
# where the path isn't written at the call, its expression.
# Not seen: another call of a script's own function around a writer (post in
# js/tasksettings.js), a form the browser posts itself (form.submit(),
# requestSubmit()), and the import's XMLHttpRequest (js/importform.js).
WRITERS = r"\b(?:sendWrite|sendJson|putTask)\b"
WRITES_WITHOUT_A_ROW = {
    "what the others are made of": [("js/util.js", "path"), ("js/util.js", "/api/tasks/*")],
    "the page editor's: editsim runs them under random faults": [
        ("js/editor.js", "autoSaveUrl"), ("js/editor.js", "/api/editor-choice"),
        ("js/editor.js", "/api/preview"), ("js/editorcalls.js", "url"), ("js/editorcalls.js", "*"),
        ("js/editorcalls.js", "*"), ("js/editcopy.js", "/api/save/*")],
    "a preview, which saves nothing": [
        ("js/page.js", "/api/preview"), ("js/tasknotes.js", "/api/render-notes"), ("js/tasktexts.js", "/api/render-notes")],
    "its 409 asks for another name; refused and unanswered in test_visual_editor.py and test_visual_paste.py": [
        ("js/uploads.js", "/api/upload")],
    "its own tests refuse it and leave it unanswered, with a user's mail set up (test_settings.py, test_report.py)": [
        ("js/notifications.js", "form.action"), ("js/report.js", "/api/report")],
    "its own test refuses it and leaves it unanswered, with share links switched on (e2e/test_share_links.py)": [
        ("js/pagemenu.js", "form.getAttribute('action')"), ("js/pagemenu.js", "button.dataset.revoke")],
    "sent once, as its dialog closes, with no press to try again: made and unanswered in test_task_refs.py": [
        ("js/taskdata.js", "/api/tasks/batch-delete")],
}


def _first_argument(code: str, at: int) -> tuple[str, list[str]]:
    """The argument that starts at `at`: its text, and the strings in it,
    each ${…} of a template as *."""
    strings, depth, i = [], 0, at
    while depth or code[i] not in ",)":
        c = code[i]
        if c in "'\"`":
            said, i = "", i + 1
            while code[i] != c:
                if c == "`" and code.startswith("${", i):
                    i = _end_of_insert(code, i + 2) + 1
                    said += "*"
                else:
                    said, i = said + code[i], i + 1
            strings.append(said)
        depth += (c in "([{") - (c in ")]}")
        i += 1
    return code[at:i], strings


def _end_of_insert(code: str, i: int) -> int:
    """Where the } is that closes the ${ whose inside starts at i."""
    while code[i] != "}":
        if code[i] == "`":
            i += 1
            while code[i] != "`":
                i = _end_of_insert(code, i + 2) + 1 if code.startswith("${", i) else i + 1
        i += 1
    return i


def _writes(text: str) -> list[str]:
    """The route of every write in a script; a writer named without being
    called (handed on, given another name) too, as its line: its calls
    wouldn't be seen."""
    code = re.sub(r"^import\b.*?;$", lambda m: m.group() if " as " in m.group() else "", _code(text), flags=re.M | re.S)
    code = re.sub(rf"^export (?:async function|function|const) {WRITERS}", "", code, flags=re.M)
    routes = []
    for m in re.finditer(WRITERS, code):
        if code[m.end():m.end() + 1] != "(":
            routes.append(code[code.rfind("\n", 0, m.start()) + 1:].split("\n")[0].strip())
        elif m.group() == "putTask":
            routes.append("/api/tasks/*")
        else:
            said, strings = _first_argument(code, m.end() + 1)
            paths = dict.fromkeys(re.sub(r"\?.*|(?<=\*)\*+", "", s) for s in strings if s[:1] in ("/", "*"))
            routes.append(" or ".join(paths) or said.strip())
    return routes


def _rows() -> list[tuple[str, str]]:
    """file and route of the rows of tests/e2e/writes.py, read, not
    imported: it needs a browser's helpers."""
    tree = ast.parse((REPO / "tests" / "e2e" / "writes.py").read_text(encoding="utf-8"))
    return [tuple(ast.literal_eval(a) for a in call.args[1:3]) for call in ast.walk(tree)
            if isinstance(call, ast.Call) and getattr(call.func, "id", "") == "Write"]


def test_every_write_has_a_row_or_a_reason():
    there = Counter((str(p.relative_to(PUBLIC)), route) for p in SOURCES for route in _writes(p.read_text(encoding="utf-8")))
    known = Counter(_rows()) + Counter(w for writes in WRITES_WITHOUT_A_ROW.values() for w in writes)
    assert not there - known, (
        f"writes no row tries: {sorted((there - known).elements())}. Give each a row in tests/e2e/writes.py, "
        "which runs it refused, unanswered and answered late")
    assert not known - there, f"rows, or lines of WRITES_WITHOUT_A_ROW, of writes that are gone: {sorted((known - there).elements())}"


@pytest.mark.parametrize("line, routes", [
    ("const res = await sendWrite('/api/x', { body });", ["/api/x"]),
    ("sendJson(`/api/x/${encodeURIComponent(id)}/notes${n ? `/${f({ n })}` : ''}?a=${b}`, body);", ["/api/x/*/notes*"]),
    ("sendWrite(on ? `/api/x?page=${f(on)}` : '/api/y', {});", ["/api/x or /api/y"]),
    ("putTask(id, { seen: true });", ["/api/tasks/*"]),
    ("sendWrite(form.action, { body });", ["form.action"]),
    ("ids.forEach(putTask);", ["ids.forEach(putTask);"]),
    ("import { sendJson as post } from './util.js';", ["import { sendJson as post } from './util.js';"]),
    ("import { sendJson } from './util.js';\n// sendJson('/api/x') writes.", []),
])
def test_the_write_guard_reads_the_route_of_a_write(line, routes):
    assert _writes(line) == routes
