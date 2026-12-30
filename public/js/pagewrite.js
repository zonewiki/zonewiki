// ── Writes that name the page's user ─────────────────────────────────────────
// A page stays open when its user's session ends, and someone else may sign
// in in the same browser meanwhile. So each write a script makes says whom
// its page was opened for, and the server does none under another user's
// session, nor under none (Whom a page was opened for in
// docs/spec/security.md). A form the browser posts itself says it in its
// first field (js/forms.js). Every write goes through sendWrite but the
// import's, which needs an XMLHttpRequest: ESLint refuses a bare one
// (tests/eslint/). Import-free, so a test runs it in Node
// (tests/test_page_user.py).

// The user this page was served for, '' a visitor. Read as a write is made.
export const pageUser = () => document.body.dataset.user || '';
/** @returns {Record<string, string>} */
export const pageUserHeader = () => ({ 'Zone-Page-User': pageUser() });

// Whether a write is under way, or ended less than a second ago: its answer is
// still being read then, and the next of a queue may follow.
let out = 0, ended = -Infinity;
export const writing = () => out > 0 || Date.now() - ended < 1000;

// A write (a POST, or the method said), with fetch's options and answer. One
// sent on to a sign-in page (a visitor's that needs a user, or a proxy's
// doing) wasn't done, and that page's 200 would read as "saved": the answer
// is then a 401 that says so, and what helps: a visitor's page writes nothing
// once someone has signed in, so it is to be reloaded, what was typed copied
// first.
/** @param {string} path @param {RequestInit & {headers?: Record<string, string>}} [opts] */
export async function sendWrite(path, { method = 'POST', headers = {}, ...opts } = {}) {
  let res;
  out++;
  try {
    res = await fetch(path, { ...opts, method, headers: { ...headers, ...pageUserHeader() } });
  } finally {
    out--;
    ended = Date.now();
  }
  if (!res.redirected || new URL(res.url).pathname !== '/login') return res;
  res.text().catch(() => {});   // left unread, it would hold its connection
  const then = pageUser() ? 'Sign in in another tab, then try again here.'
    : 'Copy anything you typed, sign in in another tab, then reload the page.';
  return new Response(`Not saved: this needs signing in. ${then}`,
    { status: 401, headers: { 'Content-Type': 'text/plain; charset=utf-8' } });
}

// Why a write was refused, in the server's words ({"error": …}, or a short
// plain text), else fallback: a page of HTML says nothing here, nor does a
// refusal without words ("Bad Request"), nor an error of the server's in plain
// text ("Internal Server Error"), but that the wiki is full (507) or what
// was saved (landingSaid in go/internal/web/tasksapi.go).
/** @param {Response} res @param {string} fallback */
export async function whyNot(res, fallback) {
  const said = (await res.text().catch(() => '')).trim();
  try {
    const { error } = JSON.parse(said);
    if (error && typeof error === 'string') return error;
  } catch (_) { /* not JSON */ }
  const plain = (res.headers.get('Content-Type') || '').startsWith('text/plain') && (res.status < 500 || res.status === 507 || /^(Saved|Not saved|Nothing was changed)\b/.test(said))
    && !['Bad Request', '404 page not found'].includes(said);
  return plain && said && said.length < 300 ? said : fallback;
}

export const CANT_TELL = "Can't tell whether that was saved";   // as js/navedit.js says it

// Why an answer that isn't the route's own yes says that nothing was saved
// (refused, where the server gives no reason), or that it can't be told.
/** @param {Response} res @param {string} refused */
export const notSaved = (res, refused) => whyNot(res, res.status >= 400 && res.status < 500 ? refused : CANT_TELL);

// Whether an answer is /api/tasks/settings' own yes, {"ok": true}: a proxy's
// page is a 200 too.
/** @param {Response} res */
export const saidOk = async res => res.ok && (await res.clone().json().catch(() => null))?.ok === true;
