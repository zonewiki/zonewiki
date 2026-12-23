"""The browser's links from where a text is (public/js/mdtext.js) against
the server's table of link cases.

go/internal/place/testdata/links.json holds how a wikilink resolves
(place.ResolveLink) and how a link to a page is written (place.LinkFor),
under each layout, from a page, a space, nowhere or no From; the Go tests
(place/links_test.go) hold place to it, this holds the JavaScript twin to
the same rows, in Node, and pins what the chips, follow and task titles
make of them (wikilinkHref, taskTitleLink).
"""

import functools
import json
import shutil
import subprocess
import tempfile
from pathlib import Path

import pytest

REPO = Path(__file__).resolve().parent.parent
TABLE = REPO / "go" / "internal" / "place" / "testdata" / "links.json"

pytestmark = pytest.mark.skipif(shutil.which("node") is None, reason="node not installed")

LAYOUTS = {"one": "one", "spaces": "spaces"}


@functools.cache
def _module() -> Path:
    # As .mjs files: an older Node only loads a file as an ES module by that
    # extension; mdtext.js imports layout.js, the copy the .mjs copy.
    work = Path(tempfile.mkdtemp(prefix="jslinks_"))
    js = REPO / "public" / "js"
    (work / "mdtext.mjs").write_text((js / "mdtext.js").read_text(encoding="utf-8").replace("./layout.js", "./layout.mjs"), encoding="utf-8")
    (work / "layout.mjs").write_text((js / "layout.js").read_text(encoding="utf-8"), encoding="utf-8")
    return work / "mdtext.mjs"


def run_js(body: str):
    """What the JavaScript body (with T, mdtext.js, and from(layout, row's
    from) in scope) writes as JSON with out(value)."""
    script = (
        f"const T = await import({json.dumps(_module().as_uri())});"
        "const from = (l, f) => 'page' in f ? T.fromPage(l, f.page) : 'space' in f ? T.fromSpace(l, f.space)"
        " : f.nowhere ? T.fromNowhere(l) : T.fromPage('none', '');"
        "const out = v => process.stdout.write(JSON.stringify(v));" + body
    )
    run = subprocess.run(["node", "--input-type=module", "-e", script], capture_output=True, text=True)
    assert run.returncode == 0, run.stderr
    return json.loads(run.stdout)


def _rows(section):
    table = json.loads(TABLE.read_text(encoding="utf-8"))
    return [(row, layout) for row in table[section] for layout in LAYOUTS if layout in row]


def test_every_links_row_resolves_as_the_go_side():
    rows = _rows("links")
    got = run_js(
        f"const rows = {json.dumps([[r, LAYOUTS[l]] for r, l in rows])};"
        "out(rows.map(([r, l]) => { const rel = T.resolveLink(from(l, r.from), r.link, p => (r.pages || []).includes(p));"
        " return { rel: rel ?? '', ok: rel !== null }; }));"
    )
    diffs = [(r["from"], r["link"], layout, g, {"rel": r[layout].get("rel", ""), "ok": r[layout].get("ok", False)})
             for (r, layout), g in zip(rows, got)
             if g != {"rel": r[layout].get("rel", ""), "ok": r[layout].get("ok", False)}]
    assert not diffs


def test_every_link_for_row_is_written_as_the_go_side():
    rows = _rows("linkFor")
    got = run_js(
        f"const rows = {json.dumps([[r, LAYOUTS[l]] for r, l in rows])};"
        "out(rows.map(([r, l]) => T.linkFor(from(l, r.from), r.written, r[l === 'one' ? 'one' : 'spaces'].rel)));"
    )
    diffs = [(r["from"], r["written"], layout, g, r[layout].get("want", ""))
             for (r, layout), g in zip(rows, got) if g != r[layout].get("want", "")]
    assert not diffs


def test_store_of_agrees_with_place():
    got = run_js(
        "out(['dev/x', 'main/a/b', '~/alice/home/x', '~/alice/index/x', '~/Alice/home/x', 'spaces/dev/x',"
        " 'private/x', 'dev', 'x'].map(r => T.storeOf('spaces', r)));"
    )
    assert got == [{"key": "dev", "inner": "x"}, {"key": "main", "inner": "a/b"},
                   {"key": "~/alice/home", "inner": "x"}, None, None, None, None, None, None]


def test_the_home_pages_are_known_in_each_layout():
    """What the search dialog's Recently visited leaves out: the wiki's home
    and a personal space's, not another space's or a folder's index."""
    rels = ["index", "main/index", "main/dev/index", "dev/index", "~/alice/home/index", "~/alice/journal/index",
            "~/alice/home/trips/index", "spaces/~/alice/index", "spaces/dev/index", "main/plans"]
    got = run_js(f"out(['one', 'spaces'].map(l => {json.dumps(rels)}.filter(r => T.opensAsHome(l, r))));")
    assert got == [["index", "spaces/~/alice/index"], ["main/index", "~/alice/home/index"]]


@pytest.mark.parametrize("layout,frm,inner,pages,want", [
    # OneStore: the slug, or the name as written where it is a page (as the server).
    ("one", {"page": "dev/p"}, "Meeting Notes", [], "/page/meeting-notes"),
    ("one", {"page": "dev/p"}, "Meeting Notes", ["Meeting Notes"], "/page/Meeting%20Notes"),
    ("one", {"page": "dev/p"}, "Idea#Run it|go", [], "/page/idea#run-it"),
    ("one", {"page": "dev/p"}, "#Top", [], "#top"),
    ("one", {"page": "dev/p"}, "???", [], "/page/"),
    ("one", {}, "idea", [], None),
    # SpaceStores: a bare link in the page's space, a "/"-led one in the space it names.
    ("spaces", {"page": "dev/p"}, "Idea", [], "/page/dev/idea"),
    ("spaces", {"page": "dev/p"}, "/main/Idea", [], "/page/main/idea"),
    ("spaces", {"page": "dev/p"}, "/~/alice/home/x", [], "/page/~/alice/home/x"),
    ("spaces", {"page": "dev/p"}, "/nospace", [], None),
    ("spaces", {"nowhere": True}, "idea", [], None),
    ("spaces", {"nowhere": True}, "/dev/idea", [], "/page/dev/idea"),
    ("spaces", {"space": "~/alice/home"}, "x|y", [], "/page/~/alice/home/x"),
])
def test_wikilink_href_from_where_the_text_is(layout, frm, inner, pages, want):
    got = run_js(f"out(T.wikilinkHref({json.dumps(inner)}, from({json.dumps(layout)}, {json.dumps(frm)}),"
                 f" p => {json.dumps(pages)}.includes(p)));")
    assert got["href"] == want


def test_a_task_titles_link_is_by_slug_and_its_space():
    # Task lists stay slug-only: a page of the written name is never asked.
    got = run_js("out([T.taskTitleLink('Meeting Notes', 'one', undefined), T.taskTitleLink('Meeting Notes', 'spaces', 'dev'),"
                 " T.taskTitleLink('/main/x', 'spaces', '~/bob/home'), T.taskTitleLink('x', 'spaces', undefined)]);")
    assert [g["href"] for g in got] == ["/page/meeting-notes", "/page/dev/meeting-notes", "/page/main/x", None]


def test_a_link_for_a_text_in_any_space_names_its_space():
    """Make task's "From [[page]]": the task may be in another space than the page."""
    got = run_js("""out([['one', 'notes/x'], ['spaces', 'main/notes'], ['spaces', '~/alice/home/idea'], ['spaces', ''], ['one', '']]
        .map(([l, rel]) => T.linkFromAnywhere(l, rel)));""")
    assert got == ["[[notes/x]]", "[[/main/notes]]", "[[/~/alice/home/idea]]", "", ""]
    # From a page of another space, each leads to the page it names.
    assert run_js("""out(['/main/notes', '/~/alice/home/idea'].map(p => T.resolveLink(T.fromPage('spaces', '~/bob/home/x'), p)));""") \
        == ["main/notes", "~/alice/home/idea"]


def test_discuss_links_the_page_from_a_task_in_any_space():
    """Discuss…'s link stands in a task's description, whose list's space it
    is read from: a bare main/garden there would be main/main/garden."""
    work = _module().parent
    src = (REPO / "public" / "js" / "discuss.js").read_text(encoding="utf-8")
    src = src.replace("./actions.js", "./actions.mjs").replace("./mdtext.js", "./mdtext.mjs").replace("./util.js", "./util.mjs")
    src = src.replace("./html.js", "./html.mjs").replace("./icons.js", "./icons.mjs")
    (work / "discuss.mjs").write_text(src, encoding="utf-8")
    (work / "actions.mjs").write_text("export const sharingOn = () => false, openNewTask = null, openTaskHere = null;\n", encoding="utf-8")
    (work / "util.mjs").write_text("export const showToast = null;\n", encoding="utf-8")
    (work / "html.mjs").write_text("export const putHtml = null;\n", encoding="utf-8")
    (work / "icons.mjs").write_text("export const ICONS = {};\n", encoding="utf-8")

    def links(layout):
        return run_js(
            f"globalThis.document = {{ body: {{ dataset: {{ layout: '{layout}' }} }}, querySelector: () => null,"
            " querySelectorAll: () => [], addEventListener() {} };"
            f"const D = await import({json.dumps((work / 'discuss.mjs').as_uri())});"
            "const h = (id, textContent) => ({ id, cloneNode: () => ({ querySelectorAll: () => [], textContent }) });"
            "out([D.linkTo('main/garden'), D.linkTo('dev/plan', h('beds', 'Beds')), D.linkTo('dev/plan', h('beds-1', 'Beds'))]);")
    assert links("spaces") == ["[[/main/garden]]", "[[/dev/plan#Beds]]", "[Beds](/page/dev/plan#beds-1)"]
    assert links("one") == ["[[main/garden]]", "[[dev/plan#Beds]]", "[Beds](/page/dev/plan#beds-1)"]


@functools.cache
def _completion() -> Path:
    # completion.js as .mjs beside the mdtext copy, actions.js stubbed (it
    # reaches the page's DOM on import).
    work = _module().parent
    js = REPO / "public" / "js"
    src = (js / "completion.js").read_text(encoding="utf-8")
    src = src.replace("./actions.js", "./actions.mjs").replace("./mdtext.js", "./mdtext.mjs").replace("./layout.js", "./layout.mjs")
    (work / "completion.mjs").write_text(src, encoding="utf-8")
    (work / "actions.mjs").write_text("export const sharingOn = () => false;\n", encoding="utf-8")
    return work / "completion.mjs"


def offers_6b4(layout: str, pages: list, q: str, found: list, page: str):
    """newPageOffers(q, found, {page}) with the body's layout and /api/pages
    answering pages."""
    script = (
        f"globalThis.document = {{ body: {{ dataset: {json.dumps({'layout': layout} if layout == 'spaces' else {})} }} }};"
        f"globalThis.fetch = async () => ({{ json: async () => {json.dumps(pages)} }});"
        f"const C = await import({json.dumps(_completion().as_uri())});"
        "C.loadWikiPages(); await new Promise(r => setTimeout(r, 0));"
        f"process.stdout.write(JSON.stringify(C.newPageOffers({json.dumps(q)}, {json.dumps(found)}, {{ page: {json.dumps(page)} }})));"
    )
    run = subprocess.run(["node", "--input-type=module", "-e", script], capture_output=True, text=True)
    assert run.returncode == 0, run.stderr
    return json.loads(run.stdout)


def test_new_page_offers_write_each_page_as_linked_from_its_space():
    # One store: as offered before, the folder named in full, slugs as found.
    one = offers_6b4("one", ["spaces/~/alice/x", "idea"], "Idea", ["idea"], "spaces/~/alice/x")
    assert one[0] == "idea"
    assert one[1]["value"] == "spaces/~/alice/idea|Idea"
    # A store per space: the new page by its name in its own space, the
    # shared one as /main/…, a found page as written from the space.
    pages = ["dev/x", "dev/notes", "main/other"]
    spaced = offers_6b4("spaces", pages, "Idea", ["dev/notes", "main/other"], "dev/x")
    assert spaced[0]["value"] == "idea|Idea" and spaced[0]["meta"] == "dev/idea"
    assert spaced[1]["value"] == "/main/idea|Idea"
    assert spaced[2] == {"value": "notes", "label": "👥 dev/notes"}
    assert spaced[3]["value"] == "/main/other"
    # The main space offers no new page of its own; an existing one isn't offered.
    assert offers_6b4("spaces", ["main/x"], "x", ["main/x"], "main/x") == [{"value": "x", "label": "main/x"}]


def test_a_made_spaces_page_is_marked_where_it_is_offered():
    # 👥: others read it. Every made space's page, in each way it is offered;
    # never the main space's, a personal nor a private space's, one called as
    # a made space included.
    rels = ["dev/x", "a-1/y/z", "main/x", "main/dev/x", "~/alice/home/x", "~/alice/dev/x"]
    marked = ["👥 dev/x", "👥 a-1/y/z", *rels[2:]]
    assert completion_fix1("spaces", [], f"out({json.dumps(rels)}.map(C.pageLabel));") == marked
    assert [o["label"] for o in offers_6b4("spaces", rels, "", rels, "~/alice/home/n")] == marked
    assert completion_fix1("one", [], "out(['spaces/dev/x', 'dev/x', 'spaces/~/alice/x'].map(C.pageLabel));") == ["👥 spaces/dev/x", "dev/x", "spaces/~/alice/x"]


@pytest.mark.parametrize("layout, folder, name, date, want", [
    # The rows of TestPromotedSlugCutsTheSpaceKeyFirst (go/internal/place/stores_test.go).
    ("one", "Folder X", "My/Note", "2026-01-02", "folder-x/2026-01-02_my-note"),
    ("one", "", "n", "", "n"),
    ("spaces", "~/alice/home", "My Note", "", "~/alice/home/my-note"),
    ("spaces", "~/alice/journal/Sub F", "My/Note", "2026-01-02", "~/alice/journal/sub-f/2026-01-02_my-note"),
    ("spaces", "dev/", "N", "", "dev/n"),
    ("spaces", "", "N", "", "main/n"),
    ("spaces", " / ", "N", "2026-01-02", "main/2026-01-02_n"),
    ("spaces", "~/alice/home", "", "", ""),
    ("spaces", "~/Alice/home", "N", "", ""),
    ("spaces", "ops/../dev", "N", "", ""),
])
def test_a_notes_new_name_is_previewed_as_the_server_makes_it(layout, folder, name, date, want):
    assert run_js(f"out(T.promotedSlug({json.dumps(layout)}, {json.dumps(folder)}, {json.dumps(name)}, {json.dumps(date)}));") == want


def test_every_preview_names_the_page_it_renders_for():
    # A bare /api/preview resolves from no space (fail-closed): each caller
    # sends ?page= whenever it renders for a page, and a task's notes the
    # list the task is going to (note_lists), whose space links resolve from.
    js = REPO / "public" / "js"
    calls = [(p.name, line) for p in js.rglob("*.js") for line in p.read_text(encoding="utf-8").splitlines() if "fetch(" in line and "/api/preview" in line]
    assert calls
    for name, line in calls:
        assert "/api/preview?page=" in line, f"{name}: {line.strip()}"


def completion_fix1(layout: str, pages: list, body: str):
    """What the JavaScript body (with C, completion.js, in scope, the body's
    layout and /api/pages answering pages) writes as JSON with out(value)."""
    script = (
        f"globalThis.document = {{ body: {{ dataset: {json.dumps({'layout': layout} if layout == 'spaces' else {})} }} }};"
        f"globalThis.fetch = async () => ({{ json: async () => {json.dumps(pages)} }});"
        f"const C = await import({json.dumps(_completion().as_uri())});"
        "C.loadWikiPages(); await new Promise(r => setTimeout(r, 0));"
        "const out = v => process.stdout.write(JSON.stringify(v));" + body
    )
    run = subprocess.run(["node", "--input-type=module", "-e", script], capture_output=True, text=True)
    assert run.returncode == 0, run.stderr
    return json.loads(run.stdout)


@pytest.mark.parametrize("layout, pages, shared, group, mine", [
    ("one", ["xe", "spaces/~/alice/secret-e", "spaces/dev/plan-e"], "xe", "spaces/dev/x", "spaces/~/alice/y"),
    ("spaces", ["main/xe", "~/alice/home/secret-e", "dev/plan-e"], "main/xe", "dev/x", "~/alice/home/y"),
])
def test_completion_offers_only_what_every_reader_of_the_text_sees(layout, pages, shared, group, mine):
    # On a shared page no private page and no group's; on a group's page
    # that group's (first) and the shared ones; on a private page all.
    got = completion_fix1(layout, pages, "out([%s].map(p => C.pageMatches('e', { page: p })));"
                          % ", ".join(json.dumps(p) for p in (shared, group, mine, None)))
    assert got[0] == [pages[0]]
    assert got[1] == [pages[2], pages[0]]
    assert sorted(got[2]) == sorted(pages) and sorted(got[3]) == sorted(pages)


def test_main_holds_and_in_user_folder_agree_with_place():
    # Their twins in place/folders.go, by the rows testdata/folders.json
    # records for both layouts.
    table = json.loads((TABLE.parent / "folders.json").read_text(encoding="utf-8"))
    rows = [r for r in table["rows"] if r["fn"] in ("MainHolds", "InUserFolder")]
    assert rows
    fns = {"MainHolds": "mainHolds", "InUserFolder": "inUserFolder"}
    got = run_js("out(%s.map(([fn, l, p]) => T[fn](l, p)));" % json.dumps(
        [[fns[r["fn"]], l, r["in"][0]] for r in rows for l in LAYOUTS]))
    want = [r[l][0] for r in rows for l in LAYOUTS]
    bad = [(r["fn"], l, r["in"][0]) for (r, l), g, w in zip([(r, l) for r in rows for l in LAYOUTS], got, want) if g != w]
    assert not bad


def test_a_text_of_no_ones_page_under_a_store_per_space_writes_no_link():
    # Its From is the zero one, which writes none: no page offered as a bare
    # rel, no new page in a OneStore folder.
    got = completion_fix1("spaces", ["main/i", "spaces/~/alice/i"], "out(C.newPageOffers('i', ['main/i'], { page: 'spaces/~/alice/task' }));")
    assert got == []


def test_a_tasks_text_completes_from_the_tasks_space():
    tasks = "[[{space: '~/alice/journal'}, '%s', true], [{space: 'dev'}, '%s', false], [null, '%s', true], [null, '%s', false]]"
    body = "out(%s.map(a => C.taskTextPage(...a)));"
    assert completion_fix1("spaces", [], body % (tasks % (("~/alice/home",) * 4))) == ["~/alice/journal/task", "dev/task", "~/alice/home/task", ""]
    assert completion_fix1("one", [], body % (tasks % (("spaces/~/alice",) * 4))) == ["spaces/~/alice/task", "", "spaces/~/alice/task", ""]
    # A private space's task writes a page of the personal space with its space.
    got = completion_fix1("spaces", ["~/alice/home/idea"], "out(C.newPageOffers('idea', ['~/alice/home/idea'], { page: C.taskTextPage({space: '~/alice/journal'}, '~/alice/home', true) }));")
    assert {"value": "/~/alice/home/idea", "label": "~/alice/home/idea"} in got


def test_a_moved_tasks_text_completes_from_the_list_chosen():
    # The dialog's List field names another list than the task's: its saved
    # space no longer counts, the chosen list's privacy does (isPrivate).
    body = "out([C.taskTextPage({space: '~/alice/home'}, '~/alice/home', false, true), C.taskTextPage({space: 'dev'}, '~/alice/home', true, true), C.taskTextPage({space: 'dev'}, '~/alice/home', false, false)]);"
    assert completion_fix1("spaces", [], body) == ["", "~/alice/home/task", "dev/task"]
    got = completion_fix1("spaces", ["~/alice/journal/je", "main/e"], "out(C.pageMatches('e', { page: C.taskTextPage({space: '~/alice/home'}, '~/alice/home', false, true) }));")
    assert got == ["main/e"]


def test_a_new_or_moved_tasks_text_completes_from_the_chosen_lists_space():
    # The list's choice names its space's store (listChoice "store", under a
    # store per space only): a private space's list completes from that
    # space, not the personal one; a group's list from the group's, not only
    # main. Without a store (one store, an older choice) as before.
    body = ("out([C.taskTextPage(null, '~/alice/home', true, true, '~/alice/journal'),"
            " C.taskTextPage({space: '~/alice/home'}, '~/alice/home', false, true, 'dev'),"
            " C.taskTextPage({space: 'dev'}, '~/alice/home', false, false, 'ops'),"
            " C.taskTextPage(null, '~/alice/home', false, true, undefined),"
            " C.taskTextPage(null, '~/alice/home', true, true, 'spaces/x')]);")
    assert completion_fix1("spaces", [], body) == ["~/alice/journal/task", "dev/task", "dev/task", "", "~/alice/home/task"]
    assert completion_fix1("one", [], body.replace("~/alice/home", "spaces/~/alice")) == ["spaces/~/alice/task", "", "", "", "spaces/~/alice/task"]
    got = completion_fix1("spaces", ["dev/de", "main/e", "ops/oe"], "out(C.pageMatches('e', { page: C.taskTextPage(null, '', false, true, 'dev') }));")
    assert got == ["dev/de", "main/e"]


@functools.cache
def _tasknotes() -> Path:
    # tasknotes.js as .mjs beside the completion copy; what reaches the DOM
    # or the field's editor stubbed: the surface hands back what it is given.
    work = _completion().parent
    js = REPO / "public" / "js"
    src = (js / "tasknotes.js").read_text(encoding="utf-8")
    for name in ("surface-markdown", "mdtext", "figures", "html", "tasktexts", "completion", "taskutil"):
        src = src.replace(f"./{name}.js", f"./{name}.mjs")
    (work / "tasknotes.mjs").write_text(src, encoding="utf-8")
    (work / "surface-markdown.mjs").write_text(
        "export const markdownSurface = (el, opts) => (globalThis.surfaceOpts = opts, { getText: () => 'see [[x]]', focus() {}, fit() {},"
        " element: { hidden: false, offsetHeight: 10, addEventListener() {} } });\n", encoding="utf-8")
    (work / "figures.mjs").write_text("export const renderFigures = () => {};\n", encoding="utf-8")
    (work / "taskutil.mjs").write_text("export const showNotice = () => {};\n", encoding="utf-8")
    (work / "html.mjs").write_text("export const html = () => ''; export const putHtml = () => {}; export const trusted = x => x;\n", encoding="utf-8")
    (work / "tasktexts.mjs").write_text("".join(
        f"export const {name} = () => {{}};\n" for name in ("highlightIn", "plainHtml", "renderedHtml", "renderTexts", "textKey", "textOf")),
        encoding="utf-8")
    return work / "tasknotes.mjs"


def tasknotes_6b5(layout: str, task_id: str, going, private: bool):
    """What the task dialog's notes (tasknotes.js initTaskNotes) complete
    as if on (the surface's page) and send the preview as note_lists, for
    the task task_id ('' a new one) with the List field going to going
    (null: the task's own list) and the list chosen private or not."""
    script = (
        f"globalThis.document = {{ body: {{ dataset: {json.dumps({'layout': layout} if layout == 'spaces' else {})} }},"
        f" getElementById: id => ({{ 'task-edit-id': {{ value: {json.dumps(task_id)} }},"
        " 'task-edit-preview': { hidden: true, style: {}, focus() {}, addEventListener() {} } })[id] ?? null };"
        "let sent = null; globalThis.fetch = async (url, o) => { sent = JSON.parse(o.body); return { ok: false }; };"
        f"const N = await import({json.dumps(_tasknotes().as_uri())});"
        "const home = " + json.dumps("~/alice/home" if layout == "spaces" else "spaces/~/alice") + ";"
        "const app = { sfx: '', form: { querySelectorAll: () => [] }, descTextarea: {}, listSelect: { addEventListener() {} },"
        f" listGoing: () => {json.dumps(going)}, editPrivate: () => {json.dumps(private)}, opening: () => {{}}, lastOpening: () => ({{}}),"
        " st: { tasks: [{ id: 't1', space: 'dev' }] }, appEl: { dataset: { privateFolder: home } },"
        " listChoices: [{ ref: 'dev/todo', store: 'dev' }, { ref: 'private/journal/x', store: '~/alice/journal' }, { ref: 'todo', store: 'main' }] };"
        "const notes = N.initTaskNotes(app); const page = globalThis.surfaceOpts.page();"
        "notes.setNotesPreview(true, false); await new Promise(r => setTimeout(r, 0));"
        "process.stdout.write(JSON.stringify([page, sent?.note_lists ?? null, sent?.note_tasks ?? null]));"
    )
    run = subprocess.run(["node", "--input-type=module", "-e", script], capture_output=True, text=True)
    assert run.returncode == 0, run.stderr
    return json.loads(run.stdout)


@pytest.mark.parametrize("task_id, going, private, page, lists", [
    # The task's own list: from its space; the preview names no list.
    ("t1", None, False, "dev/task", [None]),
    # Moved to a private space's list, to the shared one: from that list's space.
    ("t1", "private/journal/x", True, "~/alice/journal/task", ["private/journal/x"]),
    ("t1", "todo", False, "main/task", ["todo"]),
    # A new task in the Inbox ('', no choice): the user's own pages.
    ("", "", True, "~/alice/home/task", [""]),
    # A new task in a group's list: that group's space.
    ("", "dev/todo", False, "dev/task", ["dev/todo"]),
])
def test_the_task_dialogs_notes_complete_and_preview_from_the_list_going(task_id, going, private, page, lists):
    got = tasknotes_6b5("spaces", task_id, going, private)
    assert got == [page, lists, [task_id]]


def test_the_task_dialogs_notes_under_one_store_complete_as_before():
    # No store per space: the user's folder for a private list, else none.
    assert tasknotes_6b5("one", "t1", "private/journal/x", True)[0] == "spaces/~/alice/task"
    assert tasknotes_6b5("one", "", "dev/todo", False)[0] == ""
    assert tasknotes_6b5("one", "t1", None, False)[0] == ""


def test_space_folder_of_agrees_with_the_server_table():
    # go/internal/access/testdata/spacefolders.json: LinkedFolder of the
    # rel's place, which the Go side checks; the browser's answer the row's
    # js_<layout> where it says the browser can't know better.
    table = json.loads((REPO / "go" / "internal" / "access" / "testdata" / "spacefolders.json").read_text(encoding="utf-8"))
    cases = [(r, l) for r in table["rows"] for l in LAYOUTS]
    assert cases
    got = run_js("out(%s.map(([l, rel]) => T.spaceFolderOf(l, rel)));" % json.dumps([[LAYOUTS[l], r["rel"]] for r, l in cases]))
    bad = [(r["rel"], l, g, r.get("js_" + l, r[l])) for (r, l), g in zip(cases, got) if g != r.get("js_" + l, r[l])]
    assert not bad
    assert all("why" in r for r in table["rows"] if "js_one" in r or "js_spaces" in r)
