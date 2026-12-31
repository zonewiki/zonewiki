import { askJson, closeOnBackdropClick, hashTarget, localizeDates, pageOfHref, pagePreviewPath } from './util.js';
import { html, putHtml, trusted } from './html.js';
import { ICONS, named, placeLabel } from './icons.js';
import { sharingOn } from './sharing.js';
import { readTrail } from './chrome.js';
import { revealElement } from './fold.js';
import { renderFigures } from './figures.js';
import { acceptsWhere, opensAsHome, queryWhere, queryWords, withFilter } from './mdtext.js';

// ── Search modal ──────────────────────────────────────────────────────────────

const searchModal    = document.getElementById('search-modal');
const modalFilter    = document.getElementById('modal-filter');
const modalPageList  = document.getElementById('modal-page-list');
const modalSort      = document.getElementById('modal-sort');
const modalUnlinked  = document.getElementById('modal-unlinked');
const modalCM        = document.getElementById('modal-content-matches');
const modalChips     = [...document.querySelectorAll('#search-modal .search-chip')];
const modalWhere     = document.getElementById('modal-where');
const modalPart      = document.getElementById('modal-part');

let modalPages = null;
let modalLinksPart = false;   // its link counts lack those of a page that couldn't be read
let modalActiveIdx = -1;
let modalCMTimer = null;
let modalCMSeq = 0;

closeOnBackdropClick(searchModal);

// Whether content matches are found by meaning too (SemanticStatus): the page
// says how it was when rendered, each /api/search how it is now. A dot with
// its help says it (Search mode in docs/spec/navigation.md); off and failed,
// which have no words here, show nothing, nor does a search without an answer.
const searchMode = document.getElementById('search-mode');
const searchModeHelp = document.getElementById('search-mode-help');
const SEARCH_MODES = {
  on: 'Results are found by their words and by meaning.',
  indexing: 'The wiki is still being indexed for search by meaning. Until that is done, results are found by their words only.',
};

function showSearchMode(state) {
  if (!searchMode) return;
  const words = SEARCH_MODES[state];
  if (!words) {
    searchModeHelp.hidePopover?.();   // an older browser has none
    if (searchMode.contains(document.activeElement)) modalFilter.focus();
  }
  searchMode.dataset.state = state || '';
  searchModeHelp.textContent = words || '';
}
showSearchMode(searchMode?.dataset.state);

// Whether an answer of /api/search may lack results, or the page list links
// in its counts, as a part of the wiki couldn't be read (saySearchPart in
// go/internal/web/retrievalweb.go), a refused search too, which then has no
// results. Any other failed answer throws.
const lacksResults = res => res.headers.has('Zone-Search-Part');
async function resultsOf(res) {
  if (res.ok) return res.json();
  if (lacksResults(res)) return [];
  throw new Error(`the search answered ${res.status}`);
}

// saySearchPart: the line el says so, or nothing. A line that stays isn't
// written again, or a screen reader would read it out at each search.
function saySearchPart(el, part) {
  const words = part ? "A part of the wiki couldn't be read just now, so some results may be missing." : '';
  if (el.textContent !== words) el.textContent = words;
}

// Whether the title list goes by link counts that lack some: as Unlinked only
// has it, or sorted by them (which only the list without a query is).
const listLacksLinks = () => modalLinksPart && (modalUnlinked.checked || !modalFilter.value.trim() && modalSort.value === 'links-desc');

// A press on the dot or its explanation leaves the typing in the field.
searchMode?.addEventListener('mousedown', e => e.preventDefault());

export function openSearchModal() {
  if (!searchModal) return;
  const opens = !searchModal.open;
  searchModal.showModal();
  modalFilter.focus();
  modalFilter.select();
  if (!modalPages || opens && modalLinksPart) loadModalPages();
}

// Sharing mode turned on in another tab, this page kept (js/followsharing.js):
// what was found before may name pages not for sharing. It closes, and the
// server is asked again.
let modalAsked = 0;
document.addEventListener('zone:sharing', () => {
  if (!searchModal) return;
  searchModal.close();
  modalAsked++;
  modalCMSeq++;
  clearTimeout(modalCMTimer);
  clearTimeout(modalPreviewTimer);
  modalPages = modalPreviewFor = null;
  modalPreviewCache.clear();
  for (const el of [modalPageList, modalCM, modalPreview]) el?.replaceChildren();
});

async function loadModalPages() {
  try {
    const mine = modalAsked;
    const res = await fetch('/api/pages-list');
    const pages = await res.json();
    if (mine !== modalAsked || !res.ok) return;
    modalPages = pages;
    modalLinksPart = lacksResults(res);
    const marked = modalVisibleItems()[modalActiveIdx];   // stays so in a list loaded again
    renderModalList(modalPages);
    applyModalControls();
    const at = modalVisibleItems().findIndex(i => i === marked || marked?.dataset.slug && i.dataset.slug === marked.dataset.slug);
    if (at >= 0) setModalActive(at);
  } catch (_) {}
}

function renderModalList(pages) {
  putHtml(modalPageList, html`${pages.map(p => html`\
<li class="page-list-item${p.special ? ' page-list-special' : ''}${p.visited ? ' page-list-visited' : ''}" data-title="${p.title.toLowerCase()}" data-slug="${p.slug}" data-links="${p.links}" data-mtime="${p.mtime}">\
<a href="${p.href || `/page/${p.slug}`}">${placeLabel(p.sign, p.title)}</a>\
<span class="page-item-right">\
${p.private ? html`<span class="lock" title="Private: only you see this page">${named('private', 'Private')}</span>` : ''}\
${p.group ? html`<span class="lock" title="${p.space}: its members see this page">${named('people', 'Shared')}</span>` : ''}\
<span class="page-slug"><bdi>${p.slug}</bdi></span></span></li>`)}`);
}

// visitedPages: the views visited in this tab (the trail js/chrome.js keeps,
// its user's alone), the latest first, as entries of the list, each with
// the title, address and place's sign it had at the visit. Not the view on
// screen, nor the modules' own pages, which the sidebar has: home, Notes,
// /tasks and where the Tasks link goes, and your private home.
function visitedPages() {
  const here = document.querySelector('.breadcrumb[data-slug]')?.dataset.slug;
  const tasksHref = document.querySelector('.module-link[data-module="tasks"]')?.getAttribute('href');
  return readTrail().reverse()
    .filter(p => p.slug !== here && !['/notes', '/tasks', tasksHref].includes(p.slug)
      && !opensAsHome(String(p.slug)) && (p.url || '').split('?')[0] !== tasksHref)
    .map(p => ({ title: String(p.title || p.slug), sign: p.sign, slug: String(p.slug), href: p.url || `/page/${p.slug}`, links: '', mtime: '', visited: true }));
}

function sectionLabel(text) {
  const li = document.createElement('li');
  li.className = 'section-label';
  li.textContent = text;
  return li;
}

function modalVisibleItems() {
  const pages = Array.from(modalPageList.querySelectorAll('.page-list-item:not(.hidden)'));
  const cards = Array.from(modalCM.querySelectorAll('.search-result-card'));
  return [...pages, ...cards];
}

function setModalActive(idx) {
  modalPageList.querySelectorAll('.page-list-item').forEach(i => i.classList.remove('active'));
  modalCM.querySelectorAll('.search-result-card').forEach(i => i.classList.remove('active'));
  const items = modalVisibleItems();
  modalActiveIdx = items.length ? Math.max(0, Math.min(idx, items.length - 1)) : -1;
  if (modalActiveIdx >= 0) {
    items[modalActiveIdx].classList.add('active');
    items[modalActiveIdx].scrollIntoView({ block: 'nearest' });
  }
  queueModalPreview(items[modalActiveIdx]);
}

// ── Search preview ───────────────────────────────────────────────────────────
// On wide screens the search modal shows the highlighted result on the right:
// a page from its section on (/api/page-preview, the matched words marked as
// on the opened page), a task or other entry as its result card.
const modalPreview = document.getElementById('modal-preview');
const modalPreviewWide = matchMedia('(min-width: 1100px)');
const modalPreviewCache = new Map();
let modalPreviewTimer = null, modalPreviewFor = null;

function queueModalPreview(item) {
  if (!modalPreview || !modalPreviewWide.matches) return;
  clearTimeout(modalPreviewTimer);
  modalPreviewTimer = setTimeout(() => showModalPreview(item), 80);
}

async function showModalPreview(item) {
  const link = item && (item.matches('a') ? item : item.querySelector('a[href]'));
  const href = link?.getAttribute('href') || '';
  if (href === modalPreviewFor) return;
  modalPreviewFor = href;
  if (!href) { modalPreview.replaceChildren(); return; }
  const page = pageOfHref(href);
  if (!page) {
    // A task, the tasks, a built-in page: the result card says enough.
    const card = document.createElement('div');
    card.className = 'search-preview-card';
    card.append(...[...link.childNodes].map(n => n.cloneNode(true)));
    modalPreview.replaceChildren(card);
    return;
  }
  const { slug, hash, url } = page;
  let data = modalPreviewCache.get(slug);
  if (!data) {
    const mine = modalAsked;
    data = await askJson(pagePreviewPath(slug));
    if (mine !== modalAsked) return;
    if (!data) {
      if (modalPreviewFor === href) modalPreview.replaceChildren();
      return;
    }
    modalPreviewCache.set(slug, data);
  }
  if (modalPreviewFor !== href) return;   // the highlight moved on meanwhile
  const title = document.createElement('h2');
  title.className = 'search-preview-title';
  title.textContent = data.title;
  const body = document.createElement('div');
  body.className = 'page-content';
  body.dataset.rendered = '';
  putHtml(body, trusted(data.html));   // renderMd, then defuseHTML
  localizeDates(body);
  modalPreview.replaceChildren(title, body);
  const marks = markTerms(body, url.searchParams.getAll('hl').filter(Boolean));
  const anchor = hash && body.querySelector(`[data-pid="${CSS.escape(hash)}"]`);
  const target = anchor || marks[0];
  modalPreview.scrollTop = target
    ? target.getBoundingClientRect().top - modalPreview.getBoundingClientRect().top + modalPreview.scrollTop - 12
    : 0;
  renderFigures(body, () => target);
}

modalFilter?.addEventListener('input', applyModalControls);
// With an empty query the list is a quick switcher, so it opens on the most
// recently edited pages. A sort picked from the dropdown is remembered.
const MODAL_SORT_KEY = 'zone-search-sort';   // stays at Sign out (stays in js/editcopy.js)
try {
  const saved = localStorage.getItem(MODAL_SORT_KEY);
  if (modalSort && saved && [...modalSort.options].some(o => o.value === saved)) modalSort.value = saved;
} catch (_) {}
modalSort?.addEventListener('change', () => {
  try { localStorage.setItem(MODAL_SORT_KEY, modalSort.value); } catch (_) {}
  applyModalControls();
});
modalUnlinked?.addEventListener('change', applyModalControls);

// ── Filters ──────────────────────────────────────────────────────────────────
// The chips (All, Pages, Tasks, Notes) and the Where menu write their
// operator into the query (is:, in:), replacing the one there, and follow
// the query as it is typed: the query is what filters, on the server and
// in the title list, so a filter is seen and can be typed or shared too.
modalChips.forEach(chip => chip.addEventListener('click', () => {
  setModalFilter('is', chip.dataset.kind);
}));
modalWhere?.addEventListener('change', () => setModalFilter('in', modalWhere.value));

function setModalFilter(op, value) {
  modalFilter.value = withFilter(modalFilter.value.trim(), op, value);
  modalFilter.focus();
  applyModalControls();
}

// showModalFilters: the chips and the Where menu as the query says (a chip
// pressed for one kind, All for none; the menu blank for a place it has
// not, or several).
function showModalFilters(w) {
  const kind = w.kinds.length === 1 ? w.kinds[0] : w.kinds.length ? null : '';
  modalChips.forEach(c => c.setAttribute('aria-pressed', String(c.dataset.kind === kind)));
  if (modalWhere) {
    const place = w.places.length === 1 ? w.places[0] : '';
    if (w.places.length > 1 || ![...modalWhere.options].some(o => o.value === place)) modalWhere.selectedIndex = -1;
    else modalWhere.value = place;
  }
}

// whereOf: a title-list entry's kind and place (its in, as the server's
// PlaceName says it: private/<name> for a private space's page), as the
// server's acceptsWhere has a doc's; a built-in page has neither and is
// left out by any filter.
function whereOf(p) {
  return { kind: p.note ? 'note' : 'page', place: p.in };
}

modalFilter?.addEventListener('keydown', e => {
  if (e.key === 'Enter') {
    const item = modalVisibleItems()[modalActiveIdx];
    const target = item?.tagName === 'A' ? item : item?.querySelector('a');
    if (target) { e.preventDefault(); window.location.href = target.href; }
  } else if (e.key === 'ArrowDown') {
    e.preventDefault(); setModalActive(modalActiveIdx < 0 ? 0 : modalActiveIdx + 1);
  } else if (e.key === 'ArrowUp') {
    e.preventDefault(); setModalActive(Math.max(0, modalActiveIdx - 1));
  }
});

function fuzzyScore(pattern, str) {
  const p = pattern.toLowerCase();
  const s = str.toLowerCase();
  let pi = 0, score = 0, run = 0;
  const indices = [];
  for (let si = 0; si < s.length && pi < p.length; si++) {
    if (s[si] === p[pi]) {
      run++;
      score += run;
      if (si === 0) score += 8;
      else if ('-/ _'.includes(s[si - 1])) score += 4;
      indices.push(si);
      pi++;
    } else {
      run = 0;
    }
  }
  return pi === p.length ? { score, indices } : null;
}

// str as Html, each run of the characters at indices in a <mark>.
function highlightIndices(str, indices) {
  const set = new Set(indices);
  const runs = [];
  for (let i = 0; i < str.length;) {
    let j = i;
    while (j < str.length && set.has(j) === set.has(i)) j++;
    runs.push(set.has(i) ? html`<mark>${str.slice(i, j)}</mark>` : str.slice(i, j));
    i = j;
  }
  return html`${runs}`;
}

// How well q matches a page in the title list: the better of its title and
// its file name (the slug's last part, scored on its own, so a file name
// starting with the query counts as a match at the start). A match that
// only reaches into folder names (".../2026-05-26_alex-1on1/prep") is
// weaker, so it scores FOLDER_PENALTY less. `field` says which was matched
// ('title' or 'slug'), `indices` where in it, for the highlighting.
const FOLDER_PENALTY = 6;

// fuzzyScore for several query words: each must match within one word of s,
// and all must match; the scores add up. Matching the whole input as one
// letter sequence let "alex again" find "A-dd a-l-e-rt e-x-porter t-a-g
// h-a-ndl-i-n-g" spread over a long title and nothing better.
function wordsScore(words, s) {
  const parts = [...s.matchAll(/[\p{L}\p{N}]+/gu)];
  let score = 0;
  const indices = new Set();
  for (const w of words) {
    let best = null;
    for (const part of parts) {
      const m = fuzzyScore(w, part[0]);
      if (m && (!best || m.score > best.score)) best = { score: m.score, at: part.index, indices: m.indices };
    }
    if (!best) return null;
    score += best.score;
    best.indices.forEach(i => indices.add(i + best.at));
  }
  return { score, indices: [...indices].sort((a, b) => a - b) };
}

function titleMatch(q, p) {
  const words = q.match(/[\p{L}\p{N}]+/gu) || [];
  const match = words.length > 1 ? (s => wordsScore(words, s)) : (s => fuzzyScore(q, s));
  const ts = match(p.title);
  const file = p.slug.slice(p.slug.lastIndexOf('/') + 1);
  const fs = match(file);
  if (ts && (!fs || ts.score >= fs.score)) return { ...ts, field: 'title' };
  const offset = p.slug.length - file.length;
  if (fs) return { score: fs.score, indices: fs.indices.map(i => i + offset), field: 'slug' };
  const ss = match(p.slug);
  return ss ? { ...ss, score: ss.score - FOLDER_PENALTY, field: 'slug' } : null;
}

// Equal fuzzy scores are common: every title starting with the query gets
// the same one. Then the page most likely meant comes first, not the
// alphabetical order: notes last (a user's, in their own folder: the
// server's note flag; temporary, often titled by their
// file name), then pages in fewer folders (a top-level page is the main page
// for a name), then the shorter name, which the query covers more of. So
// "alex" puts "Alex Morgan" before "Alex 1:1 Kickoff" (three folders
// down) and the note "alex_prep".
function tieBreak(p, field) {
  return {
    quicknote: p.note ? 1 : 0,
    depth: p.slug.split('/').length - 1,
    len: (field === 'title' ? p.title : p.slug).length,
  };
}

function applyModalControls() {
  if (!modalPages) return;
  const raw = modalFilter.value.trim();
  const q = queryWords(raw);
  const sort = modalSort.value;
  const unlinked = modalUnlinked.checked;
  const where = queryWhere(raw);
  showModalFilters(where);
  const filtered = Object.values(where).some(list => list.length);
  const passes = p => {
    if (!filtered) return true;
    if (p.builtin) return false;
    const { kind, place } = whereOf(p);
    return acceptsWhere(where, kind, place);
  };

  if (raw) {
    // Fuzzy mode: score, rank by quality, render with highlights. A query
    // of only filters (#tag, -word) has no words for titles: no title hits.
    const scored = [];
    for (const p of (q ? modalPages : [])) {
      if (unlinked && p.links !== 0 || !passes(p)) continue;
      const best = titleMatch(q, p);
      if (!best) continue;
      scored.push({ p, ...best, ...tieBreak(p, best.field) });
    }
    scored.sort((a, b) => b.score - a.score || a.quicknote - b.quicknote
                          || a.depth - b.depth || a.len - b.len);
    putHtml(modalPageList, html`${scored.slice(0, 200).map(({ p, indices, field }) => {
      const title = field === 'title' ? highlightIndices(p.title, indices) : p.title;
      const slug  = field === 'slug'  ? highlightIndices(p.slug,  indices) : p.slug;
      return html`<li class="page-list-item" data-title="${p.title.toLowerCase()}" data-slug="${p.slug}" data-links="${p.links}" data-mtime="${p.mtime}">\
<a href="${p.href || `/page/${p.slug}`}">${title}</a>\
<span class="page-item-right"><span class="page-slug"><bdi>${slug}</bdi></span></span></li>`;
    })}`);
  } else {
    // No query: static list, sort by dropdown, filter by unlinked checkbox.
    // Sort the data first and render once (no post-render DOM shuffling).
    // Deleted Pages (`special`) comes first, whatever the sort; the other
    // built-in pages (Tasks, Notes) are modules, in the sidebar, so
    // only typing lists them. "Unlinked only" looks for orphan pages, so it
    // leaves them all out.
    const special = unlinked ? [] : modalPages.filter(p => p.special);
    const sorted = modalPages
      .filter(p => !p.builtin && !(unlinked && p.links > 0))
      .sort((a, b) => {
        if (sort === 'title-desc') return b.title.toLowerCase().localeCompare(a.title.toLowerCase());
        if (sort === 'mtime-desc') return b.mtime - a.mtime;
        if (sort === 'links-desc') return b.links - a.links;
        return a.title.toLowerCase().localeCompare(b.title.toLowerCase());
      });
    // The pages visited come first, under every sort, not for "Unlinked
    // only". Sharing mode lists nothing before anything is typed.
    const visited = unlinked || sharingOn() ? [] : visitedPages();
    renderModalList(sharingOn() ? [] : [...visited, ...special, ...sorted.slice(0, 200)]);
    if (visited.length) {
      modalPageList.children[visited.length]?.before(sectionLabel('Pages'));
      modalPageList.prepend(sectionLabel('Recently visited'));
    }
  }

  setModalActive(raw ? 0 : -1);

  // Content matches get the raw query: the server applies the operators.
  clearTimeout(modalCMTimer);
  if (raw.length >= 2) {
    // Short: the server answers in a few tens of ms, so the wait is what you feel.
    modalCMTimer = setTimeout(() => fetchModalContentMatches(raw), 150);
  } else {
    // Drop a request still in flight, or its results would come back
    // under the now (nearly) empty filter.
    modalCMSeq++;
    saySearchPart(modalPart, listLacksLinks());
    modalCM.innerHTML = '';
    modalCM.classList.add('hidden');
  }
}

const MODAL_RESULTS = 15;  // searchLimit in go/internal/wiki/retrieval.go

async function fetchModalContentMatches(q) {
  const seq = ++modalCMSeq;
  // "Unlinked only" applies to content matches too: the server filters
  // before it cuts the list, so the 15 results are all unlinked pages.
  const unlinked = modalUnlinked.checked ? '&unlinked=1' : '';
  let mode = null, part = false, results = [];   // what a failed answer shows
  try {
    // One more than shown: if it comes back, there are more for /search.
    const res = await fetch(`/api/search?q=${encodeURIComponent(q)}${unlinked}&limit=${MODAL_RESULTS + 1}`);
    results = await resultsOf(res);
    mode = res.headers.get('X-Zone-Semantic');
    part = lacksResults(res);
  } catch (_) {}
  // Asked once the body is read, as a newer answer may have come meanwhile;
  // then all of this one at once, so that no results stand without their line.
  if (seq !== modalCMSeq) return;  // stale response — discard
  showSearchMode(mode);
  saySearchPart(modalPart, part || listLacksLinks());
  const more = results.length > MODAL_RESULTS
    && html`<a class="search-more" href="/search?q=${encodeURIComponent(q)}${unlinked}">All results →</a>`;
  putHtml(modalCM, results.length ? html`<p class="section-label">Content matches</p>${
    results.slice(0, MODAL_RESULTS).map(r => html`\
<a class="search-result-card" href="${r.href}"><span class="result-title">${r.title}</span>\
<span class="result-meta">${placeLabel(r.sign, r.meta)}</span><p>${trusted(r.excerpt)}</p></a>`)  // textsearch.Excerpt escapes, <mark> around matches
  }${more}` : html``);
  modalCM.classList.toggle('hidden', !results.length);
  // Re-clamp active index now that content cards are in the pool, or gone;
  // with no title match the first content match is highlighted (Enter opens it).
  if (modalActiveIdx >= 0 || modalFilter.value.trim()) setModalActive(Math.max(0, modalActiveIdx));
}

// ── Notes filter ────────────────────────────────────────────────────────────
// The Notes page's filter box runs the search (/api/search?notes=1: the
// same ranking, query syntax, excerpts and on-page highlights) over quicknote
// notes only. Matches show in ranked order with their excerpt, linking to
// the section that matched; an empty box restores the newest-first list.
// The query lives in ?q=, so Back returns to the filtered list. Enter opens
// the first match, Esc clears the box (a second Esc leaves it).

(function initNotesFilter() {
  const input = document.getElementById('notes-filter');
  const list = document.querySelector('.notes-list');
  if (!input || !list) return;
  const countEl = document.getElementById('notes-filter-count');
  const items = [...list.children];
  const bySlug = new Map(items.map(li => [li.dataset.slug, li]));
  const empty = document.createElement('p');
  empty.className = 'notes-filter-empty';
  empty.textContent = 'No note matches.';
  empty.hidden = true;
  const part = document.createElement('p');
  part.className = 'search-part';
  part.setAttribute('role', 'status');
  list.before(part);
  list.after(empty);
  let seq = 0, timer = null;

  function reset(li) {
    li.hidden = false;
    li.querySelector('a').href = `/page/${li.dataset.slug}`;
    li.querySelector('.note-excerpt')?.remove();
  }

  function remember(q) {
    const url = new URL(location.href);
    if (q) url.searchParams.set('q', q); else url.searchParams.delete('q');
    history.replaceState(history.state, '', url);
  }

  async function apply() {
    const q = input.value.trim();
    const mine = ++seq;
    remember(q);
    if (!q) {
      items.forEach(li => { reset(li); list.appendChild(li); });
      empty.hidden = true;
      countEl.textContent = '';
      saySearchPart(part, false);
      return;
    }
    let results, lacks;
    try {
      const res = await fetch(`/api/search?notes=1&limit=1000&q=${encodeURIComponent(q)}`);
      lacks = lacksResults(res);
      results = await resultsOf(res);
    } catch (_) { return; }
    if (mine !== seq) return;   // a newer query is on its way
    saySearchPart(part, lacks);
    items.forEach(li => { reset(li); li.hidden = true; });
    let shown = 0;
    for (const r of results) {
      const li = bySlug.get(r.slug);
      if (!li) continue;
      li.hidden = false;
      li.querySelector('a').href = r.href;
      if (r.excerpt) {
        const ex = document.createElement('div');
        ex.className = 'note-excerpt';
        putHtml(ex, trusted(r.excerpt));   // textsearch.Excerpt escapes, <mark> around matches
        li.appendChild(ex);
      }
      list.appendChild(li);   // ranked order
      shown++;
    }
    empty.hidden = shown > 0;
    countEl.textContent = shown ? `${shown} of ${items.length}` : '';
  }

  input.addEventListener('input', () => { clearTimeout(timer); timer = setTimeout(apply, 150); });
  input.addEventListener('keydown', e => {
    if (e.key === 'Enter') {
      const first = [...list.children].find(li => !li.hidden);
      if (first) { e.preventDefault(); location.href = first.querySelector('a').href; }
    } else if (e.key === 'Escape') {
      e.preventDefault();
      if (input.value) { input.value = ''; apply(); } else input.blur();
    }
  });
  if (input.value.trim()) apply();
}());

// ── Search highlights ─────────────────────────────────────────────────────────
// A page opened from a search result carries the words that matched as
// ?hl=… (search.matched_words: as written in the page, stems, typos and
// phrases already resolved). They are marked in the article, a bar shows
// "word · 2 of 5" with ↑ ↓ ×, n/N step through them and Esc clears them.
// Code blocks (highlight.js rewrites them) and task list embeds are left alone.

function initSearchHighlights() {
  const article = document.querySelector('article.page-content');
  const terms = new URLSearchParams(location.search).getAll('hl').map(t => t.trim()).filter(Boolean);
  if (!article || !terms.length) return;
  const marks = markTerms(article, terms);
  if (!marks.length) return;
  searchHighlightBar(article, marks, terms);
}

// Mark every whole-word occurrence of the terms in root (<mark class=
// "search-hl">), skipping code and task list embeds; returns the marks in order.
function markTerms(root, terms) {
  // No terms (a page matched by its title): nothing to mark. An empty
  // pattern would match everywhere.
  if (!terms.length) return [];
  const escape = t => t.replace(/[.*+?^${}()|[\]\\]/g, '\\$&').replace(/\s+/g, '\\s+');
  const alternatives = [...terms].sort((a, b) => b.length - a.length).map(escape).join('|');
  const re = new RegExp(`(?<![\\p{L}\\p{N}])(?:${alternatives})(?![\\p{L}\\p{N}])`, 'giu');
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT, {
    acceptNode: n => n.parentElement.closest('pre, script, style, .tasks-app, .section-folded-label, .math, .mermaid-diagram')
      ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT,
  });
  const nodes = [];
  while (walker.nextNode()) nodes.push(walker.currentNode);
  const marks = [];
  for (const node of nodes) {
    const text = node.nodeValue;
    const found = [...text.matchAll(re)];
    if (!found.length) continue;
    const frag = document.createDocumentFragment();
    let at = 0;
    for (const m of found) {
      frag.append(text.slice(at, m.index));
      const mark = document.createElement('mark');
      mark.className = 'search-hl';
      mark.textContent = m[0];
      frag.append(mark);
      marks.push(mark);
      at = m.index + m[0].length;
    }
    frag.append(text.slice(at));
    node.replaceWith(frag);
  }
  return marks;
}

function searchHighlightBar(article, marks, terms) {
  const bar = document.createElement('div');
  bar.className = 'search-hl-bar';
  bar.setAttribute('role', 'status');
  putHtml(bar, html`<span class="search-hl-terms"></span><span class="search-hl-count"></span>\
<button type="button" data-step="-1" title="Previous (N)" aria-label="Previous match">${ICONS.up}</button>\
<button type="button" data-step="1" title="Next (n)" aria-label="Next match">${ICONS.down}</button>\
<button type="button" data-clear title="Clear highlights (Esc)" aria-label="Clear highlights">${ICONS.close}</button>`);
  bar.querySelector('.search-hl-terms').textContent = terms.map(t => `“${t}”`).join(' ');
  document.body.append(bar);

  let current = -1;
  const show = (i, scroll = true) => {
    marks[current]?.classList.remove('current');
    current = (i + marks.length) % marks.length;
    marks[current].classList.add('current');
    bar.querySelector('.search-hl-count').textContent = `${current + 1} of ${marks.length}`;
    revealElement(marks[current]);
    if (scroll) marks[current].scrollIntoView({ block: 'center' });
  };
  const clear = () => {
    for (const mark of marks) mark.replaceWith(mark.textContent);
    article.normalize();
    bar.remove();
    window.removeEventListener('keydown', onKey, true);
    // As the address is now: a task list may have changed its part (js/taskview.js).
    const url = new URL(location.href);
    url.searchParams.delete('hl');
    history.replaceState(history.state, '', url);
  };
  // In the capture phase, so n doesn't also reach a task list embed's "new task",
  // nor this Esc its "clear the selection": the first Esc clears only the highlights.
  const onKey = e => {
    if (e.ctrlKey || e.metaKey || e.altKey || document.querySelector('dialog[open], .presentation-overlay, .sidebar.over, .rail.open')) return;
    if (e.target.closest?.('input, textarea, select, [contenteditable]')) return;
    if (e.key === 'n' || e.key === 'N') {
      e.preventDefault();
      e.stopImmediatePropagation();
      show(current + (e.key === 'n' ? 1 : -1));
    } else if (e.key === 'Escape') {
      e.preventDefault();
      e.stopImmediatePropagation();
      clear();
    }
  };
  window.addEventListener('keydown', onKey, true);
  bar.addEventListener('click', e => {
    const btn = e.target.closest('button');
    if (!btn) return;
    if (btn.hasAttribute('data-clear')) clear();
    else show(current + Number(btn.dataset.step));
  });

  // Start at the first match in the section the link opened (the browser has
  // already scrolled there), else at the first match, scrolled into view.
  const target = hashTarget(location.hash);
  const inSection = target
    ? marks.findIndex(m => target.compareDocumentPosition(m) & Node.DOCUMENT_POSITION_FOLLOWING) : -1;
  show(inSection >= 0 ? inSection : 0, inSection < 0);
}

document.addEventListener('DOMContentLoaded', initSearchHighlights);
