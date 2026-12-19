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
// Bounds: a copy older than COPY_DAYS goes at any editor's opening (any
// user's); all copies together at most COPY_CHARS characters: over that,
// or the browser refusing, a copy is written without its base, else not
// at all, and the editor's earlier copy stays. Never an eviction, and
// never an exception out of here (every storage call caught, as
// js/chrome.js's trail): a save goes on whatever the storage does.
//
// The core (copyStore) has the storage, the user and the clock handed in,
// no DOM; the wiring at the end runs on every page (zonewiki.js).

export const COPY_PREFIX = 'zone-copy|';
export const COPY_DAYS = 30;
export const COPY_CHARS = 2000000;
const MAX_AGE = COPY_DAYS * 24 * 3600 * 1000;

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

// The copies of user's in storage (a function giving localStorage: not
// called for a visitor), now() the time in ms. Null for a visitor or no
// one signed in: nothing is kept, read or deleted then.
export function copyStore({ storage, user, visitor, now }) {
  if (visitor || !user) return null;
  const store = quietly(storage, null);
  if (!store) return null;
  const keys = () => quietly(() => {
    const out = [];
    for (let i = 0; i < store.length; i++) {
      const k = store.key(i);
      if (typeof k === 'string' && k.startsWith(COPY_PREFIX)) out.push(k);
    }
    return out;
  }, []);
  const raw = key => quietly(() => store.getItem(key), null);
  const read = key => quietly(() => {
    const v = JSON.parse(raw(key));
    return v && v.v === 1 && typeof v.at === 'number' && typeof v.text === 'string' && Array.isArray(v.fields) ? v : null;
  }, null);
  const remove = key => quietly(() => store.removeItem(key));
  const isMine = key => partsOf(key)?.user === user;

  // A copy older than COPY_DAYS, or one that can't be read, whoever's.
  function expire() {
    const t = now();
    for (const k of keys()) {
      const v = read(k);
      if (!v || !(t - v.at < MAX_AGE)) remove(k);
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
      // copy: {text, base?, fields}, fields as [name, value] pairs.
      keep({ text, base, fields }) {
        const value = { v: 1, at: now(), text, fields };
        if (typeof base === 'string' && write({ ...value, base })) return;
        write(value);
      },
      clear: () => remove(key),
    };
  }

  return {
    editor,
    // This user's copies of slug, oldest first: {key, at, text, base?, fields}.
    list: slug => keys()
      .filter(k => { const p = partsOf(k); return p && p.user === user && p.slug === slug; })
      .map(k => { const v = read(k); return v && { key: k, ...v }; })
      .filter(Boolean)
      .sort((a, b) => a.at - b.at),
    remove,
    // Every copy of someone else's: their session ended and another user
    // signed in in this browser, or a stale tab wrote after a sign-out.
    purgeOthers() {
      for (const k of keys()) if (!isMine(k)) remove(k);
    },
    // Every copy, whoever's (signing out).
    removeAll() {
      for (const k of keys()) remove(k);
    },
  };
}

// The page's store: its user and whether it is a visitor's from the body.
export function pageCopies() {
  const { user, visitor } = document.body.dataset;
  return copyStore({ storage: () => window.localStorage, user, visitor: visitor !== undefined, now: () => Date.now() });
}

// Signing out (a form posting to /logout): every copy in this browser goes
// before the post, so the next one to sign in here finds none.
export function signOut(store) {
  store.removeAll();
}

if (typeof document !== 'undefined' && document.body) {
  const store = pageCopies();
  if (store) {
    store.purgeOthers();
    // Bubbling, after forms.js: a form it cancelled (one in a page's own
    // HTML) signs no one out and removes nothing.
    document.addEventListener('submit', e => {
      if (!e.defaultPrevented && e.target.getAttribute?.('action') === '/logout') signOut(store);
    });
  }
}
