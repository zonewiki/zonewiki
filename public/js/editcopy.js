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
// The core (copyStore) has the storage, the user and the clock handed in,
// no DOM; the wiring at the end runs on every page (zonewiki.js).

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

// The copies' keys in store, whoever's.
const copyKeys = store => quietly(() => {
  const out = [];
  for (let i = 0; i < store.length; i++) {
    const k = store.key(i);
    if (typeof k === 'string' && k.startsWith(COPY_PREFIX)) out.push(k);
  }
  return out;
}, []);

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
    return v && v.v === 1 && typeof v.at === 'number' && typeof v.text === 'string' && Array.isArray(v.fields) ? v : null;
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

  return {
    editor,
    // This user's copies of slug, oldest first: {key, at, text, base?, fields}.
    list: slug => keys()
      .filter(k => { const p = partsOf(k); return p && p.user === user && p.slug === slug; })
      .map(k => { const v = read(k); return v && { ...v, key: k }; })
      .filter(Boolean)
      .sort((a, b) => a.at - b.at),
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

// The page's store: its user and whether it is a visitor's from the body.
export function pageCopies() {
  const { user, visitor } = document.body.dataset;
  return copyStore({ storage: () => window.localStorage, user, visitor: visitor !== undefined, now: () => Date.now() });
}

// Signing out (a form posting to /logout) user (none: a session without
// one, the setup page's) from storage (a function giving localStorage):
// every copy in this browser goes before the post, so the next one to sign
// in here finds none, and none is written after: not in this page (its
// save on leaving), nor by user's other tabs (the mark).
// The mark goes first, so a tab of user's writing between it and the
// removals finds it.
export function signOut(storage, user) {
  const store = quietly(storage, null);
  if (!store) { signedOutHere = true; return; }
  const marked = user && quietly(() => { store.setItem(SIGNED_OUT_PREFIX + encodeURIComponent(user), '1'); return true; }, false);
  if (!marked) signedOutHere = true;
  for (const k of copyKeys(store)) quietly(() => store.removeItem(k));
}

if (typeof document !== 'undefined' && document.body && document.body.dataset.visitor === undefined) {
  const store = pageCopies();
  store?.purgeOthers();
  store?.signedIn();
  window.addEventListener('pageshow', e => { if (e.persisted) signedOutHere = false; });
  // Bubbling, after forms.js: a form it cancelled (one in a page's own
  // HTML) signs no one out and removes nothing. Also without a user (the
  // setup page's Sign out of a password-only session).
  document.addEventListener('submit', e => {
    if (!e.defaultPrevented && e.target.getAttribute?.('action') === '/logout') {
      signOut(() => window.localStorage, document.body.dataset.user);
    }
  });
}
