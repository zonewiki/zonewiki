// ── A copy of unsaved text kept in the browser ──────────────────────────────────
// The editor's text whose save isn't confirmed yet, kept in localStorage
// with the fields its save on leaving would post (editsync.js's keep), so
// a closed tab loses no text ("A copy kept in the browser" in
// docs/spec/editor.md). One key per open editor:
//
//   zone-copy|<user>|<slug>|<id>  →  {v: 1, at, text, base?, fields}
//
// user the body's data-user, slug the page's, id random per editor, so
// two tabs never write one key. Whose a copy is, is the user in its key:
// only that user's copies are read. A visitor's page has no store at all
// (no read, write or delete), as the server keeps no left draft for one.
//
// Bounds: a copy older than COPY_DAYS (or dated more than a day ahead,
// the clock set back) goes at any editor's opening, any user's whose shape
// this code reads; one it can't parse only if it is this user's (another
// version's, written by a newer tab during a deploy, stays); all copies
// together at most COPY_CHARS characters: over that, or the browser
// refusing, a copy is written without its base, else not at all, and the
// editor's earlier copy stays. Never an eviction, and
// never an exception out of here (every storage call caught, as
// js/chrome.js's trail): a save goes on whatever the storage does.
//
// Posted again (replay=1) by the next editor of the page (editsync.js's
// replay) and at Sign out (sendCopies), removed only on an answer that
// says the server has the text (copyAnswer); never put into a field.
//
// Here too, as it goes at the same moments: what else the browser's storage
// says of what its user saw (forgetSeen, claimStorage).
//
// The core (copyStore) has the storage, the user and the clock handed in,
// no DOM; the wiring at the end runs on every page (zonewiki.js).

import { sendWrite } from './pagewrite.js';

export const COPY_PREFIX = 'zone-copy|';
export const COPY_DAYS = 30;
export const COPY_CHARS = 2000000;
const DAY = 24 * 3600 * 1000;
const MAX_AGE = COPY_DAYS * DAY;
// Signed out from this browser: <prefix><user>, set at Sign out, removed
// at the next page with that user signed in. While it is there, no editor
// of that user's writes a copy (another tab's failed save, getting the
// login page, writes none after the sign-out removed them all).
export const SIGNED_OUT_PREFIX = 'zone-copy-signedout|';
// Signed out in this page with the mark not written (the browser refused
// it): this page writes no copy (pagehide's save on leaving) until it is
// shown again from the back/forward cache, whoever may be signed in by
// then. With the mark written the mark alone decides.
let signedOutHere = false;

const keyOf = (user, slug, id) => `${COPY_PREFIX}${encodeURIComponent(user)}|${encodeURIComponent(slug)}|${id}`;

// A key's user and slug; null: not a copy's key as keyOf makes them.
function partsOf(key) {
  const p = key.slice(COPY_PREFIX.length).split('|');
  if (p.length !== 3) return null;
  try {
    return { user: decodeURIComponent(p[0]), slug: decodeURIComponent(p[1]) };
  } catch {
    return null;
  }
}

// An editor's id: random, crypto.getRandomValues (randomUUID needs a
// secure context, which a wiki served over plain http in a LAN isn't).
function randomId() {
  try {
    return Array.from(globalThis.crypto.getRandomValues(new Uint8Array(8)), b => b.toString(16).padStart(2, '0')).join('');
  } catch {
    return Math.random().toString(36).slice(2);
  }
}

const quietly = (fn, otherwise) => {
  try { return fn(); } catch { return otherwise; }
};

// The keys in store that start with prefix; throws as the storage does.
function keysIn(store, prefix) {
  const out = [];
  for (let i = 0; i < store.length; i++) {
    const k = store.key(i);
    if (typeof k === 'string' && k.startsWith(prefix)) out.push(k);
  }
  return out;
}

// The copies' keys in store, whoever's.
const copyKeys = store => quietly(() => keysIn(store, COPY_PREFIX), []);

// ── What the storage says of what was seen ──────────────────────────────────────
// Everything Zonewiki keeps in localStorage and sessionStorage has a key
// that starts with "zone", and goes as its user does (What the browser
// keeps of what was seen in docs/spec/security.md), but what is named here:
// a choice that names no page, list, tag or person (js/search.js's sort),
// and the marks of who signed out.
const OURS = 'zone';
const stays = key => key === 'zone-search-sort' || key.startsWith(SIGNED_OUT_PREFIX);
// Whose what is kept in a storage is: in each, the user of the page that
// last loaded.
const OWNER_KEY = 'zone-user';

// All of it removed from store, but what kept(key) names. False: it
// couldn't be listed, or some of it is still there.
const forgetSeen = (store, kept = stays) => quietly(() => keysIn(store, OURS)
  .filter(k => !kept(k) && !quietly(() => { store.removeItem(k); return true; }, false)).length === 0, false);

// A page of user's loads: what is kept in storage (a function giving it) is
// theirs, or goes, also when no one is known to have left it (a tab
// that wrote after its user signed out). The copies go by purgeOthers. A
// page with no one signed in (user '': the sign-in page) leaves what is
// someone's, for their return after a session that merely ended.
function claimStorage(storage, user) {
  const store = quietly(storage, null);
  if (!store) return;
  const owner = quietly(() => store.getItem(OWNER_KEY), null);
  if (owner === user || (owner !== null && !user)) return;
  if (forgetSeen(store, k => stays(k) || k.startsWith(COPY_PREFIX))) quietly(() => store.setItem(OWNER_KEY, user));
}

// The copies of user's in storage (a function giving localStorage: not
// called for a visitor), now() the time in ms. Null for a visitor or no
// one signed in: nothing is kept, read or deleted then.
export function copyStore({ storage, user, visitor, now }) {
  if (visitor || !user) return null;
  const store = quietly(storage, null);
  if (!store) return null;
  const keys = () => copyKeys(store);
  const raw = key => quietly(() => store.getItem(key), null);
  // A copy's value: undefined if it isn't JSON, null if it is JSON of no
  // shape this code reads.
  const parse = key => {
    let v;
    try { v = JSON.parse(raw(key)); } catch { return undefined; }
    const pair = f => Array.isArray(f) && f.length === 2 && typeof f[0] === 'string' && typeof f[1] === 'string';
    return v && v.v === 1 && typeof v.at === 'number' && typeof v.text === 'string' &&
      Array.isArray(v.fields) && v.fields.every(pair) && (v.base === undefined || typeof v.base === 'string') ? v : null;
  };
  const read = key => parse(key) || null;
  const remove = key => quietly(() => store.removeItem(key));
  const isMine = key => partsOf(key)?.user === user;
  // Signed out (fail-closed: a mark that can't be read is there).
  const outMark = SIGNED_OUT_PREFIX + encodeURIComponent(user);
  const isSignedOut = () => signedOutHere || quietly(() => store.getItem(outMark) !== null, true);

  // A copy older than COPY_DAYS or dated more than a day ahead, whoever's;
  // one that isn't JSON, this user's.
  function expire() {
    const t = now();
    for (const k of keys()) {
      const v = parse(k);
      if (v === undefined ? isMine(k) : v && !(t - v.at < MAX_AGE && v.at - t <= DAY)) remove(k);
    }
  }

  // An editor's own key: keep writes its copy over the one before, clear
  // removes it.
  function editor(slug) {
    expire();
    const key = keyOf(user, slug, randomId());
    const write = value => quietly(() => {
      const json = JSON.stringify(value);
      const others = keys().filter(k => k !== key).reduce((n, k) => n + k.length + (raw(k)?.length || 0), 0);
      if (others + key.length + json.length > COPY_CHARS) return false;
      store.setItem(key, json);
      return true;
    }, false);
    return {
      // This user's copies of the page left by editors before this one,
      // oldest first, to post again (editsync.js's replay); data and
      // answer as copyData's and copyAnswer's; drop removes one.
      waiting: () => list(slug).filter(c => c.key !== key),
      // One of those as storage has it now: null once removed (Sign out,
      // another tab's replay) or with its user signed out from here.
      current: k => (isSignedOut() ? null : (v => v && { ...v, key: k })(read(k))),
      data: copyData,
      answer: copyAnswer,
      drop: remove,
      // copy: {text, base?, fields}, fields as [name, value] pairs. True:
      // written (false: refused, or signed out; the earlier copy stays).
      keep({ text, base, fields }) {
        if (isSignedOut()) return false;
        const value = { v: 1, at: now(), text, fields };
        return (typeof base === 'string' && write({ ...value, base })) || write(value);
      },
      clear: () => remove(key),
    };
  }

  // This user's copies, oldest first: {key, slug, at, text, base?, fields}.
  const mine = () => keys()
    .map(k => { const p = partsOf(k); const v = p && p.user === user && read(k); return v && { ...v, key: k, slug: p.slug }; })
    .filter(Boolean)
    .sort((a, b) => a.at - b.at);
  // This user's copies of slug, oldest first.
  const list = slug => mine().filter(c => c.slug === slug);

  return {
    editor,
    mine,
    list,
    remove,
    // Every copy of someone else's: their session ended and another user
    // signed in in this browser, or a stale tab wrote after a sign-out.
    purgeOthers() {
      for (const k of keys()) if (!isMine(k)) remove(k);
    },
    // This user signed in (a page of theirs): their editors keep copies again.
    signedIn: () => remove(outMark),
  };
}

// A copy posted again (replay=1: its text taken already is no second
// save, the server's replayTaken), as [name, value] pairs: its text, the
// base it carries and the fields its save on leaving would have posted.
// Its user is the page's, whose copies alone are read (copyStore), and is
// named as any write's is (sendWrite): never saved as another user's.
export const copyData = copy => [
  ['content', copy.text],
  ...(typeof copy.base === 'string' ? [['base', copy.base]] : []),
  ...copy.fields,
  ['replay', '1'],
];

// What the server answered copy posted again (res: its answer, none
// without one), the only answers on which it goes (Replay in
// docs/spec/editor.md): 'gone', the server has its text: 200 with the
// save API's JSON (written, merged, or taken already: hash, the page's
// hash it names), 204 to its keep_left, 409 whose draft was kept (left:
// true). 'never', refused (400, 403, 404, 413): it stays, not posted
// again by this page, and goes by age. 'again', anything else (a 409
// that kept nothing, a 5xx, the login page or another page sent on to,
// no answer): it stays and is posted again.
export async function copyAnswer(copy, res) {
  if (!res || res.redirected) return { verdict: 'again' };
  const keepLeft = copy.fields.some(([name, value]) => name === 'keep_left' && value === '1');
  if (res.status === 204) return { verdict: keepLeft ? 'gone' : 'again' };
  const json = res.headers?.get('content-type')?.includes('json');
  const body = json ? await res.json().catch(() => null) : null;
  if (res.status === 200 && (typeof body?.file_hash === 'string' || body?.taken === true)) {
    return { verdict: 'gone', hash: typeof body.file_hash === 'string' ? body.file_hash : null };
  }
  if (res.status === 409 && body?.left === true) return { verdict: 'gone' };
  return { verdict: [400, 403, 404, 413].includes(res.status) ? 'never' : 'again' };
}

// At Sign out: every copy of store's user posted again at once, by
// post(slug, pairs, signal) (a promise of the answer), all within
// SEND_LIMIT ms in all (clock's timers; then every post still out is
// aborted), so Sign out never waits long whatever the number of copies;
// each goes on copyAnswer's 'gone' alone. signOut removes the rest after.
export const SEND_LIMIT = 5000;
export async function sendCopies(store, post, clock = globalThis) {
  const ctl = new AbortController();
  let limit;
  const late = new Promise(resolve => {
    limit = clock.setTimeout(() => { ctl.abort(); resolve(); }, SEND_LIMIT);
  });
  const each = store.mine().map(copy => Promise.resolve()
    .then(() => post(copy.slug, copyData(copy), ctl.signal))
    .then(res => copyAnswer(copy, res))
    .then(got => { if (got.verdict === 'gone' && !ctl.signal.aborted) store.remove(copy.key); })
    .catch(() => {}));
  await Promise.race([Promise.all(each), late]);
  clock.clearTimeout(limit);
}

// The page's store: its user and whether it is a visitor's from the body.
export function pageCopies() {
  const { user, visitor } = document.body.dataset;
  return copyStore({ storage: () => window.localStorage, user, visitor: visitor !== undefined, now: () => Date.now() });
}

// Signing out (a form posting to /logout) user (none: a session without
// one, the setup page's) from storage (a function giving localStorage):
// every copy in this browser, and what else storage says of what was seen,
// goes before the post, so the next one to sign in here finds none, and no
// copy is written after: not in this page (its save on leaving), nor by
// user's other tabs (the mark).
// The mark goes first, so a tab of user's writing between it and the
// removals finds it.
export function signOut(storage, user) {
  const store = quietly(storage, null);
  if (!store) { signedOutHere = true; return; }
  const marked = user && quietly(() => { store.setItem(SIGNED_OUT_PREFIX + encodeURIComponent(user), '1'); return true; }, false);
  if (!marked) signedOutHere = true;
  forgetSeen(store);
}

if (typeof document !== 'undefined' && document.body && document.body.dataset.visitor === undefined) {
  const local = () => window.localStorage;
  const session = () => window.sessionStorage;
  for (const storage of [local, session]) claimStorage(storage, document.body.dataset.user || '');
  // This tab's sessionStorage emptied, and again as the page goes: the
  // editor keeps the reader's place then (js/place.js). Added only now, so
  // it runs after the other modules' pagehide.
  const forgetSession = () => {
    forgetSeen(quietly(session, null));
    window.addEventListener('pagehide', () => forgetSeen(quietly(session, null)), { once: true });
  };
  // Signed out in another tab, or another user's page loaded there: this
  // tab's sessionStorage, which only it reaches, goes too.
  window.addEventListener('storage', e => {
    if (e.key === OWNER_KEY && e.newValue === null) forgetSession();
  });
  const store = pageCopies();
  store?.purgeOthers();
  store?.signedIn();
  // The sign-out waiting for the copies' answers: its finish, and putBack,
  // which gives the button its own text again. Null: none.
  let signingOut = null;
  const stay = () => { signingOut?.putBack(); signingOut = null; };
  window.addEventListener('pageshow', e => {
    if (!e.persisted) return;
    signedOutHere = false;
    stay();
  });
  const post = (slug, pairs, signal) => {
    const body = new FormData();
    for (const [name, value] of pairs) body.append(name, value);
    return sendWrite(`/api/save/${slug}`, { body, signal });
  };
  // Whether something here isn't saved, so that the browser would ask before
  // leaving: found out by the event it would send. Asked here instead,
  // before anything is removed: the browser asks after the submit, and
  // doesn't say that the user stayed.
  const unsaved = () => !window.dispatchEvent(new Event('beforeunload', { cancelable: true }));
  const stays = () => !window.confirm('Sign out and leave this page? Something on it isn’t saved yet and may be lost.');
  // The same at a press after the submit, whose post may be under way.
  const staysAfterPost = () => !window.confirm('Signing out had already begun and may have gone through. Something on this page isn’t saved yet and may be lost if you go on. Sign out?');
  // Signing out now, the submit next: the browser doesn't ask again (this
  // one time: a page still there, its post stopped, asks at the next
  // leaving). The listener stops those after it, so it is the page's first
  // (zonewiki.js imports this file before any other that has one; a
  // window's capturing listeners don't run first for this event).
  let leaving = false;
  window.addEventListener('beforeunload', e => {
    if (leaving) e.stopImmediatePropagation();
    leaving = false;
  });
  const signOff = () => {
    leaving = true;
    signOut(local, document.body.dataset.user);
    forgetSession();
  };
  // Bubbling, after forms.js: a form it cancelled (one in a page's own
  // HTML) signs no one out and removes nothing. Also without a user (the
  // setup page's Sign out of a password-only session). The user's copies
  // waiting are posted first (sendCopies), the form held meanwhile and
  // submitted after, whatever they were answered (5 s at most), the
  // button saying so; a second press signs out at once, and one after that
  // submits again (the page still there: the post stopped, or answered 204).
  document.addEventListener('submit', e => {
    const form = e.target;
    if (e.defaultPrevented || form.getAttribute?.('action') !== '/logout') return;
    leaving = false;   // a leaving that sent no beforeunload (iOS), the page shown again since
    if (signingOut) { e.preventDefault(); signingOut.finish(); return; }
    const asked = unsaved();
    if (asked && stays()) { e.preventDefault(); return; }
    const waiting = pageCopies();
    if (!waiting?.mine().length) { signOff(); return; }
    e.preventDefault();
    const button = form.querySelector?.('button');
    const text = button?.textContent;
    let done = false;
    const mine = signingOut = {
      putBack() {
        if (!button) return;
        button.textContent = text;
        button.removeAttribute('aria-busy');
      },
      // At the copies' answers (or their limit), or before them at a
      // second press, which doesn't wait: what was typed since the press is
      // asked about here. And at each press after the submit, asking about
      // whatever is unsaved then; the post is stopped before the question,
      // so its answer can't take the page away from one who stays.
      finish() {
        if (signingOut !== mine) return;
        if (done && unsaved()) {
          window.stop();
          if (staysAfterPost()) { stay(); return; }
        } else if (!done && !asked && unsaved() && stays()) { stay(); return; }
        done = true;
        signOff();
        HTMLFormElement.prototype.submit.call(form);
      },
    };
    if (button) {
      button.textContent = 'Signing out…';
      button.setAttribute('aria-busy', 'true');
    }
    sendCopies(waiting, post).finally(() => { if (!done) mine.finish(); });
  });
}
