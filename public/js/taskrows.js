// What a wide list's rows need to be measured for (tasks.css "Cards"), all in
// one layout, again when they are drawn or the list's width changes.
//   - Who has a task stands left of its dates, and the names line up: the
//     column of both is as wide in every row as the widest needs (--ends).
//   - Its tags stand beside the title when they all fit there, whole title and
//     all; else they all go under it (.task-tags-below). CSS can wrap a line,
//     but not keep the signs and dates after the tags on the first one.

export function initTaskRows(app) {
const { listEl } = app;

function fitRows() {
  const ends = [...listEl.querySelectorAll('.task-assignee + .task-meta-right')];
  const rows = [...listEl.querySelectorAll('.task-item:has(.task-tags)')];
  // While measured, every row is one line with its tags beside the title, and
  // its dates take what they need themselves.
  listEl.classList.add('tasks-fitting');
  const needs = new Map(ends.map(el => [el.closest('.task-item'), el.getBoundingClientRect().width]));
  const widest = Math.max(0, ...needs.values());
  // Short of room the title is cut, or, one that is short itself, the dates
  // are pushed out of the row; or what the row has free, its fourth column, is
  // less than the widest dates take of it.
  const wider = el => el.scrollWidth > el.clientWidth;
  const free = row => parseFloat(getComputedStyle(row).gridTemplateColumns.split(' ')[3]);
  const short = rows.map(row => wider(row.querySelector('.task-content')) || wider(row)
    || needs.has(row) && free(row) < widest - needs.get(row));
  listEl.classList.remove('tasks-fitting');
  listEl.style.setProperty('--ends', `${widest}px`);
  rows.forEach((row, i) => row.classList.toggle('task-tags-below', short[i]));
}

let width = 0;
if (listEl) {
  new ResizeObserver(([entry]) => {
    if (entry.contentRect.width === width) return;
    width = entry.contentRect.width;
    fitRows();
  }).observe(listEl);
}
return { fitRows };
}
