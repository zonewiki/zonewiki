"""A write names the user its page was opened for (Whom a page was opened for
in docs/spec/security.md): the browser's side of it, in Node.

public/js/pagewrite.js puts the name on and reads why a write was refused;
the task app's writes then say so, and show nothing as done that wasn't. The
server's side is go/internal/web/pageuser_test.go; that no write goes around
sendWrite, ESLint's rule (tests/test_js_guards.py).
"""

import json
import shutil
import subprocess
from pathlib import Path

import pytest

PUBLIC = Path(__file__).resolve().parent.parent / "public"
pytestmark = pytest.mark.skipif(shutil.which("node") is None, reason="needs node")

WHY = "Not saved: you’re no longer signed in as alice in this browser."

# The page of alice; `said` is every toast's text, `sent` every request but a
# GET, answered by `reply` (a GET by `read`, with the server's tasks).
PAGE = """
const said = [], sent = [], els = {};
const element = () => ({ style: {}, dataset: {}, classList: { add() {}, remove() {}, toggle() {}, contains: () => false },
  appendChild() {}, append() {}, on: {}, addEventListener(type, f) { this.on[type] = f; }, remove() {}, querySelector: () => null, querySelectorAll: () => [], close() {},
  set textContent(text) { if (text) said.push(text); } });
globalThis.document = { body: Object.assign(element(), { dataset: { user: 'alice' } }), createElement: element, addEventListener() {}, dispatchEvent() {},
  getElementById: id => els[id] ??= element(), querySelector: () => null, querySelectorAll: () => [] };
globalThis.window = Object.assign(globalThis, { addEventListener() {} });
globalThis.location = new URL('http://localhost/tasks');
globalThis.navigator ??= { platform: '' };
globalThis.confirm = () => true;
globalThis.setTimeout = () => 0;
let reply = () => new Response('', { status: 204 }), tasks = [], read = () => Response.json(tasks);
globalThis.fetch = async (path, opts = {}) => {
  if (!opts.method) return read(path);
  sent.push([opts.method, path, opts.headers['Zone-Page-User']]);
  const res = reply(path, opts);
  Object.defineProperty(res, 'url', { value: new URL(path, location.href).href });
  return res;
};
const refuse = () => new Response(WHY + '\\n', { status: 403, headers: { 'Content-Type': 'text/plain; charset=utf-8' } });
const unanswered = () => { throw new TypeError('no network'); };
const signIn = () => new Response('<!DOCTYPE html>', { headers: { 'Content-Type': 'text/html' } });   // a read's answer, signed out
const settle = async () => { for (let i = 0; i < 20; i++) await new Promise(setImmediate); };
let out;
"""


def page_user_run(tmp_path: Path, body: str, stubs: dict[str, str] | None = None):
    """What `out` holds after body ran beside a copy of public/js, in which
    the files stubs names hold its text instead; js(name) imports one."""
    shutil.copytree(PUBLIC / "js", tmp_path / "public" / "js")
    shutil.copy(PUBLIC / "tasks-core.js", tmp_path / "public")
    (tmp_path / "package.json").write_text('{"type": "module"}', encoding="utf-8")
    for name, text in (stubs or {}).items():
        (tmp_path / "public" / "js" / name).write_text(text, encoding="utf-8")
    script = tmp_path / "run.js"
    script.write_text(f"const WHY = {json.dumps(WHY)};\nconst js = name => import(`./public/js/${{name}}`);\n{PAGE}\n{body}\n"
                      "process.stdout.write(JSON.stringify(out), () => process.exit(0));\n", encoding="utf-8")
    done = subprocess.run(["node", str(script)], capture_output=True, text=True, timeout=30)
    assert done.returncode == 0, done.stderr
    return json.loads(done.stdout)


# What the task app's modules take of parts that need a whole page.
TASK_STUBS = {
    "sharing.js": "export const sharingOn = () => false;\n",
    "chrome.js": "export const pageScopes = () => '';\nexport const refreshDueBadge = () => {};\n",
    "tasktexts.js": "export const keepRendered = () => {};\nexport const renderTexts = async () => {};\nexport const textsOf = () => [];\n",
    "datepicker.js": "export const openDatePicker = () => {};\n",
}

# The task app as far as its data goes: tasks a and b, shown to alice.
TASK_DATA = """
const { initTaskData } = await js('taskdata.js');
const { initTaskMenu } = await js('taskmenu.js');
let refreshed = 0;
const app = { sfx: '', instanceId: 1, headless: false, el: element(), listEl: element(), appEl: element(), ownsOrder: false,
  st: { tasks: [{ id: 'a', title: 'A' }, { id: 'b', title: 'B' }], ticked: new Map(), news: new Map(), selectedIds: new Set(), mustDraw: new Set(), activeView: 'open' },
  lastOpening: () => ({ task: null }), renameForm() {},
  scopeQuery: () => '', filterQuery: () => '', listHome: '', inScope: () => true, own: t => t, render() {}, taskList: () => '', linkList: () => '',
  refreshOtherInstances() {}, setOwnOrder() {}, syncClosedLink() {}, confirmMove: async () => true };
Object.assign(app, initTaskData(app), initTaskMenu(app));
"""
# The same, whose reads are only counted.
TASK_APP = TASK_DATA + """
app.fetchTasks = app.refresh = app.afterBatchWrite = async () => { refreshed++; };
"""


def test_a_write_names_the_pages_user_as_it_is_made(tmp_path):
    names, kept = page_user_run(tmp_path, """
        const { sendWrite, pageUserHeader } = await js('pagewrite.js');
        const calls = [];
        globalThis.fetch = async (path, opts) => { calls.push([path, opts]); return new Response(); };
        const signal = AbortSignal.timeout(1000);
        await sendWrite('/api/notes', { body: 'x' });
        delete document.body.dataset.user;   // a visitor's page: said too, as no one
        await sendWrite('/api/notes');
        document.body.dataset.user = 'bob';
        await sendWrite('/api/tasks/a', { method: 'DELETE', headers: { Accept: 'x', 'Zone-Page-User': 'alice' }, keepalive: true, signal, redirect: 'manual' });
        const last = calls.at(-1)[1];
        out = [calls.map(([path, o]) => [o.method, path, o.headers['Zone-Page-User']]),
          [last.headers.Accept, last.keepalive, last.signal === signal, last.redirect, pageUserHeader()]];""")
    assert names == [["POST", "/api/notes", "alice"], ["POST", "/api/notes", ""], ["DELETE", "/api/tasks/a", "bob"]]
    assert kept == ["x", True, True, "manual", {"Zone-Page-User": "bob"}]


@pytest.mark.parametrize("status, kind, body, said", [
    (403, "text/plain; charset=utf-8", WHY + "\n", WHY),
    (401, "text/plain; charset=utf-8", WHY + "\n", WHY),
    (400, "application/json", '{"error": "No such list"}', "No such list"),
    (500, "application/json", '{"error": "The disk is full"}', "The disk is full"),
    (507, "text/plain", "The wiki is full", "The wiki is full"),
    (403, "application/json", '{"error": {"a": 1}}', "Not done"),
    (403, "application/json", "null", "Not done"),
    (403, "text/html", "<b>No</b>", "Not done"),
    (403, "text/plain", "", "Not done"),
    (403, "text/plain", "x" * 300, "Not done"),
    (500, "text/plain", "Internal Server Error", "Not done"),
    (500, "text/plain; charset=utf-8", "Saved, but not committed\n", "Saved, but not committed"),
    (503, "text/plain", "Not saved: some lists can't be read now.", "Not saved: some lists can't be read now."),
    (503, "text/plain", "upstream connect error", "Not done"),
    (400, "text/plain", "Bad Request", "Not done"),
    (404, "text/plain", "404 page not found", "Not done"),
])
def test_why_a_write_was_refused_in_the_servers_words(tmp_path, status, kind, body, said):
    assert page_user_run(tmp_path, f"""
        const {{ whyNot }} = await js('pagewrite.js');
        out = await whyNot(new Response({json.dumps(body)}, {{ status: {status}, headers: {{ 'Content-Type': {json.dumps(kind)} }} }}), 'Not done');""") == said


SIGN_IN = "Not saved: this needs signing in. Sign in in another tab, then try again here."


# A write sent on to a sign-in page (a visitor's the wiki doesn't take, a proxy's):
# the page it ends at is no answer to it, however well it was served.
@pytest.mark.parametrize("url, redirected, status, said", [
    ("http://localhost/login?next=%2F", True, 401, SIGN_IN),
    ("http://localhost/login", True, 401, SIGN_IN),
    ("http://localhost/notifications?done=saved", True, 200, "the page"),
    ("http://localhost/page/main/login", True, 200, "the page"),
    ("http://localhost/api/notes", False, 200, "the page"),
    ("", False, 200, "the page")])
def test_a_write_sent_to_a_sign_in_page_is_refused(tmp_path, url, redirected, status, said):
    out = page_user_run(tmp_path, f"""
        const {{ sendWrite, whyNot }} = await js('pagewrite.js');
        const page = new Response('the page', {{ headers: {{ 'Content-Type': 'text/plain' }} }});
        Object.defineProperties(page, {{ url: {{ value: {json.dumps(url)} }}, redirected: {{ value: {json.dumps(redirected)} }} }});
        globalThis.fetch = async () => page;
        const res = await sendWrite('/api/notes');
        out = [res.status, res.ok, await whyNot(res, 'Not done'), page.bodyUsed];""")
    assert out == [status, status == 200, said, True]


def test_a_visitors_page_sent_to_sign_in_isnt_told_to_try_again(tmp_path):
    """Signed in in another tab, a visitor's page writes nothing (a 403): only a reload helps."""
    assert page_user_run(tmp_path, """
        const { sendWrite, whyNot } = await js('pagewrite.js');
        document.body.dataset.user = '';
        const page = new Response('the page');
        Object.defineProperties(page, { url: { value: 'http://localhost/login' }, redirected: { value: true } });
        globalThis.fetch = async () => page;
        const res = await sendWrite('/api/notes');
        out = [res.status, await whyNot(res, 'Not done')];""") == [
            401, "Not saved: this needs signing in. Copy anything you typed, sign in in another tab, then reload the page."]


def test_tasks_not_completed_are_said_and_offer_no_undo(tmp_path):
    refused, lost, done, sends = page_user_run(tmp_path, TASK_APP + """
        reply = refuse;
        await app.wontDoMany(['a', 'b']);
        out = [said.splice(0)];
        reply = () => { throw new TypeError('no network'); };
        await app.wontDoMany(['a', 'b']);
        out.push(said.splice(0));
        reply = () => Response.json([{ id: 'a' }, { id: 'b' }]);
        await app.wontDoMany(['a', 'b']);
        out.push(said.splice(0), sent);""", TASK_STUBS)
    assert refused == [WHY]
    assert lost == ["Not saved: no answer from Zonewiki"]
    assert "2 tasks marked won't do" in done
    assert sends == [["POST", "/api/tasks/batch-complete", "alice"]] * 3


def test_a_refused_mark_all_read_is_said_once(tmp_path):
    ids, words = page_user_run(tmp_path, TASK_APP + """
        app.st.tasks.forEach(t => { t.news = { kind: 'assigned' }; });
        reply = refuse;
        out = [await app.markAllSeen(), said];""", TASK_STUBS)
    assert ids == [] and words == [WHY]


# The rank of the task c up twice, by quick keys: the second move is made before
# the first one's answer. My tasks (`own`) keeps an order of its own beside it.
@pytest.mark.parametrize("own", [False, True])
@pytest.mark.parametrize("answer, read, words", [
    ("refuse", "signIn", [WHY] * 2), ("refuse", "unanswered", [WHY] * 2),
    ("unanswered", "unanswered", ["Order not saved: no answer from Zonewiki"] * 2),
    ("() => new Response(null, { status: 204 })", "signIn", [])])
def test_an_order_not_saved_goes_back_where_nothing_can_be_read(tmp_path, own, answer, read, words):
    said, moved, after, owned, places = page_user_run(tmp_path, TASK_DATA + f"""
        const {{ initTaskOrder }} = await js('taskorder.js');
        const {{ default: TasksCore }} = await import('./public/tasks-core.js');
        app.st.tasks = ['a', 'b', 'c', 'new'].map((id, i) => ({{ id, title: id, assignee: 'alice', sort_order: id === 'new' ? null : i }}));
        app.st.selectedIds.add('c');
        const people = {{ me: 'alice', users: new Set(['alice']) }}, own = [], drawn = [];
        let mine = ['a', 'b', 'c'];
        const place = t => mine.includes(t.id) ? mine.indexOf(t.id) : null;
        const order = () => [...app.st.tasks].sort(app.openOrder).map(t => t.id).join();
        Object.assign(app, initTaskOrder(app), {{ ownsOrder: {json.dumps(own)},
          openOrder: {json.dumps(own)} ? TasksCore.mineOrder(place, people, []) : TasksCore.byOpenOrder,
          ownOrder: () => mine, ownPlace: place, setOwnOrder: ids => {{ mine = ids; own.push(ids.join()); }}, render: () => drawn.push(order()) }});
        reply = {answer}; read = {read};
        app.orderKeyMove('up', ['new', 'a', 'b', 'c']);
        app.orderKeyMove('up', ['new', 'a', 'c', 'b']);
        const moved = order();
        await settle();
        out = [said, moved, drawn.at(-1), own, app.st.tasks.map(t => t.sort_order)];""", TASK_STUBS)
    assert said == words
    assert moved == "new,c,a,b"
    assert after == ("new,a,b,c" if words else moved)
    assert owned[-1:] == ([] if not own else ["a,b,c" if words else moved])
    assert places == ([0, 1, 2, None] if own or words else [2, 3, 1, 0])   # My tasks' order writes no task's


# Several moves on their way, one refused: the tasks are read again once, when
# the last is answered, so one that was saved is shown where it is. A move made
# while they are read is read after its own answer.
@pytest.mark.parametrize("moves", ["refused, saved", "saved, refused", "refused, one saved while the tasks are read"])
def test_a_saved_move_beside_a_refused_one_is_shown(tmp_path, moves):
    said, order, reads, server = page_user_run(tmp_path, TASK_DATA + f"""
        const {{ initTaskOrder }} = await js('taskorder.js');
        const {{ default: TasksCore }} = await import('./public/tasks-core.js');
        const at = pairs => pairs.map(([id, sort_order]) => ({{ id, title: id, sort_order }}));
        const order = () => app.st.tasks.map(t => [t.id, t.sort_order]).sort();
        Object.assign(app, initTaskOrder(app), {{ openOrder: TasksCore.byOpenOrder }});
        app.st.tasks = at([['a', 0], ['b', 1], ['c', 2]]);
        tasks = at([['a', 0], ['b', 1], ['c', 2]]);
        app.st.selectedIds.add('c');
        // Each move's answer, and each read's, comes when it is let go.
        const plain = globalThis.fetch, answers = [], reads = [];
        globalThis.fetch = (path, opts = {{}}) => new Promise(done => {{
          if (opts.method) answers.push(saved => {{
            reply = saved ? () => new Response(null, {{ status: 204 }}) : refuse;
            if (saved) tasks = at([['a', 1], ['b', 2], ['c', 0]]);
            done(plain(path, opts));
          }});
          else if (path === '/api/tasks') {{ const then = Response.json(tasks); reads.push(() => done(then)); }}
          else done(new Response('', {{ status: 404 }}));   // the people, the closed ones' count
        }});
        const readNow = async () => {{ reads.at(-1)?.(); await settle(); }};
        const moves = {json.dumps(moves)};
        app.orderKeyMove('up', ['a', 'b', 'c']);
        if (moves.endsWith('read')) {{
          answers[0](false); await settle();
          app.orderKeyMove('up', ['a', 'b', 'c']);
          await readNow();
          answers[1](true); await settle();
        }} else {{
          app.orderKeyMove('up', ['a', 'c', 'b']);
          answers[0](moves.startsWith('saved')); await settle();
          const early = reads.length;
          answers[1](moves.endsWith('saved')); await settle();
          if (early) throw new Error('read before the last answer');
        }}
        await readNow();
        out = [said, order(), reads.length, tasks.map(t => [t.id, t.sort_order])];""", TASK_STUBS)
    assert said == [WHY]
    assert order == server == [["a", 1], ["b", 2], ["c", 0]]
    assert reads == (2 if moves.endswith("read") else 1)


# What offers an Undo as one write of a task has gone through.
SINGLES = [("app.markWontDo('a')", "Marked won't do"), ("app.skipOccurrence('a')", "Occurrence skipped"),
           ("app.reopenTask('a')", "Task reopened"), ("app.setStart('a', null)", "Start date cleared")]


@pytest.mark.parametrize("act, done", SINGLES)
def test_undo_is_offered_once_the_write_is_answered_well(tmp_path, act, done):
    out = page_user_run(tmp_path, TASK_APP + f"""
        const act = async answer => {{
          app.showUndo('An older one', () => {{}});
          said.length = 0;
          reply = answer;
          const doing = {act};
          const early = !!app.st.pendingUndo;
          const went = !!await doing;
          return [went, early, !!app.st.pendingUndo, said.splice(0)];
        }};
        out = [await act(refuse), await act(unanswered), await act(() => Response.json({{ id: 'a', title: 'A' }}))];""", TASK_STUBS)
    refused, lost, well = out
    assert refused == [False, False, False, [WHY]]
    assert lost == [False, False, False, ["Not saved: no answer from Zonewiki"]]
    assert well[:3] == [True, False, True] and done in well[3]


# A batch-complete's answer, and a PUT's.
COMPLETED = """(path, opts) => { const { ids } = JSON.parse(opts.body), of = id => ({ id, title: id, keep: id === 'k' });
  return Response.json(ids ? ids.map(of) : of(path.split('/').at(-1))); }"""


# An Undo refused or not answered, of one task and of a batch: the reason is
# said, and the same Undo offered again, until it goes through.
@pytest.mark.parametrize("act, done, answer", [
    ("app.markWontDo('a')", "Marked won't do", "() => Response.json({ id: 'a', title: 'A' })"),
    ("app.setImportance(['a', 'b'], 'high')", "2 tasks of high importance", "() => Response.json(['a', 'b'].map(id => ({ id, undo: { importance: 'normal' } })))"),
    ("app.completeMany(['a', 'b'])", "2 tasks completed", COMPLETED),
    ("app.completeMany(['a', 'k'])", "2 tasks completed", COMPLETED),
    ("app.completeMany(['k'])", "1 task completed", COMPLETED)])
def test_a_refused_undo_is_offered_again(tmp_path, act, done, answer):
    refused, lost, well, newer = page_user_run(tmp_path, TASK_DATA + f"""
        const {{ initTaskSelect }} = await js('taskselect.js');
        Object.assign(app, initTaskSelect(app));
        app.holdTicked = app.holdClosed = app.updateSelectionClasses = () => {{}};
        app.st.tasks.push({{ id: 'k', title: 'K', keep: true }});
        const well = {answer};
        tasks = app.st.tasks.map(t => ({{ ...t }}));
        read = () => reply === well ? Response.json(tasks) : signIn();   // not signed in: no tasks to read either
        reply = well;
        await {act};
        const undo = async (answer, meanwhile = () => {{}}) => {{
          said.length = 0;
          reply = answer;
          app.triggerUndo();
          meanwhile();
          await settle();
          return [said.splice(0), !!app.st.pendingUndo];
        }};
        out = [await undo(refuse), await undo(unanswered), await undo(well)];
        await {act};
        out.push(await undo(refuse, () => app.showUndo('A newer one', () => {{}})));""", TASK_STUBS)
    assert refused == [[WHY, done, "Undo"], True]
    assert lost[0][1:] == [done, "Undo"] and "no answer from Zonewiki" in lost[0][0] and lost[1]
    assert well == [[], False]
    assert newer[0] == ["A newer one", "Undo", WHY]   # one undo at a time: the latest action's stays


# Signed out in a closed wiki: the write's answer is a 401 with the reason,
# the reads get the sign-in page.
@pytest.mark.parametrize("act", ["app.completeTasks(app.st.tasks, true)", "app.setImportance(['a', 'b'], 'high')"])
def test_a_batch_signed_out_says_so_and_offers_no_undo(tmp_path, act):
    went, undo, words = page_user_run(tmp_path, TASK_DATA + f"""
        const {{ initTaskSelect }} = await js('taskselect.js');
        Object.assign(app, initTaskSelect(app));
        reply = () => new Response(WHY, {{ status: 401, headers: {{ 'Content-Type': 'text/plain; charset=utf-8' }} }});
        read = signIn;
        out = [!!await {act}, !!app.st.pendingUndo, said];""", TASK_STUBS)
    assert [went, undo, words] == [False, False, [WHY]]


def test_a_batch_without_an_answer_says_so(tmp_path):
    assert page_user_run(tmp_path, TASK_APP + """
        const { initTaskSelect } = await js('taskselect.js');
        Object.assign(app, initTaskSelect(app));
        reply = unanswered;
        out = [await app.setImportance(['a', 'b'], 'high'), said];""", TASK_STUBS) == [
            False, ["Not saved: no answer from Zonewiki"]]


def test_an_import_not_undone_says_why_and_can_be_undone_again(tmp_path):
    refused, lost, well = page_user_run(tmp_path, TASK_APP + """
        const { initTaskSettings } = await js('tasksettings.js');
        app.appEl.dataset.writes = '1';
        globalThis.FormData = class {};
        document.getElementById = id => els[id] ??= Object.assign(element(), { value: '', showModal() {}, focus() {}, setAttribute() {} });
        document.getElementById('task-settings-form');
        const get = document.getElementById;
        document.getElementById = id => id.startsWith('task-settings') ? null : get(id);
        initTaskSettings(app);
        reply = () => Response.json({ added: 2, ids: ['x', 'y'], skipped: 0 });
        els['task-import-form'].on.submit({ preventDefault() {} });
        await settle();
        const undo = async answer => {
          said.length = 0;
          reply = answer;
          app.triggerUndo();
          await settle();
          return [said.splice(0), !!app.st.pendingUndo];
        };
        out = [await undo(refuse), await undo(unanswered), await undo(() => new Response(null, { status: 204 }))];""", TASK_STUBS)
    assert refused == [[WHY, "Imported 2 tasks.", "Undo"], True]
    assert lost == [["The import couldn’t be undone: no answer from Zonewiki", "Imported 2 tasks.", "Undo"], True]
    assert well == [[], False]


@pytest.mark.parametrize("answer, notice", [
    ({}, "Imported 12 tasks."),
    ({"inbox": 3}, "Imported 12 tasks; 3 went to your Inbox, tagged #imported: private, assigned to no one."),
    ({"added": 1, "inbox": 1}, "Imported 1 task; 1 went to your Inbox, tagged #imported: private, assigned to no one."),
    ({"skipped": 3, "unassigned": 2, "inbox": 3},
     "Imported 12 tasks; 3 already here; 2 lost their assignee; 3 went to your Inbox, tagged #imported: private, assigned to no one."),
    ({"unassigned": 1}, "Imported 12 tasks; 1 lost its assignee."),
])
def test_an_imports_notice_says_what_went_to_the_inbox(tmp_path, answer, notice):
    assert page_user_run(tmp_path, TASK_APP + """
        const { initTaskSettings } = await js('tasksettings.js');
        app.appEl.dataset.writes = '1';
        document.getElementById = id => id.startsWith('task-settings') ? null
          : els[id] ??= Object.assign(element(), { value: '', showModal() {}, focus() {}, setAttribute() {} });
        initTaskSettings(app);
        reply = () => Response.json(""" + json.dumps({"added": 12, "ids": ["x"], "skipped": 0, **answer}) + """);
        els['task-import-form'].on.submit({ preventDefault() {} });
        await settle();
        said.length = 0;
        reply = refuse;
        app.triggerUndo();
        await settle();
        out = said[1];""", TASK_STUBS) == notice


def test_a_list_not_made_says_why_and_keeps_its_name(tmp_path):
    assert page_user_run(tmp_path, """
        const { makeList } = await js('taskutil.js');
        reply = refuse;
        const name = { value: 'Garden', focus() {}, closest: () => ({ open: true }) }, error = { hidden: true };
        out = [await makeList(name, null, error), error, name.value];""", TASK_STUBS) == [
            None, {"hidden": False, "textContent": WHY}, "Garden"]


def test_settings_of_a_list_and_its_page_say_which_were_saved(tmp_path):
    """One Save, two writes: a message of one alone would read as of both."""
    assert page_user_run(tmp_path, """
        const { saveParts } = await js('tasksettings.js');
        const parts = [], save = (list, page, why) => saveParts(async part => { parts.push(part); return why[part] || ''; }, list, page);
        out = [await save('list', 'page', {}), await save('list', 'page', { list: 'Saved, not committed.' }),
          await save('list', 'page', { page: 'Changed.' }), await save('list', null, { list: 'No.' }),
          await save(null, 'page', { page: 'No.' }),
          await save('list', 'page', { page: "Can't tell whether that was saved" }),
          await save('list', 'page', { list: "Can't tell whether that was saved" }), parts.length];""", TASK_STUBS) == [
            "", "Saved, not committed. This page’s settings were not saved.",
            "The list’s settings are saved, this page’s are not: Changed.", "No.", "No.",
            "The list’s settings are saved. This page’s: Can't tell whether that was saved",
            "Can't tell whether that was saved. This page’s settings were not saved.", 10]


def test_an_upload_refused_to_no_one_signed_in_says_why(tmp_path):
    up, alerts, sends = page_user_run(tmp_path, """
        const { uploadFile } = await js('uploads.js');
        const { File } = await import('node:buffer');
        const alerts = [];
        globalThis.alert = text => alerts.push(text.trim());
        reply = () => new Response(WHY, { status: 401, headers: { 'Content-Type': 'text/plain' } });
        out = [await uploadFile(new File(['x'], 'a.txt')), alerts, sent];""")
    assert up is None and alerts == [WHY]
    assert sends == [["POST", "/api/upload", "alice"]]


def test_of_several_completed_the_closed_ones_stay_ticked(tmp_path):
    """One the list has (a keep task) too; one the answer has open still, and the list no longer, doesn't."""
    assert page_user_run(tmp_path, TASK_APP + """
        for (const id of ['a', 'c', 'open']) app.st.ticked.set(id, { id });
        app.holdClosed([{ id: 'a' }, { id: 'c', closed_at: '2026-01-02' }, { id: 'open' }, { id: 'unticked', closed_at: '2026-01-02' }]);
        out = [app.st.tasks.map(t => t.id), [...app.st.ticked.keys()]];""", TASK_STUBS) == [["a", "b", "c"], ["a", "c"]]


def test_a_batch_undone_only_in_part_says_why_and_shows_the_tasks_anew(tmp_path):
    words, refreshed = page_user_run(tmp_path, TASK_APP + """
        const { initTaskSelect } = await js('taskselect.js');
        Object.assign(app, initTaskSelect(app));
        app.holdTicked = app.holdClosed = app.render = app.updateSelectionClasses = () => {};
        let undo;
        app.showUndo = (msg, fn) => { undo = fn; };
        app.st.tasks[0].keep = true;
        reply = () => Response.json([{ id: 'a', keep: true }]);
        await app.completeMany(['a']);
        const at = refreshed;
        reply = refuse;
        await undo();
        out = [said, refreshed - at];""", TASK_STUBS)
    assert words == [WHY] and refreshed == 1


@pytest.mark.parametrize("script, press, stubs, words", [
    ("git.js", "els['commit-all-btn'].on.click()", {}, WHY),
    ("actions.js", "els['new-note-form'].on.submit({ preventDefault() {} })", {
        "followsharing.js": "export const tellTabs = () => {};\n",
        "../tasks.js": "export const initTaskApps = () => {}, openTaskIn = () => {}, openTasksEdit = () => {};\n",
        "search.js": "export const openSearchModal = () => {};\n"}, WHY)])
def test_a_refused_commit_or_note_says_why(tmp_path, script, press, stubs, words):
    alerts, sends = page_user_run(tmp_path, f"""
        const alerts = [];
        globalThis.alert = text => alerts.push(text);
        globalThis.FormData = class {{ append() {{}} }};
        document.getElementById = id => els[id] ??= Object.assign(element(), {{ value: '' }});
        reply = refuse;
        await js({json.dumps(script)});
        await {press};
        out = [alerts, sent.map(s => s[2])];""", stubs)
    assert alerts == [words] and sends == ["alice"]
