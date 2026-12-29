// ── Notifications ────────────────────────────────────────────────────────────
// Settings, Notifications (templates/email.html): a box of Mail me when is
// saved as it is ticked, and the page asks before it drops an address typed
// and not sent. Without JavaScript the boxes are a plain form with a button.

import { sendWrite, whyNot } from './pagewrite.js';

const page = document.querySelector('.email-page');
if (page) {
  const form = page.querySelector('.notify-form');   // null: no mail to choose
  const boxes = [...form?.querySelectorAll('[name=mail]') ?? []];
  const said = form?.querySelector('[role=status]'), words = said?.firstElementChild;

  // Saves the one box, on or off: why that failed, '' where it didn't. The
  // page that comes back shows what is kept of every box (defaultChecked).
  async function post(box, on) {
    const unknown = 'Zonewiki didn’t answer, so it isn’t known whether this was saved. Reload the page to see.';
    try {
      const res = await sendWrite(form.action, { body: new URLSearchParams({ [on ? 'on' : 'off']: box.value }),
        keepalive: true, signal: AbortSignal.timeout(20000) });
      const back = new DOMParser().parseFromString(await res.clone().text(), 'text/html');
      const kept = [...back.querySelectorAll('.notify-form [name=mail]')];
      for (const b of boxes) b.defaultChecked = kept.find(k => k.value === b.value)?.defaultChecked ?? b.defaultChecked;
      if (res.ok && kept.length) return '';
      // Its last error, after the address it may ask for.
      return [...back.querySelectorAll('.email-page > .users-error')].at(-1)?.textContent
        || await whyNot(res, res.status < 500 ? `Not saved (${res.status}). Try again.` : unknown);
    } catch {
      return unknown;
    }
  }

  // One save at a time, in order. After each, the boxes with none of their
  // own to come show what is kept; after the last the line under them says
  // "Saved.", or why one wasn't. The line gets no shorter: scrolled to the
  // end, that would move the boxes under the pointer.
  const waiting = [];
  let saving = Promise.resolve(), failed = '';
  form?.addEventListener('change', ({ target: box }) => {
    const on = box.checked;
    waiting.push(box);
    said.style.minHeight = `${said.getBoundingClientRect().height}px`;
    words.textContent = words.className = '';
    saving = saving.then(async () => {
      failed = await post(box, on) || failed;
      waiting.shift();
      for (const b of boxes) if (!waiting.includes(b)) b.checked = b.defaultChecked;
      if (waiting.length) return;
      words.className = failed ? 'users-error' : 'users-done';
      words.textContent = failed || 'Saved.';
      if (failed) said.scrollIntoView({ block: 'nearest' });
      failed = '';
    });
  });
  // Left before that, for a submit too, a tick could be lost: the browser asks.
  window.addEventListener('beforeunload', e => {
    if (!waiting.length) return;
    e.preventDefault();
    e.returnValue = '';
  });

  const address = page.querySelector('form[action="/email"]');   // null: a shared account's, or the link's page
  page.addEventListener('submit', e => {
    if (e.target === address && e.submitter?.name !== 'remove') return;
    // None in the folded form: the browser or a password manager put it there.
    const typed = !address || address.closest('details:not([open])') ? '' : address.elements.email.value.trim();
    if (typed && !confirm(`The address in the form, ${typed}, isn’t saved, and goes from it. Go on?`)) e.preventDefault();
  });
}
