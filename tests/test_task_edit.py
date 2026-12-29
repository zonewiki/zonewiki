"""The editing of a task apart from the window its form stands in.

public/js/taskedit.js opens the form and saves it, which stays as it is until
the answer; it knows what shows the form (its host) only by the contract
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
const el = id => els[id] ??= { value: '', style: {}, focus() {}, on: {}, querySelectorAll: () => [],
  addEventListener(type, f) { (this.on[type] ??= []).push(f); } };
globalThis.document = { getElementById: el, body: { dataset: {} } };
const leaving = [];
globalThis.window = { addEventListener(type, f) { leaving.push(f); } };
const log = [], asked = [], deleted = [];
let reloads = 0, loads = () => true, questions = 0;
let shown = false, fields = {}, answer = null;
const host = { el: Object.assign(el('host'), { append(form) { form.parentNode = this; } }), show() { shown = true; log.push('show'); }, hide() { shown = false; log.push('hide'); },
  shown: () => shown, setReads(on) { log.push(`reads ${on}`); }, mayFocus: () => true,
  saving(on) { log.push(`saving ${on}`); } };
const ask = (...what) => { asked.push(what); return new Promise(done => { answer = done; }); };
const nothing = () => {};
const app = { sfx: '', st: { tasks: [{ id: 'a', title: 'A' }, { id: 'b', title: 'B' }], selectedIds: new Set() }, dialogHost: host,
  form: { classList: { toggle: nothing }, addEventListener(type, f) { this[type] = f; } },
  addBtn: el('add'), wontDoBtn: el('wontdo'), listEl: { querySelector: () => null },
  fillFields(task, opts) { fields = { title: task?.title ?? opts?.title ?? '', description: '' }; },
  readFields: () => ({ ...fields }),
  writeTask: async (id, data, { tell }) => { const got = await ask('update', id, data); if (!got) tell('No'); if (got?.why) return { task: null, why: got.why };
    if (got) app.st.tasks = app.st.tasks.map(t => t.id === id ? got : t);
    return { task: got }; }, createTask: async (data, create, tell) => { create.sent.push(data); const got = await ask('create', data); if (!got) tell('No'); return got; },
  newTaskId: () => 'made-1', uuid4: () => 'made-2', deleteMade: creates => { deleted.push(...creates.filter(c => c.sent.length).map(c => c.id)); },
  writesTask: () => true, checkAssignee: () => true, isPrivateList: () => false, batch: () => null,
  takeFields: data => { Object.assign(fields, data); }, mergeComment: () => ({}), loadFor: async id => { reloads++; return loads() ? { task: app.st.tasks.find(t => t.id === id) || null } : { task: null, why: 'no answer' }; },
  takeComment: ({ comment }) => { log.push(`comment ${comment}`); return true; }, saveComment: async () => true, uploadsDone: async () => {}, showInPanel: () => false,
  askToLeave() { questions++; }, movedOn: () => false, notesUploading: () => false, commentUploading: () => false, commentTyped: () => false };
for (const name of ['startTitle', 'renderHistory', 'renderFollow', 'startComments', 'renderComments', 'setCommentReads', 'redrawNotes', 'setNotesPreview', 'setReads', 'markSeen', 'fitNotes',
  'focusFields', 'syncPanel', 'holdKeys', 'follow', 'relist', 'showNotes', 'takeShorthand', 'discussing', 'unfoldFor', 'markWontDo', 'setSelected', 'flashTask']) app[name] = nothing;
const settle = () => new Promise(r => setTimeout(r, 0));
const save = async () => { app.form.submit({ preventDefault: nothing }); await settle(); };
const answers = async task => { answer(task); await settle(); };
"""


def edited(tmp_path: Path, body: str):
    """What `out` holds after body ran against taskedit.js and the stubbed app."""
    (tmp_path / "taskutil.mjs").write_text(
        "export const people = { me: '' }; export const notices = [];"
        "export const showNotice = text => { notices.push(text); }; export const formatDate = d => d; export const plainTitle = t => t;"
        "export const NO_ANSWER = 'no answer', NOT_THERE = 'gone', SIGNED_OUT = 'signed out here', manyTasks = t => `${t.length} tasks`, placeToast = () => {};\n", encoding="utf-8")
    (tmp_path / "util.js").write_text("export const copyText = async () => true, toast = () => ({ remove() {} });\n", encoding="utf-8")
    core = tmp_path / "tasks-core.mjs"
    core.write_text((PUBLIC / "tasks-core.js").read_text(encoding="utf-8"), encoding="utf-8")
    source = (PUBLIC / "js" / "taskedit.js").read_text(encoding="utf-8")
    (tmp_path / "taskedit.mjs").write_text(source.replace("./taskutil.js", "./taskutil.mjs").replace("../tasks-core.js", "./tasks-core.mjs"),
                                           encoding="utf-8")
    for name in ("mdtext", "layout"):
        shutil.copy(PUBLIC / "js" / f"{name}.js", tmp_path)
    (tmp_path / "package.json").write_text('{"type": "module"}', encoding="utf-8")
    shutil.copy(PUBLIC / "js" / "tasknames.js", tmp_path)
    (tmp_path / "html.mjs").write_text((PUBLIC / "js" / "html.js").read_text(encoding="utf-8"), encoding="utf-8")
    merge = (PUBLIC / "js" / "taskmerge.js").read_text(encoding="utf-8")
    for name, copy in (("./taskutil.js", "./taskutil.mjs"), ("./html.js", "./html.mjs"), ("../tasks-core.js", "./tasks-core.mjs")):
        merge = merge.replace(name, copy)
    (tmp_path / "taskmerge.mjs").write_text(merge, encoding="utf-8")
    script = (APP + f"const {{ initTaskMerge }} = await import({json.dumps((tmp_path / 'taskmerge.mjs').as_uri())});"
              f"const {{ initTaskEdit }} = await import({json.dumps((tmp_path / 'taskedit.mjs').as_uri())});"
              f"const {{ notices }} = await import({json.dumps((tmp_path / 'taskutil.mjs').as_uri())});"
              "Object.assign(app, initTaskEdit(app)); Object.assign(app, initTaskMerge(app), { drawOutside: nothing }); let out;\n" + body + "\nprocess.stdout.write(JSON.stringify(out));")
    run = subprocess.run(["node", "--input-type=module", "-e", script], capture_output=True, text=True, timeout=30)
    assert run.returncode == 0, run.stderr
    return json.loads(run.stdout)


def test_the_form_stays_until_its_save_is_answered(tmp_path):
    """Nothing else opens meanwhile and no second save goes out; it goes only once all was taken, or nothing had changed."""
    out, sent = edited(tmp_path, """
        out = [];
        app.openEditModal('a'); fields.title = 'A2'; log.length = 0; await save();
        await save(); app.openEditModal('b'); out.push([...log.splice(0), app.opening().task.id, fields.title]);
        await answers(null); out.push([...log.splice(0), app.opening().why, fields.title]);
        await save(); await answers({ id: 'a', title: 'A2' }); out.push([...log.splice(0), notices.length]);
        app.openEditModal('a'); log.length = 0; await save(); out.push(log.splice(0));
        out = [out, asked.length];""")
    assert out == [["saving true", "a", "A2"], ["saving false", "No", "A2"], ["saving true", "hide", "saving false", 0], ["hide", "saving false"]]
    assert sent == 2


@pytest.mark.parametrize("taken", [True, False, "new", "in part"])
def test_an_answer_after_the_form_was_closed_is_said_and_touches_no_other(tmp_path, taken):
    """In part: of several new tasks the second wasn't made, so none is said to be saved, and the first is deleted. One new
    task may be saved all the same, as was said at the close: it isn't, at a later opening either."""
    assert edited(tmp_path, f"const taken = {json.dumps(taken)};" + """
        let made = 0; const onCreated = () => { made++; };
        if (taken === 'in part') Object.assign(app, { batch: () => ['x', 'typed', 'z'], batchNeeds: () => [],
          saveBatch: async (titles, data, createOf, tell) => { createOf(0).sent.push(data); createOf(1).sent.push(data); await ask('several'); tell('No'); return [{ id: '1' }]; } });
        const id = ['new', 'in part'].includes(taken) ? null : 'a';
        app.openEditModal(id, { onCreated }); fields.title = 'typed'; await save(); host.hide(); app.hostClosed(host);
        app.openEditModal('b'); const other = app.opening(); log.length = 0;
        await answers(taken === true ? { id: 'a' } : null); out = [notices, [...log], fields.title, app.opening() === other, other.why, made];
        app.openEditModal(null); out.push(deleted);""") == [
            ["Saved: “typed”" if taken is True else "“typed” wasn’t saved: No"], [], "B", True, "", 0, ["made-1", "made-2"] if taken == "in part" else []]


@pytest.mark.parametrize("ends, gone", [
    ("await answers(null); host.hide(); app.hostClosed(host); app.openEditModal('b');", ["made-1"]),         # Cancel, Esc
    ("await answers(null); host.hide(); app.openEditModal('b'); app.hostClosed(host);", ["made-1"]),         # another opening before the close is told
    ("await answers(null); host.hide(); app.openIn(panel, 'b'); app.hostClosed(host);", ["made-1"]),         # the panel's
    ("await answers(null); app.saveComment = () => ask('file'); await save(); host.hide(); app.hostClosed(host); await answers(true);", ["made-1"]),   # a Save waits for a file
    ("host.hide(); app.hostClosed(host); await answers({ id: 'n' }); app.openEditModal('b');", []),           # closed with a yes, then saved
    ("await answers({ id: 'n' }); app.hostClosed(host); app.openIn(panel, 'b'); app.openEditModal(null);", []),
    ("await answers(null); await save(); await answers({ id: 'n' }); app.hostClosed(host); app.openEditModal(null);", []),
])
def test_a_new_task_given_up_after_a_save_without_an_answer_is_deleted_and_a_saved_one_never(tmp_path, ends, gone):
    assert edited(tmp_path, PANEL + f"""
        on = false;
        app.openEditModal(null, {{ onCreated: nothing }}); fields.title = 'typed'; await save(); {ends} out = deleted;""") == gone


def test_a_dialogs_save_without_an_answer_is_looked_for_before_the_next(tmp_path):
    """What had arrived is no change any more, nor held for someone else's; the list not loaded, nothing is sent and the form says why."""
    assert edited(tmp_path, """
        app.fillFields = task => { fields = { ...task, description: '', tags: [], keep: false, rec_type: null, rec_interval: 1, rec_from: 'due', due_date: null, importance: 'normal' }; };
        app.openEditModal('a'); fields.title = 'one'; await save(); await answers({ why: 'unanswered' });
        fields.title = 'one two'; loads = () => false; await save(); out = [asked.length, app.opening().why, fields.title];
        const { loadFor } = app; app.loadFor = async () => ({ task: null, why: 'signed out' }); await save(); out.push(app.opening().why); app.loadFor = loadFor;
        loads = () => { app.st.tasks[0] = { id: 'a', title: 'one' }; return true; }; await save(); out.push(asked.length, asked.at(-1)[2]);""") == [
            1, "no answer", "one two", "signed out here", 2, {"title": "one two", "was": {"title": "one"}}]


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
        app.openEditModal(null, { title: 'x', onCreated }); await save();
        await answers(null); await save(); await answers({ id: 'n' });
        out.push(made);""")
    assert left is True
    assert refused == ["n"]


PANEL = """
let on = true;
const panel = { ...host, el: { append(form) { form.parentNode = this; } }, keeps: true, seesLater: true, mayFocus: () => false,
  show() { on = true; log.push('panel show'); }, hide() { on = false; }, shown: () => on, saving() {} };
app.showInPanel = id => app.opening()?.task?.id === id || app.openIn(panel, id);
"""


def test_the_panel_takes_the_form_and_says_itself_what_was_seen(tmp_path):
    """The panel beside the list says when a task was seen, and a dialog's late close ends nothing of its opening."""
    out = edited(tmp_path, PANEL + """
        const seen = []; app.markSeen = id => { seen.push(id); }; app.showInPanel = () => false;
        app.openEditModal('b'); log.length = seen.length = 0;
        app.openIn(panel, 'a');
        out = [log.splice(0), app.opening().reads, app.form.parentNode === panel.el, seen];
        app.opening().onCreated = nothing; app.hostClosed(host);
        out.push(app.opening().onCreated === nothing);""")
    assert out == [["hide", "reads false", "panel show"], False, True, [], True]


@pytest.mark.parametrize("several", [False, True])
def test_a_save_that_throws_leaves_the_form(tmp_path, several):
    """With what was typed, and whoever waits for the tasks still waiting."""
    assert edited(tmp_path, f"const several = {json.dumps(several)};" + """
        process.on('unhandledRejection', nothing);
        const fails = async () => { throw new Error('no'); }, onCreated = nothing; app.createTask = app.saveBatch = fails;
        if (several) { app.batch = () => ['x', 'y']; app.batchNeeds = () => []; }
        document.getElementById('task-edit-id').value = '';
        app.openEditModal(null, { onCreated }); fields.title = 'typed'; log.length = 0; await save();
        out = [log, fields.title, app.opening().onCreated === onCreated, app.opening().saving, app.opening().why];""") == [
            ["saving true", "saving false"], "typed", True, False, "no answer"]


def test_the_door_stays_shut_while_something_isnt_saved(tmp_path):
    """Whoever asks: another task, a new one, the same task anew."""
    out = edited(tmp_path, PANEL + """
        app.openIn(panel, 'a'); const mine = app.opening();
        out = [app.openIn(panel, 'a'), app.opening() === mine];
        const held = app.opening(); fields.title = 'typed';
        out.push(app.openIn(panel, 'b'), app.openIn(host, null), app.openIn(panel, 'a'), app.opening() === held, fields.title);
        app.openEditModal('b'); app.openEditModal(null); out.push(app.opening() === held, questions, app.opening().next.id);
        app.openEditModal('a'); out.push(app.opening().next, questions);
        fields.title = 'A'; app.notesUploading = () => true; out.push(app.openIn(panel, 'b'));
        app.notesUploading = () => false; app.commentTyped = () => true; out.push(app.openIn(panel, 'b'));
        app.commentTyped = () => false; out.push(app.openIn(panel, 'b'));""")
    assert out == [True, False, False, False, False, True, "typed", True, 2, None, None, 2, False, False, True]


@pytest.mark.parametrize("end", ["taken", "typed on", "refused", "exception", "a comment refused", "no such name"])
def test_what_would_leave_waits_for_all_to_be_saved(tmp_path, end):
    """The last act asked for runs when the save took everything; else it is
    dropped, the text and the panel stay, and no save counts as under way. Typed
    on meanwhile, it is asked about."""
    left, title, state, unsaved, asks, waits, later = edited(tmp_path, PANEL + f"const end = {json.dumps(end)};" + """
        process.on('unhandledRejection', nothing);
        app.openIn(panel, 'a'); const mine = app.opening(); fields.title = 'typed';
        let comment; if (end === 'a comment refused') app.saveComment = () => new Promise(done => { comment = done; });
        if (end === 'no such name') app.uploadsDone = async () => { app.checkAssignee = () => false; };
        if (end === 'exception') app.writeTask = () => new Promise((_, no) => { answer = () => no(new Error('no')); });
        app.form.submit({ preventDefault: nothing });
        app.openEditModal(null); app.openEditModal('b');
        await settle();
        if (end === 'typed on') fields.title = 'typed on';
        if (comment) { comment(false); await settle(); }
        else if (end !== 'no such name') await answers(end === 'refused' ? null : { id: 'a', title: 'typed' });
        out = [app.opening() !== mine, fields.title, app.saveState(), app.unsaved(), questions, app.opening().next?.id];
        app.saveComment = async () => true; app.checkAssignee = () => true; app.writeTask = async () => ({ id: 'a' });
        const sees = app.opening(); await save(); out.push(app.opening() === sees);""")
    assert (left, title) == {"taken": (True, "B"), "typed on": (False, "typed on")}.get(end, (False, "typed"))
    assert state == "" and unsaved == (end != "taken")
    assert asks == (end == "typed on"), "the act ran though the save hadn't taken all"
    assert waits == ("b" if end == "typed on" else None)
    assert later, "an act that was dropped ran after a later save"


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
    """Typed in the panel (typed back after a refusal, no more), a dialog's save out or refused, a comment kept."""
    assert edited(tmp_path, PANEL + """
        const asks = () => { let on = false; leaving[0]({ preventDefault() { on = true; } }); return on; };
        app.openIn(panel, 'a'); out = [asks()]; fields.title = 'x'; out.push(asks());
        await save(); await answers(null); out.push(asks()); fields.title = 'A'; out.push(asks()); fields.title = 'x'; on = false; out.push(asks());
        app.showInPanel = () => false;
        app.openEditModal('a'); out.push(asks()); fields.title = 'x'; await save(); out.push(asks()); await answers(null); out.push(asks());
        host.hide(); out.push(asks()); app.keepText({ key: 'a', title: 'A', list: '', comment: 'c' }); out.push(asks());""") == [
            False, True, True, False, False, False, True, True, False, True]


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
    (tmp_path / "util.mjs").write_text("export const composing = () => false;\n", encoding="utf-8")
    fields.write_text(source.replace("./taskutil.js", "./taskutil.mjs").replace("./util.js", "./util.mjs").replace("../tasks-core.js", "./tasks-core.mjs"),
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
          { tags: ['y'] }, { tags: [] }, { importance: 'low' }, { list: 'b' }, { assignee: null }, { keep: true },
          { rec_type: 'weekly' }, { rec_interval: 3 }, { rec_from: 'completion' }, { assignee: undefined }]) {
          app.openEditModal('a'); Object.assign(fields, typed); await save();
          out.push([Object.keys(asked.at(-1)[2]).filter(k => k !== 'was').map(k => k.replace(/^(add|remove)_/, '')), Object.keys(mergeOpened(base, base, { ...base, ...typed }, now).write)]);
          await answers({ id: 'a' });
        }""")
    repeat = {"rec_type", "rec_interval", "rec_from", "keep"}
    fields = {"title", "description", "due_date", "start_date", "tags", "importance", "list", "assignee"} | repeat
    assert len(cases) == 14
    for sent, written in cases:
        assert sent
        assert set(written) == fields - set(sent) - (repeat if repeat & set(sent) else set())


# The panel on a task of every field, which change() changes from outside.
OUTSIDE = """
app.fillFields = task => { fields = { title: task.title, description: task.description || '', tags: task.tags || [], keep: false,
  rec_type: null, rec_interval: 1, rec_from: 'due', due_date: task.due_date || null, importance: task.importance || 'normal' }; };
const change = data => { app.st.tasks = app.st.tasks.map(t => t.id === 'a' ? { ...t, ...data } : t); return app.mergeOpening(); };
const click = (what, field) => els['task-edit-outside'].on.click[0]({ target: { closest: () => ({ dataset: { [what]: field }, closest: () => null }) } });
app.openIn(panel, 'a'); const mine = app.opening();
"""


def test_a_change_from_outside_goes_into_a_field_nobody_typed_in(tmp_path):
    """Unchanged: nothing. Untouched: the task's value, which is then what the
    form is held against. Typed the same: nothing left to save."""
    out = edited(tmp_path, PANEL + OUTSIDE + """
        change({}); out = [change({})];
        fields.title = 'mine'; out.push(change({ description: 'theirs' }), fields.description, fields.title, mine.outside, app.unsaved());
        await save(); out.push(asked[0][2]); await answers({ id: 'a', title: 'mine', description: 'theirs' }); out.push(app.unsaved());
        fields.title = 'both'; change({ title: 'both' }); out.push(mine.outside, app.unsaved(), app.opening() === mine);""")
    assert out == [False, True, "theirs", "mine", {}, True, {"title": "mine", "was": {"title": "A"}}, False, {}, False, True]


def test_a_field_changed_here_and_outside_is_asked_about(tmp_path):
    """Save stops, both texts stay; a further change shows the newer one."""
    first, asked, taken, kept = edited(tmp_path, PANEL + OUTSIDE + """
        fields.title = 'mine'; change({ title: 'theirs' }); await save();
        out = [[fields.title, { ...mine.outside }, app.unsaved(), asked.length, notices.length]];
        change({ title: 'newer' }); out.push({ ...mine.outside });
        click('take', 'title'); out.push([fields.title, mine.outside, app.unsaved()]);
        fields.title = 'mine'; change({ title: 'theirs' }); click('keep', 'title');
        const kept = [fields.title, mine.outside, app.unsaved()];
        change({ title: 'again' }); kept.push({ ...mine.outside }); click('keep', 'title'); await save();
        out.push([...kept, asked.at(-1)[2]]);""")
    assert first == ["mine", {"title": "theirs"}, True, 0, 1]
    assert asked == {"title": "newer"}
    assert taken == ["newer", {}, False]
    assert kept == ["mine", {}, True, {"title": "again"}, {"title": "mine", "was": {"title": "again"}}]


def test_nothing_is_merged_during_a_save_or_a_composition(tmp_path):
    out = edited(tmp_path, PANEL + OUTSIDE + """
        app.form.compositionstart(); change({ title: 'N' }); out = [fields.title];
        app.follow = () => { app.mergeOpening(); };
        app.form.compositionend(); await settle(); out.push(fields.title);
        fields.title = 'mine'; await save(); change({ importance: 'high', title: 'mine' }); out.push(fields.importance);
        fields.title = 'mine, on'; await answers({ id: 'a', title: 'mine', importance: 'high' });
        out.push(fields.importance, fields.title, app.unsaved(), mine.outside);""")
    assert out == ["A", "N", "normal", "high", "mine, on", True, {}]


def test_a_value_the_server_keeps_otherwise_is_no_one_elses(tmp_path):
    """Sent here and typed on: no question about one's own text."""
    assert edited(tmp_path, PANEL + OUTSIDE + """
        fields.tags = ['X']; await save(); fields.tags = ['X', 'y']; await answers({ id: 'a', title: 'A', tags: ['x'] });
        out = [mine.outside, mine.data.tags, fields.tags];""") == [{}, ["x"], ["X", "y"]]


def test_tags_are_sent_as_what_changed(tmp_path):
    """Against what the form began from; a new order is none, and an
    untouched field takes the task's tags all the same; a spelling is one."""
    assert edited(tmp_path, PANEL + OUTSIDE + """
        change({ tags: ['x', 'y'] }); fields.tags = ['y', 'x']; out = [app.unsaved()];
        change({ tags: ['x', 'y', 'z'] }); out.push(fields.tags, mine.outside);
        fields.tags = ['x', 'Z', 'new']; await save(); out.push(asked[0][2]);""") == [
        False, ["x", "y", "z"], {}, {"add_tags": ["Z", "new"], "remove_tags": ["y", "z"]}]


@pytest.mark.parametrize("typed_on", [False, True])
def test_a_tag_that_came_with_the_answer_is_someone_elses(tmp_path, typed_on):
    """The form takes it; with more typed meanwhile it is asked about, never
    taken off by the next Save."""
    outside, tags, unsaved = edited(tmp_path, PANEL + OUTSIDE + f"const typedOn = {json.dumps(typed_on)};" + """
        fields.tags = ['mine']; await save(); if (typedOn) fields.tags = ['mine', 'more'];
        await answers({ id: 'a', title: 'A', tags: ['theirs', 'mine'] });
        out = [mine.outside, fields.tags, app.unsaved()];""")
    assert (outside, tags, unsaved) == (({"tags": ["theirs", "mine"]}, ["mine", "more"], True) if typed_on
                                        else ({}, ["theirs", "mine"], False))


def test_an_answer_during_a_composition_is_merged_after_it(tmp_path):
    """With what was sent, so its value as the server keeps it isn't asked about."""
    assert edited(tmp_path, PANEL + OUTSIDE + """
        app.follow = () => { app.mergeOpening(); };
        fields.tags = ['X']; await save(); app.form.compositionstart(); fields.tags = ['X', 'y'];
        await answers({ id: 'a', title: 'A', tags: ['x'] }); app.form.compositionend(); await settle();
        out = [mine.outside, mine.data.tags, fields.tags, app.unsaved()];""") == [{}, ["x"], ["X", "y"], True]


def test_a_sent_value_found_answers_only_once(tmp_path):
    """Arrived, it is settled: found again later it is someone's, and asked about."""
    sent, outside, saves = edited(tmp_path, PANEL + OUTSIDE + """
        fields.title = 'one'; await save(); await answers({ why: 'unanswered' });
        change({ title: 'one' }); out = [mine.sent];
        fields.title = 'two'; change({ title: 'three' }); click('keep', 'title');
        change({ title: 'one' }); await save(); out.push(mine.outside, asked.length);""")
    assert (sent, outside, saves) == (None, {"title": "one"}, 1)


@pytest.mark.parametrize("arrived", [True, False])
def test_a_lost_save_typed_back_is_still_unsaved(tmp_path, arrived):
    """It may be written: the panel doesn't let go, and the next Save settles it."""
    out = edited(tmp_path, PANEL + OUTSIDE + f"const arrived = {json.dumps(arrived)};" + """
        fields.title = 'one'; await save(); await answers({ why: 'unanswered' }); fields.title = 'A';
        out = [app.unsaved(), app.openIn(panel, 'b')];
        loads = () => { if (arrived) app.st.tasks[0] = { id: 'a', title: 'one' }; return true; };
        await save(); if (arrived) { out.push(asked.at(-1)[2]); await answers({ id: 'a', title: 'A' }); }
        out.push(asked.length, app.unsaved());""")
    assert out == [True, False, *([{"title": "A", "was": {"title": "one"}}, 2] if arrived else [1]), False]


@pytest.mark.parametrize("arrived", ["yes", "no", "changed", "no list"])
def test_after_a_save_without_an_answer_the_list_is_asked_first(tmp_path, arrived):
    """What had arrived counts as saved, the rest goes with the right base."""
    sent, left, reloads, saves, last = edited(tmp_path, PANEL + OUTSIDE + f"const arrived = {json.dumps(arrived)};" + """
        fields.title = 'one'; await save(); await answers({ why: 'unanswered' });
        const sent = mine.sent; fields.title = 'one two';
        loads = () => { if (arrived === 'no list') return false;
          app.st.tasks[0] = { id: 'a', title: { yes: 'one', no: 'A', changed: 'theirs' }[arrived] }; return true; };
        await save(); out = [sent, mine.sent, reloads, asked.length, asked.at(-1)[2]];""")
    assert sent == {"title": "one"} and reloads == 1
    assert (left, saves, last["was"]) == {
        "yes": (None, 2, {"title": "one"}), "no": ({"title": "one"}, 2, {"title": "A"}),
        "changed": ({"title": "one"}, 1, {"title": "A"}), "no list": ({"title": "one"}, 1, {"title": "A"})}[arrived]


@pytest.mark.parametrize("found", ["theirs", "the same", "nothing", "no task", "no list"])
def test_a_409_loads_the_list_and_asks(tmp_path, found):
    """With nothing to ask the rest is sent once more, never on and on."""
    outside, gone, saves, reloads, said, title, busy = edited(tmp_path, PANEL + OUTSIDE + f"const found = {json.dumps(found)};" + """
        loads = () => { if (found === 'no list') return false;
          if (found === 'no task') app.st.tasks.shift();
          else app.st.tasks[0] = { id: 'a', title: { theirs: 'theirs', 'the same': 'mine', nothing: 'A' }[found] };
          return true; };
        fields.title = 'mine'; fields.importance = 'high'; await save(); await answers({ why: 'conflict' });
        if (asked.length === 2) await answers({ why: 'conflict' });
        out = [mine.outside, mine.gone, asked.length, reloads, notices.length, fields.title, app.saveState()];""")
    assert (title, busy) == ("mine", "")
    assert (outside, gone, saves, reloads, said) == {
        "theirs": ({"title": "theirs"}, "", 1, 1, 1), "the same": ({}, "", 2, 2, 1), "nothing": ({}, "", 2, 2, 1),
        "no task": ({}, "changed", 1, 1, 0), "no list": ({}, "", 1, 1, 1)}[found]


def test_a_task_gone_or_only_read_keeps_what_is_typed(tmp_path):
    out = edited(tmp_path, PANEL + OUTSIDE + """
        fields.title = 'mine'; const all = app.st.tasks; app.st.tasks = []; app.mergeOpening();
        out = [mine.gone, app.unsaved()]; app.st.tasks = all; app.mergeOpening(); out.push(mine.gone);
        app.writesTask = () => false; app.mergeOpening(); await save();
        out.push(mine.reads, app.unsaved(), app.openIn(panel, 'b'), asked.length, fields.title);
        app.writesTask = () => true; app.mergeOpening(); out.push(mine.reads, app.unsaved());
        fields.title = 'A'; app.writesTask = () => false; app.mergeOpening(); out.push(app.unsaved());""")
    assert out == ["gone", True, "", True, True, False, 0, "mine", False, True, False]


def test_text_typed_during_the_save_that_makes_a_task_read_only_stays(tmp_path):
    assert edited(tmp_path, PANEL + OUTSIDE + """
        fields.title = 'one'; await save(); fields.title = 'one two'; app.writesTask = () => false;
        await answers({ id: 'a', title: 'one' }); out = [mine.reads, app.unsaved(), fields.title];""") == [True, True, "one two"]


def test_only_the_dialog_knows_the_dialog():
    """The parts ask for the opening or its host; the <dialog> is taskdialog.js's."""
    files = [PUBLIC / "tasks.js", *sorted((PUBLIC / "js").glob("task*.js"))]
    assert PUBLIC / "js" / "taskdialog.js" in files and len(files) > 20
    found = [f"{f.name}:{n}: {line.strip()}" for f in files if f.name != "taskdialog.js"
             for n, line in enumerate(f.read_text(encoding="utf-8").splitlines(), 1)
             if re.search(r"(?<![\w-])(?:app\.modal|modal\.(?:open|close|showModal))\b", line)]
    assert not found, found
