// ── Name fields: users and groups as pills ──────────────────────────────────
// A field that takes users or groups (data-pick="users" or "groups" on a
// text input; Groups and the admin page, docs/spec/users.md) takes only
// those there are: the names in the datalist the field's list names, less
// data-pick-not's. Each chosen name is a pill with × to take it out; typing
// offers the names that start with (then hold) what is typed, in the list
// every completion has (completionListbox), and Enter, Tab, a comma or a click
// picks the one marked. What matches no name stays in the box, marked, and the
// form isn't sent with it. The field itself
// becomes hidden and holds the names ("anna, bo"), so the form sends what
// it sent before; without JavaScript it is text, and the server refuses a
// name that is none.

import { completionListbox, under } from './completion.js';
import { html, htmlNodes, putHtml } from './html.js';
import { ICONS } from './icons.js';

for (const field of document.querySelectorAll('input[data-pick]')) setup(field);

function setup(field) {
  const datalist = document.getElementById(field.getAttribute('list') || '');
  const not = (field.dataset.pickNot || '').split(/\s+/).filter(Boolean);
  const all = datalist ? [...datalist.options].map(o => o.value).filter(v => v && !not.includes(v)) : [];
  const groups = field.dataset.pick === 'groups';
  const required = field.required;
  const shownName = name => html`${groups ? html`${ICONS.people} ` : ''}${name}`;
  let chosen = names(field.value);

  const box = document.createElement('span');
  box.className = 'pick';
  const pills = document.createElement('span');
  pills.className = 'pick-pills';
  const input = document.createElement('input');
  input.type = 'text';
  input.className = 'pick-input';
  input.autocomplete = 'off';
  input.spellcheck = false;
  input.setAttribute('autocapitalize', 'none');
  input.setAttribute('role', 'combobox');
  input.setAttribute('aria-autocomplete', 'list');
  input.setAttribute('aria-expanded', 'false');
  // Its name: the field's own, or its <label>'s words, goes to the box's
  // input (the hidden field keeps none).
  const name = field.getAttribute('aria-label') || field.labels?.[0]?.textContent.trim();
  if (name) input.setAttribute('aria-label', name);
  field.removeAttribute('aria-label');
  if (field.id) { input.id = field.id; field.removeAttribute('id'); }   // a click on its <label> is in the box
  const placeholder = field.placeholder;
  const hadFocus = document.activeElement === field || field.autofocus;   // the box takes it
  field.type = 'hidden';
  field.removeAttribute('list');
  const wrong = document.createElement('span');
  wrong.className = 'pick-wrong';
  wrong.setAttribute('role', 'status');   // no alert: it changes with each letter
  wrong.hidden = true;
  box.append(pills, input, wrong);
  field.after(box);
  box.addEventListener('click', e => { if (e.target === box || e.target === pills) input.focus(); });

  const list = completionListbox(input, { onPick: pick });

  function names(text) {
    return [...new Set(text.split(/[\s,]+/).map(w => w.replace(/^@/, '').toLowerCase()).filter(Boolean))];
  }

  // The field holds the chosen names; who listens to it (a Save that
  // asks first, js/admin.js) hears of each change.
  function write() {
    const value = chosen.join(', ');
    if (field.value === value) return;
    field.value = value;
    field.dispatchEvent(new Event('input', { bubbles: true }));
  }

  function draw() {
    pills.replaceChildren(...chosen.map(name => {
      const pill = document.createElement('span');
      pill.className = 'pick-pill';
      pill.dataset.name = name;
      const label = document.createElement('span');
      putHtml(label, shownName(name));
      const x = document.createElement('button');
      x.type = 'button';
      x.className = 'pick-remove';
      putHtml(x, ICONS.close);
      x.setAttribute('aria-label', 'Take out ' + name);
      x.addEventListener('click', () => { remove(name); input.focus(); });
      pill.append(label, x);
      return pill;
    }));
    input.placeholder = chosen.length ? '' : placeholder;
    input.required = required && !chosen.length;
  }

  function remove(name) {
    chosen = chosen.filter(n => n !== name);
    draw();
    write();
    offer();
  }

  function pick(name) {
    if (!chosen.includes(name)) chosen.push(name);
    input.value = '';
    mark(false);
    draw();
    write();
    offer();
  }

  const typedName = () => input.value.trim().replace(/^@/, '').toLowerCase();

  // Offers the name typed whole (chosen already too: it adds nobody), then
  // those not chosen that start with what is typed, then those that hold it;
  // all of them for nothing typed. What no name holds is said at once. For
  // one of data-pick-not's typed whole nothing: no longer one in its place.
  function offer() {
    const typed = typedName(), rank = n => n === typed ? 0 : n.startsWith(typed) ? 1 : 2;
    if (typed && !all.some(n => n.includes(typed))) mark(true);
    const shown = document.activeElement !== input || not.includes(typed) ? []
      : all.filter(n => n === typed || n.includes(typed) && !chosen.includes(n)).sort((a, b) => rank(a) - rank(b)).slice(0, 8);
    list.show(shown.map(name => ({ value: name, label: htmlNodes(shownName(name)) })), typed, () => under(box));
  }

  // Typed text that names nobody is marked, and keeps the form from going;
  // a line in the box says so, since the browser stops such a form before
  // any handler hears of it and not every phone's shows why.
  function mark(bad) {
    input.toggleAttribute('aria-invalid', bad);
    input.setCustomValidity(bad ? (groups ? 'Choose a group there is' : 'Choose a user of this wiki') : '');
    const typed = input.value.trim();
    wrong.textContent = bad ? (groups ? 'No group called ' : 'No user called ') + typed + ': choose one of the names offered.' : '';
    wrong.hidden = !bad;
  }

  // What is typed becomes a pill when it names one exactly; whether it did.
  function take() {
    const typed = typedName(), named = all.includes(typed);
    if (named) pick(typed);
    return named;
  }

  input.addEventListener('focus', offer);
  input.addEventListener('input', () => {
    mark(false);
    if (/[,\s]/.test(input.value)) {
      // A comma or space ends a name: one typed takes the one marked, as
      // Enter does; several pasted are each taken when they name one, and
      // what names nobody stays.
      const parts = input.value.split(/[,\s]+/);
      const rest = parts.pop();
      const words = parts.filter(Boolean);
      if (words.length === 1 && !rest) {
        input.value = words[0];
        offer();
        if (list.marked) pick(list.marked); else mark(true);
        return;
      }
      const bad = [];
      for (const w of words) {
        const n = w.replace(/^@/, '').toLowerCase();
        if (all.includes(n)) { if (!chosen.includes(n)) chosen.push(n); } else bad.push(w);
      }
      draw();
      write();
      input.value = [...bad, rest].filter(Boolean).join(' ');
      if (bad.length) mark(true);
    }
    offer();
  });
  // Before a dialog's own keys (capture), which must not see the list's.
  input.addEventListener('keydown', e => {
    if (list.key(e)) e.stopImmediatePropagation();
    else if (e.key === 'Enter' && input.value.trim()) {   // a name first; with none typed Enter sends the form
      e.preventDefault();
      if (!take()) mark(true);
    } else if (e.key === 'Escape' && !wrong.hidden) {   // the line goes, not the dialog
      e.preventDefault();
      e.stopImmediatePropagation();
      mark(false);
    } else if ((e.key === 'ArrowDown' || e.key === 'ArrowUp') && !list.open) {
      e.preventDefault();
      offer();
    } else if (e.key === 'Backspace' && !input.value && chosen.length) remove(chosen[chosen.length - 1]);
  }, true);
  input.addEventListener('blur', () => {
    list.hide();
    if (input.value.trim() && !take()) mark(true);
  });
  // Sent with a name still in the box (a phone's button takes no focus, so
  // the box wasn't left): one that names somebody is taken first, and what
  // is none isn't sent, and the box says why. Before the form's other
  // handlers (capture), which read the field: Tell… looks whether anybody
  // is named.
  field.form?.addEventListener('submit', e => {
    if (input.value.trim() && !take()) {
      mark(true);
      e.preventDefault();
      input.reportValidity();
    }
  }, true);

  draw();
  if (hadFocus) input.focus();
}
