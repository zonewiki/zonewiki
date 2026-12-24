// ── The visual editor's toolbar ──────────────────────────────────────────────
// One bar for the visual surface, in the editor's bar
// (.edit-bar, put there by js/editor.js; style.css;
// docs/spec/editor.md, The visual editor's toolbar): a style menu, the marks, the lists, a table and its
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
// On a phone the bar scrolls sideways instead of folding.

import { putHtml } from '../html.js';
import { ICONS } from '../icons.js';
import { composing } from '../util.js';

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
  else if (content instanceof Node) b.append(content);
  else putHtml(b, content);
  if (pressed) b.setAttribute('aria-pressed', 'false');
  // The editor keeps its selection (and a phone its keyboard).
  b.addEventListener('mousedown', e => e.preventDefault());
  b.addEventListener('click', onClick);
  return b;
}

// The formatting bar's drawing of a construct (its data-fmt): that bar is on
// the editor's page too, hidden (partials/format_bar.html).
const drawn = fmt => document.querySelector(`#format-bar [data-fmt="${fmt}"] svg`).cloneNode(true);

function sep() {
  const s = document.createElement('span');
  s.className = 'fmt-sep';
  s.setAttribute('aria-hidden', 'true');
  return s;
}

// visualToolbar: the bar for editor. Returns { element, update }.
export function visualToolbar(editor, { actions = {} } = {}) {
  const bar = document.createElement('div');
  bar.className = 'zv-toolbar';
  bar.setAttribute('role', 'toolbar');
  bar.setAttribute('aria-label', 'Formatting');
  // The text focused now: Tiptap's focus() would focus it a frame later,
  // taking the focus from where the keys went meanwhile (the style menu
  // opened again). Not while the text is read-only (the conflict banner):
  // Tiptap's commands don't check it.
  const run = fn => () => {
    if (!editor.isEditable) return;
    editor.view.focus();
    fn(editor.chain().focus(), editor).run();
  };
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
  // Below the button, or above it where there is no room.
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
  const toggle = (label, fmt, name, cmd, can = () => true) => {
    const b = button(label, drawn(fmt), () => { if (can(editor)) run(cmd)(); }, { pressed: true });
    updates.push(() => {
      b.setAttribute('aria-pressed', String(editor.isActive(name)));
      b.disabled = !can(editor);
    });
    return b;
  };
  // An editor's own action, or nothing.
  const action = (key, label) => (typeof actions[key] === 'function' ? button(label, drawn(key), () => actions[key]()) : null);

  const marks = [
    toggle('Bold (Ctrl+B)', 'bold', 'bold', c => c.toggleBold()),
    toggle('Italic (Ctrl+I)', 'italic', 'italic', c => c.toggleItalic()),
    toggle('Strikethrough', 'strike', 'strike', c => c.toggleStrike()),
    action('link', 'Link (Ctrl+K)'),
  ];
  const lists = [
    toggle('Bulleted list', 'ul', 'bulletList', c => c.toggleBulletList(), e => !inTable(e)),
    toggle('Numbered list', 'ol', 'orderedList', c => c.toggleOrderedList(), e => !inTable(e)),
    toggle('Checklist', 'task', 'taskList', c => c.toggleTaskList(), e => !inTable(e)),
  ];

  // The table, and its controls while the caret is in one.
  const tableBtn = button('Table', drawn('table'), run(c => c.insertTable({ rows: 3, cols: 3, withHeaderRow: true })));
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

  // Where the bar has no room for all its buttons (a narrower window, a
  // table's controls shown), all but the style menu and the
  // marks fold behind More formatting (not the page's More actions), in a
  // panel under it (fixed, placed here: the bar's sideways scroll would
  // clip it); with no room even then, the bar scrolls sideways under
  // More. A phone's bar scrolls sideways instead.
  const fold = document.createElement('span');
  fold.className = 'zv-fold';
  fold.setAttribute('role', 'group');
  fold.setAttribute('aria-label', 'More formatting');
  const more = button('More formatting', ICONS.dots, () => (fold.classList.contains('zv-fold-open') ? closeFold() : openFold()), { cls: 'fmt-btn zv-more-btn' });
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
  // The page scrolled with one open: under its button still (the bar
  // moves until it sticks under the site's top bar).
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
  seen.observe(bar);
  let fitFrame = 0;
  // Unfolded, then folded if the buttons overflow the bar; a frame later,
  // so the observer never sees its own change.
  function fitLater() {
    cancelAnimationFrame(fitFrame);
    fitFrame = requestAnimationFrame(() => {
      const focusIn = fold.contains(document.activeElement);
      folded = false;
      bar.classList.remove('zv-folded');
      more.hidden = true;
      closeFold(false);
      if (phone.matches || !bar.offsetParent) return;
      folded = bar.scrollWidth > bar.clientWidth + 1;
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

  return { element: bar, update };
}

// Esc, then Tab, leaves the editor: Tab otherwise indents a list item or
// moves to the next cell, so a keyboard user would be held in the text.
export function escapeThenTab(host) {
  let escaped = false;
  host.addEventListener('keydown', e => {
    if (e.key === 'Escape') { escaped = !composing(e); return; }
    if (e.key === 'Tab' && escaped) e.stopPropagation();   // the browser's own Tab, not the editor's
    if (e.key !== 'Shift') escaped = false;
  }, true);
  host.addEventListener('focusout', () => { escaped = false; });
}
