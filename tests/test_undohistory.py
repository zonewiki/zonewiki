"""Tests for the markdown field's own undo history, public/js/undohistory.js.

Undo takes back only my typing: another user's change that landed in my
editor stays, and my steps under it move by the lines it kept, or are
dropped (docs/spec/editor.md, Undo). The module is pure (no DOM, the time
handed in), so these tests import it in Node, as test_js_html.py does
html.js, and skip without Node: named cases first, then seeded property
tests of random typing, landings, undo and redo, one against a model of
who typed each character (tests/undohistory_model.mjs).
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

    def test_two_compositions_closed_between_are_two_steps(self):
        assert run("input(0, 0, 'か', 'compose', 100); h.close(); input(1, 1, 'な', 'compose', 100);"
                   "return [undo(), undo()];") == ["か", ""]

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
        # put the op after the second a, and the caret after it.
        assert run("type('aab'); h.close(); caret = 1; backspace(); return [undo(), caret];") == ["aab", 1]


class TestTheirs:
    def test_a_landing_is_no_step(self):
        assert run("type('mine'); land('theirs\\n' + text); return [undo(), undo()];") == ["theirs\n", None]

    def test_my_step_below_their_change(self):
        assert run("text = 'top\\n\\nend'; type('mine', 4); theirs('top', 'TOP!');"
                   "return [undo(), redo()];") == ["TOP!\n\nend", "TOP!\nmine\nend"]

    def test_my_step_above_their_change(self):
        assert run("text = 'top\\n\\nend'; type('mine', 4); theirs('end', 'the end');"
                   "return [undo(), redo()];") == ["top\n\nthe end", "top\nmine\nthe end"]

    # A change of theirs in a line my step lies in: where in that line my
    # step now stands only a search could guess, so it is dropped, and the
    # line stays as it is (docs/spec/editor.md, Undo).
    def test_their_change_in_my_line_drops_my_step(self):
        assert run("text = 'say  to bob'; type('hi', 4); theirs('bob', 'alice');"
                   "return [undo(), redo(), text];") == [None, None, "say hi to alice"]

    def test_their_text_right_after_mine_drops_my_step(self):
        assert run("text = 'ab'; type('XY', 1); theirs('XY', 'XYz'); return [undo(), text];") == [None, "aXYzb"]

    def test_typing_they_rewrote_is_dropped_from_undo(self):
        assert run("text = '\\n'; type('one', 0); h.close(); type('two'); theirs('two', 'TWO');"
                   "return [undo(), undo(), redo(), redo()];") == ["\nTWO", None, "one\nTWO", None]

    def test_typing_they_deleted_is_dropped_from_undo(self):
        assert run("text = '\\n'; type('keep', 0); type('gone'); theirs('gone', '');"
                   "return [undo(), undo()];") == ["\n", None]

    def test_my_deletion_comes_back_beside_their_change(self):
        assert run("text = 'alpha\\nbeta\\ngamma\\nomega'; caret = 10; backspace(4, 2000);"
                   "theirs('omega', 'OMEGA'); theirs('alpha\\n', ''); return [text, undo(), redo()];") == [
            "\ngamma\nOMEGA", "beta\ngamma\nOMEGA", "\ngamma\nOMEGA"]

    def test_landings_in_a_row_are_one_entry_between_mine(self):
        assert run("text = 'p\\nq\\n'; type('a\\n'); type('b\\n'); theirs('p', 'P'); theirs('q', 'Q');"
                   "theirs('P', 'PP'); return [h.size().entries, undo(), undo(), undo()];") == [
            3, "PP\nQ\na\n", "PP\nQ\n", None]

    def test_lines_taken_out_and_put_in_again_keep_no_step_in_them(self):
        # Two landings in a row that change no text together: my step in
        # the lines they took out is no step to take back in theirs.
        assert run("text = '\\n\\nba\\n\\n'; type('\\n', 1); h.close(); type('a b', 2);"
                   "land('a b\\nba\\n\\n'); land('\\n\\na b\\nba\\n\\n'); return [undo(), undo()];") == [
            "\n\n\nba\n\n", None]

    def test_a_landing_between_undo_and_redo(self):
        assert run("text = 'x\\n'; type('y\\n'); type('z'); undo(); undo(); theirs('x', 'their x');"
                   "return [redo(), redo(), undo(), undo()];") == [
            "their x\ny\n", "their x\ny\nz", "their x\ny\n", "their x\n"]

    def test_a_deletion_to_redo_they_changed_is_dropped(self):
        assert run("type('ab cd'); h.close(); forwardDelete(0, 3); undo(); theirs('ab ', 'AB ');"
                   "return [redo(), text];") == [None, "AB cd"]

    def test_their_space_deleted_before_my_word_drops_it(self):
        assert run("text = 'abc '; type('foo'); theirs('abc foo', 'abcfoo'); return undo();") is None

    def test_their_letter_typed_right_before_my_word_drops_it(self):
        assert run("text = 'x '; type('foo'); theirs('x foo', 'x Zfoo'); return undo();") is None

    def test_redo_puts_my_word_back_where_it_was(self):
        assert run("text = 'abc def\\nend'; paste('foo', 4); undo(); theirs('end', 'END');"
                   "return redo();") == "abc foodef\nEND"

    def test_their_line_above_that_starts_as_mine_drops_my_step(self):
        # Their "a" line put in above my "a" typed at a line's start: by
        # characters it could be read as "\na" put in after my "a", so
        # which "a" is mine is open; theirs stays either way.
        assert run("text = ' b'; type('a', 0); land('a\\n' + text); return [undo(), text];") == [None, "a\na b"]

    def test_two_changes_of_theirs_around_my_line_my_word_still_undoes(self):
        assert run("text = 'one\\n \\nthree'; type('two', 4); theirs('one', 'ONE'); theirs('three', 'THREE');"
                   "return undo();") == "ONE\n \nTHREE"

    # The review's cases (undo-p2): undo or redo after a landing took text
    # that wasn't mine, or put mine in the wrong place.
    def test_f1_an_equal_word_elsewhere_in_the_line_stays(self):
        assert run("text = 'the cat sat on the mat, said '; type('cat');"
                   "land('the cat sat on the mat, said cow'); return [undo(), text];") == [
            None, "the cat sat on the mat, said cow"]

    def test_f2_a_cut_list_line_comes_back_whole(self):
        assert run("text = '- a\\n- b\\n- c\\n'; input(4, 8, '', 'deleteByCut', 100); land('- c\\n');"
                   "return undo();") == "- b\n- c\n"

    def test_f2_a_cut_line_comes_back_under_their_new_top_line(self):
        assert run("text = '- a\\n- b\\n- c\\n'; input(4, 8, '', 'deleteByCut', 100);"
                   "land('- z\\n- a\\n- c\\n'); return undo();") == "- z\n- a\n- b\n- c\n"

    def test_f2_redo_of_a_typed_line_after_their_line_above_went(self):
        assert run("text = '- one\\n- two\\n'; type('- new\\n', 6); undo(); land('- two\\n');"
                   "return redo();") == "- new\n- two\n"

    def test_f2_crlf_redo_of_a_typed_line_after_their_line_above_went(self):
        assert run("text = '- one\\r\\n- two\\r\\n'; type('- new\\r\\n', 7); undo(); land('- two\\r\\n');"
                   "return redo();") == "- new\r\n- two\r\n"

    def test_f3_a_blank_line_tie_never_takes_their_word(self):
        # Their line above, the blank one below dropped: by characters the
        # nearest "new " was theirs.
        assert run("text = 'one two\\n\\n'; type('new ', 4); land('\\nnew line\\none new two\\n');"
                   "const r = undo(); return [r, text];") in (
            [None, "\nnew line\none new two\n"], ["\nnew line\none two\n", "\nnew line\none two\n"])

    def test_f3_their_line_above_my_space_a_blank_line_gone(self):
        assert run("text = 'a b\\n\\n'; type(' ', 2); land('\\nR Q\\na  b\\n');"
                   "const r = undo(); return [r, text];") in (
            [None, "\nR Q\na  b\n"], ["\nR Q\na b\n", "\nR Q\na b\n"])


class TestUnknownText:
    """A text the history doesn't end at (a change it wasn't told of): undo
    and redo give nothing and the history starts over, even where the
    characters it would take back happen to stand there."""

    def test_undo(self):
        assert run("h.record('abQRxy', 'abxyQRxy', 'paste', 0, 4);"
                   "return [h.undo('abxy'), h.size().undo];") == [None, 0]

    def test_redo(self):
        assert run("h.record('ab', 'abcd', 'paste', 0, 4); h.undo('abcd');"
                   "return [h.redo('zzab'), h.size().redo];") == [None, 0]

    def test_an_input_from_another_text_starts_over(self):
        assert run("h.record('a', 'ab', 'paste', 0, 2); h.record('zz', 'zzz', 'paste', 100, 3);"
                   "return [h.size().undo, h.undo('zzz')];") == [1, {"text": "zz", "caret": 2}]

    def test_a_landing_on_another_text_starts_over(self):
        assert run("h.record('a', 'ab', 'paste', 0, 2); h.landed('zz', 'zzz');"
                   "return [h.size().undo, h.undo('zzz')];") == [0, None]


class TestBounds:
    def test_the_oldest_steps_go_past_the_step_count(self):
        assert run("for (const c of 'abcde') { h.close(); type(c); } const n = h.size().undo;"
                   "const u = []; let r; while ((r = undo()) !== null) u.push(r); return [n, u];",
                   maxSteps=3) == [3, ["abcd", "abc", "ab"]]

    def test_the_oldest_steps_go_past_the_characters_with_theirs_under_them(self):
        assert run("type('aaaa\\n'); theirs('aaaa', 'AAAA'); type('bbbb\\n'); type('cccc');"
                   "return [h.size(), undo(), undo(), undo()];", maxChars=20) == [
            {"undo": 2, "redo": 0, "entries": 2, "chars": 9, "numbers": 0}, "AAAA\nbbbb\n", "AAAA\n", None]

    def test_reset_empties_both_stacks(self):
        assert run("type('a'); h.close(); type('b'); undo(); h.reset(); return [h.size(), undo(), redo()];") == [
            {"undo": 0, "redo": 0, "entries": 0, "chars": 0, "numbers": 0}, None, None]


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
// of from; steps above it, or all on a null, only where a landing hit
// them (rewrote or deleted a word of theirs, or split them); it goes to to.
// A step of typing also counts as hit where its words no longer stand
// as one run (an undo of mine left a word of theirs in the middle).
const whole = s => {
  const at = s.added.map(w => [text.search(new RegExp(`(?<![0-9])${w}(?![0-9])`)), w]).sort((x, y) => x[0] - y[0]);
  return at.every(([p], i) => p >= 0 && (!i || /^[ \\n]$/.test(text.slice(at[i - 1][0] + at[i - 1][1].length, p))));
};
const hitNow = (s, back) => s.hit || (back && !whole(s));
function step(go, from, to, back) {
  const before = text, after = go();
  if (after === null) {
    if (ordered && from.some(s => !hitNow(s, back))) fail(`null with a step standing: ${JSON.stringify(before)}`);
    from.length = 0;
    return;
  }
  if (!same(words(after, 't'), words(before, 't'))) fail(`their words changed: ${show(before, after)}`);
  if (!ordered) return;
  for (let s = from.pop(); ; s = from.pop()) {
    if (!s) fail(`not a step of mine: ${show(before, after)}`);
    if (same(words(after, 'm'), effect(words(before, 'm'), s, back))) { to.push(s); break; }
    if (!hitNow(s, back)) fail(`not the newest step: ${show(before, after)}`);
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
    // Their change: a word of theirs put in, or a word deleted, rewritten
    // or joined to the next (the space after it deleted). The steps it
    // hits: those with the word, and those it lands in the middle of.
    landings++;
    const b = starts(), all = [...text.matchAll(/[mt]\\d+[ \\n]/g)], k = rand(4);
    const hit = name => { for (const s of [...steps, ...undone]) if (s.added.includes(name) || s.removed.includes(name)) s.hit = true; };
    if (k === 0 || !all.length) {
      const w = b[rand(b.length)];
      const left = text.slice(0, w).match(/([mt]\\d+)[ \\n]$/)?.[1], right = text.slice(w).match(/^[mt]\\d+/)?.[0];
      for (const s of [...steps, ...undone]) if (s.added.includes(left) && s.added.includes(right)) s.hit = true;
      land(text.slice(0, w) + word('t') + text.slice(w));
    } else {
      const w = all[rand(all.length)], name = w[0].slice(0, -1), end = w.index + w[0].length;
      hit(name);
      land(text.slice(0, w.index) + (k === 3 ? name : k === 1 ? '' : word('t')) + text.slice(end));
    }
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


# The model (tests/undohistory_model.mjs): every character knows who put
# it in and which of my steps deleted it. Where a step is strict (their
# changes keep clear of its lines, no line of it in the text twice) undo
# and redo give exactly the model's text; anywhere else the model's text,
# a drop, or nothing; never a character lost. Their text drawn from other
# letters than mine (unique), or the same.
@pytest.mark.parametrize("kind,first", [("unique", 1), ("equal", 1), ("unique", 20001), ("equal", 20001)])
def test_the_history_against_a_model_of_who_typed_each_character(kind, first):
    module = (_module_dir() / "undohistory.js").as_uri()
    out = subprocess.run(["node", str(Path(__file__).with_name("undohistory_model.mjs")), module,
                          "20000", str(first), kind], capture_output=True, text=True, timeout=300)
    assert out.returncode == 0, out.stderr
    stats = json.loads(out.stdout)
    wrong = {k: v for k, v in stats["kinds"].items() if k != "null-on-well-defined"}
    assert (wrong, stats["throws"], stats["lostChars"]) == ({}, 0, 0), wrong
    assert stats["strictChecked"] > 70_000
    # Strict steps dropped all the same: where their change in a line next
    # to mine starts or ends as my line does, or an undo of mine joined
    # their line to an older step's (about 0.2 %).
    assert stats["nullStrict"] < stats["strictChecked"] // 200, stats["kinds"]["null-on-well-defined"]["shortest"]


def test_random_editing_alone_is_a_plain_stack():
    assert property_run(range(401, 451), landings=False) == [300] * 50


@pytest.mark.parametrize("first", range(451, 551, 50))
def test_random_editing_in_a_small_history(first):
    assert property_run(range(first, first + 50), landings=True, maxSteps=5, maxChars=200) == [300] * 50


# The cost of an undo under many landings: each diff of two texts
# (changedLineRuns) counted, in a copy of linediff.js, not timed.
@functools.cache
def _undo_cost_dir() -> Path:
    folder = Path(tempfile.mkdtemp(prefix="undohistory_cost_"))
    (folder / "package.json").write_text('{"type": "module"}', encoding="utf-8")
    (folder / "undohistory.js").write_text((JS / "undohistory.js").read_text(encoding="utf-8"), encoding="utf-8")
    diff = (JS / "linediff.js").read_text(encoding="utf-8")
    assert "export function changedLineRuns(" in diff
    diff = diff.replace("export function changedLineRuns(", "function uncountedLineRuns(") + (
        "\nexport function changedLineRuns(a, b) { globalThis.diffs = (globalThis.diffs || 0) + 1;"
        " return uncountedLineRuns(a, b); }\n")
    (folder / "linediff.js").write_text(diff, encoding="utf-8")
    return folder


def undo_cost_run(body: str) -> object:
    """body after PRELUDE over a 3000-line page; diffs() counts the diffs
    since its last call, line(k) is the page's line k."""
    module = (_undo_cost_dir() / "undohistory.js").as_uri()
    script = (f"import {{ undoHistory }} from {json.dumps(module)};" + PRELUDE.replace("OPTS", "{}")
              + "text = Array.from({ length: 3000 }, (_, i) => `line ${i} of the page`).join('\\n') + '\\n';"
              + "const diffs = () => { const n = globalThis.diffs || 0; globalThis.diffs = 0; return n; };"
              + "const line = k => text.split('\\n')[k];"
              + "process.stdout.write(JSON.stringify((() => {" + body + "})()));")
    out = subprocess.run(["node", "--input-type=module", "-e", script], capture_output=True, text=True, timeout=300)
    assert out.returncode == 0, out.stderr
    return json.loads(out.stdout)


def test_an_undo_under_a_thousand_landings_diffs_no_text():
    # One step of mine, then 1000 landings far below it, each a line of
    # theirs changed: one entry of theirs, its map made as they came.
    got = undo_cost_run("""
        type('mine ', 0); diffs();
        for (let i = 0; i < 1000; i++) theirs(line(2000 + i), `their ${i}`);
        const landing = diffs(), entries = h.size().entries;
        const r = undo();
        return [landing, entries, diffs(), r.slice(0, 7)];""")
    assert got == [1000, 2, 0, "line 0 "]


def test_an_undo_dropping_every_step_under_landings_stays_bounded():
    # 150 steps of mine, a landing after each, then one change of theirs
    # to every line of mine: the undo drops them all, each tried through
    # every entry above it, and diffs no text for them.
    got = undo_cost_run("""
        for (let i = 0; i < 150; i++) {
            type('m', text.indexOf(line(10 * i)) + 4); h.close();
            theirs(line(2000 + i), `their ${i}`);
        }
        land(text.replace(/^linem/gm, 'LINE'));
        diffs();
        const r = undo();
        return [h.size().entries, r, diffs()];""")
    assert got == [0, None, 0]


def test_the_maps_of_landings_follow_their_changes_not_the_page():
    # 300 steps of mine on a 3000-line page, each followed by a landing
    # of one line of theirs: the line maps the entries of theirs keep
    # hold a few numbers per landing, not one per line of the page (a
    # map per line was 4.5 million numbers here).
    got = undo_cost_run("""
        for (let i = 0; i < 300; i++) {
            type('m', text.indexOf(line(i)) + 4); h.close();
            theirs(line(2000 + i), `their ${i}`);
        }
        const { undo: steps, entries, numbers } = h.size();
        return [steps, entries, numbers];""")
    assert got[:2] == [300, 600]
    assert got[2] <= 300 * 12, got
