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
const leaving = [];
globalThis.window = { addEventListener(type, f) { leaving.push(f); } };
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
  saveComment: async () => true, uploadsDone: async () => {}, showInPanel: () => false,
  notesUploading: () => false, commentUploading: () => false, commentTyped: () => false };
for (const name of ['startTitle', 'renderHistory', 'renderFollow', 'startComments', 'setReads', 'markSeen', 'fitNotes',
  'focusFields', 'syncPanel', 'holdKeys', 'follow', 'relist', 'showNotes', 'takeShorthand', 'discussing', 'unfoldFor', 'markWontDo', 'setSelected', 'flashTask']) app[name] = nothing;
const settle = () => new Promise(r => setTimeout(r, 0));
const save = async () => { app.form.submit({ preventDefault: nothing }); await settle(); };
const answers = async task => { answer(task); await settle(); };
"""


def edited(tmp_path: Path, body: str):
    """What `out` holds after body ran against taskedit.js and the stubbed app."""
    (tmp_path / "taskutil.mjs").write_text(
        "export const people = { me: '' }; export const notices = [];"
        "export const showNotice = text => { notices.push(text); }; export const plainTitle = t => t;\n", encoding="utf-8")
    core = tmp_path / "tasks-core.mjs"
    core.write_text((PUBLIC / "tasks-core.js").read_text(encoding="utf-8"), encoding="utf-8")
    source = (PUBLIC / "js" / "taskedit.js").read_text(encoding="utf-8")
    (tmp_path / "taskedit.mjs").write_text(source.replace("./taskutil.js", "./taskutil.mjs").replace("../tasks-core.js", "./tasks-core.mjs"),
                                           encoding="utf-8")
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


PANEL = """
let on = true;
const panel = { ...host, el: { append(form) { form.parentNode = this; } }, keeps: true, seesLater: true, mayFocus: () => false,
  show() { on = true; log.push('panel show'); }, hide() { on = false; }, shown: () => on, sent() {}, saved() {}, refused() {} };
app.showInPanel = id => app.opening()?.task?.id === id || app.openIn(panel, id);
"""


def test_the_panel_takes_the_form_a_draft_and_says_itself_what_was_seen(tmp_path):
    """The panel beside the list: a dialog's refused text comes back in it, it
    says when a task was seen, and a dialog's late close ends nothing of its
    opening."""
    out = edited(tmp_path, PANEL + """
        const seen = []; app.markSeen = id => { seen.push(id); }; app.showInPanel = () => false;
        app.openEditModal('a'); fields.title = 'typed'; await save();
        app.openEditModal('b'); await answers(null); log.length = seen.length = 0;
        app.openIn(panel, 'a');
        out = [log.splice(0), fields.title, app.opening().reads, app.form.parentNode === panel.el, seen, app.unsaved()];
        app.opening().onCreated = nothing; app.hostClosed(host);
        out.push(app.opening().onCreated === nothing);""")
    assert out == [["hide", "reads false", "panel show"], "typed", False, True, [], True, True]


def test_the_door_stays_shut_while_something_isnt_saved(tmp_path):
    """Whoever asks: another task, a new one, the same task anew."""
    out = edited(tmp_path, PANEL + """
        app.openIn(panel, 'a'); const mine = app.opening();
        out = [app.openIn(panel, 'a'), app.opening() === mine];
        const held = app.opening(); fields.title = 'typed';
        out.push(app.openIn(panel, 'b'), app.openIn(host, null), app.openIn(panel, 'a'), app.opening() === held, fields.title);
        app.openEditModal('b'); app.openEditModal(null); out.push(app.opening() === held, notices.length);
        fields.title = 'A'; app.notesUploading = () => true; out.push(app.openIn(panel, 'b'));
        app.notesUploading = () => false; app.commentTyped = () => true; out.push(app.openIn(panel, 'b'));
        app.commentTyped = () => false; out.push(app.openIn(panel, 'b'));""")
    assert out == [True, False, False, False, False, True, "typed", True, 2, False, False, True]


@pytest.mark.parametrize("end", ["taken", "typed on", "refused", "exception", "a comment refused", "no such name"])
def test_what_would_leave_waits_for_all_to_be_saved(tmp_path, end):
    """The last act asked for runs when the save took everything; else it is
    dropped, the text and the panel stay, and no save counts as under way."""
    left, title, state, unsaved, said, later = edited(tmp_path, PANEL + f"const end = {json.dumps(end)};" + """
        process.on('unhandledRejection', nothing);
        app.openIn(panel, 'a'); const mine = app.opening(); fields.title = 'typed';
        let comment; if (end === 'a comment refused') app.saveComment = () => new Promise(done => { comment = done; });
        if (end === 'no such name') app.uploadsDone = async () => { app.checkAssignee = () => false; };
        if (end === 'exception') app.updateTask = () => new Promise((_, no) => { answer = () => no(new Error('no')); });
        app.form.submit({ preventDefault: nothing });
        app.openEditModal(null); app.openEditModal('b');
        await settle();
        if (end === 'typed on') fields.title = 'typed on';
        if (comment) { comment(false); await settle(); }
        else if (end !== 'no such name') await answers(end === 'refused' ? null : { id: 'a', title: 'typed' });
        out = [app.opening() !== mine, fields.title, app.saveState(), app.unsaved(), notices.length];
        app.saveComment = async () => true; app.checkAssignee = () => true; app.updateTask = async () => ({ id: 'a' });
        const sees = app.opening(); await save(); out.push(app.opening() === sees);""")
    assert (left, title) == {"taken": (True, "B"), "typed on": (False, "typed on")}.get(end, (False, "typed"))
    assert state == "" and unsaved == (end != "taken")
    assert said == (end == "typed on"), "the act ran though the save hadn't taken all"
    assert later, "an act that was dropped ran after a later save"


def test_a_save_that_throws_brings_the_dialog_back(tmp_path):
    """Its form is to be seen again, with what was typed."""
    assert edited(tmp_path, """
        process.on('unhandledRejection', nothing);
        app.updateTask = async () => { throw new Error('no'); };
        app.openEditModal('a'); fields.title = 'typed'; log.length = 0; await save(); out = [log, fields.title];""") == [["sent", "refused"], "typed"]


def test_several_tasks_whose_making_throws_bring_the_dialog_back(tmp_path):
    """As one does, whoever waits for them still waiting; another dialog
    opened meanwhile is left alone."""
    back, waiting, other = edited(tmp_path, """
        process.on('unhandledRejection', nothing);
        const onCreated = nothing; app.batch = () => ['x', 'y']; app.batchNeeds = () => [];
        app.saveBatch = () => new Promise((_, no) => { answer = () => no(new Error('no')); });
        document.getElementById('task-edit-id').value = '';
        app.openEditModal(null, { titles: ['x', 'y'], onCreated }); log.length = 0; await save();
        await answers();
        out = [log.splice(0), app.lastOpening().onCreated === onCreated];
        await save(); app.openEditModal('b'); log.length = 0; await answers(); out.push(log);""")
    assert back == ["sent", "refused"]
    assert waiting
    assert other == []


def test_what_was_discarded_is_never_sent(tmp_path):
    """The hidden form still holds it, and the panel still has its keys."""
    assert edited(tmp_path, PANEL + """
        let comments = 0; app.saveComment = async () => { comments++; return true; };
        app.openIn(panel, 'a'); fields.title = 'typed'; on = false;
        await save(); out = [asked.length, comments, app.saveState()];""") == [0, 0, ""]


def test_what_was_sent_is_what_the_form_is_held_against(tmp_path):
    """Typed during a save: still unsaved, and sent against what the save wrote."""
    first, second, left = edited(tmp_path, PANEL + """
        app.openIn(panel, 'a'); fields.title = 'one'; await save();
        const during = [app.saveState(), app.unsaved()];
        fields.title = 'one two'; await answers({ id: 'a', title: 'one' });
        out = [[...during, app.unsaved(), app.opening().seen.title], null];
        await save(); out[1] = asked.at(-1)[2]; await answers({ id: 'a', title: 'one two' });
        out.push(app.unsaved());""")
    assert first == ["out", True, True, "one"]
    assert second == {"title": "one two", "was": {"title": "one"}}
    assert left is False


def test_a_saved_task_is_taken_in_as_it_is_then(tmp_path):
    """A private task shared by its save is no longer one about to be."""
    assert edited(tmp_path, PANEL + """
        app.st.tasks = [{ id: 'a', title: 'A', private: true, list: 'mine' }];
        app.openIn(panel, 'a'); const { privateWas, listAtOpen } = app.opening();
        fields.title = 'x'; await save(); await answers({ id: 'a', title: 'x', list: 'shop' });
        const o = app.opening(); out = [privateWas, listAtOpen, o.privateWas, o.listAtOpen, o.task.list];""") == [True, "mine", False, "shop", "shop"]


def test_the_browser_asks_before_unsaved_text_is_left(tmp_path):
    """Typed in the panel, or what a refused save of the dialog left."""
    assert edited(tmp_path, PANEL + """
        const asks = () => { let on = false; leaving[0]({ preventDefault() { on = true; } }); return on; };
        app.openIn(panel, 'a'); out = [asks()]; fields.title = 'x'; out.push(asks()); on = false; out.push(asks());
        app.showInPanel = () => false;
        app.openEditModal('a'); fields.title = 'x'; await save(); app.openEditModal('b'); await answers(null); out.push(asks());""") == [False, True, False, True]


FIELDS = """
const inputs = {};
const input = id => inputs[id] ??= { value: '', parentNode: { querySelector: () => null }, addEventListener() {}, setCustomValidity() {} };
globalThis.document = { getElementById: id => id === 'task-edit-assignee-field' ? null : input(id) };
const app = { sfx: '', st: { tasks: [] }, titleInput: input('task-edit-title'), keepCb: input('keep'),
  recTypeSelect: input('rec-type'), listSelect: input('list'),
  chipField: () => { let words = []; return { words: () => [...words], set: list => { words = [...list]; } }; },
  notesSurface: { getText: () => input('notes').value, setText: t => { input('notes').value = t; } },
  startList(task) { app.listSelect.value = task.list || ''; }, cleanTag: t => t.trim(), assignableIn: () => new Set() };
for (const name of ['chipsOnSeparators', 'setNotesPreview', 'syncQuickPreview', 'showField', 'syncTarget', 'syncDates', 'syncPanel', 'byHand',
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
