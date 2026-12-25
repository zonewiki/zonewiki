// ── Connect an assistant ─────────────────────────────────────────────────────
// A connection's Change… (templates/assistant.html): the row's <details>
// holds its form, which this opens in the page's dialog instead of
// unfolding it in the table; without JavaScript the <details> unfolds.
// The password field shows only while a choice gives the connection more
// than it has (a choice it has now is marked data-had): taking away needs
// none. Save waits for a choice that differs from what it has, or for
// nothing where it has a space its user is not in (.oauth-left): saving
// takes that away. The server decides all that the same
// (assistantChangeRoute).

import { closeOnBackdropClick } from './util.js';

const dialog = document.getElementById('connection-change-dialog');
if (dialog) {
  const label = dialog.querySelector('.modal-label');
  let shown = null; // the <details> whose form is in the dialog

  const open = details => {
    const form = details.querySelector('form');
    // A browser that kept a form's choices over a reload shows them no more.
    if (!('refused' in form.dataset)) {
      form.reset();
      form.dispatchEvent(new Event('change'));
    }
    label.textContent = `What ${form.dataset.client} may do and see`;
    dialog.append(form);
    shown = details;
    dialog.showModal();
  };
  // Closed, the form goes back to its row, as it was (a choice not saved
  // isn't kept). After a change refused the page holds the refused choices,
  // not what the connection has: it is loaded anew, at the row.
  dialog.addEventListener('close', () => {
    if (!shown) return;
    const form = dialog.querySelector('form');
    if ('refused' in form.dataset) {
      location.replace(`/assistant#${shown.closest('tr').id}`);
      return;
    }
    form.reset();
    form.dispatchEvent(new Event('change'));
    shown.append(form);
    shown.open = false;
    shown = null;
  });
  closeOnBackdropClick(dialog);

  for (const details of document.querySelectorAll('.assistant-change')) {
    const form = details.querySelector('form');
    const password = form.querySelector('.assistant-change-password');
    const field = password.querySelector('input[type=password]');
    const save = form.querySelector('button[type=submit]');
    const all = form.querySelector('input[name=see-spaces][value=all]');
    // A space's tick counts only under Only these spaces.
    const counts = input => !(all.checked && input.value.startsWith('space:'));
    const gives = () => [...form.querySelectorAll('input[name=may][value=write], input[name=see-spaces][value=all], input[name=see]')]
      .some(input => input.checked && counts(input) && !('had' in input.dataset));
    const changed = () => [...form.querySelectorAll('input[type=radio], input[type=checkbox]')]
      .some(input => input.checked !== input.defaultChecked && counts(input));
    const leaves = form.querySelector('.oauth-left') !== null;
    const update = () => {
      const more = gives();
      password.hidden = !more;
      field.required = more;
      save.disabled = !('refused' in form.dataset || leaves || changed());
    };
    form.addEventListener('change', update);
    update();
    const cancel = form.querySelector('[data-close]');
    cancel.hidden = false;
    cancel.addEventListener('click', () => dialog.close());
    details.querySelector('summary').addEventListener('click', e => {
      e.preventDefault();
      open(details);
    });
    // Back from a change refused (a wrong password): open again, as chosen.
    if (details.open) {
      details.open = false;
      open(details);
      if (!password.hidden) field.focus();
    }
  }
}
