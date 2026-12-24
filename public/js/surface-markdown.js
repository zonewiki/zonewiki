import { markdownEditor } from './mdedit.js';
import { textCoords } from './completion.js';
import { taskListDialog } from './tasklist.js';
import { toggleCheckboxText } from './mdtext.js';
import { changedLineRuns, lineStarts, offsetMap, placesDown } from './linediff.js';
import { undoHistory } from './undohistory.js';
import { layPills } from './placepills.js';
import { composing } from './util.js';

// ── The markdown surface ─────────────────────────────────────────────────────
// A markdown field (the page editor's textarea, a task's notes, a comment)
// behind the editor surface's interface (docs/spec/editor.md, How it works),
// so its callers need not touch the textarea. markdownEditor (js/mdedit.js)
// gives it its keys, bar, completion and uploads.
//
// opts: those of markdownEditor, taskListDialog (true: the bar's Task
// list opens the list settings dialog, js/tasklist.js) and ownUndo (true:
// undo and redo take back only the user's own input, fieldUndo; else the
// browser's).

export function markdownSurface(textarea, { taskListDialog: listDialog = false, ownUndo = false, formats = {}, onChange = () => {}, ...opts } = {}) {
  let ed = null;
  // First, so that its input listener sees an input before any other.
  const undo = ownUndo ? fieldUndo(textarea) : null;
  // A count that only grows: every input, every change set without one (an
  // upload's, onChange) and every setText (revision).
  let rev = 0;
  textarea.addEventListener('input', () => { rev++; });
  // An input method's composition open (an IME, a dead key): nothing is
  // put in from elsewhere meanwhile (editsync's takeWhileTyping).
  let composing = false;
  textarea.addEventListener('compositionstart', () => { composing = true; });
  textarea.addEventListener('compositionend', () => { composing = false; });
  const changed = () => { undo?.sync(); rev++; onChange(); };
  const landed = changeBands(textarea);
  let pills = null;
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
    setText: t => { textarea.value = t; undo?.reset(); rev++; },
    // The field's own undo history forgets every step, as after setText:
    // text put in that holds another's side (Merge by hand, Keep mine).
    resetUndo: () => undo?.reset(),
    revision: () => rev,
    composing: () => composing,
    // marked: the text is another user's change, shown where it landed,
    // which undo never takes back; else the user's own, one undo step.
    // typed: false, for a field without an undo of its own: put in without
    // taking the focus. scroller: what scrolls the field, if not the window.
    applyText: (t, { marked = false, typed = true, scroller } = {}) => {
      const old = textarea.value;
      // The field's own undo holds the step: set, not typed in, but under
      // an open composition, which only the browser's insert keeps whole.
      if (undo) undo.write(() => replaceChangedLines(textarea, t, { typed: composing }), marked);
      else replaceChangedLines(textarea, t, { typed, scroller });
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
    uploading: ed.uploading,
    linksFor: ed.linksFor,

    // Where the others are (js/editsync.js): the caret's line, kept after
    // the field loses focus; the others' places, pills laid at the first.
    caretLine: () => lineStarts(textarea.value).findLastIndex(at => at <= textarea.selectionStart),
    showPlaces: list => {
      pills ||= placePills(textarea);
      pills.show(list);
    },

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
    toggleCheckboxAt: at => {
      const delta = toggleCheckboxInTextarea(textarea, at);
      undo?.sync();   // its fallback sets the value: no input
      return delta;
    },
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

// The field's own undo and redo (docs/spec/editor.md, Undo): a history of
// the user's own input (js/undohistory.js) that a change of another user's,
// landed by write(fn, true), is never taken back by. Every writer of the
// field reaches it: an input event (typing, paste, drop, an IME, and the
// execCommand writers of the bar, the completion, list continuation and
// uploads), sync() for a change set without one, reset() for a load,
// write() for applyText. Ctrl/Cmd+Z, Ctrl/Cmd+Shift+Z and Ctrl+Y, and a
// beforeinput historyUndo or historyRedo (the context menu's or the Edit
// menu's), run its undo instead of the browser's; where a browser sends no
// beforeinput (execCommand('undo') in Chromium and Firefox) and runs its
// own, the input historyUndo that follows is turned back and its undo
// runs. The browser's stack still grows, but is never used.
function fieldUndo(textarea) {
  const h = undoHistory();
  // last, the text the history ends at; quiet while a write of ours goes
  // in; byUser, the type of the beforeinput the next input of the user's
  // comes after (an execCommand sends none: an entry of its own); caret,
  // where the last input left it (it moving elsewhere ends the step).
  let last = textarea.value, quiet = false, byUser = null, caret = -1;
  const isHistory = type => type === 'historyUndo' || type === 'historyRedo';

  // A change the field took without an input event: the user's own.
  function sync() {
    if (textarea.value === last) return;
    h.record(last, textarea.value, 'set', Date.now(), textarea.selectionEnd);
    last = textarea.value;
  }

  textarea.addEventListener('beforeinput', e => {
    byUser = e.inputType;
    // Not cancelable: the browser's own runs all the same, and the input
    // after it runs ours (one step, not two).
    if (!isHistory(e.inputType) || !e.cancelable) return;
    e.preventDefault();
    step(e.inputType === 'historyRedo');
  });
  textarea.addEventListener('input', e => {
    const user = byUser === e.inputType;
    byUser = null;
    if (quiet) { last = textarea.value; return; }
    if (isHistory(e.inputType)) {
      // The browser's own undo ran: what it did goes, ours runs.
      e.stopImmediatePropagation();
      const [a, b] = [textarea.selectionStart, textarea.selectionEnd];
      textarea.value = last;
      textarea.setSelectionRange(Math.min(a, last.length), Math.min(b, last.length));
      step(e.inputType === 'historyRedo');
      return;
    }
    h.record(last, textarea.value, user ? inputKind(e) : 'command', Date.now(), textarea.selectionEnd);
    last = textarea.value;
    caret = textarea.selectionEnd;
  });
  textarea.addEventListener('keydown', e => {
    byUser = null;
    if (/^(Arrow|Page)|^(Home|End)$/.test(e.key)) h.close();
    if (composing(e) || e.altKey || !(e.ctrlKey || e.metaKey)) return;
    const key = e.key.toLowerCase();
    const redo = key === 'z' ? e.shiftKey : key === 'y' && e.ctrlKey && !e.shiftKey;
    if (key !== 'z' && !redo) return;
    e.preventDefault();
    step(redo);
  });
  textarea.addEventListener('compositionend', () => h.close());
  document.addEventListener('selectionchange', () => {
    if (document.activeElement !== textarea) return;
    if (textarea.selectionStart !== textarea.selectionEnd || textarea.selectionEnd !== caret) h.close();
  });

  function step(redo) {
    if (textarea.readOnly || textarea.disabled) return;
    sync();
    const r = redo ? h.redo(textarea.value) : h.undo(textarea.value);
    if (r) put(r.text, r.caret);
  }

  // Puts text in as a landed change is (replaceChangedLines): over only
  // what differs, typed in where the field has the focus (an input event:
  // preview, dot and auto-save follow), the caret at `at`, the scroll kept.
  function put(text, at) {
    const old = textarea.value, scroll = textarea.scrollTop;
    let start = 0, endOld = old.length, endNew = text.length;
    while (start < endOld && start < endNew && old[start] === text[start]) start++;
    while (endOld > start && endNew > start && old[endOld - 1] === text[endNew - 1]) { endOld--; endNew--; }
    const insert = text.slice(start, endNew);
    quiet = true;
    try {
      if (document.activeElement === textarea) {
        textarea.setSelectionRange(start, endOld);
        document.execCommand(insert ? 'insertText' : 'delete', false, insert);
      }
      if (textarea.value !== text) {
        textarea.value = text;
        textarea.dispatchEvent(new Event('input', { bubbles: true }));
      }
    } finally {
      quiet = false;
    }
    last = textarea.value;
    caret = at;
    textarea.setSelectionRange(at, at);
    textarea.scrollTop = scroll;
  }

  // Runs fn, a write of applyText's: theirs (a change that landed) or the
  // user's own, an entry of its own.
  function write(fn, theirs) {
    sync();
    const old = textarea.value;
    quiet = true;
    try {
      fn();
    } finally {
      quiet = false;
    }
    if (theirs) h.landed(old, textarea.value);
    else h.record(old, textarea.value, 'set', Date.now(), textarea.selectionEnd);
    last = textarea.value;
  }

  return {
    sync,
    reset: () => { h.reset(); last = textarea.value; },
    write,
  };
}

// The undo history's kind of an input of the user's: one or two
// characters typed or a line break (typing, joined into one step), a
// character deleted, an IME's composing; anything else (a paste, a drop,
// a word deleted) its own.
function inputKind(e) {
  const type = e.inputType;
  if (type === 'insertCompositionText') return 'compose';
  if (type === 'deleteContentBackward' || type === 'deleteContentForward') return 'delete';
  if (type === 'insertLineBreak' || type === 'insertParagraph') return 'type';
  if (type === 'insertText' && (e.data || '').length <= 2) return 'type';
  return type;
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

// Where the others are (docs/spec/editor.md, Where the others are):
// show(list) lays a pill with the names ({name, line}, the line one of
// the field's) beside each line, outside the field on its right, in the
// accent, and a light tint of the accent across the line's rows; where
// there is no room for it there (a phone, or less than 40px to the
// card's edge and the gap after it) a thin bar in the field's
// left padding, the names its title. Under no pointer, hidden from assistive technology
// (the file row's note names them), the names text: the field's value,
// caret, focus, scroll and undo are never touched. The pills stay on
// input, followed through it (placesDown from the text they were laid
// for), and are laid again in the next frame after an input above the
// last of them, a scroll, or a change of the field's place or size or
// the window's width (a note above moves it); none while the field is
// hidden. The room on the right is the card's padding and the gap after
// it, never over the preview or a side column.
function placePills(textarea) {
  let laid = { text: textarea.value, list: [] }, pills = [], frame = 0, layout = '';
  const later = () => { frame ||= requestAnimationFrame(() => { frame = 0; lay(); }); };
  // The field's place and size, and the window's width: what the pills'
  // places depend on besides the lines above them.
  const layoutNow = () => {
    const r = textarea.getBoundingClientRect();
    return [r.left, r.top + window.scrollY, r.width, textarea.scrollTop, document.documentElement.clientWidth].join();
  };
  textarea.addEventListener('input', later);
  textarea.addEventListener('scroll', later);
  window.addEventListener('resize', later);
  const sized = new ResizeObserver(later);
  sized.observe(textarea);
  sized.observe(document.body);
  function lay() {
    const text = textarea.value, now = layoutNow();
    if (text !== laid.text) {
      // Typed below the last pill's line: the pills' lines and tops are
      // as they were, so measured again only if the field moved.
      const last = laid.list.at(-1)?.line ?? -1;
      const below = changedLineRuns(laid.text, text).every(r => r.oldFrom > last);
      laid = { text, list: below ? laid.list : placesDown(laid.text, text, laid.list) };
      if (!below) layout = '';
    }
    if (now === layout) return;
    layout = now;
    const shown = laid.list.length && !textarea.hidden && textarea.offsetParent;
    const lines = shown ? [...new Set(laid.list.map(p => p.line))].sort((a, b) => a - b) : [];
    const starts = lineStarts(text);
    // Each line's start and end, in the one mirror: the tint spans its rows.
    const ends = lines.map(line => (starts[line + 1] ?? text.length + 1) - 1);
    const coords = lines.length ? textCoords(textarea, lines.flatMap((line, k) => [starts[line], ends[k]])) : [];
    const top = textarea.clientTop - textarea.scrollTop;
    layPills(textarea, pills, lines.map((line, k) => {
      const [first, last] = [coords[2 * k], coords[2 * k + 1]];
      return {
        line, names: laid.list.filter(p => p.line === line).map(p => p.name).join(', '),
        top: top + first.top, height: first.height, span: last.top + last.height - first.top,
      };
    }), textarea.clientLeft + 6);
  }
  return { show(list) { laid = { text: textarea.value, list }; layout = ''; lay(); } };
}

// replaceChangedLines puts text into the textarea over only the lines that
// differ (the common start and end stay), the cursor and selection kept on
// their lines (offsetMap), a backward selection backward, and the line
// being read where it was on the screen (readLine). typed: as one insert
// of the browser's, its own undo step (the default); else set
// (setRangeText), for a field whose undo is its own (fieldUndo): the
// browser's insert takes the focus, scrolls the window to what it put in
// (to the top, where that is taller than the window), and tells the
// completion of a caret at its end. Set, an input event follows (preview,
// completion), the selection back in place.
export function replaceChangedLines(textarea, text, { typed = true, scroller = window } = {}) {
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
  // Not while a mouse button is down in it (:active): a selection being
  // dragged, the window isn't moved under the pointer.
  const read = textarea.matches(':active') ? null : readLine(textarea);
  const insert = text.slice(start, endNew);
  if (typed) {
    textarea.focus();
    // Typed in (undoable) only where the textarea has the focus: under a
    // dialog it can't, and the insert would go into the dialog's field.
    // Else, or if it didn't take, set whole, so it never holds other text
    // than the editor's hash says.
    if (document.activeElement === textarea) {
      textarea.setSelectionRange(start, endOld);
      if (insert) document.execCommand('insertText', false, insert);
      else document.execCommand('delete');
    }
  } else {
    textarea.setRangeText(insert, start, endOld);
  }
  if (textarea.value !== text) textarea.value = text;
  textarea.setSelectionRange(shift(a), shift(b), dir);
  textarea.scrollTop = scroll;
  if (!typed) textarea.dispatchEvent(new Event('input', { bubbles: true }));
  if (read) keepOnScreen(textarea, shift(read.at), read.y, scroller);
}

// The line being read (docs/spec/editor.md, rule 3): the caret's, where it
// is in view, else the first line in view, both in the field and in the
// window: { at, an offset of it; y, its line's top in the window }, or
// null where none is in view.
function readLine(ta) {
  if (ta.hidden || !ta.offsetParent) return null;
  const box = ta.getBoundingClientRect();
  const top = Math.max(box.top + ta.clientTop, 0);
  const bottom = Math.min(box.top + ta.clientTop + ta.clientHeight, window.innerHeight);
  if (bottom <= top) return null;
  const y = c => box.top - ta.scrollTop + c.top;
  const head = ta.selectionDirection === 'backward' ? ta.selectionStart : ta.selectionEnd;
  const [caret] = textCoords(ta, [head]);
  if (y(caret) >= top && y(caret) + caret.height <= bottom) return { at: head, y: y(caret) };
  const starts = lineStarts(ta.value), coords = textCoords(ta, starts);
  const k = coords.findIndex(c => y(c) >= top);
  return k < 0 || y(coords[k]) >= bottom ? null : { at: starts[k], y: y(coords[k]) };
}

// Scrolls what holds the field's text (the field, or the window where the
// field is as tall as its text) so that offset at's line is at was again.
function keepOnScreen(ta, at, was, scroller = window) {
  if (ta.hidden || !ta.offsetParent) return;
  const moved = ta.getBoundingClientRect().top - ta.scrollTop + textCoords(ta, [at])[0].top - was;
  if (Math.abs(moved) < 1) return;
  if (ta.scrollHeight - ta.clientHeight > 1) ta.scrollTop += moved;
  else scroller.scrollBy(0, moved);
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
