// ── Uploads in the visual editor ─────────────────────────────────────────────
// A file pasted, dropped or attached goes up through uploadFile (js/
// uploads.js, the markdown editor's request and clash dialog). Until it is
// up a placeholder chip stands where it goes; it writes nothing, so a save
// meanwhile saves no half link. Then the image or the link, read as the
// surface reads markdown, takes its place, in one undoable step; on a
// failure (or a clash cancelled) the chip goes. A chip undone or deleted
// meanwhile leaves the file on the server, linked nowhere. The editor
// knows which run (uploading, uploadsDone): the page editor waits for them
// before a switch to markdown or a save on leaving, a merge keeps their
// chips (surface.js's applyText), and a chip an undo brings back after its
// upload ended goes again at once.
import { Extension, Node, Plugin } from '../../vendor/tiptap/tiptap.js';
import { uploadFile, uploadMarkdown } from '../uploads.js';
import { pasteMark } from './nodes.js';
import { htmlHasText } from './paste.js';

const UploadChip = Node.create({
  name: 'zvUpload',
  group: 'inline',
  inline: true,
  atom: true,
  selectable: false,
  // alt: a pasted image's description, its link's text once up (uploadMarkdown escapes it).
  addAttributes() { return { id: { default: '' }, name: { default: '' }, alt: { default: '' } }; },
  // Only an image pasted as data (paste.js's mark: its file is uploaded once it is in).
  parseHTML() {
    return [{ tag: 'span[data-zv-paste]', getAttrs: el => { const m = pasteMark(el); return m?.file ? { id: m.id, name: m.file.name, alt: m.alt || '' } : false; } }];
  },
  renderHTML({ node }) {
    return ['span', { class: 'zv-chip zv-uploading', contenteditable: 'false', 'data-zv-upload': node.attrs.id },
      `Uploading ${node.attrs.name}…`];
  },
  renderText: () => '',
  renderMarkdown: () => '',
});

let uploadIds = 0;

// Each editor's uploads: ids (of the chips whose upload runs), runs (the
// promises of the pastes, drops and attaches under way).
const going = new WeakMap();
const goingOf = editor => {
  if (!going.has(editor)) going.set(editor, { ids: new Set(), runs: new Set() });
  return going.get(editor);
};
export const uploading = editor => goingOf(editor).runs.size > 0;
// Settles once no upload runs, also those started while it waits.
export async function uploadsDone(editor) {
  const { runs } = goingOf(editor);
  while (runs.size) await Promise.allSettled([...runs]);
}

// The chip of an upload: its position, or -1 once gone.
function chipAt(doc, id) {
  let at = -1;
  doc.descendants((n, pos) => {
    if (at >= 0) return false;
    if (n.type.name === 'zvUpload' && n.attrs.id === id) at = pos;
    return at < 0;
  });
  return at;
}

// files uploaded into the editor at pos (the selection's, if none), one
// after the other, each chip in place at once. unique: a clipboard image's
// own name (no clash). page(): the page the files go in.
export function uploadInto(editor, files, { page = () => '', pos = null, unique = false }) {
  const chips = files.map(f => ({ file: f, id: `u${++uploadIds}` }));
  const { schema } = editor.state;
  const nodes = chips.map(c => schema.nodes.zvUpload.create({ id: c.id, name: c.file.name || 'file' }));
  const tr = editor.state.tr;
  if (pos === null) tr.replaceSelectionWith(nodes[0], false).insert(tr.selection.to, nodes.slice(1));
  else tr.insert(pos, nodes);
  editor.view.dispatch(tr);
  return uploadChips(editor, chips, { page, unique });
}

// The chips in the editor ([{id, file}], from uploadInto or a paste),
// their files uploaded one after the other, as one run.
export function uploadChips(editor, chips, { page = () => '', unique = false }) {
  const { ids, runs } = goingOf(editor);
  for (const c of chips) ids.add(c.id);
  const run = (async () => {
    for (const { file, id } of chips) {
      try { await uploadOne(editor, file, id, page, unique); } finally { ids.delete(id); }
    }
  })().finally(() => runs.delete(run));
  runs.add(run);
  return run;
}

async function uploadOne(editor, file, id, page, unique) {
  const { schema } = editor.state;
  const gone = () => chipAt(editor.state.doc, id) < 0;
  const drop = () => { const at = chipAt(editor.state.doc, id); if (at >= 0) editor.view.dispatch(editor.state.tr.delete(at, at + 1)); };
  const up = await uploadFile(file, { page: page(), unique, names: editor.storage.zvUploads.names, clash: () => !gone(), retry: () => !gone() });
  const at = chipAt(editor.state.doc, id);
  if (at < 0) return;
  if (!up) { drop(); return; }
  const alt = editor.state.doc.nodeAt(at)?.attrs.alt;
  const doc = schema.nodeFromJSON(editor.markdown.parse(uploadMarkdown(alt ? { ...up, name: alt } : up)));
  const content = doc.childCount === 1 && doc.firstChild.isTextblock ? doc.firstChild.content : null;
  if (!content) { drop(); return; }
  editor.view.dispatch(editor.state.tr.replaceWith(at, at + 1, content));
}

// The chips whose upload no longer runs (an undo brought one back), on tr: taken out.
function dropDead(state, ids) {
  const dead = [];
  state.doc.descendants((n, pos) => { if (n.type.name === 'zvUpload' && !ids.has(n.attrs.id)) dead.push(pos); });
  if (!dead.length) return null;
  const tr = state.tr;
  for (const pos of dead.reverse()) tr.delete(pos, pos + 1);
  return tr;
}

// The files a paste or drop carries ([] for none).
const filesOf = data => Array.from(data?.files || []);

// The chip node and the paste and drop of files. page(): the page the files
// go in; names: the header every upload of the editor names its user in
// (js/editorcalls.js).
export function visualUploads(page, names) {
  return [UploadChip, Extension.create({
    name: 'zvUploads',
    addStorage: () => ({ names }),
    addProseMirrorPlugins() {
      const editor = this.editor;
      return [new Plugin({
        // Only an undo or a redo brings a chip back (a landed change that
        // drops undo steps also carries the meta: nothing to take then).
        appendTransaction: (trs, _, state) => (trs.some(t => t.getMeta('history$')) ? dropDead(state, goingOf(editor).ids) : null),
        props: {
          handlePaste(view, event) {
            const files = filesOf(event.clipboardData);
            // Files with HTML that has text (Excel's cells and their picture): the text goes in (paste.js).
            if (!files.length || htmlHasText(event.clipboardData.getData('text/html'))) return false;
            event.preventDefault();
            // Clipboard images (screenshots) get a name of their own: no clash dialog.
            uploadInto(editor, files, { page, unique: files.every(f => f.type.startsWith('image/')) });
            return true;
          },
          // Before ProseMirror's own drop, which drops nothing where no text
          // is under the pointer (the editor's margin): there the files go
          // in at the selection, as the markdown editor's do.
          handleDOMEvents: {
            drop(view, event) {
              const files = view.dragging ? [] : filesOf(event.dataTransfer);
              if (!files.length) return false;
              event.preventDefault();
              // This handler runs ahead of ProseMirror's check: a read-only
              // or disabled surface takes no file (nor does the browser open it).
              if (!view.editable) return true;
              const at = view.posAtCoords({ left: event.clientX, top: event.clientY });
              uploadInto(editor, files, { page, pos: at ? at.pos : null });
              return true;
            },
          },
        },
      })];
    },
  })];
}

// The file picker of the toolbar's Attach: the files chosen, uploaded at the selection.
export function attachFiles(editor, page) {
  const input = document.createElement('input');
  input.type = 'file';
  input.multiple = true;
  input.addEventListener('change', () => {
    const files = Array.from(input.files);
    if (files.length) uploadInto(editor, files, { page });
  });
  input.click();
}
