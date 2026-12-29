import { composing, continueList, localDate, pasteUrlAsLink } from './util.js';
import { linkAutocomplete } from './completion.js';
import { taskCheckboxOffsets, toggleCheckboxText } from './mdtext.js';
import { showNotice } from './taskutil.js';
import { uploadFile, uploadMarkdown } from './uploads.js';
import { escapeLabel } from './textescape.js';
import { scrollHint } from './scrollhint.js';

// Ctrl+Shift+X, or a click on a checkbox of the preview, ticks an item in the
// textarea, at its mark (`at`; the preview's as the server said), and
// records when as the page view does (toggleCheckboxText: a `<!--d:…-->`
// stamp ticked, taken out unticked). Through execCommand over the line's
// rest from the mark, so it lands on the undo stack and fires `input`
// (preview, unsaved dot, auto-save) like any other edit. A read-only field
// keeps its text. Answers how much longer the text got (a later mark moves by
// it).
export function toggleCheckboxInTextarea(textarea, at) {
  const old = textarea.value;
  if (textarea.readOnly || at === undefined || !' xX'.includes(old[at] || '!')) return 0;
  const text = toggleCheckboxText(old, at);
  const end = old.indexOf('\n', at) < 0 ? old.length : old.indexOf('\n', at);
  const delta = text.length - old.length;
  const { selectionStart, selectionEnd, scrollTop } = textarea;
  const shift = pos => (pos <= at ? pos : pos >= end ? pos + delta : Math.min(pos, end + delta));
  textarea.focus({ preventScroll: true });
  textarea.setSelectionRange(at, end);
  document.execCommand('insertText', false, text.slice(at, end + delta));
  if (textarea.value !== text) textarea.value = text;
  textarea.setSelectionRange(shift(selectionStart), shift(selectionEnd));
  textarea.scrollTop = scrollTop;
  return delta;
}

// ── Markdown textarea ─────────────────────────────────────────────────────────
// What makes a textarea Zonewiki's markdown editor, shared by the page editor
// (js/editor.js) and the task app's task notes (tasks.js): page and task
// completion, the formatting bar and its shortcuts, snippets, list
// continuation, file paste/drop/attach, URL paste. Every change goes through
// execCommand('insertText'), so Ctrl+Z undoes it in one step and the input
// event follows as for typing; uploads too (putText), which call onChange as
// well.
//
// opts: bar (the formatting bar, partials/format_bar.html), attachInput (its
// file input), onChange, onEnter(e) (runs before list continuation; may
// preventDefault), formats (more bar buttons by data-fmt, e.g. the editor's
// Make task), tabIndents (Tab inserts two spaces after a failed snippet; the
// tasks' modal leaves Tab to move between its fields), page (the slug of
// the page being edited, or a function giving it: an upload for a private
// page is private too), task (a function: the name of the task the
// field is of, which uploads begun now are for), newTask (a function: whether that task isn't
// made yet), opening (a function: the opening of the form
// the field is in, null once closed; an upload's link goes only into the
// opening it began in), ended (a function: why that opening takes no link any
// more, for the notice), mayFocus (a function: whether an upload may take the
// focus to its field), onUpload (called as uploads begin and end).

export function markdownEditor(textarea, { bar = null, attachInput = null, onChange = () => {},
                                          onEnter = null, formats = {}, tabIndents = true,
                                          page = '', task = null, newTask = () => false, opening = null, ended = () => '',
                                          mayFocus = () => true, onUpload = () => {} } = {}) {
  // Page and task completion; its keys (↑/↓, Enter, Tab) come first.
  const linkAc = linkAutocomplete(textarea, { tasks: true, page });

  textarea.addEventListener('keydown', e => {
    if (e.defaultPrevented || composing(e)) return;   // handled by the completion

    // Tab → try snippet expansion, then insert spaces
    if (e.key === 'Tab' && (tabIndents || !(e.shiftKey || e.ctrlKey || e.altKey || e.metaKey))) {
      if (expandSnippet(textarea)) {
        e.preventDefault();
        onChange();
        return;
      }
      if (tabIndents) {
        e.preventDefault();
        document.execCommand('insertText', false, '  ');
      }
      return;
    }

    // Ctrl/Cmd+B / I / K → bold / italic / link (same as the formatting bar)
    const fmtKey = { b: 'bold', i: 'italic', k: 'link' }[e.key.toLowerCase()];
    if (fmtKey && (e.ctrlKey || e.metaKey) && !e.shiftKey && !e.altKey) {
      e.preventDefault();
      applyFormat(fmtKey);
      return;
    }

    // Ctrl+Shift+X → toggle checkbox on current line
    if (e.code === 'KeyX' && e.ctrlKey && e.shiftKey) {
      e.preventDefault();
      const pos = textarea.selectionStart;
      const lineStart = textarea.value.lastIndexOf('\n', pos - 1) + 1;
      const lineEnd = `${textarea.value}\n`.indexOf('\n', pos);
      toggleCheckboxInTextarea(textarea, taskCheckboxOffsets(textarea.value, !task).find(at => at >= lineStart && at < lineEnd));
      return;
    }

    // Enter → wikilink selection, the caller's own (the editor follows a
    // wikilink under the cursor), or continue a list
    if (e.key === 'Enter' && !e.shiftKey && !e.ctrlKey && !e.metaKey && !e.altKey) {
      const start = textarea.selectionStart;
      const end   = textarea.selectionEnd;
      if (start !== end) {
        // Selection → wrap as [[wikilink]]
        e.preventDefault();
        const selected = textarea.value.slice(start, end);
        document.execCommand('insertText', false, `[[${selected}]]`);
        const p = textarea.selectionStart - 2; // before ]]
        textarea.setSelectionRange(p, p);
        return;
      }
      onEnter?.(e);
      if (e.defaultPrevented) return;
      continueList(textarea, e);
    }
  });

  // ── Uploads: paste, drop, attach ──────────────────────────────────────────

  // An upload's text (its placeholder, then its link) put in as typing is,
  // not by setting the value, which wiped the undo history: Ctrl+Z undoes
  // the link, then the placeholder, and what was typed before stays
  // undoable. Only where the browser can't (the textarea no longer shown,
  // the focus elsewhere, where it may not take it) is the value set.
  function putText(from, to, text) {
    if (mayFocus()) textarea.focus();
    textarea.setSelectionRange(from, to);
    if (document.activeElement === textarea &&
        (text ? document.execCommand('insertText', false, text) : from === to || document.execCommand('delete'))) return;
    textarea.setRangeText(text, from, to, 'end');
  }

  // Files go up one after the other, each for the task the field is of as the
  // first one starts (forTask, its name; none on a page; newTask, not made
  // yet). Once the opening of
  // the form they began in (mine) is over, the same task opened anew too,
  // nothing more is put in the field or uploaded for it: a notice says why
  // (ended), and the file is on the server, linked nowhere.
  // The uploads under way (runs: the files of one paste, drop or attach),
  // so a Save can wait for their links (uploadsDone). A run: the task and
  // opening it began in, the files not yet done (left), what each of its
  // placeholders became (outcomes: the link, or '' for none), skipped (a
  // save went on without it), claimed (a save took the text with its
  // placeholders: linksFor), drop (takes the placeholder now shown out).
  const runs = new Set(), waiters = new Set();
  const wake = () => { for (const w of waiters) w(); waiters.clear(); };
  async function uploadFiles(files, unique) {
    if (textarea.readOnly) return;   // it takes no link
    const run = { forTask: task?.(), newTask: newTask(), mine: opening?.(), left: [...files], outcomes: [], skipped: false, claimed: false, drop: null };
    runs.add(run);
    onUpload();
    try {
      while (run.left.length && !run.skipped) {
        await uploadFileAtCursor(run.left[0], run, unique);
        run.left.shift();
      }
    } finally { runs.delete(run); wake(); onUpload(); }
  }
  // The runs of an opening (the one now) that a save would wait for.
  const running = (mine = opening?.()) => [...runs].filter(r => r.mine === mine && !r.skipped);
  // Settles once no upload of the opening now runs, also those started while
  // it waits (a file pasted meanwhile puts its placeholder in too), or once
  // those left were skipped; one that failed took its placeholder out and is
  // no reason to stop.
  async function uploadsDone() {
    const mine = opening?.();
    while (running(mine).length) await new Promise(w => waiters.add(w));
  }
  // A second Save while one waits: it goes on without the files still
  // uploading, their placeholders taken out, and a notice names each.
  // Ending later, they link nowhere. True when there was one. words(name) says
  // it where nothing is saved.
  function skipUploads(words = name => `“${name}” is still uploading: saved without it.`) {
    const names = [];
    for (const run of running()) {
      run.skipped = true;
      run.drop?.();
      names.push(...run.left.map(f => f.name || 'The file'));
    }
    for (const name of names) showNotice(words(name));
    wake();
    return names.length > 0;
  }
  // The text (taken from the field before a wait) with the placeholders of
  // the uploads running now made their links ('' for one that failed or was
  // skipped), once they are done: for a save that goes on after its dialog
  // closed (a comment's Add), whose field may be another's by then. Those
  // uploads link into no field after that, and say nothing (claim; false for
  // a save that doesn't go on then). { linked, bare }: bare without the links,
  // for a text they would make too long.
  async function linksFor(text, { claim = true } = {}) {
    const mine = running();
    for (const run of mine) run.claimed = claim;
    await uploadsDone();
    let linked = text, bare = text;
    for (const run of mine) for (const [placeholder, link] of run.outcomes) {
      linked = linked.replace(placeholder, () => link);
      bare = bare.replace(placeholder, '');
    }
    return { linked, bare };
  }

  async function uploadFileAtCursor(file, run, unique) {
    const { forTask } = run;
    const movedOn = () => {
      if (run.skipped) return true;   // said when it was skipped
      if (opening?.() === run.mine) return false;
      if (!run.claimed) showNotice(`“${file.name || 'The file'}” wasn’t attached: ${ended(run.mine)}.`);
      return true;
    };
    const isImage = file.type.startsWith('image/');
    // The placeholder shown for the file's name (another one chosen on a
    // clash puts a new one in), and what it became (run.outcomes).
    let placeholder = '', start = 0, outcome = null;
    // Where the placeholder is now: where it was put, unless text typed
    // before it meanwhile moved it (gone: nothing there to replace).
    const at = () => {
      const v = textarea.value;
      if (v.startsWith(placeholder, start)) return start;
      const i = v.indexOf(placeholder);
      return i < 0 ? Math.min(start, v.length) : i;
    };
    const replacePlaceholder = text => { const i = at(); putText(i, textarea.value.startsWith(placeholder, i) ? i + placeholder.length : i, text); };
    const putPlaceholder = name => {
      start = textarea.selectionStart;
      placeholder = isImage ? '![uploading…]()' : `[${escapeLabel(name)}]()`;
      putText(start, textarea.selectionEnd, placeholder);
      outcome = [placeholder, ''];
      run.outcomes.push(outcome);
      run.drop = () => { run.drop = null; replacePlaceholder(''); onChange(); };
    };
    if (movedOn()) return;
    putPlaceholder(file.name || 'file');
    // The page the file goes in: a private page's uploads are private too.
    const into = typeof page === 'function' ? page() : page;
    // stopped: moved on at a clash (said then).
    let stopped = false;
    const goesOn = () => !(stopped = movedOn());
    const up = await uploadFile(file, {
      page: into, task: forTask, newTask: run.newTask, unique,
      // The placeholder goes while the dialog is open.
      clash: () => {
        if (!goesOn()) return false;
        run.drop = null;
        replacePlaceholder('');
        onChange();
        return true;
      },
      retry: name => goesOn() && (putPlaceholder(name), true),
    });
    const link = up ? uploadMarkdown(up) : '';
    if (!run.skipped) outcome[1] = link;
    if (stopped || movedOn() || !run.drop) return;   // no drop: cancelled at a clash, its placeholder gone then
    run.drop = null;
    replacePlaceholder(link);
    onChange();
  }

  textarea.addEventListener('paste', async (e) => {
    const fileItem = Array.from(e.clipboardData.items).find(i => i.kind === 'file');
    if (fileItem) {
      e.preventDefault();
      const file = fileItem.getAsFile();
      // Clipboard images (screenshots) get a unique UUID — no conflict dialog
      const unique = file.type.startsWith('image/');
      await uploadFiles([file], unique);
      return;
    }
    await pasteUrlAsLink(textarea, e);
  });

  textarea.addEventListener('dragover', (e) => { e.preventDefault(); });
  textarea.addEventListener('drop', async (e) => {
    const files = Array.from(e.dataTransfer.files);
    if (!files.length) return;
    e.preventDefault();
    textarea.focus();
    await uploadFiles(files);
  });

  attachInput?.addEventListener('change', async () => {
    const files = Array.from(attachInput.files);
    attachInput.value = '';
    textarea.focus();
    await uploadFiles(files);
  });

  // ── Formatting bar ──────────────────────────────────────────────────────────
  // Buttons above the textarea (partials/format_bar.html) and Ctrl+B/I/K.

  function replaceRange(start, end, text, selStart, selEnd) {
    textarea.focus();
    textarea.setSelectionRange(start, end);
    if (text) document.execCommand('insertText', false, text);
    else if (start !== end) document.execCommand('delete');
    textarea.setSelectionRange(start + selStart, start + selEnd);
    linkAc.update();   // e.g. `[[` or `[text](` just inserted: offer pages
  }

  // Wrap the selection in `mark`, or unwrap it when it is wrapped already
  // (markers inside or just outside the selection). Surrounding spaces stay
  // outside: `**word **` would not render bold.
  function toggleWrap(mark) {
    const v = textarea.value, n = mark.length;
    let s = textarea.selectionStart, e = textarea.selectionEnd;
    if (s >= n && v.slice(s - n, s) === mark && v.slice(e, e + n) === mark) {
      // For single-char marks (like `), the mark just before the selection might
      // be a closing mark from a prior span rather than an opening mark for this
      // selection. Count the marks before it: even = opening (inside a span →
      // unwrap), odd = closing (between two spans → don't remove their backticks).
      const shouldUnwrap = n > 1 ||
        (v.slice(0, s - n).split(mark).length - 1) % 2 === 0;
      if (shouldUnwrap) {
        replaceRange(s - n, e + n, v.slice(s, e), 0, e - s);
        return;
      }
    }
    const sel = v.slice(s, e);
    if (sel.length >= 2 * n && sel.startsWith(mark) && sel.endsWith(mark)) {
      const inner = sel.slice(n, -n);
      replaceRange(s, e, inner, 0, inner.length);
      return;
    }
    const lead = sel.length - sel.trimStart().length;
    const trail = sel.length - sel.trimEnd().length;
    if (lead < sel.length) { s += lead; e -= trail; }
    const text = v.slice(s, e);
    replaceRange(s, e, mark + text + mark, n, n + text.length);
  }

  // The full lines the selection touches (a selection ending right at the
  // start of a line doesn't include that line).
  function selectedLines() {
    const v = textarea.value, s = textarea.selectionStart;
    let e = textarea.selectionEnd;
    if (e > s && v[e - 1] === '\n') e--;
    const start = v.lastIndexOf('\n', s - 1) + 1;
    let end = v.indexOf('\n', e);
    if (end === -1) end = v.length;
    return { start, end, lines: v.slice(start, end).split('\n') };
  }

  // Put the new lines in place: one line keeps the cursor at its end (where
  // you continue typing), several stay selected so a second click undoes.
  function replaceLines({ start, end }, lines) {
    const text = lines.join('\n');
    if (lines.length === 1) replaceRange(start, end, text, text.length, text.length);
    else replaceRange(start, end, text, 0, text.length);
  }

  const LIST_KINDS = {
    task: /^(\s*)[-*+] \[[ xX]\] /,
    ul:   /^(\s*)[-*+] (?!\[[ xX]\] )/,
    ol:   /^(\s*)\d+[.)] /,
  };

  // Make the lines a list of `kind`, replacing another list marker; when they
  // all are one already, remove the markers. Blank lines in a selection stay.
  function toggleList(kind) {
    const range = selectedLines();
    const items = range.lines.filter(l => l.trim() || range.lines.length === 1);
    const remove = items.every(l => LIST_KINDS[kind].test(l));
    let num = 0;
    const lines = range.lines.map(l => {
      if (!l.trim() && range.lines.length > 1) return l;
      let indent = l.match(/^\s*/)[0], rest = l.slice(indent.length);
      for (const re of Object.values(LIST_KINDS)) {
        const m = l.match(re);
        if (m) { indent = m[1]; rest = l.slice(m[0].length); break; }
      }
      if (remove) return indent + rest;
      const marker = kind === 'task' ? '- [ ] ' : kind === 'ol' ? `${++num}. ` : '- ';
      return indent + marker + rest;
    });
    replaceLines(range, lines);
  }

  function toggleQuote() {
    const range = selectedLines();
    const remove = range.lines.every(l => l.startsWith('>'));
    replaceLines(range, range.lines.map(l =>
      remove ? l.replace(/^> ?/, '') : (l ? '> ' + l : '>')));
  }

  // Cycle the line through ## → ### → plain. The page title is the H1, so
  // the bar starts at ##; any other level goes to ##.
  function cycleHeading() {
    const v = textarea.value;
    const start = v.lastIndexOf('\n', textarea.selectionStart - 1) + 1;
    let end = v.indexOf('\n', start);
    if (end === -1) end = v.length;
    const line = v.slice(start, end);
    const m = line.match(/^(#{1,6})\s+/);
    const rest = m ? line.slice(m[0].length) : line;
    const prefix = !m ? '## ' : m[1] === '##' ? '### ' : m[1] === '###' ? '' : '## ';
    replaceLines({ start, end }, [prefix + rest]);
  }

  // `[text](url)`: a selected URL becomes the target (type the text), other
  // selected text the label (type or pick a page for the target).
  function insertLink() {
    const v = textarea.value, s = textarea.selectionStart, e = textarea.selectionEnd;
    const sel = v.slice(s, e);
    if (/^(https?:\/\/|www\.)\S+$/.test(sel.trim())) replaceRange(s, e, `[](${sel.trim()})`, 1, 1);
    else if (sel) replaceRange(s, e, `[${sel}]()`, sel.length + 3, sel.length + 3);
    else replaceRange(s, e, '[]()', 1, 1);
  }

  function wikilinkFormat() {
    const s = textarea.selectionStart, e = textarea.selectionEnd;
    const sel = textarea.value.slice(s, e);
    // Bare `[[` opens the page autocomplete, which closes the link itself.
    if (sel) replaceRange(s, e, `[[${sel}]]`, sel.length + 4, sel.length + 4);
    else replaceRange(s, e, '[[', 2, 2);
  }

  // A fenced block around the selected lines (empty: a block to type into).
  function insertCodeBlock() {
    const range = selectedLines();
    const body = range.lines.join('\n');
    if (!body.trim()) {
      replaceRange(range.start, range.end, '```\n\n```', 4, 4);
      return;
    }
    replaceRange(range.start, range.end, '```\n' + body + '\n```', 4, 4 + body.length);
  }

  // A block on its own lines after the current one (on the current line if
  // that is blank), a blank line between it and the text before it (in the
  // text's paragraph a table or a task list would be its words), selecting
  // [selStart, selEnd) of the block.
  function insertBlockAfterLine(block, selStart, selEnd) {
    const v = textarea.value;
    let at = v.indexOf('\n', textarea.selectionEnd);
    if (at === -1) at = v.length;
    const lineStart = v.lastIndexOf('\n', at - 1) + 1;
    const blankLine = !v.slice(lineStart, at).trim();
    const pos = blankLine ? lineStart : at;
    const textAbove = blankLine && lineStart > 0 && !!v.slice(v.lastIndexOf('\n', lineStart - 2) + 1, lineStart - 1).trim();
    const before = blankLine ? (textAbove ? '\n' : '') : (v[pos - 1] === '\n' ? '\n' : '\n\n');
    const end = blankLine ? at : pos;
    replaceRange(pos, end, before + block, before.length + selStart, before.length + selEnd);
  }

  // A two-column table, header selected so typing names the first column.
  function insertTable() {
    insertBlockAfterLine('| Column 1 | Column 2 |\n| --- | --- |\n|  |  |', 2, 10);
  }

  // Math: a selection on one line (or the cursor in text) as inline `$…$`,
  // toggling; selected lines, or the cursor on a blank line, as a `$$` block.
  function insertMath() {
    const v = textarea.value, s = textarea.selectionStart, e = textarea.selectionEnd;
    const range = selectedLines();
    const sel = v.slice(s, e);
    const multiLine = sel.trim().includes('\n');
    const blankLine = s === e && !range.lines[0].trim();
    if (!multiLine && !blankLine) {
      toggleWrap('$');
      return;
    }
    const body = blankLine ? '' : range.lines.join('\n');
    replaceRange(range.start, range.end, '$$\n' + body + '\n$$', 3, 3 + body.length);
  }

  // A Mermaid diagram: the selected lines fenced as one, or a small
  // flowchart to start from, its edge selected so typing replaces it.
  function insertDiagram() {
    const fence = '```mermaid\n';
    if (textarea.selectionEnd > textarea.selectionStart) {
      const range = selectedLines();
      const body = range.lines.join('\n');
      if (body.trim()) {
        replaceRange(range.start, range.end, fence + body + '\n```',
          fence.length, fence.length + body.length);
        return;
      }
    }
    const head = fence + 'flowchart LR\n    ', edge = 'A[Start] --> B[End]';
    insertBlockAfterLine(head + edge + '\n```', head.length, head.length + edge.length);
  }

  // A task list: `[[tasks: ]]` on its own line, the cursor where its
  // params go (list=, tag=, view= …; none embeds all tasks).
  function insertTaskList() {
    insertBlockAfterLine('[[tasks: ]]', 9, 9);
  }

  const FORMATS = {
    bold: () => toggleWrap('**'),
    italic: () => toggleWrap('_'),
    strike: () => toggleWrap('~~'),
    code: () => toggleWrap('`'),
    heading: cycleHeading,
    ul: () => toggleList('ul'),
    ol: () => toggleList('ol'),
    task: () => toggleList('task'),
    quote: toggleQuote,
    codeblock: insertCodeBlock,
    table: insertTable,
    math: insertMath,
    diagram: insertDiagram,
    link: insertLink,
    wikilink: wikilinkFormat,
    taskref: () => {
      // `[[task:` opens the task autocomplete, which closes the reference.
      // Inserted after a selection, never over it.
      const at = textarea.selectionEnd;
      replaceRange(at, at, '[[task:', 7, 7);
    },
    tasklist: insertTaskList,
    attach: () => attachInput?.click(),
    ...formats,
  };
  const applyFormat = kind => FORMATS[kind]?.();

  // Pressing a button must not take focus (and the selection) from the
  // textarea; on a phone that would also close the keyboard.
  bar?.addEventListener('pointerdown', e => { if (e.target.closest('.fmt-btn')) e.preventDefault(); });
  bar?.addEventListener('mousedown', e => { if (e.target.closest('.fmt-btn')) e.preventDefault(); });
  bar?.addEventListener('click', e => {
    const btn = e.target.closest('.fmt-btn');
    if (btn) applyFormat(btn.dataset.fmt);
  });
  // Where it scrolls sideways, a fade and an arrow at each edge with more.
  if (bar) scrollHint(bar);

  return { applyFormat, replaceRange, selectedLines, insertBlockAfterLine, linkAc, uploadsDone, skipUploads, linksFor, uploading: () => running().length > 0 };
}

// ── Snippets ──────────────────────────────────────────────────────────────────

// Local date and time, as the user's clock shows them.
const snippets = {
  '/date':     () => localDate(),
  '/time':     () => new Date().toTimeString().slice(0, 5),
  '/datetime': () => `${localDate()} ${new Date().toTimeString().slice(0, 5)}`,
};

function expandSnippet(textarea) {
  const pos = textarea.selectionStart;
  if (pos !== textarea.selectionEnd) return false;
  const before = textarea.value.slice(0, pos);
  for (const [trigger, expand] of Object.entries(snippets)) {
    if (before.endsWith(trigger)) {
      textarea.setSelectionRange(pos - trigger.length, pos);
      document.execCommand('insertText', false, expand());
      return true;
    }
  }
  return false;
}
