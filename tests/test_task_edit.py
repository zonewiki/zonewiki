"""The editing of a task apart from the window its form stands in.

public/js/taskedit.js opens the form, saves it and brings back a refused
save's text; it knows what shows the form (its host) only by the contract
at its head. So it runs here in Node with a host of the test's own, the
app's other parts stubbed: `log` is what the host was told, in order.
"""

import json
import re
import shutil
import subprocess
from pathlib import Path

import pytest

PUBLIC = Path(__file__).resolve().parent.parent / "public"
pytestmark = pytest.mark.skipif(shutil.which("node") is None, reason="needs node")

APP = """
const els = {};
const el = id => els[id] ??= { value: '', style: {}, focus() {}, on: {},
  addEventListener(type, f) { (this.on[type] ??= []).push(f); } };
globalThis.document = { getElementById: el, body: { dataset: {} } };
const log = [], asked = [];
let shown = false, fields = {}, answer = null;
const host = { el: el('host'), show() { shown = true; log.push('show'); }, hide() { shown = false; log.push('hide'); },
  shown: () => shown, setReads(on) { log.push(`reads ${on}`); }, mayFocus: () => true,
  sent() { shown = false; log.push('sent'); }, saved(task) { log.push(`saved ${task?.id ?? null}`); },
  refused() { shown = true; log.push('refused'); } };
const ask = (...what) => { asked.push(what); return new Promise(done => { answer = done; }); };
const nothing = () => {};
const app = { sfx: '', st: { tasks: [{ id: 'a', title: 'A' }, { id: 'b', title: 'B' }] }, dialogHost: host,
  form: { classList: { toggle: nothing }, addEventListener(type, f) { this[type] = f; } },
  addBtn: el('add'), wontDoBtn: el('wontdo'), listEl: { querySelector: () => null },
  fillFields(task, opts) { fields = { title: task?.title ?? opts?.title ?? '', description: '' }; },
  fillTyped(typed) { fields = { ...typed }; }, readFields: () => ({ ...fields }),
  updateTask: (id, data) => ask('update', id, data), createTask: data => ask('create', data),
  withId: data => ({ ...data, id: app.lastOpening().newTaskId ||= `made-${asked.length}` }),
  writesTask: () => true, checkAssignee: () => true, isPrivateList: () => false, batch: () => null,
  saveComment: async () => true, uploadsDone: async () => {} };
for (const name of ['startTitle', 'renderHistory', 'renderFollow', 'startComments', 'setReads', 'markSeen', 'fitNotes',
  'focusFields', 'takeShorthand', 'discussing', 'unfoldFor', 'markWontDo', 'setSelected', 'flashTask']) app[name] = nothing;
const settle = () => new Promise(r => setTimeout(r, 0));
const save = async () => { app.form.submit({ preventDefault: nothing }); await settle(); };
const answers = async task => { answer(task); await settle(); };
"""


def edited(tmp_path: Path, body: str):
    """What `out` holds after body ran against taskedit.js and the stubbed app."""
    (tmp_path / "taskutil.mjs").write_text(
        "export const people = { me: '' }; export const notices = [];"
        "export const showNotice = text => { notices.push(text); };\n", encoding="utf-8")
    source = (PUBLIC / "js" / "taskedit.js").read_text(encoding="utf-8")
    (tmp_path / "taskedit.mjs").write_text(source.replace("./taskutil.js", "./taskutil.mjs"), encoding="utf-8")
    script = (APP + f"const {{ initTaskEdit }} = await import({json.dumps((tmp_path / 'taskedit.mjs').as_uri())});"
              f"const {{ notices }} = await import({json.dumps((tmp_path / 'taskutil.mjs').as_uri())});"
              "Object.assign(app, initTaskEdit(app)); let out;\n" + body + "\nprocess.stdout.write(JSON.stringify(out));")
    run = subprocess.run(["node", "--input-type=module", "-e", script], capture_output=True, text=True, timeout=30)
    assert run.returncode == 0, run.stderr
    return json.loads(run.stdout)


def test_a_save_tells_the_host_it_went_out_and_how_it_ended(tmp_path):
    taken, refused, unchanged = edited(tmp_path, """
        out = [];
        app.openEditModal('a'); fields.title = 'A2'; await save(); await answers({ id: 'a' });
        out.push(log.splice(0));
        app.openEditModal('a'); fields.title = 'A3'; await save(); await answers(null);
        out.push([...log.splice(0), fields.title, app.opening() !== null]);
        app.openEditModal('a'); await save();
        out.push([...log.splice(0), asked.length]);""")
    assert taken == ["reads false", "show", "sent", "saved a"]
    assert refused == ["reads false", "show", "sent", "refused", "A3", True]
    assert unchanged == ["reads false", "show", "sent", "saved null", 2]


def test_a_refusal_that_comes_late_leaves_the_opening_shown_alone(tmp_path):
    """Its text waits for its own task's next opening, and is sent against
    what the refused one had opened with."""
    late, title, notices, again, sent, saves = edited(tmp_path, """
        app.openEditModal('a'); fields.title = 'typed'; await save();
        app.openEditModal('b'); log.length = 0;
        const other = app.opening();
        await answers(null);
        out = [[...log, app.opening() === other], fields.title, notices.length];
        app.openEditModal('a'); out.push(fields.title);
        await save(); out.push(asked.at(-1), asked.length);""")
    assert late == [True] and title == "B" and notices == 1
    assert again == "typed"
    assert saves == 2 and sent == ["update", "a", {"title": "typed", "was": {"title": "A"}}]


def test_a_late_answer_tells_the_host_nothing_of_another_opening(tmp_path):
    assert edited(tmp_path, """
        app.openEditModal('a'); fields.title = 'typed'; await save();
        app.openEditModal('b'); log.length = 0;
        await answers({ id: 'a' }); out = log;""") == []


def test_a_new_tasks_refused_text_keeps_the_id_its_files_have(tmp_path):
    ids, other = edited(tmp_path, """
        app.openEditModal(null); app.opening().newTaskId = 'files-id'; fields.title = 'new'; await save();
        app.openEditModal('b'); const other = app.opening().newTaskId;
        await answers(null);
        app.openEditModal(null);
        out = [[asked.at(-1)[1].id, app.opening().newTaskId, fields.title], other];""")
    assert ids == ["files-id", "files-id", "new"]
    assert other == ""


def test_each_opening_starts_with_its_own_state(tmp_path):
    before, after = edited(tmp_path, """
        out = [app.opening()];
        app.openEditModal(null);
        Object.assign(app.opening(), { newTaskId: 'x', editingCid: 'c' }); app.opening().followed.due_date = '';
        app.openEditModal(null);
        const { newTaskId, editingCid, followed } = app.opening();
        out.push([newTaskId, editingCid, followed]);""")
    assert before is None
    assert after == ["", None, {}]


def test_a_new_tasks_callback_goes_with_a_close_and_stays_with_a_refusal(tmp_path):
    left, refused = edited(tmp_path, """
        const made = [], onCreated = t => made.push(t.id);
        app.openEditModal(null, { title: 'x', onCreated }); host.hide(); app.hostClosed();
        out = [app.lastOpening().onCreated === null];
        app.openEditModal(null, { title: 'x', onCreated }); await save(); app.hostClosed();
        await answers(null); await save(); await answers({ id: 'n' });
        out.push(made);""")
    assert left is True
    assert refused == ["n"]


def test_only_the_dialog_knows_the_dialog():
    """The parts ask for the opening or its host; the <dialog> is taskdialog.js's."""
    files = [PUBLIC / "tasks.js", *sorted((PUBLIC / "js").glob("task*.js"))]
    assert PUBLIC / "js" / "taskdialog.js" in files and len(files) > 20
    found = [f"{f.name}:{n}: {line.strip()}" for f in files if f.name != "taskdialog.js"
             for n, line in enumerate(f.read_text(encoding="utf-8").splitlines(), 1)
             if re.search(r"(?<![\w-])(?:app\.modal|modal\.(?:open|close|showModal))\b", line)]
    assert not found, found
