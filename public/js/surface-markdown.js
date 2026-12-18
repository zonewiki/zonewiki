import { markdownEditor } from './mdedit.js';
import { textCoords } from './completion.js';
import { taskListDialog } from './tasklist.js';
import { toggleCheckboxText } from './mdtext.js';
import { changedLineRuns } from './linediff.js';

// ── The markdown surface ─────────────────────────────────────────────────────
// A markdown field (the page editor's textarea, a task's notes, a comment)
// behind the editor surface's interface (docs/spec/editor.md, How it works),
// so its callers need not touch the textarea. markdownEditor (js/mdedit.js)
// gives it its keys, bar, completion and uploads.
//
// opts: those of markdownEditor, and taskListDialog (true: the bar's Task
// list opens the list settings dialog, js/tasklist.js).

export function markdownSurface(textarea, { taskListDialog: listDialog = false, formats = {}, onChange = () => {}, ...opts } = {}) {
  let ed = null;
  // A count that only grows: every input, every change set without one (an
  // upload's, onChange) and every setText (revision).
  let rev = 0;
  textarea.addEventListener('input', () => { rev++; });
  // An input method's composition open (an IME, a dead key): nothing is
  // put in from elsewhere meanwhile (editsync's takeWhileTyping).
  let composing = false;
  textarea.addEventListener('compositionstart', () => { composing = true; });
  textarea.addEventListener('compositionend', () => { composing = false; });
  const changed = () => { rev++; onChange(); };
  const landed = changeBands(textarea);
  const tasklist = () => taskListDialog(textarea, { replaceRange: ed.replaceRange, insertBlockAfterLine: ed.insertBlockAfterLine });
  ed = markdownEditor(textarea, { ...opts, onChange: changed, formats: listDialog ? { ...formats, tasklist } : formats });

  // Make task's selection: one line's selected text (inline, trimmed), or
  // the full lines it touches. replace(md) puts md there, undoable, the
  // caret after it, and says where it went (placed: its text now, and
  // replace for the undo), by the offsets taken now.
  function selectedBlock() {
    const v = textarea.value, s = textarea.selectionStart, e = textarea.selectionEnd;
    const sel = v.slice(s, e);
    let start, end, lines, inline = false;
    if (sel.trim() && !sel.includes('\n')) {
      inline = true;
      start = s + (sel.length - sel.trimStart().length);
      end = e - (sel.length - sel.trimEnd().length);
      lines = [sel.trim()];
    } else {
      ({ start, end, lines } = ed.selectedLines());
    }
    const put = (from, to, md) => {
      ed.replaceRange(from, to, md, md.length, md.length);
      return {
        text: () => textarea.value.slice(from, from + md.length),
        replace: next => put(from, from + md.length, next),
      };
    };
    return { inline, lines, replace: md => put(start, end, md) };
  }

  return {
    element: textarea,
    getText: () => textarea.value,
    // Not undoable, no input event: a load, not an edit.
    setText: t => { textarea.value = t; rev++; },
    revision: () => rev,
    composing: () => composing,
    // marked: the text is another user's change, shown where it landed.
    applyText: (t, { marked = false } = {}) => {
      const old = textarea.value;
      replaceChangedLines(textarea, t);
      // Decoration only: bands that can't be laid never fail the take.
      if (marked) try { landed.show(old); } catch (e) { console.error('the bands over a change could not be laid', e); }
    },
    onInput: cb => textarea.addEventListener('input', cb),
    focus({ atEnd = false, preventScroll = false } = {}) {
      textarea.focus({ preventScroll });
      if (atEnd) textarea.setSelectionRange(textarea.value.length, textarea.value.length);
    },
    hasFocus: () => document.activeElement === textarea,
    setReadOnly: b => { textarea.readOnly = b; },
    get disabled() { return textarea.disabled; },
    set disabled(b) { textarea.disabled = b; },
    selectedBlock,
    wikilinkAtCaret: () => wikilinkAtCursor(textarea),
    updateCompletion: () => ed.linkAc.refresh(),
    uploadsDone: ed.uploadsDone,
    skipUploads: ed.skipUploads,
    linksFor: ed.linksFor,

    // The markdown surface's own: a caller checks they are there.
    caretOffset: () => textarea.selectionStart,
    onCaretMove: cb => document.addEventListener('selectionchange', () => {
      if (document.activeElement === textarea) cb();
    }),
    // How far the window has scrolled through the field, 0 at its top to
    // 1 at its end: the editor's field is as tall as its text (#editor-textarea),
    // and the window scrolls. Not while the field is hidden. A field the
    // window shows whole has nowhere to scroll through: 0.
    scrollRatio: () => {
      const r = textarea.getBoundingClientRect();
      if (r.height <= window.innerHeight) return 0;
      return Math.min(1, Math.max(0, -r.top / (r.height - window.innerHeight)));
    },
    onScroll: cb => window.addEventListener('scroll', () => { if (textarea.offsetParent) cb(); }, { passive: true }),
    toggleCheckboxAt: at => toggleCheckboxInTextarea(textarea, at),
    placeCaret: at => textarea.setSelectionRange(at, at),
    fit: scroller => fitTextarea(textarea, scroller),
    // Where the text's offsets (ascending) are in the window: top(k), the
    // k-th's top (null while the field is hidden), end(), the field's
    // bottom; laid out once, in a mirror of the field (textCoords), at the
    // first ask, the field's own place read at each.
    measure: offsets => {
      let coords = null;
      const shown = () => !textarea.hidden && textarea.offsetParent;
      return {
        top: k => {
          if (!shown()) return null;
          coords ||= textCoords(textarea, offsets);
          return textarea.getBoundingClientRect().top + coords[k].top;
        },
        end: () => (shown() ? textarea.getBoundingClientRect().bottom : null),
      };
    },
  };
}

// Where another user's change landed in the field (docs/spec/editor.md,
// Where a change landed): show(old) lays a band over each run of lines
// that differs from old (changedLineRuns; lines taken out, a thin one where
// they were), for 4 s (data-changed-ms on the field, the browser tests'),
// then fades it (at once with reduced motion). The bands lie over the field
// in its parent, under no pointer, hidden from assistive technology; any
// input or change of the field's width (a resize, the switch to the visual
// editor hiding it) takes them away, as the text under them may move.
function changeBands(textarea) {
  let bands = [], timer = 0;
  const clear = () => {
    clearTimeout(timer);
    for (const band of bands) band.remove();
    bands = [];
  };
  textarea.addEventListener('input', clear);
  let width = -1;
  new ResizeObserver(([entry]) => {
    if (entry.contentRect.width !== width) clear();
    width = entry.contentRect.width;
  }).observe(textarea);
  function show(old) {
    clear();
    const text = textarea.value, runs = changedLineRuns(old, text);
    if (!runs.length || textarea.hidden || !textarea.offsetParent) return;
    const starts = lineStarts(text);
    const lineEnd = line => (line + 1 < starts.length ? starts[line + 1] - 1 : text.length);
    const offsets = runs.flatMap(({ from, to }) => (from === to
      ? [from < starts.length ? starts[from] : text.length]
      : [starts[from], lineEnd(to - 1)]));
    const coords = textCoords(textarea, offsets);
    const top = textarea.offsetTop + textarea.clientTop - textarea.scrollTop;
    let k = 0;
    for (const { from, to } of runs) {
      const band = document.createElement('div');
      band.className = from === to ? 'changed-band changed-out' : 'changed-band';
      band.setAttribute('aria-hidden', 'true');
      const first = coords[k++], last = from === to ? first : coords[k++];
      Object.assign(band.style, {
        // Lines taken out after a last line that has no line break: below it.
        top: `${top + first.top + (from === starts.length ? first.height : 0)}px`,
        height: from === to ? '' : `${last.top + last.height - first.top}px`,
        left: `${textarea.offsetLeft + textarea.clientLeft}px`,
        width: `${textarea.clientWidth}px`,
      });
      textarea.after(band);
      bands.push(band);
    }
    timer = setTimeout(fade, Number(textarea.dataset.changedMs) || 4000);
  }
  function fade() {
    if (matchMedia('(prefers-reduced-motion: reduce)').matches) { clear(); return; }
    for (const band of bands) band.classList.add('changed-fading');
    timer = setTimeout(clear, 600);
  }
  return { show };
}

// Where each line of text starts.
function lineStarts(text) {
  const starts = [0];
  for (let i = text.indexOf('\n'); i >= 0; i = text.indexOf('\n', i + 1)) starts.push(i + 1);
  return starts;
}

// Where an offset of old goes in text, by the line diff (changedLineRuns):
// in a line the change kept, to the same column of that line; in lines it
// changed, by their text against the text of the lines that replaced them
// (inRun).
function offsetMap(old, text) {
  const runs = changedLineRuns(old, text), so = lineStarts(old), sn = lineStarts(text);
  // Lines from to end (not included) as offsets, the last one's break not
  // in them; for no lines, where they would start.
  const span = (starts, t, from, end) => {
    const at = from < starts.length ? starts[from] : t.length;
    return [at, from === end ? at : end < starts.length ? starts[end] - 1 : t.length];
  };
  return pos => {
    const line = so.findLastIndex(s => s <= pos);
    let shift = 0;
    for (const r of runs) {
      if (line < r.oldFrom) break;
      if (line < r.oldTo) {
        const [of, ot] = span(so, old, r.oldFrom, r.oldTo), [nf, nt] = span(sn, text, r.from, r.to);
        return nf + inRun(old.slice(of, ot), text.slice(nf, nt), pos - of);
      }
      shift = r.to - r.oldTo;
    }
    return sn[line + shift] + pos - so[line];
  };
}

// Where offset k of was goes in now, its replacement: in their common start
// the same offset, in their common end the same distance from the end
// (so a caret stays before the character it stood before), between at the
// end of now's middle.
function inRun(was, now, k) {
  const n = Math.min(was.length, now.length);
  let head = 0, tail = 0;
  while (head < n && was[head] === now[head]) head++;
  while (tail < n - head && was[was.length - 1 - tail] === now[now.length - 1 - tail]) tail++;
  if (k < head) return k;
  if (k >= was.length - tail) return now.length - (was.length - k);
  return now.length - tail;
}

// replaceChangedLines puts text into the textarea as one undoable insert
// over only the lines that differ (the common start and end stay), the
// cursor and selection kept on their lines (offsetMap), a backward
// selection backward.
export function replaceChangedLines(textarea, text) {
  const old = textarea.value;
  if (old === text) return;
  let start = 0;
  while (start < old.length && start < text.length && old[start] === text[start]) start++;
  start = start ? old.lastIndexOf('\n', start - 1) + 1 : 0;   // lastIndexOf(…, -1) would look at 0
  let endOld = old.length, endNew = text.length;
  while (endOld > start && endNew > start && old[endOld - 1] === text[endNew - 1]) { endOld--; endNew--; }
  // Out to the end of the line: the rest of it is the same on both sides.
  const nl = old.indexOf('\n', endOld);
  const rest = Math.min(nl < 0 ? old.length - endOld : nl - endOld, text.length - endNew);
  endOld += rest; endNew += rest;
  const shift = offsetMap(old, text);
  const [a, b, dir, scroll] = [textarea.selectionStart, textarea.selectionEnd, textarea.selectionDirection, textarea.scrollTop];
  textarea.focus();
  // Typed in (undoable) only where the textarea has the focus: under a
  // dialog it can't, and the insert would go into the dialog's field. Else,
  // or if it didn't take, set whole, so it never holds other text than the
  // editor's hash says.
  if (document.activeElement === textarea) {
    textarea.setSelectionRange(start, endOld);
    const insert = text.slice(start, endNew);
    if (insert) document.execCommand('insertText', false, insert);
    else document.execCommand('delete');
  }
  if (textarea.value !== text) textarea.value = text;
  textarea.setSelectionRange(shift(a), shift(b), dir);
  textarea.scrollTop = scroll;
}

// A click on a checkbox of the preview ticks its item in the textarea, at
// the mark the server said it is at (`at`: the preview's marks), and
// records when as the page view does (toggleCheckboxText: a `<!--d:…-->`
// stamp ticked, taken out unticked). Through execCommand over the line's
// rest from the mark, so it lands on the undo stack and fires `input`
// (preview, unsaved dot, auto-save) like any other edit. Answers how much
// longer the text got (a later mark moves by it).
export function toggleCheckboxInTextarea(textarea, at) {
  const old = textarea.value;
  if (at === undefined || !' xX'.includes(old[at] || '!')) return 0;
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

// The inside of the [[wikilink]] around the cursor, or null.
function wikilinkAtCursor(textarea) {
  const pos    = textarea.selectionStart;
  const val    = textarea.value;
  const before = val.slice(0, pos);
  const after  = val.slice(pos);
  const openIdx = before.lastIndexOf('[[');
  if (openIdx === -1) return null;
  if (before.slice(openIdx + 2).includes(']]')) return null; // already closed before cursor
  const closeIdx = after.indexOf(']]');
  if (closeIdx === -1) return null;
  return before.slice(openIdx + 2) + after.slice(0, closeIdx);
}

// The field is as tall as its text, growing up to its max-height (CSS),
// where it scrolls. Measured with the height let go, which must not move
// what the scroller (the dialog) shows.
function fitTextarea(ta, scroller) {
  if (ta.hidden || !ta.offsetParent) return;
  const scrolled = scroller.scrollTop;
  ta.style.height = 'auto';
  ta.style.height = `${ta.scrollHeight + ta.offsetHeight - ta.clientHeight}px`;
  scroller.scrollTop = scrolled;
}
