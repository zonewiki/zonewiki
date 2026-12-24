"""The visual surface (public/js/visual/surface.js), mounted on a div of
its own through a dynamic import, over a corpus of real pages (the
manual, the retrieval sample wiki and tests/e2e/visual_corpus/).

For each page: opened and written back without an edit it is byte for
byte the original; a one-word edit of any block the editor can edit
changes that word and nothing else; the text, opened again, reads as the
doc it was written from; that block, written again, is stable; and after
markSaved, an edit of another block leaves the
saved block as saved, written without serializing it again. Edits go
through surface.editor, the member the surface keeps for tests.

Then the surface's own: a paragraph's lines stay its lines when edited
(soft breaks), setText is no edit, applyText changes only the changed
blocks and is no undo step, a ticked checkbox records when, and getText fails closed;
text that would read as markdown somewhere (TRICKY) is written so it
reads back as it was, an autolink is live only to the web or mail, an
entity shows its character and is written as it was."""

import json
from pathlib import Path

import pytest
from playwright.sync_api import Error as PlaywrightError

REPO = Path(__file__).resolve().parents[2]
CORPUS = sorted([*(REPO / "docs/manual").glob("*.md"), *(REPO / "tests/retrieval/wiki").rglob("*.md"),
                 *(REPO / "tests/e2e/visual_corpus").glob("*.md")])
# The corpus by the tests that check it, one page load each: a long page
# (seconds of edits) alone, the short ones ten at a time.
SHORT = [p for p in CORPUS if p.stat().st_size < 4000]
CORPUS_PARTS = {**{str(p.relative_to(REPO)): [p] for p in CORPUS if p not in SHORT},
                **{f"short-{i}": SHORT[i::6] for i in range(6)}}
EMBED_KINDS = ["tasks", "task"]

# The helpers in the page: window.visualRt = { s (the surface), blocks(text),
# runs(), editWord(i), touch(i) }. blocks(text) reads the text as the surface
# does ({ raw, after, start, editable } each); block i's nodes are the i-th
# run of one blk in the doc, as setText numbers them in order.
MOUNT = """async kinds => {
  const { visualSurface } = await import('/public/js/visual/surface.js');
  const { readBlocks, embedPatterns } = await import('/public/js/visual/blocks.js');
  const host = document.createElement('div');
  host.className = 'zv-host page-content';
  document.body.prepend(host);
  const s = visualSurface(host, { embedKinds: kinds });
  const ed = s.editor;
  window.visualRtInputs = 0;
  s.onInput(() => { window.visualRtInputs++; });
  const runs = () => {
    const out = [];
    ed.state.doc.forEach((node, pos) => {
      const last = out[out.length - 1];
      if (last && last.blk === node.attrs.blk && node.attrs.blk !== null) last.nodes.push([node, pos]);
      else out.push({ blk: node.attrs.blk, nodes: [[node, pos]] });
    });
    return out;
  };
  const blocks = text => {
    const md = ed.markdown;
    const r = readBlocks(text, { lex: t => md.createLexer().lex(t), parse: t => md.parseTokens([t]), embeds: embedPatterns(kinds) });
    let start = r.head.length;
    return r.blocks.map(b => {
      const out = { raw: b.raw, after: b.after, start, editable: b.content[0].type !== 'blockRaw', kind: b.kind };
      start += b.raw.length + b.after.length;
      return out;
    });
  };
  // Block i's first word of four letters or more, made Wort; the word it was.
  const editWord = (i, word = 'Wort') => {
    let done = null;
    for (const [node, pos] of runs()[i].nodes) {
      node.descendants((child, cpos) => {
        if (done || !child.isText) return !done;
        const m = /\\p{L}{4,}/u.exec(child.text);
        if (m) done = { from: pos + 1 + cpos + m.index, to: pos + 1 + cpos + m.index + m[0].length, was: m[0], marks: child.marks };
        return false;
      });
      if (done) break;
    }
    if (!done) return null;
    // With the word's marks (a link's text replaced whole would lose its link).
    ed.view.dispatch(ed.state.tr.replaceWith(done.from, done.to, ed.schema.text(word, done.marks)));
    return done.was;
  };
  // Block i's nodes made new objects, the same: the block counts as edited.
  const touch = i => {
    const tr = ed.state.tr;
    for (const [node, pos] of runs()[i].nodes) tr.setNodeMarkup(pos, null, { ...node.attrs }, node.marks);
    ed.view.dispatch(tr);
  };
  // The doc as it reads: block numbers and how a hard break is written left out, an entity as its character
  // (typed &copy; is written &amp;copy;, read back an entity then text).
  const decode = src => { const t = document.createElement('textarea'); t.innerHTML = src; return t.value; };
  const reads = node => {
    const out = { ...node };
    if (out.attrs) { out.attrs = { ...out.attrs }; delete out.attrs.blk; if (out.type === 'hardBreak') delete out.attrs.delim; }
    const text = (t, marks) => ({ type: 'text', text: t, ...(marks?.length ? { marks } : {}) });
    if (out.type === 'inlineRaw' && out.attrs.kind === 'entity') return text(decode(out.attrs.src), out.marks);
    if (out.type === 'text') return text(out.text, out.marks);
    if (!out.content) return out;
    const content = [];
    for (const child of out.content.map(reads)) {
      const last = content[content.length - 1];
      if (child.type === 'text' && last?.type === 'text' && JSON.stringify(last.marks || []) === JSON.stringify(child.marks || [])) last.text += child.text;
      else content.push(child);
    }
    out.content = content;
    return out;
  };
  // (An empty paragraph last is the editor's own: setText doesn't add it, an edit does.)
  const doc = () => {
    const d = reads(ed.state.doc.toJSON()), last = d.content[d.content.length - 1];
    if (d.content.length > 1 && last.type === 'paragraph' && !last.content?.length) d.content.pop();
    return JSON.stringify(d);
  };
  window.visualRt = { s, blocks, runs, editWord, touch, doc };
}"""

# One page through the round trip: { failures, edits, blocks }.
CHECK = """orig => {
  const { s, blocks, editWord, touch, doc } = window.visualRt;
  const r = { failures: [], edits: 0 };
  const fail = (what, more) => r.failures.push({ what, ...more });
  try { s.setText(orig); } catch (e) { fail('setText', { why: String(e) }); return r; }
  if (s.getText() !== orig) { fail('unedited', { got: s.getText() }); return r; }
  const bs = blocks(orig);
  r.blocks = bs.length;
  const editable = bs.map((b, i) => i).filter(i => bs[i].editable);
  const md = s.editor.markdown, serialize = md.serialize.bind(md);
  for (const i of editable) {
    const b = bs[i];
    s.setText(orig);
    const was = editWord(i);
    if (!was) continue;
    r.edits++;
    const out = s.getText(), edited = doc();
    const pre = orig.slice(0, b.start), post = orig.slice(b.start + b.raw.length);
    const mine = out.slice(pre.length, out.length - post.length);
    // (A < before a letter, / ! or ? in text is written &lt; once edited: it never looks for its >.)
    const asRaw = new RegExp('^' + b.raw.split(/<(?=[A-Za-z/!?])/).map(p => p.replace(/[.*+?^${}()|[\\]\\\\]/g, '\\\\$&')).join('(?:<|&lt;)') + '$');
    if (!out.startsWith(pre) || !out.endsWith(post) || !asRaw.test(mine.replace('Wort', was))) {
      fail('edit', { block: i, kind: b.kind, raw: b.raw, got: out.slice(b.start, b.start + b.raw.length + 200) });
      continue;
    }
    // Opened again: the same doc; written again (the block touched): the same text.
    s.setText(out);
    if (doc() !== edited) { const d = doc(); let k = 0; while (d[k] === edited[k]) k++; fail('reads', { block: i, kind: b.kind, raw: b.raw, got: mine, was: edited.slice(k - 80, k + 120), now: d.slice(k - 80, k + 120) }); }
    const k = blocks(out).findIndex(x => x.start === b.start);
    touch(k);
    if (s.getText() !== out) fail('stable', { block: i, kind: b.kind, first: mine, second: s.getText().slice(b.start, b.start + mine.length + 200) });
    // Saved, then another block edited: the saved one stays as saved, unserialized.
    s.setText(orig);
    editWord(i);
    const saved = s.getText();
    s.markSaved(s.revision());
    const j = editable.find(x => x !== i && blocks(saved)[x]?.editable);
    if (j === undefined) continue;
    const bj = blocks(saved)[j];
    let calls = 0;
    md.serialize = json => { calls++; return serialize(json); };
    const was2 = editWord(j, 'Zwei');
    const after = s.getText();
    md.serialize = serialize;
    const want = saved.slice(0, bj.start) + bj.raw.replace(was2, 'Zwei') + saved.slice(bj.start + bj.raw.length);
    if (was2 && (after !== want || calls !== 1)) fail('markSaved', { block: i, other: j, calls, got: after.slice(Math.min(b.start, bj.start), Math.max(b.start, bj.start) + 300) });
  }
  return r;
}"""


def visual_rt_mount(page, wiki):
    """A page with the visual surface on a div of its own (window.visualRt)."""
    wiki.write("main/scratch", "# Scratch\n\nNothing here.\n")
    page.goto("/edit/main/scratch")   # where the formatting bar is, whose drawings the toolbar takes
    page.evaluate(MOUNT, EMBED_KINDS)


def visual_rt_remount(page):
    """A new surface on a new div in place of the page's last one."""
    page.evaluate("""() => { const el = window.visualRt.s.editor.view.dom.closest('.zv-host');
      window.visualRt.s.editor.destroy(); el.previousElementSibling.remove(); el.remove(); delete window.visualRt; }""")
    page.evaluate(MOUNT, EMBED_KINDS)


def visual_rt(page, js, arg=None):
    """The value of js, an expression over s (the surface), ed (its editor), v (the helpers) and arg."""
    return page.evaluate(f"([arg]) => {{ const v = window.visualRt, s = v.s, ed = s.editor; return {js}; }}", [arg])


@pytest.mark.parametrize("part", CORPUS_PARTS)
def test_a_page_round_trips(page, wiki, part):
    """Each page of the part on a surface of its own; each that fails is named."""
    failed = []
    visual_rt_mount(page, wiki)
    for path in CORPUS_PARTS[part]:
        errors = len(page.js_errors)
        try:
            visual_rt_remount(page)
            r = page.evaluate(CHECK, path.read_text(encoding="utf-8"))
            page.evaluate("() => new Promise(done => setTimeout(done))")   # an error thrown late is this text's
            wrong = r["failures"][:2] or ([] if r["blocks"] else ["no blocks"])
        except PlaywrightError as e:
            wrong = [str(e)]
            visual_rt_mount(page, wiki)
        if wrong := wrong + page.js_errors[errors:]:
            failed.append(f"{path.relative_to(REPO)}: {json.dumps(wrong, ensure_ascii=False, indent=1)}")
    assert not failed, f"{len(failed)} failed:\n" + "\n".join(failed)


SOFT = "# Notes\n\nThe first line of it\nthe second line here\nand the third one.\n\nAfter.\n"


def test_a_paragraphs_lines_show_as_one_and_stay_its_lines(page, wiki):
    visual_rt_mount(page, wiki)
    visual_rt(page, "s.setText(arg)", SOFT)
    assert page.locator(".zv-host p").first.inner_text().replace("\n", " ") == \
        "The first line of it the second line here and the third one."
    # "second" is in the paragraph's second line.
    visual_rt(page, """(() => { let at = null;
      ed.state.doc.descendants((n, pos) => { if (n.isText && n.text.includes('second')) at = pos + n.text.indexOf('second'); });
      ed.view.dispatch(ed.state.tr.insertText('2nd', at, at + 6)); })()""")
    assert visual_rt(page, "s.getText()") == SOFT.replace("second", "2nd")
    # Typed at the end of the first line, the lines stay.
    visual_rt(page, """(() => { let at = null;
      ed.state.doc.descendants((n, pos) => { if (n.isText && n.text.endsWith('of it')) at = pos + n.text.length; });
      ed.view.dispatch(ed.state.tr.insertText(', really', at)); })()""")
    assert visual_rt(page, "s.getText()") == SOFT.replace("second", "2nd").replace("of it\n", "of it, really\n")


def test_set_text_is_no_edit_and_counts_a_revision(page, wiki):
    visual_rt_mount(page, wiki)
    rev = visual_rt(page, "s.revision()")
    visual_rt(page, "s.setText(arg)", SOFT)
    assert visual_rt(page, "[window.visualRtInputs, s.revision() > arg, ed.can().undo()]", rev) == [0, True, False]
    visual_rt(page, "v.editWord(1)")
    assert visual_rt(page, "[window.visualRtInputs, ed.can().undo()]") == [1, True]
    assert visual_rt(page, "(() => { try { s.setText('a\\r\\nb\\r\\n'); return 'read'; } catch (e) { return e.name; } })()") == "CantRead"


def test_apply_text_replaces_only_the_changed_blocks_and_is_no_undo_step(page, wiki):
    visual_rt_mount(page, wiki)
    text = "# Title\n\nOne paragraph.\n\nTwo paragraph.\n\n- an item\n- another\n"
    visual_rt(page, "s.setText(arg)", text)
    # The caret in "Two", the first paragraph's node kept as it is.
    visual_rt(page, """(() => { let at = null;
      ed.state.doc.descendants((n, pos) => { if (n.isText && n.text.startsWith('Two')) at = pos + 2; });
      ed.commands.setTextSelection(at); window.visualRtFirst = ed.state.doc.child(1); })()""")
    merged = text.replace("# Title", "# Title, theirs").replace("- another", "- another one")
    visual_rt(page, "s.applyText(arg)", merged)
    assert visual_rt(page, "s.getText()") == merged
    assert visual_rt(page, "ed.state.doc.child(1) === window.visualRtFirst") is True
    assert visual_rt(page, "ed.state.doc.textBetween(ed.state.selection.from - 2, ed.state.selection.from)") == "Tw"
    # Not the user's typing: an undo leaves the text as merged.
    visual_rt(page, "ed.commands.undo()")
    assert visual_rt(page, "s.getText()") == merged


# The selection set from after the first occurrence of arg[0] to after
# that of arg[1] (in text nodes), and the text around it read back: up to
# five characters before its from, its text, up to five after its to.
APPLY_SELECT = """(() => { const after = t => { let at = -1;
  ed.state.doc.descendants((n, pos) => { if (at < 0 && n.isText && n.text.includes(t)) at = pos + n.text.indexOf(t) + t.length; return at < 0; });
  return at; };
  ed.commands.setTextSelection({ from: after(arg[0]), to: after(arg[1]) }); return true; })()"""
APPLY_AROUND = """(() => { const { from, to } = ed.state.selection, d = ed.state.doc;
  return [d.textBetween(Math.max(1, from - 5), from, '|'), d.textBetween(from, to, '|'),
    d.textBetween(to, Math.min(d.content.size - 1, to + 5), '|')]; })()"""


# Another's change in the list or paragraph the selection is in (an item
# put in before hers, another item changed, another line of her
# paragraph, and the block above changed too) replaces only what differs:
# the selection stays on its characters, in its item, not at the next
# block's start.
@pytest.mark.parametrize("text,merged,sel", [
    ("- one\n- two two\n- three\n", "- zero\n- one by bob\n- two two\n- three\n", ("tw", "two t")),
    ("- one\n- two two\n- three\n", "- one\n- two two\n- three by bob\n- four\n", ("tw", "tw")),
    ("First line here.\nSecond line here.\n", "First line here by bob.\nSecond line here.\n", ("Sec", "Second li")),
    ("First line here.\nSecond line here.\n", "First line here.\nSecond line here by bob.\n", ("Sec", "Sec")),
    ("Above it.\n\nMy target here.\n", "Above it by bob.\n\nMy target here by bob.\n", ("My tar", "My tar")),
], ids=["item-before", "item-after", "line-before", "line-after", "and-the-block-above"])
def test_apply_text_keeps_the_selection_in_a_block_they_changed(page, wiki, text, merged, sel):
    visual_rt_mount(page, wiki)
    visual_rt(page, "s.setText(arg)", text)
    visual_rt(page, APPLY_SELECT, list(sel))
    around = visual_rt(page, APPLY_AROUND)
    visual_rt(page, "s.applyText(arg, { marked: true })", merged)
    assert visual_rt(page, "s.getText()") == merged
    assert visual_rt(page, APPLY_AROUND) == around


# A caret inside the text another's change replaced goes to the end of
# what replaced it (as the markdown field's, Where a change landed).
def test_apply_text_puts_a_caret_in_replaced_text_at_its_end(page, wiki):
    visual_rt_mount(page, wiki)
    visual_rt(page, "s.setText(arg)", "Alpha target word.\n")
    visual_rt(page, APPLY_SELECT, ["Alpha tar", "Alpha tar"])
    visual_rt(page, "s.applyText(arg)", "Alpha goal word.\n")
    assert visual_rt(page, APPLY_AROUND) == [" goal", "", " word"]


# The user's steps before another's change lands where they made room
# (an Enter at the page's end, between two paragraphs, out of a list) or
# inside what they typed as one step: no undo takes the other's text out
# or joins it into theirs (a step of theirs their change touched does
# nothing), and the caret stays in an empty paragraph of the user's own,
# the other's paragraph after it, so the next key doesn't extend it.
APPLY_STEPS = """(() => { const at = t => { let p = -1;
  ed.state.doc.descendants((n, pos) => { if (p < 0 && n.isText && n.text.includes(t)) p = pos + n.text.indexOf(t) + t.length; return p < 0; });
  return p; };
  ed.commands.setTextSelection(at(arg[0]));
  for (const k of arg[1]) {
    if (k === 'Enter') ed.commands.enter();
    else if (k === 'Home') ed.commands.setTextSelection(1);   // the caret away, to the text's start
    else ed.commands.insertContent(k);
  }
  return true; })()"""


@pytest.mark.parametrize("text,at,keys,merged,theirs,typed", [
    ("Alpha one.\n", "Alpha one.", ["Enter"], "Alpha one.\n\nNew by bob.\n", "\n\nNew by bob.\n", "\n\nQ\n\nNew by bob."),
    ("Alpha one.\n\nBeta two.\n", "Alpha one.", ["Enter"], "Alpha one.\n\nNew by bob.\n\nBeta two.\n",
     "\n\nNew by bob.\n\n", "\n\nQ\n\nNew by bob."),
    ("# T\n\n- one\n- two\n", "two", ["Enter", "Enter"], "# T\n\n- one\n- two\n\nNew by bob.\n",
     "\n\nNew by bob.\n", "\n\nQ\n\nNew by bob."),
    ("Alpha one.\n\nBeta two.\n", "Alpha one.", ["Enter", "Home"], "Alpha one.\n\nNew by bob.\n\nBeta two.\n",
     "\n\nNew by bob.\n\n", None),
    ("Alpha one.\n", "Alpha", [" hello world"], "Alpha hello big world one.\n", "big", None),
    ("- [ ] one\n- [ ] two\n", "two", ["Enter"], "- [ ] one\n- [ ] two\n- [ ] item by bob\n",
     "\n- [ ] item by bob\n", "- [ ] two\n- [ ] Q\n- [ ] item by bob\n"),
    ("- [ ] one\n- [ ] two\n\nEnd.\n", "two", ["Enter", "Home"], "- [ ] one\n- [ ] two\n- [ ] item by bob\n\nEnd.\n",
     "\n- [ ] item by bob\n", None),
    ("- one\n- two\n- three\n", "one", ["Enter"], "- one\n- item by bob\n- two\n- three\n",
     "\n- item by bob\n", "- one\n- Q\n- item by bob\n"),
    ("- one\n  - sub\n- two\n", "sub", ["Enter"], "- one\n  - sub\n  - sub by bob\n- two\n",
     "\n  - sub by bob\n", "  - sub\n  - Q\n  - sub by bob\n"),
    ("> one\n", "one", ["Enter"], "> one\n>\n> quote by bob\n", "\n> quote by bob\n", "> one\n>\n> Q\n>\n> quote by bob\n"),
    ("Alpha one.\n", "Alpha", [" hello world", "Home"], "Alpha hello one.\n", "Alpha hello one.\n", None),
], ids=["enter-at-the-end", "enter-between", "enter-out-of-a-list", "enter-then-away", "inside-a-typed-step",
        "enter-in-a-task-list", "enter-in-a-task-list-then-away", "enter-in-a-list", "enter-in-a-nested-list",
        "enter-in-a-quote", "their-cut-at-the-end-of-a-typed-step"])
def test_apply_text_after_the_users_steps_is_never_undone(page, wiki, text, at, keys, merged, theirs, typed):
    visual_rt_mount(page, wiki)
    visual_rt(page, "s.setText(arg)", text)
    visual_rt(page, APPLY_STEPS, [at, keys])
    visual_rt(page, "s.applyText(arg, { marked: true })", merged)
    if typed is None:
        assert visual_rt(page, "s.getText()") == merged
    else:   # the caret in her own empty item or paragraph, before his
        visual_rt(page, "ed.commands.insertContent('Q')")
        assert typed in visual_rt(page, "s.getText()")
        visual_rt(page, "ed.commands.undo()")
    for _ in range(4):
        visual_rt(page, "ed.commands.undo()")
        assert theirs in visual_rt(page, "s.getText()")


@pytest.mark.parametrize("merged,undone", [
    ("# Alpha.\n\nBeta by bob.\n", "Alpha.\n\nBeta by bob.\n"),
    ("# Alpha.\n\n\nBeta.\n", "# Alpha.\n\n\nBeta.\n"),
], ids=["their-change-elsewhere", "their-blank-line-after-it"])
def test_apply_text_drops_a_block_type_step_only_where_they_changed_the_block(page, wiki, merged, undone):
    """The user's heading toggle, then their change: its undo takes the
    heading back where they changed another block, and does nothing where
    they changed the blank lines after it (the undo would put back the
    block's old number, and with it the spacing before theirs)."""
    visual_rt_mount(page, wiki)
    visual_rt(page, "s.setText(arg)", "Alpha.\n\nBeta.\n")
    visual_rt(page, "(ed.commands.setTextSelection(3), ed.commands.toggleHeading({ level: 1 }))")
    visual_rt(page, "s.applyText(arg, { marked: true })", merged)
    visual_rt(page, "ed.commands.undo()")
    assert visual_rt(page, "s.getText()") == undone


def test_apply_text_resets_the_undo_history_when_its_steps_cant_be_dropped(page, wiki):
    """Fails closed: where the touched steps can't be dropped (here the
    history's state unreadable to it), the whole undo history goes, so an
    undo does nothing rather than join or delete the other's text."""
    visual_rt_mount(page, wiki)
    visual_rt(page, "s.setText(arg)", "Alpha one.\n\nBeta two.\n")
    visual_rt(page, APPLY_STEPS, ["Alpha one.", ["Enter", "Home"]])
    visual_rt(page, "(ed.state.plugins.find(p => p.key === 'history$').getState = () => { throw new Error('unreadable'); }, true)")
    merged = "Alpha one.\n\nNew by bob.\n\nBeta two.\n"
    visual_rt(page, "s.applyText(arg, { marked: true })", merged)
    for _ in range(3):
        visual_rt(page, "ed.commands.undo()")
        assert visual_rt(page, "s.getText()") == merged


def test_a_ticked_checkbox_records_when_and_get_text_fails_closed(page, wiki):
    visual_rt_mount(page, wiki)
    text = "- [ ] Print the agenda\n- [x] Book the room <!--d:2026-12-01T18:30:00-->\n"
    visual_rt(page, "s.setText(arg)", text)
    visual_rt(page, """(() => { const tr = ed.state.tr; ed.state.doc.descendants((n, pos) => {
      if (n.type.name === 'taskItem') tr.setNodeMarkup(pos, null, { ...n.attrs, checked: !n.attrs.checked }); });
      ed.view.dispatch(tr); })()""")
    lines = visual_rt(page, "s.getText()").split("\n")
    assert lines[0].startswith("- [x] Print the agenda <!--d:20") and lines[1:] == ["- [ ] Book the room", ""]
    assert visual_rt(page, "s.wikilinkAtCaret()") is None
    visual_rt(page, "(() => { ed.markdown.serialize = () => { throw new Error('broken'); }; })()")
    assert visual_rt(page, "s.getText()") is None


def test_make_tasks_selection_and_the_wikilink_at_the_caret(page, wiki):
    visual_rt_mount(page, wiki)
    text = "See [[Garden Plan|the plan]] now.\n\n- [ ] one\n- [ ] two\n"
    visual_rt(page, "s.setText(arg)", text)
    find = """(arg => { let at = null; ed.state.doc.descendants((n, pos) => {
      if (at === null && n.isText && n.text.includes(arg)) at = pos + n.text.indexOf(arg); }); return at; })"""
    # The caret just after the chip.
    visual_rt(page, f"ed.commands.setTextSelection({find}(' now'))")
    assert visual_rt(page, "s.wikilinkAtCaret()") == "Garden Plan|the plan"
    # Inline: the selected word, replaced by a task reference (a chip).
    visual_rt(page, f"ed.commands.setTextSelection({{ from: {find}('now') - 1, to: {find}('now') + 3 }})")
    assert visual_rt(page, "s.selectedBlock().lines") == ["now"]
    visual_rt(page, "(window.visualRtPlaced = s.selectedBlock().replace('[[task:abc12345]]'), 0)")
    assert visual_rt(page, "s.getText()") == text.replace(" now.", " [[task:abc12345]].")
    assert page.locator(".zv-host .zv-raw-task").count() == 1
    # Lines: one per item; a checklist's items made references are plain items
    # (the chip has its own box), as markdown writes them; replaced and put back.
    visual_rt(page, f"ed.commands.setTextSelection({{ from: {find}('one'), to: {find}('two') + 2 }})")
    assert visual_rt(page, "s.selectedBlock().lines") == ["- [ ] one", "- [ ] two"]
    md = "- [[task:aaaa1111]]\n- [[task:bbbb2222]]"
    visual_rt(page, "(window.visualRtPlaced = s.selectedBlock().replace(arg), 0)", md)
    assert visual_rt(page, "s.getText()").endswith("\n\n- [[task:aaaa1111]]\n- [[task:bbbb2222]]\n")
    assert visual_rt(page, "window.visualRtPlaced.text()") == md
    visual_rt(page, "(window.visualRtPlaced.replace('- [ ] one\\n- [ ] two'), 0)")
    assert visual_rt(page, "s.getText()") == text.replace(" now.", " [[task:abc12345]].")
    # One item of the checklist: the list cut around it, its lines kept.
    visual_rt(page, f"ed.commands.setTextSelection({find}('one') + 1)")
    visual_rt(page, "(s.selectedBlock().replace('- [[task:cccc3333]]'), 0)")
    assert visual_rt(page, "s.getText()").endswith("\n\n- [[task:cccc3333]]\n- [ ] two\n")


# Text that reads as markdown somewhere: typed into a block, at its
# start, after a soft and a hard break, in a list item, a heading and bold.
TRICKY = ["# not a heading", "###### six", "1. Mai", "1) x", "- x", "+ b", "* x", "> x", ">x", "---", "***",
          "___", "- - -", "===", "--", ": a definition", "&copy; &amp; &#32; &x", "&nbsp;x", "<b>x</b>",
          "<x and a > b", "<ab:cd>", "<!-- c -->", "<?x", "[x](y)", "[x]: /y",
          "[[Page]]", "[^1]", "$x$ and $y$", "$$", "a $5 and $6", "a_b_c and _x_ and __y__", "*x* and **y**",
          "a * b", "~~x~~ ~y~", "`x`", "\\", "\\*", "back\\slash", "![a](b)", "~~~", "```js", "x|y", "**", "_",
          "[", "]", "<", "&", "x #", "x ##", "C#"]

PLACES = {
    "start": "[{ type: 'paragraph', content: [T] }]",
    "after-soft": "[{ type: 'paragraph', content: [{ type: 'text', text: 'Lead' }, { type: 'softBreak' }, T] }]",
    "after-hard": "[{ type: 'paragraph', content: [{ type: 'text', text: 'Lead' }, { type: 'hardBreak' }, T] }]",
    "item": "[{ type: 'bulletList', content: [{ type: 'listItem', content: [{ type: 'paragraph', content: [T] }] }] }]",
    "heading": "[{ type: 'heading', attrs: { level: 2 }, content: [T] }]",
    "bold": "[{ type: 'paragraph', content: [{ type: 'text', text: 'a ' }, { ...T, marks: [{ type: 'bold' }] }, "
            "{ type: 'text', text: ' b' }] }]",
}

# Syntax split by marks: each piece alone reads as text, together as syntax.
SPLIT = {
    "link": "[{ type: 'text', text: '[' }, { type: 'text', text: 'a', marks: [{ type: 'italic' }] }, "
            "{ type: 'text', text: '](/x)' }]",
    "wikilink": "[{ type: 'text', text: '[[Page ' }, { type: 'text', text: 'x', marks: [{ type: 'bold' }] }, "
                "{ type: 'text', text: ']]' }]",
    "math": "[{ type: 'text', text: '$' }, { type: 'text', text: 'x', marks: [{ type: 'italic' }] }, "
            "{ type: 'text', text: '$' }]",
}

# The doc made of nodes (a JS expression), written and opened again: [its text, whether it reads the same].
WRITE_READ = """nodes => { const { s, doc } = window.visualRt, ed = s.editor;
  s.setText('x\\n');
  ed.view.dispatch(ed.state.tr.replaceWith(0, ed.state.doc.content.size, nodes.map(n => ed.schema.nodeFromJSON(n))));
  const was = doc(), out = s.getText();
  s.setText(out);
  return [out, doc() === was];
}"""


def test_any_text_is_written_so_it_reads_back_the_same(page, wiki):
    visual_rt_mount(page, wiki)
    wrong = []
    for text in TRICKY:
        for place, nodes in PLACES.items():
            js = nodes.replace("T", json.dumps({"type": "text", "text": text}))
            out, same = page.evaluate(f"([n]) => ({WRITE_READ})(n)", [page.evaluate(f"() => {js}")])
            if not same:
                wrong.append((place, text, out))
    for name, content in SPLIT.items():
        out, same = page.evaluate(f"([n]) => ({WRITE_READ})(n)", [page.evaluate(f"() => [{{ type: 'paragraph', content: {content} }}]")])
        if not same:
            wrong.append(("split", name, out))
    assert not wrong, "\n".join(map(repr, wrong))


def test_an_autolink_is_live_only_to_the_web_or_mail(page, wiki):
    visual_rt_mount(page, wiki)
    text = "See <javascript:alert(1)>, <https://example.org/a> and <mailto:a@b.org>.\n"
    visual_rt(page, "s.setText(arg)", text)
    links = page.locator(".zv-host a.zv-autolink")
    assert [links.nth(i).get_attribute("href") for i in range(3)] == [None, "https://example.org/a", "mailto:a@b.org"]
    assert visual_rt(page, "s.getText()") == text


def test_an_entity_shows_its_character_and_is_written_as_it_was(page, wiki):
    visual_rt_mount(page, wiki)
    text = "Copyright &copy; 2026, &nbsp;x, &#x41; and &unknown;.\n"
    visual_rt(page, "s.setText(arg)", text)
    assert page.locator(".zv-host .zv-raw-entity").all_text_contents() == ["©", " ", "A", "&unknown;"]
    visual_rt(page, "v.editWord(0)")
    assert visual_rt(page, "s.getText()") == text.replace("Copyright", "Wort")


def test_a_file_dropped_on_a_read_only_or_disabled_surface_is_not_uploaded(page, wiki):
    visual_rt_mount(page, wiki)
    posts = []
    page.on("request", lambda r: posts.append(r.url) if r.method == "POST" and "/api/upload" in r.url else None)
    visual_rt(page, "s.setText(arg)", "Some text.\n")
    drop = """(() => { const dt = new DataTransfer(); dt.items.add(new File(['x'], 'n.txt', { type: 'text/plain' }));
      const e = new DragEvent('drop', { dataTransfer: dt, bubbles: true, cancelable: true });
      ed.view.dom.dispatchEvent(e); return e.defaultPrevented; })()"""
    visual_rt(page, "s.setReadOnly(true)")
    assert visual_rt(page, drop) is True          # not opened by the browser either
    visual_rt(page, "(s.setReadOnly(false), s.disabled = true)")
    assert visual_rt(page, drop) is True
    page.wait_for_timeout(300)
    assert posts == []
    assert visual_rt(page, "s.getText()") == "Some text.\n"
    assert page.locator(".zv-host .zv-upload, .zv-host [data-upload]").count() == 0


def test_make_task_runs_side_by_side_and_their_undo_keep_the_list_tight(page, wiki):
    visual_rt_mount(page, wiki)
    text = "- [ ] a\n- [ ] b\n- [ ] c\n- [ ] d\n"
    visual_rt(page, "s.setText(arg)", text)
    find = """(arg => { let at = null; ed.state.doc.descendants((n, pos) => {
      if (at === null && n.isText && n.text === arg) at = pos; }); return at; })"""
    visual_rt(page, f"ed.commands.setTextSelection({find}('b') + 1)")
    visual_rt(page, "(window.rtB = s.selectedBlock().replace('- [[task:bbbb1111]]'), 0)")
    visual_rt(page, f"ed.commands.setTextSelection({find}('c') + 1)")
    visual_rt(page, "(window.rtC = s.selectedBlock().replace('- [[task:cccc1111]]'), 0)")
    assert visual_rt(page, "s.getText()") == "- [ ] a\n- [[task:bbbb1111]]\n- [[task:cccc1111]]\n- [ ] d\n"
    visual_rt(page, "(window.rtC.replace('- [ ] c'), 0)")
    assert visual_rt(page, "s.getText()") == "- [ ] a\n- [[task:bbbb1111]]\n- [ ] c\n- [ ] d\n"
    visual_rt(page, "(window.rtB.replace('- [ ] b'), 0)")
    assert visual_rt(page, "s.getText()") == text


def test_make_task_from_a_caret_in_a_paragraph_of_lines_takes_its_line(page, wiki):
    visual_rt_mount(page, wiki)
    for text, word, line, want in [
            ("Lead line\nCall Bob\nlast\n", "Call", "Call Bob", "Lead line\n[[task:abcd1234]]\nlast\n"),
            ("- [ ] Call Bob\nmore\n", "Call", "- [ ] Call Bob", "- [[task:abcd1234]]\nmore\n")]:
        visual_rt(page, "s.setText(arg)", text)
        visual_rt(page, """(arg => { let at = null; ed.state.doc.descendants((n, pos) => {
          if (at === null && n.isText && n.text.includes(arg)) at = pos + n.text.indexOf(arg) + 1; });
          ed.commands.setTextSelection(at); })(arg)""", word)
        assert visual_rt(page, "s.selectedBlock().lines") == [line]
        ref = "- [[task:abcd1234]]" if line.startswith("-") else "[[task:abcd1234]]"
        visual_rt(page, "(window.rtL = s.selectedBlock().replace(arg), 0)", ref)
        assert visual_rt(page, "s.getText()") == want
        assert visual_rt(page, "window.rtL.text()") == ref
        visual_rt(page, "(window.rtL.replace(arg), 0)", line)
        assert visual_rt(page, "s.getText()") == text


def test_make_task_in_a_table_cell_of_lines_keeps_the_row_on_one_line(page, wiki):
    """The line put back is read with a soft break, which the table's
    writer makes a <br> as it does a hard one: the row stays one line."""
    visual_rt_mount(page, wiki)
    visual_rt(page, "s.setText(arg)", "| Head |\n| --- |\n| LeadCall Bob |\n")
    at = """(arg => { let at = null; ed.state.doc.descendants((n, pos) => {
      if (at === null && n.isText && n.text.includes(arg)) at = pos + n.text.indexOf(arg); }); return at; })"""
    visual_rt(page, f"(ed.commands.setTextSelection({at}('Call')), ed.commands.setHardBreak())")   # Shift+Enter
    text = visual_rt(page, "s.getText()")
    assert text == "| Head |\n| --- |\n| Lead<br>Call Bob |\n"
    visual_rt(page, f"ed.commands.setTextSelection({at}('Bob'))")
    assert visual_rt(page, "s.selectedBlock().lines") == ["Call Bob"]
    visual_rt(page, "(window.rtL = s.selectedBlock().replace('[[task:abcd1234]]'), 0)")
    assert visual_rt(page, "s.getText()") == "| Head |\n| --- |\n| Lead<br>[[task:abcd1234]] |\n"
    assert visual_rt(page, "window.rtL.text()") == "[[task:abcd1234]]"
    visual_rt(page, "(window.rtL.replace('Call Bob'), 0)")
    assert visual_rt(page, "s.getText()") == text
    # Both lines selected: one task, in the line's place.
    visual_rt(page, f"ed.commands.setTextSelection({{ from: {at}('Lead'), to: {at}('Bob') + 3 }})")
    assert visual_rt(page, "s.selectedBlock().lines") == ["Lead Call Bob"]
    visual_rt(page, "(window.rtL = s.selectedBlock().replace('[[task:aaaa1111]]'), 0)")
    assert visual_rt(page, "s.getText()") == "| Head |\n| --- |\n| [[task:aaaa1111]] |\n"


def test_a_changed_lazy_line_keeps_its_indent_only_where_its_item_stays(page, wiki):
    visual_rt_mount(page, wiki)
    keep = "(async ([raw, md]) => (await import('/public/js/visual/blocks.js')).keepLines(raw, md))"
    run = lambda raw, md: page.evaluate(keep, [raw, md])
    assert run("- [[task:aaaa1111]]\nPlain line", "- [[task:aaaa1111]]\n  [[task:bbbb1111]]") \
        == "- [[task:aaaa1111]]\n[[task:bbbb1111]]"
    # The item moved a level in (sunk) in the same edit: the line stays in it.
    assert run("- a\n- ## b\n  text", "- a\n  - ## b\n    textX") == "- a\n  - ## b\n    textX"
    # After code moved into the item: not taken out of it.
    assert run("- a\n  ```\n  x\n  ```\ntext", "- a\n  ```\n  x\n  ```\n  textX").endswith("\n  textX")
