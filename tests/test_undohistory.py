"""Tests for the markdown field's own undo history, public/js/undohistory.js.

Undo takes back only my typing: another user's change that landed in my
editor stays, and my steps under it are found again by the offsets it
moved (docs/spec/editor.md). The module is pure (no DOM, the time handed
in), so these tests import it in Node, as test_js_html.py does html.js,
and skip without Node: named cases first, then a seeded property test of
random typing, landings, undo and redo.
"""

import functools
import json
import shutil
import subprocess
import tempfile
from pathlib import Path

import pytest

JS = Path(__file__).resolve().parent.parent / "public" / "js"

pytestmark = pytest.mark.skipif(shutil.which("node") is None, reason="node not installed")


@functools.cache
def _module_dir() -> Path:
    # undohistory.js and the linediff.js it imports, in a folder whose
    # package.json makes .js an ES module for an older Node too.
    folder = Path(tempfile.mkdtemp(prefix="undohistory_"))
    (folder / "package.json").write_text('{"type": "module"}', encoding="utf-8")
    for name in ("undohistory.js", "linediff.js"):
        (folder / name).write_text((JS / name).read_text(encoding="utf-8"), encoding="utf-8")
    return folder


# A field as the tests drive it: text, the clock (each input 100 ms after
# the last unless told), my inputs recorded with the caret after them,
# their changes landed, undo and redo writing the text back.
PRELUDE = """
const h = undoHistory(OPTS);
let text = '', t = 0, caret = 0;
const at = s => { const i = text.indexOf(s); if (i < 0) throw new Error(`no ${s} in ${text}`); return i; };
function input(start, end, ins, kind, dt) {
  const before = text;
  text = text.slice(0, start) + ins + text.slice(end);
  t += dt; caret = start + ins.length;
  h.record(before, text, kind, t, caret);
}
const type = (s, where = text.length, dt = 100) => input(where, where, s, 'type', dt);
const backspace = (n = 1, dt = 100) => { for (let i = 0; i < n; i++) input(caret - 1, caret, '', 'delete', i ? 100 : dt); };
const forwardDelete = (where, n = 1) => { for (let i = 0; i < n; i++) input(where, where + 1, '', 'delete', 100); };
const paste = (s, where = text.length) => input(where, where, s, 'paste', 100);
const land = next => { h.landed(text, next); text = next; };
const theirs = (anchor, s) => land(text.replace(anchor, s));
const undo = () => { const r = h.undo(text); if (r) { text = r.text; caret = r.caret; } return r && text; };
const redo = () => { const r = h.redo(text); if (r) { text = r.text; caret = r.caret; } return r && text; };
"""


def run(body: str, **opts) -> object:
    """Run `body` (statements ending in `return …`) after PRELUDE, the
    history made with opts, and return its result as JSON."""
    module = (_module_dir() / "undohistory.js").as_uri()
    script = (f"import {{ undoHistory }} from {json.dumps(module)};"
              + PRELUDE.replace("OPTS", json.dumps(opts))
              + "process.stdout.write(JSON.stringify((() => {" + body + "})()));")
    out = subprocess.run(["node", "--input-type=module", "-e", script],
                         capture_output=True, text=True, timeout=300)
    assert out.returncode == 0, out.stderr
    return json.loads(out.stdout)


class TestSteps:
    def test_typing_without_a_pause_is_one_step(self):
        assert run("type('a'); type('b'); type('c'); return [h.size().undo, undo()];") == [1, ""]

    def test_a_pause_of_a_second_ends_a_step(self):
        assert run("type('ab'); type('c', 2, 999); type('d', 3, 1000);"
                   "return [undo(), undo(), undo()];") == ["abc", "", None]

    def test_a_line_break_ends_a_step(self):
        assert run("type('a'); type('\\n'); type('b'); return [undo(), undo()];") == ["a\n", ""]

    def test_typing_elsewhere_starts_a_step(self):
        assert run("type('ab'); type('X', 0); return [undo(), undo()];") == ["ab", ""]

    def test_backspace_and_delete_join_their_runs(self):
        assert run("type('abcdef'); h.close(); caret = 6; backspace(2); forwardDelete(1, 2);"
                   "return [text, undo(), undo(), undo()];") == ["ad", "abcd", "abcdef", ""]

    def test_deleting_after_typing_is_a_step_of_its_own(self):
        assert run("type('abc'); caret = 3; backspace(); return [undo(), undo()];") == ["abc", ""]

    def test_a_paste_is_a_step_of_its_own(self):
        assert run("type('a'); paste('XY'); type('b'); return [undo(), undo(), undo()];") == ["aXY", "a", ""]

    def test_close_ends_a_step(self):
        assert run("type('a'); h.close(); type('b'); return [undo(), undo()];") == ["a", ""]

    def test_an_ime_composition_is_one_step_with_pauses(self):
        assert run("type('x'); input(1, 1, 'k', 'compose', 100); input(1, 2, 'ka', 'compose', 5000);"
                   "input(1, 3, 'か', 'compose', 5000); return [text, undo(), undo()];") == ["xか", "x", ""]

    def test_undo_then_redo_gives_the_text_back_and_typing_empties_redo(self):
        assert run("type('ab'); h.close(); type('cd'); const u = [undo(), undo()];"
                   "const r = [redo(), redo(), redo()]; undo(); type('Z');"
                   "return [u, r, redo(), text];") == [["ab", ""], ["ab", "abcd", None], None, "abZ"]

    def test_the_caret_goes_after_what_undo_put_back(self):
        assert run("type('hello world'); h.close(); caret = 11; backspace(5, 2000);"
                   "undo(); const u = caret; redo(); return [u, caret];") == [11, 6]

    def test_a_run_of_equal_characters_is_taken_back_where_the_caret_was(self):
        # Backspace after the first a of "aab": the common start alone would
        # put the op after the second a.
        assert run("type('aab'); h.close(); caret = 1; backspace(); theirs('ab', 'aXb');"
                   "return undo();") == "aaXb"


class TestTheirs:
    def test_a_landing_is_no_step(self):
        assert run("type('mine '); land('theirs ' + text); return [undo(), undo()];") == ["theirs ", None]

    def test_my_step_below_their_change(self):
        assert run("text = 'top\\n\\nend'; type('mine', 4); theirs('top', 'TOP!');"
                   "return [undo(), redo()];") == ["TOP!\n\nend", "TOP!\nmine\nend"]

    def test_my_step_above_their_change(self):
        assert run("text = 'top\\n\\nend'; type('mine', 4); theirs('end', 'the end');"
                   "return [undo(), redo()];") == ["top\n\nthe end", "top\nmine\nthe end"]

    def test_their_change_inside_my_line_my_text_whole(self):
        assert run("text = 'say  to bob'; type('hi', 4); theirs('bob', 'alice');"
                   "return [undo(), redo()];") == ["say  to alice", "say hi to alice"]

    def test_their_text_right_after_mine_stays(self):
        assert run("text = 'ab'; type('XY', 1); theirs('XY', 'XYz'); return undo();") == "azb"

    def test_typing_they_rewrote_is_dropped_from_undo(self):
        assert run("type('one '); h.close(); type('two'); theirs('two', 'TWO');"
                   "return [undo(), undo(), redo(), redo()];") == ["TWO", None, "one TWO", None]

    def test_typing_they_deleted_is_dropped_from_undo(self):
        assert run("type('keep\\n'); type('gone'); theirs('gone', '');"
                   "return [undo(), undo()];") == ["", None]

    def test_my_deletion_comes_back_beside_their_change(self):
        assert run("type('alpha beta gamma'); h.close(); caret = 11; backspace(5, 2000);"
                   "theirs('gamma', 'delta'); theirs('alpha ', ''); return [text, undo(), redo()];") == [
            "delta", "beta delta", "delta"]

    def test_two_landings_are_one_entry_between_mine(self):
        assert run("text = 'p\\nq\\n'; type('a\\n'); type('b\\n'); theirs('p', 'P'); theirs('q', 'Q');"
                   "theirs('P', 'PP'); return [h.size().entries, undo(), undo(), undo()];") == [
            3, "PP\nQ\na\n", "PP\nQ\n", None]

    def test_a_landing_between_undo_and_redo(self):
        assert run("text = 'x\\n'; type('y\\n'); type('z'); undo(); undo(); theirs('x', 'their x');"
                   "return [redo(), redo(), undo(), undo()];") == [
            "their x\ny\n", "their x\ny\nz", "their x\ny\n", "their x\n"]

    def test_a_deletion_to_redo_they_changed_is_dropped(self):
        assert run("type('ab cd'); h.close(); forwardDelete(0, 3); undo(); theirs('ab ', 'AB ');"
                   "return [redo(), text];") == [None, "AB cd"]

    def test_a_text_the_history_doesnt_know_starts_it_over(self):
        assert run("type('abc'); text = 'xyz'; return [undo(), h.size().undo];") == [None, 0]


class TestBounds:
    def test_the_oldest_steps_go_past_the_step_count(self):
        assert run("for (const c of 'abcde') { h.close(); type(c); } const n = h.size().undo;"
                   "const u = []; let r; while ((r = undo()) !== null) u.push(r); return [n, u];",
                   maxSteps=3) == [3, ["abcd", "abc", "ab"]]

    def test_the_oldest_steps_go_past_the_characters_with_theirs_under_them(self):
        assert run("type('aaaa\\n'); theirs('aaaa', 'AAAA'); type('bbbb\\n'); type('cccc');"
                   "return [h.size(), undo(), undo(), undo()];", maxChars=20) == [
            {"undo": 2, "redo": 0, "entries": 2, "chars": 9}, "AAAA\nbbbb\n", "AAAA\n", None]

    def test_reset_empties_both_stacks(self):
        assert run("type('a'); h.close(); type('b'); undo(); h.reset(); return [h.size(), undo(), redo()];") == [
            {"undo": 0, "redo": 0, "entries": 0, "chars": 0}, None, None]


# Random typing, deleting, landings, undo and redo over texts of tokens:
# each of my words is m<n>, each of theirs t<n>, every one unique. Held:
# undo and redo never make a token of theirs go or come; each undo takes
# back the newest step of mine still standing (steps above it only where
# a landing rewrote them), each redo the newest undone; undo n times then
# redo n times, with nothing landing between, gives the text back; the
# history stays within its bounds; without landings it is a plain stack.
PROPERTY = """
let seed = SEED;
const rand = n => { seed = (seed * 1103515245 + 12345) % 2147483648; return Math.floor(seed / 65536) % n; };
const bounds = BOUNDS, ordered = ORDERED;
const words = (s, p) => s.match(new RegExp(p + '\\\\d+', 'g')) || [];
const same = (a, b) => [...a].sort().join(' ') === [...b].sort().join(' ');
let n = 0, landings = 0, lastSize = 0;
const fail = msg => { throw new Error(`seed ${SEED} step ${n}: ${msg}`); };
const show = (a, b) => `${JSON.stringify(a)} -> ${JSON.stringify(b)}`;
// The model: my steps, each the words of mine it put in and took out,
// newest last, and those undone.
const steps = [], undone = [];
// Takes back (undo) or does again (redo) s's words in mine.
const effect = (mine, s, back) => {
  const [out, put] = back ? [s.added, s.removed] : [s.removed, s.added];
  return mine.filter(w => !out.includes(w)).concat(put);
};
// Undo or redo, checked: their words stay; mine change by the newest step
// of from, steps above it only where a landing may have dropped them
// (typing on undo, deleting on redo); it goes to to.
function step(go, from, to, back) {
  const before = text, after = go();
  if (after === null) { from.length = 0; return; }
  if (!same(words(after, 't'), words(before, 't'))) fail(`their words changed: ${show(before, after)}`);
  if (!ordered) return;
  for (let s = from.pop(); ; s = from.pop()) {
    if (!s) fail(`not a step of mine: ${show(before, after)}`);
    if (same(words(after, 'm'), effect(words(before, 'm'), s, back))) { to.push(s); break; }
    if (!landings || !(back ? s.added : s.removed).length) fail(`not the newest step: ${show(before, after)}`);
  }
  if (!landings && after !== (back ? to.at(-1).before : to.at(-1).after)) fail(`not a plain stack: ${show(before, after)}`);
}
const starts = () => [0, ...[...text.matchAll(/[ \\n]/g)].map(m => m.index + 1)];
const word = p => `${p}${n}${rand(4) ? ' ' : '\\n'}`;
for (n = 0; n < LENGTH; n++) {
  const r = rand(LANDINGS ? 10 : 8), before = text;
  if (r < 4) {
    // A word of mine typed, mostly at the caret, sometimes after a pause.
    const b = starts();
    type(word('m'), rand(3) && b.includes(caret) ? caret : b[rand(b.length)], rand(5) ? 100 : 1500);
  } else if (r < 5) {
    // A word of mine taken out with Backspace, a character at a time.
    const all = [...text.matchAll(/m\\d+[ \\n]/g)];
    if (!all.length) continue;
    const w = all[rand(all.length)];
    h.close(); caret = w.index + w[0].length;
    backspace(w[0].length);
  } else if (r < 6) {
    step(undo, steps, undone, true);
  } else if (r < 8) {
    step(redo, undone, steps, false);
  } else {
    // Their change: a word of theirs put in, or a word deleted or rewritten.
    landings++;
    const b = starts(), all = [...text.matchAll(/[mt]\\d+[ \\n]/g)], k = rand(3);
    if (k === 0 || !all.length) { const w = b[rand(b.length)]; land(text.slice(0, w) + word('t') + text.slice(w)); }
    else { const w = all[rand(all.length)]; land(text.slice(0, w.index) + (k === 1 ? '' : word('t')) + text.slice(w.index + w[0].length)); }
  }
  const size = h.size();
  if (size.undo > bounds.maxSteps || size.chars > bounds.maxChars) fail(`over the bounds: ${JSON.stringify(size)}`);
  if (r < 5) {
    // My input: a new step, or it joined the newest.
    const was = words(before, 'm'), now = words(text, 'm');
    const s = size.undo > lastSize || !steps.length ? { added: [], removed: [] } : steps.pop();
    if (s.before === undefined) s.before = before;
    const added = now.filter(w => !was.includes(w)), removed = was.filter(w => !now.includes(w));
    s.added = s.added.filter(w => !removed.includes(w)).concat(added);
    s.removed = s.removed.concat(removed.filter(w => !s.added.includes(w)));
    s.after = text;
    steps.push(s);
    undone.length = 0;
  }
  lastSize = size.undo;
}
// Undo all, then redo all: the text comes back.
const end = text;
let k = 0;
while (undo() !== null) k++;
while (k-- > 0) redo();
if (text !== end) fail(`undo all then redo all: ${show(end, text)}`);
return n;
"""


def property_run(seeds: range, landings: bool, length: int = 300, **opts) -> list:
    bounds = {"maxSteps": 300, "maxChars": 2_000_000, **opts}
    # At a bound a new step and a dropped old one leave the count as a join
    # would: the model can't tell them apart, so only the rest is checked.
    body = (PROPERTY.replace("LENGTH", str(length)).replace("LANDINGS", "true" if landings else "false")
            .replace("BOUNDS", json.dumps(bounds)).replace("ORDERED", "false" if opts else "true"))
    # SEED is the function's parameter: each seed has a history of its own.
    prelude = PRELUDE.replace("OPTS", json.dumps(opts))
    return run(f"const one = SEED => {{{prelude}{body}}}; return {json.dumps(list(seeds))}.map(one);", **opts)


# A word of mine put back in the middle of a word: about one seed in fifty
# with landings, hence many.
@pytest.mark.parametrize("first", range(1, 401, 50))
def test_random_editing_with_their_changes(first):
    assert property_run(range(first, first + 50), landings=True) == [300] * 50


def test_random_editing_alone_is_a_plain_stack():
    assert property_run(range(401, 451), landings=False) == [300] * 50


@pytest.mark.parametrize("first", range(451, 551, 50))
def test_random_editing_in_a_small_history(first):
    assert property_run(range(first, first + 50), landings=True, maxSteps=5, maxChars=200) == [300] * 50
