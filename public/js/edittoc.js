// ── The editor's "On this page" ──────────────────────────────────────────────

// While editing, the right column's list (rail_toc's live nav in
// templates/partials/page.html) is the text's ## and ### headings, as the
// view's is the saved page's (railToc in go/internal/web/views.go: the same
// markup, and only from three headings on). It is made again 300ms after
// the text last changed, and at once when the editor's surface changes. A
// click scrolls the editor to its heading, below the bars, and puts nothing
// in the URL (from the column opened as a menu, js/chrome.js, the text has
// the focus then, but not on touch, where the keyboard would come up);
// js/chrome.js marks the one being read. The view's list comes with the page
// from the server; the editor's can't: it follows the text typed, which only
// the browser has.

import { followToc } from './chrome.js';
import { markdownBlocks } from './mdtext.js';

// As railTocMinHeadings in go/internal/web/views.go.
const TOC_MIN_HEADINGS = 3;

// headings(): the live surface's, each { level, label, top() (in the
// window, null when not shown), go() }; focus(): puts the focus in it.
// Returns update(now): the list made again, now or after the pause.
export function editorToc(nav, headings, focus) {
  if (!nav) return () => {};
  let timer = 0;
  function build() {
    // Not shown (a phone, a narrower window, the preview in the column's
    // place): nothing made, nothing marked, until the column shows.
    if (!nav.closest('.rail')?.getClientRects().length) {
      followToc([]);
      return;
    }
    const list = headings();
    let links = [...nav.querySelectorAll('a')];
    // The same headings: the links stay (a press on one meanwhile is still
    // its click) and only learn where their headings are now.
    const drawn = (a, h) => a.textContent === h.label && a.parentElement.className === levelClass(h);
    if (links.length !== list.length || !links.every((a, i) => drawn(a, list[i]))) {
      const at = links.indexOf(document.activeElement);
      links = drawList(nav, list);
      // The focus stays on its line of the list.
      if (at >= 0) links[Math.min(at, links.length - 1)]?.focus({ preventScroll: true });
    }
    links.forEach((a, i) => {
      a.onclick = e => {
        e.preventDefault();
        list[i].go();
        if (nav.closest('.rail.open') && !matchMedia('(pointer: coarse)').matches) focus();
      };
    });
    nav.hidden = list.length < TOC_MIN_HEADINGS;
    followToc(nav.hidden ? [] : links.map((a, i) => [a, list[i].top]));
  }
  const update = (now = false) => {
    clearTimeout(timer);
    if (now) build();
    else timer = setTimeout(build, 300);
  };
  // The column shown again (F2 hiding the preview, a wider window): the
  // list is made then, as it wasn't while hidden.
  const rail = nav.closest('.rail');
  if (rail) new ResizeObserver(() => update()).observe(rail);
  rail?.addEventListener('zone:toc-open', () => update(true));
  return update;
}

const levelClass = h => (h.level === 3 ? 'toc-h3' : '');

// The headings' list put in nav, in place of the one there; its links.
function drawList(nav, list) {
  const ul = document.createElement('ul');
  const links = list.map(h => {
    const li = document.createElement('li'), a = document.createElement('a');
    li.className = levelClass(h);
    a.href = '#';
    a.textContent = h.label;
    li.append(a);
    ul.append(li);
    return a;
  });
  nav.querySelector(':scope > ul')?.remove();
  nav.append(ul);
  return links;
}

// The scroll padding the bars take at the window's top (style.css, Editing).
const barsRoom = () => parseFloat(getComputedStyle(document.documentElement).scrollPaddingTop) || 0;

// The visual editor's top-level ## and ### headings (its ProseMirror's); a
// click scrolls to one and puts the caret there, the focus left on the
// list, as the view's link leaves it.
export function visualHeadings(pm, editor) {
  return [...(pm?.querySelectorAll(':scope > :is(h2, h3)') || [])].map(el => ({
    level: el.tagName === 'H3' ? 3 : 2,
    label: el.textContent.trim(),
    top: () => (el.getClientRects().length ? el.getBoundingClientRect().top : null),
    go: () => {
      el.scrollIntoView({ block: 'start' });
      editor.commands.setTextSelection(editor.view.posAtDOM(el, 0));
    },
  })).filter(h => h.label);
}

// The markdown surface's ## and ### lines and its setext (---) headings
// (not in code or math: blocks of their own, mdtext.js markdownBlocks),
// links as their text and paired emphasis left out, as the view's labels
// are; a click puts the caret at the heading, as the visual editor's.
export function markdownHeadings(md) {
  const lines = md.getText().split('\n');
  const offsets = [];
  let pos = 0;
  lines.forEach(line => { offsets.push(pos); pos += line.length + 1; });
  // Not in the frontmatter, whose closing --- would make a setext heading.
  const body = lines[0]?.trim() === '---' ? lines.findIndex((l, i) => i > 0 && l.trim() === '---') + 1 : 0;
  const found = markdownBlocks(lines).flatMap(i => {
    if (i < body) return [];
    const atx = /^ {0,3}(#{2,3})[ \t]+(.*?)(?:[ \t]+#+)?[ \t]*$/.exec(lines[i]);
    const setext = !atx && /^ {0,3}-+[ \t]*$/.test(lines[i + 1] || '') && !/^ {0,3}(?:[-*+>]|\d{1,9}[.)])[ \t]/.test(lines[i]);
    if (!atx && !setext) return [];
    const label = headingLabel(atx ? atx[2] : lines[i]);
    return label ? [{ level: atx ? atx[1].length : 2, label, at: offsets[i] }] : [];
  });
  const at = md.measure(found.map(h => h.at));
  const topOf = k => at.top(k);
  return found.map((h, k) => ({
    level: h.level,
    label: h.label,
    top: () => topOf(k),
    go: () => {
      md.placeCaret(h.at);
      const top = topOf(k);
      if (top !== null) window.scrollBy(0, top - barsRoom());
    },
  }));
}

// A heading's text as the view's TOC shows it: wikilinks and links as
// their text, paired emphasis, strikethrough and code marks left out (a
// lone _ or * stays, as in snake_case).
const headingLabel = text => text
  .replace(/\[\[(?:[^\]|]*\|)?([^\]]*)\]\]/g, '$1').replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1')
  .replace(/(\*\*|__|~~|\*|_|`)(?=\S)(.+?)(?<=\S)\1/g, '$2').trim();
