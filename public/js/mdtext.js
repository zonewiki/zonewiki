import { INDEX_PAGE, MAIN_SPACE, NO_SPACE_NAMES, PERSONAL_SPACE, SPACES, SPACE_NAME_RE, USER_MARK, USER_NAME_RE } from './layout.js';

// ── Text functions the browser shares with the server ───────────────────────
// Each one here does in the browser what a function of the server does (named
// at each): a slug, a heading's id, a wikilink's parts, which lines are
// checkboxes, a tick. No DOM and no import but layout.js, so Node runs them:
// tests/test_text_parity.py holds each against the server's answers on the
// same texts (go/testdata/golden.json.gz, which go/internal/web/golden_test.go holds the
// Go side to). Change one side and that test fails until the other follows.

// ── Slugs, headings, wikilinks ───────────────────────────────────────────────

// mdtext.ToSlug: each part between "/" lowercase, runs of anything but
// [a-z0-9_] a hyphen; a "~" kept only first in the part after spaces at the
// top: the whole of it where the users' folder has it (spaces/~/alice), and
// first in a name there no folder has (spaces/~alice).
export function toSlug(name) {
  const parts = [];
  for (const part of name.trim().split('/')) {
    let p = part.trim().toLowerCase();
    let mark = '';
    if (parts.length === 1 && parts[0] === SPACES && p === USER_MARK) {
      parts.push(p);
      continue;
    }
    if (parts.length === 1 && parts[0] === SPACES && p.startsWith(USER_MARK)) [p, mark] = [p.slice(USER_MARK.length), USER_MARK];
    const s = p.replace(/[^a-z0-9_]+/g, '-').replace(/^-+|-+$/g, '');
    if (s) parts.push(mark + s);
  }
  return parts.join('/');
}

// cleanList (go/internal/wiki/tasksyntax.go): a task list's name as stored and matched:
// trimmed, lowercase, one word (spaces a hyphen), no leading "#"; '' for no
// list. One copy for the task app and its settings dialog; the server's is
// held to the same answers (tests/test_text_parity.py).
export function cleanList(name) {
  return String(name ?? '').trim().replace(/^#+/, '').trim().toLowerCase()
    .replace(/[\s\v\p{Z}\u0085]+/gu, '-').replace(/^-+|-+$/g, '');
}

// mdtext.HeadingID, a heading's id as rendered: letters, digits, _ and -
// kept, lowercase, spaces → hyphens.
export const headingId = text => text.replace(/[^\p{L}\p{N}_\- ]+/gu, '').trim().toLowerCase().replace(/ /g, '-');

// mdtext.SplitWikilink: a wikilink's inside as { page, section, label }:
// `Page`, `Page|Label`, `Page#Section` (that heading), `#Section` (a heading
// on this page). The label is the page, "Page › Section" or the section
// alone, unless given.
export function splitWikilink(inner) {
  const bar = inner.indexOf('|');
  const target = bar < 0 ? inner : inner.slice(0, bar);
  const hash = target.indexOf('#');
  const page = (hash < 0 ? target : target.slice(0, hash)).trim();
  const section = hash < 0 ? '' : target.slice(hash + 1).trim();
  const label = bar >= 0 ? inner.slice(bar + 1).trim()
    : page && section ? `${page} › ${section}` : section || page;
  return { page, section, label };
}

// A wikilink's inside → { href, label }, as wikilinker (go/internal/web/render.go)
// links it from f (fromPage, fromSpace, fromNowhere): its page resolved by
// resolveLink, the name as written where isPage has it, else its slug. href
// is null where the server shows the label alone (a link f names no page
// by). The section's anchor is its text's id: the server first takes inline
// markdown out of it (mdtext.SectionAnchor), which a link written here
// seldom has.
export function wikilinkHref(inner, f, isPage = () => false) {
  const { page, section, label } = splitWikilink(inner);
  const anchor = section ? '#' + headingId(section) : '';
  if (!page) return { href: anchor || '#', label };
  const rel = resolveLink(f, page, isPage);
  // Under OneStore a link of no slug alone ([[???]]) leads to /page/, as before.
  if (rel === null) return { href: f.set && f.layout === ONE_STORE && linkCandidates(f, page).length ? `/page/${anchor}` : null, label };
  return { href: pathURL('page', rel) + anchor, label };
}

// A task title's wikilink → { href, label } (js/taskutil.js linkifyTitle),
// from the space the task's texts resolve from (its "space", under
// SpaceStores); by slug alone: a title asks no page whether it is there.
export const taskTitleLink = (inner, layout, space) => wikilinkHref(inner, fromSpace(layout, space));

// mdtext.PathURL: "/" and each part, every byte but a letter, a digit and
// _ . - ~ / percent-encoded.
export function pathURL(...parts) {
  const keep = /[A-Za-z0-9_.~/-]/;
  return parts.map(p => '/' + [...new TextEncoder().encode(p)].map(b => {
    const c = String.fromCharCode(b);
    return b < 128 && keep.test(c) ? c : '%' + b.toString(16).toUpperCase().padStart(2, '0');
  }).join('')).join('');
}

// ── Links from where a text is ───────────────────────────────────────────────
// place/links.go's twin for wikilinks: a From (where a text's links resolve
// from), the page a link names and how a link to a page is written. Held to
// the same table as the Go (go/internal/place/testdata/links.json) by
// tests/test_js_links.py. The layout: ONE_STORE, or SPACE_STORES where the
// page's <body data-layout> says so (js/linkfrom.js).

export const ONE_STORE = 'one', SPACE_STORES = 'spaces';

// The layout a page says in its <body>'s dataset (data-layout, layout.html).
export const layoutOf = dataset => dataset?.layout === SPACE_STORES ? SPACE_STORES : ONE_STORE;

// The zero From: resolves no link and writes none, in either layout.
const NO_FROM = Object.freeze({ set: false, layout: ONE_STORE, key: '', spaced: false });

// place.SpaceName, place.PrivateSpaceName.
const spaceName = name => !NO_SPACE_NAMES.includes(name) && SPACE_NAME_RE.test(name);

// place.StoreOf: { key, inner } of the store rel is kept in under layout,
// or null where it is no one's.
export function storeOf(layout, rel) {
  if (layout === ONE_STORE) return { key: '', inner: rel };
  if (layout !== SPACE_STORES) return null;
  const [first, rest] = cut(rel, '/');
  if (first === USER_MARK) {
    const [user, more] = cut(rest, '/'), [name, inner] = cut(more, '/');
    if (!USER_NAME_RE.test(user) || !spaceName(name) || name === INDEX_PAGE || inner === '') return null;
    return { key: `${USER_MARK}/${user}/${name}`, inner };
  }
  if (first === SPACES || first !== MAIN_SPACE && !spaceName(first) || rest === '') return null;
  return { key: first, inner: rest };
}

// s cut at its first sep, as Go's strings.Cut: [before, after].
function cut(s, sep) {
  const i = s.indexOf(sep);
  return i < 0 ? [s, ''] : [s.slice(0, i), s.slice(i + sep.length)];
}

// StoreLayout.MainHolds: rel is in the main space's folder under layout,
// by its names alone: under OneStore its first name is no "spaces" (case
// folded, as Go's EqualFold), under SpaceStores its store is main's and it
// is clean there.
export function mainHolds(layout, rel) {
  if (layout === ONE_STORE) return cut(rel, '/')[0].toUpperCase().toLowerCase() !== SPACES;
  const s = layout === SPACE_STORES && storeOf(layout, rel);
  return !!s && s.key === MAIN_SPACE && cleanRel(s.inner);
}

// StoreLayout.InUserFolder: p is in a user's folder under layout, as
// spelled ("spaces/~/alice/…", "~/alice/…").
export function inUserFolder(layout, p) {
  const prefix = layout === ONE_STORE ? `${SPACES}/${USER_MARK}/` : layout === SPACE_STORES ? `${USER_MARK}/` : null;
  return prefix !== null && p.startsWith(prefix) && p.length > prefix.length && p[prefix.length] !== '/';
}

// The folder of the space the page rel is in where that is a user's or a
// group's, as the editor's data-folder names it (StoreLayout.LinkedFolder):
// under OneStore by its first names ("spaces/~/alice", "spaces/dev"; a
// private space's is no part of what the rel tells), under SpaceStores
// its store's key ("~/alice/journal", "dev"); '' for the main space's and
// no one's.
const oneStoreFolderRE = new RegExp(`^${SPACES}/(?:${USER_MARK}/[^/]+|[^${USER_MARK}/][^/]*)(?=/)`);
export function spaceFolderOf(layout, rel) {
  if (layout === ONE_STORE) return oneStoreFolderRE.exec(rel)?.[0] || '';
  const s = layout === SPACE_STORES && storeOf(layout, rel);
  return s && s.key !== MAIN_SPACE && cleanRel(s.inner) ? s.key : '';
}

// Whether the page rel is the wiki's home (StoreLayout.Home of the main
// space) or a user's personal space's: what "/" and Private open.
export function opensAsHome(layout, rel) {
  if (layout === ONE_STORE) return rel === INDEX_PAGE || rel.startsWith(`${SPACES}/`) && isPersonalHome(rel.slice(SPACES.length + 1), '');
  return rel === `${MAIN_SPACE}/${INDEX_PAGE}` || isPersonalHome(rel, `${PERSONAL_SPACE}/`);
}

// rel is ~/<user>/<folder>index.
function isPersonalHome(rel, folder) {
  const [mark, user, ...rest] = rel.split('/');
  return mark === USER_MARK && !!user && rest.join('/') === folder + INDEX_PAGE;
}

// place.spaceKey: key is a space's store key under SpaceStores.
const spaceKey = key => storeOf(SPACE_STORES, key + '/x')?.key === key;

// place.climbsInBrowser and place.cleanRel.
const climbsInBrowser = name => name !== '' && (name.charCodeAt(0) <= 32 || name.charCodeAt(name.length - 1) <= 32)
  || /[\\\t\n\r]/.test(name) || name.toLowerCase().includes('%2e');
const cleanRel = rel => rel.split('/').every(n => n !== '' && n !== '.' && n !== '..' && !climbsInBrowser(n));

// mdtext.TopLink: a link from the wiki's top ("/"-led).
const topLink = page => page.trim().startsWith('/');

// place.FromPage: the From of the page rel's text (the zero From where rel
// is no one's).
export function fromPage(layout, rel) {
  const s = storeOf(layout, rel);
  if (!s || layout === SPACE_STORES && !cleanRel(s.inner)) return NO_FROM;
  return { set: true, layout, key: s.key, spaced: true };
}

// place.FromSpace: the From of a text with no page kept in the space key
// (a task's: its "space"); under OneStore the wiki's top.
export function fromSpace(layout, key) {
  if (layout === ONE_STORE) return { set: true, layout, key: '', spaced: true };
  if (layout === SPACE_STORES && spaceKey(key)) return { set: true, layout, key, spaced: true };
  return NO_FROM;
}

// place.FromNowhere: no space known; under SpaceStores only links that
// name their space resolve, and every link is written so.
export function fromNowhere(layout) {
  if (layout === ONE_STORE) return { set: true, layout, key: '', spaced: true };
  if (layout === SPACE_STORES) return { set: true, layout, key: '', spaced: false };
  return NO_FROM;
}

// place.topLinkSpace: { key, inner } of a "/"-led link, or null.
function topLinkSpace(page) {
  const names = page.trim().replace(/^\//, '').split('/');
  const n = names[0].trim() === USER_MARK ? 3 : 1;
  if (names.length <= n) return null;
  for (let i = 0; i < n; i++) names[i] = names[i].trim().toLowerCase();
  const key = names.slice(0, n).join('/');
  return spaceKey(key) ? { key, inner: names.slice(n).join('/') } : null;
}

// place.spaceRels: [written, slug] of a link's page inner in the space key.
function spaceRels(key, inner) {
  const s = toSlug(inner);
  const rels = [cleanRel(inner) ? `${key}/${inner}` : '', s ? `${key}/${s}` : ''];
  return rels[0] || rels[1] ? rels : null;
}

// place.linkRels: [written, slug] a link's page names from f, or null.
function linkRels(f, page) {
  if (!f.set) return null;
  if (f.layout === ONE_STORE) return [page, toSlug(page)];
  if (topLink(page)) {
    const t = topLinkSpace(page);
    return t && spaceRels(t.key, t.inner);
  }
  return f.spaced ? spaceRels(f.key, page) : null;
}

// place.LinkCandidates: the rels a link's page may name from f.
export function linkCandidates(f, page) {
  const out = [];
  for (const rel of linkRels(f, page) || []) if (rel && out[0] !== rel) out.push(rel);
  return out;
}

// StoreLayout.Slug: the rel a page's typed name says under layout: its slug;
// under SpaceStores a space's key as written and the rest slugged; '' for a
// "~" name that is no private space's or one with a part "." or "..".
export function slugOf(layout, name) {
  if (layout !== SPACE_STORES) return toSlug(name);
  if (name.split('/').some(part => ['.', '..'].includes(part.trim()))) return '';
  name = name.trim();
  const s = storeOf(layout, name.replace(/\/+$/, '') + '/.');
  if (s) return [s.key, toSlug(s.inner)].filter(Boolean).join('/');
  return name.startsWith(USER_MARK) ? '' : toSlug(name);
}

// StoreLayout.PromotedSlug: where a note moved to the wiki goes, folder/name,
// date_ before the name where the date is kept; no folder is the main space's.
export function promotedSlug(layout, folder, name, date) {
  const n = toSlug(name.replace(/\//g, '-'));
  if (!n) return '';
  const main = layout === SPACE_STORES ? MAIN_SPACE : '';
  const at = folder.replace(/[ /]+$/, '') || main;
  return slugOf(layout, `${at}/${date ? `${date}_` : ''}${n}`);
}

// place.ResolveLink: the page a link's page part (trimmed) names from f,
// the name as written where isPage has it, else its slug; null for none.
export function resolveLink(f, page, isPage = () => false) {
  const rels = linkRels(f, page);
  if (!rels) return null;
  if (rels[0] && isPage(rels[0])) return rels[0];
  return rels[1] || null;
}

// place.LinkFor: the page part of a link to rel written in f's text, where
// written is what it replaces ('' for a new one); '' where f or rel is no
// one's.
export function linkFor(f, written, rel) {
  if (!f.set) return '';
  if (f.layout === ONE_STORE) return topLink(written) ? '/' + rel : rel;
  const s = storeOf(f.layout, rel);
  if (!s || !cleanRel(s.inner)) return '';
  return f.spaced && s.key === f.key && !topLink(written) ? s.inner : `/${s.key}/${s.inner}`;
}

// The wikilink to the page rel, or its section, for a text that may be in
// any space (a task's description, whose list decides its space): '' where
// rel is no one's.
export function linkFromAnywhere(layout, rel, section = '') {
  const link = linkFor(fromNowhere(layout), '', rel);
  return link && `[[${link}${section && `#${section}`}]]`;
}

// ── Search ───────────────────────────────────────────────────────────────────

// The words of a search query, textsearch.ParseQuery's Text: phrases lose
// their quotes; -word, -"phrase", #tag, -#tag and the date filters (edited:,
// after:, before:) are filters on content, which a title can't be checked
// against, so the title filter leaves them out. Of the query's first 500
// characters, as the server takes it (cutQuery).
export function queryWords(raw) {
  return [...cutQuery(raw).matchAll(/(-?)(?:"([^"]+)"|(\S+))/g)]
    .filter(m => !m[1] && !(m[3] && m[3].startsWith('#') && m[3].replace(/^#+|#+$/g, '') !== '')
                 && !(m[3] && /^(edited|after|before):\d{4}(-\d\d(-\d\d)?)?$/i.test(m[3]))
                 && !(m[3] && whereFilter(m[3])))
    .map(m => m[2] ?? m[3]).join(' ').trim();
}

// The is: and in: filters (kindFilterRE, placeFilterRE in
// go/internal/textsearch): is:page, is:task, is:note, and a task's
// is:open, is:done; in:main, in:private, a space's name or private/ and a
// private space's name.
const KIND_FILTER_RE = /^is:(page|task|note|open|done)$/i;
const STATUSES = ['open', 'done'];
const PLACE_FILTER_RE = /^in:((?:private\/)?[a-z0-9][a-z0-9-]{0,39})$/i;

// whereFilter: the filter a part of a query is: op 'is' (a kind), 'status'
// (is:open, is:done) or 'in' (a place), and its value; null for none.
function whereFilter(part) {
  const m = part.match(KIND_FILTER_RE) || part.match(PLACE_FILTER_RE);
  if (!m) return null;
  const value = m[1].toLowerCase(), op = part.slice(0, 2).toLowerCase();
  return { op: op === 'is' && STATUSES.includes(value) ? 'status' : op, value };
}

// queryWhere: the kinds, places and tasks' statuses a query keeps and
// leaves out (is:, in:, -is:, -in:), as textsearch's ParseQuery reads them.
export function queryWhere(raw) {
  const w = { kinds: [], exKinds: [], places: [], exPlaces: [], statuses: [], exStatuses: [] };
  const lists = { is: ['kinds', 'exKinds'], in: ['places', 'exPlaces'], status: ['statuses', 'exStatuses'] };
  for (const m of cutQuery(raw).matchAll(/(-?)(?:"([^"]+)"|(\S+))/g)) {
    const f = m[3] && whereFilter(m[3]);
    if (!f) continue;
    const list = w[lists[f.op][m[1] ? 1 : 0]];
    if (!list.includes(f.value)) list.push(f.value);
  }
  return w;
}

// acceptsWhere: a thing of the kind ('page', 'task', 'note') kept in the
// place ('main', 'private', 'private/<name>', a space's name), a task of
// the status ('open', 'done'; '' for a page), passes w (queryWhere), as
// Query.AcceptsWhere says: in:private takes in every private space.
export function acceptsWhere(w, kind, place, status = '') {
  const inPlace = places => places.includes(place) || /^private\/./.test(place ?? '') && places.includes('private');
  return (!w.kinds.length || w.kinds.includes(kind)) && !w.exKinds.includes(kind)
    && (!w.places.length || inPlace(w.places)) && !(place && inPlace(w.exPlaces))
    && (!w.statuses.length || w.statuses.includes(status)) && !(status && w.exStatuses.includes(status));
}

// withFilter: raw with its is: kinds (op 'is') or in: places (op 'in')
// replaced by op:value, at the end; value '' only drops them. A task's
// status (is:open) stays. The search modal's
// chips and Where menu write the query this way.
export function withFilter(raw, op, value) {
  const kept = [...raw.matchAll(/-?(?:"[^"]+"|\S+)/g)].map(m => m[0])
    .filter(part => { const f = whereFilter(part); return !f || f.op !== op; });
  if (value) kept.push(`${op}:${value}`);
  return kept.join(' ');
}

// textsearch.MaxQueryChars: how long a query is; a longer one is cut there,
// at its last space before that when it has one (textsearch's cutQuery).
const MAX_QUERY_CHARS = 500;

function cutQuery(raw) {
  const chars = [...raw];
  if (chars.length <= MAX_QUERY_CHARS) return raw;
  const cut = chars.slice(0, MAX_QUERY_CHARS);
  for (let j = cut.length - 1; j > 0; j--) {
    if (/\p{White_Space}/u.test(cut[j])) return cut.slice(0, j).join('');
  }
  return cut.join('');
}

// ── Display math and code fences ─────────────────────────────────────────────

// A $$ line as go/math.go reads it: one that opens display math (only $$,
// up to three spaces before it), or one that is display math by itself
// ($$tex$$). The math runs to a line ending in $$ (mathFenceEnd).
export function mathFence(line) {
  if (/^( {4}| {0,3}\t)/.test(line)) return { opens: false, whole: false };
  const t = line.trim();
  return { opens: t === '$$', whole: t.length > 4 && t.startsWith('$$') && t.endsWith('$$') };
}
export const mathFenceEnd = line => line.trimEnd().endsWith('$$');

// A line (trimmed) that opens a code fence: a backtick after a ``` is inline
// code (```x``` y), no fence, as mdtext.FencedLines reads it.
export function opensCodeFence(t) {
  return t.startsWith('~~~') || (t.startsWith('```') && !t.replace(/^`+/, '').includes('`'));
}

// ── Blocks ───────────────────────────────────────────────────────────────────

// The first line of each block the server's markdown (goldmark) makes of
// lines, as top-level elements: a blank line ends a block; an ATX heading
// (# …) is a block of its own; a code fence (``` / ~~~) and display math
// ($$ … $$, $$tex$$ on its line, mathFence) are one block whatever they
// hold. The preview's block of the caret and the reader's place (js/place.js)
// go by it.
export function markdownBlocks(lines) {
  const starts = [];
  let inBlock = false, inFence = false, inMath = false;
  lines.forEach((line, i) => {
    const trimmed = line.trim();
    if (inMath) {
      if (mathFenceEnd(line)) inMath = false;
      return;
    }
    if (!inFence) {
      const { opens, whole } = mathFence(line);
      if (opens || whole) {
        starts.push(i);
        inBlock = false;
        inMath = opens;
        return;
      }
    }
    if (!inFence && opensCodeFence(trimmed)) {
      inFence = true;
      if (!inBlock) { starts.push(i); inBlock = true; }
      return;
    }
    if (inFence) {
      if (trimmed.startsWith('```') || trimmed.startsWith('~~~')) inFence = false;
      return;
    }
    if (trimmed === '') { inBlock = false; return; }
    // A heading ends its block: the next line opens one even without a blank.
    if (/^#{1,6}\s/.test(trimmed)) {
      starts.push(i);
      inBlock = false;
      return;
    }
    if (!inBlock) { starts.push(i); inBlock = true; }
  });
  return starts;
}

// ── Checkboxes ───────────────────────────────────────────────────────────────

// Character offsets of the mark inside each task-list checkbox ("[ ]"/"[x]"),
// counted by lines: only list items whose text starts with the box; fenced
// code, display math and (in a page, `frontmatter`) a leading frontmatter
// block are skipped. A card's count of subtasks is by it (js/taskutil.js).
// What is ticked goes by the boxes the server's parser finds
// (go/checkboxes.go), which also leaves out a line in a comment, raw HTML,
// indented code or a fence in a quote: the previews have their marks.
const TASK_ITEM_RE = /^([ \t]*(?:>[ \t]?)*[ \t]*(?:[-*+]|\d{1,9}[.)])[ \t]+\[)([ xX])\](?=[ \t]+\S)/;

export function taskCheckboxOffsets(text, frontmatter = true) {
  const lines = text.split('\n');
  let start = 0;
  if (frontmatter && lines.length && lines[0].trim() === '---') {
    const close = lines.findIndex((l, i) => i > 0 && l.trim() === '---');
    if (close !== -1) start = close + 1;
  }
  const offsets = [];
  let pos = 0, fence = null;
  lines.forEach((line, i) => {
    const t = line.trim();
    const run = t.length - t.replace(/^(`+|~+)/, '').length;  // leading fence chars
    const math = fence ? {} : mathFence(line);
    if (fence === '$$') {
      if (mathFenceEnd(line)) fence = null;
    } else if (fence) {
      // Closing fence: same char, at least as long, nothing else on the line
      if (t[0] === fence[0] && run >= fence.length && run === t.length) fence = null;
    } else if (opensCodeFence(t)) {
      fence = t.slice(0, run);
    } else if (math.opens) {
      fence = '$$';
    } else if (math.whole) {
      // display math by itself: no checkbox
    } else if (i >= start) {
      const m = TASK_ITEM_RE.exec(line);
      if (m) offsets.push(pos + m[1].length);
    }
    pos += line.length + 1;
  });
  return offsets;
}

// Now as a tick's stamp: YYYY-MM-DDTHH:MM:SS in local time, as the clock
// shows it.
export function localStamp(d = new Date()) {
  const two = n => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}T${two(d.getHours())}:${two(d.getMinutes())}:${two(d.getSeconds())}`;
}

// Who ticks: the signed-in user's name, "" for none (a wiki without
// users, or no page around: the Node tests).
export function tickerName() {
  return (typeof document !== 'undefined' && document.body?.dataset.user) || '';
}

// Go's unicode.IsSpace (mdtext.SpaceClass), as a class: JS's \s differs
// (it takes U+FEFF, not U+0085), and a stamp both sides read must split alike.
export const GO_SPACE = '[\\t\\n\\v\\f\\r \\u0085\\u00a0\\u1680\\u2000-\\u200a\\u2028\\u2029\\u202f\\u205f\\u3000]';

// The text with the checkbox whose mark is at `at` ticked or unticked,
// recording when and by whom as the server does (mdtext.ToggleCheckbox):
// ticking adds <!--d:YYYY-MM-DDTHH:MM:SS by:name--> (or the d: and by: of
// an item's <!--t:…-->; no by: without a name), shown as a date chip;
// unticking takes it out. `now`: the stamp (localStamp); `by`: the name
// (tickerName).
const TICK_TIME = '\\d{4}-\\d\\d-\\d\\dT\\d\\d:\\d\\d:\\d\\d', TICK_BY = `(?:${GO_SPACE}+by:[a-z0-9]+(?:-[a-z0-9]+)*)?`;
const TASK_META_RE = new RegExp(`<!--t:(${TICK_TIME})(?:${GO_SPACE}+d:${TICK_TIME}${TICK_BY})?-->`);
const TASK_DONE_RE = new RegExp(`<!--d:${TICK_TIME}${TICK_BY}-->`);
export function toggleCheckboxText(text, at, now = localStamp(), by = tickerName()) {
  if (at === undefined || (text[at] !== ' ' && text[at] !== 'x' && text[at] !== 'X')) return text;
  const checking = text[at] === ' ';
  const start = text.lastIndexOf('\n', at) + 1;
  let end = text.indexOf('\n', at);
  if (end === -1) end = text.length;
  let line = text.slice(start, at) + (checking ? 'x' : ' ') + text.slice(at + 1, end);
  const meta = line.match(TASK_META_RE);
  const stamp = by ? `${now} by:${by}` : now;
  if (checking) {
    if (meta) line = line.replace(TASK_META_RE, `<!--t:${meta[1]} d:${stamp}-->`);
    else if (TASK_DONE_RE.test(line)) line = line.replace(TASK_DONE_RE, `<!--d:${stamp}-->`);
    else line = `${line.trimEnd()} <!--d:${stamp}-->`;
  } else if (meta) {
    line = line.replace(TASK_META_RE, `<!--t:${meta[1]}-->`);
  } else {
    line = line.replace(TASK_DONE_RE, '').trimEnd();
  }
  return text.slice(0, start) + line + text.slice(end);
}
