// ── The reader's place, between a page's view and its editor ─────────────────

// Edit (its link or E) and leaving the editor (Done, or any other way out)
// keep the first block that starts below the bars (the site's top bar, the
// editor's formatting bar or toolbar under it): its text
// (blockPrint), its number among the page's blocks (the view's article's,
// the editor's after its frontmatter and title, which the view shows
// elsewhere) and how far below the bar it is. The page opened next, the
// editor or the view, scrolls the block of the same text nearest that
// number to the same place; with none (the block deleted) it opens at its
// top. Kept for the browser's tab (sessionStorage), for one page and one
// way (to: 'edit' or 'view'), taken once, and only for a minute.

const PLACE = 'zone_place';
const PLACE_AGE = 60 * 1000;

// A block's text as compared: letters and digits only (the view's ✎ and
// marks, the editors' chips and markup differ), its first 48.
export const blockPrint = text => (text || '').replace(/[^\p{L}\p{N}]+/gu, '').slice(0, 48);

// A markdown block's print, its markup (line marks, link targets) left out.
export const markdownPrint = src => blockPrint(src.split('\n')
  .map(l => l.replace(/^\s*(?:(?:>\s?)+|[-*+]\s+(?:\[[ xX]\]\s+)?|\d{1,9}[.)]\s+|#{1,6}\s+)/, '')).join(' ')
  .replace(/\[\[[^\]|]*\|/g, '').replace(/\]\([^)]*\)/g, ''));

// Two prints of one block, near its number (within 3: the view counts its
// own wrappers, the editors their own nodes), told apart from the same
// print anywhere: both long enough and one holding the other's first 12
// (a link's or a chip's text may differ after them).
const nearPrint = (a, b) => a.length >= 12 && b.length >= 12 && (a.includes(b.slice(0, 12)) || b.includes(a.slice(0, 12)));

// The lowest bar the text scrolls under: the site's top bar (0 once it
// has scrolled away), in the markdown editor its formatting bar below it,
// in the visual editor its toolbar where it sticks there (a wide screen;
// a phone's is below the text).
function barLine() {
  const bars = [...document.querySelectorAll('.top-bar, .editor-body > .format-bar:not([hidden]), .zv-wrap:not([hidden]) > .zv-toolbar')]
    .filter(bar => !bar.matches('.zv-toolbar') || getComputedStyle(bar).position === 'sticky');
  return Math.max(0, ...bars.map(bar => bar.getBoundingClientRect().bottom));
}

// Keep the place for the page opened next (page: the editor's path, to:
// where it is opened). blocks: the page's, in order, each { top(),
// bottom(), print }. A window at its top keeps none, and drops one kept
// before (Back left it there): the next opens at its top too.
export function keepPlace(page, to, blocks) {
  const drop = () => { try { sessionStorage.removeItem(PLACE); } catch (_) { /* no storage */ } };
  if (window.scrollY <= 0) return drop();
  const line = barLine();
  // The first block that starts in the window (a block's height differs in
  // the markdown field), or the one that fills it.
  let i = blocks.findIndex(b => b.print && b.top() >= line - 1);
  if (i < 0 || blocks[i].top() > window.innerHeight) i = blocks.findIndex(b => b.print && b.bottom() > line + 1);
  if (i < 0 || blocks[i].top() > window.innerHeight) return drop();
  const spot = { page, to, i, print: blocks[i].print, top: blocks[i].top() - line, at: Date.now() };
  try { sessionStorage.setItem(PLACE, JSON.stringify(spot)); } catch (_) { /* no storage: the page opens at its top */ }
}

// The place kept for this page and way, taken; null when there is none.
// One not as kept here (storage another script wrote) is none.
export function takePlace(page, to) {
  let spot;
  try {
    spot = JSON.parse(sessionStorage.getItem(PLACE) || 'null');
    if (!spot || spot.page !== page || spot.to !== to) return null;
    sessionStorage.removeItem(PLACE);
  } catch (_) { return null; }
  const fine = typeof spot.print === 'string' && Number.isFinite(spot.top) && Number.isFinite(spot.i) && Number.isFinite(spot.at);
  return fine && Date.now() - spot.at < PLACE_AGE ? spot : null;
}

// Scroll the block matching the place to where it was; the block, or null
// when none matches (the window left as it is).
export function goToPlace(spot, blocks) {
  const nearest = ok => blocks.reduce((best, b, i) => (b.print && ok(b.print, i)
    && (best < 0 || Math.abs(i - spot.i) < Math.abs(best - spot.i)) ? i : best), -1);
  let best = nearest(p => p === spot.print);
  if (best < 0) best = nearest((p, i) => Math.abs(i - spot.i) <= 3 && nearPrint(p, spot.print));
  if (best < 0) return null;
  // Twice: a bar that doesn't stick (the view's) may scroll away meanwhile.
  for (let k = 0; k < 2; k++) window.scrollBy(0, blocks[best].top() - barLine() - spot.top);
  return blocks[best];
}

// An element as a block.
export const elementBlock = (el, text = el.textContent) => ({
  el,
  top: () => el.getBoundingClientRect().top,
  bottom: () => el.getBoundingClientRect().bottom,
  print: blockPrint(text),
});
