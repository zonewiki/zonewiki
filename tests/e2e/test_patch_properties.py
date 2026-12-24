"""Another editor's change patched into an open editor, as properties over
seeded random cases (docs/spec/editor.md, What holds when a change lands).

Each case is an old text, a new text made from it by one to four edits
(whole lines or within a line; for the visual editor whole blocks or
within one), a selection, and a few characters the user typed just
before. It runs through the markdown surface's applyText (replaceChangedLines)
and the visual surface's, a batch of cases per evaluate. A failing case is
cut down (edits, lines, the typing dropped while it still fails) and shown
with its seed.

Markdown: the field holds the new text; a selection end in a line the
change kept (by changedLineRuns, checked here to be a shortest line script)
is at the same column of that line, one in a changed run placed by the
run's old text against its new one (common start, common end, the end of
the new middle between); a backward selection stays backward; the focus
stays; the line being read (the caret's where it is in view, else the
first line in view) stays where it was on the screen where the change kept
it and the field can scroll that far, and the scroll doesn't move where no
line is in view. Undo is the field's own (ownUndo): a
change of the user's own (applyText unmarked) is one step, then the typing
before it, two redos put both back; another user's (marked) is none: one
undo takes the typing back where it still stands (at its place where the
change kept its lines), else nothing, and never anything of theirs.
Visual (paragraphs, headings, lists, tasks, a fence, a table): getText is
the new text; a selection in a block some shortest block script keeps is
in that block at the same offsets; the blocks tinted as the other's are
as many as a shortest script puts in; one undo takes back the typing
before the patch, never the patch, and a second does nothing more; the
text it holds already changes no node of the page.
"""

import random

import pytest

# Lines that repeat, so a text's runs repeat and move.
PATCH_LINES = ["a", "b", "a b", "## H", "- x", "- [ ] t", "", "c"]
PATCH_WORDS = ["zz", "q", " ", "\u00e9"]

# Blocks of the visual editor: (prefix, text); a list is never selected.
PATCH_BLOCKS = [("", "Alpha beta."), ("", "Gamma."), ("## ", "Delta"), ("# ", "Eps"),
                ("- ", "one\n- two"), ("- ", "one"), ("- ", "[ ] task"), ("- ", "[x] done task"),
                ("- ", "one\n  - inner"), ("```\n", "x = 1\n```"), ("| a | b |\n", "|---|---|\n| 1 | 2 |")]
# The blocks a selection or an edit within goes into: text of their own.
PATCH_TEXTUAL = ("", "## ", "# ")


def patch_open(page, wiki):
    """A page to run the cases in."""
    wiki.write("main/scratch", "# Scratch\n\nNothing here.\n")
    page.goto("/edit/main/scratch")   # where the formatting bar is, whose drawings the toolbar takes


# ── Cases ─────────────────────────────────────────────────────────────────────
# A case keeps its places as fractions (of the lines, of a line, of the text),
# so dropping a line or an edit while cutting it down leaves it valid.

def patch_edit(rng, kinds):
    where = rng.choice([0.0, 0.5, 1.0, rng.random(), rng.random()])
    return {"kind": rng.choice(kinds), "at": where, "col": rng.random(),
            "n": rng.choice([1, 1, 2]), "pick": rng.randrange(1000)}


def patch_md_case(rng):
    lines = [rng.choice(PATCH_LINES) for _ in range(rng.choice([0, 1, 2, 3, 5, 8, 12]))]
    if lines and rng.random() < 0.6:
        lines.append("")   # a trailing line break
    return {"lines": lines,
            "edits": [patch_edit(rng, ["insert", "delete", "change", "within", "within"]) for _ in range(rng.randint(1, 4))],
            "sel": sorted([rng.random(), rng.random()]) if rng.random() < 0.5 else [rng.random()] * 2,
            "backward": rng.random() < 0.3,
            "typed": [rng.random(), rng.randint(1, 3)] if rng.random() < 0.7 else None,
            "scroll": rng.random()}


def patch_index(f, n):
    return min(n, int(f * (n + 1)))


def patch_apply_md(lines, edit):
    """One edit to a list of lines (the text split at its line breaks)."""
    lines = list(lines)
    i = patch_index(edit["at"], len(lines))
    pick = edit["pick"]
    if edit["kind"] == "insert":
        lines[i:i] = [PATCH_LINES[(pick + k) % len(PATCH_LINES)] for k in range(edit["n"])]
    elif i == len(lines):
        return lines
    elif edit["kind"] == "delete":
        del lines[i:i + edit["n"]]
    elif edit["kind"] == "change":
        lines[i] = PATCH_LINES[pick % len(PATCH_LINES)]
    else:
        line = lines[i]
        c = patch_index(edit["col"], len(line))
        if pick % 2 and line:
            c = min(c, len(line) - 1)
            lines[i] = line[:c] + line[c + 1:]
        else:
            lines[i] = line[:c] + PATCH_WORDS[pick % len(PATCH_WORDS)] + line[c:]
    return lines


def patch_md_concrete(case):
    """The case as texts and offsets: old0 (before the typing), old, new,
    the typing (at p, ins), the selection (a, b, its direction dir) and the
    scroll's fraction."""
    text = "\n".join(case["lines"])
    p, ins = 0, ""
    if case["typed"] and text:
        p = patch_index(case["typed"][0], len(text) - 1)
        ins = text[p:p + case["typed"][1]]
    old0, mode = text[:p] + text[p + len(ins):], case.get("mode", "type")
    # The text the change lands on: after my typing or deletion, or, for a
    # redo, after the typing was undone.
    old = old0 if mode == "redo" else text
    lines, origins = old.split("\n"), list(range(old.count("\n") + 1))
    for e in case["edits"]:
        lines, origins = patch_apply_md(lines, e), patch_origins(lines, origins, e)
    new = "\n".join(lines)
    a, b = (patch_index(f, len(old)) for f in case["sel"])
    return {"old0": old0, "start": text[:p] + ins + text[p:] if mode == "delete" else old0, "mode": mode,
            "p": p, "ins": ins, "old": old, "new": new, "origins": origins,
            "a": a, "b": b, "dir": "backward" if case.get("backward") and a < b else "forward",
            "scroll": case["scroll"], "marked": case.get("marked", False)}


def patch_origins(lines, origins, edit):
    """Which line of the change's old text each line is, after edit (as
    patch_apply_md makes it), or None for a line put in or rewritten."""
    origins = list(origins)
    i = patch_index(edit["at"], len(lines))
    if edit["kind"] == "insert":
        origins[i:i] = [None] * edit["n"]
    elif i == len(lines):
        pass
    elif edit["kind"] == "delete":
        del origins[i:i + edit["n"]]
    elif patch_apply_md(lines, edit)[i] != lines[i]:
        origins[i] = None
    return origins


def patch_shrinks(case, lines_key):
    """Smaller cases: one edit, one line, the typing or the selection's
    width dropped."""
    for i in range(len(case["edits"])):
        yield {**case, "edits": case["edits"][:i] + case["edits"][i + 1:]}
    for i in range(len(case[lines_key])):
        yield {**case, lines_key: case[lines_key][:i] + case[lines_key][i + 1:]}
    if case.get("typed"):
        yield {**case, "typed": None}
    if case["sel"][0] != case["sel"][1]:
        yield {**case, "sel": [case["sel"][0]] * 2}
    if case.get("backward"):
        yield {**case, "backward": False}


def patch_shrink(case, fails, lines_key):
    """The case cut down while it still fails (fails(case): its problem, or None)."""
    problem = fails(case)
    progress = True
    while progress:
        progress = False
        for smaller in patch_shrinks(case, lines_key):
            p = fails(smaller)
            if p:
                case, problem, progress = smaller, p, True
                break
    return case, problem


# ── Markdown ──────────────────────────────────────────────────────────────────

PATCH_MD_RUN = """async cases => {
    const { markdownSurface } = await import('/public/js/surface-markdown.js');
    const { changedLineRuns } = await import('/public/js/linediff.js');
    const { textCoords } = await import('/public/js/completion.js');
    const { lineStarts, offsetMap } = await import('/public/js/linediff.js');
    // The line being read: the caret's in view, else the first in view;
    // its top in the window.
    const yOf = (t, at) => t.getBoundingClientRect().top - t.scrollTop + textCoords(t, [at])[0].top;
    const readAt = t => {
        const top = t.getBoundingClientRect().top + t.clientTop, bottom = top + t.clientHeight;
        const head = t.selectionDirection === 'backward' ? t.selectionStart : t.selectionEnd;
        const lineH = textCoords(t, [head])[0].height;
        if (yOf(t, head) >= top && yOf(t, head) + lineH <= bottom) return head;
        return lineStarts(t.value).find(s => yOf(t, s) >= top) ?? null;
    };
    return cases.map(c => {
        const t = document.createElement('textarea');
        t.rows = 4;
        t.style.width = '20em';
        document.body.prepend(t);
        const s = markdownSurface(t, { ownUndo: true });
        s.setText(c.start);
        s.focus();
        if (c.ins && c.mode === 'delete') {
            t.setSelectionRange(c.p, c.p + c.ins.length);
            document.execCommand('delete');
        } else if (c.ins) {
            t.setSelectionRange(c.p, c.p);
            document.execCommand('insertText', false, c.ins);
            if (c.mode === 'redo') document.execCommand('undo');
        }
        const typed = t.value;
        t.setSelectionRange(c.a, c.b, c.dir);
        t.scrollTop = Math.round(c.scroll * (t.scrollHeight - t.clientHeight));
        const read = readAt(t);
        const r = { typed, scroll0: t.scrollTop, runs: changedLineRuns(c.old, c.new), read,
                    readY: read === null ? null : yOf(t, read) };
        s.applyText(c.new, { marked: !!c.marked });
        if (read !== null) r.readY2 = yOf(t, offsetMap(c.old, c.new)(read));
        Object.assign(r, { text: t.value, a: t.selectionStart, b: t.selectionEnd, dir: t.selectionDirection,
                           focused: document.activeElement === t, scroll: t.scrollTop,
                           maxScroll: t.scrollHeight - t.clientHeight });
        if (c.mode === 'redo') {
            t.dispatchEvent(new InputEvent('beforeinput', { inputType: 'historyRedo', cancelable: true }));
            r.redo1 = t.value;
            t.remove();
            return r;
        }
        // The field's own undo, as the menu's Undo asks it.
        const undo = () => t.dispatchEvent(new InputEvent('beforeinput', { inputType: 'historyUndo', cancelable: true }));
        undo();
        r.undo1 = t.value;
        undo();
        r.undo2 = t.value;
        t.dispatchEvent(new InputEvent('beforeinput', { inputType: 'historyRedo', cancelable: true }));
        t.dispatchEvent(new InputEvent('beforeinput', { inputType: 'historyRedo', cancelable: true }));
        r.redo2 = t.value;
        t.remove();
        return r;
    });
}"""


def patch_starts(text):
    starts = [0]
    for i, ch in enumerate(text):
        if ch == "\n":
            starts.append(i + 1)
    return starts


def patch_lcs(a, b):
    row = [0] * (len(b) + 1)
    for x in a:
        prev = 0
        for j, y in enumerate(b):
            cur = row[j + 1]
            row[j + 1] = prev + 1 if x == y else max(row[j + 1], row[j])
            prev = cur
    return row[-1]


def patch_line_map(old, new, runs):
    """From the runs (with their old lines): each old line's place, the new
    line it is kept as, or the run of new lines that replaced it ((from, to)).
    Checks the runs make a shortest line script of old to new."""
    a, b = old.split("\n"), new.split("\n")
    place, i, j, kept = {}, 0, 0, 0
    for r in [*runs, {"from": len(b), "to": len(b), "oldFrom": len(a), "oldTo": len(a)}]:
        assert r["from"] - j == r["oldFrom"] - i >= 0, f"runs out of step: {runs}"
        for k in range(r["from"] - j):
            assert a[i + k] == b[j + k], f"a kept line differs: {runs}"
            place[i + k] = j + k
        kept += r["from"] - j
        for k in range(r["oldFrom"], r["oldTo"]):
            place[k] = (r["from"], r["to"])
        i, j = r["oldTo"], r["to"]
    assert kept == patch_lcs(a, b), f"not a shortest line script: {runs}"
    return place


def patch_span(starts, text, first, end):
    """Lines first to end (not included) of text: (from, to) offsets, the
    last line's break not in it; for no lines, where they would start."""
    at = starts[first] if first < len(starts) else len(text)
    if first == end:
        return at, at
    return at, (starts[end] - 1 if end < len(starts) else len(text))


def patch_md_where(c, runs, pos):
    """Where an old offset goes: in a line the change kept, the same column
    of that line; in lines it changed, by the old lines' text against the new
    ones' (the run's): in their common start the same offset, in their common
    end the same distance from the end, between at the end of the new middle."""
    old, new = c["old"], c["new"]
    so, sn = patch_starts(old), patch_starts(new)
    line = max(k for k, s in enumerate(so) if s <= pos)
    to = patch_line_map(old, new, runs)[line]
    if isinstance(to, int):
        return sn[to] + pos - so[line]
    run = next(r for r in runs if r["oldFrom"] <= line < r["oldTo"])
    of, ot = patch_span(so, old, run["oldFrom"], run["oldTo"])
    nf, nt = patch_span(sn, new, run["from"], run["to"])
    was, now, k = old[of:ot], new[nf:nt], pos - of
    head = 0
    while head < min(len(was), len(now)) and was[head] == now[head]:
        head += 1
    tail = 0
    while tail < min(len(was), len(now)) - head and was[-1 - tail] == now[-1 - tail]:
        tail += 1
    if k < head:
        return nf + k
    if k >= len(was) - tail:
        return nt - (len(was) - k)
    return nt - tail


def patch_md_problem(c, r):
    """What the patch got wrong in case c (its result r), or None."""
    if r["typed"] != c["old"]:
        return f"the typing gave {r['typed']!r}"
    if r["text"] != c["new"]:
        return f"the field holds {r['text']!r}"
    for name, end in (("selection start", "a"), ("selection end", "b")):
        want = patch_md_where(c, r["runs"], c[end])
        if r[end] != want:
            return f"the {name} at {c[end]} went to {r[end]}, not {want}"
    if r["a"] < r["b"] and r["dir"] != c["dir"]:
        return f"the {c['dir']} selection came back {r['dir']}"
    if not r["focused"]:
        return "the field lost the focus"
    read = r["read"]
    if read is not None and r["scroll"] not in (0, r["maxScroll"]):
        line = max(k for k, s in enumerate(patch_starts(c["old"])) if s <= read)
        if isinstance(patch_line_map(c["old"], c["new"], r["runs"])[line], int) and abs(r["readY2"] - r["readY"]) > 1:
            return f"the line read (at {read}) moved from y {r['readY']} to {r['readY2']}"
    elif read is None and r["scroll"] != min(r["scroll0"], r["maxScroll"]):
        return f"the scroll moved from {r['scroll0']} to {r['scroll']}"
    if c.get("marked"):
        return patch_md_marked_problem(c, r)
    steps = ([c["old"]] if c["new"] != c["old"] else []) + ([c["old0"]] if c["ins"] else [])
    want1 = steps[0] if steps else c["new"]
    want2 = steps[1] if len(steps) > 1 else want1
    if r["undo1"] != want1:
        return f"one undo gave {r['undo1']!r}, not {want1!r}"
    if r["undo2"] != want2:
        return f"a second undo gave {r['undo2']!r}, not {want2!r}"
    if r["redo2"] != c["new"]:
        return f"two redos gave {r['redo2']!r}, not {c['new']!r}"
    return None


def patch_md_marked_problem(c, r):
    """Their change (applyText marked): an undo (or a redo) takes back (puts
    back) exactly my typing or deletion where it really is, in the lines
    the change left as they were (by which line each is, not by text), or
    does nothing; never other text, never an equal text elsewhere. A second
    undo has nothing left; redo puts back what undo took."""
    new, ins, mode = c["new"], c["ins"], c["mode"]
    so, sn = patch_starts(c["old"]), patch_starts(new)
    line_of = lambda pos: max(k for k, at in enumerate(so) if at <= pos)
    first = line_of(c["p"])
    last = line_of(c["p"] + len(ins)) if mode == "type" else first
    outs = {new}
    if new == c["old"]:
        # Nothing landed (the edits undid each other): a plain undo or redo.
        outs = {c["old0"] if mode == "type" else c["start"] if mode == "delete" else c["old0"][:c["p"]] + ins + c["old0"][c["p"]:]}
    elif ins:
        def exact(j):
            q = sn[j] + c["p"] - so[first]
            return new[:q] + new[q + len(ins):] if mode == "type" else new[:q] + ins + new[q:]
        mine = list(range(first, last + 1))
        j = c["origins"].index(first) if first in c["origins"] else None
        if j is not None and c["origins"][j:j + len(mine)] == mine:
            outs.add(exact(j))
        else:
            # The change rewrote my lines, some maybe to the same text: where
            # a shortest line script keeps them all the same, the text can't
            # tell, so there too.
            place = patch_line_map(c["old"], new, r["runs"])
            kept = [place[k] for k in mine]
            if all(isinstance(k, int) for k in kept) and kept == list(range(kept[0], kept[0] + len(kept))):
                outs.add(exact(kept[0]))
    got = r["redo1"] if mode == "redo" else r["undo1"]
    if got not in outs:
        return f"one {'redo' if mode == 'redo' else 'undo'} gave {got!r}, not one of {sorted(outs)!r}"
    if mode == "redo":
        return None
    if r["undo2"] != got:
        return f"a second undo gave {r['undo2']!r}, not {got!r}"
    if r["redo2"] != new:
        return f"two redos gave {r['redo2']!r}, not {new!r}"
    return None


def patch_md_check(page, seed, count, marked=False):
    rng = random.Random(seed)
    cases = [{**patch_md_case(rng), "marked": marked} for _ in range(count)]
    if marked:
        # Mine under their change: typing, a deletion, or typing undone
        # and redone over it.
        cases = [{**case, "mode": rng.choice(["type", "type", "delete", "redo"])} for case in cases]
    results = page.evaluate(PATCH_MD_RUN, [patch_md_concrete(c) for c in cases])

    def fails(case):
        c = patch_md_concrete(case)
        return patch_md_problem(c, page.evaluate(PATCH_MD_RUN, [c])[0])

    for n, (case, r) in enumerate(zip(cases, results)):
        if patch_md_problem(patch_md_concrete(case), r):
            small, problem = patch_shrink(case, fails, "lines")
            pytest.fail(f"seed {seed}, case {n}: {problem}\nsmallest: {patch_md_concrete(small)!r}\n"
                        f"case: {small!r}", pytrace=False)


@pytest.mark.parametrize("seed", range(12))
def test_the_markdown_patch_keeps_text_caret_undo_focus_and_scroll(page, wiki, seed):
    patch_open(page, wiki)
    patch_md_check(page, seed, 150)


# The same change as another user's (marked): undo takes back only the
# typing before it (docs/spec/editor.md, Undo).
@pytest.mark.parametrize("seed", range(8))
def test_the_markdown_patch_of_theirs_leaves_only_my_typing_to_undo(page, wiki, seed):
    patch_open(page, wiki)
    patch_md_check(page, seed, 150, marked=True)


# Typing that ends in a line break at the end of a textarea, then a
# patch: one undo takes the patch back, a second the typing. Chromium's own
# undo couldn't (the typing no longer undid, or only part of it); the
# field's own history can.
@pytest.mark.parametrize("old0,ins,new", [("", "\n", "x"), ("c", "\n\n", "c\n"), ("", "b\n\n", "b\n")])
def test_line_breaks_typed_at_the_end_undo_after_a_patch(page, wiki, old0, ins, new):
    patch_open(page, wiki)
    c = {"old0": old0, "start": old0, "mode": "type", "p": len(old0), "ins": ins, "old": old0 + ins, "new": new, "a": 0, "b": 0, "scroll": 0}
    r = page.evaluate(PATCH_MD_RUN, [c])[0]
    assert [r["undo1"], r["undo2"]] == [c["old"], old0], r


# ── Visual ────────────────────────────────────────────────────────────────────

def patch_visual_case(rng):
    blocks = [rng.randrange(len(PATCH_BLOCKS)) for _ in range(rng.choice([0, 1, 2, 3, 5, 7]))]
    return {"blocks": blocks,
            "edits": [patch_edit(rng, ["insert", "delete", "change", "within"]) for _ in range(rng.randint(1, 4))],
            "sel": sorted([rng.random(), rng.random()]) if rng.random() < 0.5 else [rng.random()] * 2,
            "pick": rng.random(), "typed": rng.random() < 0.7, "trail": rng.random() < 0.5}


def patch_no_adjacent_lists(blocks):
    """Two lists one after the other are one list: the second goes."""
    out = []
    for b in blocks:
        if not (out and b[0] == "- " and out[-1][0] == "- "):
            out.append(b)
    return out


def patch_apply_visual(blocks, edit, keep):
    """One edit to a list of blocks, never block keep (an index, or None);
    answers the blocks and keep's index now."""
    blocks = list(blocks)
    i = patch_index(edit["at"], len(blocks))
    pick = PATCH_BLOCKS[edit["pick"] % len(PATCH_BLOCKS)]
    if edit["kind"] == "insert":
        blocks[i:i] = [pick] * edit["n"]
        return blocks, (keep + edit["n"] if keep is not None and keep >= i else keep)
    if i == len(blocks) or i == keep:
        return blocks, keep
    if edit["kind"] == "delete":
        del blocks[i]
        return blocks, (keep - 1 if keep is not None and keep > i else keep)
    if edit["kind"] == "change":
        blocks[i] = pick
    elif blocks[i][0] in ("```\n", "| a | b |\n"):
        return blocks, keep   # a fence or a table taken apart would be another kind of edit
    else:
        prefix, text = blocks[i]
        words = text.split(" ")
        if edit["pick"] % 2 and len(words) > 1:
            del words[patch_index(edit["col"], len(words) - 1)]
        else:
            words.insert(patch_index(edit["col"], len(words)), "q")
        blocks[i] = (prefix, " ".join(words))
    return blocks, keep


def patch_visual_concrete(case):
    """The case as texts: old0 (before the typing), old, new; the selected
    block (sel: its index in old, nsel in new, from and to in its text) or
    none. The selected block holds a Z, typed (at typed) or there before,
    which makes it the only one of its text."""
    blocks = patch_no_adjacent_lists([PATCH_BLOCKS[k] for k in case["blocks"]])
    textual = [k for k, b in enumerate(blocks) if b[0] in PATCH_TEXTUAL]
    sel = textual[patch_index(case["pick"], len(textual) - 1)] if textual else None
    old0_blocks, typed_at = list(blocks), None
    if sel is not None:
        prefix, text = blocks[sel]
        at = patch_index(case["sel"][0], len(text))
        blocks[sel] = (prefix, text[:at] + "Z" + text[at:])
        if case["typed"]:
            typed_at = at
        else:
            old0_blocks = list(blocks)
    new, nsel = blocks, sel
    for e in case["edits"]:
        new, nsel = patch_apply_visual(new, e, nsel)
    new = patch_no_adjacent_lists(new)
    if sel is not None:   # a list next to it may have gone
        nsel = next(k for k, b in enumerate(new) if b == blocks[sel])
    join = lambda bs: "\n\n".join(p + t for p, t in bs) + ("\n" if case["trail"] and bs else "")
    c = {"old0": join(old0_blocks), "old": join(blocks), "new": join(new), "sel": sel, "nsel": nsel,
         "typed": typed_at, "from": 0, "to": 0}
    if sel is not None:
        n = len(blocks[sel][1])
        c["from"], c["to"] = (patch_index(f, n) for f in case["sel"])
    return c


PATCH_VISUAL_RUN = """async cases => {
    window.patchVisual ||= await (async () => {
        const { visualSurface } = await import('/public/js/visual/surface.js');
        const host = document.createElement('div');
        host.className = 'zv-host page-content';
        document.body.prepend(host);
        return visualSurface(host, { embedKinds: [] });
    })();
    const s = window.patchVisual, ed = s.editor;
    // The start of top-level node k's text.
    const textAt = k => {
        let at = null;
        ed.state.doc.forEach((node, pos, i) => { if (i === k) at = pos + 1; });
        return at;
    };
    return cases.map(c => {
        const r = {};
        s.setText(c.old0);
        r.shown0 = s.getText();
        if (c.sel !== null) {
            const at = textAt(c.sel);
            s.focus();
            if (c.typed !== null) ed.view.dispatch(ed.state.tr.insertText('Z', at + c.typed));
            ed.commands.setTextSelection({ from: at + c.from, to: at + c.to });
        }
        r.typed = s.getText();
        const dom0 = [...ed.view.dom.children];
        try { s.applyText(c.new, { marked: true }); } catch (e) { r.error = String(e); return r; }
        r.text = s.getText();
        r.fresh = ed.view.dom.querySelectorAll('.zv-fresh').length;
        r.sameDom = dom0.length === ed.view.dom.children.length && dom0.every((n, i) => n === ed.view.dom.children[i]);
        if (c.nsel !== null) {
            const { from, to } = ed.state.selection, at = textAt(c.nsel);
            r.sel = [from - at, to - at];
        }
        ed.commands.undo();
        r.undo1 = s.getText();
        ed.commands.undo();
        r.undo2 = s.getText();
        return r;
    });
}"""


def patch_blocks(text):
    return text.rstrip("\n").split("\n\n") if text.strip("\n") else []


def patch_kept_block(c):
    """Whether a shortest block script of old to new keeps the selected
    block (it holds the only Z: kept, it pairs with Z's block in new)."""
    old, new = patch_blocks(c["old"]), patch_blocks(c["new"])
    s, n = c["sel"], c["nsel"]
    return patch_lcs(old[:s], new[:n]) + 1 + patch_lcs(old[s + 1:], new[n + 1:]) == patch_lcs(old, new)


def patch_visual_problem(c, r):
    if r["shown0"] != c["old0"]:
        return f"the visual editor shows {c['old0']!r} as {r['shown0']!r}"
    if r["typed"] != c["old"]:
        return f"the typing gave {r['typed']!r}"
    if "error" in r:
        return f"applyText threw {r['error']}"
    if r["text"] != c["new"]:
        return f"getText is {r['text']!r}"
    if c["nsel"] is not None and patch_kept_block(c) and r["sel"] != [c["from"], c["to"]]:
        return f"the selection {[c['from'], c['to']]} in its block went to {r['sel']}"
    fresh = len(patch_blocks(c["new"])) - patch_lcs(patch_blocks(c["old"]), patch_blocks(c["new"]))
    if r["fresh"] != fresh:
        return f"{r['fresh']} blocks tinted as the other's, not the {fresh} a shortest block script puts in"
    if c["new"] == c["old"] and not r["sameDom"]:
        return "the text it held already changed the page's nodes"
    # Undo takes back only the typing (its Z, the only one), never the patch.
    want1 = want2 = c["new"].replace("Z", "", 1) if c["old0"] != c["old"] else c["new"]
    if r["undo1"] != want1:
        return f"one undo gave {r['undo1']!r}, not {want1!r}"
    if r["undo2"] != want2:
        return f"a second undo gave {r['undo2']!r}, not {want2!r}"
    return None


def patch_visual_check(page, seed, count):
    rng = random.Random(seed)
    cases = [patch_visual_case(rng) for _ in range(count)]
    results = page.evaluate(PATCH_VISUAL_RUN, [patch_visual_concrete(c) for c in cases])

    def fails(case):
        c = patch_visual_concrete(case)
        return patch_visual_problem(c, page.evaluate(PATCH_VISUAL_RUN, [c])[0])

    for n, (case, r) in enumerate(zip(cases, results)):
        if patch_visual_problem(patch_visual_concrete(case), r):
            small, problem = patch_shrink(case, fails, "blocks")
            pytest.fail(f"seed {seed}, case {n}: {problem}\nsmallest: {patch_visual_concrete(small)!r}\n"
                        f"case: {small!r}", pytrace=False)


@pytest.mark.parametrize("seed", range(3))
def test_the_visual_patch_keeps_text_selection_and_undo(page, wiki, seed):
    patch_open(page, wiki)
    patch_visual_check(page, seed, 80)


# A block put in above that equals one further down: a match of each new
# block to the first equal old one after the last kept would give it that
# one's place and replace the blocks between, though the change kept them,
# the selection in them moved out (and tinted as another's). The blocks'
# shortest diff keeps them.
def test_the_visual_patch_keeps_a_block_put_in_above_that_equals_a_later_one(page, wiki):
    patch_open(page, wiki)
    c = {"old0": "# EZps\n\n## Delta\n", "old": "# EZps\n\n## Delta\n", "new": "## Delta\n\n# EZps\n\n## Delta\n",
         "sel": 0, "nsel": 1, "typed": None, "from": 1, "to": 1}
    r = page.evaluate(PATCH_VISUAL_RUN, [c])[0]
    assert r["sel"] == [1, 1], r


# A page past the block diff's edit limit (400): 1000 blocks, every second
# changed. The blocks the change kept stay, with the selection in one, and
# only the changed ones are tinted (not the whole middle of the page).
def test_the_visual_patch_past_the_diff_limit_keeps_the_blocks_it_kept(page, wiki):
    patch_open(page, wiki)
    old = "\n\n".join(f"P{i}." for i in range(1000))
    new = "\n\n".join(f"P{i}." if i % 2 else f"Q{i}." for i in range(1000))
    c = {"old0": old, "old": old, "new": new, "sel": 501, "nsel": 501, "typed": None, "from": 1, "to": 2}
    r = page.evaluate(PATCH_VISUAL_RUN, [c])[0]
    assert (r["text"] == new, r["sel"], r["fresh"]) == (True, [1, 2], 500)


# Of two equally short block scripts, the one that keeps the block holding
# the selection: Zeta moved below Alpha keeps Zeta, Alpha put in again.
def test_the_visual_patch_keeps_the_selected_block_of_equally_short_scripts(page, wiki):
    patch_open(page, wiki)
    c = {"old0": "Zeta.\n\nAlpha.", "old": "Zeta.\n\nAlpha.", "new": "Alpha.\n\nZeta.", "sel": 0, "nsel": 1,
         "typed": None, "from": 2, "to": 2}
    r = page.evaluate(PATCH_VISUAL_RUN, [c])[0]
    assert (r["sel"], r["fresh"]) == ([2, 2], 1), r


# Its own text again after typing (a merge that met nothing new): no undo
# step (renumbering the typed block would be one of no text, the first undo
# seeming to do nothing) and no node of the page changed.
def test_the_visual_patch_of_its_own_text_is_no_undo_step(page, wiki):
    patch_open(page, wiki)
    c = {"old0": "Alpha beta.", "old": "AlphZa beta.", "new": "AlphZa beta.", "sel": 0, "nsel": 0, "typed": 4,
         "from": 5, "to": 5}
    r = page.evaluate(PATCH_VISUAL_RUN, [c])[0]
    assert r["undo1"] == c["old0"] and r["sameDom"], r

