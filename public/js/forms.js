// ── Forms only where Zonewiki puts them ──────────────────────────────────────────
// A form posts to Zonewiki as the reader (same-origin, so the Origin check lets
// it through): one in a page's raw HTML would delete or change what the
// reader may with one click. The server defuses those (go/internal/render/rawhtml.go
// defuseHTML), the diagrams theirs (js/figures.js); and this is the line
// behind: a submit is cancelled, before any of Zonewiki's own handlers see it,
//
// - from a <dialog> that isn't open: CSS can show a closed dialog of Zonewiki's
//   (a page's own <style>) and lay its button over the whole page, but can't
//   open it, which only Zonewiki's code does;
// - from a form inside what Zonewiki renders from text (a page's article, a
//   preview, a task's notes and comments, a slide, a diagram, the side
//   column's headings: [data-rendered]), unless the form is Zonewiki's own task
//   list's in it (in an element of the list's, the list itself, its dialogs
//   or its no-list line, known by an id starting tasks-app, task- or
//   tasks-no-list, which a page's raw HTML can't give: its ids start
//   user-content-, a diagram's mermaid-).
//
// And each form posted says whom its page was opened for (js/pagewrite.js), in
// a field put first: the server reads that far before it does anything for who
// is signed in now (Whom a page was opened for in docs/spec/security.md).

import { pageUser } from './pagewrite.js';

const RENDERED = '[data-rendered], .mermaid-diagram, .rail-toc';
const OWN = '[id^="tasks-app"], [id^="task-"], [id^="tasks-no-list"]';

export function submitAllowed(form) {
  const dialog = form.closest('dialog');
  if (dialog && !dialog.open) return false;
  const rendered = form.closest(RENDERED);
  if (!rendered) return true;
  const own = form.closest(OWN);
  return !!own && rendered.contains(own);
}

document.addEventListener('submit', e => {
  if (e.target instanceof HTMLFormElement && submitAllowed(e.target)) return;
  e.preventDefault();
  e.stopImmediatePropagation();
}, true);

// As the form's data is made, so for form.submit() too, which sends no submit
// event. The method as the attribute has it: an input named "method" hides the
// property. A form's own listener (the editor's) ran before.
document.addEventListener('formdata', e => {
  if (e.target.getAttribute('method')?.toLowerCase() !== 'post') return;
  const data = e.formData, fields = [...data];
  for (const [name] of fields) data.delete(name);
  data.append('page_user', pageUser());
  for (const [name, value] of fields) if (name !== 'page_user') data.append(name, value);
});
