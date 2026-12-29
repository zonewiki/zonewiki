"""A task's name in the browser, <id>@<space>, in Node.

It changes only with the task's space (public/js/tasknames.js). What the page
holds of a task follows a move made on it; one moved elsewhere is gone, and what
was typed in its form stays there. That the server's name stays the same when
another copy comes or goes: TestTheTaskListsNameTheCopies in go/internal/web,
and in the browser test_task_tags.py.
"""

import json
import shutil

import pytest

from tests.test_page_user import TASK_DATA, TASK_STUBS, page_user_run

pytestmark = pytest.mark.skipif(shutil.which("node") is None, reason="needs node")

# The task app with the real form, merge and data: `lists` puts tasks into the
# app, `answers` has the server answer them, and `closed` those closed. `bodies`: each write's path and what it said.
APP = TASK_DATA + """
const { initTaskEdit } = await js('taskedit.js');
const { initTaskMerge } = await js('taskmerge.js');
const nothing = () => {};
const task = id => ({ id, space: id.split('@')[1], title: 'A' });
const lists = (...words) => { app.st.tasks = words.map(task); };
let closed = [];
const answers = (...words) => { tasks = words.map(task); read = path => Response.json(path.includes('/closed?') ? { tasks: closed.map(task) } : tasks); };
let fields = {}, on = false;
const bodies = [];
const writes = f => { reply = (path, opts) => { const body = opts.body ? JSON.parse(opts.body) : null; bodies.push([decodeURIComponent(path.replace('/api/tasks/', '')), body]);
  return f(body, path); }; };
const panel = keeps => ({ el: { append: nothing }, keeps, show() { on = true; }, hide() { on = false; }, shown: () => on, setReads: nothing,
  mayFocus: () => false, sent() { if (!keeps) on = false; }, saved: nothing, refused() { on = true; } });
Object.assign(app, { dialogHost: panel(false), addBtn: element(), wontDoBtn: element(), form: element(), openEdit: null,
  readFields: () => ({ ...fields }), takeFields: data => { Object.assign(fields, data); }, fillTyped: typed => { fields = { ...typed }; },
  fillFields: t => { fields = { title: t?.title, description: '', tags: [], keep: false, rec_type: null, rec_interval: 1, rec_from: 'due', due_date: null, importance: 'normal' }; },
  writesTask: () => true, checkAssignee: () => true, isPrivateList: () => false, batch: () => null, mergeComment: () => ({}), saveComment: async () => true,
  uploadsDone: async () => {}, notesUploading: () => false, commentUploading: () => false, commentTyped: () => false, movedOn: () => false,
  confirmOpenSubtasks: async () => true, busy: () => false, activeSort: () => null });
for (const name of ['startTitle', 'renderHistory', 'renderFollow', 'startComments', 'renderComments', 'setCommentReads', 'redrawNotes', 'setNotesPreview', 'setReads',
  'fitNotes', 'syncPanel', 'holdKeys', 'follow', 'relist', 'showNotes', 'takeShorthand', 'discussing', 'updateSelectionClasses', 'syncSelBar']) app[name] = nothing;
delete app.lastOpening; delete app.renameForm;
Object.assign(app, initTaskEdit(app), initTaskMerge(app));
const open = (id, keeps = true) => { app.openIn(panel(keeps), id); fields.title = 'typed'; };
const save = async () => { app.form.on.submit({ preventDefault: nothing }); await settle(); };
globalThis.CSS = { escape: id => id };
const names = () => app.st.tasks.map(t => t.id);
"""


def run(tmp_path, body: str):
    return page_user_run(tmp_path, APP + body, TASK_STUBS)


# With the selection, whose writes are of several; `echo` answers each as the server
# does, `as` naming one otherwise (moved).
SELECT = """
const { initTaskSelect } = await js('taskselect.js');
Object.assign(app, initTaskSelect(app), { listLabel: ref => ref, updateSelectionClasses: nothing });
const echo = (as = {}) => writes((body, path) => {
  const undo = { fields: { importance: { back: null, left: 'high' } } }, history = [{ at: '2026-01-02T10:00', event: 'done' }];
  const answer = id => ({ ...task(as[id] || id), undo, keep: id.startsWith('k'),
    ...((body.completed || body.wont_do) && !id.startsWith('k') && { closed_at: '2026-01-02T10:00', history }) });
  const ids = body.ids || body.tasks?.map(t => t.id);
  return Response.json(ids ? ids.map(answer) : answer(decodeURIComponent(path.split('/').at(-1))));
});
"""


REFUSED = "writes(() => new Response('No such task', { status: 404, headers: { 'Content-Type': 'text/plain' } }));"


@pytest.mark.parametrize("now", [["b@dev"], ["a@dev"], ["a@dev", "b@dev"]], ids=["deleted", "moved", "another space has its id"])
def test_a_form_whose_task_went_elsewhere_keeps_its_text(tmp_path, now):
    """Not followed, nor is anything sent to another copy: said, and to be copied out."""
    form, gone, words, typed, saved, unsaved = run(tmp_path, f"""
        lists('a@ops', 'b@dev'); answers(...{json.dumps(now)}); open('a@ops');
        await app.refresh(); app.mergeOpening();
        out = [app.opening().task.id, app.opening().gone];
        {REFUSED}
        await save(); out.push(said.join(), fields.title, bodies.map(([id]) => id), app.unsaved());""")
    assert (form, gone, typed, unsaved) == ("a@ops", "gone", "typed", True)
    assert saved == ["a@ops"] and "No such task" in words


# One's own move, by a write of one task and of several (a key, a drop, the
# selection bar), and by another list of the page.
MOVES = {
    "one": "await app.updateTask('a@ops', { list: 'dev/todo' });",
    "several": "await app.moveTasks([...app.st.tasks], 'dev/todo', false, false);",
}


@pytest.mark.parametrize("move", MOVES.values(), ids=MOVES)
def test_ones_own_move_is_followed(tmp_path, move):
    """The rows, the selection, the open form with what is typed in it, and the undo."""
    form, typed, selected, rows, saved, undone = run(tmp_path, SELECT + f"""
        lists('a@ops', 'b@dev'); answers('a@dev', 'b@dev'); open('a@ops'); app.setOwnOrder([]);
        app.st.selectedId = 'a@ops'; app.st.selectedIds = new Set(['a@ops']);
        echo({{ 'a@ops': 'a@dev' }}); {move} await app.refresh(); app.mergeOpening();
        out = [[app.opening().task.id, els['task-edit-id'].value, app.opening().gone], fields.title, [app.st.selectedId, ...app.st.selectedIds], names()];
        const undo = app.st.pendingUndo; bodies.length = 0; echo(); await save(); out.push(bodies.map(([id]) => id));
        bodies.length = 0; echo({{ 'a@dev': 'a@ops' }}); answers('a@ops', 'b@dev'); app.st.pendingUndo = undo ?? (() => app.undoWrite({{ ...task('a@dev'), undo: {{}} }}));
        await app.triggerUndo(); await settle(); await app.refresh();
        out.push([bodies.map(([path, body]) => body.tasks?.map(t => t.id) ?? [path]).flat().filter(id => id[0] === 'a'), names(), app.opening().task.id]);""")
    assert (form, typed, selected) == (["a@dev", "a@dev", ""], "typed", ["a@dev", "a@dev"])
    assert rows == ["a@dev", "b@dev"] and saved == ["a@dev"]
    assert undone == [["a@dev"], ["a@ops", "b@dev"], "a@ops"]


def test_a_move_of_two_copies_is_followed_only_where_it_can_be_told(tmp_path):
    assert run(tmp_path, """
        const { nameSince, noteMoves } = await js('tasknames.js');
        noteMoves(['a@ops', 'b@ops', 'a@dev'], ['a@home', 'b@home', 'a@dev'].map(task));   // a@dev stays
        noteMoves(['c@ops', 'c@dev'], [task('c@home')]);   // one of them isn't answered
        noteMoves(['b@home'], [task('b@ops')]);   // and back
        out = ['a@ops', 'a@dev', 'b@ops', 'b@home', 'c@ops', 'c@dev'].map(id => nameSince([], id));
        out.push(nameSince([task('a@ops')], 'a@ops'));""") == ["a@home", "a@dev", "b@ops", "b@ops", "c@ops", "c@dev", "a@ops"]


@pytest.mark.parametrize("own", [True, False], ids=["moved here", "moved elsewhere"])
def test_a_draft_comes_back_under_the_new_name(tmp_path, own):
    """Refused after another task's form opened, its task in another space by then."""
    assert run(tmp_path, f"""
        const {{ noteMoves }} = await js('tasknames.js');
        lists('a@ops', 'b@ops', 'c@ops'); open('a@ops', false);
        let answer; writes(() => new Promise(r => {{ answer = r; }}));
        globalThis.fetch = async (path, opts = {{}}) => opts.method ? reply(path, opts) : read(path);
        await save(); app.openIn(panel(false), 'b@ops');
        if ({json.dumps(own)}) noteMoves(['a@ops'], [task('a@dev')]);
        answer(new Response('No', {{ status: 400 }})); await settle();
        answers('a@dev', 'b@ops', 'c@ops'); await app.refresh();
        app.openIn(panel(false), 'c@ops'); const other = fields.title;
        app.openIn(panel(false), 'a@dev'); out = [other, fields.title];""") == ["A", "typed"]


def test_a_draft_isnt_shown_in_the_other_copy(tmp_path):
    assert run(tmp_path, """
        lists('a@dev', 'a@ops'); open('a@ops', false); let answer; writes(() => new Promise(r => { answer = r; }));
        await save(); app.openIn(panel(false), 'a@dev'); answer(new Response('No', { status: 400 })); await settle();
        app.openIn(panel(false), 'a@dev'); out = [fields.title]; app.openIn(panel(false), 'a@ops'); out.push(fields.title);""") == ["A", "typed"]


def test_an_undo_doesnt_offer_back_what_a_move_shared(tmp_path):
    """Though the task has another name by then."""
    assert run(tmp_path, SELECT + """
        reply = () => Response.json([{ ...task('a@dev'), undo: {} }]); answers('a@dev'); app.dismissUndo();
        await app.moveTasks([{ ...task('a@~/alice/home'), private: true }], 'dev/todo', false, false);
        out = !!app.st.pendingUndo;""") is False


def test_a_yes_to_a_move_goes_with_its_task(tmp_path):
    """One task, and one of several."""
    several, one = run(tmp_path, SELECT + """
        app.confirmMove = async () => true;
        const ask = () => writes((body, path) => bodies.length === 1 ? Response.json({ error: 'Sure?', confirm: 'yes', ...(body.tasks && { id: 'a@ops' }) }, { status: 409 })
          : Response.json(body.tasks ? [task('a@home'), task('b@home')] : task('a@home')));
        lists('a@ops', 'b@ops'); ask(); await app.moveTasks([...app.st.tasks], 'home/todo', false, false); out = [bodies.splice(0)];
        lists('a@ops', 'b@ops'); ask(); await app.updateTask('a@ops', { list: 'home/todo' }); out.push(bodies);""")
    fields = {"list": "home/todo"}
    assert several[1][1]["tasks"] == [{"id": "a@ops", **fields, "confirm": "yes"}, {"id": "b@ops", **fields}]
    assert one[1] == ["a@ops", {**fields, "confirm": "yes"}]


COMMENT_STUBS = {
    **TASK_STUBS, "figures.js": "export const renderFigures = () => {};\n",
    "tasktexts.js": TASK_STUBS["tasktexts.js"] + "export const highlightIn = () => {};\n",
    "html.js": "export const SAFE_HREF_RE = /x/, html = () => '', attrs = html, trusted = html, putHtml = () => {};\n",
    "surface-markdown.js": """export const field = { text: '' };
        export const markdownSurface = () => ({ element: { addEventListener() {}, contains: () => false }, onInput() {}, getText: () => field.text,
          setText(text) { field.text = text; }, focus() {}, setReadOnly() {}, hasFocus: () => false, linksFor: async text => { await field.upload; return { linked: text, bare: text }; }, skipUploads() {}, uploading: () => false });""",
}

# What the drawing of figures asks of a browser.
SCREEN = "document.documentElement = element(); globalThis.matchMedia = () => element();\n"


def test_an_upload_names_its_task_as_it_was_when_the_file_was_added(tmp_path):
    """Sent again by that name once the question about a taken name is answered, also where the
    task moved meanwhile: not after it, its new space may be wider. A new task: its id alone."""
    stubs = {name: text for name, text in TASK_STUBS.items() if name != "tasktexts.js"}
    assert page_user_run(tmp_path, SCREEN + APP + """
        const { initTaskNotes } = await js('tasknotes.js'), { uploadFile } = await js('uploads.js');
        const { File } = await import('node:buffer');
        const { formUploads } = initTaskNotes(app), tasksSent = [];
        els['upload-conflict-modal'] = Object.assign(element(), { showModal() {} });
        els['upload-conflict-name'] = Object.assign(element(), { focus() {}, select() {} });
        reply = (path, opts) => tasksSent.push(opts.body.get('task')) % 2 ? Response.json({ filename: 'a.txt' }, { status: 409 }) : Response.json({ url: '/u' });
        for (const id of ['a@ops', null]) {
          lists('a@ops'); app.openIn(panel(false), id);
          if (!id) app.opening().newTaskId = 'made-1';
          const up = uploadFile(new File(['x'], 'a.txt'), { task: formUploads.task(), newTask: formUploads.newTask() });
          await settle(); lists('a@dev');
          els['upload-conflict-confirm'].onclick();
          await up;
        }
        out = tasksSent;""", stubs) == ["a@ops", "a@ops", "made-1", "made-1"]


# Closed while a file uploads into its comment, the task then moved here.
def test_a_comment_goes_to_its_task_moved_here_meanwhile(tmp_path):
    """It stays in the field where the task was moved elsewhere."""
    paths, kept = page_user_run(tmp_path, """
        const at = document.getElementById;
        document.getElementById = id => Object.assign(at(id), { children: [], setAttribute() {}, before() {}, contains: () => false, focus() {} });
        """ + APP + """
        const { field } = await js('surface-markdown.js'), { initTaskComments } = await js('taskcomments.js'), { noteMoves } = await js('tasknames.js');
        delete app.renderComments; delete app.startComments; delete app.commentTyped; delete app.saveComment;
        Object.assign(app, { htmlOf: () => '', ownsSpaceOf: () => false });
        Object.assign(app, initTaskComments(app));
        lists('a@ops'); answers('a@dev'); app.openIn(panel(false), 'a@ops'); app.toComment(); field.text = 'mine';
        writes(({ text }) => Response.json({ ...task('a@dev'), comments: [{ id: 'c1', at: '', text }] }));
        let uploaded; field.upload = new Promise(r => { uploaded = r; });
        const saved = app.addComment(); app.hostClosed(app.opening().host); on = false;
        noteMoves(['a@ops'], [task('a@dev')]); await app.refresh(); uploaded(); await saved; await settle(); out = [bodies.splice(0).map(([path]) => path)];
        lists('b@ops'); answers('b@dev'); app.openIn(panel(false), 'b@ops'); app.toComment(); field.text = 'mine'; await app.refresh();
        """ + REFUSED + """
        const ok = await app.addComment(); await settle(); out.push([ok, field.text, bodies.map(([path]) => path)]);""", COMMENT_STUBS)
    assert paths == ["a@dev/comments"]
    assert kept == [False, "mine", ["b@ops/comments"]]


def test_an_unfollow_and_my_tasks_order_go_by_the_bare_id(tmp_path):
    """As the server keeps them (people.unfollowed)."""
    assert run(tmp_path, """
        const { people } = await js('taskutil.js');
        lists('a@ops'); app.listChoices = [{ ref: 'ops/todo', following: '2026-01-01' }]; app.taskList = () => 'ops/todo';
        writes(() => Response.json(task('a@ops')));
        await app.setFollow('a@ops', false); out = [[...people.unfollowed]];
        await app.setFollow('a@ops', true); out.push([...people.unfollowed]);""") == [["a"], []]
