// ── Enlarging an image or a diagram ───────────────────────────────────────────
// A click on an image or a Mermaid diagram, or Enter on it, opens it over the
// whole window, fitted to it, to be zoomed (+ and −, the wheel, a pinch) and
// dragged. renderFigures (js/figures.js) says which: those of a page's text
// and of a task's notes and comments.

import { html, putHtml } from './html.js';
import { ICONS } from './icons.js';

const WHERE = 'article.page-content, .task-desc, .task-comment-body';
// What a page's writer gave a click of its own, and the task dialog's editor.
const NOT = 'a, button, summary, label, .task-notes-preview';
const ICON = 100;   // px: a smaller image, shown no smaller than it is, is an icon
const PAD_X = 16, PAD_Y = 56;   // the room left around a fitted figure (the buttons are in it)

const known = new WeakSet();

// Make el, an image or a diagram's .mermaid-diagram, open enlarged.
export function enlargeable(el) {
  if (known.has(el) || !el.closest(WHERE) || el.closest(NOT)) return;
  known.add(el);
  el.classList.add('enlargeable');
  el.tabIndex = 0;
  const image = el.tagName === 'IMG';
  // A diagram stays a group: a button's content (its text, its links) isn't read out.
  el.setAttribute('role', image ? 'button' : 'group');
  el.setAttribute('aria-label', !image ? 'Diagram, Enter enlarges it' : el.alt ? `Enlarge image: ${el.alt}` : 'Enlarge image');
  el.addEventListener('click', e => {
    // A link in a diagram is followed; the click that ends selecting its text opens nothing.
    const selection = getSelection();
    const selecting = !selection.isCollapsed && el.contains(selection.anchorNode);
    if (!e.target.closest('a') && !selecting) openEnlarged(el);
  });
  el.addEventListener('keydown', e => {
    if (e.target !== el || e.ctrlKey || e.metaKey || e.altKey || e.key !== 'Enter' && e.key !== ' ') return;
    e.preventDefault();
    e.stopPropagation();   // not the task list's Enter too
    if (!e.repeat) openEnlarged(el);
  });
}

// The images in root, each once it is loaded and its size known.
export function enlargeImages(root) {
  for (const img of root.querySelectorAll('img')) {
    const check = () => { if (img.naturalWidth && !isIcon(img)) enlargeable(img); };
    if (img.complete) check();
    else img.addEventListener('load', check, { once: true });
  }
}

function isIcon(img) {
  const shown = img.getBoundingClientRect().width;   // 0 in a folded section
  return Math.max(img.naturalWidth, img.naturalHeight) < ICON && (!shown || shown >= img.naturalWidth - 1);
}

// The figure shown: its element, its size unscaled, and where it is.
let dialog = null, stage = null;
let figure = null, width = 0, height = 0;
let scale = 1, fitted = 1, x = 0, y = 0;

// Open el enlarged (a slide's image too, js/present.js).
export function openEnlarged(el) {
  if (dialog?.open) return;
  const svg = el.tagName === 'IMG' ? null : el.querySelector('svg');
  if (svg) {
    // A copy of the drawn nodes, never put together from text again. Its ids
    // are the original's: what they name (arrowheads, styles) is the same in
    // both, so it doesn't matter which of the two is found.
    figure = svg.cloneNode(true);
    const box = svg.viewBox.baseVal, shown = svg.getBoundingClientRect();
    width = box?.width || shown.width;
    height = box?.height || shown.height;
    figure.style.maxWidth = 'none';
  } else if (el.tagName === 'IMG') {
    figure = document.createElement('img');
    figure.src = el.currentSrc || el.src;
    figure.alt = el.alt;
    width = el.naturalWidth;
    height = el.naturalHeight;
  }
  if (!figure || !width || !height) return;
  if (!dialog) buildDialog();
  dialog.classList.toggle('diagram', !!svg);
  dialog.setAttribute('aria-label', svg ? 'Enlarged diagram' : 'Enlarged image');
  stage.replaceChildren(figure);
  dialog.showModal();
  stage.focus();   // not a button: Enter held down would press it
  fit();
}

function buildDialog() {
  dialog = document.createElement('dialog');
  dialog.id = 'img-lightbox';
  stage = document.createElement('div');
  stage.className = 'lightbox-stage';
  stage.tabIndex = -1;
  stage.dataset.rendered = '';   // a diagram's content submits no form (js/forms.js)
  const tools = document.createElement('div');
  tools.className = 'lightbox-tools';
  const button = (sign, label, run) => {
    const b = document.createElement('button');
    b.type = 'button';
    putHtml(b, html`${sign}`);
    b.title = label;
    b.setAttribute('aria-label', label);
    b.addEventListener('click', run);
    tools.append(b);
  };
  button('−', 'Zoom out', () => zoom(1 / 1.4));
  button('+', 'Zoom in', () => zoom(1.4));
  button('Fit', 'Fit to the window', fit);
  button(ICONS.close, 'Close', () => dialog.close());
  dialog.append(stage, tools);
  document.body.append(dialog);
  dialog.addEventListener('close', () => {
    if (dialog.open) return;   // the event comes a moment later: opened again by then
    stage.replaceChildren();
    figure = null;
  });
  dialog.addEventListener('keydown', onKey);
  dialog.addEventListener('wheel', onWheel, { passive: false });
  listenToPointers();
  // The window resized, the phone turned: what was fitted is again.
  new ResizeObserver(() => { if (figure) { if (scale === fitted) fit(); else place(); } }).observe(stage);
}

// The scale that shows all of the figure: an image at most as large as it
// is, a diagram (drawn from shapes) up to twice.
function fitScale() {
  const room = Math.min((stage.clientWidth - 2 * PAD_X) / width, (stage.clientHeight - 2 * PAD_Y) / height);
  return Math.max(.02, Math.min(room, dialog.classList.contains('diagram') ? 2 : 1));
}

function fit() {
  scale = fitted = fitScale();
  place();
}

// Zoom by factor about a point of the stage (its middle without one).
function zoom(factor, px = stage.clientWidth / 2, py = stage.clientHeight / 2) {
  fitted = fitScale();
  const next = Math.min(Math.max(scale * factor, fitted), Math.max(4, fitted * 8));
  x = px - (px - x) * next / scale;
  y = py - (py - y) * next / scale;
  scale = next;
  place();
}

function pan(dx, dy) {
  x += dx;
  y += dy;
  place();
}

// Centred where it fits, else no further off than its edges.
function within(at, size, room, pad) {
  if (size <= room - 2 * pad) return (room - size) / 2;
  return Math.min(pad, Math.max(room - size - pad, at));
}

function place() {
  const w = width * scale, h = height * scale;
  x = within(x, w, stage.clientWidth, PAD_X);
  y = within(y, h, stage.clientHeight, PAD_Y);
  // Its size, not a scaling: an SVG stays sharp.
  figure.style.width = `${w}px`;
  figure.style.height = `${h}px`;
  figure.style.transform = `translate(${x}px, ${y}px)`;
}

const STEP = 60;   // px an arrow key moves
const KEYS = {
  '+': () => zoom(1.4), '=': () => zoom(1.4), '-': () => zoom(1 / 1.4), 0: fit,
  ArrowLeft: () => pan(STEP, 0), ArrowRight: () => pan(-STEP, 0),
  ArrowUp: () => pan(0, STEP), ArrowDown: () => pan(0, -STEP),
  // Nothing here, and they would scroll the page behind.
  PageUp() {}, PageDown() {}, Home() {}, End() {}, ' '() {},
};
function onKey(e) {
  if (e.ctrlKey || e.metaKey || e.altKey) return;
  // The page's, the task list's and the presentation's keys wait (Escape
  // closes this dialog alone).
  e.stopPropagation();
  if (!Object.hasOwn(KEYS, e.key) || e.key === ' ' && e.target.closest('button')) return;
  e.preventDefault();
  KEYS[e.key]();
}

function onWheel(e) {
  e.preventDefault();   // nor does the page behind scroll
  const lines = e.deltaMode === 1 ? 16 : 1;
  // A touchpad's pinch arrives as Ctrl+wheel, in small steps.
  const step = Math.max(-100, Math.min(100, e.deltaY * lines)) * (e.ctrlKey ? .01 : .0025);
  const box = stage.getBoundingClientRect();
  zoom(Math.exp(-step), e.clientX - box.left, e.clientY - box.top);
}

// One pointer drags the figure, two pinch it.
function listenToPointers() {
  const down = new Map();   // where each pointer is
  let start = null, dragged = false;
  stage.addEventListener('pointerdown', e => {
    if (e.button !== 0) return;
    if (!down.size) { start = e; dragged = false; }
    down.set(e.pointerId, { x: e.clientX, y: e.clientY });
  });
  stage.addEventListener('pointermove', e => {
    const was = down.get(e.pointerId);
    if (!was) return;
    if (!e.buttons) { down.delete(e.pointerId); return; }   // let go outside the window
    if (!dragged && down.size === 1 && Math.hypot(e.clientX - start.clientX, e.clientY - start.clientY) < 5) return;
    dragged = true;
    stage.setPointerCapture(e.pointerId);
    const now = { x: e.clientX, y: e.clientY };
    const other = [...down].find(([id]) => id !== e.pointerId)?.[1];
    down.set(e.pointerId, now);
    if (!other) { pan(now.x - was.x, now.y - was.y); return; }
    const apart = p => Math.max(1, Math.hypot(p.x - other.x, p.y - other.y));
    const box = stage.getBoundingClientRect();
    pan((now.x - was.x) / 2, (now.y - was.y) / 2);
    zoom(apart(now) / apart(was), (now.x + other.x) / 2 - box.left, (now.y + other.y) / 2 - box.top);
  });
  for (const end of ['pointerup', 'pointercancel']) stage.addEventListener(end, e => down.delete(e.pointerId));
  dialog.addEventListener('close', () => down.clear());
  stage.addEventListener('dragstart', e => e.preventDefault());
  stage.addEventListener('click', e => {
    // The click that ends a drag closes nothing and follows no link.
    if (dragged && e.detail) e.preventDefault();
    // Beside the figure (not the second tap of a double tap that opened it),
    // and a link to a section, perhaps of this page, which would stay covered.
    else if (e.target === stage && e.detail < 2 || e.target.closest('a[*|href*="#"]')) dialog.close();
  });
}
