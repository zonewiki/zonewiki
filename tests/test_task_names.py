"""A task whose name changes under an open page, in Node.

Where the reader sees an id in two spaces, or a space can't be read, a task is
called <id>@<space> (go/internal/tasks/taskname.go), else by its id. So the
other copy's delete, or a file that breaks or heals, renames what the page
holds (public/js/tasknames.js). The page follows, and never to the other copy.
"""

import json
import shutil

import pytest

from tests.test_page_user import TASK_DATA, TASK_STUBS, page_user_run

pytestmark = pytest.mark.skipif(shutil.which("node") is None, reason="needs node")

# The task app with the real form, merge and data: `lists` puts tasks into the
# app ('a@ops': that name, in ops; 'a ops': the bare id, in ops), `answers`
# has the server answer them, and `closed` those closed. `bodies`: each write's path and what it said.
APP = TASK_DATA + """
const { initTaskEdit } = await js('taskedit.js');
const { initTaskMerge } = await js('taskmerge.js');
const nothing = () => {};
const task = word => { const [id, space = id.split('@').slice(1).join('@')] = word.split(' '); return { id, space, title: 'A' }; };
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
# does, the tasks in ops, `as` naming one otherwise.
SELECT = """
const { initTaskSelect } = await js('taskselect.js');
Object.assign(app, initTaskSelect(app), { listLabel: ref => ref, updateSelectionClasses: nothing });
const echo = (as = {}) => writes((body, path) => {
  const undo = { fields: { importance: { back: null, left: 'high' } } }, history = [{ at: '2026-01-02T10:00', event: 'done' }];
  const answer = id => ({ ...task(as[id] || (id.includes('@') ? id : id + ' ops')), undo, keep: id.startsWith('k'),
    ...((body.completed || body.wont_do) && !id.startsWith('k') && { closed_at: '2026-01-02T10:00', history }) });
  const ids = body.ids || body.tasks?.map(t => t.id);
  return Response.json(ids ? ids.map(answer) : answer(decodeURIComponent(path.split('/').at(-1))));
});
"""


# What the list held, the task the form is open on, what the server answers
# then, and the form's name after. None: it can't be told, or is gone.
FOLLOWED = [
    (["a@dev", "a@ops"], "a@ops", ["a ops"], "a"),            # the other one deleted
    (["a ops"], "a", ["a@dev", "a@ops"], "a@ops"),            # another came, before it in the list
    (["a ops", "b dev"], "a", ["a@ops", "b@dev"], "a@ops"),   # a file broke: all names at once
    (["a@ops", "b@dev"], "a@ops", ["a ops", "b dev"], "a"),   # and healed
    (["a@~/alice/journal"], "a@~/alice/journal", ["a ~/alice/journal"], "a"),
]
LOST = [
    (["a@dev", "a@ops"], "a@ops", ["a dev"], "not sure"),     # its own deleted: the other isn't it
    (["a@ops"], "a@ops", ["a@dev"], "not sure"),
    (["a ops"], "a", ["a@dev"], "not sure"),
    (["a ops"], "a", ["b dev"], "gone"),
]


@pytest.mark.parametrize("keeps", [True, False], ids=["panel", "dialog"])
@pytest.mark.parametrize("held, opened, now, name", FOLLOWED)
def test_the_open_form_follows_its_task_to_the_new_name(tmp_path, held, opened, now, name, keeps):
    form, gone, typed, selected, saved, rows = run(tmp_path, f"""
        lists(...{json.dumps(held)}); answers(...{json.dumps(now)}); open({json.dumps(opened)}, {json.dumps(keeps)});
        app.st.selectedId = {json.dumps(opened)}; app.st.selectedIds = new Set([app.st.selectedId]);
        await app.refresh(); app.mergeOpening();
        out = [[app.opening().task.id, els['task-edit-id'].value], app.opening().gone, fields.title, [app.st.selectedId, ...app.st.selectedIds]];
        writes(body => Response.json({{ ...task({json.dumps(next(n for n in now if n.split()[0] == name))}), ...body }}));
        await save(); out.push(bodies, names());""")
    assert (form, gone, typed, selected) == ([name, name], "", "typed", [name, name])
    assert saved == [[name, {"title": "typed", "was": {"title": "A"}}]]
    assert rows == [n.split()[0] for n in now]


@pytest.mark.parametrize("held, opened, now, why", LOST)
def test_a_form_whose_task_cant_be_told_keeps_its_text(tmp_path, held, opened, now, why):
    """It never goes on to the other copy, nor is a bare id sent that means one by now."""
    form, gone, words, typed, saved, unsaved = run(tmp_path, f"""
        lists(...{json.dumps(held)}); answers(...{json.dumps(now)}); open({json.dumps(opened)});
        await app.refresh(); app.mergeOpening();
        out = [app.opening().task.id, app.opening().gone];
        writes(() => new Response('No such task', {{ status: 404, headers: {{ 'Content-Type': 'text/plain' }} }}));
        await save(); out.push(said.join(), fields.title, bodies.map(([id]) => id), app.unsaved());""")
    assert (form, gone, typed, unsaved) == (opened, why, "typed", True)
    # By its full name the server takes that copy or none.
    assert saved == ["a" if why == "gone" else "a@ops"] and "No such task" in words


def test_a_write_whose_copy_isnt_known_is_refused(tmp_path):
    """By an id alone, of a task the page never held: one, one of several, a look, a comment's way (nameNow)."""
    came, sent, words = run(tmp_path, SELECT + """
        lists('a@dev', 'a@ops', 'b ops'); const lost = { id: 'a' }, [, , b] = app.st.tasks;
        out = [[await app.updateTask('a', { importance: 'high' }), await app.undoWrite(lost), await app.completeTasks([lost, b], true),
          await app.assignTasks([lost, b], 'bob'), await app.markUnseen([lost])], bodies, said];""")
    assert came == [None, None, False, False, []] and sent == []
    assert len(words) == 5 and all("can’t be told" in w for w in words)


def test_a_save_refused_as_changed_goes_on_under_the_new_name(tmp_path):
    """The 409 of a task renamed meanwhile: loaded again (loadFor), not called gone."""
    ids, gone, said = run(tmp_path, """
        lists('a@dev', 'a@ops'); answers('a ops'); open('a@ops');
        writes(body => bodies.length === 1 ? new Response('changed', { status: 409 }) : Response.json({ ...task('a ops'), ...body }));
        await save(); out = [bodies.map(([id]) => id), app.opening().gone, said];""")
    assert (ids, gone, said) == (["a@ops", "a"], "", [])


def test_a_closed_task_is_loaded_by_its_space_where_two_have_its_id(tmp_path):
    """A bare id is answered with the first copy: the form asks for its own."""
    asked, found = run(tmp_path, """
        lists('a ops'); app.st.tasks[0].closed_at = '2026-01-02T10:00'; open('a');
        const asked = [];
        globalThis.fetch = async path => { const id = new URL(path, location.href).searchParams.get('task');
          if (!path.includes('/closed?')) return Response.json([]);
          asked.push(id); return Response.json({ tasks: [{ ...task(id === 'a' ? 'a@dev' : id), closed_at: '2026-01-02T10:00' }] }); };
        const { task: got } = await app.loadFor('a'); out = [asked, [got?.id, app.opening().task.id]];""")
    assert (asked, found) == (["a", "a@ops"], ["a@ops", "a@ops"])


def test_a_draft_comes_back_under_the_new_name(tmp_path):
    """Refused after another task's form opened, and the name another by then."""
    assert run(tmp_path, """
        lists('a@dev', 'a@ops', 'b ops'); open('a@ops', false);
        let answer; writes(() => new Promise(r => { answer = r; }));
        globalThis.fetch = async (path, opts = {}) => opts.method ? reply(path, opts) : read(path);
        await save(); app.openIn(panel(false), 'b');
        answer(new Response('No', { status: 400 })); await settle();
        answers('a@dev', 'a ops', 'b ops'); tasks[0].id = 'c'; await app.refresh();
        app.openIn(panel(false), 'c'); const other = fields.title;
        app.openIn(panel(false), 'a'); out = [other, fields.title];""") == ["A", "typed"]


def test_what_waits_for_a_save_goes_to_the_new_name(tmp_path):
    """The task chosen while the open one is saved is renamed before the answer."""
    assert run(tmp_path, """
        lists('a ops', 'b ops'); open('a'); app.showInPanel = id => app.openIn(panel(true), id);
        app.focusFields = nothing;
        let answer; reply = () => new Response(); globalThis.fetch = async (path, opts = {}) => opts.method ? new Promise(r => { answer = r; }) : read(path);
        await save(); app.openEditModal('b'); answers('a@ops', 'b@ops'); await app.refresh();
        answer(Response.json({ ...task('a@ops'), title: 'typed' })); await settle();
        out = app.opening().task.id;""") == "b@ops"


def test_an_answer_under_another_name_takes_the_rows_place(tmp_path):
    """One write, a look at the news, and a tick with its undo."""
    wrote, seen, ticked, undone = run(tmp_path, """
        writes(body => Response.json({ ...task('a ops'), ...body }));
        lists('b dev', 'a@ops'); await app.updateTask('a@ops', { importance: 'high' }); out = [names()];
        lists('b dev', 'a@ops'); app.st.tasks[1].news = { kind: 'given' }; await app.markAllSeen(); out.push(names());
        writes(body => Response.json({ ...task('a ops'), closed_at: body.completed ? '2026-01-02T10:00' : null,
          history: [{ at: '2026-01-02T10:00', event: 'done' }] }));
        lists('b dev', 'a@ops'); await app.tickTask('a@ops');
        out.push([names(), [...app.st.ticked].map(([id, t]) => [id, t.id]), app.shownTasks().map(t => t.id)]);
        const taken = app.st.ticked.get('a')?.undoing; bodies.length = 0;
        await app.untickTask('a'); out.push([bodies, taken]);""")
    assert wrote == seen == ["b", "a"]
    assert ticked == [["b", "a"], [["a", "a"]], ["b", "a"]]
    writes, closing = undone
    assert closing["takes_back"] and writes == [["a", {"completed": False, **closing}]]


def test_a_bare_id_that_reached_the_other_copy_isnt_taken_for_this_one(tmp_path):
    """The page didn't know of the second copy: the row stays, the name comes, the user is told."""
    got, rows, typed, words = run(tmp_path, """
        lists('a ops'); answers('a@dev', 'a@ops'); open('a');
        writes(body => Response.json({ ...task('a@dev'), ...body }));
        await save(); out = [app.opening().task.id, app.st.tasks.map(t => [t.id, t.title]), fields.title, said.join()];""")
    assert (got, rows, typed) == ("a@ops", [["a@dev", "A"], ["a@ops", "A"]], "typed")
    assert "the change went to the one in “dev”, not to this one" in words


@pytest.mark.parametrize("sent", [{"list": "dev/todo"}, {"undo": {"fields": {"list": {"back": "dev/todo", "left": "todo"}}}}], ids=["move", "undo of one"])
@pytest.mark.parametrize("now, taken", [(["a@dev", "a@home"], True), (["a@dev", "a@ops"], False)])
def test_a_move_answered_under_a_full_name_is_told_by_what_stayed(tmp_path, now, taken, sent):
    assert run(tmp_path, f"""
        lists('a ops'); answers(...{json.dumps(now)}); writes(() => Response.json(task('a@dev')));
        const got = await app.updateTask('a', {json.dumps(sent)}); out = got?.id ?? null;""") == ("a@dev" if taken else None)


def test_an_undo_goes_to_the_task_by_the_name_it_has_then(tmp_path):
    """Never by the bare id, which would be the first copy's; and what a move
    shared isn't offered back, though it has another name now."""
    ids, private = run(tmp_path, SELECT + """
        lists('a ops'); writes(body => Response.json({ ...task('a ops'), undo: { fields: { importance: { back: null, left: 'high' } } } }));
        const done = await app.updateTask('a', { importance: 'high' });
        answers('a@dev', 'a@ops'); await app.refresh(); bodies.length = 0;
        writes(() => Response.json(task('a@ops'))); await app.undoWrite(done); out = [bodies.map(([id]) => id)];
        reply = () => Response.json([task('a dev')]); answers('a dev'); app.dismissUndo();
        await app.moveTasks([{ ...task('a@~/alice/home'), private: true }], 'dev/todo', false, false);
        out.push(!!app.st.pendingUndo);""")
    assert (ids, private) == (["a@ops"], False)


# What is done while each id is there once; and what is sent once `a` is there twice.
HELD = "const chosen = [...app.st.tasks];"
UNDO = "await app.triggerUndo();"


@pytest.mark.parametrize("before, then", [
    (HELD, "await app.assignTasks(chosen, 'bob');"),
    (HELD, "await app.moveTasks(chosen, 'dev/todo', false, false);"),
    ("await app.setImportance(['a', 'b'], 'high');", UNDO),
    ("await app.completeMany(['a', 'b']);", UNDO),
    ("app.st.tasks[0].id = 'ka'; app.st.tasks[0].keep = true; await app.completeMany(['ka', 'b']);", UNDO),
    ("await app.wontDoMany(['a', 'b']);", UNDO),
    ("for (const t of app.st.tasks) t.news = { kind: 'given' }; const looks = await app.markAllSeen();", "await app.markUnseen(looks);"),
], ids=["assign", "move", "undo", "undo of done", "undo of a keep task", "undo of wont do", "mark unread"])
def test_a_write_of_several_goes_by_the_names_of_then(tmp_path, before, then):
    """A dialog stood open, or an undo was offered, while a second copy came."""
    a = "ka" if "'ka'" in before else "a"
    wrote = run(tmp_path, SELECT + f"""
        lists('a ops', 'b ops'); answers('a ops', 'b ops'); echo();
        {before}
        bodies.length = 0; answers('{a}@dev', '{a}@ops', 'b ops'); await app.refresh();
        {then} await settle(); out = bodies;""")
    sent = {name for path, body in wrote for name in (
        body.get("ids") or [t["id"] for t in body.get("tasks", [])] or [path])}
    assert sent == {f"{a}@ops", "b"}
    for _, body in wrote:
        if "ids" in body and "takes_back" in body:
            assert a not in body["takes_back"] and set(body["ids"]) <= set(body["takes_back"])


def test_a_yes_to_a_move_goes_with_the_task_under_its_new_name(tmp_path):
    """The question stood open while a second copy came: one task, and several."""
    several, one = run(tmp_path, SELECT + """
        app.confirmMove = async () => { answers('a@dev', 'a@ops', 'b ops'); await app.refresh(); return true; };
        const ask = () => writes((body, path) => bodies.length === 1 ? Response.json({ error: 'Sure?', confirm: 'yes', ...(body.tasks && { id: 'a' }) }, { status: 409 })
          : Response.json(body.tasks ? [task('a home'), task('b home')] : task('a home')));
        lists('a ops', 'b ops'); ask(); await app.moveTasks([...app.st.tasks], 'home/todo', false, false); out = [bodies.splice(0)];
        lists('a ops', 'b ops'); ask(); await app.updateTask('a', { list: 'home/todo' }); out.push(bodies);""")
    fields = {"list": "home/todo"}
    assert several[1][1]["tasks"] == [{"id": "a@ops", **fields, "confirm": "yes"}, {"id": "b", **fields}]
    assert one[1] == ["a@ops", {**fields, "confirm": "yes"}]


TWO, NOT_THIS = "Two spaces have a task of", "Look at both"


@pytest.mark.parametrize("act", ["app.assignTasks([...app.st.tasks], 'bob')", "app.completeMany(['a', 'b'])",
                                 "app.markUnseen([...app.st.tasks])", "app.updateTask('a', { importance: 'high' })"])
@pytest.mark.parametrize("now, closed, two", [
    (["a@dev", "a@ops", "b ops"], [], True),
    (["a@dev", "b ops"], ["a@ops"], True),   # this one closed meanwhile
    (["a@dev", "b ops"], [], False),         # moved there, while a file can't be read
], ids=["two", "one closed", "moved"])
def test_another_spaces_answer_is_said_where_there_are_two(tmp_path, act, now, closed, two):
    words, ticked = run(tmp_path, SELECT + f"""
        lists('a ops', 'b ops'); answers(...{json.dumps(now)}); closed = {json.dumps(closed)}; echo({{ a: 'a@dev' }});
        await {act}; await settle(); out = [said.join(), [...app.st.ticked.keys()]];""")
    assert (TWO in words, NOT_THIS in words) == (two, two)
    assert two or "The change went to the task in “dev”; this page had it in “ops”." in words
    assert "a@ops" not in ticked and "a" not in ticked


COMMENT_STUBS = {
    **TASK_STUBS, "figures.js": "export const renderFigures = () => {};\n",
    "tasktexts.js": TASK_STUBS["tasktexts.js"] + "export const highlightIn = () => {};\n",
    "html.js": "export const SAFE_HREF_RE = /x/, html = () => '', attrs = html, trusted = html, putHtml = () => {};\n",
    "surface-markdown.js": """export const field = { text: '' };
        export const markdownSurface = () => ({ element: { addEventListener() {}, contains: () => false }, onInput() {}, getText: () => field.text,
          setText(text) { field.text = text; }, focus() {}, setReadOnly() {}, hasFocus: () => false, linksFor: async text => ({ linked: text, bare: text }), skipUploads() {}, uploading: () => false });""",
}


# What the drawing of figures asks of a browser.
SCREEN = "document.documentElement = element(); globalThis.matchMedia = () => element();\n"


@pytest.mark.parametrize("held, opened, now, sent", [
    (["a ops"], "a", ["a ops"], ["a@ops", "a@ops"]),                    # the page knows of one: still by its space
    (["a@dev", "a@ops"], "a@ops", ["a ops"], ["a@ops", "a@ops"]),       # the other one deleted while it asks
    (["a ops"], "a", ["a@dev", "a@ops"], ["a@ops", "a@ops"]),           # another came
    (["a ops"], "a", ["a@dev"], ["a@ops", "a@ops"]),                    # gone from its space: that one or none
    (["a ops"], "a", ["a dev"], ["a@ops", "a@ops"]),                    # moved, and the list read anew: not after it, its new space may be wider
    (["a@~/alice/journal"], "a@~/alice/journal", [], ["a@~/alice/journal"] * 2),
    (["a"], "a", ["a@dev", "a@ops"], ["a", "a"]),                       # no space known: the id, which the server refuses where there are two
    ([], None, ["a ops"], ["made-1", "made-1"]),                        # a new task: its id alone
])
def test_an_upload_names_its_task_as_it_was_when_the_file_was_added(tmp_path, held, opened, now, sent):
    """One begun where which task is meant can’t be told sends nothing.
    Sent again by that name once the question about a taken name is answered (uploadTask in js/tasknotes.js)."""
    stubs = {name: text for name, text in TASK_STUBS.items() if name != "tasktexts.js"}
    assert page_user_run(tmp_path, SCREEN + APP + f"""
        const {{ initTaskNotes }} = await js('tasknotes.js'), {{ uploadFile }} = await js('uploads.js');
        const {{ File }} = await import('node:buffer');
        lists(...{json.dumps(held)}); open({json.dumps(opened)});
        if (!app.opening().task) app.opening().newTaskId = 'made-1';
        const {{ formUploads }} = initTaskNotes(app), tasksSent = [];
        els['upload-conflict-modal'] = Object.assign(element(), {{ showModal() {{}} }});
        els['upload-conflict-name'] = Object.assign(element(), {{ focus() {{}}, select() {{}} }});
        reply = (path, opts) => tasksSent.push(opts.body.get('task')) === 1 ? Response.json({{ filename: 'a.txt' }}, {{ status: 409 }}) : Response.json({{ url: '/u' }});
        const up = uploadFile(new File(['x'], 'a.txt'), {{ task: formUploads.task(), newTask: formUploads.newTask() }});
        await settle(); lists(...{json.dumps(now)});
        els['upload-conflict-confirm'].onclick();
        await up;
        const next = formUploads.task();
        if (next === null) await uploadFile(new File(['x'], 'b.txt'), {{ task: next }});
        out = [tasksSent, next === null, said.some(w => w.includes('can’t be told'))];""", stubs) == [sent, held == ["a"], held == ["a"]]


def test_a_text_is_rendered_as_its_own_copys_by_the_space_the_page_knows(tmp_path):
    """The page may not know yet that another space has the id: by the id alone
    the server would take the first copy, and its files (renderTexts)."""
    stubs = {name: text for name, text in TASK_STUBS.items() if name != "tasktexts.js"}
    assert page_user_run(tmp_path, SCREEN + """
        const { renderTexts, textOf } = await js('tasktexts.js');
        reply = (path, opts) => { const said = JSON.parse(opts.body); out = [said.note_tasks, said.comment_tasks];
          return Response.json({ notes: said.notes, comments: said.comments, keys: said.notes.map(() => []) }); };
        const texts = [{ id: 'a', space: 'ops' }, { id: 'b@dev', space: 'dev' }, { id: 'c', space: '~/alice/home' }, { id: 'd' }, {}].map(t => textOf(t, 'x'));
        await renderTexts({ notes: texts, comments: texts.slice(0, 1) });""", stubs) == [["a@ops", "b@dev", "c@~/alice/home", "d", ""], ["a@ops"]]


def test_a_comment_is_taken_in_under_the_new_name_and_only_of_its_task(tmp_path):
    """Answered as the other copy's, it stays in the field, which has the name now."""
    taken, stays, again = page_user_run(tmp_path, """
        const at = document.getElementById;
        document.getElementById = id => Object.assign(at(id), { children: [], setAttribute() {}, before() {}, contains: () => false, focus() {} });
        """ + APP + """
        const { field } = await js('surface-markdown.js'), { initTaskComments } = await js('taskcomments.js');
        delete app.renderComments; delete app.startComments; delete app.commentTyped; delete app.saveComment;
        Object.assign(app, { htmlOf: () => '', ownsSpaceOf: () => false });
        Object.assign(app, initTaskComments(app));
        const comment = async () => { app.toComment(); field.text = 'mine'; const ok = await app.addComment(); await settle();
          return [ok, field.text, bodies.splice(0).map(([path]) => path), app.st.commentsTaskId, app.st.tasks.map(t => [t.id, t.comments?.length ?? 0])]; };
        const answer = word => writes(({ text }) => Response.json({ ...task(word), comments: [{ id: 'c1', at: '', text }] }));
        lists('b dev', 'a@ops'); open('a@ops', false); answer('a ops'); out = [await comment()];
        lists('a ops'); answers('a@dev', 'a@ops'); app.hostClosed(app.opening().host); open('a', false); answer('a@dev'); out.push(await comment());
        answer('a@ops'); out.push(await comment());""", COMMENT_STUBS)
    assert taken == [True, "", ["a@ops/comments"], "a", [["b", 0], ["a", 1]]]
    assert stays == [False, "mine", ["a/comments"], "a@ops", [["a@dev", 0], ["a@ops", 0]]]
    assert again == [True, "", ["a@ops/comments"], "a@ops", [["a@dev", 0], ["a@ops", 1]]]


def test_an_unfollow_is_kept_by_the_bare_id(tmp_path):
    """As the server lists them (people.unfollowed)."""
    assert run(tmp_path, """
        const { people } = await js('taskutil.js');
        lists('a@ops'); app.listChoices = [{ ref: 'ops/todo', following: '2026-01-01' }]; app.taskList = () => 'ops/todo';
        writes(() => Response.json(task('a@ops')));
        await app.setFollow('a@ops', false); out = [[...people.unfollowed]];
        await app.setFollow('a@ops', true); out.push([...people.unfollowed]);""") == [["a"], []]


def test_an_order_kept_by_older_names_holds(tmp_path):
    assert run(tmp_path, """
        const { placeIn } = await js('tasknames.js');
        const place = (order, word) => placeIn(new Map(order.map((id, i) => [id, i])), task(word));
        out = [place(['b', 'a@ops'], 'a ops'), place(['b', 'a'], 'a@ops'), place(['a@dev', 'a@ops'], 'a@ops'), place(['b', 'a@dev'], 'a ops')];""") == [1, 1, 1, None]
