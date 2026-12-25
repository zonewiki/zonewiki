"""The comment field of a task's edit form, without a browser.

public/js/taskcomments.js runs here in Node, the page's elements, the
markdown field and the request stubbed: `sent` is what went to the server,
`notices` what the person was told.
"""

import json
import shutil
import subprocess
from pathlib import Path

import pytest

PUBLIC = Path(__file__).resolve().parent.parent / "public"
pytestmark = pytest.mark.skipif(shutil.which("node") is None, reason="needs node")

STUBS = {
    "./surface-markdown.js": """export const field = { text: '', focused: 0 };
        export const markdownSurface = () => ({ element: { addEventListener() {}, contains: () => false }, onInput() {},
          getText: () => field.text, setText(text) { field.text = text; }, focus() { field.focused++; }, hasFocus: () => false,
          linksFor: async text => text, skipUploads() {}, uploading: () => false });""",
    "./figures.js": "export const renderFigures = () => {};",
    "./icons.js": "export const ICONS = {};",
    "./util.js": """export const sent = [];
        export const sendJson = async (url, { text }, { method }) => { sent.push([method, text.length]);
          return { ok: true, status: 200, json: async () => ({ id: 'a', comments: [{ id: 'c1', at: '', text }] }) }; };""",
    "./taskutil.js": """export const notices = [], people = { me: '' };
        export const showNotice = text => { notices.push(text); };
        export const commentStamp = () => '', shortDate = d => d, noticeFromResponse = async () => {};""",
    "./tasktexts.js": "export const highlightIn = () => {}, renderTexts = async () => {}, textsOf = () => [];",
}

APP = """
const els = {};
const el = id => els[id] ??= { children: [], dataset: {}, classList: { add() {}, remove() {} }, addEventListener() {}, setAttribute() {},
  focus() {}, before() {}, append() {}, contains: () => false, querySelectorAll: () => [], hidden: true };
globalThis.document = { getElementById: el, body: { dataset: {} }, activeElement: null };
const opening = { host: { mayFocus: () => true }, editingCid: null, commentWas: '', commentSent: null };
const nothing = () => {};
const app = { sfx: '', st: { tasks: [{ id: 'a', comments: [] }] }, opening: () => opening, lastOpening: () => opening, own: t => t,
  htmlOf: () => '', ownsSpaceOf: () => false, saveEnded: nothing, syncPanel: nothing, render: nothing, refreshOtherInstances: nothing, holdKeys: nothing };
"""


def commented(tmp_path: Path, body: str):
    """What `out` holds after body ran against taskcomments.js and the stubbed page."""
    source = (PUBLIC / "js" / "taskcomments.js").read_text(encoding="utf-8")
    files = {**STUBS, "./html.js": "export const html = () => '', putHtml = () => {}, trusted = () => '';",
             "../tasks-core.js": (PUBLIC / "tasks-core.js").read_text(encoding="utf-8")}
    for name, text in files.items():
        copy = "./" + Path(name).stem + ".mjs"
        source = source.replace(f"'{name}'", f"'{copy}'")
        (tmp_path / copy).write_text(text, encoding="utf-8")
    (tmp_path / "taskcomments.mjs").write_text(source, encoding="utf-8")
    at = {name: json.dumps((tmp_path / f"{name}.mjs").as_uri()) for name in ("taskcomments", "surface-markdown", "util", "taskutil")}
    script = (APP + f"const {{ initTaskComments }} = await import({at['taskcomments']});"
              f"const {{ field }} = await import({at['surface-markdown']}); const {{ sent }} = await import({at['util']});"
              f"const {{ notices }} = await import({at['taskutil']});"
              "const form = initTaskComments(app); form.startComments(app.st.tasks[0]); let out;\n"
              + body + "\nprocess.stdout.write(JSON.stringify(out));")
    run = subprocess.run(["node", "--input-type=module", "-e", script], capture_output=True, text=True, timeout=30)
    assert run.returncode == 0, run.stderr
    return json.loads(run.stdout)


def test_a_comment_too_long_stays_in_its_field_and_says_why(tmp_path):
    """Told before anything is sent, or waits for a file: the dialog may be closed by the time it is refused."""
    refused, taken = commented(tmp_path, """
        form.toComment(); field.text = ' ' + '😀'.repeat(2001) + '\\n'; field.focused = 0;
        const ok = await form.addComment();
        out = [[ok, field.text.length, field.focused, sent.length, ...notices.splice(0)]];
        field.text = ' ' + '😀'.repeat(2000) + '\\n';
        out.push([await form.addComment(), field.text, sent, notices]);""")
    assert refused == [False, 4004, 1, 0, "Comment not saved: A comment has at most 2000 characters, this one has 2001"]
    assert taken == [True, "", [["POST", 4000]], []]   # sent whole: 2000 characters, of two units each


def test_a_long_comment_from_the_file_opened_and_not_changed_is_no_refusal(tmp_path):
    """Written by hand it may be longer: Save with it open in the field goes on."""
    assert commented(tmp_path, """
        const text = 'y'.repeat(3007);
        app.st.tasks[0].comments = [{ id: 'c1', at: '', text }];
        form.toComment(); Object.assign(opening, { editingCid: 'c1', commentWas: text }); field.text = text;
        out = [await form.saveComment(), field.text, sent, notices];""") == [True, "", [], []]
