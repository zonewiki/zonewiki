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
const host = { el: Object.assign(el('host'), { append(form) { form.parentNode = this; } }), show() { shown = true; log.push('show'); }, hide() { shown = false; log.push('hide'); },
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
        app.openEditModal(null, { title: 'x', onCreated }); host.hide(); app.hostClosed(host);
        out = [app.lastOpening().onCreated === null];
        app.openEditModal(null, { title: 'x', onCreated }); await save(); app.hostClosed(host);
        await answers(null); await save(); await answers({ id: 'n' });
        out.push(made);""")
    assert left is True
    assert refused == ["n"]


def test_a_host_that_only_reads_leaves_drafts_focus_and_the_other_hosts_callback(tmp_path):
    """The panel beside the list: it takes the form from the dialog, consumes
    no draft, is focused by nothing, says itself when a task was seen, and a
    dialog's late close ends nothing of its opening."""
    out = edited(tmp_path, """
        const panel = { ...host, el: { append(form) { form.parentNode = this; } }, readsOnly: true, seesLater: true, mayFocus: () => false,
          show() { log.push('panel show'); }, shown: () => true };
        let focused = 0, seen = [];
        app.focusFields = () => { focused++; }; app.markSeen = id => { seen.push(id); };
        app.openEditModal('a'); fields.title = 'typed'; await save();
        app.openEditModal('b'); await answers(null); log.length = focused = seen.length = 0;
        app.openIn(panel, 'a');
        out = [log.splice(0), fields.title, app.opening().reads, app.form.parentNode === panel.el, focused, [...seen]];
        app.opening().onCreated = nothing; app.hostClosed(host);
        out.push(app.opening().onCreated === nothing);
        fields.title = 'no'; const before = asked.length; await save(); out.push(asked.length - before);
        app.openEditModal('a'); out.push(fields.title, app.opening().reads, app.form.parentNode === host.el, focused, seen);""")
    assert out[:6] == [["hide", "reads true", "panel show"], "A", True, True, 0, []]
    assert out[6:8] == [True, 0]
    assert out[8:] == ["typed", False, True, 1, ["a"]]


FIELDS = """
const inputs = {};
const input = id => inputs[id] ??= { value: '', parentNode: { querySelector: () => null }, addEventListener() {}, setCustomValidity() {} };
globalThis.document = { getElementById: id => id === 'task-edit-assignee-field' ? null : input(id) };
const app = { sfx: '', st: { tasks: [] }, titleInput: input('task-edit-title'), keepCb: input('keep'),
  recTypeSelect: input('rec-type'), listSelect: input('list'),
  chipField: () => { let words = []; return { words: () => [...words], set: list => { words = [...list]; } }; },
  notesSurface: { getText: () => input('notes').value, setText: t => { input('notes').value = t; } },
  startList(task) { app.listSelect.value = task.list || ''; }, cleanTag: t => t.trim(), assignableIn: () => new Set() };
for (const name of ['chipsOnSeparators', 'setNotesPreview', 'syncQuickPreview', 'showField', 'syncTarget', 'syncDates', 'byHand',
  'editPrivate', 'titleChanged']) app[name] = () => {};
"""


def test_a_task_is_seen_as_its_form_reads_it(tmp_path):
    """formOf (tasks-core.js) and readFields after fillFields: one shape, so
    an untouched field is never taken for a changed one."""
    (tmp_path / "taskutil.mjs").write_text(
        "export const people = {}; export const attachTagAc = () => null; export const tagWordOf = () => null;"
        "export const loadPeople = () => new Promise(() => {});\n", encoding="utf-8")
    core = tmp_path / "tasks-core.mjs"
    core.write_text((PUBLIC / "tasks-core.js").read_text(encoding="utf-8"), encoding="utf-8")
    source = (PUBLIC / "js" / "taskfields.js").read_text(encoding="utf-8")
    fields = tmp_path / "taskfields.mjs"
    fields.write_text(source.replace("./taskutil.js", "./taskutil.mjs").replace("../tasks-core.js", "./tasks-core.mjs"),
                      encoding="utf-8")
    script = (FIELDS + f"const {{ initTaskFields }} = await import({json.dumps(fields.as_uri())});"
              f"const {{ default: TasksCore }} = await import({json.dumps(core.as_uri())});" + """
        const { fillFields, readFields } = initTaskFields(app);
        const tasks = [{ title: 'A' },
          { title: ' A ', description: 'a\\n\\n    b \\n', due_date: '2026-08-01', start_date: '2026-07-01', tags: ['x', 'Y'],
            recurrence: { type: 'monthly', interval: 2, from: 'completion', day: 31 }, importance: 'low', list: 'dev', assignee: 'ann' },
          { title: 'A', keep: true, importance: 'high', assignee: '', list: '', due_date: null, recurrence: null }];
        const out = tasks.map(t => { fillFields(t); return [readFields(), TasksCore.formOf(t)]; });
        // From a file edited by hand: Keep and a repeat, which counts once Keep is off.
        fillFields({ title: 'A', keep: true, recurrence: { type: 'weekly', interval: 2, from: 'due' } });
        const kept = readFields().rec_type; app.keepCb.checked = false;
        out.push([[kept, readFields().rec_type], [null, 'weekly']]);
        process.stdout.write(JSON.stringify(out));""")
    run = subprocess.run(["node", "--input-type=module", "-e", script], capture_output=True, text=True, timeout=30)
    assert run.returncode == 0, run.stderr
    for read, seen in json.loads(run.stdout):
        assert read == seen


def test_the_merge_takes_for_touched_what_save_sends(tmp_path):
    """changedFields and mergeOpened (tasks-core.js) agree, field by field: a
    field Save would send is never written over, any other takes the task's."""
    core = tmp_path / "tasks-core.mjs"
    core.write_text((PUBLIC / "tasks-core.js").read_text(encoding="utf-8"), encoding="utf-8")
    cases = edited(tmp_path, f"const {{ default: TasksCore }} = await import({json.dumps(core.as_uri())});" + """
        const { formOf, mergeOpened } = TasksCore;
        const task = { id: 'a', title: 'A', tags: ['x', 'y'], assignee: 'ann' }, base = formOf(task);
        const now = formOf({ title: 'N', description: 'N', due_date: '2026-01-01', start_date: '2026-01-01', tags: ['n'],
          recurrence: { type: 'daily', interval: 9, from: 'completion' }, importance: 'high', list: 'n', assignee: 'n' });
        app.fillFields = () => { fields = { ...base }; };
        out = [];
        for (const typed of [{ title: 'B' }, { description: 'B' }, { due_date: '2026-02-02' }, { start_date: '2026-02-02' },
          { tags: ['y', 'x'] }, { tags: [] }, { importance: 'low' }, { list: 'b' }, { assignee: null }, { keep: true },
          { rec_type: 'weekly' }, { rec_interval: 3 }, { rec_from: 'completion' }, { assignee: undefined }]) {
          app.openEditModal('a'); Object.assign(fields, typed); await save();
          out.push([Object.keys(asked.at(-1)[2]).filter(k => k !== 'was'), Object.keys(mergeOpened(base, base, { ...base, ...typed }, now).write)]);
          await answers({ id: 'a' });
        }""")
    repeat = {"rec_type", "rec_interval", "rec_from", "keep"}
    fields = {"title", "description", "due_date", "start_date", "tags", "importance", "list", "assignee"} | repeat
    assert len(cases) == 14
    for sent, written in cases:
        assert sent
        assert set(written) == fields - set(sent) - (repeat if repeat & set(sent) else set())


def test_only_the_dialog_knows_the_dialog():
    """The parts ask for the opening or its host; the <dialog> is taskdialog.js's."""
    files = [PUBLIC / "tasks.js", *sorted((PUBLIC / "js").glob("task*.js"))]
    assert PUBLIC / "js" / "taskdialog.js" in files and len(files) > 20
    found = [f"{f.name}:{n}: {line.strip()}" for f in files if f.name != "taskdialog.js"
             for n, line in enumerate(f.read_text(encoding="utf-8").splitlines(), 1)
             if re.search(r"(?<![\w-])(?:app\.modal|modal\.(?:open|close|showModal))\b", line)]
    assert not found, found
