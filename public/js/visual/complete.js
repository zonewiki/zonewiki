// ── Completion in the visual editor ──────────────────────────────────────────
// As the markdown editor's (completion.js, whose data it uses): `[[` offers
// pages, `[[task:` open tasks, `@` who can be named on the page, `:name`
// emoji. Tiptap's Suggestion finds what is being typed; the list is a
// listbox the textbox points into (aria-activedescendant).
//
// What a pick puts in is what the markdown editor would write: a wikilink
// chip ([[page]], [[spaces/~/alice/idea|Idea]]), the task reference as the
// surface reads [[task:…]], the text @name or the emoji itself.
//
// IME: while a composition runs the list neither opens nor takes keys
// (Enter there ends the composition); at compositionend it is looked at
// again (Android's keyboards compose every word: `[[ho` typed there is
// completed when the word is done).
import { Extension, Plugin, PluginKey, Suggestion } from '../../vendor/tiptap/tiptap.js';
import { sharingOn } from '../actions.js';
import { emojiMatches, loadWikiPages, mentionMatches, newPageOffers, onWikiPages, pageMatches, taskAcMatches }
  from '../completion.js';
import { SPACES, USER_MARK } from '../layout.js';

// A page of a group's folder, spaces/<group>/…, built from layout.js.
const groupPageRE = new RegExp(`^${SPACES}/[^${USER_MARK}/][^/]*/`);

const KEY = new PluginKey('zvComplete');
// A transaction that only asks the completion to look again.
const RECHECK = 'zvCompleteRecheck';
const OBJ = '￼';   // an inline node that isn't text

let listboxes = 0;

// A listbox of items ({ value, label, meta }), each an option with an id;
// owner (the field typed in) names the one selected in
// aria-activedescendant. onPick(value) on a click. inline: shown in place
// (in a dialog), else floating at the rect rectOf() gives, placed again
// when the page scrolls or what is visible changes (a phone's keyboard).
export function completionListbox(owner, { onPick, label, inline = false }) {
  const id = `zv-ac-${++listboxes}`;
  const el = document.createElement('div');
  el.className = 'wikilink-ac';
  el.id = id;
  el.setAttribute('role', 'listbox');
  el.setAttribute('aria-label', label);
  el.hidden = true;
  if (inline) Object.assign(el.style, { position: 'static', boxShadow: 'none', maxWidth: 'none' });
  // moved: the selection was moved by the arrows, so it is kept while
  // listed; else each update selects the first match (a narrower query's).
  let items = [], index = 0, rectOf = null, moved = false;
  const combo = owner.getAttribute('role') === 'combobox';

  function select(i) {
    index = i;
    [...el.children].forEach((o, k) => {
      o.classList.toggle('selected', k === i);
      o.setAttribute('aria-selected', String(k === i));
    });
    const cur = el.children[i];
    if (cur) { owner.setAttribute('aria-activedescendant', cur.id); cur.scrollIntoView({ block: 'nearest' }); }
  }

  function show(next, rectFn) {
    if (!next.length) { hide(); return; }
    const keep = moved ? items[index]?.value : undefined;
    items = next;
    el.replaceChildren(...items.map((m, i) => {
      const o = document.createElement('div');
      o.className = 'wikilink-ac-item';
      o.id = `${id}-${i}`;
      o.setAttribute('role', 'option');
      o.textContent = m.label;
      if (m.meta) {
        const meta = document.createElement('span');
        meta.className = 'wikilink-ac-meta';
        meta.textContent = m.meta;
        o.append(meta);
      }
      // Before the field loses focus.
      o.addEventListener('mousedown', e => { e.preventDefault(); onPick(m.value); });
      return o;
    }));
    if (!el.isConnected) (inline ? owner.after(el) : document.body.append(el));
    el.hidden = false;
    owner.setAttribute('aria-controls', id);
    if (combo) owner.setAttribute('aria-expanded', 'true');
    // A choice the list no longer holds is no choice: the first match then.
    const kept = items.findIndex(m => m.value === keep);
    if (kept < 0) moved = false;
    select(Math.max(0, kept));
    if (rectFn && !rectOf) follow(true);
    rectOf = rectFn || null;
    place();
  }

  function follow(on) {
    const how = on ? 'addEventListener' : 'removeEventListener';
    window[how]('scroll', place, true);
    window.visualViewport?.[how]('resize', place);
    window.visualViewport?.[how]('scroll', place);
  }

  // Below the line typed on if it fits in what is visible (a phone's
  // keyboard: visualViewport), else above it; never over it.
  function place() {
    const rect = rectOf?.();
    if (!rect || el.hidden) return;
    const vv = window.visualViewport;
    const top = vv ? vv.offsetTop : 0, bottom = top + (vv ? vv.height : window.innerHeight);
    el.style.maxHeight = '';
    const h = el.offsetHeight, below = bottom - rect.bottom - 4, above = rect.top - top - 4;
    if (h <= below || below >= above) {
      el.style.top = `${rect.bottom}px`;
      if (h > below) el.style.maxHeight = `${Math.max(below, 40)}px`;
    } else {
      if (h > above) el.style.maxHeight = `${above}px`;
      el.style.top = `${rect.top - el.offsetHeight}px`;
    }
    el.style.left = `${Math.max(4, Math.min(rect.left, window.innerWidth - el.offsetWidth - 8))}px`;
  }

  function hide() {
    if (rectOf) follow(false);
    rectOf = null;
    el.hidden = true;
    items = [];
    moved = false;
    owner.removeAttribute('aria-activedescendant');
    owner.removeAttribute('aria-controls');
    if (combo) owner.setAttribute('aria-expanded', 'false');
  }

  return {
    element: el,
    show,
    hide,
    get open() { return !el.hidden; },
    move: d => { moved = true; select((index + d + items.length) % items.length); },
    current: () => items[index]?.value ?? null,
    destroy: () => { hide(); el.remove(); },
  };
}

// The textblock's text before the caret, an inline node that isn't text
// one OBJ (it is one position, so an offset back from the caret is one
// back in the doc).
function textBefore($pos) {
  let text = '';
  $pos.parent.forEach((child, offset) => {
    if (offset >= $pos.parentOffset) return;
    text += child.isText ? child.text.slice(0, $pos.parentOffset - offset) : OBJ;
  });
  return text;
}

// What is being completed before the caret, as completion.js's context
// reads it: { kind, query, text } (text: what a pick replaces), or null.
// where: { page, folder }.
function completionAt(before, where) {
  const w = before.match(/\[\[([^\][\n￼]*)$/);
  if (w) {
    // `[[tasks:` embeds a task list: no page to complete there.
    if (/^tasks:/i.test(w[1])) return null;
    return /^task:/i.test(w[1]) ? { kind: 'task', query: w[1].slice(5), text: w[0] } : { kind: 'page', query: w[1], text: w[0] };
  }
  // @ after a space, a bracket or a line's start (not a mail address's),
  // for whoever has a name, where the page is known, not in sharing mode.
  const at = before.match(/(?:^|[\s(\[{>,;:￼])(@([a-z0-9-]*))$/i);
  if (at && document.body.dataset.user && !sharingOn() && where.page !== null) return { kind: 'mention', query: at[2], text: at[1] };
  // Not after a letter or digit, so "Note:", 10:30 and http: don't open it.
  const e = before.match(/(?:^|[\s([{"'*_~>￼])(:([a-z0-9_+-]{2,}))$/i);
  if (e) return { kind: 'emoji', query: e[2], text: e[1] };
  return null;
}

// The items for a completion ({ value, label, meta }); [] while what they
// come from is still loading (recheck runs when it has come).
function itemsFor(c, where, recheck) {
  // Sharing mode: no list of pages or tasks before two letters are typed.
  if (c.kind !== 'emoji' && sharingOn() && c.query.trim().length < 2) return [];
  const list = c.kind === 'task' ? taskAcMatches(c.query, recheck)
    : c.kind === 'emoji' ? emojiMatches(c.query, recheck)
    : c.kind === 'mention' ? mentionMatches(where.page || '', c.query, recheck)
    : newPageOffers(c.query, pageMatches(c.query, where), where);
  return list.map(m => (typeof m === 'string'
    ? { value: m, label: groupPageRE.test(m) ? `👥 ${m}` : m } : m));
}

// The content a pick puts in place of what was typed.
function contentFor(editor, kind, value, after) {
  if (kind === 'page') return [{ type: 'wikilink', attrs: { inner: value } }];
  if (kind === 'emoji') return [{ type: 'text', text: value }];
  // The name, and a space where none follows: typing goes on after it.
  if (kind === 'mention') return [{ type: 'text', text: `@${value}${/^\s/.test(after) ? '' : ' '}` }];
  // [[task:…]] read as the surface reads it (an embed's chip if task is one).
  const doc = editor.markdown.parse(`[[task:${value}]]`);
  return doc.content?.[0]?.content || [{ type: 'text', text: `[[task:${value}]]` }];
}

// In code nothing is completed.
const inCode = $pos => !!$pos.parent.type.spec.code || $pos.marks().some(m => m.type.name === 'code');

// The extension; options: where ({ page: the page's slug, folder: its
// data-folder }).
export const zoneCompletion = Extension.create({
  name: 'zvCompletion',
  addOptions: () => ({ page: null, folder: undefined }),

  addProseMirrorPlugins() {
    const editor = this.editor;
    const where = { page: this.options.page, folder: this.options.folder };
    let current = null;   // the completion shown: { kind, range, items }
    let redraw = () => {};
    const recheck = () => {
      if (!editor.isDestroyed) editor.view.dispatch(editor.state.tr.setMeta(RECHECK, true));
    };
    loadWikiPages();
    const stopPages = onWikiPages(() => { if (!editor.isDestroyed && editor.view.hasFocus()) recheck(); });

    const list = completionListbox(editor.view.dom, { label: 'Suggestions', onPick: v => pick(v) });

    // The range is the plugin's now: a composition's last letters may
    // have come after the list was drawn.
    function pick(value) {
      const state = KEY.getState(editor.state);
      if (!current || !state?.active) return;
      const { kind } = current, range = state.range;
      const after = editor.state.doc.textBetween(range.to, Math.min(range.to + 1, editor.state.selection.$from.end()), '', OBJ);
      list.hide();
      current = null;
      editor.chain().focus().insertContentAt(range, contentFor(editor, kind, value, after)).run();
    }

    const suggestion = Suggestion({
      editor,
      pluginKey: KEY,
      char: '[[',
      // Only what has something to offer is a completion, so Escape and
      // the arrows stay the editor's elsewhere; none opens while composing.
      findSuggestionMatch: ({ $position }) => {
        if (inCode($position)) return null;
        const c = completionAt(textBefore($position), where);
        if (!c) return null;
        if (editor.view.composing && !KEY.getState(editor.state)?.active) return null;
        if (!itemsFor(c, where, recheck).length) return null;
        return { range: { from: $position.pos - c.text.length, to: $position.pos }, query: c.query, text: c.text };
      },
      render: () => {
        let props = null;
        redraw = () => {
          if (!props || editor.view.composing) return;
          const c = completionAt(textBefore(editor.state.doc.resolve(props.range.to)), where);
          const items = c ? itemsFor(c, where, recheck) : [];
          current = c && items.length ? { kind: c.kind, range: props.range, items } : null;
          if (current) list.show(items, () => props?.clientRect?.() || (current && editor.view.coordsAtPos(current.range.from)));
          else list.hide();
        };
        return {
          onStart: p => { props = p; redraw(); },
          onUpdate: p => { props = p; redraw(); },
          onExit: () => { props = null; current = null; list.hide(); },
          onKeyDown: ({ event }) => {
            if (!list.open || !current || event.isComposing || editor.view.composing) return false;
            if (event.key === 'ArrowDown' || event.key === 'ArrowUp') { list.move(event.key === 'ArrowDown' ? 1 : -1); return true; }
            if (event.key === 'Enter' || event.key === 'Tab') { pick(list.current()); return true; }
            if (event.key === 'Escape') list.hide();
            return false;
          },
        };
      },
    });

    // Leaving the field closes the list; a tap or click in the text
    // closes the completion until a new one starts (a phone has no
    // Escape); the end of a composition looks again.
    const around = new Plugin({
      props: {
        handleDOMEvents: {
          blur: () => { list.hide(); return false; },
          focus: () => { setTimeout(() => redraw()); return false; },
          compositionend: () => { setTimeout(() => { recheck(); redraw(); }); return false; },
        },
        handleClick: view => {
          if (KEY.getState(view.state)?.active) view.dispatch(view.state.tr.setMeta(KEY, { exit: true }));
          return false;
        },
      },
      view: () => ({ destroy: () => { stopPages(); list.destroy(); } }),
    });
    return [suggestion, around];
  },
});
