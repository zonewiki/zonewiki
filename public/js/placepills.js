// ── Where the others are: the pills ──────────────────────────────────────────
// The pills both editor surfaces lay beside the lines the other editors
// are in (docs/spec/editor.md, Where the others are): the markdown one's
// (js/surface-markdown.js, placePills) beside a textarea's lines, the
// visual one's (js/visual/places.js) beside its blocks.

// layPills(field, pills, rows, barLeft): the pills (divs after field,
// those of the last call, kept and moved) laid one for each row ({names,
// line, top, height, span}: top in px from the field's top edge), the
// rest taken out. Each with its tint (pill.tint): a light band across the
// field's inner width on the row's line, span px high from top (the
// wrapped line's or the block's height; height where not given), cut to
// the field's inner box, over its text and under no pointer. The pills
// in the accent, outside the field on its right, cut to the
// room up to the next column (nextColumn), within the window; where that
// room is under 40px, or on a phone, a thin bar barLeft px right of the
// field's left edge instead, the names its title. Under no pointer and hidden from
// assistive technology (the file row's note names them); the names text.
export function layPills(field, pills, rows, barLeft) {
  for (const pill of pills.splice(rows.length)) {
    pill.tint.remove();
    pill.remove();
  }
  if (!rows.length) return;
  const room = Math.min(nextColumn(field), document.documentElement.clientWidth) - field.getBoundingClientRect().right - 8;
  const bar = room < 40 || matchMedia('(max-width: 640px)').matches;
  rows.forEach((row, k) => {
    if (!pills[k]) {
      pills[k] = document.createElement('div');
      pills[k].setAttribute('aria-hidden', 'true');
      pills[k].tint = document.createElement('div');
      pills[k].tint.className = 'place-tint';
      pills[k].tint.setAttribute('aria-hidden', 'true');
      field.after(pills[k].tint, pills[k]);
    }
    const pill = pills[k];
    pill.className = bar ? 'place-pill place-bar' : 'place-pill';
    if (pill.textContent !== row.names) pill.textContent = row.names;
    pill.title = row.names;
    pill.dataset.line = row.line;
    Object.assign(pill.style, {
      top: `${field.offsetTop + row.top}px`,
      height: `${row.height}px`,
      lineHeight: `${row.height}px`,
      left: `${field.offsetLeft + (bar ? barLeft : field.offsetWidth + 4)}px`,
      maxWidth: bar ? '' : `min(10rem, ${room}px)`,
    });
    const from = Math.max(row.top, field.clientTop);
    const to = Math.min(row.top + (row.span ?? row.height), field.clientTop + field.clientHeight);
    Object.assign(pill.tint.style, {
      display: to > from ? '' : 'none',
      top: `${field.offsetTop + from}px`,
      height: `${to - from}px`,
      left: `${field.offsetLeft + field.clientLeft}px`,
      width: `${field.clientWidth}px`,
    });
  });
}

// The left edge of the column right of the field's card (the preview, a
// side column), Infinity where none shows.
function nextColumn(field) {
  const col = field.closest('.page-col');
  if (!col) return Infinity;
  const right = col.getBoundingClientRect().right;
  const lefts = [...col.parentElement.children].map(e => e.getBoundingClientRect())
    .filter(r => r.width && r.left >= right - 1).map(r => r.left);
  return Math.min(Infinity, ...lefts);
}
