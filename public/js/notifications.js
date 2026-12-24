// ── Notifications ────────────────────────────────────────────────────────────
// Settings, Notifications (templates/email.html) has a form for the mail
// address and one for what is mailed (Mail me when), and saving one drops
// nothing entered in the other: Mail me when's Save posts in the background
// and the page stays; another form's submit, which loads the page anew, first
// saves the boxes the same way where they say something else than was saved,
// and asks before it drops an address typed and not sent. Without JavaScript
// both are plain forms.

import { sendWrite, whyNot } from './pagewrite.js';

const page = document.querySelector('.email-page');
if (page) {
  const form = page.querySelector('.notify-form');   // null: no mail to choose
  const boxes = [...form?.querySelectorAll('[name=mail]') ?? []];
  const kinds = prop => boxes.filter(box => box[prop]).map(box => box.value);
  const ticked = () => kinds('checked').join();
  // As the server sent them, not as the browser kept them over a reload;
  // null after a save that failed: it may have arrived all the same.
  let saved = kinds('defaultChecked').join();

  async function post() {
    const sent = ticked();
    const body = new URLSearchParams(kinds('checked').map(kind => ['mail', kind]));
    saved = null;
    try {
      const res = await sendWrite(form.action, { body, signal: AbortSignal.timeout(20000) });
      const why = res.ok ? '' : await whyNot(res.clone(), '');
      const text = await res.text();   // left unread, the page that comes back keeps its connection
      const at = new URL(res.url);
      if (at.pathname === '/login') return 'You are signed out. Sign in in another tab, then try again here.';
      if (why) return why;
      if (!res.ok || at.searchParams.get('done') !== 'saved') {
        // Why, where the page that came back says it; its last error, after the address it may ask for.
        const errors = new DOMParser().parseFromString(text, 'text/html').querySelectorAll('.email-page > .users-error');
        return [...errors].at(-1)?.textContent ?? `Zonewiki refused it (${res.status}).`;
      }
    } catch {
      return 'Zonewiki couldn’t be reached. Try again.';
    }
    saved = sent;
    return '';
  }
  // Saves the boxes, after a save still under way: what went wrong, '' nothing.
  let saving = Promise.resolve('');
  const save = () => (saving = saving.then(post));

  let said = null;
  function say(where, text, failed) {
    said?.remove();
    said = document.createElement('p');
    said.className = failed ? 'users-error' : 'users-done';
    said.setAttribute('role', failed ? 'alert' : 'status');
    said.textContent = text;
    where.append(said);
  }

  form?.addEventListener('submit', async e => {
    e.preventDefault();
    const wrong = await save();
    // Not "Saved." where a box was ticked meanwhile.
    if (wrong || ticked() === saved) say(form, !wrong ? 'Saved.' : wrong.startsWith('Not saved') ? wrong : 'Not saved. ' + wrong, !!wrong);
  });
  form?.addEventListener('change', () => said?.remove());

  const address = page.querySelector('form[action="/email"]');   // null: a shared account's, or the link's page
  // The address typed; none in the folded form: the browser or a password
  // manager put it there.
  const typed = () => !address || address.closest('details:not([open])') ? '' : address.elements.email.value.trim();
  let waiting = false;   // a submit waits for the boxes to be saved
  let passing = false;   // it goes on now
  page.addEventListener('submit', async e => {
    const other = e.target, button = e.submitter;
    if (other === form || passing) return;
    if (waiting) { e.preventDefault(); return; }
    const sendsTyped = other === address && button?.name !== 'remove';
    if (!sendsTyped && typed() && !confirm(`The address in the form, ${typed()}, isn’t saved, and goes from it. Go on?`)) {
      e.preventDefault();
      return;
    }
    if (ticked() === saved) return;
    e.preventDefault();
    waiting = true;
    let wrong = '';
    while (!wrong && ticked() !== saved) wrong = await save();   // again where a box was ticked meanwhile
    waiting = false;
    if (wrong) {
      say(other, 'Nothing was changed or sent: what you ticked under Mail me when couldn’t be saved. ' + wrong, true);
      return;
    }
    passing = true;
    other.requestSubmit(button);
    passing = false;
  });
}
