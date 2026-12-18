// Named orders of the simulation of several editors (tests/sim/driver.mjs),
// each run by tests/test_editsim.py: {name, editors, lines, steps, expect}.
// lines: the page's lines at the start (L1 … Ln); steps: as the driver
// runs them; expect: the rule that fails (null: none) and how many
// editors end with the banner up. A failure the random orders find is
// kept here under a name, as its failure line prints its steps; a known
// fault not yet fixed is marked as an expected failure in the test file.

export const cases = [
  {
    // Both type, both saves leave before either is answered: the second
    // is merged on the server, and its editor takes the merged text.
    name: 'apart-lines-crossed-saves',
    editors: 2,
    lines: 8,
    steps: [
      { op: 'type', who: 'a', line: 'L1', token: 'a1' },
      { op: 'type', who: 'b', line: 'L7', token: 'b1' },
      { op: 'advance', ms: 2000 },
      { op: 'deliver', who: 'a' },
      { op: 'deliver', who: 'b' },
      { op: 'release', who: 'b' },
      { op: 'release', who: 'a' },
    ],
    expect: { rule: null, banners: 0 },
  },
  {
    // An editor with nothing typed takes the other's saved change at its
    // next poll.
    name: 'idle-editor-takes-a-saved-change',
    editors: 2,
    lines: 6,
    steps: [
      { op: 'type', who: 'a', line: 'L2', token: 'a1' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
      { op: 'poll', who: 'b' },
      { op: 'flush' },
    ],
    expect: { rule: null, banners: 0 },
  },
  {
    // Both type on the same line, the saves crossed: the second is a real
    // clash, its editor gets the banner; the other holds the page.
    name: 'same-line-crossed-saves-banner',
    editors: 2,
    lines: 6,
    steps: [
      { op: 'type', who: 'a', line: 'L3', token: 'a1' },
      { op: 'type', who: 'b', line: 'L3', token: 'b1' },
      { op: 'advance', ms: 2000 },
      { op: 'deliver', who: 'a' },
      { op: 'deliver', who: 'b' },
      { op: 'release', who: 'a' },
      { op: 'release', who: 'b' },
    ],
    expect: { rule: null, banners: 1 },
  },
  {
    // Three editors, a hidden tab and one without the focus: all end on
    // the page once everyone pauses.
    name: 'three-editors-hidden-and-blurred',
    editors: 3,
    lines: 9,
    steps: [
      { op: 'hide', who: 'c' },
      { op: 'blur', who: 'b' },
      { op: 'type', who: 'a', line: 'L1', token: 'a1' },
      { op: 'newline', who: 'a', after: 'L2', id: 'a.L1', token: 'a2' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
      { op: 'poll', who: 'b' },
      { op: 'flush' },
      { op: 'focus', who: 'b' },
      { op: 'type', who: 'b', line: 'L5', token: 'b1' },
      { op: 'show', who: 'c', bfcache: true },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
    ],
    expect: { rule: null, banners: 0 },
  },
];
