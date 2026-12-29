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
    // b's change lands, then a's save is merged with it, its answer lost;
    // a types on next to its lost line. The next save names the text
    // before both and is refused; the page holds a's lost text merged with
    // b's apart from it: taken as that save's merged answer (b's line over
    // a's typing), the save goes again from its hash, no banner.
    name: 'a-lost-save-merged-with-another-change-is-no-clash-with-itself',
    editors: 2,
    lines: 6,
    steps: [
      { op: 'type', who: 'b', line: 'L1', token: 'b1' },
      { op: 'type', who: 'a', line: 'L3', token: 'a1' },
      { op: 'advance', ms: 2000 },
      { op: 'deliver', who: 'b' },
      { op: 'release', who: 'b' },
      { op: 'lose-answer', who: 'a' },
      { op: 'release', who: 'a' },
      { op: 'type', who: 'a', line: 'L3', token: 'a2' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
    ],
    expect: { banners: 0 },
  },
  {
    // a adds a line at the page's end; its save is written, its answer
    // lost. a adds another line above it and types into the first: the
    // retry, from the old hash, would merge cleanly and put a's first
    // line in twice (both sides added at one place). It asks first what
    // the page holds, takes its lost save, and saves from its hash.
    name: 'a-save-after-a-lost-answer-asks-first-and-adds-no-line-twice',
    editors: 2,
    lines: 6,
    steps: [
      { op: 'newline', who: 'a', after: 'L6', id: 'a.L1', token: 'a1' },
      { op: 'advance', ms: 2000 },
      { op: 'lose-answer', who: 'a' },
      { op: 'release', who: 'a' },
      { op: 'newline', who: 'a', after: 'L6', id: 'a.L2', token: 'a2' },
      { op: 'type', who: 'a', line: 'a.L1', token: 'a3' },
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
    // it saved; b's change comes with a's next poll: nothing goes into the
    // field under the open composition; the poll after it ends takes it.
    name: 'nothing-is-taken-while-a-composition-is-open',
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
  {
    // Done saves the text and leaves; the other takes it.
    name: 'done-saves-and-leaves',
    editors: 2,
    lines: 8,
    steps: [
      { op: 'type', who: 'a', line: 'L2', token: 'a1' },
      { op: 'done', who: 'a' },
      { op: 'flush' },
      { op: 'type', who: 'b', line: 'L7', token: 'b1' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
      { op: 'poll', who: 'b' },
      { op: 'flush' },
    ],
    expect: { banners: 0 },
  },
  {
    // Leaving the page right after typing: the save on leaving writes it.
    name: 'leaving-saves-the-text',
    editors: 2,
    lines: 8,
    steps: [
      { op: 'type', who: 'a', line: 'L2', token: 'a1' },
      { op: 'leave', who: 'a' },
      { op: 'flush' },
      { op: 'poll', who: 'b' },
      { op: 'flush' },
    ],
    expect: { banners: 0 },
  },
  {
    // a's save on leaving clashes with b's: kept as a's left draft, offered
    // with the banner on a's next visit; a picks Reload theirs (a's text set aside in the history).
    name: 'a-left-draft-offered-then-reload-theirs',
    editors: 2,
    lines: 8,
    steps: [
      { op: 'type', who: 'a', line: 'L3', token: 'a1' },
      { op: 'type', who: 'b', line: 'L3', token: 'b1' },
      { op: 'advance', ms: 2000 },
      { op: 'deliver', who: 'b' },
      { op: 'release', who: 'b' },
      { op: 'leave', who: 'a' },
      { op: 'flush' },
      { op: 'visit', who: 'a' },
      { op: 'flush' },
      { op: 'choose', who: 'a', which: 'theirs' },
      { op: 'flush' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
    ],
    expect: { banners: 0 },
  },
  {
    // a's left draft offered with the banner; a presses Done under it:
    // nothing sent, the draft kept (before: Done's save dropped it unseen).
    name: 'a-left-draft-offered-then-done',
    editors: 2,
    lines: 8,
    steps: [
      { op: 'type', who: 'a', line: 'L3', token: 'a1' },
      { op: 'type', who: 'b', line: 'L3', token: 'b1' },
      { op: 'advance', ms: 2000 },
      { op: 'deliver', who: 'b' },
      { op: 'release', who: 'b' },
      { op: 'leave', who: 'a' },
      { op: 'flush' },
      { op: 'visit', who: 'a' },
      { op: 'flush' },
      { op: 'done', who: 'a' },
      { op: 'flush' },
    ],
    expect: { banners: 1 },
  },
  {
    // a's save on leaving clashes with b's: kept as a's left draft, offered
    // with the banner on a's next visit; a picks Keep mine (b's line in the history).
    name: 'a-left-draft-offered-then-keep-mine',
    editors: 2,
    lines: 8,
    steps: [
      { op: 'type', who: 'a', line: 'L3', token: 'a1' },
      { op: 'type', who: 'b', line: 'L3', token: 'b1' },
      { op: 'advance', ms: 2000 },
      { op: 'deliver', who: 'b' },
      { op: 'release', who: 'b' },
      { op: 'leave', who: 'a' },
      { op: 'flush' },
      { op: 'visit', who: 'a' },
      { op: 'flush' },
      { op: 'choose', who: 'a', which: 'mine' },
      { op: 'flush' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
    ],
    expect: { banners: 0 },
  },
  {
    // a's save on leaving clashes with b's: kept as a's left draft, offered
    // with the banner on a's next visit; a picks Merge by hand, keeping both.
    name: 'a-left-draft-offered-then-merge-by-hand',
    editors: 2,
    lines: 8,
    steps: [
      { op: 'type', who: 'a', line: 'L3', token: 'a1' },
      { op: 'type', who: 'b', line: 'L3', token: 'b1' },
      { op: 'advance', ms: 2000 },
      { op: 'deliver', who: 'b' },
      { op: 'release', who: 'b' },
      { op: 'leave', who: 'a' },
      { op: 'flush' },
      { op: 'visit', who: 'a' },
      { op: 'flush' },
      { op: 'choose', who: 'a', which: 'hand' },
      { op: 'flush' },
      { op: 'flush' },
      { op: 'resolve', who: 'a' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
    ],
    expect: { banners: 0 },
  },
  {
    // Both changed L3, b's save is refused: the banner; b picks Reload theirs.
    name: 'a-clash-then-reload-theirs',
    editors: 2,
    lines: 8,
    steps: [
      { op: 'type', who: 'a', line: 'L3', token: 'a1' },
      { op: 'type', who: 'b', line: 'L3', token: 'b1' },
      { op: 'advance', ms: 2000 },
      { op: 'deliver', who: 'a' },
      { op: 'deliver', who: 'b' },
      { op: 'release', who: 'a' },
      { op: 'release', who: 'b' },
      { op: 'choose', who: 'b', which: 'theirs' },
      { op: 'flush' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
    ],
    expect: { banners: 0 },
  },
  {
    // Both changed L3, b's save is refused: the banner; b picks Keep mine.
    name: 'a-clash-then-keep-mine',
    editors: 2,
    lines: 8,
    steps: [
      { op: 'type', who: 'a', line: 'L3', token: 'a1' },
      { op: 'type', who: 'b', line: 'L3', token: 'b1' },
      { op: 'advance', ms: 2000 },
      { op: 'deliver', who: 'a' },
      { op: 'deliver', who: 'b' },
      { op: 'release', who: 'a' },
      { op: 'release', who: 'b' },
      { op: 'choose', who: 'b', which: 'mine' },
      { op: 'flush' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
    ],
    expect: { banners: 0 },
  },
  {
    // Both changed L3, b's save is refused: the banner; b picks Keep mine
    // and types on in the same line at once; the save goes before any
    // poll: from Keep mine's hash, so no banner.
    name: 'keep-mine-type-at-once-save-before-a-poll',
    editors: 2,
    lines: 8,
    steps: [
      { op: 'type', who: 'a', line: 'L3', token: 'a1' },
      { op: 'type', who: 'b', line: 'L3', token: 'b1' },
      { op: 'advance', ms: 2000 },
      { op: 'deliver', who: 'a' },
      { op: 'deliver', who: 'b' },
      { op: 'release', who: 'a' },
      { op: 'release', who: 'b' },
      { op: 'choose', who: 'b', which: 'mine' },
      { op: 'flush' },
      { op: 'type', who: 'b', line: 'L3', token: 'b2' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
    ],
    expect: { banners: 0 },
  },
  {
    // Both changed L3, b's save is refused: the banner; b picks Merge by hand.
    name: 'a-clash-then-merge-by-hand',
    editors: 2,
    lines: 8,
    steps: [
      { op: 'type', who: 'a', line: 'L3', token: 'a1' },
      { op: 'type', who: 'b', line: 'L3', token: 'b1' },
      { op: 'advance', ms: 2000 },
      { op: 'deliver', who: 'a' },
      { op: 'deliver', who: 'b' },
      { op: 'release', who: 'a' },
      { op: 'release', who: 'b' },
      { op: 'choose', who: 'b', which: 'hand' },
      { op: 'flush' },
      { op: 'flush' },
      { op: 'resolve', who: 'b' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
    ],
    expect: { banners: 0 },
  },
  {
    // Done refused as a conflict: the banner, from Done; Keep mine saves and
    // posts the form natively.
    name: 'done-refused-then-keep-mine',
    editors: 2,
    lines: 8,
    steps: [
      { op: 'type', who: 'b', line: 'L3', token: 'b1' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
      { op: 'type', who: 'a', line: 'L3', token: 'a1' },
      { op: 'done', who: 'a' },
      { op: 'flush' },
      { op: 'choose', who: 'a', which: 'mine' },
      { op: 'flush' },
    ],
    expect: { banners: 0 },
  },
  {
    // A section's editor and the whole page's, typing in different sections.
    name: 'a-section-and-the-whole-page',
    editors: 2,
    lines: 9,
    sections: [2, null],
    steps: [
      { op: 'type', who: 'a', line: 'L5', token: 'a1' },
      { op: 'type', who: 'b', line: 'L1', token: 'b1' },
      { op: 'type', who: 'b', line: 'L8', token: 'b2' },
      { op: 'advance', ms: 2000 },
      { op: 'deliver', who: 'b' },
      { op: 'deliver', who: 'a' },
      { op: 'release', who: 'b' },
      { op: 'release', who: 'a' },
      { op: 'poll', who: 'a' },
      { op: 'poll', who: 'b' },
      { op: 'flush' },
    ],
    expect: { banners: 0 },
  },
  {
    // Two sections' editors, crossed saves, then both leave and come back.
    name: 'two-sections',
    editors: 2,
    lines: 9,
    sections: [1, 3],
    steps: [
      { op: 'type', who: 'a', line: 'L1', token: 'a1' },
      { op: 'type', who: 'b', line: 'L8', token: 'b1' },
      { op: 'advance', ms: 2000 },
      { op: 'deliver', who: 'a' },
      { op: 'deliver', who: 'b' },
      { op: 'release', who: 'b' },
      { op: 'release', who: 'a' },
      { op: 'type', who: 'a', line: 'L2', token: 'a2' },
      { op: 'leave', who: 'a' },
      { op: 'flush' },
      { op: 'visit', who: 'a' },
      { op: 'poll', who: 'b' },
      { op: 'flush' },
    ],
    expect: { banners: 0 },
  },
  {
    // a's auto-save reaches the server, its answer still on the way, and a
    // leaves: the save on leaving names the text before it, and must not
    // clash with a's own save (no left draft in conflict with itself).
    name: 'leaving-while-its-save-is-answered-is-no-clash-with-itself',
    fails: { rule: 5, who: 'a' },
    editors: 2,
    lines: 8,
    steps: [
      { op: 'type', who: 'a', line: 'L3', token: 'a1' },
      { op: 'advance', ms: 2000 },
      { op: 'deliver', who: 'a' },
      { op: 'type', who: 'a', line: 'L3', token: 'a2' },
      { op: 'leave', who: 'a' },
      { op: 'flush' },
      { op: 'visit', who: 'a' },
      { op: 'flush' },
    ],
    expect: { banners: 0 },
  },
  {
    // Done refused as a conflict while a poll waits in the queue: what
    // clashed is asked with the hash the editor holds then.
    name: 'done-refused-with-a-poll-queued-asks-with-the-hash-held',
    editors: 2,
    lines: 8,
    steps: [
      { op: 'type', who: 'a', line: 'L1', token: 'a1' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
      { op: 'type', who: 'b', line: 'L3', token: 'b1' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
      { op: 'type', who: 'a', line: 'L3', token: 'a2' },
      { op: 'done', who: 'a' },
      { op: 'poll', who: 'a' },
      { op: 'flush' },
    ],
    expect: { banners: 1 },
  },
  {
    // a's session ends, a types and presses Done: the post follows to the
    // login page, not saved, the text stays. a signs in again and pauses:
    // the auto-save's retry saves the text.
    name: 'done-after-the-session-ended-is-saved-after-signing-in',
    editors: 2,
    lines: 8,
    steps: [
      { op: 'logout', who: 'a' },
      { op: 'type', who: 'a', line: 'L2', token: 'a1' },
      { op: 'done', who: 'a' },
      { op: 'flush' },
      { op: 'login', who: 'a' },
      { op: 'advance', ms: 60000 },
    ],
    expect: { banners: 0 },
  },
  {
    // a edits section 2; b puts a word into its heading and saves; a's save
    // is merged, a's next poll and its save on leaving find the section.
    name: 'a-section-whose-heading-changed',
    fails: { rule: 5, who: 'a' },
    editors: 2,
    lines: 9,
    sections: [2, null],
    steps: [
      { op: 'type', who: 'b', line: 'S2', token: 'b1' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
      { op: 'type', who: 'a', line: 'L5', token: 'a1' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
      { op: 'poll', who: 'a' },
      { op: 'flush' },
      { op: 'type', who: 'a', line: 'L6', token: 'a2' },
      { op: 'leave', who: 'a' },
      { op: 'flush' },
    ],
    expect: { banners: 0 },
  },
  {
    // Done's request fails (the network), twice: the page keeps a's text
    // since the last save, Not saved, and the auto-save's retry saves it.
    name: 'done-whose-request-fails-keeps-the-text',
    editors: 2,
    lines: 8,
    steps: [
      { op: 'type', who: 'a', line: 'L2', token: 'a1' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
      { op: 'type', who: 'a', line: 'L2', token: 'a2' },
      { op: 'done', who: 'a' },
      { op: 'lose-request', who: 'a' },
      { op: 'lose-request', who: 'a' },
      { op: 'flush' },
    ],
    expect: { banners: 0 },
  },
  {
    // Done's request never answers; a leaves the page: the save on leaving
    // must still go.
    name: 'a-done-that-never-answers-lets-the-leaving-save-go',
    fails: { rule: 1, who: 'a' },
    editors: 2,
    lines: 8,
    steps: [
      { op: 'type', who: 'a', line: 'L2', token: 'a1' },
      { op: 'done', who: 'a' },
      { op: 'leave', who: 'a' },
      { op: 'flush' },
    ],
    expect: { banners: 0 },
  },
  {
    // a presses Done and types on before it is answered: the field is
    // read-only while Done's post is out, so nothing typed is lost with
    // the page.
    name: 'typing-after-done-before-it-answers-is-kept',
    editors: 2,
    lines: 8,
    steps: [
      { op: 'type', who: 'a', line: 'L2', token: 'a1' },
      { op: 'done', who: 'a' },
      { op: 'type', who: 'a', line: 'L4', token: 'a2' },
      { op: 'flush' },
    ],
    expect: { banners: 0 },
  },
  {
    // a's save on leaving fails (a 500): the tab is closed, the text lost
    // with it. A page back from the back/forward cache would try it again
    // (its timers run on); a closed tab can't, and the server never got
    // the text: only a copy kept in the browser could keep it.
    name: 'a-leaving-save-that-fails-is-kept',
    fails: { rule: 1, who: 'a' },
    editors: 2,
    lines: 8,
    steps: [
      { op: 'type', who: 'a', line: 'L2', token: 'a1' },
      { op: 'leave', who: 'a' },
      { op: 'fail', who: 'a', ghost: true },
      { op: 'flush' },
    ],
    expect: { banners: 0 },
  },
  {
    // A left draft's banner is up on a's visit; b changes another line:
    // nothing is taken into a's field under the banner.
    name: 'nothing-is-taken-under-a-left-drafts-banner',
    editors: 2,
    lines: 8,
    steps: [
      { op: 'type', who: 'a', line: 'L3', token: 'a1' },
      { op: 'type', who: 'b', line: 'L3', token: 'b1' },
      { op: 'advance', ms: 2000 },
      { op: 'deliver', who: 'b' },
      { op: 'release', who: 'b' },
      { op: 'leave', who: 'a' },
      { op: 'flush' },
      { op: 'visit', who: 'a' },
      { op: 'flush' },
      { op: 'type', who: 'b', line: 'L7', token: 'b2' },
      { op: 'advance', ms: 2000 },
      { op: 'flush' },
      { op: 'use', who: 'a' },
      { op: 'poll', who: 'a' },
      { op: 'flush' },
    ],
    expect: { banners: 1 },
  },
];
