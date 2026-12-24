// ── An uploaded HTML file on a page ───────────────────────────────────────────
// The server puts the file in a sealed frame without scripts
// (figure.html-file, go/internal/render/htmlfile.go). Here a file with a
// width of its own (![label|1920](report.html)) is laid out that wide and
// scaled down to the column. Nothing is read from the file or sent to it.

const known = new WeakSet();

export function htmlFiles(root) {
  for (const box of root.querySelectorAll('figure.html-file[data-width] > .html-file-box')) {
    if (known.has(box)) continue;
    known.add(box);
    const width = Number(box.parentElement.dataset.width);
    // The frame as wide as the file wants (style.css has it fill the box at --file-scale).
    new ResizeObserver(() => {
      const scale = Math.min(1, box.clientWidth / width);
      if (scale > 0) box.style.setProperty('--file-scale', scale);
    }).observe(box);
  }
}
