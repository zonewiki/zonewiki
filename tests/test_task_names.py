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
  confirmOpenSubtasks: async () => true, busy: () => false, activeSort: () => null,
  listChoices: [{ ref: 'ops/todo', space: 'ops', store: 'ops', space_title: 'Operations' }] });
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


def test_the_task_chosen_while_a_save_is_out_is_followed(tmp_path):
    assert run(tmp_path, """
        lists('a@ops', 'b@ops'); open('a@ops'); let answer; writes(() => new Promise(r => { answer = r; }));
        app.st.selectedIds = new Set(['b@ops']); app.movedOn = next => { out = [next.id, ...next.selected]; return true; };
        await save(); app.leaveFor(nothing, 'b@ops');
        reply = () => Response.json(task('b@dev')); await app.updateTask('b@ops', { list: 'dev/todo' });
        answer(Response.json(task('a@ops'))); await settle();""") == ["b@dev", "b@dev"]


def test_another_list_of_the_page_follows_the_move(tmp_path):
    """By its next read: its rows, selection, ticked tasks, news, open form and comments."""
    assert run(tmp_path, SELECT + """
        const { noteMoves } = await js('tasknames.js');
        lists('a@ops', 'b@ops'); open('a@ops'); app.st.commentsTaskId = 'a@ops'; answers('a@dev', 'b@ops');
        for (const k of ['ticked', 'news']) app.st[k].set('a@ops', task('a@ops'));
        app.st.selectedId = 'a@ops'; app.st.selectedIds.add('a@ops');
        app.st.ticked.get('a@ops').keep = true; noteMoves(['a@ops'], [task('a@dev')]); await app.refresh();
        out = [app.st.selectedId, ...app.st.selectedIds, ...app.st.ticked.keys(), app.st.ticked.get('a@dev')?.id, ...app.st.news.keys(),
          app.opening().task.id, app.st.commentsTaskId];""") == ["a@dev"] * 7


def test_a_move_that_no_longer_holds_is_forgotten(tmp_path):
    """The task is back, by someone else, alone or beside the moved one, or closed: a write
    of others leaves its form as it is, and so does its going again. An answer from before
    the move says nothing."""
    def forms(back, closed=""):
        (tmp_path / (back + "-")).mkdir()
        return run(tmp_path / (back + "-"), SELECT + f"""
        lists('a@ops', 'c@ops', 'd@ops'); answers('a@dev', 'c@ops', 'd@ops'); echo({{ 'a@ops': 'a@dev' }});
        await app.updateTask('a@ops', {{ list: 'dev/todo' }}); await app.refresh(); out = [names()[0]];
        answers({back}'c@ops', 'd@ops'); {closed} await app.refresh();
        open('a@ops'); echo(); await app.assignTasks(app.st.tasks.filter(t => /^[cd]/.test(t.id)), 'bob');
        bodies.length = 0; out.push(app.opening().task.id); await save(); out.push(bodies[0][0]);
        closed = []; app.st.closedLoaded = false; answers('a@dev', 'c@ops', 'd@ops'); await app.refresh(); app.mergeOpening(); out.push(app.opening().task.id);""")
    closed = "closed = ['a@ops']; app.st.activeView = 'closed'; app.closedTabWords = () => ''; app.st.closedLimit = 9;"
    assert forms("'a@ops', ") == forms("'a@ops', 'a@dev', ") == forms("", closed) == ["a@dev", "a@ops", "a@ops", "a@ops"]
    assert run(tmp_path, """
        const { movesSoFar, namedAgain, nameSince, noteMoves } = await js('tasknames.js');
        const before = movesSoFar(); noteMoves(['a@ops'], [task('a@dev')]);
        namedAgain([task('a@ops')], before); out = [nameSince([], 'a@ops')];
        namedAgain([task('a@ops')], movesSoFar()); out.push(nameSince([], 'a@ops'));""") == ["a@dev", "a@ops"]


@pytest.mark.parametrize("act", ["app.undoWrite(done)", "app.markUnseen([done])"])
def test_an_undo_reaches_its_task_moved_here_since(tmp_path, act):
    """Also where the list was read again between the write and the move."""
    assert run(tmp_path, SELECT + f"""
        lists('a@ops'); answers('a@ops'); echo(); const done = await app.updateTask('a@ops', {{ importance: 'high' }});
        await app.refresh(); echo({{ 'a@ops': 'a@dev' }}); await app.updateTask('a@ops', {{ list: 'dev/todo' }});
        bodies.length = 0; echo(); await {act}; out = bodies.map(([id]) => id);""") == ["a@dev"]


# What a write of three says of which one is gone, and what its undo then sends.
SEVERAL = {
    "done": ("app.completeMany(ids)", "2 tasks completed", "closed already or no longer there"),
    "won't do": ("app.wontDoMany(ids)", "2 tasks marked won't do", "closed already or no longer there"),
    "importance": ("app.setImportance(ids, 'high')", "2 tasks of high importance", "no longer there"),
    "start": ("app.startOn(ids, '2031-01-01')", "2 tasks start", "no longer there"),
    "assign": ("app.assignTasks([...app.st.tasks], 'bob')", "2 tasks assigned to bob", "no longer there"),
    "move": ("app.moveTasks([...app.st.tasks], 'ops/todo', false, false)", "2 tasks moved to", "no longer there"),
}


@pytest.mark.parametrize(("act", "label", "why"), SEVERAL.values(), ids=SEVERAL)
def test_a_write_of_several_counts_those_answered(tmp_path, act, label, why):
    """Not the one no longer there, which is said; the undo is of the others. None left: no undo."""
    said, undone, ticked, none = run(tmp_path, SELECT + f"""
        const ids = ['a@ops', 'b@ops', 'c@ops']; lists(...ids); app.st.tasks[0].keep = true; answers('b@ops', 'c@ops'); echo();
        const all = reply, there = left => {{ reply = async (path, opts) => Response.json((await all(path, opts).json()).filter(t => left.includes(t.id))); }};
        there(['b@ops', 'c@ops']); closed = ['b@ops', 'c@ops'];
        await {act}; await settle(); out = [said.splice(0), null, [...app.st.ticked.keys()]];
        bodies.length = 0; await app.triggerUndo(); await settle(); out[1] = bodies.map(([, body]) => body.ids || body.tasks.map(t => t.id)).flat();
        app.dismissUndo(); app.st.ticked.clear(); lists(...ids); there([]); said.length = 0;
        await {act}; await settle(); out.push([said, !!app.st.pendingUndo]);""")
    assert any(s.startswith(label) for s in said) and f"Not changed, as {why}: 1 of 3 tasks" in said
    assert undone == ["b@ops", "c@ops"] and "a@ops" not in ticked
    assert none == [[f"Not changed, as {why}: 3 of 3 tasks"], False]


def test_a_move_of_two_copies_is_followed_only_where_it_can_be_told(tmp_path):
    assert run(tmp_path, """
        const { nameSince, noteMoves } = await js('tasknames.js');
        noteMoves(['a@ops', 'b@ops', 'a@dev'], ['a@home', 'b@home', 'a@dev'].map(task));   // a@dev stays
        noteMoves(['c@ops', 'c@dev'], [task('c@home')]);   // one of them isn't answered
        noteMoves(['b@home'], [task('b@ops')]);   // and back
        out = ['a@ops', 'a@dev', 'b@ops', 'b@home', 'c@ops', 'c@dev'].map(id => nameSince([], id));
        out.push(nameSince([task('a@ops')], 'a@ops'));""") == ["a@home", "a@dev", "b@ops", "b@ops", "c@ops", "c@dev", "a@ops"]


@pytest.mark.parametrize(("own", "late"), [(True, False), (True, True), (False, False)], ids=["moved here", "moved here later", "moved elsewhere"])
def test_a_draft_comes_back_under_the_new_name(tmp_path, own, late):
    """Refused after another task's form opened, its task in another space by then or later.
    Moved elsewhere, it isn't put over what is typed until the server has said so."""
    assert run(tmp_path, f"""
        const {{ noteMoves }} = await js('tasknames.js');
        lists('a@ops', 'b@ops', 'c@ops'); open('a@ops', false);
        let answer; writes(() => new Promise(r => {{ answer = r; }}));
        globalThis.fetch = async (path, opts = {{}}) => opts.method ? reply(path, opts) : read(path);
        await save(); app.openIn(panel(false), 'b@ops');
        if ({json.dumps(own and not late)}) {{ noteMoves(['a@ops'], [task('a@dev')]); lists('a@dev', 'b@ops', 'c@ops'); }}
        answer(new Response('No', {{ status: 400 }})); await settle();
        answers('a@dev', 'b@ops', 'c@ops'); if (!{json.dumps(own)}) await app.refresh();
        if ({json.dumps(late)}) {{ writes(() => Response.json(task('a@dev'))); await app.updateTask('a@ops', {{ list: 'dev/todo' }}); }}
        app.openIn(panel(false), 'c@ops'); const other = fields.title; said.length = 0;
        if (!{json.dumps(own)}) {{ app.openIn(panel(false), 'a@dev'); fields.title = 'mine'; await settle(); if (fields.title !== 'mine') throw new Error('typed over'); }}
        app.openIn(panel(false), 'a@dev'); const at = fields.title; await settle(); out = [other, at, fields.title, said];""") == [
            "A", "typed" if own else "A", "typed",
            [f"What you typed in “typed”{'' if own else ' in the space “Operations”'} is back: it wasn’t saved yet."]]


def test_a_save_drops_what_was_kept_of_its_form_alone(tmp_path):
    """Not a comment that wasn't taken either."""
    assert run(tmp_path, """
        lists('a@ops', 'a@dev'); open('a@dev', false); out = []; app.takeComment = ({ comment }) => out.push(comment);
        for (const id of ['a@ops', 'a@ops', 'a@dev', 'a@dev']) app.keepText({ key: id, typed: { title: id }, base: { title: 'A' }, seen: {}, sent: null });
        for (const comment of ['one', 'two']) app.keepText({ key: 'a@ops', title: 'A', comment });
        writes(() => Response.json(task('a@ops'))); for (let i = 0; i < 2; i++) { app.openIn(panel(false), 'a@ops'); out.push(fields.title); await save(); }
        writes(() => Response.json(task('a@dev'))); for (let i = 0; i < 2; i++) { app.openIn(panel(false), 'a@dev'); out.push(fields.title); await save(); }""") == [
            "one", "a@ops", "two", "A", "a@dev", "A"]


@pytest.mark.parametrize("since", ["open", "closed", "unknown", "unanswered"])
def test_a_draft_isnt_shown_in_the_other_copy(tmp_path, since):
    """Its own is there still, though closed, or in another list, or the server can't say.
    A save of the other copy leaves it kept."""
    assert run(tmp_path, f"const since = {json.dumps(since)};" + """
        lists('a@dev', 'a@ops'); open('a@ops', false); let answer; writes(() => new Promise(r => { answer = r; }));
        await save(); app.openIn(panel(false), 'a@dev'); answer(new Response('No', { status: 400 })); await settle();
        app.st.tasks.pop(); answers('a@dev', ...(since === 'open' ? ['a@ops'] : [])); if (since === 'closed') closed = ['a@ops'];
        if (since === 'unknown') read = () => new Response('', { status: 500 });
        if (since === 'unanswered') read = unanswered;
        app.openIn(panel(false), 'a@dev'); await settle(); out = [fields.title]; fields.title = 'other'; echo(); await save();
        lists('a@dev', 'a@ops'); app.openIn(panel(false), 'a@ops'); out.push(fields.title);""".replace("echo()", "writes(() => Response.json(task('a@dev')))")) == ["A", "typed"]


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


# The app with its comments, `field` being the comment field; `added` the end of an
# Add whose dialog was closed while a file uploads, `uploaded` the upload's.
COMMENTS = """
        const at = document.getElementById;
        document.getElementById = id => Object.assign(at(id), { children: [], setAttribute() {}, before() {}, contains: () => false, focus() {} });
        """ + APP + """
        const { field } = await js('surface-markdown.js'), { initTaskComments } = await js('taskcomments.js'), { noteMoves } = await js('tasknames.js');
        delete app.renderComments; delete app.startComments; delete app.commentTyped; delete app.saveComment;
        Object.assign(app, { htmlOf: () => '', ownsSpaceOf: () => false });
        Object.assign(app, initTaskComments(app));
        let uploaded, added;
        const addClosed = id => { app.openIn(panel(false), id); app.toComment(); field.text = 'mine'; field.upload = new Promise(r => { uploaded = r; });
          added = app.addComment(); app.hostClosed(app.opening().host); on = false; };
"""


def test_a_comment_goes_to_its_task_moved_here_meanwhile(tmp_path):
    """Closed while a file uploads into it. It stays in the field where the task was moved elsewhere."""
    paths, kept = page_user_run(tmp_path, COMMENTS + """
        writes(({ text }) => Response.json({ ...task('a@dev'), comments: [{ id: 'c1', at: '', text }] }));
        lists('a@ops'); answers('a@ops'); addClosed('a@ops'); await app.refresh();
        noteMoves(['a@ops'], [task('a@dev')]); answers('a@dev'); await app.refresh(); uploaded(); await added; await settle(); out = [bodies.splice(0).map(([path]) => path)];
        lists('b@ops'); answers('b@dev'); app.openIn(panel(false), 'b@ops'); app.toComment(); field.text = 'mine'; await app.refresh();
        """ + REFUSED + """
        const ok = await app.addComment(); await settle(); out.push([ok, field.text, bodies.map(([path]) => path)]);""", COMMENT_STUBS)
    assert paths == ["a@dev/comments"]
    assert kept == [False, "mine", ["b@ops/comments"]]


@pytest.mark.parametrize("when", ["before it is sent", "while it is out"])
@pytest.mark.parametrize("how", ["refused", "no answer"])
def test_a_comment_not_taken_once_its_dialog_closed_is_kept(tmp_path, when, how):
    """Said, asked about on leaving, and back in the task's next form: its own, or, moved elsewhere,
    the one it has now, with the space it was typed for."""
    refusal = REFUSED if how == "refused" else "writes(unanswered);"
    said, asked, own, elsewhere, left = page_user_run(tmp_path, """
        const asks = []; globalThis.addEventListener = (type, f) => { if (type === 'beforeunload') asks.push(f); };
        const leaves = () => { let asked = false; for (const f of asks) f({ preventDefault() { asked = true; } }); return asked; };
        """ + COMMENTS + f"""
        lists('a@ops'); answers('a@ops'); {refusal}
        const send = reply, end = async id => {{ let go; reply = async (...of) => {{ await new Promise(r => {{ go = r; }}); return send(...of); }};
          if ({json.dumps(when == "before it is sent")}) {{ addClosed(id); reply = send; uploaded(); }}
          else {{ app.openIn(panel(false), id); app.toComment(); field.text = 'mine'; added = app.addComment(); await settle(); app.hostClosed(app.opening().host); on = false; go(); }}
          await added; await settle(); field.upload = null; field.text = ''; }};
        await end('a@ops'); out = [said.splice(0).filter(s => s !== 'Add'), leaves()];
        app.openIn(panel(false), 'a@ops'); out.push([field.text, said.splice(0).filter(s => s !== 'Add'), leaves()]);
        await end('a@ops'); answers('a@dev'); lists('a@dev'); said.length = 0; app.openIn(panel(false), 'a@dev');
        const first = field.text; await settle(); out.push([first, field.text, said.splice(0).filter(s => s !== 'Add')]); app.openIn(panel(false), 'a@dev'); await settle(); out.push(field.text);""", COMMENT_STUBS)
    assert said[-1] == "Your comment on “A” wasn’t saved: it comes back when you open the task again." and len(said) == 2
    assert asked is True and own == ["mine", ["Your comment on “A” is back: it wasn’t saved yet."], False]
    assert elsewhere == ["", "mine", ["Your comment on “A” in the space “Operations” is back: it wasn’t saved yet."]] and left == ""


def test_an_edit_kept_goes_on_from_its_comment(tmp_path):
    """Not as a second comment; and it is of the task's name by then, moved here meanwhile."""
    assert page_user_run(tmp_path, COMMENTS + """
        const withComment = id => ({ ...task(id), comments: [{ id: 'c1', at: '2026-01-02T10:00', text: 'was' }] });
        const there = id => { read = path => Response.json(path.includes('/closed?') ? { tasks: [] } : [withComment(id)]); };
        els['task-edit-comment-list'].children = [Object.assign(element(), { dataset: { comment: 'c1' } })];
        app.st.tasks = [withComment('a@ops')]; there('a@ops'); app.openIn(panel(false), 'a@ops');
        app.takeComment({ comment: 'mine', cid: 'c1', was: 'was' }); field.upload = new Promise(r => { uploaded = r; });
        added = app.addComment(); app.hostClosed(app.opening().host); on = false;
        await app.refresh(); noteMoves(['a@ops'], [task('a@dev')]); there('a@dev'); """ + REFUSED + """ uploaded(); await added; await settle(); field.upload = null;
        await app.refresh(); app.openIn(panel(false), 'a@dev'); await app.addComment(); await settle();
        out = bodies.map(([path, body]) => [path, body]);""", COMMENT_STUBS) == [
            ["a@dev/comments/c1", {"text": "mine", "was": {"at": "2026-01-02T10:00", "text": "was"}}]] * 2


def test_an_unfollow_and_my_tasks_order_go_by_the_bare_id(tmp_path):
    """As the server keeps them (people.unfollowed)."""
    assert run(tmp_path, """
        const { people } = await js('taskutil.js');
        lists('a@ops'); app.listChoices = [{ ref: 'ops/todo', following: '2026-01-01' }]; app.taskList = () => 'ops/todo';
        writes(() => Response.json(task('a@ops')));
        await app.setFollow('a@ops', false); out = [[...people.unfollowed]];
        await app.setFollow('a@ops', true); out.push([...people.unfollowed]);""") == [["a"], []]
