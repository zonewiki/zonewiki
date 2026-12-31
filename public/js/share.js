// A shared page (share.html), for a reader without an account: its code
// coloured, its math and diagrams drawn. Nothing else of the wiki's
// JavaScript runs there.

import { HIGHLIGHT_CODE, renderFigures } from './figures.js';

document.addEventListener('DOMContentLoaded', () => {
  if (window.hljs) document.querySelectorAll(HIGHLIGHT_CODE).forEach(el => hljs.highlightElement(el));
  for (const root of document.querySelectorAll('article.page-content')) renderFigures(root);
});
