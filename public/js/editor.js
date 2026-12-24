import TasksCore from '../tasks-core.js';
import { openTasksEdit } from '../tasks.js';
import { localDate, localizeDates, showToast, whileUsed } from './util.js';
import { readTrail, sheetWidth, widerThanText } from './chrome.js';
import { markdownSurface } from './surface-markdown.js';
import { taskListDialog } from './tasklist.js';
import { linkFromAnywhere, markdownBlocks, wikilinkHref } from './mdtext.js';
import { isWikiPage, linkFromPage } from './completion.js';
import { elementBlock, goToPlace, keepPlace, markdownPrint, takePlace } from './place.js';
import { editorToc, markdownHeadings, visualHeadings } from './edittoc.js';
import { HIGHLIGHT_CODE, renderFigures } from './figures.js';
import { editSync, POLL_EVERY } from './editsync.js';
import { pageCopies } from './editcopy.js';
import { editorCalls, notAllowed } from './editorcalls.js';
import { html, putHtml, trusted } from './html.js';
import { sendWrite } from './pagewrite.js';
import { ICONS } from './icons.js';
import { scrollHint } from './scrollhint.js';

// ── Editor ────────────────────────────────────────────────────────────────────

// A banner's words, behind the warning sign.
const warning = words => html`${ICONS.warning} ${words}`;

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
    ownUndo: true,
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
    // From this page, as the server links it; a link that names no page leads nowhere.
    let { href } = wikilinkHref(wlText, linkFromPage(pageSlug), isWikiPage);
    if (href === null) return;
    if (href.startsWith('#')) href = new URL(editorForm.action).pathname.replace(/^\/edit\//, '/page/') + href;
    await sync.follow(href);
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

  // Live changes (docs/spec/editor.md): what the editor asks every POLL_EVERY
  // while the tab is in front and used (js/editsync.js's poll).
  const pageHashUrl = editorForm?.action.replace('/edit/', '/api/page-hash/');
  const calls = editorCalls(pageHashUrl);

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
    const at = sync.mark(null);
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
    const source = linkFromAnywhere(pageSlug);
    const description = source && `From ${source}`;
    const ref = it => `[[task:${it.id.slice(0, 8)}]]`;
    const replaceWithRefs = created => {
      const text = inline ? ref(items[0])
        : items.map(it => (it.id ? it.prefix + ref(it) : it.line)).join('\n');
      const original = inline ? block.lines[0] : block.lines.join('\n');
      const placed = block.replace(text);
      const msg = created.length === 1 ? `Task “${todo[0].title}” created` : `${created.length} tasks created`;
      showToast(msg, async () => {
        // Not allowed: the tasks are still there, and so is their reference.
        const why = await notAllowed(await calls.deleteTasks(created));
        if (why) { showToast(why); return; }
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
          if (tasks.some(t => !t) || !sync.holds(at)) {
            const ids = tasks.filter(Boolean).map(t => t.id);
            if (ids.length) calls.deleteTasks(ids);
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
    let why = '';
    for (const it of todo) {
      const q = TasksCore.parseQuickAdd(it.text, today);
      const body = { title: q.title, tags: q.tags, start_date: q.start_date, due_date: q.due_date, description };
      const res = await calls.makeTask(body).catch(() => null);
      if (!res?.ok) { why = await notAllowed(res); break; }
      it.id = (await res.json()).id;
      it.title = q.title;
      created.push(it.id);
    }
    // Typed on while the tasks were being created: the range is stale.
    if (created.length < todo.length || !sync.holds(at)) {
      if (created.length) await calls.deleteTasks(created);
      showToast(created.length < todo.length ? why || 'Could not create the task'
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
  // A save's fields, [name, value] pairs, as the form data posted.
  const formOf = pairs => {
    const data = new FormData();
    for (const [name, value] of pairs) data.append(name, value);
    return data;
  };
  const inputPair = id => {
    const el = document.getElementById(id);
    return el ? [el.name, el.value] : null;
  };
  // The form's hidden inputs, kept as the saves leave them, so Done's
  // post (new FormData(editorForm)) sends the same hash and section.
  function putFields(changed) {
    if ('hash' in changed) sectionHashEl.value = changed.hash;
    if ('start' in changed) {
      sectionStartEl.value = changed.start;
      sectionEndEl.value = changed.end;
    }
    if ('heading' in changed) sectionHeadingEl.value = changed.heading;
    if ('leftBase' in changed) document.getElementById('left-draft-base')?.remove();
  }
  // The saves, the live changes and the merges: their state and decisions
  // in js/editsync.js, the page's elements and requests here; the copy of
  // a text not yet saved kept in this browser under the page's name
  // (js/editcopy.js: none for a visitor, or without a save URL).
  const copies = autoSaveUrl ? pageCopies()?.editor(new URL(autoSaveUrl).pathname.replace(/^\/api\/save\//, '')) : null;
  const sync = editSync({
    copies,
    surface: () => surface,
    clock: { setTimeout: (fn, ms) => setTimeout(fn, ms), clearTimeout: id => clearTimeout(id) },
    transport: {
      // eslint-disable-next-line no-restricted-syntax -- the form names its user (editor_user)
      save: (pairs, { keepalive, signal }) => fetch(autoSaveUrl, { method: 'POST', body: formOf(pairs), keepalive, signal }),
      hash: calls.hash,
      leaving: calls.leaving,
      // Done's form (and a link's), posted with the text.
      post: (text, { signal }) => {
        const body = new FormData(editorForm);
        body.set('content', text);
        // eslint-disable-next-line no-restricted-syntax -- the form names its user (editor_user)
        return fetch(editorForm.action, { method: 'POST', body, redirect: 'follow', signal });
      },
    },
    ui: {
      dot: unsaved => saveDot.classList.toggle('unsaved', unsaved),
      mergeNote,
      editing: editingNote,
      applyMerged,
      fields: putFields,
      conflict: showConflictBanner,
      saveFailed: showSaveFailed,
      saveFailedGone: () => document.getElementById('save-failed')?.remove(),
      toMarkdown,
      reload: () => window.location.reload(),
      go: url => { window.location.href = url; },
      resubmit: () => editorForm.requestSubmit(),
      submitChecked,
    },
    page: {
      hash: sectionHashEl?.value,
      hasHashField: !!sectionHashEl,
      isNew: !!document.getElementById('editor-new'),
      leftBase: inputPair('left-draft-base'),
      user: inputPair('editor-user'),
      linkFields: ['space-new-on', 'space-new-slug'].map(inputPair).filter(Boolean),
      section: sectionStartEl
        ? { start: sectionStartEl.value, end: sectionEndEl.value, idx: sectionIdxEl.value, heading: sectionHeadingEl.value }
        : null,
      canSave: !!autoSaveUrl,
      canPoll: !!pageHashUrl,
      editPath: editorForm && new URL(editorForm.action).pathname,
      viewPath: editorForm && new URL(editorForm.action).pathname.replace(/^\/edit\//, '/page/'),
    },
  });

  // The note under Done for 5 s: whose changes came in (by: "" not known).
  function mergeNote(by) {
    const note = document.getElementById('merge-note');
    if (!note) return;
    note.textContent = by ? `Merged ${by}’s changes` : 'Merged changes made meanwhile';
    note.hidden = false;
    clearTimeout(note.timer);
    note.timer = setTimeout(() => { note.hidden = true; }, 5000);
  }

  // Back from the back/forward cache: asked again.
  window.addEventListener('pageshow', e => sync.shown(e.persisted));
  // Asked once on opening too, so who else is editing shows at once.
  if (pageHashUrl) { whileUsed(sync.poll, POLL_EVERY); sync.poll(); }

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

  // A change that clashes with yours: Reload theirs (yours goes into the
  // page's history first), Keep mine (theirs is in git already), or, for a
  // whole page, Merge by hand (the lines with git's markers); what each
  // sends and does with the answer is js/editsync.js's.
  // info.left: changes the user left here in conflict (the save on leaving
  // the page was refused), offered with the same choices, for the whole page.
  // info.unread: the page changed, but asking what clashed failed.
  // While it shows the text is read-only (js/editsync.js), which it says.
  // Shown once, by js/editsync.js, which this answers the banner's handle.
  function showConflictBanner(info) {
    const banner = document.createElement('div');
    banner.className = 'conflict-banner';
    const msg = document.createElement('span');
    putHtml(msg, warning(info.left
      ? `You left changes here (${info.left.at}) that clash with a change made since.`
      : info.unread
        ? 'This page was changed, and Zonewiki couldn’t read it just now to show what clashed. Try Done again.'
        : (info.by ? `${info.by} changed the same lines` : 'This page was changed') + ' while you were editing.'));
    const readOnly = document.createElement('span');
    readOnly.textContent = 'The text can’t be changed until you choose.';
    banner.append(msg, ' ', readOnly);
    const actions = document.createElement('span');
    actions.className = 'conflict-actions';
    putHtml(actions, html`<button type="button" class="btn btn-small" id="conflict-reload">Reload theirs</button>${
      info.conflict ? html`<button type="button" class="btn btn-small" id="conflict-merge">Merge by hand</button>` : ''
    }<button type="button" class="btn btn-small" id="conflict-overwrite">Keep mine</button>`);
    banner.append(actions);
    // Above the formatting bar, the line read kept where it is in the
    // window: the browser's scroll anchoring doesn't take a read-only field
    // (no editable caret), so the field's move is scrolled away here; at
    // the window's top, as the browser would, the text moves down.
    const body = editorForm.closest('.editor-body');
    const top = body.getBoundingClientRect().top;
    body.before(banner);
    const moved = body.getBoundingClientRect().top - top;
    if (moved && window.scrollY > 0) window.scrollBy(0, moved);
    // One choice at a time: the banner's buttons wait while one's request
    // runs, and come back if it ends with the banner still up.
    const choice = fn => async () => {
      const buttons = actions.querySelectorAll('button');
      for (const b of buttons) b.disabled = true;
      try { await fn(); } finally { for (const b of buttons) b.disabled = false; }
    };
    document.getElementById('conflict-reload').addEventListener('click', choice(sync.reloadTheirs));
    document.getElementById('conflict-merge')?.addEventListener('click', choice(sync.mergeByHand));
    document.getElementById('conflict-overwrite').addEventListener('click', choice(sync.keepMine));
    return {
      async say(what, res) {
        if (what === 'setAside') {
          // A refusal's words (pageFailed's plain text), such as a page
          // changed between the set aside and the reload.
          const plain = (res?.headers.get('Content-Type') || '').startsWith('text/plain');
          const said = plain && [400, 403, 409, 413, 507].includes(res.status) ? (await res.text().catch(() => '')).trim() : '';
          putHtml(msg, warning(said || 'Zonewiki couldn’t set your text aside (its log says why). Your text is still here.'));
        } else if (what === 'unmerged') {
          putHtml(msg, warning('Zonewiki couldn’t merge your text with theirs just now. Your text is still here.'));
        } else {
          putHtml(msg, warning('This section isn\u2019t in the page as it was any more, so nothing was overwritten. '
            + 'Reload theirs keeps your text in the page\u2019s history.'));
        }
      },
      remove: () => banner.remove(),
    };
  }

  // A save that wasn't saved (Done, a link, an auto-save): a banner where
  // the conflict banner goes, with the refusal's words when the answer is
  // one (pageFailed's plain text, not a proxy's HTML page). res null:
  // nothing was sent (the visual editor couldn't write its text). why
  // 'signedOut': the session has ended (the login page, or a 401);
  // 'unreachable': no answer (in time). It goes at the next save that
  // succeeds.
  async function showSaveFailed(res, why) {
    const plain = (res?.headers.get('Content-Type') || '').startsWith('text/plain');
    const said = plain && [400, 403, 409, 413, 507].includes(res.status) ? (await res.text().catch(() => '')).trim().replace(/^Not saved: /, '') : '';
    document.getElementById('save-failed')?.remove();
    const banner = document.createElement('div');
    banner.id = 'save-failed';
    banner.className = 'conflict-banner';
    banner.setAttribute('role', 'alert');
    const reason = {
      signedOut: 'you’re no longer signed in. Log in again in another tab, then come back here.',
      unreachable: 'Zonewiki couldn’t be reached.',
    }[why] || said || 'Zonewiki couldn’t write the page (its log says why).';
    putHtml(banner, warning('Not saved: ' + reason + ' Your text is still here.'));
    editorForm.closest('.editor-body').before(banner);   // above the formatting bar
  }

  // The form posted natively (no submit event), only with a text to post.
  function submitChecked() {
    if (surface.getText() === null) {
      sync.leaving(false);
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
    if (sync.unresolved() && !confirm('The text still has conflict markers (<<<<<<<, =======, >>>>>>>). Save anyway?')) {
      e.preventDefault();
      return;
    }
    // Posted by js/editsync.js when a hash is held (conflicts handled in
    // place), else natively.
    if (sync.done()) e.preventDefault();
  });

  const leftDraft = document.getElementById('left-draft');
  if (leftDraft) {
    sync.leftDraft({
      left: { content: document.getElementById('left-draft-content').value, at: leftDraft.dataset.at },
      conflict: document.getElementById('left-draft-conflict')?.value,
    });
  }

  // Save file on navigation away if content has changed (no git commit)
  window.addEventListener('pagehide', () => sync.leave());
  // Closing the tab (or leaving) with text not confirmed saved: the
  // browser's own "Leave site?" first, since a save that fails as the tab
  // closes can't be tried again from it. It prevents most losses (phones
  // mostly don't show it, the user can leave anyway); a tab closed anyway
  // keeps its text in the copy kept in the browser (editcopy.js).
  window.addEventListener('beforeunload', e => {
    if (!sync.unconfirmed()) return;
    e.preventDefault();
    e.returnValue = '';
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
      if (pending || sync.isLeaving()) return;
      pending = true;
      let aborted = false;
      const abort = () => { aborted = true; };
      dialog.addEventListener('close', abort);
      try {
        await afterUploads('Saving once the files are uploaded.');
        sync.cancelTimer();
        await sync.autoSave();
      } finally {
        dialog.removeEventListener('close', abort);
        pending = false;
      }
      if (aborted || !dialog.open) return;
      if (!sync.saved()) {
        dialog.close();
        note(`The text isn’t saved, so the page wasn’t ${id === 'page-rename-dialog' ? 'renamed' : 'deleted'}.`);
        return;
      }
      sync.leaving(true);
      form.submit();
    });
  }

  // ── Choosing the editor: markdown or visual (docs/spec/editor.md) ──────────

  // Every handler of the editor, on a surface, once per surface; they act
  // through `surface`, the live one (a hidden surface fires nothing).
  const previewScroller = previewPane.parentElement;
  // The right column's list of the text's headings (js/edittoc.js), made
  // again as the text, the surface or the window's width changes.
  const toc = editorToc(document.querySelector('.page-grid.editing .rail-toc'), () => (surface === visual
    ? visualHeadings(visualWrap.querySelector(':scope > .zv-host > .ProseMirror'), visual.editor) : markdownHeadings(md)),
  () => surface.focus({ preventScroll: true }));
  // The field's width changes with the window and the preview (F2): its
  // lines wrap anew.
  window.addEventListener('resize', () => toc());
  new ResizeObserver(() => toc()).observe(editorTextarea);
  function wire(s) {
    s.onInput(schedulePreview);
    s.onInput(() => toc());
    s.onInput(() => sync.typed());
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
  let visual = null, visualWrap = null, visualTools = null, visualHint = null, previewWasOn = previewAtStart, visualLoading = null;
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
      visualHint = scrollHint(visualTools);
      return visual;
    } catch (e) {
      console.error('visual editor: not loaded', e);
      visualWrap?.remove();
      visualHint?.remove();
      visualTools?.remove();
      visual = visualWrap = visualTools = visualHint = null;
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
    const kept = sync.saved();
    if (chosen) note('');
    showSurface(next);
    sync.swapped(kept);
    next.focus();
    if (chosen) rememberChoice(next === md ? 'markdown' : 'visual');
    return true;
  }

  // The sheet in visual as wide as the page's view has it, by the view's
  // rule (js/chrome.js): found out as visual comes and as the window is
  // resized, so it never moves while someone types. Null: in markdown.
  let fitSheet = null;
  window.addEventListener('resize', () => fitSheet?.());
  // A block in the editor is only as wide as the text, so copies of the wide
  // ones are measured, set as the view sets them.
  function hasWideBlock() {
    const text = visualWrap.querySelector(':scope > .zv-host > .ProseMirror');
    const copies = document.createElement('div');
    copies.className = 'page-content';
    copies.append(...[...text.querySelectorAll(':scope > pre, :scope > .tableWrapper > table')].map(b => b.cloneNode(true)));
    visualWrap.append(copies);
    const wide = widerThanText(copies);
    copies.remove();
    return wide;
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
    const sheet = editorForm.closest('.page-col');
    fitSheet = toVisual ? sheetWidth(sheet, hasWideBlock) : null;
    if (fitSheet) fitSheet(); else sheet.classList.remove('sheet-wide');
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
    const res = await sendWrite('/api/editor-choice', {
      body: new URLSearchParams({ editor }), redirect: 'manual',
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
    const res = await sendWrite(page ? `/api/preview?page=${encodeURIComponent(decodeURIComponent(page))}` : '/api/preview', {
      headers: { 'Content-Type': 'text/plain' },
      body: text,
    });
    if (!res.ok) return;   // a refusal is no rendered page: the preview stays as it was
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
  return '/';   // the wiki's home, wherever its layout keeps it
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

