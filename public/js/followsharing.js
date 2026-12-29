// ── Sharing mode in the other tabs ───────────────────────────────────────────
// Turned on in one tab, sharing mode is on for all of this browser (its
// cookie), but a page already open was rendered before: one not for sharing
// could still be read there. So the tab that turns it on tells the others, and
// each shows the bar, hides what is around the page (html.sharing in
// style.css) and reloads; where a reload could lose something (mayLose) only
// once it no longer can: it looks again each second. The message says only
// when to look; the cookie says whether. A tab that missed it (still loading,
// frozen in the background, brought back by Back) looks as its scripts run and
// as it is shown. Turning it off tells no one: a tab still in sharing mode
// shows too little, never too much.
import { sharingCookie, sharingOn } from './sharing.js';
import { mayLose } from './unsaved.js';

const FOLLOWED = 'zone-followed';   // in this tab: the page is loading because of follow
const tabs = channel();
let kept = false;      // in sharing mode by the class alone: the page is as it was
let told = false;      // the page's scripts know (zone:sharing)
let again = 0;         // no reload before this time: one is under way and would start over (the page still there then, it failed), or the user is going elsewhere
let wait = 5000;       // how long a reload may take, doubled each time
let reloading = false; // by follow, the page still there
let tried = loadedByFollow();   // it did, and the server left sharing mode out: not again
let next = 0;

function channel() {
  try { return new window.BroadcastChannel('zone-sharing'); } catch (_) { return null; }
}

function loadedByFollow() {
  try {
    const was = sessionStorage.getItem(FOLLOWED);
    sessionStorage.removeItem(FOLLOWED);
    return !!was;
  } catch (_) {
    // Nothing can be kept: any reload may have been follow's.
    return /** @type {PerformanceNavigationTiming} */ (performance.getEntriesByType('navigation')[0])?.type === 'reload';
  }
}

function follow() {
  if (sharingOn() && !kept || document.querySelector('.login-form')) return;   // the sign-in page shows nothing to hide
  if (document.cookie.split('; ').includes(`${sharingCookie()}=1`)) {
    kept = true;
    document.documentElement.classList.add('sharing');
    // What a script keeps from before (a list of pages, an open search) goes.
    if (!told) document.dispatchEvent(new Event('zone:sharing'));
    told = true;
    if (Date.now() >= again && !tried && !mayLose()) reload();
  } else told = false;   // off again: what is asked for now is from before the next time
  clearTimeout(next);
  if (kept) next = setTimeout(follow, 1000);
}

function reload() {
  reloading = true;
  again = Date.now() + wait;
  wait *= 2;
  try { sessionStorage.setItem(FOLLOWED, '1'); } catch (_) { /* loadedByFollow */ }
  location.reload();
}

// The page takes keys until the reload's answer is there, and would go with
// what was typed. So the first key, press or input stops the reload, and the
// end of a press begun before it (a file dropped or pasted from a menu, a
// click), before what it sends, which the stop would end too; a second later
// follow asks mayLose again.
for (const type of ['keydown', 'pointerdown', 'input', 'click', 'drop', 'paste', 'touchend']) {
  document.addEventListener(type, () => {
    if (!reloading) return;
    reloading = false;
    again = Date.now() + 1000;
    wait = 5000;
    loadedByFollow();   // it won't be
    window.stop();
  }, true);
}
// A link just followed: a reload would cancel it. (js/unsaved.js sends this event too, untrusted.)
window.addEventListener('beforeunload', e => { if (e.isTrusted && !reloading) again = Date.now() + wait; });

// Called once the cookie is set, by the tab that turned sharing mode on.
export function tellTabs() { tabs?.postMessage('on'); }

function lookAnew() {
  told = tried = false;
  follow();
}
// Again a little later: the cookie may reach this tab after the message.
tabs?.addEventListener('message', () => { lookAnew(); if (!kept) setTimeout(follow, 1000); });
window.addEventListener('pageshow', e => { if (e.persisted) { again = 0; lookAnew(); } else follow(); });
document.addEventListener('visibilitychange', () => { if (!document.hidden) follow(); });
follow();
