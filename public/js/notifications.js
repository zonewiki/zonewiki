// ── Notifications ────────────────────────────────────────────────────────────
// Settings, Notifications (templates/email.html): a box of Mail me when is
// saved as it is ticked, and the page asks before it drops an address typed
// and not sent. Without JavaScript the boxes are a plain form with a button.

import { sendWrite, whyNot } from './pagewrite.js';
import { showToast } from './util.js';

const page = document.querySelector('.email-page');
if (page) {
  const form = page.querySelector('.notify-form');   // null: no mail to choose
  const boxes = [...form?.querySelectorAll('[name=mail]') ?? []];

  // Saves all the boxes as they are: why that failed, '' where it didn't.
  async function post() {
    try {
      const res = await sendWrite(form.action, { body: new URLSearchParams(new FormData(form)), signal: AbortSignal.timeout(20000) });
      const text = await res.clone().text();   // left unread, the page that comes back keeps its connection
      if (res.ok && new URL(res.url).searchParams.get('done') === 'saved') return '';
      // Why, where the page that came back says it: its last error, after the address it may ask for.
      const errors = new DOMParser().parseFromString(text, 'text/html').querySelectorAll('.email-page > .users-error');
      return [...errors].at(-1)?.textContent || await whyNot(res, `Not saved (${res.status}). Try again.`);
    } catch {
      return 'Not saved: Zonewiki couldn’t be reached. Try again.';
    }
  }

  // One save at a time, and one more for all that is ticked meanwhile. After
  // the last the boxes are as last saved (defaultChecked, at first what the
  // server sent).
  let waiting = 0, unsaved = false, saving = Promise.resolve();
  form?.addEventListener('change', () => {
    waiting += 1;
    unsaved = true;
    saving = saving.then(async () => {
      waiting -= 1;
      if (waiting) return;
      const sent = boxes.map(box => box.checked);
      const failed = await post();
      if (!failed) boxes.forEach((box, i) => { box.defaultChecked = sent[i]; });
      if (waiting) return;
      unsaved = false;
      for (const box of boxes) box.checked = box.defaultChecked;
      showToast(failed || 'Saved.');
    });
  });
  // Left before that, for a submit too, a tick could be lost: the browser asks.
  window.addEventListener('beforeunload', e => {
    if (!unsaved) return;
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
