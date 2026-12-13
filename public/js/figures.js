// ── Math and diagrams ─────────────────────────────────────────────────────────
// The server leaves math as TeX in .math elements (go/math.go, ```math
// fences too) and a ```mermaid fence as a code block; renderFigures(root) renders
// them in the browser with KaTeX and Mermaid (vendored in public/vendor/,
// nothing from other hosts). Each library loads the first time a page has
// something for it. Without them (offline, an error) the source shows as
// written.

import { enlargeable, enlargeImages } from './enlarge.js';
import { putHtml, trusted } from './html.js';

const KATEX = new URL('../vendor/katex/', import.meta.url).href;
const MERMAID = new URL('../vendor/mermaid/mermaid.min.js', import.meta.url).href;

// The code blocks highlight.js colours: not the ones rendered here.
export const HIGHLIGHT_CODE = 'pre code:not(.language-mermaid)';

const loading = new Map();
function loadScript(src) {
  if (!loading.has(src)) {
    loading.set(src, new Promise((resolve, reject) => {
      const s = document.createElement('script');
      s.src = src;
      s.onload = resolve;
      s.onerror = () => { loading.delete(src); reject(new Error(`could not load ${src}`)); };
      document.head.append(s);
    }));
  }
  return loading.get(src);
}

// KaTeX's script and its stylesheet: the math renders once both are here,
// so it takes its height once, not again when the styles arrive.
function loadStyle(href) {
  if (!loading.has(href)) {
    loading.set(href, new Promise((resolve, reject) => {
      const link = document.createElement('link');
      link.rel = 'stylesheet';
      link.href = href;
      link.onload = resolve;
      link.onerror = () => { loading.delete(href); link.remove(); reject(new Error(`could not load ${href}`)); };
      document.head.append(link);
    }));
  }
  return loading.get(href);
}

function loadKatex() {
  return Promise.all([loadStyle(KATEX + 'katex.min.css'), loadScript(KATEX + 'katex.min.js')]);
}

// Render the math and diagrams in root; what is rendered already is
// skipped, so it is safe to call again on the same content. anchor() is
// what the reader was sent to (a #section, a search highlight), if
// anything: a figure rendering above it changes the height there, so the
// scroll moves with it and it stays in view. Its images and diagrams open
// enlarged (js/enlarge.js says where).
export async function renderFigures(root, anchor) {
  enlargeImages(root);
  await Promise.all([renderMath(root, anchor), renderDiagrams(root, anchor)]);
}

// Run swap() keeping anchor()'s element where it is on screen, when it is
// in view (scrolled away from it, the reader is left where they are).
function keepInPlace(anchor, swap) {
  const el = anchor?.();
  if (!el) { swap(); return; }
  const scroller = scrollerOf(el);
  const box = scroller === window ? { top: 0, bottom: innerHeight } : scroller.getBoundingClientRect();
  const top = el.getBoundingClientRect().top;
  swap();
  if (!el.isConnected || top < box.top || top > box.bottom) return;
  const dy = el.getBoundingClientRect().top - top;
  if (dy) scroller.scrollBy(0, dy);
}

function scrollerOf(el) {
  for (let p = el.parentElement; p && p !== document.body; p = p.parentElement) {
    const overflow = getComputedStyle(p).overflowY;
    if ((overflow === 'auto' || overflow === 'scroll') && p.scrollHeight > p.clientHeight) return p;
  }
  return window;
}

async function renderMath(root, anchor) {
  const els = [...root.querySelectorAll('.math:not([data-tex])')];
  if (!els.length) return;
  try { await loadKatex(); } catch (_) { return; }
  keepInPlace(anchor, () => {
    for (const el of els) {
      const tex = el.textContent;
      el.dataset.tex = tex;
      // An error shows the TeX in red with KaTeX's message as its title.
      window.katex.render(tex, el, { displayMode: el.classList.contains('math-display'), throwOnError: false });
    }
  });
}

// The SVG of each diagram drawn, by theme and source, so the editor's
// preview, which is redrawn as you type, doesn't flash the source.
const svgs = new Map();
let diagrams = 0;

// Paper is light: on a dark screen the page's diagrams are drawn again in
// the light theme before it is printed (on), and in the screen's after (off).
let forPaper = false;
export async function diagramsForPaper(on) {
  if (forPaper === on) return;
  forPaper = on;
  if (!matchMedia('(prefers-color-scheme: dark)').matches) return;
  const drawn = [...document.querySelectorAll('.mermaid-diagram[data-source]')];
  if (!drawn.length) return;
  for (const div of drawn) {
    const pre = document.createElement('pre'), code = document.createElement('code');
    code.className = 'language-mermaid';
    code.textContent = div.dataset.source;
    pre.append(code);
    div.replaceWith(pre);
  }
  await renderDiagrams(document, null);
}

// What a diagram's text may not make: Mermaid's labels are HTML, which strict
// cleans with DOMPurify's defaults, and those keep form controls (a form in a
// label posts to Zonewiki as the reader, as one in a page would: defuseHTML in
// go/markdown.go), refreshes and frames. So its labels go through DOMPurify
// without them (dompurifyConfig, which a diagram's own %%{init}%% can't
// change: secure), ids and names too (a label's element must not stand in for
// one of Zonewiki's, getElementById); and whatever of them is in the drawn SVG
// anyway (a label Mermaid doesn't clean that way) is taken out before the
// diagram goes into the page (defuseDiagram).
const DIAGRAM_TAGS = ['form', 'input', 'button', 'select', 'textarea', 'option', 'optgroup', 'datalist',
  'fieldset', 'keygen', 'isindex', 'meta', 'base', 'link', 'script', 'iframe', 'frame', 'frameset',
  'object', 'embed'];
const DIAGRAM_ATTRS = ['action', 'formaction', 'ping', 'srcdoc'];
const DIAGRAM_PURIFY = { FORBID_TAGS: ['style', ...DIAGRAM_TAGS], FORBID_ATTR: [...DIAGRAM_ATTRS, 'id', 'name'] };
function defuseDiagram(el) {
  el.querySelectorAll(DIAGRAM_TAGS.join(',')).forEach(n => n.remove());
  el.querySelectorAll(DIAGRAM_ATTRS.map(a => `[${a}]`).join(','))
    .forEach(n => DIAGRAM_ATTRS.forEach(a => n.removeAttribute(a)));
}

async function renderDiagrams(root, anchor) {
  const codes = [...root.querySelectorAll('pre > code.language-mermaid')];
  if (!codes.length) return;
  try { await loadScript(MERMAID); } catch (_) { return; }
  const theme = !forPaper && matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'default';
  // strict: no scripts or click handlers from a diagram's text.
  window.mermaid.initialize({
    startOnLoad: false, securityLevel: 'strict', theme, suppressErrorRendering: true, dompurifyConfig: DIAGRAM_PURIFY,
    secure: ['secure', 'securityLevel', 'startOnLoad', 'maxTextSize', 'suppressErrorRendering', 'maxEdges', 'dompurifyConfig'],
  });
  for (const code of codes) {
    const pre = code.parentElement;
    if (!pre.parentNode) continue;
    const src = code.textContent;
    const key = theme + '\n' + src;
    let svg = svgs.get(key);
    if (svg === undefined) {
      try {
        await window.mermaid.parse(src);
        svg = (await window.mermaid.render(`mermaid-${++diagrams}`, src)).svg;
      } catch (e) {
        // The source stays, with what is wrong under it.
        if (pre.nextElementSibling?.classList.contains('mermaid-error')) pre.nextElementSibling.remove();
        const p = document.createElement('p');
        p.className = 'mermaid-error';
        p.textContent = `Diagram: ${String(e?.message || e).split('\n')[0]}`;
        pre.after(p);
        continue;
      }
      if (svgs.size > 50) svgs.delete(svgs.keys().next().value);
      svgs.set(key, svg);
    }
    const div = document.createElement('div');
    div.className = 'mermaid-diagram';
    div.dataset.source = src;
    // mermaid's SVG: securityLevel 'strict', DOMPurify (DIAGRAM_PURIFY), then defuseDiagram below.
    putHtml(div, trusted(svg));
    defuseDiagram(div);
    keepInPlace(anchor, () => pre.replaceWith(div));
    enlargeable(div);
  }
}
