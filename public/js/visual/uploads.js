// ── Uploads in the visual editor ─────────────────────────────────────────────
// A file pasted, dropped or attached goes up through uploadFile (js/
// uploads.js, the markdown editor's request and clash dialog). Until it is
// up a placeholder chip stands where it goes; it writes nothing, so a save
// meanwhile saves no half link. Then the image or the link, read as the
// surface reads markdown, takes its place, in one undoable step; on a
// failure (or a clash cancelled) the chip goes. A chip undone or deleted
// meanwhile leaves the file on the server, linked nowhere.
import { Extension, Node, Plugin } from '../../vendor/tiptap/tiptap.js';
import { uploadFile, uploadMarkdown } from '../uploads.js';

const UploadChip = Node.create({
  name: 'zvUpload',
  group: 'inline',
  inline: true,
  atom: true,
  selectable: false,
  addAttributes() { return { id: { default: '' }, name: { default: '' } }; },
  renderHTML({ node }) {
    return ['span', { class: 'zv-chip zv-uploading', contenteditable: 'false', 'data-zv-upload': node.attrs.id },
      `Uploading ${node.attrs.name}…`];
  },
  renderText: () => '',
  renderMarkdown: () => '',
});

let uploadIds = 0;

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
export async function uploadInto(editor, files, { page = () => '', pos = null, unique = false } = {}) {
  const chips = files.map(f => ({ file: f, id: `u${++uploadIds}` }));
  const { schema } = editor.state;
  const nodes = chips.map(c => schema.nodes.zvUpload.create({ id: c.id, name: c.file.name || 'file' }));
  const tr = editor.state.tr;
  if (pos === null) tr.replaceSelectionWith(nodes[0], false).insert(tr.selection.to, nodes.slice(1));
  else tr.insert(pos, nodes);
  editor.view.dispatch(tr);
  for (const { file, id } of chips) {
    const gone = () => chipAt(editor.state.doc, id) < 0;
    const drop = () => { const at = chipAt(editor.state.doc, id); if (at >= 0) editor.view.dispatch(editor.state.tr.delete(at, at + 1)); };
    const up = await uploadFile(file, { page: page(), unique, clash: () => !gone(), retry: () => !gone() });
    const at = chipAt(editor.state.doc, id);
    if (at < 0) continue;
    if (!up) { drop(); continue; }
    const doc = schema.nodeFromJSON(editor.markdown.parse(uploadMarkdown(up)));
    const content = doc.childCount === 1 && doc.firstChild.isTextblock ? doc.firstChild.content : null;
    if (!content) { drop(); continue; }
    editor.view.dispatch(editor.state.tr.replaceWith(at, at + 1, content));
  }
}

// The files a paste or drop carries ([] for none).
const filesOf = data => Array.from(data?.files || []);

// The chip node and the paste and drop of files. page(): the page the files go in.
export function visualUploads(page) {
  return [UploadChip, Extension.create({
    name: 'zvUploads',
    addProseMirrorPlugins() {
      const editor = this.editor;
      return [new Plugin({
        props: {
          handlePaste(view, event) {
            const files = filesOf(event.clipboardData);
            if (!files.length) return false;
            event.preventDefault();
            // Clipboard images (screenshots) get a name of their own: no clash dialog.
            uploadInto(editor, files, { page, unique: files.every(f => f.type.startsWith('image/')) });
            return true;
          },
          handleDrop(view, event, slice, moved) {
            const files = moved ? [] : filesOf(event.dataTransfer);
            if (!files.length) return false;
            event.preventDefault();
            const at = view.posAtCoords({ left: event.clientX, top: event.clientY });
            uploadInto(editor, files, { page, pos: at ? at.pos : null });
            return true;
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
