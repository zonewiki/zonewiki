// ── Completion in the visual editor ──────────────────────────────────────────
// As the markdown editor's (completion.js, whose data it uses): `[[` offers
// pages, `[[task:` open tasks, `@` who can be named on the page, `:name`
// emoji, in the same list (completionListbox). Tiptap's Suggestion finds
// what is being typed.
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
import { sharingOn } from '../sharing.js';
import { completionListbox, emojiMatches, loadWikiPages, mentionMatches, newPageOffers, onWikiPages, pageMatches, taskAcMatches }
  from '../completion.js';

const KEY = new PluginKey('zvComplete');
// A transaction that only asks the completion to look again.
const RECHECK = 'zvCompleteRecheck';
const OBJ = '￼';   // an inline node that isn't text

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
  // for whoever has a name, where the page is known.
  const at = before.match(/(?:^|[\s(\[{>,;:￼])(@([a-z0-9-]*))$/i);
  if (at && document.body.dataset.user && where.page !== null) return { kind: 'mention', query: at[2], text: at[1] };
  // Not after a letter or digit, so "Note:", 10:30 and http: don't open it.
  const e = before.match(/(?:^|[\s([{"'*_~>￼])(:([a-z0-9_+-]{2,}))$/i);
  if (e) return { kind: 'emoji', query: e[2], text: e[1] };
  return null;
}

// The items for a completion ({ value, label, meta }); [] while what they
// come from is still loading (recheck runs when it has come).
function itemsFor(c, where, recheck) {
  // Sharing mode: no list of pages or tasks before two letters are typed.
  if (c.kind !== 'emoji' && c.kind !== 'mention' && sharingOn() && c.query.trim().length < 2) return [];
  return c.kind === 'task' ? taskAcMatches(c.query, recheck)
    : c.kind === 'emoji' ? emojiMatches(c.query, recheck)
    : c.kind === 'mention' ? mentionMatches(where.page || '', c.query, recheck)
    : newPageOffers(c.query, pageMatches(c.query, where), where);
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

    const list = completionListbox(editor.view.dom, { onPick: pick });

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
          if (current) list.show(items, c.text, () => props?.clientRect?.() || (current && editor.view.coordsAtPos(current.range.from)));
          else list.hide();
        };
        return {
          onStart: p => { props = p; redraw(); },
          onUpdate: p => { props = p; redraw(); },
          onExit: () => { props = null; current = null; list.hide(); },
          onKeyDown: ({ event }) => !!current && !editor.view.composing && list.key(event),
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
      // Per view: a text put in anew (setText) destroys this one and makes
      // the next. redraw too: a list open with the pages from before.
      view: () => {
        const stopPages = onWikiPages(() => { if (!editor.isDestroyed && editor.view.hasFocus()) { recheck(); redraw(); } });
        return { destroy: () => { stopPages(); list.hide(); } };
      },
    });
    return [suggestion, around];
  },
});
