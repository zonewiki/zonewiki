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
# GET, answered by `reply` (a GET with the server's tasks).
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
let reply = () => new Response('', { status: 204 }), tasks = [], reads = 0;
globalThis.fetch = async (path, opts = {}) => {
  if (!opts.method) { reads++; return Response.json(tasks); }
  sent.push([opts.method, path, opts.headers['Zone-Page-User']]);
  const res = reply(path, opts);
  Object.defineProperty(res, 'url', { value: new URL(path, location.href).href });
  return res;
};
const refuse = () => new Response(WHY + '\\n', { status: 403, headers: { 'Content-Type': 'text/plain; charset=utf-8' } });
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
    "actions.js": "export const sharingOn = () => false;\n",
    "chrome.js": "export const pageScopes = () => '';\nexport const refreshDueBadge = () => {};\n",
    "tasktexts.js": "export const keepRendered = () => {};\nexport const renderTexts = async () => {};\nexport const textsOf = () => [];\n",
    "datepicker.js": "export const openDatePicker = () => {};\n",
}

# The task app as far as its data goes: tasks a and b, shown to alice.
TASK_APP = """
const { initTaskData } = await js('taskdata.js');
const { initTaskMenu } = await js('taskmenu.js');
let refreshed = 0;
const app = { sfx: '', instanceId: 1, headless: false, el: element(), listEl: element(), appEl: element(), ownsOrder: false,
  st: { tasks: [{ id: 'a', title: 'A' }, { id: 'b', title: 'B' }], ticked: new Map(), selectedIds: new Set(), activeView: 'open' },
  scopeQuery: () => '', inScope: () => true, own: t => t, render() {}, taskList: () => '',
  refreshOtherInstances() {}, setOwnOrder() {}, syncClosedLink() {}, confirmMove: async () => true };
Object.assign(app, initTaskData(app), initTaskMenu(app));
app.fetchTasks = app.refresh = app.afterBatchWrite = async () => { refreshed++; };
"""


def test_a_write_names_the_pages_user_as_it_is_made(tmp_path):
    names, kept = page_user_run(tmp_path, """
        const { sendWrite, pageUserHeader } = await js('pagewrite.js');
        const calls = [];
        globalThis.fetch = async (path, opts) => { calls.push([path, opts]); };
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
])
def test_why_a_write_was_refused_in_the_servers_words(tmp_path, status, kind, body, said):
    assert page_user_run(tmp_path, f"""
        const {{ whyNot }} = await js('pagewrite.js');
        out = await whyNot(new Response({json.dumps(body)}, {{ status: {status}, headers: {{ 'Content-Type': {json.dumps(kind)} }} }}), 'Not done');""") == said


def test_tasks_not_completed_are_said_and_offer_no_undo(tmp_path):
    refused, lost, done, sends = page_user_run(tmp_path, TASK_APP + """
        reply = refuse;
        await app.wontDoMany(['a', 'b']);
        out = [said.splice(0)];
        reply = () => { throw new TypeError('no network'); };
        await app.wontDoMany(['a', 'b']);
        out.push(said.splice(0));
        reply = () => new Response(null, { status: 204 });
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


@pytest.mark.parametrize("answer, words", [
    ("refuse", [WHY]), ("() => { throw new TypeError('no network'); }", ["Order not saved: no answer from Zonewiki"]),
    ("() => new Response(null, { status: 204 })", [])])
def test_an_order_not_saved_goes_back_and_says_why(tmp_path, answer, words):
    said, refreshed = page_user_run(tmp_path, TASK_APP + f"""
        reply = {answer};
        await app.postReorder({{ order: ['b', 'a'], moves: [{{ id: 'b', after: null, before: 'a' }}] }});
        out = [said, refreshed];""", TASK_STUBS)
    assert said == words
    assert refreshed == (1 if words else 0)


def test_a_list_not_made_says_why_and_keeps_its_name(tmp_path):
    assert page_user_run(tmp_path, """
        const { makeList } = await js('taskutil.js');
        reply = refuse;
        const name = { value: 'Garden', focus() {} }, error = { hidden: true };
        out = [await makeList(name, null, error), error, name.value];""", TASK_STUBS) == [
            None, {"hidden": False, "textContent": WHY}, "Garden"]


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


def test_a_batch_undone_only_in_part_says_why_and_shows_the_tasks_anew(tmp_path):
    words, refreshed = page_user_run(tmp_path, TASK_APP + """
        const { initTaskSelect } = await js('taskselect.js');
        Object.assign(app, initTaskSelect(app));
        app.holdTicked = app.holdClosed = app.render = app.updateSelectionClasses = () => {};
        let undo;
        app.showUndo = (msg, fn) => { undo = fn; };
        app.st.tasks[0].keep = true;
        reply = () => new Response(null, { status: 204 });
        await app.completeMany(['a']);
        const at = refreshed;
        reply = refuse;
        await undo();
        out = [said, refreshed - at];""", TASK_STUBS)
    assert words == [WHY] and refreshed == 1


@pytest.mark.parametrize("script, press, stubs, words", [
    ("git.js", "els['commit-all-btn'].on.click()", {}, WHY),
    ("actions.js", "els['new-note-form'].on.submit({ preventDefault() {} })", {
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
