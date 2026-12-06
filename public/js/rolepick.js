// ── Member lists: each entry with its role ──────────────────────────────────
// A space's member list field (data-roles on a text input: Manage… and Make
// a space on Spaces, docs/spec/users.md, Making and managing a space) is a
// row per entry: who it is, its role chosen (reads, writes, owns) and × to
// take it out; under them a box to add one, with its role. What can't be
// chosen isn't offered: everyone never owns. The field itself becomes
// hidden and holds the list as the server takes it ("@family:writes,
// bob:owns"), so the form sends what it sent before and the server judges
// it; without JavaScript it is text, the roles typed after a colon.

const ROLES = ['reads', 'writes', 'owns'];

for (const field of document.querySelectorAll('input[data-roles]')) setup(field);

// entries: the list a field's text writes, each once with its role (none
// written: writes), words parted and read as the server parts and reads
// them (at commas, spaces, tabs and line breaks alone; in any case, the
// role all after the first colon; a name written twice, as a
// list written by hand may, with the higher role); a word with a role
// Zonewiki doesn't know keeps it, for the server to refuse.
function entries(text) {
  const out = [];
  for (const word of text.split(/[ \t\n\r,]+/).filter(Boolean)) {
    const at = word.indexOf(':');
    const name = (at < 0 ? word : word.slice(0, at)).toLowerCase();
    const role = at < 0 ? 'writes' : word.slice(at + 1).toLowerCase();
    const was = out.find(e => e.who === name);
    if (!was) out.push({ who: name, role });
    else if (rank(role) > rank(was.role)) was.role = role;
  }
  return out;
}

// rank: how high a role is, one Zonewiki doesn't know above all, so it
// is kept for the server to refuse.
function rank(role) {
  return ROLES.includes(role) ? ROLES.indexOf(role) : ROLES.length;
}

// roleSelect: a choice of the roles an entry for who may have, role chosen;
// a role they may not have, or one Zonewiki doesn't know, offered too as
// it is written, so the list keeps it for the server to refuse.
function roleSelect(who, role, label) {
  const select = document.createElement('select');
  select.className = 'roles-role';
  select.setAttribute('aria-label', label);
  fill(select, who, role);
  if (select.value !== role) {
    select.append(new Option(role, role));
    select.value = role;
  }
  return select;
}

// fill: the roles who may have (everyone never owns), role chosen, or
// writes where role is one they may not have.
function fill(select, who, role) {
  const offered = ROLES.filter(r => !(r === 'owns' && who === 'everyone'));
  select.replaceChildren(...offered.map(r => new Option(r, r)));
  select.value = offered.includes(role) ? role : 'writes';
}

// makeBox: what takes the place of the field, which becomes hidden: a list for
// the rows (rows) and under it the box to add one (input), with its role
// (role) and Add (button).
function makeBox(field) {
  const box = document.createElement('div');
  box.className = 'roles';
  const rows = document.createElement('ul');
  rows.className = 'roles-rows';
  const add = document.createElement('span');
  add.className = 'roles-add';
  const input = document.createElement('input');
  input.type = 'text';
  input.className = 'roles-who';
  input.autocomplete = 'off';
  input.spellcheck = false;
  input.setAttribute('autocapitalize', 'none');
  input.placeholder = 'a user, @group, everyone or admins';
  // Its name: the field's own, or its <label>'s words, goes to the box to
  // add in; the box goes after the label, which holds the hidden field.
  input.setAttribute('aria-label', field.getAttribute('aria-label') || field.labels?.[0]?.textContent.trim() || 'Who to add');
  field.removeAttribute('aria-label');
  const role = roleSelect('', 'writes', 'Their role');
  const button = document.createElement('button');
  button.type = 'button';
  button.className = 'btn roles-add-button';
  button.textContent = 'Add';
  add.append(input, role, button);
  box.append(rows, add);
  field.type = 'hidden';
  field.removeAttribute('placeholder');
  (field.closest('label') || field).after(box);
  return { rows, input, role, button };
}

function setup(field) {
  let list = entries(field.value);
  const { rows, input, role, button } = makeBox(field);

  // The field holds the list; who listens to it hears of each change.
  function write() {
    const value = list.map(e => `${e.who}:${e.role}`).join(', ');
    if (field.value === value) return;
    field.value = value;
    field.dispatchEvent(new Event('input', { bubbles: true }));
  }

  function draw() {
    rows.replaceChildren(...list.map(entry => {
      const row = document.createElement('li');
      row.className = 'roles-row';
      row.dataset.who = entry.who;
      const name = document.createElement('span');
      name.className = 'roles-name';
      name.textContent = entry.who;
      const select = roleSelect(entry.who, entry.role, 'The role of ' + entry.who);
      select.addEventListener('change', () => { entry.role = select.value; write(); });
      const x = document.createElement('button');
      x.type = 'button';
      x.className = 'pick-remove roles-remove';
      x.textContent = '×';
      x.setAttribute('aria-label', 'Take out ' + entry.who);
      x.addEventListener('click', () => {
        list = list.filter(e => e !== entry);
        draw();
        write();
        input.focus();
      });
      row.append(name, select, x);
      return row;
    }));
  }

  // What is typed joins the list with the role chosen beside it (a role
  // typed after a colon wins); one already there takes the new role.
  function take() {
    const typed = entries(input.value);
    if (!typed.length) return false;
    const chosen = input.value.includes(':') ? null : role.value;
    for (const e of typed) {
      const r = chosen || e.role;
      const was = list.find(x => x.who === e.who);
      if (was) was.role = r;
      else list.push({ who: e.who, role: r });
    }
    input.value = '';
    fill(role, '', role.value);
    draw();
    write();
    return true;
  }

  input.addEventListener('input', () => fill(role, input.value.trim().toLowerCase(), role.value));
  input.addEventListener('keydown', e => {
    if (e.key === 'Enter' && input.value.trim()) {
      e.preventDefault();
      take();
    }
  });
  button.addEventListener('click', () => { take(); input.focus(); });
  // Typed but not added when the form goes: it goes too.
  field.form?.addEventListener('submit', () => take(), true);
  draw();
  write();
}
