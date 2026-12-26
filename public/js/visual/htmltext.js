// ── A clipboard's HTML: whether it has text ──────────────────────────────────
// Both the paste gate (paste.js) and the uploads (uploads.js) ask it. It is
// in neither, as the paste gate imports the uploads.

// Elements that go with all they hold; their text is none of the page's.
export const DROP_TAGS = 'script, style, meta, link, title, noscript, template, iframe, frame, frameset, object, embed, base, svg, math';

// Whether a clipboard's HTML has text (not only a picture: Chrome's Copy
// image gives an img and the file; Excel gives the cells and a picture of
// them).
export function htmlHasText(html) {
  if (!html) return false;
  const doc = new window.DOMParser().parseFromString(html, 'text/html');
  doc.querySelectorAll(`img, ${DROP_TAGS}`).forEach(el => el.remove());
  return !!doc.body.textContent.trim();
}
