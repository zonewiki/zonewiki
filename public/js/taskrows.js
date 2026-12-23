// A wide list's tags stand beside a task's title when they all fit there,
// whole title and all; else they all go under it (.task-tags-below, tasks.css
// "Cards"). CSS can wrap a line, but not keep the signs and dates after the
// tags on the first one, so the rows with tags are measured: all of them in
// one layout, again when they are drawn or the list's width changes.

export function initTaskRows(app) {
const { listEl } = app;

function fitTags() {
  const rows = [...listEl.querySelectorAll('.task-item:has(.task-tags)')];
  // While measured, every row is one line with its tags beside the title.
  listEl.classList.add('tasks-fitting');
  // Short of room the title is cut, or, one that is short itself, the dates
  // are pushed out of the row.
  const wider = el => el.scrollWidth > el.clientWidth;
  const short = rows.map(row => wider(row.querySelector('.task-content')) || wider(row));
  listEl.classList.remove('tasks-fitting');
  rows.forEach((row, i) => row.classList.toggle('task-tags-below', short[i]));
}

let width = 0;
if (listEl) {
  new ResizeObserver(([entry]) => {
    if (entry.contentRect.width === width) return;
    width = entry.contentRect.width;
    fitTags();
  }).observe(listEl);
}
return { fitTags };
}
