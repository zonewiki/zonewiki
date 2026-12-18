import TasksCore from '../tasks-core.js';
import { openTasksEdit } from '../tasks.js';
import { localDate, localizeDates, showToast, whileUsed } from './util.js';
import { readTrail } from './chrome.js';
import { markdownSurface } from './surface-markdown.js';
import { taskListDialog } from './tasklist.js';
import { markdownBlocks, wikilinkHref } from './mdtext.js';
import { elementBlock, goToPlace, keepPlace, markdownPrint, takePlace } from './place.js';
import { editorToc, markdownHeadings, visualHeadings } from './edittoc.js';
import { HIGHLIGHT_CODE, renderFigures } from './figures.js';
import { html, putHtml, trusted } from './html.js';

// ── Editor ────────────────────────────────────────────────────────────────────

// The page's live editor surface: the markdown one (js/surface-markdown.js)
// or the visual one (js/visual/surface.js), null away from the editor. Read
// and written through it, never through its textarea.
export let editorSurface = null;
// Whether the page is in the visual editor (which has no preview).
const inVisual = () => document.getElementById('editor-form')?.dataset.surface === 'visual';
const previewPane = document.getElementById('editor-preview');
let previewTimer = null;
// The live preview follows the text ~300ms after the last change.
function schedulePreview() {
  clearTimeout(previewTimer);
  previewTimer = setTimeout(fetchPreview, 300);
}

const editorTextarea = document.getElementById('editor-textarea');
if (editorTextarea && previewPane) {
  const pageSlug = decodeURIComponent((document.getElementById('editor-form')?.getAttribute('action') || '')
    .replace(/^\/edit\//, ''));
  // The markdown surface, shared with the task app's task notes, always
  // made; Enter on a [[wikilink]] follows it (after saving). `surface` is
  // the live one: the visual surface once it is loaded and chosen
  // (Choosing the editor, below).
  const editorForm = document.getElementById('editor-form');
  const md = markdownSurface(editorTextarea, {
    bar: document.getElementById('format-bar'),
    attachInput: document.getElementById('fmt-attach-input'),
    onChange: schedulePreview,
    formats: { maketask: makeTasks },
    taskListDialog: true,
    page: pageSlug,
    onEnter: e => {
      const wlText = surface.wikilinkAtCaret();
      if (wlText === null) return;
      e.preventDefault();
      followWikilink(wlText);
    },
  });
  // A wikilink followed, after saving (Enter on it, in either editor),
  // the visual editor's uploads first; not with a text that can't be
  // written (the banner says so). Left only once saved: a save refused or
  // failed stays, as Done does (the banner, or the conflict's).
  async function followWikilink(wlText) {
    await afterUploads('Following the link once the files are uploaded.');
    if (surface.getText() === null) { showSaveFailed(null); return; }
    let { href } = wikilinkHref(wlText);
    if (href.startsWith('#')) href = new URL(editorForm.action).pathname.replace(/^\/edit\//, '/page/') + href;
    formSubmitting = true;
    clearTimeout(autoSaveTimer);
    const res = await queueSave(() => fetch(editorForm.action,
                                            { method: 'POST', body: new FormData(editorForm), redirect: 'follow' }))
      .catch(() => null);
    const conflict = res?.redirected && res.url.includes('conflict=1');
    if (res && (res.ok || res.redirected) && !conflict) { window.location.href = href; return; }
    formSubmitting = false;
    if (conflict) conflictInfo().then(info => { if (info) showConflictBanner(true, info); else if (info === null) window.location.href = href; });
    else showSaveFailed(res);
  }
  // #editor-form[data-surface] names the live surface once the one chosen
  // is settled (the browser tests wait for it): markdown at once, visual
  // when it has loaded or fallen back (below). Until then a page opening
  // in visual shows no markdown (style.css): it would flash by.
  let surface = editorSurface = md;
  if (editorTextarea.dataset.editor !== 'visual') editorForm.dataset.surface = 'markdown';

  // The preview shows at once on a wide screen, in markdown: a page
  // opening in visual shows it only once in markdown (showSurface, or the
  // fallback below), never while the visual editor loads.
  const previewAtStart = window.innerWidth >= 1000;
  if (previewAtStart && editorTextarea.dataset.editor !== 'visual') togglePreview();

  // The field is as tall as its text (CSS field-sizing), the window
  // scrolling; a browser without field-sizing is fitted here.
  const fitText = CSS.supports('field-sizing', 'content') ? () => {} : () => md.fit(document.scrollingElement);
  md.onInput(fitText);
  window.addEventListener('resize', fitText);
  fitText();
  // The line typed on, or moved to by the keys, stops below the bars
  // that stick at the window's top: the root's scroll padding (style.css).

  // Make task: the selected text, or the current line, becomes a task,
  // and the text is replaced by its [[task:…]] reference, so the page shows
  // the live task where the text was. It opens the task app's edit modal (from
  // the page's hidden task app) to review first; several selected lines make
  // one task each (a list of action items), the modal's fields shared by
  // all, and keep their list markers. A checklist item's `[ ]` goes, the chip has its own
  // checkbox. Trailing quick-add shorthand works as in the tasks (`tomorrow
  // #work due:fri`), and the task's notes link back to this page.
  const LIST_PREFIX_RE = /^(\s*(?:>\s?)*(?:[-*+]|\d+[.)])\s+)(?:\[[ xX]\]\s+)?/;
  const TASK_REF_ONLY_RE = /^\[\[task:[^\]]*\]\]$/;

  async function makeTasks() {
    const at = mark(null);
    const block = surface.selectedBlock(), { inline } = block;
    const items = inline ? [{ text: block.lines[0] }] : block.lines.map(line => {
      const m = line.match(LIST_PREFIX_RE);
      const prefix = m ? m[1] : line.match(/^\s*/)[0];
      return { line, prefix, text: line.slice(m ? m[0].length : prefix.length).trim() };
    });
    // Blank lines, headings and existing references stay as they are.
    const todo = items.filter(it => it.text && !TASK_REF_ONLY_RE.test(it.text)
                                    && !(it.line && /^\s*#{1,6}\s/.test(it.line)));
    if (!todo.length) { showToast('Nothing to make a task from'); return; }
    const description = pageSlug ? `From [[${pageSlug}]]` : '';
    const ref = it => `[[task:${it.id.slice(0, 8)}]]`;
    const replaceWithRefs = created => {
      const text = inline ? ref(items[0])
        : items.map(it => (it.id ? it.prefix + ref(it) : it.line)).join('\n');
      const original = inline ? block.lines[0] : block.lines.join('\n');
      const placed = block.replace(text);
      const msg = created.length === 1 ? `Task “${todo[0].title}” created` : `${created.length} tasks created`;
      showToast(msg, async () => {
        await fetch('/api/tasks/batch-delete', {
          method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids: created }),
        });
        if (placed.text() === text) placed.replace(original);
      });
    };

    if (document.querySelector('.tasks-app[data-ready]')) {
      // One item: the modal with its text as title. Several: the modal in
      // batch mode, its fields (tags, dates, …) for all of them.
      openTasksEdit(null, {
        ...(todo.length === 1 ? { title: todo[0].text } : { titles: todo.map(it => it.text) }),
        description, start_date: null,
        onCreated: made => {
          const tasks = Array.isArray(made) ? made : [made];
          if (tasks.some(t => !t) || !holds(at)) {
            const ids = tasks.filter(Boolean).map(t => t.id);
            if (ids.length) {
              fetch('/api/tasks/batch-delete', {
                method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids }),
              });
            }
            showToast(tasks.some(t => !t) ? 'Could not create the tasks'
                                                   : 'The text changed meanwhile; try again');
            return;
          }
          tasks.forEach((t, i) => { todo[i].id = t.id; todo[i].title = t.title; });
          replaceWithRefs(tasks.map(t => t.id));
        },
      });
      return;
    }

    // Without the task app (it failed to load): create right away.
    const today = localDate();
    const created = [];
    for (const it of todo) {
      const q = TasksCore.parseQuickAdd(it.text, today);
      const body = { title: q.title, tags: q.tags, start_date: q.start_date, due_date: q.due_date, description };
      const res = await fetch('/api/tasks', {
        method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
      }).catch(() => null);
      if (!res?.ok) break;
      it.id = (await res.json()).id;
      it.title = q.title;
      created.push(it.id);
    }
    const deleteCreated = () => created.length && fetch('/api/tasks/batch-delete', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids: created }),
    });
    // Typed on while the tasks were being created: the range is stale.
    if (created.length < todo.length || !holds(at)) {
      await deleteCreated();
      showToast(created.length < todo.length ? 'Could not create the task'
                                                     : 'The text changed meanwhile; try again');
      return;
    }

    replaceWithRefs(created);
  }

  // A page with only its title (brand-new, or a new note): land right
  // after the "# Title\n\n" so typing continues the body. Other pages keep
  // the cursor at the start instead of jumping (and scrolling) to the end
  // of a possibly long file.
  surface.focus({ atEnd: editorTextarea.dataset.cursor === 'end' });

  // What the form posts (Done, Ctrl+S, Enter on a wikilink, new FormData)
  // is the surface's text. Fail-closed: a visual surface that can't write
  // its text (null) posts none; the submit listener and every other way
  // into a post check first, so the stale textarea is never sent.
  editorForm.addEventListener('formdata', e => {
    const text = surface.getText();
    if (text !== null) e.formData.set('content', text);
    else e.formData.delete('content');
  });
  const autoSaveUrl = editorForm?.action.replace('/edit/', '/api/save/');
  const saveDot = document.getElementById('save-dot');
  const sectionHashEl = document.getElementById('section-file-hash');
  const sectionStartEl = document.getElementById('section-start-char');
  const sectionEndEl = document.getElementById('section-end-char');
  const sectionIdxEl = document.getElementById('section-idx');
  const sectionHeadingEl = document.getElementById('section-heading');
  const isSectionEdit = !!sectionStartEl;
  let autoSaveTimer = null;
  // What was saved last: its text, and the surface and revision it was
  // taken at (mark), so that whether the editor still holds it is a
  // comparison of two numbers (holds), not a serialisation of the page.
  const mark = content => ({ content, rev: surface.revision(), surface });
  let lastSaved = mark(surface.getText());
  // Whether the editor holds what `sent` is: the same revision of the
  // surface it was taken from; after a swap, the same text.
  const holds = sent => (sent.surface === surface ? sent.rev === surface.revision() : surface.getText() === sent.content);
  let formSubmitting = false;
  let sectionConflict = false;

  // The draft left offered here: a save from this editor drops it, and
  // not one left since (the server's DropDraft); the first save that
  // succeeds has.
  function appendLeftBase(data) {
    const el = document.getElementById('left-draft-base');
    if (el) data.append(el.name, el.value);
  }

  function appendSaveFields(data) {
    appendLeftBase(data);
    if (sectionHashEl?.value) data.append('file_hash', sectionHashEl.value);
    // A new page's editor: until a save gives it a hash, a page made by
    // someone else meanwhile is a conflict, not written over.
    else if (document.getElementById('editor-new')) data.append('new', '1');
    // A page from a missing link, made in its space: the save that makes it
    // points that link here (the server's pointMadeLink).
    for (const id of ['space-new-on', 'space-new-slug']) {
      const el = document.getElementById(id);
      if (el) data.append(el.name, el.value);
    }
    if (isSectionEdit) {
      data.append('start_char', sectionStartEl.value);
      data.append('end_char', sectionEndEl.value);
    }
    // A save onto a page someone changed meanwhile may be merged: this
    // editor takes the merged text (takeMerged).
    data.append('merge', '1');
  }

  // The save on leaving the page: refused, its text is kept for this user
  // and offered on the next visit (the server's leftDraft).
  function appendLeavingFields(data) {
    data.append('leaving', '1');
    appendSectionFields(data, 'section_idx');
  }

  // Which section a save outside the hash guard is for: its number, under the
  // field's name, and its heading, by which the server finds it (a whole
  // page's save has neither).
  function appendSectionFields(data, numberField) {
    if (!isSectionEdit) return;
    data.append(numberField, sectionIdxEl.value);
    data.append('section_heading', sectionHeadingEl.value);
  }

  // The section's heading line as the page has it after a save: by it the
  // server finds the section if the page has changed around it.
  function noteSavedHeading(content) {
    if (sectionHeadingEl) sectionHeadingEl.value = content.split('\n', 1)[0].trimEnd();
  }

  function setHash(hash, start, end) {
    if (sectionHashEl && hash) sectionHashEl.value = hash;
    if (isSectionEdit && start !== undefined) {
      sectionStartEl.value = start;
      sectionEndEl.value = end;
    }
  }

  // Merge by hand: the text holds git’s conflict markers; auto-save
  // waits until none is left, then saves from the file the merge was made with.
  let handMerge = false;
  const conflictMarkers = /^(<{7} |={7}$|>{7} )/m;
  const unresolved = () => handMerge && conflictMarkers.test(surface.getText());

  // Saves run one at a time. Each sends the file hash the previous one
  // returned; two in flight at once would both send the older hash, and the
  // second would be refused as if someone else had changed the file.
  let saveQueue = Promise.resolve();
  function queueSave(fn) {
    const run = saveQueue.then(fn);
    saveQueue = run.catch(() => {});
    return run;
  }

  // Take a successful save's answer: the new hash and section range, and
  // what it wrote (sent: mark's, not what the field holds by now).
  async function saved(res, sent) {
    document.getElementById('left-draft-base')?.remove();
    const json = res.headers.get('content-type')?.includes('json') ? await res.json() : null;
    if (json?.merged) return takeMerged(json, sent);
    noteSavedHeading(sent.content);
    lastSaved = sent;
    if (holds(sent)) saveDot.classList.remove('unsaved');
    sent.surface.markSaved?.(sent.rev);
    if (json) setHash(json.file_hash, json.start_char, json.end_char);
  }

  // A save merged with someone else's change: the merged text goes into
  // the field if it still holds what was sent (only the lines that
  // differ, one undoable step). Typed on meanwhile: the field is left
  // alone, and the next save goes from the text this one sent, which the
  // server merges again; it settles at the next pause in typing. A merge
  // that met nothing new (the text it shows already) is marked saved as
  // any save; one that put text in changed the revision, so isn't.
  function takeMerged(json, sent) {
    if (holds(sent) && applyMerged(json.content, { marked: true })) {
      if (surface === sent.surface) surface.markSaved?.(sent.rev);
      lastSaved = mark(json.content);
      setHash(json.file_hash, json.start_char, json.end_char);
      saveDot.classList.remove('unsaved');
    } else {
      lastSaved = sent;
      setHash(json.sent_hash, json.sent_start, json.sent_end);
      clearTimeout(autoSaveTimer);
      autoSaveTimer = setTimeout(autoSave, 2000);
    }
    mergeNote(json.by);
  }

  // The note under Done for 5 s: whose changes came in (by: "" not known).
  function mergeNote(by) {
    const note = document.getElementById('merge-note');
    if (!note) return;
    note.textContent = by ? `Merged ${by}’s changes` : 'Merged changes made meanwhile';
    note.hidden = false;
    clearTimeout(note.timer);
    note.timer = setTimeout(() => { note.hidden = true; }, 5000);
  }

  function autoSave() {
    return queueSave(async () => {
      if (!autoSaveUrl || sectionConflict || unresolved()) return;
      handMerge = false;
      if (holds(lastSaved)) return;
      // Fail-closed: a text that can't be written is not saved, the dot stays.
      const content = surface.getText();
      if (content === null) return;
      const sent = mark(content);
      if (content === lastSaved.content) {
        lastSaved = sent;
        saveDot.classList.remove('unsaved');
        return;
      }
      const data = new FormData();
      data.append('content', content);
      appendSaveFields(data);
      try {
        const res = await fetch(autoSaveUrl, { method: 'POST', body: data });
        if (res.ok) {
          await saved(res, sent);
        } else if (res.status === 409) {
          showConflictBanner(false, await res.json().catch(() => ({})));
        }
      } catch { /* ignore */ }
    });
  }

  // Live changes (docs/spec/editor.md): every 5 s while the tab is in front
  // and used, ask whether the page changed since the text this editor
  // holds. Nothing typed since the last save: take the page as it is now,
  // as a merged save's text is taken (applyMerged: one undoable step, the
  // note); a section whose text is the same takes the hash and range
  // alone, no note; a text the editor can't show isn't tried again for
  // the same hash. Typed: nothing here, the auto-save that comes merges.
  // In the save queue, so it never crosses a save; nothing is written.
  // The same question notes this editor as open, on its section (h), and
  // its answer names who else is editing (editingNote): asked also while
  // there is typing or a conflict, without the hash then, so nothing
  // comes to take.
  const pageHashUrl = editorForm?.action.replace('/edit/', '/api/page-hash/');
  let liveRefused = '';
  // The page going (pagehide): no question after it, which would note
  // this editor again; back from the back/forward cache, asked again.
  let leftEditor = false;
  window.addEventListener('pageshow', e => { if (e.persisted && pageHashUrl) { leftEditor = false; takeLive(); } });
  function takeLive() {
    return queueSave(async () => {
      const held = sectionHashEl?.value;
      if (!held || formSubmitting || leftEditor) return;
      const taking = !sectionConflict && !handMerge && holds(lastSaved);
      const q = new URLSearchParams(taking ? { hash: held } : {});
      if (isSectionEdit) q.set('h', sectionHeadingEl.value);
      let json;
      try {
        const res = await fetch(`${pageHashUrl}?${q}`, { method: 'POST', redirect: 'manual' });
        if (!res.ok) { editingNote([]); return; }
        json = await res.json();
      } catch { return; }
      editingNote(json.editing);
      if (!taking || typeof json.content !== 'string' || json.file_hash === liveRefused) return;
      if (sectionHashEl.value !== held || !holds(lastSaved)) return;
      if (json.content !== lastSaved.content) {
        if (!applyMerged(json.content, { marked: true })) { liveRefused = json.file_hash; return; }
        mergeNote(json.by);
      }
      lastSaved = mark(json.content);
      setHash(json.file_hash, json.start_char, json.end_char);
      saveDot.classList.remove('unsaved');
    });
  }
  // Asked once on opening too, so who else is editing shows at once.
  if (pageHashUrl) { whileUsed(takeLive, 5000); takeLive(); }

  // Who else is editing, in the file row while anyone is: "bob is also
  // editing", or "bob is editing ‘Setup’" for a section's editor; hidden
  // when the answer names no one (or there was none).
  function editingNote(others = []) {
    const note = document.getElementById('editing-note');
    if (!note) return;
    note.textContent = others.map(o => (o.section ? `${o.name} is editing ‘${o.section}’` : `${o.name} is also editing`)).join(', ');
    note.hidden = !others.length;
  }

  // A new page from a link on a private page opens as a shared one: the
  // banner says so, and Keep shared dismisses it.
  const sharedBanner = document.getElementById('shared-new-banner');
  sharedBanner?.querySelector('#shared-new-keep').addEventListener('click', () => sharedBanner.remove());
  // A new page from a link, with pages of its name elsewhere: Write a new
  // page dismisses the Did you mean.
  const sameNameBanner = document.getElementById('same-name-banner');
  sameNameBanner?.querySelector('#same-name-new').addEventListener('click', () => sameNameBanner.remove());

  // After Done's conflict: what an auto-save is told (who, and the lines
  // with markers), for the banner; null if it saved after all (the file
  // changed back meanwhile): then Done goes again.
  // false: the text can't be written (the Not saved banner says so).
  // merge '1' (Merge by hand): a clean merge is saved too (null).
  async function conflictInfo(merge = '') {
    const content = surface.getText();
    if (content === null) { showSaveFailed(null); return false; }
    const sent = mark(content);
    const data = new FormData();
    data.append('content', content);
    appendSaveFields(data);
    data.set('merge', merge);   // Done couldn't merge: no merge now either
    try {
      const res = await queueSave(() => fetch(autoSaveUrl, { method: 'POST', body: data }));
      if (res.status === 409) return await res.json();
      if (res.ok) {
        await saved(res, sent);
        return null;
      }
    } catch { /* ignore */ }
    return {};
  }

  // A change that clashes with yours: Reload theirs (yours goes into the
  // page's history first), Keep mine (theirs is in git already), or, for a
  // whole page, Merge by hand (the lines with git's markers).
  // info.left: changes the user left here in conflict (the save on leaving
  // the page was refused), offered with the same choices, for the whole page.
  function showConflictBanner(fromDone, info = {}) {
    if (sectionConflict) return;
    sectionConflict = true;
    clearTimeout(autoSaveTimer);
    const banner = document.createElement('div');
    banner.className = 'conflict-banner';
    const msg = document.createElement('span');
    msg.textContent = '\u26a0 ' + (info.left
      ? `You left changes here (${info.left.at}) that clash with a change made since.`
      : (info.by ? `${info.by} changed the same lines` : 'This page was changed') + ' while you were editing.');
    banner.append(msg);
    const actions = document.createElement('span');
    actions.className = 'conflict-actions';
    putHtml(actions, html`<button type="button" class="btn btn-small" id="conflict-reload">Reload theirs</button>${
      info.conflict ? html`<button type="button" class="btn btn-small" id="conflict-merge">Merge by hand</button>` : ''
    }<button type="button" class="btn btn-small btn-primary" id="conflict-overwrite">Keep mine</button>`);
    banner.append(actions);
    editorForm.closest('.editor-body').before(banner);   // above the formatting bar
    // One choice at a time: the banner's buttons wait while one's request
    // runs, and come back if it ends with the banner still up.
    const choice = fn => async () => {
      const buttons = actions.querySelectorAll('button');
      for (const b of buttons) b.disabled = true;
      try { await fn(); } finally { for (const b of buttons) b.disabled = false; }
    };
    document.getElementById('conflict-reload').addEventListener('click', choice(async () => {
      // Yours first into the page's history, then the page as it is now.
      const mine = info.left ? info.left.content : surface.getText();
      const data = new FormData();
      data.append('content', mine);
      data.append('set_aside', '1');
      appendLeftBase(data);
      appendSectionFields(data, 'force_section');
      try {
        const res = mine === null ? null : await queueSave(() => fetch(autoSaveUrl, { method: 'POST', body: data }));
        if (!res?.ok) {
          // A refusal's words (pageFailed's plain text), such as a page
          // changed between the set aside and the reload.
          const plain = (res?.headers.get('Content-Type') || '').startsWith('text/plain');
          const said = plain && [400, 403, 409, 413, 507].includes(res.status) ? (await res.text().catch(() => '')).trim() : '';
          msg.textContent = '⚠ ' + (said || 'Zonewiki couldn’t set your text aside (its log says why). Your text is still here.');
          return;
        }
      } catch { return; }
      formSubmitting = true;   // nothing more to save on the way out
      window.location.reload();
    }));
    document.getElementById('conflict-merge')?.addEventListener('click', choice(async () => {
      // By hand is in markdown: the markers are lines of text.
      if (!toMarkdown('Merging by hand is done in the markdown editor.')) return;
      // The conflict of the text held now, not of the refused save's
      // (typed on since): asked again, and again if typed on meanwhile.
      // Changes left here: theirs is of the left text, given already.
      // No clash now: saved (merged), and a banner from Done goes on with
      // it, as Keep mine does. Not asked (a failure), or no merge to show:
      // the banner stays and says so.
      let made = info;
      while (!info.left) {
        const asked = mark(surface.getText());
        made = await conflictInfo('1');
        if (made === null) {
          banner.remove();
          sectionConflict = false;
          if (fromDone) submitChecked();
          return;
        }
        if (!made?.conflict) {
          msg.textContent = '⚠ Zonewiki couldn’t merge your text with theirs just now. Your text is still here.';
          return;
        }
        if (holds(asked)) break;
      }
      banner.remove();
      sectionConflict = false;
      handMerge = true;
      setHash(made.file_hash);
      surface.applyText(made.conflict);
      surface.placeCaret(0);
      const first = surface.getText().search(conflictMarkers);
      if (first >= 0) surface.placeCaret(first);
    }));
    document.getElementById('conflict-overwrite').addEventListener('click', choice(async () => {
      if (info.left && !applyMerged(info.left.content)) return;   // hers: not marked as another's
      const content = surface.getText();
      if (content === null) { showSaveFailed(null); return; }
      const sent = mark(content);
      const data = new FormData();
      data.append('content', content);
      data.append('overwrite', '1');   // what the page holds and was never in git is committed first
      appendLeftBase(data);
      appendSectionFields(data, 'force_section');   // a whole page: no fields, a plain overwrite
      try {
        const res = await queueSave(() => fetch(autoSaveUrl, { method: 'POST', body: data }));
        if (res.ok) {
          banner.remove();
          sectionConflict = false;
          await saved(res, sent);
          if (fromDone) submitChecked();
        } else if (res.status === 409) {
          msg.textContent = '\u26a0 This section isn\u2019t in the page as it was any more, so nothing was overwritten. '
            + 'Reload theirs keeps your text in the page\u2019s history.';
        }
      } catch { /* ignore */ }
    }));
  }

  // Done that wasn't saved: a banner where the conflict banner goes, with
  // the refusal's words when the answer is one (pageFailed's plain text,
  // not a proxy's HTML page). res null: nothing was sent (the visual
  // editor couldn't write its text).
  async function showSaveFailed(res) {
    const plain = (res?.headers.get('Content-Type') || '').startsWith('text/plain');
    const said = plain && [400, 403, 409, 413, 507].includes(res.status) ? (await res.text().catch(() => '')).trim() : '';
    document.getElementById('save-failed')?.remove();
    const banner = document.createElement('div');
    banner.id = 'save-failed';
    banner.className = 'conflict-banner';
    banner.setAttribute('role', 'alert');
    banner.textContent = '⚠ Not saved: ' + (said || 'Zonewiki couldn’t write the page (its log says why).')
      + ' Your text is still here.';
    editorForm.closest('.editor-body').before(banner);   // above the formatting bar
  }

  // Done's form data, the text as it is now; null (nothing to post) when
  // the text can't be written, so a post never goes without it.
  function doneBody() {
    const text = surface.getText();
    if (text === null) return null;
    const body = new FormData(editorForm);
    body.set('content', text);
    return body;
  }

  // The form posted natively (no submit event), only with a text to post.
  function submitChecked() {
    if (surface.getText() === null) {
      formSubmitting = false;
      showSaveFailed(null);
      return;
    }
    editorForm.submit();
  }

  // Flag form submission so pagehide beacon doesn't race with the POST
  editorForm?.addEventListener('submit', (e) => {
    // Done while the visual editor's files upload: once they are in.
    if (surface.uploading?.()) {
      e.preventDefault();
      if (!uploadWait) uploadWait = afterUploads('Saving once the files are uploaded.').then(() => { uploadWait = null; editorForm.requestSubmit(e.submitter); });
      return;
    }
    if (surface.getText() === null) {
      e.preventDefault();
      showSaveFailed(null);
      return;
    }
    if (unresolved() && !confirm('The text still has conflict markers (<<<<<<<, =======, >>>>>>>). Save anyway?')) {
      e.preventDefault();
      return;
    }
    handMerge = false;
    clearTimeout(autoSaveTimer);
    if (sectionHashEl?.value) {
      // Submit via fetch so we can handle conflicts in-place
      e.preventDefault();
      formSubmitting = true;
      // After any save still in flight, so the form carries its new hash;
      // the text read then (doneBody), not now: none if it can't be written.
      queueSave(() => {
        const body = doneBody();
        return body && fetch(editorForm.action, { method: 'POST', body, redirect: 'follow' });
      })
        .then(res => {
          if (!res) {
            formSubmitting = false;
            showSaveFailed(null);
          } else if (res.redirected && res.url.includes('conflict=1')) {
            formSubmitting = false;
            conflictInfo().then(info => {
              if (info) showConflictBanner(true, info);
              else if (info === null) editorForm.requestSubmit();
            });
          } else if (!res.ok && !res.redirected) {
            // Not written or not committed (a git that fails keeps the text
            // as the user's draft): said here, the text left as it is. A
            // redirect is only answered once saved, whatever the page after it.
            formSubmitting = false;
            showSaveFailed(res);
          } else {
            window.location.href = res.url;
          }
        })
        .catch(() => submitChecked());
    } else {
      formSubmitting = true;
    }
  });

  const leftDraft = document.getElementById('left-draft');
  if (leftDraft) {
    showConflictBanner(false, {
      left: { content: document.getElementById('left-draft-content').value, at: leftDraft.dataset.at },
      conflict: document.getElementById('left-draft-conflict')?.value,
    });
  }

  // Save file on navigation away if content has changed (no git commit)
  window.addEventListener('pagehide', () => {
    leftEditor = true;
    if (formSubmitting || !autoSaveUrl) return;
    // The banner up, or markers left: nothing is written, but the text is
    // kept for the next visit (keep_left), as for a save refused on leaving.
    const inConflict = sectionConflict || unresolved();
    // Nothing to save: the poll's leaving=1 alone, so others' editors stop
    // saying this one is open (a save on leaving says it too).
    const left = () => { if (pageHashUrl) fetch(`${pageHashUrl}?leaving=1`, { method: 'POST', keepalive: true }).catch(() => {}); };
    if (!inConflict && holds(lastSaved)) { left(); return; }
    const content = surface.getText();
    if (content === null || (!inConflict && content === lastSaved.content)) { left(); return; }
    clearTimeout(autoSaveTimer);
    const sent = mark(content);
    const data = new FormData();
    data.append('content', content);
    appendSaveFields(data);
    appendLeavingFields(data);
    if (inConflict) {
      data.append('keep_left', '1');
      fetch(autoSaveUrl, { method: 'POST', body: data, keepalive: true }).catch(() => {});
      return;
    }
    // Not a beacon: if the page comes back from the back/forward cache, this
    // answer still arrives and updates the hash, so the next save isn't
    // refused for the change this one made. keepalive outlives the page.
    fetch(autoSaveUrl, { method: 'POST', body: data, keepalive: true })
      .then(async res => {
        if (res.ok) return saved(res, sent);
        if (res.status === 409) showConflictBanner(false, await res.json().catch(() => ({})));
      })
      .catch(() => {});
  });

  // Rename… and Delete… of the ⋯ menu (the page's dialogs) leave the
  // editor: the text is saved first, the uploads waited for, so a rename
  // takes it along and a delete can be undone from history with it. A
  // text not saved (a conflict, markers left, a save that failed) keeps
  // the editor: the dialog closes and the note says why. Closed while it
  // waits (Cancel, Esc), nothing is sent; a second submit meanwhile is
  // ignored.
  for (const id of ['page-rename-dialog', 'page-delete-dialog']) {
    const dialog = document.getElementById(id);
    const form = dialog?.querySelector('form');
    let pending = false;
    form?.addEventListener('submit', async e => {
      e.preventDefault();
      if (pending || formSubmitting) return;
      pending = true;
      let aborted = false;
      const abort = () => { aborted = true; };
      dialog.addEventListener('close', abort);
      try {
        await afterUploads('Saving once the files are uploaded.');
        clearTimeout(autoSaveTimer);
        await autoSave();
      } finally {
        dialog.removeEventListener('close', abort);
        pending = false;
      }
      if (aborted || !dialog.open) return;
      if (!holds(lastSaved)) {
        dialog.close();
        note(`The text isn’t saved, so the page wasn’t ${id === 'page-rename-dialog' ? 'renamed' : 'deleted'}.`);
        return;
      }
      formSubmitting = true;
      form.submit();
    });
  }

  // ── Choosing the editor: markdown or visual (docs/spec/editor.md) ──────────

  // Every handler of the editor, on a surface, once per surface; they act
  // through `surface`, the live one (a hidden surface fires nothing).
  const previewScroller = previewPane.parentElement;
  // The left column's list of the text's headings (js/edittoc.js), made
  // again as the text, the surface or the window's width changes.
  const toc = editorToc(document.querySelector('.page-grid.editing .rail-toc'), () => (surface === visual
    ? visualHeadings(visualWrap.querySelector(':scope > .zv-host > .ProseMirror'), visual.editor) : markdownHeadings(md)));
  // The field's width changes with the window and the preview (F2): its
  // lines wrap anew.
  window.addEventListener('resize', () => toc());
  new ResizeObserver(() => toc()).observe(editorTextarea);
  function wire(s) {
    s.onInput(schedulePreview);
    s.onInput(() => toc());
    s.onInput(() => {
      saveDot.classList.add('unsaved');
      clearTimeout(autoSaveTimer);
      autoSaveTimer = setTimeout(autoSave, 2000);
    });
    // The markdown surface's own: the preview follows the window's scroll
    // over the text, and its caret.
    s.onScroll?.(() => {
      previewScroller.scrollTop = s.scrollRatio() * (previewScroller.scrollHeight - previewScroller.clientHeight);
    });
    s.onCaretMove?.(() => highlightPreviewBlock());
  }
  wire(md);

  // The note above the editor (#editor-note): why the page isn't in the
  // editor chosen, or that a choice wasn't kept.
  const editorNote = document.getElementById('editor-note');
  function note(text) {
    if (!editorNote) return;
    editorNote.textContent = text;
    editorNote.hidden = !text;
  }

  // The visual editor's uploads still running, waited for, the note
  // saying what waits (why); a file uploading is never left out of the
  // text by a switch, Done or a link followed.
  let uploadWait = null;
  async function afterUploads(why) {
    if (!surface.uploading?.()) return;
    note(why);
    await surface.uploadsDone();
    note('');
  }

  // The visual surface, made at its first use: its host after the
  // textarea, its toolbar first in its wrap (style.css), its text in the
  // wiki's locale (body's data-locale); null if it didn't load (the note
  // says so). Made once: a call while it loads gets the same promise (a
  // second surface would take the typing the first one's save never
  // sees); after a failed load, the next call tries again.
  let visual = null, visualWrap = null, visualTools = null, previewWasOn = previewAtStart, visualLoading = null;
  // The visual editor's toolbar is in the editor's bar (.edit-bar), as the
  // formatting bar is (style.css Editor layout).
  const editBar = document.querySelector('.edit-bar');
  // A phone's keyboard, where the browser doesn't resize the page for it
  // (iOS Safari), moves what is seen of the page without scrolling it: the
  // bar sticks that far down the window instead (--edit-bar-shift, its top).
  const seenPart = window.visualViewport;
  if (seenPart && editBar) {
    const follow = () => document.documentElement.style.setProperty('--edit-bar-shift', `${Math.max(0, Math.round(seenPart.offsetTop))}px`);
    seenPart.addEventListener('resize', follow);
    seenPart.addEventListener('scroll', follow);
  }
  function loadVisual() {
    visualLoading ||= makeVisual().then(v => { if (!v) visualLoading = null; return v; });
    return visualLoading;
  }
  async function makeVisual() {
    try {
      const { visualSurface } = await import('./visual/surface.js');
      visualWrap = document.createElement('div');
      visualWrap.className = 'zv-wrap';
      visualWrap.hidden = true;
      const host = document.createElement('div');
      host.className = 'zv-host page-content';
      visualWrap.append(host);
      editorForm.append(visualWrap);
      const kinds = (editorTextarea.dataset.embedKinds || '').split(',').map(k => k.trim()).filter(Boolean);
      // The editor's own toolbar buttons (visual/toolbar.js); follow is
      // Enter on a selected wikilink chip.
      const actions = {
        link: () => visual.editor.commands.openLinkDialog(),
        attach: () => visual.attach(),
        maketask: makeTasks,
        tasklist: () => { const t = visual.taskListTarget(); taskListDialog(t.field, t); },
        follow: followWikilink,
      };
      visual = visualSurface(host, { embedKinds: kinds, label: 'Page text', lang: document.body.dataset.locale || '',
        page: pageSlug, folder: editorTextarea.dataset.folder, actions });
      wire(visual);
      visualTools = visualWrap.querySelector(':scope > .zv-toolbar');
      visualTools.hidden = true;
      editBar.append(visualTools);
      return visual;
    } catch (e) {
      console.error('visual editor: not loaded', e);
      visualWrap?.remove();
      visualTools?.remove();
      visual = visualWrap = visualTools = null;
      note('The visual editor didn’t load, so this page is in markdown.');
      return null;
    }
  }

  // A chat page (frontmatter chat: true) stays in markdown.
  const isChat = text => {
    const front = text.match(/^---\r?\n([\s\S]*?)\r?\n---[ \t]*(\r?\n|$)/);
    return !!front && /^chat:\s*true\s*$/m.test(front[1]);
  };

  // The editor shown: next's text the current one's (so the unsaved dot
  // stays as it was), the other hidden, next focused. False when it can't:
  // the visual surface can't write its text (the banner says so), or can't
  // show this text (the note says why). chosen: the user's switch, kept
  // where they may keep a choice.
  function swapTo(next, { chosen = false } = {}) {
    if (next === surface) return true;
    if (surface.uploading?.()) { note('A file is still uploading: the page stays in the visual editor until it is in.'); return false; }
    const text = surface.getText();
    if (text === null) { showSaveFailed(null); return false; }
    if (next === visual) {
      if (isChat(text)) { note('A chat page is edited in markdown.'); return false; }
      try {
        visual.setText(text);
      } catch (e) {
        console.error('visual editor: the page could not be read', e);
        note('This page has text the visual editor can’t show safely, so it is in markdown.');
        return false;
      }
    } else {
      md.setText(text);
    }
    const kept = holds(lastSaved);
    if (chosen) note('');
    showSurface(next);
    if (kept) lastSaved = mark(lastSaved.content);
    next.focus();
    if (chosen) rememberChoice(next === md ? 'markdown' : 'visual');
    return true;
  }

  // Hide one surface, show the other, and make it the live one. The
  // preview is the markdown editor's: off in visual, back as it was.
  function showSurface(next) {
    const toVisual = next === visual;
    // From markdown as it opened, before any surface was settled, the
    // preview kept is the wide screen's (it wasn't shown while loading).
    if (toVisual && editorForm.dataset.surface) previewWasOn = previewScroller.classList.contains('visible');
    md.element.hidden = toVisual;
    visualWrap.hidden = visualTools.hidden = !toVisual;
    document.getElementById('format-bar').hidden = toVisual;
    document.getElementById('mobile-preview-btn')?.toggleAttribute('hidden', toVisual);
    previewScroller.classList.toggle('visible', !toVisual && previewWasOn);
    surface = editorSurface = next;
    editorForm.dataset.surface = toVisual ? 'visual' : 'markdown';
    showSwitch();
    toc(true);
    if (!toVisual) { fitText(); fetchPreview(); }
  }

  // A page that opened in visual stays in markdown after all (the load
  // failed, or something put it in markdown while it loaded): the textarea,
  // not shown while visual was on its way (style.css), is, with the preview
  // it would have had.
  function settleMarkdown() {
    if (editorForm.dataset.surface) return;
    editorForm.dataset.surface = 'markdown';
    showSwitch();
    if (previewWasOn && !previewScroller.classList.contains('visible')) togglePreview();
  }

  // Markdown, whatever was chosen (no choice kept), the note saying why.
  let markdownForced = false;
  // The visual editor chosen and still loading, nothing having put the
  // page in markdown since.
  const visualComing = () => editorTextarea.dataset.editor === 'visual' && !editorForm.dataset.surface && !markdownForced;
  function toMarkdown(why) {
    // Visual still loading won't come now: the note says why.
    const visualStopped = visualComing();
    markdownForced = true;
    if (surface === md) {
      settleMarkdown();
      if (visualStopped) note(why);
      return true;
    }
    if (!swapTo(md)) return false;
    note(why);
    return true;
  }

  // A text merged in (a save merged, Keep mine of changes left): the
  // visual surface's applyText, or markdown's if it can't show it.
  // False when neither can (the visual can't show it, nor hand its own text
  // to markdown): nothing is put in, and the text stays as the editor shows it.
  // opts: applyText's (marked: another user's change, shown where it landed).
  function applyMerged(text, opts = {}) {
    try {
      surface.applyText(text, opts);
    } catch (e) {
      console.error('visual editor: the merged text could not be read', e);
      if (!toMarkdown('This page has text the visual editor can’t show safely, so it is in markdown.')) return false;
      md.applyText(text, opts);
    }
    return true;
  }

  // The switch keeps the choice only where the page says it may
  // (data-editor-remember); only a 204 is kept (a redirect to /login, a
  // 403 or a 500 is not): else the swap holds for this page alone.
  async function rememberChoice(editor) {
    if (!('editorRemember' in editorTextarea.dataset)) return;
    const res = await fetch('/api/editor-choice', {
      method: 'POST', body: new URLSearchParams({ editor }), redirect: 'manual',
    }).catch(() => null);
    if (res?.status !== 204) note('Your choice of editor wasn’t remembered: it holds for this page only.');
  }

  // The switch between the editors, the same in both: the ⋯ menu's item
  // naming the other editor (#editor-switch-item), the one shown or, until
  // it is there, the one asked for: the last press, or the visual editor
  // the page opens in while it loads (no data-surface yet; pressed then,
  // markdown stays, as the user's choice). Markdown once any upload is in.
  // The last press wins: a swap still waiting (for the visual editor to
  // load, for uploads) is dropped when another press came after it.
  const switchItem = document.getElementById('editor-switch-item');
  let presses = 0, pressed = null;
  const askedVisual = () => pressed ?? (surface === visual || visualComing());
  async function switchEditor(toVisual) {
    const press = ++presses;
    pressed = toVisual;
    showSwitch();
    try {
      if (toVisual === (surface === visual)) {
        if (!toVisual && !editorForm.dataset.surface) {
          markdownForced = true;
          settleMarkdown();
          rememberChoice('markdown');
        }
        return;
      }
      if (toVisual) {
        if (await loadVisual() && press === presses) swapTo(visual, { chosen: true });
        return;
      }
      await afterUploads('Switching to markdown once the files are uploaded.');
      if (press === presses) swapTo(md, { chosen: true });
    } finally {
      if (press === presses) {
        pressed = null;
        showSwitch();
      }
    }
  }
  function showSwitch() {
    if (switchItem) switchItem.textContent = askedVisual() ? 'Edit as markdown' : 'Edit visually';
  }
  switchItem?.addEventListener('click', () => switchEditor(!askedVisual()));
  if (switchItem) switchItem.hidden = false;
  showSwitch();

  toc(true);

  // ── The reader's place (js/place.js) ──
  // A whole page's editor opens where its view was read (Edit kept the
  // place) once its surface is there, the caret at the start of that
  // block, and leaving it (Done, or any other way) keeps the place for
  // the view. The surface's blocks are counted as the view's: after the
  // frontmatter and the title, which the view shows elsewhere.
  function surfaceBlocks() {
    if (surface === visual) {
      const els = [...visualWrap.querySelectorAll(':scope > .zv-host > .ProseMirror > *')];
      let k = els[0]?.matches('.zv-box-frontmatter') ? 1 : 0;
      if (els[k]?.matches('h1')) k++;
      return els.slice(k).map(el => ({ ...elementBlock(el), at: () => visual.editor.view.posAtDOM(el, 0) }));
    }
    return markdownLineBlocks(md);
  }
  const editPath = new URL(editorForm.action, location.href).pathname;
  const wholePage = !document.getElementById('section-idx');   // a section's has its own (js/page.js)
  let placeSpot = wholePage ? takePlace(editPath, 'edit') : null;
  // The user's first scroll, key or click before it is applied (a slow
  // visual editor) drops it: nothing moves under them after that.
  const userActs = ['wheel', 'touchstart', 'keydown', 'pointerdown'];
  const dropPlace = () => { placeSpot = null; for (const t of userActs) window.removeEventListener(t, dropPlace, true); };
  if (placeSpot) for (const t of userActs) window.addEventListener(t, dropPlace, { capture: true, passive: true });
  function toPlace() {
    // After the frames the surface's focus and its title's room are set in.
    if (placeSpot) requestAnimationFrame(() => requestAnimationFrame(() => {
      const spot = placeSpot;
      dropPlace();
      if (!spot) return;
      const block = goToPlace(spot, surfaceBlocks());
      if (!block) return;
      if (surface === visual) visual.editor.commands.setTextSelection(block.at());
      else md.placeCaret(block.at());
    }));
  }
  if (wholePage) window.addEventListener('pagehide', () => keepPlace(editPath, 'view', surfaceBlocks()));

  // The editor chosen (data-editor): markdown is there at once; visual
  // once loaded, unless something has put the page in markdown since.
  if (editorTextarea.dataset.editor === 'visual') {
    loadVisual().then(v => {
      if (v && !markdownForced && surface === md && swapTo(v) && editorTextarea.dataset.cursor === 'end') v.focus({ atEnd: true });
    }).finally(() => {
      settleMarkdown();
      toPlace();
    });
  } else {
    toPlace();
  }
}

// The markdown surface's blocks (mdtext.js markdownBlocks) after its
// frontmatter and its # title (as mdtext.StripH1 leaves them out of the
// view), where its field shows them, measured in one go.
function markdownLineBlocks(md) {
  const lines = md.getText().split('\n');
  let body = 0;
  if (lines[0]?.trim() === '---') body = lines.findIndex((l, i) => i > 0 && l.trim() === '---') + 1;
  let starts = markdownBlocks(lines.slice(body)).map(i => i + body);
  const first = lines.findIndex((l, i) => i >= body && l.trim() !== '');
  if (starts[0] === first && /^#[ \t]+/.test(lines[first])) starts = starts.slice(1);
  const offsets = [];
  let pos = 0, n = 0;
  lines.forEach((line, i) => { if (i === starts[n]) { offsets.push(pos); n++; } pos += line.length + 1; });
  const at = md.measure(offsets);
  const topOf = k => (k < offsets.length ? at.top(k) : at.end()) ?? 0;
  return starts.map((start, k) => ({
    top: () => topOf(k),
    bottom: () => topOf(k + 1),
    print: markdownPrint(lines.slice(start, starts[k + 1] ?? lines.length).join('\n')),
    at: () => offsets[k],
  }));
}

export function togglePreview() {
  if (!previewPane || inVisual()) return;
  const showing = previewPane.parentElement.classList.toggle('visible');
  if (showing) fetchPreview();
}

// Mobile: the toolbar's Preview button toggles the stacked preview pane (F2
// doesn't exist on phones). Hidden on wide screens via .mobile-only.
document.getElementById('mobile-preview-btn')?.addEventListener('click', togglePreview);

async function fetchPreview() {
  if (!editorSurface || !previewPane?.parentElement.classList.contains('visible')) return;
  try {
    // The page, so the preview knows where its links are (a private page's).
    const page = (document.getElementById('editor-form')?.getAttribute('action') || '').replace(/^\/edit\//, '');
    const text = editorSurface.getText();
    const res = await fetch(page ? `/api/preview?page=${encodeURIComponent(decodeURIComponent(page))}` : '/api/preview', {
      method: 'POST',
      headers: { 'Content-Type': 'text/plain' },
      body: text,
    });
    // The page rendered by the server: renderMd, then defuseHTML (go/internal/render).
    putHtml(previewPane, trusted(await res.text()));
    // Where its boxes are in the text it shows (js/page.js ticks there).
    const marks = res.headers.get('Zone-Task-Marks') || '';
    previewPane.zoneMarks = { text, marks: marks ? marks.split(',').map(Number) : [] };
    localizeDates(previewPane);
    if (window.hljs) previewPane.querySelectorAll(HIGHLIGHT_CODE).forEach(el => hljs.highlightElement(el));
    renderFigures(previewPane);
    highlightPreviewBlock(true);
  } catch (_) { /* ignore */ }
}

// A click on the preview's idx-th checkbox ticks its item in the text, where
// the server said it is in the text the preview shows (js/page.js calls it).
// False when the text changed since: the preview that follows it is waited for.
export function tickPreviewBox(idx) {
  const shown = previewPane?.zoneMarks;
  if (!editorSurface?.toggleCheckboxAt || !shown || shown.text !== editorSurface.getText()) return false;
  const at = shown.marks[idx];
  const delta = editorSurface.toggleCheckboxAt(at);
  // A tick changes its line from the mark on (its stamp): the marks after it move.
  shown.marks = shown.marks.map(m => (m > at ? m + delta : m));
  shown.text = editorSurface.getText();
  return true;
}

let _lastHlLine = -1;

function highlightPreviewBlock(force) {
  if (!editorSurface?.caretOffset || !previewPane) return;
  const pos = editorSurface.caretOffset();
  const text = editorSurface.getText();
  const cursorLine = text.slice(0, pos).split('\n').length - 1;
  // selectionchange fires on every caret move — skip the (expensive) block
  // walk when the cursor is still on the same line and the preview is unchanged.
  if (!force && cursorLine === _lastHlLine) return;
  _lastHlLine = cursorLine;
  // The blocks started up to the caret's line (mdtext.js markdownBlocks).
  const blockIdx = markdownBlocks(text.split('\n')).filter(start => start <= cursorLine).length - 1;

  const blockEls = previewPane.querySelectorAll(
    ':scope > p, :scope > h1, :scope > h2, :scope > h3, :scope > h4, :scope > h5, :scope > h6, ' +
    ':scope > pre, :scope > ul, :scope > ol, :scope > blockquote, :scope > hr, :scope > table, ' +
    ':scope > div.math-display, :scope > div.mermaid-diagram'
  );
  blockEls.forEach(el => el.classList.remove('preview-hl'));
  if (blockIdx >= 0 && blockIdx < blockEls.length) {
    blockEls[blockIdx].classList.add('preview-hl');
  }
}

// ── Delete confirmation ───────────────────────────────────────────────────────

function getPrevPageUrl() {
  const hist = readTrail();
  const currentSlug = document.querySelector('.breadcrumb[data-slug]')?.dataset.slug;
  for (let i = hist.length - 1; i >= 0; i--) {
    if (hist[i].slug !== currentSlug) return hist[i].url || '/page/' + hist[i].slug;
  }
  return '/page/index';
}

function injectNextField(form) {
  const input = document.createElement('input');
  input.type = 'hidden';
  input.name = 'next';
  input.value = getPrevPageUrl();
  form.appendChild(input);
}

document.getElementById('page-delete-dialog')?.querySelector('form')?.addEventListener('submit', function () {
  injectNextField(this);
});

