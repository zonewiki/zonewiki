// ── The visual editor's link dialog ──────────────────────────────────────────
// Ctrl+K (and the toolbar's Link: the command openLinkDialog): one field
// that finds a page among those the user sees (/api/pages, completion.js)
// or takes a web address. A page gives a wikilink chip, [[page]] or with
// the label given [[page|Label]]; an address gives a link, [Label](url).
// A click on a chip, or Ctrl+K on one or in a link, opens it to change it
// or take the link away (its words stay).
import { Extension, NodeSelection, Plugin } from '../../vendor/tiptap/tiptap.js';
import { sharingOn } from '../actions.js';
import { loadWikiPages, newPageOffers, onWikiPages, pageMatches } from '../completion.js';
import { html, putHtml } from '../html.js';
import { splitWikilink } from '../mdtext.js';
import { completionListbox } from './complete.js';

let dialogs = 0;

// What the field's text links to: a link's href (a web, mail or phone
// address, www.…, a path or an anchor), '' for an address of another
// scheme (javascript:, data:: never made a link), null for a page's name.
// What markdown would read otherwise in a link's destination (a space, a
// paren, a backslash, < >) is percent-encoded.
export function linkHref(text) {
  const t = text.trim();
  const enc = h => h.replace(/[\s()\\<>]/g, c => encodeURIComponent(c).replace(/^[()]$/, x => `%${x.charCodeAt(0).toString(16).toUpperCase()}`));
  const scheme = /^([a-z][\w+.-]*):(?=\S)/i.exec(t);
  if (scheme) return /^(https?|mailto|tel)$/i.test(scheme[1]) ? enc(t) : '';
  if (/^(\/|#|\.\.?\/)/.test(t)) return enc(t);
  if (/^www\.[^\s/]+\.\S+$/i.test(t)) return enc(`https://${t}`);
  return null;
}

// The run of text around $pos that a link of href marks.
function linkRange($pos, type, href) {
  const runs = [];
  let run = null;
  $pos.parent.forEach((child, offset) => {
    const linked = child.marks.some(m => m.type === type && m.attrs.href === href);
    if (linked && run) run.to = offset + child.nodeSize;
    else if (linked) runs.push(run = { from: offset, to: offset + child.nodeSize });
    else run = null;
  });
  const at = $pos.parentOffset, r = runs.find(x => x.from <= at && at <= x.to) || { from: at, to: at };
  return { from: $pos.start() + r.from, to: $pos.start() + r.to };
}

// What the dialog edits: a chip ({ chip: pos, inner }), a link ({ link:
// { from, to }, href, text }) or the selection ({ from, to, text }).
function targetOf(editor) {
  const { state } = editor;
  const sel = state.selection;
  if (sel instanceof NodeSelection && sel.node.type.name === 'wikilink') return { chip: sel.from, inner: sel.node.attrs.inner };
  // A link the selection starts in, or the caret at its start or end.
  const type = state.schema.marks.link, $pos = sel.$from;
  const near = [...$pos.marks(), ...($pos.nodeAfter?.marks || []), ...(sel.empty ? $pos.nodeBefore?.marks || [] : [])];
  const mark = sel.$from.sameParent(sel.$to) && near.find(m => m.type === type);
  if (mark) {
    const href = mark.attrs.href || '';
    const { from, to } = linkRange($pos, type, href);
    return { link: { from, to }, href, text: state.doc.textBetween(from, to, ' ', ' ') };
  }
  // Only plain text in one textblock is made the link's words; any other
  // selection (across blocks, over a chip, a block's box) is left as it is
  // and the link goes at its end.
  let plain = sel.$from.sameParent(sel.$to) && sel.$from.parent.isTextblock;
  state.doc.nodesBetween(sel.from, sel.to, n => { if (n.isInline && !n.isText) plain = false; });
  if (!plain) return { from: sel.to, to: sel.to, text: '' };
  return { from: sel.from, to: sel.to, text: state.doc.textBetween(sel.from, sel.to) };
}

// The dialog's element, made once per editor.
function makeDialog(n) {
  const d = document.createElement('dialog');
  d.className = 'modal zv-link-dialog';
  d.setAttribute('aria-labelledby', `zv-link-title-${n}`);
  putHtml(d, html`<form method="dialog">
  <h2 class="modal-label" id="zv-link-title-${n}">Link</h2>
  <label class="modal-label" for="zv-link-to-${n}">Page or web address</label>
  <input type="text" id="zv-link-to-${n}" role="combobox" aria-autocomplete="list" aria-expanded="false" autocomplete="off" spellcheck="false">
  <label class="modal-label" for="zv-link-label-${n}">Label (optional)</label>
  <input type="text" id="zv-link-label-${n}" autocomplete="off">
  <div class="modal-actions">
    <button type="button" class="btn" data-remove>Remove link</button>
    <button type="button" class="btn" data-close>Cancel</button>
    <button type="submit" class="btn btn-primary" data-ok>Insert</button>
  </div>
</form>`);
  document.body.append(d);
  return d;
}

// The dialog for an editor: open() opens it at the selection. where:
// { page, folder } (which pages are offered: completion.js).
export function linkDialog(editor, where) {
  const n = ++dialogs;
  let d = null, to, label, list, target = null, stopPages = null;

  function build() {
    d = makeDialog(n);
    to = d.querySelector(`#zv-link-to-${n}`);
    label = d.querySelector(`#zv-link-label-${n}`);
    list = completionListbox(to, { label: 'Pages', inline: true, onPick: v => choose(v) });
    to.addEventListener('input', () => { to.setCustomValidity(''); search(); });
    // The page list come after the field was typed in: found again.
    stopPages = onWikiPages(() => { if (d.open) search(); });
    to.addEventListener('keydown', e => {
      if (!list.open || e.isComposing) return;
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); list.move(e.key === 'ArrowDown' ? 1 : -1); }
      else if (e.key === 'Enter') { e.preventDefault(); choose(list.current()); }
      else if (e.key === 'Escape') { e.preventDefault(); list.hide(); }
    });
    d.querySelector('form').addEventListener('submit', e => { e.preventDefault(); apply(); });
    d.querySelector('[data-close]').addEventListener('click', () => d.close());
    d.querySelector('[data-remove]').addEventListener('click', remove);
    d.addEventListener('close', () => { list.hide(); if (!editor.isDestroyed) editor.commands.focus(); });
  }

  function search() {
    const q = to.value.trim();
    // Sharing mode: no list of pages before two letters are typed (as completion).
    if (!q || linkHref(q) || (sharingOn() && q.length < 2)) { list.hide(); return; }
    const items = newPageOffers(q, pageMatches(q, where), where).map(m => (typeof m === 'string' ? { value: m, label: m } : m));
    list.show(items);
  }

  // A page picked: the field holds it, the label goes on (a new page's
  // name its label unless one is given).
  function choose(value) {
    if (value === null) return;
    const bar = value.indexOf('|');
    to.value = bar < 0 ? value : value.slice(0, bar);
    if (bar >= 0 && !label.value.trim()) label.value = value.slice(bar + 1);
    list.hide();
    label.focus();
  }

  function open() {
    if (!editor.isEditable) return false;
    loadWikiPages();
    if (!d) build();
    target = targetOf(editor);
    const editing = target.chip !== undefined || target.link !== undefined;
    if (target.chip !== undefined) {
      const bar = target.inner.indexOf('|');
      to.value = bar < 0 ? target.inner : target.inner.slice(0, bar);
      label.value = bar < 0 ? '' : target.inner.slice(bar + 1);
    } else {
      to.value = target.href || '';
      label.value = target.text || '';
    }
    d.querySelector('[data-remove]').hidden = !editing;
    d.querySelector('[data-ok]').textContent = editing ? 'Save' : 'Insert';
    list.hide();
    d.showModal();
    to.focus();
    to.select();
    return true;
  }

  // The link the fields say, in place of the target.
  function apply() {
    const dest = to.value.trim(), words = label.value.replace(/\s+/g, ' ').trim();
    if (!dest) { d.close(); return; }
    // A link's address left as it was stays, whatever it is.
    const href = target.link && dest === target.href ? target.href : linkHref(dest);
    if (href === '') {
      to.setCustomValidity('Only web, mail and phone addresses, paths and pages can be linked.');
      to.reportValidity();
      return;
    }
    const range = target.chip !== undefined ? { from: target.chip, to: target.chip + 1 } : target.link || { from: target.from, to: target.to };
    let content;
    if (href) {
      content = [{ type: 'text', text: words || dest, marks: [{ type: 'link', attrs: { href } }] }];
    } else {
      // A wikilink can hold no [ ] or line break; a | typed in the field
      // starts its label.
      const [typed, ...rest] = dest.split('|');
      const pagePart = typed.replace(/[[\]\n]/g, '').trim(), name = (words || rest.join(' ')).replace(/[[\]|]/g, '').trim();
      if (!pagePart) { d.close(); return; }
      content = [{ type: 'wikilink', attrs: { inner: name ? `${pagePart}|${name}` : pagePart } }];
    }
    d.close();
    // A link on words selected as they are: the words keep their marks.
    if (href && target.link === undefined && target.chip === undefined && range.from < range.to && (!words || words === target.text)) {
      editor.chain().focus().setTextSelection(range).setLink({ href }).run();
      return;
    }
    editor.chain().focus().insertContentAt(range, content).run();
  }

  // The link taken away, its words left: a chip becomes its label's text.
  function remove() {
    d.close();
    if (target.chip !== undefined) {
      const text = splitWikilink(target.inner).label;
      editor.chain().focus().insertContentAt({ from: target.chip, to: target.chip + 1 }, text ? [{ type: 'text', text }] : []).run();
    } else if (target.link) {
      editor.chain().focus().setTextSelection(target.link).unsetLink().run();
    }
  }

  return { open, destroy: () => { stopPages?.(); list?.destroy(); d?.remove(); } };
}

// The extension: Ctrl+K, the command openLinkDialog, a chip's click.
// Options: where ({ page, folder }).
export const zoneLinkDialog = Extension.create({
  name: 'zvLinkDialog',
  addOptions: () => ({ page: null, folder: undefined }),
  addStorage: () => ({ dialog: null }),
  onCreate() { this.storage.dialog = linkDialog(this.editor, { page: this.options.page, folder: this.options.folder }); },
  onDestroy() { this.storage.dialog?.destroy(); },
  addCommands() {
    return { openLinkDialog: () => () => !!this.storage.dialog?.open() };
  },
  addKeyboardShortcuts() {
    return { 'Mod-k': () => this.editor.commands.openLinkDialog() };
  },
  addProseMirrorPlugins() {
    const storage = this.storage;
    return [new Plugin({
      props: {
        // A chip is a link: a click on it opens the dialog, it doesn't
        // leave the page.
        handleDOMEvents: {
          click: (view, event) => {
            if (event.target.closest?.('a[data-wikilink]')) event.preventDefault();
            return false;
          },
        },
        handleClickOn(view, pos, node, nodePos, event, direct) {
          if (!direct || node.type.name !== 'wikilink' || !view.editable) return false;
          event.preventDefault();
          view.dispatch(view.state.tr.setSelection(NodeSelection.create(view.state.doc, nodePos)));
          storage.dialog?.open();
          return true;
        },
      },
    })];
  },
});
