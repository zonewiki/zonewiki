// Named orders of the simulation of several editors (tests/sim/driver.mjs),
// each run by tests/test_editsim.py: {name, editors, lines, steps, expect,
// fails}. lines: the page's lines at the start (L1 … Ln); steps: as the
// driver runs them; expect: how many editors end with the banner up, no
// rule failing. A failure the random orders find is kept here under a
// name, as its failure line prints its steps. fails: for a fault of the
// editor not fixed yet (test_editsim.py's KNOWN, by the case's name), the
// rule and editor it fails on now, and nothing else; once fixed, the
// case passes and its KNOWN line goes.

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
    expect: { banners: 0 },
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
    expect: { banners: 0 },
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
    expect: { banners: 1 },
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
    expect: { banners: 0 },
  },
  {
    // a's save is answered 500, then a pauses. Nothing tries it again:
    // a's dot stays on and its line never reaches the page (rule 2).
    name: 'a-failed-save-is-tried-again',
    fails: { rule: 2, who: 'a' },
    editors: 2,
    lines: 6,
    steps: [
      { op: 'type', who: 'a', line: 'L2', token: 'a1' },
      { op: 'advance', ms: 2000 },
      { op: 'fail', who: 'a' },
      { op: 'release', who: 'a' },
      { op: 'advance', ms: 60000 },
    ],
    expect: { banners: 0 },
  },
  {
    // a's session ends (signed out in another tab), a types; the save
    // follows the redirect to the login page, which isn't the save API's
    // answer: not saved, the dot stays. a signs in again and pauses: the
    // save isn't tried again, a never reaches the page (rule 2).
    name: 'a-save-after-the-session-ended-is-tried-again',
    fails: { rule: 2, who: 'a' },
    editors: 2,
    lines: 6,
    steps: [
      { op: 'logout', who: 'a' },
      { op: 'type', who: 'a', line: 'L2', token: 'a1' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
      { op: 'login', who: 'a' },
      { op: 'advance', ms: 60000 },
    ],
    expect: { banners: 0 },
  },
  {
    // a's poll is sent and its answer never comes (held); a types and
    // 60 s pass: the save waits behind the poll in the queue, none is sent.
    name: 'a-hung-poll-holds-no-save-back',
    fails: { rule: 'saves', who: 'a' },
    editors: 2,
    lines: 6,
    steps: [
      { op: 'poll', who: 'a' },
      { op: 'deliver', who: 'a' },
      { op: 'type', who: 'a', line: 'L2', token: 'a1' },
      { op: 'advance', ms: 60000 },
      { op: 'expect-save', who: 'a' },
    ],
    expect: { banners: 0 },
  },
  {
    // b saves; a's save, crossed with b's, is merged, and a types on
    // before the answer comes, next to b's line: the field is left alone
    // (right), but the note "merged with bob's changes" shows over a
    // field without them.
    name: 'no-merged-note-while-typing-on',
    fails: { rule: 'note', who: 'a' },
    editors: 2,
    lines: 8,
    steps: [
      { op: 'type', who: 'a', line: 'L1', token: 'a1' },
      { op: 'type', who: 'b', line: 'L7', token: 'b1' },
      { op: 'advance', ms: 2000 },
      { op: 'deliver', who: 'b' },
      { op: 'release', who: 'b' },
      { op: 'deliver', who: 'a' },
      { op: 'type', who: 'a', line: 'L8', token: 'a2' },
      { op: 'release', who: 'a' },
    ],
    expect: { banners: 0 },
  },
  {
    // Both put a line in after L3, saves crossed: no clash (rule 5), the
    // second is merged, bob's line first, then alice's.
    name: 'both-add-at-one-place-merge',
    editors: 2,
    lines: 6,
    steps: [
      { op: 'newline', who: 'a', after: 'L3', id: 'a.L1', token: 'a1' },
      { op: 'newline', who: 'b', after: 'L3', id: 'b.L1', token: 'b1' },
      { op: 'advance', ms: 2000 },
      { op: 'deliver', who: 'b' },
      { op: 'deliver', who: 'a' },
      { op: 'release', who: 'b' },
      { op: 'release', who: 'a' },
    ],
    expect: { banners: 0 },
  },
  {
    // The assistant and the hand change lines while both type elsewhere:
    // every save merged, everyone on the page.
    name: 'assistant-and-hand-write-meanwhile',
    editors: 2,
    lines: 9,
    steps: [
      { op: 'type', who: 'a', line: 'L1', token: 'a1' },
      { op: 'assistant', line: 'L5', token: 'm1' },
      { op: 'type', who: 'b', line: 'L9', token: 'b1' },
      { op: 'hand', line: 'L3', token: 'h1' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
    ],
    expect: { banners: 0 },
  },
  {
    // a's save reaches the server, its answer is lost; a types on next to
    // it. The next save names the text before the lost one, and is
    // refused as a clash with a's own lost save (rule 5).
    name: 'a-save-whose-answer-was-lost-is-no-clash-with-itself',
    fails: { rule: 5, who: 'a' },
    editors: 2,
    lines: 6,
    steps: [
      { op: 'type', who: 'a', line: 'L3', token: 'a1' },
      { op: 'advance', ms: 2000 },
      { op: 'lose-answer', who: 'a' },
      { op: 'release', who: 'a' },
      { op: 'type', who: 'a', line: 'L3', token: 'a2' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
    ],
    expect: { banners: 0 },
  },
  {
    // a's composition stays open (an input method's candidates), the
    // text composed so far goes out with the auto-save, so a holds what
    // it saved; b's change comes with a's next poll and is put into the
    // field under the open composition.
    name: 'nothing-is-taken-while-a-composition-is-open',
    fails: { rule: 'take', who: 'a' },
    editors: 2,
    lines: 8,
    steps: [
      { op: 'compose', who: 'a', ms: 7000 },
      { op: 'type', who: 'a', line: 'L1', token: 'a1' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
      { op: 'type', who: 'b', line: 'L7', token: 'b1' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
      { op: 'poll', who: 'a' },
      { op: 'flush' },
    ],
    expect: { banners: 0 },
  },
  {
    // a types in an open composition when b's change comes with a poll:
    // the field is left alone; once it ends, everyone meets on the page.
    name: 'typing-in-a-composition-takes-after-it-ends',
    editors: 2,
    lines: 8,
    steps: [
      { op: 'type', who: 'b', line: 'L7', token: 'b1' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
      { op: 'compose', who: 'a', ms: 2000 },
      { op: 'type', who: 'a', line: 'L1', token: 'a1' },
      { op: 'poll', who: 'a' },
      { op: 'flush' },
      { op: 'expect-text', who: 'a', lacks: 'b1' },
    ],
    expect: { banners: 0 },
  },
];
