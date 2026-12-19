// The fakes the simulation of several editors runs public/js/editsync.js
// with (tests/sim/driver.mjs, tests/test_editsim.py): one clock for all
// editors that only the driver moves, a surface that holds a text and a
// revision, a transport that holds every request and every answer until
// the driver lets it go, a ui that records what the editor shows, and the
// real server's requests, made one at a time.
//
// Plain ES module, no imports: Node runs it as it is.

// A stream of numbers in [0, 1) from a 32-bit seed (mulberry32): the
// same seed, the same stream, on every machine.
export function mulberry32(seed) {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

// One seed per order, mixed from the run's seed and the order's number, so
// that seed 1's second order isn't seed 2's first.
export const orderSeed = (seed, order) => (Math.imul(seed >>> 0, 0x9e3779b1) ^ Math.imul(order + 1, 0x85ebca6b)) >>> 0;

// The helpers a step's choice is made with.
export function chooser(rng) {
  const int = n => Math.floor(rng() * n);
  return {
    rng,
    int,
    pick: list => list[int(list.length)],
    chance: p => rng() < p,
    // A key of weights ({type: 30, …}) by weight.
    weighted(weights) {
      const keys = Object.keys(weights).filter(k => weights[k] > 0);
      let n = rng() * keys.reduce((sum, k) => sum + weights[k], 0);
      for (const k of keys) {
        n -= weights[k];
        if (n < 0) return k;
      }
      return keys[keys.length - 1];
    },
  };
}

// Lets every promise job run that is waiting: the transport holds every
// request and answer, so nothing else is in flight. The microtask queue
// runs empty before a macrotask, so one turn is enough; two for the
// promises a resolved one hands on through an await of a thenable.
export async function quiet() {
  await new Promise(r => setImmediate(r));
  await new Promise(r => setImmediate(r));
}

// One clock for every editor: timers sorted by when they are due, then by
// when they were set; advance(ms) runs the due ones in that order, each
// with the jobs it starts run out before the next (quiet).
export function simClock() {
  let now = 0;
  let seq = 0;
  const timers = new Map();
  return {
    now: () => now,
    setTimeout(fn, ms) {
      const id = ++seq;
      timers.set(id, { at: now + (ms || 0), id, fn });
      return id;
    },
    clearTimeout(id) { timers.delete(id); },
    pending: () => timers.size,
    async advance(ms) {
      const end = now + ms;
      for (;;) {
        let next = null;
        for (const t of timers.values()) {
          if (t.at <= end && (!next || t.at < next.at || (t.at === next.at && t.id < next.id))) next = t;
        }
        if (!next) break;
        timers.delete(next.id);
        now = next.at;
        next.fn();
        await quiet();
      }
      now = end;
    },
  };
}

// The editor's surface, the markdown one's: its text and a revision that
// counts changes. applyText(t) (a merged or live text put in) with the
// focus is an input as typing is (sets the text, a new revision, the
// input event, so the sync's typed() runs); without it the text alone
// changes, no event and no new revision. The real markdown surface
// focuses its textarea first, so it fires the input even when the field
// had lost the focus; it doesn't while a dialog holds the focus: focus
// false here is that, a dialog open (no typing either). type(t) is a key;
// a key in a read-only field (setReadOnly, under the banner) changes
// nothing, as the browser's field. comp: an input method's composition
// open (composing()).
export function fakeSurface(text, onInput) {
  return {
    text,
    rev: 0,
    focus: true,
    comp: false,
    readOnly: false,
    getText() { return this.text; },
    revision() { return this.rev; },
    composing() { return this.comp; },
    applyText(t) {
      this.text = t;
      if (!this.focus) return;
      this.rev++;
      onInput();
    },
    setReadOnly(on) { this.readOnly = !!on; },
    type(t) {
      if (this.readOnly) return;
      this.text = t;
      this.rev++;
      onInput();
    },
    placeCaret() {},
  };
}

// A promise and the two ends that settle it.
function later() {
  let resolve, reject;
  const promise = new Promise((res, rej) => { resolve = res; reject = rej; });
  return { promise, resolve, reject };
}

// An answer as the module reads a fetch Response, its body already read,
// so taking it runs no I/O: the driver's order alone decides what happens.
export function heldResponse({ status, type, body, redirected = false, url = '' }) {
  return {
    ok: status >= 200 && status < 300,
    status,
    redirected,
    url,
    headers: { get: k => (k.toLowerCase() === 'content-type' ? type : null) },
    json: async () => JSON.parse(body),
    text: async () => body,
  };
}

// The transport, with two places a request waits: the outbox (made, not
// yet sent: deliver sends the oldest) and the inbox (answered, not yet
// handed to the module: release hands over the oldest). What a request
// is: {kind: 'save' | 'hash' | 'leaving' | 'post', pairs, query,
// keepalive}; post is Done's form (or a link's): form() its fields as the
// page's hidden inputs hold them, with the text. A request whose signal
// aborts (its time limit, a poll's question as a save is queued) fails as
// fetch's does: not sent yet, it leaves the outbox and never reaches the
// server; answered already, its answer is lost (release fails it).
export function heldTransport(form) {
  const outbox = [];
  const inbox = [];
  const hold = (req, signal) => {
    const d = later();
    const held = { ...req, settle: d };
    outbox.push(held);
    signal?.addEventListener('abort', () => {
      const at = outbox.indexOf(held);
      if (at >= 0) outbox.splice(at, 1);
      for (const x of inbox) if (x.req === held) x.lost = true;
      d.reject(new DOMException('The operation was aborted.', 'AbortError'));
    });
    return d.promise;
  };
  return {
    outbox,
    inbox,
    api: {
      save: (pairs, { keepalive, signal } = {}) => hold({ kind: 'save', pairs: pairs.map(([k, v]) => [k, v == null ? '' : String(v)]), keepalive: !!keepalive }, signal),
      hash: (query, { signal } = {}) => hold({ kind: 'hash', query: { ...query } }, signal),
      leaving: () => hold({ kind: 'leaving', query: { leaving: '1' }, keepalive: true }),
      post: (text, { signal } = {}) => hold({ kind: 'post', pairs: [...form(), ['content', text]] }, signal),
    },
  };
}

// The ui: every effect recorded in log (as {ui, …}, what the trace
// compares), the dot's and the banner's state kept for the oracles.
// applyMerged puts the text into the surface, as the page does; one put in
// while a composition is open or the banner is up (but by Keep mine,
// putting a left draft back: state.choosing) is noted in state.badTakes.
// fields: the form's hidden inputs, as the module leaves them. Where the
// page goes (reload, go, resubmit, submitChecked) is handed to away(what,
// url), which the driver acts on.
export function recordingUi(surface, log, fields, away) {
  const state = { dot: false, banner: false, notes: 0, applied: 0, badTakes: [], said: [], choosing: false, notSaved: null, shown: 0 };
  const ui = {
    dot(unsaved) { state.dot = unsaved; log.push({ ui: 'dot', unsaved }); },
    mergeNote(by) { state.notes++; log.push({ ui: 'mergeNote', by }); },
    // Who else is editing: by the wall clock (the server's note of who
    // is open), so it is kept apart from what a trace compares.
    editing(others) { state.editing = (others || []).map(o => o.name); },
    applyMerged(text) {
      if (surface().comp) state.badTakes.push({ why: 'composing', text });
      if (state.banner && !state.choosing) state.badTakes.push({ why: 'banner', text });
      state.applied++;
      surface().applyText(text);
      log.push({ ui: 'applyMerged', text });
      return true;
    },
    fields(changed) {
      log.push({ ui: 'fields', changed });
      if ('hash' in changed) fields.set('file_hash', changed.hash);
      if ('start' in changed) { fields.set('start_char', changed.start); fields.set('end_char', changed.end); }
      if ('heading' in changed) fields.set('section_heading', changed.heading);
      if ('leftBase' in changed) fields.delete('left_base');
    },
    conflict(info) {
      state.banner = true;
      state.shown++;
      log.push({ ui: 'conflict', error: info?.error ?? null, left: !!info?.left });
      return {
        say: async (what, res) => { state.said.push(what); log.push({ ui: 'say', what, status: res?.status ?? null }); },
        remove: () => { state.banner = false; log.push({ ui: 'bannerGone' }); },
      };
    },
    // The Not saved notice: up (its reason) until saveFailedGone.
    saveFailed(res, why) {
      state.notSaved = why ?? 'failed';
      log.push({ ui: 'saveFailed', status: res?.status ?? null, why: why ?? null });
    },
    saveFailedGone() { state.notSaved = null; log.push({ ui: 'saveFailedGone' }); },
    toMarkdown() { return true; },
    reload() { log.push({ ui: 'reload' }); away('reload'); },
    go(url) { log.push({ ui: 'go', url: new URL(url).pathname }); away('go', url); },
    resubmit() { log.push({ ui: 'resubmit' }); away('resubmit'); },
    submitChecked() { log.push({ ui: 'submitChecked' }); away('submitChecked'); },
  };
  return { ui, state };
}

// The real server, as one user's browser reaches it: a session from
// POST /login (its cookies kept), and the requests the editor makes, no
// Origin sent (as a same-origin fetch: none here at all, so the server's
// cross-site check passes, and the probe at the start says so).
export function serverUser(base, name) {
  const jar = new Map();
  const cookie = () => [...jar].map(([k, v]) => `${k}=${v}`).join('; ');
  const keep = res => {
    for (const raw of res.headers.getSetCookie?.() ?? []) {
      const [pair, ...attrs] = raw.split(';');
      const eq = pair.indexOf('=');
      const key = pair.slice(0, eq).trim();
      const gone = attrs.some(a => /^\s*max-age=(0|-1)\s*$/i.test(a));
      if (gone || pair.slice(eq + 1) === '') jar.delete(key);
      else jar.set(key, pair.slice(eq + 1));
    }
  };
  async function request(path, { method = 'GET', body, redirect = 'manual' } = {}) {
    const res = await fetch(base + path, { method, body, redirect, headers: { cookie: cookie() } });
    keep(res);
    const text = await res.text();
    return { status: res.status, type: res.headers.get('content-type') || '', body: text,
             redirected: res.redirected, url: res.url, location: res.headers.get('location') };
  }
  return {
    name,
    request,
    async login(password) {
      const res = await request('/login', { method: 'POST', body: new URLSearchParams({ username: name, password }) });
      if (res.status !== 302 || !jar.has('session')) throw new Error(`${name}'s sign-in: ${res.status}`);
    },
  };
}

// The assistant: MCP's edit_page with a user's token (POST /mcp), as an
// AI client writes a page. Answers whether it wrote.
export function serverAssistant(base, token) {
  let id = 0;
  return {
    async editPage(slug, oldString, newString) {
      const res = await fetch(`${base}/mcp`, {
        method: 'POST',
        headers: { authorization: `Bearer ${token}`, 'content-type': 'application/json' },
        body: JSON.stringify({ jsonrpc: '2.0', id: ++id, method: 'tools/call',
                               params: { name: 'edit_page', arguments: { slug, old_string: oldString, new_string: newString } } }),
      });
      const json = await res.json();
      if (res.status !== 200 || !json.result) throw new Error(`the assistant's edit_page: ${res.status} ${JSON.stringify(json)}`);
      return !json.result.isError;
    },
  };
}

// What GET /edit/<slug> gives the editor (templates/edit.html): the text,
// the hash and the hidden fields, as js/editor.js reads them.
export function editPage(html) {
  const unescape = s => s
    .replace(/&#(\d+);/g, (_, n) => String.fromCodePoint(Number(n)))
    .replace(/&#x([0-9a-f]+);/gi, (_, n) => String.fromCodePoint(parseInt(n, 16)))
    .replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&quot;/g, '"').replace(/&amp;/g, '&');
  const input = id => {
    const m = html.match(new RegExp(`<input[^>]*id="${id}"[^>]*>`));
    if (!m) return null;
    const name = m[0].match(/name="([^"]*)"/);
    const value = m[0].match(/value="([^"]*)"/);
    return [name ? name[1] : id, value ? unescape(value[1]) : ''];
  };
  const area = html.match(/<textarea id="editor-textarea"[^>]*>([\s\S]*?)<\/textarea>/);
  if (!area) return null;
  // The HTML parser drops one line break right after <textarea>.
  const text = unescape(area[1]).replace(/^\n/, '');
  const hash = input('section-file-hash');
  // The form's hidden inputs, by name, as Done's post sends them.
  const form = new Map(['section-file-hash', 'left-draft-base', 'editor-new', 'space-new-on', 'space-new-slug',
                        'section-start-char', 'section-end-char', 'section-idx', 'section-heading']
    .map(input).filter(Boolean));
  const action = html.match(/<form id="editor-form"[^>]*action="([^"]*)"/);
  const editPath = action ? unescape(action[1]) : null;
  // Changes left here in conflict (#left-draft): offered with the banner.
  const leftOf = id => {
    const m = html.match(new RegExp(`<textarea id="${id}"[^>]*>([\\s\\S]*?)</textarea>`));
    return m ? unescape(m[1]).replace(/^\n/, '') : null;
  };
  const leftAt = html.match(/<div id="left-draft" hidden data-at="([^"]*)"/);
  const left = leftAt ? { left: { content: leftOf('left-draft-content'), at: unescape(leftAt[1]) },
                          conflict: leftOf('left-draft-conflict') ?? undefined } : null;
  const start = input('section-start-char');
  return {
    text,
    form,
    left,
    page: {
      hash: hash ? hash[1] : undefined,
      hasHashField: !!hash,
      isNew: !!input('editor-new'),
      leftBase: input('left-draft-base'),
      linkFields: ['space-new-on', 'space-new-slug'].map(input).filter(Boolean),
      section: start
        ? { start: start[1], end: input('section-end-char')[1], idx: input('section-idx')[1], heading: input('section-heading')[1] }
        : null,
      canSave: true,
      canPoll: true,
      editPath,
      viewPath: editPath && editPath.replace(/^\/edit\//, '/page/'),
    },
  };
}

// localStorage as the copies of unsaved text use it (public/js/editcopy.js,
// tests/test_editsync.py): getItem, setItem, removeItem, key and length
// over a Map (items). throws: the calls that throw, as a browser's storage
// turned off ('all') or full ('set'); every call's name in `calls`.
export function fakeStorage({ throws = null } = {}) {
  const items = new Map();
  const calls = [];
  const call = name => {
    calls.push(name);
    if (throws === 'all' || throws === name) throw new Error('storage: ' + name);
  };
  return {
    items,
    calls,
    get length() { call('length'); return items.size; },
    key(i) { call('key'); return [...items.keys()][i] ?? null; },
    getItem(k) { call('get'); return items.has(k) ? items.get(k) : null; },
    setItem(k, v) { call('set'); items.set(k, String(v)); },
    removeItem(k) { call('remove'); items.delete(k); },
  };
}
