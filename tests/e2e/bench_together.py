"""How editing one page together feels, as numbers (docs/spec/testing.md,
Two people on one page): alice and bob, each in their own browser context,
type scripted phrases into one page at a person's pace, on the markdown and
on the visual editor, with every timer as the editor has it (a save 2 s
after the last key, a question every 5 s) and no route stubbed.

Not part of the suites (its name is no test module's): run it with

    ./run.sh bench-together

It prints a table (session x editor x measure), writes it as JSON where
ZONE_BENCH_TOGETHER_JSON says, and fails where a measure is over its
budget (BUDGETS). Lost or doubled text has a budget of 0 everywhere; the
others record what was measured when they were set, with room, so a
regression fails: they are today's state, not a goal. ZONE_BENCH_SLACK
multiplies the budgets of times.

What a run does, per session and editor: each person's keys come from a
fixed seed, one by one, 0.12 to 0.28 s apart (about 5 a second), 1 to 3 s
between phrases, for about 45 s; each phrase ends in a token of its own
(qqa03: alice's third). One process drives both browsers, so between keys
it looks at both editors (about every 0.1 s) and acts as a person would:
the conflict banner is answered with Merge by hand (Keep mine where that
isn't offered), the markers replaced by both sides' text, and typing goes on
where it was. At the end both pause, moving the pointer as one who reads
does, for at least 10 s and until each token was seen or 30 s passed.
"""

import difflib
import json
import os
import random
import re
import statistics
import time
from dataclasses import dataclass, field

import pytest

from editor_driver import page_editor
from tests import settings

# A session takes about a minute and a half (its typing, the last pause,
# signing in): more than conftest's limit for one test.
TEST_TIMEOUT = 300

SLACK = float(os.environ.get("ZONE_BENCH_SLACK", "1"))
SEED = int(os.environ.get("ZONE_BENCH_SEED", "6"))
LENGTH = 45          # seconds of typing a person
SEEN_WITHIN = 30     # a phrase not seen by then is lost to view
LAST_PAUSE = 10      # both pause this long at least before the end's check
SHIFT_PX = 2         # a take that moves the caret's line more is a view shift

WORDS = ("plan budget room team notes draft review check order list table chart owner date week "
         "report paper idea goal task stage step price cost risk time slot topic answer number "
         "client offer source branch window screen sample result change point").split()

ENTRIES = "".join(f"Entry {i:02d} was written earlier in the week.\n\n" for i in range(1, 51))

# Each session: the page, and per person where the caret starts (after the
# first occurrence of a text), what opens each phrase ("\n" is Enter), its
# words, what ends it, and the keys before its first phrase.
SESSIONS = {
    "meeting-notes": {
        "page": "# Weekly meeting\n\n## Notes\n\n- Budget is on track\n- Room booked for Friday\n\n"
                "## Next time\n\nReview the plan.\n",
        "alice": dict(at="Room booked for Friday", lead="\n", end=""),
        "bob": dict(at="Room booked for Friday", lead="\n", end=""),
    },
    "own-sections": {
        "page": "# Project\n\n## Design\n\nThe design so far.\n\n## Testing\n\nThe tests so far.\n\n"
                "## Later\n\nNothing yet.\n",
        "alice": dict(at="The design so far.", lead="\n", end="."),
        "bob": dict(at="The tests so far.", lead="\n", end="."),
    },
    "touching-lines": {
        "page": "# Guide\n\n## Setup\n\nInstall the tools and open the folder.\n\n## Use\n\nRun it.\n",
        "alice": dict(at="open the folder.", lead="\n", end="."),
        # Bob selects the paragraph's line and types a new one over it, then adds to it.
        "bob": dict(at="open the folder.", lead=" ", end=".", first=["Shift+Home"]),
    },
    "top-and-bottom": {
        "page": "# Log\n\n" + ENTRIES,
        "alice": dict(at="Entry 50 was written earlier in the week.", lead="\n", end="."),
        "bob": dict(at="Entry 01 was written earlier in the week.", lead="\n", end="."),
    },
    "same-paragraph": {
        "page": "# Plan\n\n## Summary\n\nThe first sentence starts here. The middle sentence sits here. "
                "The last sentence ends here.\n\n## More\n\nOther text.\n",
        "alice": dict(at="starts here.", lead=" ", end="."),
        "bob": dict(at="ends here.", lead=" ", end="."),
    },
}

# Budgets, per session and editor: the most a measure may reach. Lost or
# doubled text: 0, always. The others are today's state, not a goal: what
# three runs measured at most, counts plus 2 (text gone plus 1), times and
# the largest shift half as much again; times (s) are multiplied by
# ZONE_BENCH_SLACK. The numbers came out the same to a tenth of a second on
# an idle machine and on one with a load of 60, as the timers set them.
BUDGETS = {
    # measured at most (three runs, 2026-12-18): clashes 3, see_median_s 14.2, see_max_s 27.4, lost_to_view 5, caret_jumps 0, view_shifts 0, max_shift_px 0, typed_text_gone 1 (a run under load)
    ("meeting-notes", "markdown"): {"clashes": 5, "see_median_s": 22, "see_max_s": 42, "lost_to_view": 7, "caret_jumps": 2, "view_shifts": 2, "max_shift_px": 10},
    # measured at most (three runs, 2026-12-18): clashes 0, see_median_s 9.4, see_max_s 23.6, lost_to_view 0, caret_jumps 0, view_shifts 4, max_shift_px 46, typed_text_gone 0
    ("own-sections", "markdown"): {"clashes": 2, "see_median_s": 15, "see_max_s": 36, "lost_to_view": 2, "caret_jumps": 2, "view_shifts": 6, "max_shift_px": 69},
    # measured at most (three runs, 2026-12-18): clashes 4, see_median_s 11.2, see_max_s 29.5, lost_to_view 2, caret_jumps 0, view_shifts 0, max_shift_px 0, typed_text_gone 0
    ("touching-lines", "markdown"): {"clashes": 6, "see_median_s": 17, "see_max_s": 45, "lost_to_view": 4, "caret_jumps": 2, "view_shifts": 2, "max_shift_px": 10},
    # measured at most (three runs, 2026-12-18): clashes 0, see_median_s 14.8, see_max_s 25.3, lost_to_view 0, caret_jumps 0, view_shifts 0, max_shift_px 0, typed_text_gone 0
    ("top-and-bottom", "markdown"): {"clashes": 2, "see_median_s": 23, "see_max_s": 38, "lost_to_view": 2, "caret_jumps": 2, "view_shifts": 2, "max_shift_px": 10},
    # measured at most (three runs, 2026-12-18): clashes 3, see_median_s 9.7, see_max_s 23.6, lost_to_view 2, caret_jumps 0, view_shifts 1, max_shift_px 23, typed_text_gone 0
    ("same-paragraph", "markdown"): {"clashes": 5, "see_median_s": 15, "see_max_s": 36, "lost_to_view": 4, "caret_jumps": 2, "view_shifts": 3, "max_shift_px": 35},
    # measured at most (three runs, 2026-12-18): clashes 3, see_median_s 13.0, see_max_s 27.1, lost_to_view 4, caret_jumps 0, view_shifts 1, max_shift_px 240, typed_text_gone 0
    ("meeting-notes", "visual"): {"clashes": 5, "see_median_s": 20, "see_max_s": 41, "lost_to_view": 6, "caret_jumps": 2, "view_shifts": 3, "max_shift_px": 360},
    # measured at most (three runs, 2026-12-18): clashes 0, see_median_s 10.9, see_max_s 23.6, lost_to_view 1, caret_jumps 0, view_shifts 3, max_shift_px 158, typed_text_gone 0
    ("own-sections", "visual"): {"clashes": 2, "see_median_s": 17, "see_max_s": 36, "lost_to_view": 3, "caret_jumps": 2, "view_shifts": 5, "max_shift_px": 237},
    # measured at most (three runs, 2026-12-18): clashes 0, see_median_s 10.9, see_max_s 25.1, lost_to_view 0, caret_jumps 0, view_shifts 1, max_shift_px 26, typed_text_gone 0
    ("touching-lines", "visual"): {"clashes": 2, "see_median_s": 17, "see_max_s": 38, "lost_to_view": 2, "caret_jumps": 2, "view_shifts": 3, "max_shift_px": 39},
    # measured at most (three runs, 2026-12-18): clashes 0, see_median_s 14.9, see_max_s 25.4, lost_to_view 0, caret_jumps 0, view_shifts 0, max_shift_px 0, typed_text_gone 0
    ("top-and-bottom", "visual"): {"clashes": 2, "see_median_s": 23, "see_max_s": 39, "lost_to_view": 2, "caret_jumps": 2, "view_shifts": 2, "max_shift_px": 10},
    # measured at most (three runs, 2026-12-18): clashes 3, see_median_s 9.7, see_max_s 23.3, lost_to_view 2, caret_jumps 0, view_shifts 1, max_shift_px 23, typed_text_gone 0
    ("same-paragraph", "visual"): {"clashes": 5, "see_median_s": 15, "see_max_s": 35, "lost_to_view": 4, "caret_jumps": 2, "view_shifts": 3, "max_shift_px": 35},
}


@dataclass
class Key:
    t: float          # seconds after the start, as scripted
    key: str          # one character, "\n" (Enter) or a key's name
    token: str        # the phrase's token
    last: bool        # the phrase's last key
    phrase: str       # the phrase's text: its words, its token, its end
    typed: int        # how much of it is typed after this key (0: a key before it)


@dataclass
class Person:
    name: str
    pg: object
    field: object
    keys: list
    start: str                    # the text the caret starts after
    end: str                      # what ends each phrase after its token
    lead: str                     # what opens each phrase before its words
    i: int = 0
    delay: float = 0.0            # how far an answered banner put the script back
    after_key: object = None      # the caret's spot after the last key
    seen_text: str = None         # the text and the caret line's y when last looked
    seen_top: float = None
    last_key_at: float = 0.0
    clashes: int = 0
    kept_mine: int = 0
    jumps: int = 0
    takes: int = 0
    shifts: int = 0
    max_shift: float = 0.0
    lag: list = field(default_factory=list)
    log: list = field(default_factory=list)


def script(rng, who, spec, start):
    """A person's keys: phrases until LENGTH, each ending in its token."""
    keys, t, n = [], start, 0
    first = list(spec.get("first", []))
    while t < LENGTH:
        n += 1
        token = f"qq{who[0]}{n:02d}"
        words = " ".join(rng.choice(WORDS) for _ in range(rng.randint(3, 6)))
        if spec["end"]:
            words = words[0].upper() + words[1:]
        body = f"{words} {token}{spec['end']}"
        phrase = first + list((spec["lead"] if not first else "") + body)
        first = []
        off = len(phrase) - len(body)
        for j, k in enumerate(phrase):
            t += rng.uniform(0.12, 0.28)
            keys.append(Key(t, k, token, j == len(phrase) - 1, body, max(0, j - off + 1)))
        t += rng.uniform(1, 3)
    return keys


def has(token, text):
    return re.search(rf"\b{token}\b", text) is not None


def count_whole(phrase, text):
    """How often text holds phrase as it was typed, not part of a longer word."""
    return len(re.findall(rf"(?<!\w){re.escape(phrase)}(?!\w)", text))


MARKERS = re.compile(r"^<<<<<<< [^\n]*\n(.*?)^=======\n(.*?)^>>>>>>> [^\n]*\n?", re.M | re.S)


def both_sides(ours, theirs):
    """What a person makes of a clash: both sides' lines, theirs first; a
    line both changed (two versions of one paragraph) as one line with the
    sentences of both, so no phrase is cut in two."""
    a, b = theirs.splitlines(keepends=True), ours.splitlines(keepends=True)
    out = []
    for op, a1, a2, b1, b2 in difflib.SequenceMatcher(None, a, b, autojunk=False).get_opcodes():
        block = a[a1:a2]
        for line in (b[b1:b2] if op != "equal" else []):
            alike = [j for j, have in enumerate(block) if line.strip() and _alike(have, line)]
            if alike:
                block[alike[0]] = _both_lines(block[alike[0]], line)
            else:
                block.append(line)
        out += block
    return "".join(out)


def _sentences(line):
    """A line's sentences and the spaces between them, in order."""
    return [u for u in re.split(r"(?<=[.!?])(\s+)", line) if u]


def _alike(theirs, ours):
    """Two versions of one line (sentences of five words in common at
    least), not two lines each added (two list items)."""
    a, b = _sentences(theirs), _sentences(ours)
    m = difflib.SequenceMatcher(None, a, b, autojunk=False)
    return sum(len(u.split()) for blk in m.get_matching_blocks() for u in a[blk.a:blk.a + blk.size]) >= 5


def _both_lines(theirs, ours):
    a, b = _sentences(theirs), _sentences(ours)
    out = []
    for op, a1, a2, b1, b2 in difflib.SequenceMatcher(None, a, b, autojunk=False).get_opcodes():
        out += a[a1:a2]
        if op != "equal" and b[b1:b2]:
            if out and not out[-1].isspace() and not b[b1].isspace():
                out.append(" ")
            out += b[b1:b2]
    return "".join(out)


# Counts the merge note's showings ("Merged bob's changes"): each mergeNote
# sets its text and shows it.
_COUNT_NOTES = """() => {
    window.benchNotes = 0;
    const n = document.getElementById('merge-note');
    new MutationObserver(() => { if (!n.hidden && n.textContent.startsWith('Merged')) window.benchNotes++; })
        .observe(n, { childList: true, characterData: true, subtree: true, attributes: true, attributeFilter: ['hidden'] });
}"""


class Session:
    def __init__(self, wiki, slug, people):
        self.wiki, self.slug, self.people = wiki, slug, people
        self.t0 = time.monotonic()
        self.pending = {}         # token -> (typist, when its last key went)
        self.seen = {}            # token -> seconds until the other showed it
        self.lost_to_view = []
        self.waited = {}          # token -> seconds until seen, however long

    def now(self):
        return time.monotonic() - self.t0

    def run(self):
        looked = 0.0
        while True:
            left = [p for p in self.people if p.i < len(p.keys)]
            if not left:
                break
            p = min(left, key=lambda p: p.keys[p.i].t + p.delay)
            due = p.keys[p.i].t + p.delay
            if self.now() < due - 0.1:
                if self.now() - looked >= 0.1:
                    self.look()
                    looked = self.now()
                else:
                    time.sleep(0.02)
                continue
            while self.now() < due:
                time.sleep(0.01)
            self.press(p, p.keys[p.i])
        end = self.now()
        while True:   # the last pause: reading, the pointer moving now and then
            self.look()
            for n, p in enumerate(self.people):
                p.pg.mouse.move(200 + 40 * n + random.random() * 30, 300 + random.random() * 30)
            last = max([end] + [p.last_key_at for p in self.people])
            if self.now() - last >= LAST_PAUSE and all(self.now() - t >= SEEN_WITHIN for _, t in self.pending.values()):
                break
            time.sleep(0.4)
        self.lost_to_view += list(self.pending)

    def look(self):
        """Looks at both editors: a banner is answered; a change taken while
        its person wasn't typing is checked for how it moved their view;
        phrases the other typed are looked for."""
        for p in self.people:
            if p.pg.locator(".conflict-banner").count():
                self.answer_banner(p)
                continue
            self.observe(p)

    def observe(self, p, spot=None):
        text = p.field.text()
        spot = spot or p.field.caret_spot()
        if p.seen_text is not None and text != p.seen_text:
            p.takes += 1
            moved = abs(spot.top - p.seen_top)
            if moved > SHIFT_PX:
                p.shifts += 1
                p.max_shift = max(p.max_shift, moved)
                p.log.append(f"{self.now():.1f}s view shift {moved:.0f}px")
        p.seen_text, p.seen_top = text, spot.top
        for token, (who, t) in list(self.pending.items()):
            if who != p.name and has(token, text):
                del self.pending[token]
                waited = self.now() - t
                self.waited[token] = round(waited, 1)
                if waited > SEEN_WITHIN:
                    self.lost_to_view.append(token)
                else:
                    self.seen[token] = waited
        return spot

    def press(self, p, k):
        p.lag.append(self.now() - (k.t + p.delay))
        spot = self.observe(p)
        if p.after_key is not None and spot[:2] != p.after_key[:2]:
            p.jumps += 1
            p.log.append(f"{self.now():.1f}s caret moved between keys: {p.after_key[:2]} -> {spot[:2]}")
            self.put_back(p)
        if len(k.key) == 1 and k.key != "\n":
            p.pg.keyboard.type(k.key)
        else:
            p.pg.keyboard.press("Enter" if k.key == "\n" else k.key)
        p.i += 1
        p.last_key_at = self.now()
        p.seen_text = p.field.text()
        p.after_key = p.field.caret_spot()
        p.seen_top = p.after_key.top
        if len(k.key) == 1 and k.key != "\n" and not p.after_key.before.endswith(k.key):
            p.jumps += 1
            p.log.append(f"{self.now():.1f}s {k.key!r} typed, before the caret: {p.after_key.before!r}")
        if k.last:
            self.pending[k.token] = (p.name, self.now())

    def put_back(self, p, rewind=False):
        """Puts the caret back where the person was typing, as they would
        on seeing it elsewhere: after what they typed of the phrase they are
        in, else after their last whole phrase, else where they began; each
        only where the page holds it once (a text across lines is no anchor:
        the visual editor finds one within a block). With rewind, keys
        before a phrase's words (its lead) are typed again when none of its
        words were: they are no text to lose, and without them the words
        would run into the last phrase."""
        text = p.field.text()
        k = p.keys[p.i - 1] if p.i else None
        typed = k.phrase[:k.typed] if k and not k.last else ""
        if rewind and k and not k.last and not typed:
            while p.i and not p.keys[p.i - 1].last:
                p.i -= 1
        done = [d.phrase for d in p.keys[:p.i] if d.last]
        anchors = [a + p.lead + typed for a in done[-1:] + [p.start]] + [typed] if typed else []
        anchors += [d for d in reversed(done) if text.count(d) == 1][:1] + [p.start]
        anchor = next((a for a in anchors if a and "\n" not in a and text.count(a) == 1), None)
        assert anchor is not None, f"{p.name}: nothing typed nor where they began is on the page once: {text!r}"
        if typed and not anchor.endswith(typed):
            # Lost, the whole-phrase check fails on it (the known case: Merge
            # by hand puts in the refused save's text, without what was typed
            # after that save went out).
            p.log.append(f"{self.now():.1f}s what was typed of the phrase is gone: {typed!r}")
        p.field.caret_after(anchor)
        p.after_key = p.field.caret_spot()

    def answer_banner(self, p):
        p.clashes += 1
        merge = p.pg.get_by_role("button", name="Merge by hand")
        if merge.count():
            merge.click()
            p.log.append(f"{self.now():.1f}s clash: merged by hand")
            p.field = page_editor(p.pg)
            p.field.expect_text(re.compile("^<<<<<<< ", re.M), timeout=5000)
            while (m := MARKERS.search(p.field.text())):
                p.field.select(m.start(), m.end(), focus=True)
                p.field.insert(both_sides(m.group(1), m.group(2)))
        else:
            p.pg.get_by_role("button", name="Keep mine").click()
            p.kept_mine += 1
            p.log.append(f"{self.now():.1f}s clash: kept mine")
        p.pg.locator(".conflict-banner").wait_for(state="detached", timeout=5000)
        p.field = page_editor(p.pg)
        if p.after_key is not None:
            self.put_back(p, rewind=True)
        p.seen_text, p.seen_top = p.field.text(), p.field.caret_spot().top
        p.last_key_at = self.now()
        if p.i < len(p.keys):   # a person takes a moment before typing on
            p.delay = max(p.delay, self.now() + 1.0 - p.keys[p.i].t)

    def lost_and_doubled(self):
        """Typed phrases, whole, that each editor and the saved page don't
        hold (lost) or hold more than once (doubled) at the end; between
        conflict markers, once on each side, counts as kept. The bench neither
        reloads theirs nor leaves the page, so no text is set aside or left
        as a draft: these three places are all there is."""
        places = {p.name: p.field.text() for p in self.people}
        places["saved"] = self.wiki.read(self.slug)
        lost, doubled = [], []
        for phrase in [k.phrase for p in self.people for k in p.keys[:p.i] if k.last]:
            for where, text in places.items():
                inside = sum(count_whole(phrase, m.group(0)) for m in MARKERS.finditer(text))
                outside = count_whole(phrase, MARKERS.sub("", text))
                if outside + inside == 0:
                    lost.append(f"{phrase!r} in {where}")
                elif outside > 1 or (outside and inside) or inside > 2:
                    doubled.append(f"{phrase!r} x{outside + inside} in {where}")
        return lost, doubled, places


RESULTS = []


@pytest.fixture(scope="module", autouse=True)
def table():
    yield
    print("\n\nTwo people on one page (alice and bob), per session and editor:\n")
    cols = ["clashes", "see_median_s", "see_max_s", "lost_to_view", "caret_jumps", "view_shifts",
            "max_shift_px", "lost", "doubled", "merge_notes", "key_lag_max_s"]
    print(f"  {'session':16s} {'editor':9s} " + " ".join(f"{c:>15s}" for c in cols))
    for r in RESULTS:
        print(f"  {r['session']:16s} {r['editor']:9s} " + " ".join(f"{r[c]!s:>15s}" for c in cols))
    print()


def save_results():
    out = os.environ.get("ZONE_BENCH_TOGETHER_JSON")
    if out:
        with open(out, "w", encoding="utf-8") as f:
            json.dump({"seed": SEED, "results": RESULTS}, f, indent=2)


@pytest.mark.both_surfaces
@pytest.mark.parametrize("session", list(SESSIONS))
def test_two_people_on_one_page(session, editor_surface, wiki, new_page, monkeypatch):
    spec = SESSIONS[session]
    monkeypatch.setattr(settings, "USERS", {"alice": ("pw", "t1"), "bob": ("pw", "t2")})
    slug = f"together-{session}"
    wiki.write(slug, spec["page"])
    wiki.git("add", "-A")
    wiki.git("commit", "-qm", "Together")
    rng = random.Random(f"{SEED}-{session}")
    people = []
    for who, start in (("alice", 0.5), ("bob", 1.5)):
        pg = new_page()
        pg.request.post("/login", form={"username": who, "password": "pw"})
        pg.goto(f"/edit/{slug}")
        fld = page_editor(pg)
        pg.evaluate(_COUNT_NOTES)
        people.append(Person(who, pg, fld, script(rng, who, spec[who], start), spec[who]["at"], spec[who]["end"],
                             spec[who]["lead"]))
    for p in people:
        p.field.caret_after(p.start)
        p.after_key = p.field.caret_spot()
        p.seen_text, p.seen_top = p.field.text(), p.after_key.top

    s = Session(wiki, slug, people)
    s.run()
    lost, doubled, places = s.lost_and_doubled()

    times = sorted(s.seen.values())
    row = {
        "session": session,
        "editor": editor_surface,
        "clashes": sum(p.clashes for p in people),
        "kept_mine": sum(p.kept_mine for p in people),
        "see_median_s": round(statistics.median(times), 1) if times else None,
        "see_max_s": round(max(times), 1) if times else None,
        "lost_to_view": len(s.lost_to_view),
        "caret_jumps": sum(p.jumps for p in people),
        "view_shifts": sum(p.shifts for p in people),
        "max_shift_px": round(max(p.max_shift for p in people)),
        "takes": sum(p.takes for p in people),
        "lost": len(lost),
        "doubled": len(doubled),
        "merge_notes": sum(p.pg.evaluate("() => window.benchNotes ?? -1") for p in people),
        "key_lag_max_s": round(max(max(p.lag) for p in people), 2),
        "surfaces_at_end": {p.name: p.pg.locator("#editor-form").get_attribute("data-surface") for p in people},
        "phrases": len(s.seen) + len(s.lost_to_view),
        "lost_phrases": lost,
        "doubled_phrases": doubled,
        "lost_to_view_tokens": s.lost_to_view,
        "seen_after_s": s.waited,
        "log": {p.name: p.log for p in people},
        "texts": places,
    }
    RESULTS.append(row)
    save_results()

    assert not lost and not doubled, f"lost: {lost}; doubled: {doubled}"
    over = []
    for name, budget in BUDGETS.get((session, editor_surface), {}).items():
        if name.endswith("_s"):
            budget *= SLACK
        if row[name] is not None and row[name] > budget:
            over.append(f"{name} {row[name]} > {budget}")
    assert not over, f"over budget: {over}"
