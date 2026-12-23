// ── The "?" beside a label or heading ────────────────────────────────────────
// What is needed once, behind a small button (templates/partials/help_tip.html;
// The settings pages in docs/spec/navigation.md). The browser alone opens and
// closes it, by a click, a tap or a key, as a popover: Escape, a click
// elsewhere or another one closes it, and without JavaScript it stands in the
// middle of the window. This puts it beside its button, inside the window, and
// opens it while a pointer rests on the button or on the text.

const OPEN_MS = 150;    // the pointer rests on the button this long
const CLOSE_MS = 200;   // and may be away this long, to cross to the text
const GAP = 8;          // between button and text, and text and window

if ('popover' in document.body) {
  for (const button of document.querySelectorAll('.help-tip')) setup(button);
}

function setup(button) {
  const text = document.getElementById(button.getAttribute('popovertarget'));
  let timer = 0;
  let byHover = false;   // opened by the pointer's rest: it goes with the pointer
  const isOpen = () => text.matches(':popover-open');
  const show = hovering => {
    if (!button.getClientRects().length) return;   // gone while the pointer rested
    byHover = hovering;
    if (!isOpen()) text.showPopover();
    place(button, text);
  };
  const enter = e => {
    if (e.pointerType === 'touch') return;
    clearTimeout(timer);
    if (!isOpen()) timer = setTimeout(show, OPEN_MS, true);
  };
  const leave = () => {
    clearTimeout(timer);
    if (byHover) timer = setTimeout(() => { if (byHover) text.hidePopover(); }, CLOSE_MS);
  };
  for (const part of [button, text]) {
    part.addEventListener('pointerenter', enter);
    part.addEventListener('pointerleave', leave);
  }
  // A click on one the pointer opened keeps it open.
  button.addEventListener('click', e => {
    e.preventDefault();
    clearTimeout(timer);
    if (isOpen() && !byHover) text.hidePopover();
    else show(false);
  });
  // Tab goes on: the text would cover the next field. Not at the button's
  // blur: a press on the text is one too, and would end on what lies under it.
  document.addEventListener('keydown', e => { if (e.key === 'Tab' && isOpen()) text.hidePopover(); }, true);
  text.addEventListener('toggle', e => { if (e.newState === 'closed') byHover = false; });
  window.addEventListener('resize', () => { if (isOpen()) place(button, text); });
}

// place: the text under its button, or above where only there is room, and
// never past the window's sides. It scrolls with the page.
function place(button, text) {
  text.classList.add('help-text-placed');
  const at = button.getBoundingClientRect();
  const right = document.documentElement.clientWidth - text.offsetWidth - GAP;
  const over = at.top - GAP - text.offsetHeight;
  const above = at.bottom + GAP + text.offsetHeight > innerHeight && over >= 0;
  text.style.left = `${window.scrollX + Math.max(GAP, Math.min(at.left - GAP, right))}px`;
  text.style.top = `${window.scrollY + (above ? over : at.bottom + GAP)}px`;
}
