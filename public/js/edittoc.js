// ── The editor's "On this page" ──────────────────────────────────────────────

// While editing, the left column's list (rail_toc's live nav in
// templates/partials/page.html) is the text's ## and ### headings, as the
// view's is the saved page's (railToc in go/internal/web/views.go: the same
// markup, and only from three headings on). It is made again 300ms after
// the text last changed, and at once when the editor's surface changes. A
// click scrolls the editor to its heading, below the bars, and puts nothing
// in the URL; js/chrome.js marks the one being read. The view's list comes
// with the page from the server; the editor's can't: it follows the text
// typed, which only the browser has.

import { followToc } from './chrome.js';
import { markdownBlocks } from './mdtext.js';

// As railTocMinHeadings in go/internal/web/views.go.
const TOC_MIN_HEADINGS = 3;

// headings(): the live surface's, each { level, label, top() (in the
// window, null when not shown), go() }. Returns update(now): the list made
// again, now or after the pause.
export function editorToc(nav, headings) {
  if (!nav) return () => {};
  let timer = 0;
  function build() {
    const list = headings();
    const ul = document.createElement('ul');
    const entries = list.map(h => {
      const li = document.createElement('li'), a = document.createElement('a');
      if (h.level === 3) li.className = 'toc-h3';
      a.href = '#';
      a.textContent = h.label;
      a.addEventListener('click', e => { e.preventDefault(); h.go(); });
      li.append(a);
      ul.append(li);
      return [a, h.top];
    });
    nav.querySelector(':scope > ul')?.remove();
    nav.append(ul);
    nav.hidden = list.length < TOC_MIN_HEADINGS;
    followToc(nav.hidden ? [] : entries);
  }
  return (now = false) => {
    clearTimeout(timer);
    if (now) build();
    else timer = setTimeout(build, 300);
  };
}

// The scroll padding the bars take at the window's top (style.css, Editing).
const barsRoom = () => parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) || 0;

// The visual editor's top-level ## and ### headings (its ProseMirror's).
export function visualHeadings(pm) {
  return [...(pm?.querySelectorAll(':scope > :is(h2, h3)') || [])].map(el => ({
    level: el.tagName === 'H3' ? 3 : 2,
    label: el.textContent.trim(),
    top: () => (el.getClientRects().length ? el.getBoundingClientRect().top : null),
    go: () => el.scrollIntoView({ block: 'start' }),
  })).filter(h => h.label);
}

// The markdown surface's ## and ### lines (not in code or math: blocks of
// their own, mdtext.js markdownBlocks), their inline markup left out; a
// click puts the caret at the line's start.
export function markdownHeadings(md) {
  const lines = md.getText().split('\n');
  const offsets = [];
  let pos = 0;
  lines.forEach(line => { offsets.push(pos); pos += line.length + 1; });
  const found = markdownBlocks(lines).flatMap(i => {
    const m = /^ {0,3}(#{2,3})[ \t]+(.*?)(?:[ \t]+#+)?[ \t]*$/.exec(lines[i]);
    if (!m) return [];
    const label = m[2].replace(/\[\[(?:[^\]|]*\|)?([^\]]*)\]\]/g, '$1').replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
      .replace(/[*_`~]+/g, '').trim();
    return label ? [{ level: m[1].length, label, at: offsets[i] }] : [];
  });
  const at = md.measure(found.map(h => h.at));
  const topOf = k => at.top(k);
  return found.map((h, k) => ({
    level: h.level,
    label: h.label,
    top: () => topOf(k),
    go: () => {
      md.focus({ preventScroll: true });
      md.placeCaret(h.at);
      const top = topOf(k);
      if (top !== null) window.scrollBy(0, top - barsRoom());
    },
  }));
}
