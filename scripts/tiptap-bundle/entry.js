// The one module the visual editor loads: Tiptap and what it needs, bundled
// by build.sh into public/vendor/tiptap/tiptap.js. It exports all that the
// editor uses, so a new piece of it imports a name rather than rebuilding.
export { Editor, Node, Mark, Extension, InputRule, mergeAttributes } from '@tiptap/core';
export { default as StarterKit } from '@tiptap/starter-kit';
export { Markdown, MarkdownManager } from '@tiptap/markdown';
export { TableKit, Table, TableRow, TableCell, TableHeader } from '@tiptap/extension-table';
export { TaskList, TaskItem, ListItem } from '@tiptap/extension-list';
export { default as CodeBlock } from '@tiptap/extension-code-block';
export { Suggestion, SuggestionPluginKey } from '@tiptap/suggestion';
export { Plugin, PluginKey, TextSelection, NodeSelection, EditorState } from '@tiptap/pm/state';
export { Fragment, Slice, DOMParser, DOMSerializer } from '@tiptap/pm/model';
export { Decoration, DecorationSet } from '@tiptap/pm/view';
