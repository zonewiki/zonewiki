import { covered, setPreference } from './util.js';

// ── The sidebar's button ─────────────────────────────────────────────────────
// It collapses the sidebar to a strip of icons and opens it again (also b).
// Where there is room for its names beside the page, the page moves and the
// browser remembers it: a cookie, so the server draws the next page that way
// (html.nav-collapsed). Where there is none the sidebar opens over the page
// (.over), until Esc, a click beside it or the focus going elsewhere, and
// nothing is remembered. Which of the two it is only the stylesheet knows
// (--nav-fits, Sidebar in style.css). A page before a login has no sidebar,
// a phone doesn't show the button.

const root = document.documentElement;
const sidebar = document.querySelector('.sidebar');
const button = document.querySelector('.sidebar-toggle');
const backdrop = document.querySelector('.sidebar-backdrop');

const fits = () => getComputedStyle(root).getPropertyValue('--nav-fits').trim() === 'yes';
const isOver = () => sidebar.classList.contains('over');
const shows = el => el.getClientRects().length > 0;

function setOver(on) {
  sidebar.classList.toggle('over', on);
  backdrop.hidden = !on;
  document[on ? 'addEventListener' : 'removeEventListener']('keydown', onKey, true);
  document[on ? 'addEventListener' : 'removeEventListener']('focusin', onFocus);
  update();
}

// In the capture phase, so the Esc that closes it does nothing in the page.
function onKey(e) {
  if (e.key !== 'Escape' || covered()) return;
  if (e.target.matches('.sidebar input') && e.target.value !== '') return;   // the field's first: it empties it
  e.preventDefault();
  e.stopPropagation();
  setOver(false);
  button.focus();
}

function onFocus(e) {
  if (!e.target.closest?.('.sidebar, .module-menu')) setOver(false);
}

// What the button says of the sidebar; one open over the page closes once
// there is room beside it, or no sidebar at all (a phone's width). A line with
// the focus that no longer shows leaves it to the button.
function update() {
  if (isOver() && (fits() || !shows(button))) { setOver(false); return; }
  button.setAttribute('aria-expanded', String(isOver() || (fits() && !root.classList.contains('nav-collapsed'))));
  if (held && !shows(held) && [held, document.body].includes(document.activeElement)) button.focus({ preventScroll: true });
}

// What in the sidebar has the focus. Kept when it is hidden with it: the
// browser may have taken the focus off it before update asks.
let held = null;

export function toggleSidebar() {
  if (!button || !shows(button) || covered()) return;
  if (fits() && !isOver()) {
    const collapsed = root.classList.toggle('nav-collapsed');
    setPreference(root.dataset.navCookie, collapsed ? '1' : '');
    update();
    // The page is as wide as in another window: what measures itself then does now.
    window.dispatchEvent(new Event('resize'));
    return;
  }
  setOver(!isOver());
  button.focus({ preventScroll: true });
}

// ── Its sections ─────────────────────────────────────────────────────────────
// A heading folds its section to the view's own line, and unfolds it. The
// browser remembers which are folded (a cookie, as above): their keys, those of
// a section this view doesn't have too (Private spaces in sharing mode).
document.querySelectorAll('.nav-section > .sidebar-heading').forEach(heading => {
  heading.addEventListener('click', () => {
    const section = heading.parentElement, name = root.dataset.foldCookie;
    const on = section.classList.toggle('folded');
    heading.setAttribute('aria-expanded', String(!on));
    // The view's line may be in More lists, shut by hand.
    const holds = section.querySelector('details:has([aria-current="page"])');
    if (on && holds) holds.open = true;
    // Or hidden by what is typed in the lists' find field, which goes as well.
    const find = section.querySelector('.lists-rail-filter');
    if (on && find?.value) {
      find.value = '';
      find.dispatchEvent(new Event('input'));   // js/listsrow.js shows every list again
    }
    const had = document.cookie.split('; ').find(c => c.startsWith(name + '='))?.slice(name.length + 1).split('.') || [];
    const folded = had.filter(key => key && key !== section.dataset.section);
    if (on) folded.push(section.dataset.section);
    setPreference(name, folded.join('.'));
  });
});

if (button) {
  button.hidden = false;
  button.addEventListener('click', toggleSidebar);
  backdrop.addEventListener('click', () => setOver(false));
  // The window's width and the editor's preview change it without a word: a
  // collapsed one is as wide beside the preview as without, so that too.
  const sizes = new ResizeObserver(update);
  for (const el of [sidebar, backdrop, document.querySelector('.preview-pane')]) if (el) sizes.observe(el);
  document.addEventListener('focusin', e => { held = sidebar.contains(e.target) ? e.target : null; });
  sidebar.addEventListener('focusout', e => { if (shows(e.target)) held = null; });
  // A browser that keeps the page left by one of its links shows it again as it was.
  window.addEventListener('pagehide', () => { if (isOver()) setOver(false); });
  update();
}
