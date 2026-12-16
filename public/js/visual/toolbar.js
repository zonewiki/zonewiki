// ── The visual editor's toolbar ──────────────────────────────────────────────
// One bar for the visual surface, on a wide screen in the site's top bar
// (js/editor.js placeToolbar; docs/spec/editor.md, The visual editor's
// toolbar): a style menu, the marks, the lists, a table and its
// controls, undo and redo, and the editor's own actions (the switch to
// markdown is the page toolbar's, js/editor.js).
//
// It is a role=toolbar with a roving tabindex: Tab enters it at the control
// last used, the arrow keys, Home and End move within it. Each button's
// aria-pressed (and the style menu's name) follows the selection. The table
// controls show only while the caret is in a table; there is no merge,
// since markdown can't hold merged cells.
//
// The editor's own buttons come in through actions (link, attach, maketask,
// tasklist: functions called on a click); one not given isn't
// shown, so the toolbar imports none of the pieces behind them.
//
// On a phone the bar sits below the text and stays above the keyboard: a
// browser that doesn't resize the page for it (iOS Safari) gets the bar
// fixed at the keyboard's top, from visualViewport.

import { html, putHtml } from '../html.js';

// Line icons, as the markdown editor's formatting bar has them.
const svg = body => html`<svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${body}</svg>`;
const ICONS = {
  bold: svg(html`<path d="M4.5 2.5h4.25a2.75 2.75 0 0 1 0 5.5H4.5z" stroke-width="2"/><path d="M4.5 8h5a2.75 2.75 0 0 1 0 5.5h-5z" stroke-width="2"/>`),
  italic: svg(html`<line x1="6.5" y1="2.5" x2="12.5" y2="2.5"/><line x1="3.5" y1="13.5" x2="9.5" y2="13.5"/><line x1="9.75" y1="2.5" x2="6.25" y2="13.5"/>`),
  strike: svg(html`<path d="M10.7 2.7H6.3a2.2 2.2 0 0 0-1.6 3.7"/><path d="M9.3 8a2.7 2.7 0 0 1 0 5.3H4"/><line x1="2.5" y1="8" x2="13.5" y2="8"/>`),
  link: svg(html`<path d="M6.5 9.5a3 3 0 0 0 4.2 0l2.3-2.3a3 3 0 0 0-4.2-4.2l-.9.9"/><path d="M9.5 6.5a3 3 0 0 0-4.2 0L3 8.8A3 3 0 0 0 7.2 13l.9-.9"/>`),
  bulletList: svg(html`<line x1="6" y1="4" x2="14" y2="4"/><line x1="6" y1="8" x2="14" y2="8"/><line x1="6" y1="12" x2="14" y2="12"/><circle cx="2.5" cy="4" r=".6" fill="currentColor"/><circle cx="2.5" cy="8" r=".6" fill="currentColor"/><circle cx="2.5" cy="12" r=".6" fill="currentColor"/>`),
  orderedList: svg(html`<line x1="6" y1="4" x2="14" y2="4"/><line x1="6" y1="8" x2="14" y2="8"/><line x1="6" y1="12" x2="14" y2="12"/><path d="M1.8 2.8 2.8 2.2v3.3"/><path d="M1.8 10.4c.3-.5 1.7-.6 1.7.4 0 .7-1.7 1.4-1.7 2.2h1.8"/>`),
  taskList: svg(html`<rect x="1.5" y="2.5" width="4" height="4" rx=".8"/><path d="m2.4 4.5 1 1 1.4-2"/><rect x="1.5" y="9.5" width="4" height="4" rx=".8"/><line x1="8" y1="4.5" x2="14.5" y2="4.5"/><line x1="8" y1="11.5" x2="14.5" y2="11.5"/>`),
  table: svg(html`<rect x="1.5" y="2.5" width="13" height="11" rx="1.2"/><line x1="1.5" y1="6.2" x2="14.5" y2="6.2"/><line x1="1.5" y1="9.9" x2="14.5" y2="9.9"/><line x1="8" y1="2.5" x2="8" y2="13.5"/>`),
  undo: svg(html`<path d="M5.5 3 2.5 6l3 3"/><path d="M2.5 6h7a4 4 0 0 1 0 8H7"/>`),
  redo: svg(html`<path d="m10.5 3 3 3-3 3"/><path d="M13.5 6h-7a4 4 0 0 0 0 8H9"/>`),
  attach: svg(html`<path d="M13.5 7.5 8 13a3.5 3.5 0 0 1-5-5l5.6-5.6a2.3 2.3 0 0 1 3.3 3.3L6.3 11.3a1.2 1.2 0 0 1-1.7-1.7L9.8 4.4"/>`),
  maketask: svg(html`<rect x="1.5" y="2.5" width="13" height="11" rx="2"/><line x1="8" y1="5.25" x2="8" y2="10.75"/><line x1="5.25" y1="8" x2="10.75" y2="8"/>`),
  tasklist: svg(html`<rect x="1.5" y="1.5" width="13" height="13" rx="2"/><path d="m4 5 1 1 1.5-2"/><line x1="8.5" y1="5" x2="12" y2="5"/><path d="m4 10.5 1 1 1.5-2"/><line x1="8.5" y1="10.5" x2="12" y2="10.5"/>`),
};

// Where a block style can't keep what the blocks hold, it is refused (its
// item disabled): a table cell is one line of markdown, so it takes no
// block style nor list; a task item would lose its box; a code block holds
// text only, so chips (a link, an image, a Done stamp) would go; a quote
// over a box kept as written (the frontmatter) would change its source.
const inTable = e => e.isActive('table');
const inTask = e => e.isActive('taskItem');
// Whether the selection's textblocks hold a node test says yes to.
function holds(e, test) {
  const { $from, $to } = e.state.selection;
  let found = false;
  e.state.doc.nodesBetween($from.start(), Math.max($to.end(), $from.start()), node => {
    if (!found && test(node)) found = true;
    return !found;
  });
  return found;
}
const holdsChips = e => holds(e, n => n.isInline && !n.isText);
const holdsBoxes = e => holds(e, n => n.type.name === 'blockRaw');
const blockStyleOk = e => !inTable(e) && !inTask(e);

// The style menu's styles: its name, whether the caret's block is it,
// whether it may be set here, and how to make the caret's blocks it (a
// chain, focused).
const STYLES = [
  { name: 'Text', active: e => !STYLES.slice(1).some(s => s.active(e)), can: () => true,
    apply: (c, e) => (e.isActive('blockquote') ? c.setParagraph().lift('blockquote') : c.setParagraph()) },
  ...[1, 2, 3].map(level => ({ name: `Heading ${level}`, active: e => e.isActive('heading', { level }), can: blockStyleOk,
    apply: c => c.setHeading({ level }) })),
  { name: 'Quote', active: e => e.isActive('blockquote') && !e.isActive('heading') && !e.isActive('codeBlock'),
    can: e => blockStyleOk(e) && !holdsBoxes(e),
    apply: (c, e) => (e.isActive('blockquote') ? c.setParagraph() : c.setParagraph().wrapIn('blockquote')) },
  { name: 'Code', active: e => e.isActive('codeBlock'), can: e => blockStyleOk(e) && !holdsChips(e), apply: c => c.setCodeBlock() },
];

// A button: its label (aria-label and title), the icon or text, the click.
function button(label, content, onClick, { pressed = false, cls = 'fmt-btn' } = {}) {
  const b = document.createElement('button');
  b.type = 'button';
  b.className = cls;
  b.title = label;
  b.setAttribute('aria-label', label);
  if (typeof content === 'string') b.textContent = content;
  else putHtml(b, content);
  if (pressed) b.setAttribute('aria-pressed', 'false');
  // The editor keeps its selection (and a phone its keyboard).
  b.addEventListener('mousedown', e => e.preventDefault());
  b.addEventListener('click', onClick);
  return b;
}

function sep() {
  const s = document.createElement('span');
  s.className = 'fmt-sep';
  s.setAttribute('aria-hidden', 'true');
  return s;
}

// visualToolbar: the bar for editor, above host. Returns { element, update }.
export function visualToolbar(editor, { host = null, actions = {} } = {}) {
  const bar = document.createElement('div');
  bar.className = 'zv-toolbar';
  bar.setAttribute('role', 'toolbar');
  bar.setAttribute('aria-label', 'Formatting');
  // The text focused now: Tiptap's focus() would focus it a frame later,
  // taking the focus from where the keys went meanwhile (the style menu
  // opened again).
  const run = fn => () => { editor.view.focus(); fn(editor.chain().focus(), editor).run(); };
  const updates = [];

  // The style menu: a button naming the caret's style, a menu of them.
  const styleBtn = button('Style', 'Text', () => toggleMenu(), { cls: 'fmt-btn zv-style-btn' });
  styleBtn.setAttribute('aria-haspopup', 'menu');
  styleBtn.setAttribute('aria-expanded', 'false');
  const menu = document.createElement('div');
  menu.className = 'zv-style-menu';
  menu.setAttribute('role', 'menu');
  menu.setAttribute('aria-label', 'Style');
  menu.hidden = true;
  const items = STYLES.map(s => {
    const it = document.createElement('button');
    it.type = 'button';
    it.className = `zv-style-item zv-style-${s.name.replace(' ', '').toLowerCase()}`;
    it.setAttribute('role', 'menuitemradio');
    it.setAttribute('aria-checked', 'false');
    it.tabIndex = -1;
    it.textContent = s.name;
    it.addEventListener('mousedown', e => e.preventDefault());
    it.addEventListener('click', () => { closeMenu(false); if (s.can(editor)) run(s.apply)(); });
    menu.append(it);
    return it;
  });
  function openMenu(focusAt = STYLES.findIndex(s => s.active(editor))) {
    menu.hidden = false;
    styleBtn.setAttribute('aria-expanded', 'true');
    placeMenu();
    (items[focusAt] && !items[focusAt].disabled ? items[focusAt] : items[0]).focus();
  }
  // Below the button, or above it where there is no room (a phone's bar
  // at the keyboard).
  function placeMenu() {
    const r = styleBtn.getBoundingClientRect(), room = window.visualViewport?.height ?? window.innerHeight;
    menu.style.left = `${r.left}px`;
    menu.style.top = `${r.bottom + menu.offsetHeight > room ? r.top - menu.offsetHeight : r.bottom}px`;
  }
  function closeMenu(refocus = true) {
    if (menu.hidden) return;
    menu.hidden = true;
    styleBtn.setAttribute('aria-expanded', 'false');
    if (refocus) styleBtn.focus();
  }
  const toggleMenu = () => (menu.hidden ? openMenu() : closeMenu());
  menu.addEventListener('keydown', e => {
    const on = items.filter(it => !it.disabled), at = on.indexOf(document.activeElement);
    const to = { ArrowDown: at + 1, ArrowUp: at - 1, Home: 0, End: on.length - 1 }[e.key];
    if (to !== undefined) on[(to + on.length) % on.length].focus();
    else if (e.key === 'Escape') closeMenu();
    // Tab goes on from the style button (the menu's items are no stops).
    else if (e.key === 'Tab') { closeMenu(); return; }
    else return;
    e.preventDefault();
    e.stopPropagation();
  });
  styleBtn.addEventListener('keydown', e => {
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
    e.preventDefault();
    openMenu(e.key === 'ArrowUp' ? items.findLastIndex(it => !it.disabled) : undefined);
  });
  bar.addEventListener('focusout', e => { if (!bar.contains(e.relatedTarget)) { closeMenu(false); closeFold(false); } });
  const styleWrap = document.createElement('span');
  styleWrap.className = 'zv-style';
  styleWrap.append(styleBtn, menu);
  updates.push(() => {
    const at = STYLES.findIndex(s => s.active(editor));
    styleBtn.textContent = STYLES[at].name;
    styleBtn.setAttribute('aria-label', `Style: ${STYLES[at].name}`);
    items.forEach((it, i) => { it.setAttribute('aria-checked', String(i === at)); it.disabled = !STYLES[i].can(editor); });
  });

  // A toggle whose aria-pressed follows isActive(name).
  const toggle = (label, icon, name, cmd, can = () => true) => {
    const b = button(label, ICONS[icon], () => { if (can(editor)) run(cmd)(); }, { pressed: true });
    updates.push(() => {
      b.setAttribute('aria-pressed', String(editor.isActive(name)));
      b.disabled = !can(editor);
    });
    return b;
  };
  // An editor's own action, or nothing.
  const action = (key, label) => (typeof actions[key] === 'function' ? button(label, ICONS[key], () => actions[key]()) : null);

  const marks = [
    toggle('Bold (Ctrl+B)', 'bold', 'bold', c => c.toggleBold()),
    toggle('Italic (Ctrl+I)', 'italic', 'italic', c => c.toggleItalic()),
    toggle('Strikethrough', 'strike', 'strike', c => c.toggleStrike()),
    action('link', 'Link (Ctrl+K)'),
  ];
  const lists = [
    toggle('Bulleted list', 'bulletList', 'bulletList', c => c.toggleBulletList(), e => !inTable(e)),
    toggle('Numbered list', 'orderedList', 'orderedList', c => c.toggleOrderedList(), e => !inTable(e)),
    toggle('Checklist', 'taskList', 'taskList', c => c.toggleTaskList(), e => !inTable(e)),
  ];

  // The table, and its controls while the caret is in one.
  const tableBtn = button('Table', ICONS.table, run(c => c.insertTable({ rows: 3, cols: 3, withHeaderRow: true })));
  const tableCtl = document.createElement('span');
  tableCtl.className = 'zv-table-controls';
  tableCtl.setAttribute('role', 'group');
  tableCtl.setAttribute('aria-label', 'Table');
  tableCtl.append(...[
    ['Add a row', '+ Row', c => c.addRowAfter()],
    ['Add a column', '+ Column', c => c.addColumnAfter()],
    ['Delete the row', '− Row', (c, e) => (e.isActive('tableHeader') ? c.deleteRow().toggleHeaderRow() : c.deleteRow())],
    ['Delete the column', '− Column', c => c.deleteColumn()],
    ['Delete the table', '− Table', c => c.deleteTable()],
  ].map(([label, text, cmd]) => button(label, text, run(cmd), { cls: 'fmt-btn zv-text-btn' })));
  updates.push(() => {
    const inTable = editor.isActive('table');
    if (tableCtl.hidden === inTable) fitLater();   // the bar's buttons change
    tableCtl.hidden = !inTable;
    tableBtn.hidden = inTable;
  });

  const undo = button('Undo (Ctrl+Z)', ICONS.undo, run(c => c.undo()));
  const redo = button('Redo (Ctrl+Shift+Z)', ICONS.redo, run(c => c.redo()));
  updates.push(() => {
    undo.disabled = !editor.can().undo();
    redo.disabled = !editor.can().redo();
  });

  const own = [action('attach', 'Attach a file or image'), action('maketask', 'Make a task from the line or selection'),
    action('tasklist', 'Task list (embed the tasks)')];

  // Where the bar has no room for all its buttons (the site's top bar on
  // a narrower window, js/editor.js), all but the style menu and the
  // marks fold behind More formatting (not the page's More actions), in a
  // panel under it (fixed, placed here: the bar's sideways scroll would
  // clip it); with no room even then, the bar scrolls sideways under
  // More. A phone's bar scrolls sideways instead.
  const fold = document.createElement('span');
  fold.className = 'zv-fold';
  fold.setAttribute('role', 'group');
  fold.setAttribute('aria-label', 'More formatting');
  const more = button('More formatting', '⋯', () => (fold.classList.contains('zv-fold-open') ? closeFold() : openFold()), { cls: 'fmt-btn zv-more-btn' });
  more.setAttribute('aria-haspopup', 'true');
  more.setAttribute('aria-expanded', 'false');
  more.hidden = true;
  let folded = false;
  function openFold() {
    fold.hidden = false;
    fold.classList.add('zv-fold-open');
    more.setAttribute('aria-expanded', 'true');
    placeFold();
    rove();
    controls().find(b => fold.contains(b))?.focus();
  }
  function placeFold() {
    const r = more.getBoundingClientRect();
    fold.style.top = `${r.bottom + 4}px`;
    fold.style.left = `${Math.max(4, r.right - fold.offsetWidth)}px`;   // its end under More's, in the window
  }
  // The page scrolled with one open: under its button still (the top bar
  // moves until it sticks at the window's top).
  window.addEventListener('scroll', () => {
    if (!menu.hidden) placeMenu();
    if (fold.classList.contains('zv-fold-open')) placeFold();
  }, { passive: true });
  function closeFold(refocus = true) {
    const open = fold.classList.contains('zv-fold-open');
    fold.classList.remove('zv-fold-open');
    fold.hidden = folded;
    more.setAttribute('aria-expanded', 'false');
    if (open && refocus) more.focus();
  }
  const phone = window.matchMedia('(max-width: 640px)');
  const seen = new ResizeObserver(() => fitLater());
  let fitFrame = 0, seenIn = null;
  // Unfolded, then folded if the buttons overflow the bar or the bar its
  // row's content (into the room it keeps for what is beside it); a frame later, so the observer never sees its own change.
  function fitLater() {
    cancelAnimationFrame(fitFrame);
    fitFrame = requestAnimationFrame(() => {
      const row = bar.parentElement, focusIn = fold.contains(document.activeElement);
      if (row !== seenIn) { seen.disconnect(); seen.observe(bar); if (row) seen.observe(row); seenIn = row; }
      folded = false;
      bar.classList.remove('zv-folded');
      more.hidden = true;
      closeFold(false);
      if (!row || phone.matches || !bar.offsetParent) return;
      const end = row.getBoundingClientRect().right - parseFloat(getComputedStyle(row).paddingRight);
      folded = bar.scrollWidth > bar.clientWidth + 1 || bar.getBoundingClientRect().right > end + 1;
      bar.classList.toggle('zv-folded', folded);
      more.hidden = !folded;
      fold.hidden = folded;
      rove();
      if (focusIn && folded) more.focus();   // its panel closed: not on a hidden button
    });
  }

  const groups = [[styleWrap], marks, lists, [tableBtn, tableCtl, undo, redo], own].map(g => g.filter(Boolean)).filter(g => g.length);
  groups.forEach((g, i) => (i < 2 ? bar : fold).append(...(i ? [sep()] : []), ...g));
  bar.append(more, fold);
  fold.addEventListener('keydown', e => { if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); closeFold(); } });

  // The roving tabindex: the controls shown and enabled, one of them
  // (the last focused) in the Tab order.
  const controls = () => [...bar.querySelectorAll('button')].filter(b => !menu.contains(b) && !b.disabled && b.offsetParent !== null);
  let current = styleBtn;
  function rove() {
    const cs = controls();
    if (!cs.includes(current)) current = cs[0] || styleBtn;
    for (const b of bar.querySelectorAll('button')) if (!menu.contains(b)) b.tabIndex = b === current ? 0 : -1;
  }
  bar.addEventListener('focusin', e => {
    if (menu.contains(e.target) || e.target.tagName !== 'BUTTON') return;
    current = e.target;
    rove();
  });
  bar.addEventListener('keydown', e => {
    if (menu.contains(e.target)) return;
    const cs = controls(), at = cs.indexOf(document.activeElement);
    if (at < 0) return;
    const to = { ArrowRight: at + 1, ArrowLeft: at - 1, Home: 0, End: cs.length - 1 }[e.key];
    if (to === undefined) return;
    e.preventDefault();
    cs[(to + cs.length) % cs.length].focus();
  });

  function update() {
    for (const u of updates) u();
    rove();
  }
  editor.on('transaction', update);
  editor.on('focus', update);
  update();
  fitLater();

  if (host) keepAboveKeyboard(bar, host);
  return { element: bar, update };
}

// Esc, then Tab, leaves the editor: Tab otherwise indents a list item or
// moves to the next cell, so a keyboard user would be held in the text.
export function escapeThenTab(host) {
  let escaped = false;
  host.addEventListener('keydown', e => {
    if (e.key === 'Escape') { escaped = true; return; }
    if (e.key === 'Tab' && escaped) e.stopPropagation();   // the browser's own Tab, not the editor's
    if (e.key !== 'Shift') escaped = false;
  }, true);
  host.addEventListener('focusout', () => { escaped = false; });
}

// On a phone (a narrow screen) the bar is below the text (style.css); while
// a keyboard covers the page's bottom (a browser that doesn't resize the
// page for it), it is fixed at the keyboard's top.
function keepAboveKeyboard(bar, host) {
  const vv = window.visualViewport;
  if (!vv) return;
  const phone = window.matchMedia('(max-width: 640px)');
  const place = () => {
    const covered = Math.round(window.innerHeight - vv.height - vv.offsetTop);
    const lifted = phone.matches && covered > 0 && host.isConnected && !host.closest('[hidden]');
    bar.classList.toggle('zv-over-keyboard', lifted);
    bar.style.setProperty('--zv-keyboard', lifted ? `${covered}px` : '0px');
    host.style.paddingBottom = lifted ? `${bar.offsetHeight + 16}px` : '';
  };
  vv.addEventListener('resize', place);
  vv.addEventListener('scroll', place);
  phone.addEventListener('change', place);
}
