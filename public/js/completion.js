import { sharingOn } from './sharing.js';
import { bareTaskId, fromNowhere, fromPage, inUserFolder, linkFor, mainHolds, spaceFolderOf, storeOf, toSlug } from './mdtext.js';
import { MAIN_SPACE, USER_MARK } from './layout.js';
import { composing } from './util.js';

// ── Link completion ───────────────────────────────────────────────────────────
// In a text field, `[[` offers pages, `[[task:` open tasks (with
// `tasks: true`, the editor) and `[text](` pages as /page/ links. One
// implementation for the editor and the task app's task fields (tasks.js). `page`
// (its slug, or a function giving it; '' for text that is on no page, such as
// a shared task's; null: unknown) says where the text is. On a page in a private folder
// (~/<user>/home/), or in a group's (<group>/), `[[` also offers a new page in that space: a
// link names a page of its own space by its name there, `[[idea|Idea]]` (newPageRels).
// What is offered is what every reader of the text sees: on a shared page no
// private page and no group's, on a group's page that group's and the shared
// ones: the others couldn't follow a link to anything else.

let wikiPages = null;   // page slugs, fetched once when first needed

const fields = [];      // the update() of every field with completion

let asked = 0;          // the page list asked for before a zone:sharing is dropped
let failed = false;     // it didn't come (a reload stopped by js/followsharing.js stops it too): asked for again when next needed

export function loadWikiPages() {
  if (wikiPages && !failed) return;
  wikiPages = [];
  failed = false;
  const mine = asked;
  fetch('/api/pages').then(r => r.json()).then(p => {
    if (mine !== asked) return;
    wikiPages = p;
    // `[[` typed before the list arrived: offer it now.
    fields.forEach(update => update(true));
  }, () => { if (mine === asked) failed = true; }).catch(() => {});
}

// Whether rel is one of the wiki's pages, as the list has them (none before
// it has come): a wikilink names the page as written where it is one
// (mdtext.js resolveLink, as the server's).
export const isWikiPage = rel => !!wikiPages?.includes(rel);

// Where the text of the page (its slug; '' or null: none known) resolves
// its links from (mdtext.js fromPage, fromNowhere).
export function linkFromPage(page) {
  return page ? fromPage(page) : fromNowhere();
}

// The page a task's text (its notes, a comment) completes as if on: one
// of the task's space (its "space") where that is a store's key and the
// dialog's List field still names the task's list
// (not moved), so offers are written and chosen as from there, as the
// server resolves its links; for a new task or one moved to another list
// one of that list's space (listStore: its choice's "store") where that
// is a store's key; else (a list without one) one of
// privateFolder (the user's) where the list chosen is private
// (isPrivate), '' (no page: the shared pages) for others.
export function taskTextPage(task, privateFolder, isPrivate, moved = false, listStore = '') {
  const space = moved || !task ? listStore : task.space;
  const page = space ? `${space}/task` : '';
  if (page && storeOf(page)?.key === space) return page;
  return isPrivate && privateFolder ? `${privateFolder}/task` : '';
}

// Open tasks for `[[task:` completion, fetched when first needed and again
// when older than a minute (tasks change in other tabs); `onLoad` runs when
// a fetch it started has come back.
let acTasks = null, acTasksAt = 0, acTasksLoading = false;

export function taskAcMatches(query, onLoad) {
  if (!acTasks || Date.now() - acTasksAt > 60000) {
    if (!acTasksLoading) {
      acTasksLoading = true;
      fetch('/api/tasks').then(r => r.json()).then(tasks => {
        acTasks = tasks; acTasksAt = Date.now();
      }).catch(() => {}).finally(() => { acTasksLoading = false; onLoad(); });
    }
    if (!acTasks) return [];
  }
  const q = query.trim().toLowerCase();
  const words = q.split(/\s+/).filter(Boolean);
  return acTasks
    .filter(t => t.id.startsWith(q) || words.every(w => t.title.toLowerCase().includes(w)))
    .sort((a, b) => (b.created_at || '').localeCompare(a.created_at || ''))
    .slice(0, 8)
    .map(t => ({
      value: bareTaskId(t.id).slice(0, 8),
      label: t.title,
      meta: [t.list, t.due_date && `due ${t.due_date}`].filter(Boolean).join(' · '),
    }));
}

// Who `@` can name on a page (its slug; '' for text on no page), so that
// they are told: asked of the server for each page when first needed and
// again when older than a minute; `onLoad` runs when a fetch it started has
// come back. Best first: a name that starts with what is typed, then one
// that holds it.
const mentionable = new Map();   // slug → { names, at, loading }
export function mentionMatches(slug, query, onLoad) {
  let m = mentionable.get(slug);
  if (!m) mentionable.set(slug, m = { names: [], at: 0, loading: false });
  if (!m.loading && Date.now() - m.at > 60000) {
    m.loading = true;
    fetch('/api/mentionable?page=' + encodeURIComponent(slug))
      .then(r => r.ok ? r.json() : { names: m.names })
      .then(d => { m.names = d.names || []; m.at = Date.now(); m.loading = false; onLoad(); })
      .catch(() => { m.loading = false; });
  }
  const q = query.toLowerCase();
  return [...m.names.filter(n => n.startsWith(q)), ...m.names.filter(n => !n.startsWith(q) && n.includes(q))]
    .slice(0, 8).map(n => ({ value: n, label: '@' + n }));
}

// Sharing mode turned on in another tab, this page kept (js/followsharing.js):
// the list may name pages not for sharing, so it is asked for again.
if (typeof document !== 'undefined') {
  document.addEventListener('zone:sharing', () => {
    asked++;
    if (!wikiPages) return;
    wikiPages = null;
    loadWikiPages();
    fields.forEach(update => update(true));   // an open list closes, till they have come
  });
}

// Emoji for `:name` completion: GitHub's gemoji table (vendored, MIT),
// fetched when first needed; `onLoad` runs when a fetch it started is back.
let emojiList = null, emojiLoading = false;

function loadEmoji(onLoad) {
  if (emojiList || emojiLoading) return;
  emojiLoading = true;
  fetch(new URL('../vendor/gemoji/emoji.json', import.meta.url)).then(r => r.json()).then(list => {
    emojiList = list;
  }).catch(() => {}).finally(() => { emojiLoading = false; onLoad(); });
}

// The emoji a shortcode names exactly (`+1`, `tada`), once the table is in.
function emojiNamed(name) {
  const n = name.toLowerCase();
  return emojiList?.find(e => e.aliases.includes(n))?.emoji || null;
}

// Best first: the exact name, one that starts with the query, then one
// containing it, then a tag (`:happy` finds 😀) or the description.
export function emojiMatches(query, onLoad) {
  if (!emojiList) { loadEmoji(onLoad); return []; }
  const q = query.toLowerCase();
  const rank = e =>
    e.aliases.includes(q) ? 0
    : e.aliases.some(a => a.startsWith(q)) ? 1
    : e.aliases.some(a => a.includes(q)) ? 2
    : e.tags.some(t => t.startsWith(q)) || e.description.startsWith(q) ? 3
    : e.description.includes(q) ? 4 : 5;
  return emojiList
    .map((e, i) => ({ e, r: rank(e), i }))
    .filter(x => x.r < 5)
    .sort((a, b) => a.r - b.r || a.i - b.i)
    .slice(0, 8)
    .map(({ e }) => {
      const name = e.aliases.find(a => a.startsWith(q)) || e.aliases.find(a => a.includes(q)) || e.aliases[0];
      return { value: e.emoji, label: `${e.emoji}  ${name}`, meta: e.description };
    });
}

// Inside code (a fence above the caret, or an open ` on its line): no emoji.
function inCode(before) {
  const fences = (before.match(/^ {0,3}(`{3,}[^`\n]*$|~~~)/gm) || []).length;
  const line = before.slice(before.lastIndexOf('\n') + 1);
  return fences % 2 === 1 || (line.match(/`/g) || []).length % 2 === 1;
}

// Page slugs to offer: those every reader of the text sees, as the
// wiki places them (mdtext.js inUserFolder, mainHolds). On a
// private page all the user sees; on a group's page the shared ones and
// that group's; on a shared page (or text on no page) the shared ones.
// where: { page (the text's page: its slug, '' for none, null: not known),
// folder (the editor's data-folder, or undefined) }.
function offered(where) {
  const slug = where.page;
  if (slug === null || inUserFolder(slug)) return wikiPages;
  const own = privateFolder(where);   // a group's folder here, or ''
  return wikiPages.filter(p => mainHolds(p) || own && p.startsWith(own + '/'));
}

// The folder of the private or the group's page being edited
// ("~/alice/home", "dev"), or '' (mdtext.js spaceFolderOf). The editor
// names its page's (data-folder).
function privateFolder(where) {
  if (where.folder !== undefined) return where.folder;
  return spaceFolderOf(where.page || '');
}

// `[[idea` on a private page or a group's: a new page in its folder. It comes first (so
// Enter makes it), unless what is typed names a page exactly: then that
// page stays first and the offer follows. Left out for a name that exists
// in the folder. After it, a new shared page of the name, as
// [[/main/idea|idea]] (the main space's, named from the top), left out where
// that page exists (it is among the pages found).
export function newPageOffers(q, found, where) {
  return linkValues(newPageRels(q, found, where), where);
}

// A wikilink names a page as written from where the text is (mdtext.js
// linkFor: the name inside its own space, "/<space>/…" elsewhere), so each
// page offered (its rel) is written so, shown by its rel; a page of no
// space's is left out.
function linkValues(items, where) {
  const f = linkFromPage(where.page);
  return items.flatMap(m => {
    if (typeof m !== 'string') return [m];
    const link = linkFor(f, '', m);
    return link ? [{ value: link, label: pageLabel(m) }] : [];
  });
}

// A page (its rel) as it is offered: a made space's with 👥 before it, for
// others read it (the server's list marks the same: access.MarkedAs); the
// main space's and a private space's as they are (mdtext.js spaceFolderOf,
// inUserFolder).
export function pageLabel(rel) {
  return spaceFolderOf(rel) && !inUserFolder(rel) ? `👥 ${rel}` : rel;
}

// newPageOffers' rels: `[[idea` on a page of a space but the main one offers
// a new page in that space (written by its name alone), then a new shared
// page, /main/idea; each left out where it is a page, as above.
function newPageRels(q, found, where) {
  const f = linkFromPage(where.page);
  const name = q.trim(), exact = toSlug(name);
  if (!f.spaced || f.key === MAIN_SPACE || !exact || /[|#]/.test(name) || name.startsWith('/')) return found;
  const slug = `${f.key}/${exact}`, sharedSlug = `${MAIN_SPACE}/${exact}`;
  const shared = wikiPages.includes(sharedSlug) ? [] : [{ value: `/${sharedSlug}|${name}`, label: `New shared page: ${name}`, meta: sharedSlug }];
  if (wikiPages.includes(slug)) return [...found, ...shared];
  const group = f.key.startsWith(USER_MARK) ? '' : f.key;
  const offer = { value: `${exact}|${name}`, label: group ? `New page for @${group}: ${name}` : `New private page: ${name}`, meta: slug };
  return found.includes(sharedSlug) ? [sharedSlug, offer, ...found.filter(p => p !== sharedSlug)] : [offer, ...shared, ...found];
}

// The pages offered that match q, the current space's first (its folder:
// privateFolder), at most eight.
export function pageMatches(q, where) {
  if (failed) loadWikiPages();
  const folder = privateFolder(where), mine = p => !!folder && p.startsWith(folder + '/');
  const found = offered(where).filter(p => p.includes(q.toLowerCase()));
  return [...found.filter(mine), ...found.filter(p => !mine(p))].slice(0, 8);
}

// cb when the page list has come (the visual editor's completion: `[[`
// typed before it did); returns what stops it.
export function onWikiPages(cb) {
  fields.push(cb);
  return () => { const i = fields.indexOf(cb); if (i >= 0) fields.splice(i, 1); };
}

// Where each of the offsets (ascending) is in the textarea, from its top
// and left, measured in one mirror div of its text: the caret's place, a
// line's (the markdown surface's measure).
export function textCoords(el, offsets) {
  const computed = window.getComputedStyle(el);
  const mirror = document.createElement('div');
  Object.assign(mirror.style, {
    position: 'absolute', visibility: 'hidden', whiteSpace: 'pre-wrap',
    wordWrap: 'break-word', overflow: 'hidden',
    boxSizing: computed.boxSizing,
    width: computed.width,
    paddingTop: computed.paddingTop, paddingRight: computed.paddingRight,
    paddingBottom: computed.paddingBottom, paddingLeft: computed.paddingLeft,
    // The field's borders, unseen, so its content box is as wide.
    borderStyle: 'solid', borderColor: 'transparent',
    borderTopWidth: computed.borderTopWidth, borderLeftWidth: computed.borderLeftWidth,
    borderRightWidth: computed.borderRightWidth, borderBottomWidth: computed.borderBottomWidth,
    fontFamily: computed.fontFamily, fontSize: computed.fontSize,
    fontWeight: computed.fontWeight, lineHeight: computed.lineHeight,
    letterSpacing: computed.letterSpacing,
  });
  const spans = [];
  let from = 0;
  for (const at of offsets) {
    mirror.append(el.value.slice(from, at));
    const span = document.createElement('span');
    span.textContent = '\u200b';
    mirror.append(span);
    spans.push(span);
    from = at;
  }
  document.body.appendChild(mirror);
  const coords = spans.map(span => ({ top: span.offsetTop, left: span.offsetLeft, height: span.offsetHeight }));
  document.body.removeChild(mirror);
  return coords;
}

// One option of the list: item (its label text or nodes), with its id;
// onPick(its value) on a click.
function optionOf(item, id, onPick) {
  const o = document.createElement('div');
  o.className = 'wikilink-ac-item';
  o.id = id;
  o.setAttribute('role', 'option');
  o.append(item.label);
  if (item.meta) {
    const meta = document.createElement('span');
    meta.className = 'wikilink-ac-meta';
    meta.textContent = item.meta;
    o.append(meta);
  }
  o.addEventListener('mousedown', () => onPick(item.value));
  return o;
}

// The list el placed below the line typed on (rect) if it fits in what is
// visible (a phone's keyboard: visualViewport), else above it; where neither
// holds it whole, on the roomier side, shortened; never over the line. How
// far it is scrolled itself stays (its own scroll places it again too).
// rect.minWidth: under a whole field (under), as wide as it.
function placeAt(el, rect) {
  const vv = window.visualViewport, scrolled = el.scrollTop;
  const top = vv ? vv.offsetTop : 0, bottom = top + (vv ? vv.height : window.innerHeight);
  el.style.maxHeight = '';
  el.style.minWidth = rect.minWidth ? `${rect.minWidth}px` : '';
  const h = el.offsetHeight, below = bottom - rect.bottom - 4, above = rect.top - top - 4;
  if (h <= below || below >= above) {
    el.style.top = `${rect.bottom}px`;
    if (h > below) el.style.maxHeight = `${Math.max(below, 40)}px`;
  } else {
    if (h > above) el.style.maxHeight = `${above}px`;
    el.style.top = `${rect.top - el.offsetHeight}px`;
  }
  el.style.left = `${Math.max(4, Math.min(rect.left, window.innerWidth - el.offsetWidth - 8))}px`;
  el.scrollTop = scrolled;
}

// Where a list goes that hangs under a whole field, not at its caret.
export function under(el) {
  const { top, bottom, left, width } = el.getBoundingClientRect();
  return { top, bottom, left, minWidth: width };
}

let listboxes = 0;

// Every list of what is offered for what is typed (the editors', the link
// dialog's, tags and people of the task app, the name fields): a listbox of
// items ({ value, label, meta }), each an option with an id; owner (the
// field typed in) names the one selected in aria-activedescendant.
// onPick(value) on a click or a key. inline: shown in
// place (in the link dialog), else floating at the line rectOf() gives,
// placed again when anything scrolls or what is visible changes (a phone's
// keyboard).
export function completionListbox(owner, { onPick, label = 'Suggestions', inline = false }) {
  const el = document.createElement('div');
  el.className = 'wikilink-ac';
  const id = el.id = `pick-menu-${++listboxes}`;   // no heading's id (elementids.go)
  el.setAttribute('role', 'listbox');
  el.setAttribute('aria-label', label);
  el.tabIndex = -1;   // a box that scrolls is a Tab stop otherwise
  el.addEventListener('mousedown', e => e.preventDefault());   // the field keeps the focus
  if (inline) Object.assign(el.style, { position: 'static', boxShadow: 'none', maxWidth: 'none' });
  // moved: the selection was moved by the arrows, so it is kept while the
  // text typed (show's) stays the same and it is listed; else the first match
  // is selected, or none where nothing is typed: Enter and Tab aren't the
  // list's then.
  let items = [], index = 0, rectOf = null, moved = false, text = '';
  const combo = owner.getAttribute('role') === 'combobox';

  function select(i) {
    index = i;
    [...el.children].forEach((o, k) => {
      o.classList.toggle('selected', k === i);
      o.setAttribute('aria-selected', String(k === i));
    });
    if (i < 0) { owner.removeAttribute('aria-activedescendant'); return; }
    owner.setAttribute('aria-activedescendant', el.children[i].id);
    el.children[i].scrollIntoView({ block: 'nearest' });
  }

  function pick(value) {
    moved = false;
    onPick(value);
  }

  function show(next, typed, rectFn) {
    if (!next.length) { hide(); return; }
    const keep = moved && typed === text ? items[index]?.value : undefined;
    text = typed;
    items = next;
    el.replaceChildren(...items.map((m, i) => optionOf(m, `${id}-${i}`, pick)));
    // Over a modal dialog only what is in it shows.
    if (!el.isConnected) (inline ? owner.after(el) : (owner.closest('dialog') || document.body).append(el));
    owner.setAttribute('aria-controls', id);
    if (combo) owner.setAttribute('aria-expanded', 'true');
    if (rectFn && !rectOf) follow(true);
    rectOf = rectFn;
    place();
    const kept = items.findIndex(m => m.value === keep);
    moved = kept >= 0;
    select(moved ? kept : typed ? 0 : -1);
  }

  function follow(on) {
    const how = on ? 'addEventListener' : 'removeEventListener';
    window[how]('scroll', place, true);
    window.visualViewport?.[how]('resize', place);
    window.visualViewport?.[how]('scroll', place);
  }

  const place = () => { const rect = rectOf?.(); if (rect) placeAt(el, rect); };

  function hide() {
    if (rectOf) follow(false);
    rectOf = null;
    el.remove();
    items = [];
    moved = false;
    if (owner.getAttribute('aria-controls') !== id) return;   // another list of the field's is open
    owner.removeAttribute('aria-activedescendant');
    owner.removeAttribute('aria-controls');
    if (combo) owner.setAttribute('aria-expanded', 'false');
  }

  // A keydown while it is open: the arrows move, Enter picks (Tab too, but
  // in place, where it goes on to the next field), Esc closes it and no
  // more. Whether the key was the list's; an input method's never is, nor
  // Shift+Tab, which goes back a field and leaves what is typed.
  function key(e) {
    if (!el.isConnected || composing(e) || (e.key === 'Tab' && e.shiftKey)) return false;
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      moved = true;
      select((e.key === 'ArrowDown' ? index + 1 : Math.max(index, 0) - 1 + items.length) % items.length);
    } else if (index >= 0 && (e.key === 'Enter' || (e.key === 'Tab' && !inline))) pick(items[index].value);
    else if (e.key === 'Escape') hide();
    else return false;
    e.preventDefault();
    return true;
  }

  return { show, hide, key, get open() { return el.isConnected; }, get marked() { return items[index]?.value; } };
}

// Attach link completion to a textarea or input. Keys: ↑/↓ move, Enter or
// Tab insert (the event's default is prevented, so later handlers can skip
// it), Esc closes. Returns { update }, for text inserted by script.
// `:name` (two letters or more, after a space or at the start) offers
// emoji, and a whole `:name:` turns into its emoji: the file holds the
// character itself, not the shortcode. For a signed-in name, `@` offers who can be
// named there (mentionMatches): the readers of the page, who are told by it;
// not with mentions false (a task's title tells no one).
export function linkAutocomplete(ta, { tasks = false, page = null, mentions = true } = {}) {
  loadWikiPages();
  const list = completionListbox(ta, { onPick: insert });
  let mode = 'wikilink';
  // Where the completion closed by a tap in the text starts, or null.
  let dismissed = null;

  // [kind, query] at the caret, or [null] outside a link.
  function context() {
    const before = ta.value.slice(0, ta.selectionStart);
    const w = before.match(/\[\[([^\][\n]*)$/);
    // `[[tasks:` embeds a task list: no page to complete there.
    if (w && /^tasks:/i.test(w[1])) return [null];
    if (w) return tasks && /^task:/i.test(w[1]) ? ['task', w[1].slice(5)] : ['wikilink', w[1]];
    // [label]( then what looks like a page path (no space, no closing paren)
    const m = before.match(/\[[^\]]*\]\(([^()\n]*)$/);
    if (m && (m[1] === '' || /^[/a-z0-9_-]/i.test(m[1]))) return ['mdlink', m[1].replace(/^\/page\//, '')];
    // @ and the start of a name, after a space, a bracket or a line's start
    // (not a mail address's @), as the server reads a mention. Not where
    // the text's page isn't known, nor for whoever has no name (a visitor).
    const at = before.match(/(?:^|[\s(\[{>,;:])@([a-z0-9-]*)$/i);
    if (at && mentions && named() && slugNow() !== null && !inCode(before)) return ['mention', at[1]];
    // Not after a letter or digit, so "Note:", 10:30 and http: don't open it.
    const e = before.match(/(?:^|[\s([{"'*_~>])(:([a-z0-9_+-]{2,}))$/i);
    if (e && !inCode(before)) return ['emoji', e[2]];
    return [null];
  }

  // Who is signed in has a name (<body data-user>); a visitor has none.
  const named = () => !!document.body.dataset.user;

  // The page the text is on ('' for none, null: not known).
  const slugNow = () => typeof page === 'function' ? page() : page;

  // Where the text is, for the pages offered: its page and its folder.
  const where = () => ({ page: slugNow(), folder: ta.dataset.folder });

  // typed: false where a script set the text and told the field with a
  // plain input event, no inputType (another user's change landing,
  // replaceChangedLines): a :name: before the caret then was not just
  // closed by her, and stays as it is.
  function update(onlyIfFocused = false, typed = true) {
    if (onlyIfFocused && document.activeElement !== ta) return;
    if (typed && completeShortcode()) return;
    const [kind, q] = context();
    // Sharing mode: no list of pages or tasks before two letters are typed.
    if (!kind || (kind !== 'emoji' && kind !== 'mention' && sharingOn() && q.trim().length < 2)) { list.hide(); return; }
    mode = kind;
    const matches = kind === 'task' ? taskAcMatches(q, () => update(true))
      : kind === 'emoji' ? emojiMatches(q, () => update(true))
      : kind === 'mention' ? mentionMatches(slugNow() || '', q, () => update(true))
      : kind === 'wikilink' ? newPageOffers(q, pageMatches(q, where()), where())
      : pageMatches(q, where()).map(rel => ({ value: rel, label: pageLabel(rel) }));
    // Closed by a tap in the text: not again for the same completion.
    if (matches.length && dismissed !== anchor()) { dismissed = null; list.show(matches, kind + q, caretLine); } else list.hide();
  }

  // `:tada:` typed out (the closing colon just now): replace it with 🎉.
  function completeShortcode() {
    const pos = ta.selectionStart;
    if (pos !== ta.selectionEnd || ta.value[pos - 1] !== ':') return false;
    const before = ta.value.slice(0, pos);
    const m = before.match(/(?:^|[\s([{"'*_~>])(:([a-z0-9_+-]+):)$/i);
    if (!m || inCode(before)) return false;
    const emoji = emojiNamed(m[2]);
    if (!emoji) return false;
    ta.setSelectionRange(pos - m[1].length, pos);
    document.execCommand('insertText', false, emoji);
    list.hide();
    return true;
  }

  // The caret's line in the window.
  function caretLine() {
    const rect = ta.getBoundingClientRect(), [at] = textCoords(ta, [ta.selectionStart]);
    const height = parseFloat(window.getComputedStyle(ta).lineHeight) || 20;
    // The line is centred on the caret's text, which is shorter than it.
    const top = rect.top + ta.clientTop + at.top + (at.height - height) / 2 - ta.scrollTop;
    return { top, bottom: top + height, left: rect.left + at.left };
  }

  // Where the completion being typed starts (its `[[`, `(`, `@` or `:`).
  function anchor() {
    const before = ta.value.slice(0, ta.selectionStart);
    if (mode === 'mdlink') return before.lastIndexOf('(');
    if (mode === 'emoji') return before.lastIndexOf(':');
    if (mode === 'mention') return before.lastIndexOf('@');
    return before.lastIndexOf('[[');
  }

  // Replace what was typed of the link with the chosen page or task.
  function insert(value) {
    const pos = ta.selectionStart;
    if (mode === 'mdlink') {
      ta.setSelectionRange(ta.value.lastIndexOf('(', pos - 1) + 1, pos);
      document.execCommand('insertText', false, '/page/' + value);
    } else if (mode === 'emoji') {
      ta.setSelectionRange(ta.value.lastIndexOf(':', pos - 1), pos);
      document.execCommand('insertText', false, value);
    } else if (mode === 'mention') {
      // The name, and a space where none follows: typing goes on after it.
      ta.setSelectionRange(ta.value.lastIndexOf('@', pos - 1), pos);
      document.execCommand('insertText', false, '@' + value + (/^\s/.test(ta.value.slice(pos)) ? '' : ' '));
    } else {
      ta.setSelectionRange(ta.value.lastIndexOf('[[', pos), pos);
      document.execCommand('insertText', false, mode === 'task' ? `[[task:${value}]]` : `[[${value}]]`);
    }
    list.hide();
  }

  // Out of every completion: the next one opens wherever it starts.
  ta.addEventListener('input', () => { if (!context()[0]) dismissed = null; });
  ta.addEventListener('input', e => update(true, !!e.inputType));
  // A tap or click in the text closes the list (a phone has no Escape) until
  // a new completion is started or the field is left. A finger's scroll or
  // long press is no tap: it ends in pointercancel, not click. The
  // completion is taken at the press, before the tap moves the caret.
  let pressed = null;
  ta.addEventListener('pointerdown', () => { pressed = list.open ? anchor() : null; });
  ta.addEventListener('pointercancel', () => { pressed = null; });
  ta.addEventListener('click', () => {
    if (list.open && pressed !== null) { dismissed = pressed; list.hide(); }
    pressed = null;
  });
  // Delay so a mousedown on a list item fires first.
  ta.addEventListener('blur', () => { dismissed = null; setTimeout(list.hide, 150); });
  ta.addEventListener('keydown', list.key);
  fields.push(update);
  // What an input event does for the completion, without one (Tell's `@`,
  // put in with the text): forget a dismissal outside a completion, offer.
  function refresh() {
    if (!context()[0]) dismissed = null;
    update(true);
  }

  return { update, refresh };
}
