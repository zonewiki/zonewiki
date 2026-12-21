"""Two or three people editing one page, as seeded random runs
(docs/spec/editor.md, Several editors and What holds when a change lands).

alice, bob and carol each have their own browser on one page, on the
surface the seed gives them (markdown or visual). A run is a list of steps
drawn from a seed, each one person's: type a token at a line's start or
end, in the middle of a word, on a new line or a new list item; delete a
token they typed; move the caret; select; undo; redo; pause; answer the
clash banner (Reload theirs, Keep mine, Merge by hand and keep both sides);
Done and open the editor again. Every token is unique (x, the person's
letter, a number, x: xB007x), so its fate can be traced.

Time and the network are the test's: each browser's clock is held
(page.clock, run on by the steps), and every /api/save/ and /api/page-hash/
request waits in a route until the test lets it go, after a seeded number
of ticks, in a seeded order, sometimes failed (aborted, or a 500 without
reaching the server). So a seed runs the same way each time.

After every step, for each person the step didn't move: 3a the caret
stands at the same place of its line, the others' tokens aside; 3b a held
selection holds the same text, the same way round; 3c the focus is still
in the editor and an open dialog still open; 3d the caret's line stayed
where it was on the screen (FUZZ_TOP_TOLERANCE_PX), where its line is
unchanged. On an undo or redo, 4: no one else's token goes or comes. Each
clash (a 409) is judged, 5: the person's unsaved lines and the lines
others saved since their editor last caught up meet, or lie next to each
other (counted apart, they pass). At the end, everyone pauses until the
saves and questions settle, then 1: every token not deleted by its typist
is in the saved page once, or in a clash still shown, a set-aside version
or a left draft; 2: every editor shows the saved page, or a clash.

A failure prints the seed, the steps as data and the check; FUZZ_SHRINK=1
cuts the steps down first. FUZZ_REPLAY (the case's JSON, or a name in
FUZZ_CASES) replays one; FUZZ_SEEDS (1-40 or 3,9) and FUZZ_STEPS run more.
"""

import json
import os
import random
import re
import time
from collections import Counter
from pathlib import Path

import pytest
from playwright.sync_api import Error as PlaywrightError, expect

from conftest import TEST_TIMEOUT
from editor_driver import editor_focused, field_now, page_editor, selection_spot, switch_editor
from tests import layout, settings

FUZZ_PEOPLE = ["alice", "bob", "carol"]
FUZZ_LETTERS = {"alice": "A", "bob": "B", "carol": "C"}
FUZZ_TOKEN = re.compile(r"x[ABC]\d{3}x")
FUZZ_ANCHOR = re.compile(r"\bw\d\d\b|x[ABC]\d{3}x")
FUZZ_MARKER = re.compile(r"^(<{7} |={7}$|>{7} )")

# How far the caret's line may move on the screen when another's change
# lands and its own line stayed as it was.
FUZZ_TOP_TOLERANCE_PX = 4
# The time a step takes (every browser's clock), a pause's, and the chunks
# time runs on in (the network is served between them).
FUZZ_STEP_MS = 300
# A pause's lengths, kept as they were when the question came every 5 s,
# so a seed draws the same steps: the shortest runs no save (2 s after the
# key), the longer ones a save and a question or several.
FUZZ_PAUSES_MS = [1000, 2500, 6000]
FUZZ_CHUNK_MS = 500
# The editor's question's interval, read from js/editsync.js (POLL_EVERY),
# and where in it a question stands when its editor has opened: the next
# one comes this much later.
FUZZ_EDITSYNC = Path(__file__).resolve().parents[2] / "public" / "js" / "editsync.js"
FUZZ_POLL_MS = int(re.search(r"^export const POLL_EVERY = (\d+);",
                             FUZZ_EDITSYNC.read_text(encoding="utf-8"), re.M).group(1))
FUZZ_POLL_PHASE_MS = FUZZ_POLL_MS // 2
# Rounds of everyone pausing (past an auto-save's 2 s, a question's 2 s) at
# the end, until every editor holds the saved page or a clash.
FUZZ_SETTLE_ROUNDS = 4
# Real seconds a page may take to take an answer it was given.
FUZZ_QUIET_S = 20
# A request's fate: held this many ticks (one is a step or a chunk), and
# how often it fails.
FUZZ_HOLDS = [0, 0, 0, 1, 1, 2, 4]
FUZZ_ABORTS = 0.03
FUZZ_500S = 0.03

FUZZ_KINDS = ["type"] * 6 + ["delete"] * 2 + ["move", "move", "select", "select", "undo", "redo"] \
    + ["pause"] * 3 + ["answer", "answer", "done"]
FUZZ_PLACES = ["start", "end", "middle", "line", "item"]

FUZZ_SHORT_SEEDS = [1, 5, 6, 8, 14, 21, 31]
FUZZ_SHORT_STEPS = 25
# Short seeds that reach a known failure: (the check, the words it fails
# with, why), each expected to fail so until its finding is fixed, then
# back into FUZZ_SHORT_SEEDS (as 6 is: a block put in above moved the
# visual caret's line down, held now).
FUZZ_SHORT_KNOWN = {}

# Counts each page's fetches to the two routes held (sent, settled) and
# the answers' bodies being read, so the test knows when a page has taken
# what it was given.
FUZZ_WATCH = """(() => {
    const fz = window.__fz = { sent: 0, settled: 0, reading: 0 };
    const was = window.fetch;
    const watched = i => /\\/api\\/(save|page-hash)\\//.test(typeof i === 'string' ? i : i?.url || String(i));
    window.fetch = function (input, init) {
        const p = was.apply(this, arguments);
        if (watched(input) && !init?.keepalive) {
            fz.sent++;
            p.then(() => { fz.settled++; }, () => { fz.settled++; });
        }
        return p;
    };
    // When each repeating timer started (the clock's own, this script
    // added after it), so a page loaded in however long a time is put to
    // the same place of its 2 s question.
    const every = window.setInterval;
    fz.every = {};
    window.setInterval = function (fn, ms, ...rest) {
        (fz.every[ms] ||= []).push(Date.now());
        return every.call(this, fn, ms, ...rest);
    };
    for (const m of ['json', 'text']) {
        const read = Response.prototype[m];
        Response.prototype[m] = function () {
            fz.reading++;
            const q = read.apply(this, arguments);
            q.then(() => { fz.reading--; }, () => { fz.reading--; });
            return q;
        };
    }
})();"""

# What a person's page shows besides the field: the clash banner, markers,
# open dialogs and completions, whether the page scrolls.
FUZZ_PAGE_STATE = """() => ({
    banner: document.querySelectorAll('.conflict-banner').length,
    dialogs: document.querySelectorAll('dialog[open], .wikilink-ac:not([hidden])').length,
    scrolls: document.scrollingElement.scrollHeight > innerHeight + 1,
    scrollY: scrollY,
    formY: document.getElementById('editor-form').getBoundingClientRect().top + scrollY,
})"""


def fuzz_page_text():
    """The page they all open: paragraphs, a heading, a list, long enough
    to scroll."""
    lines = ["# Plans", ""]
    for i in range(30):
        if 10 <= i < 14:
            lines.append(f"- w{i:02d} alpha{i:02d} beta{i:02d}")
            if i == 13:
                lines.append("")
        else:
            lines += [f"w{i:02d} alpha{i:02d} beta{i:02d}.", ""]
    return "\n".join(lines)


# ── Cases ─────────────────────────────────────────────────────────────────────

def fuzz_step(rng, n):
    step = {"who": rng.randrange(n), "kind": rng.choice(FUZZ_KINDS)}
    kind = step["kind"]
    if kind in ("type", "delete", "move", "select"):
        step["pick"] = round(rng.random() ** 2, 3)   # the page's top more often: clashes
    if kind == "type":
        step["place"] = rng.choice(FUZZ_PLACES)
    if kind in ("move", "select"):
        step["n"] = rng.randint(1, 6)
    if kind == "select":
        step["back"] = rng.random() < 0.5
    if kind == "pause":
        step["ms"] = rng.choice(FUZZ_PAUSES_MS)
    if kind == "answer":
        step["button"] = rng.choice(["reload", "keep", "merge"])
    return step


def fuzz_case(seed, steps):
    rng = random.Random(seed)
    n = rng.choice([2, 3])
    people = [{"name": FUZZ_PEOPLE[i], "surface": rng.choice(["markdown", "visual"])} for i in range(n)]
    return {"seed": seed, "people": people, "steps": [fuzz_step(rng, n) for _ in range(steps)]}


class FuzzFailure(Exception):
    def __init__(self, check, who, detail, step=None):
        super().__init__(f"check {check} failed for {who}" + (f" at step {step}" if step is not None else " at the end")
                         + f": {detail}")
        self.check, self.who, self.detail, self.step = check, who, detail, step


class FuzzStuck(Exception):
    """A page that didn't take what it was given in FUZZ_QUIET_S."""


def fuzz_wait(page):
    """A short wait inside Playwright: the sync API hands on route
    callbacks and navigations only while a call of it runs, so a loop that
    slept in Python alone would never see the request it waits for."""
    try:
        page.wait_for_timeout(20)   # the driver's timer, not the page's held clock
    except PlaywrightError:
        pass   # between documents


# ── Lines and tokens ─────────────────────────────────────────────────────────

def fuzz_anchors(line):
    return set(FUZZ_ANCHOR.findall(line))


def fuzz_changed(before, after):
    """The anchors of the lines one text has and the other hasn't (as
    multisets of lines, no diff), and of the lines next to those."""
    b, a = before.split("\n"), after.split("\n")
    gone, came = Counter(b) - Counter(a), Counter(a) - Counter(b)
    keys, near = set(), set()
    for lines, changed in ((b, gone), (a, came)):
        for i, line in enumerate(lines):
            if line in changed:
                keys |= fuzz_anchors(line)
                for j in (i - 1, i + 1):
                    if 0 <= j < len(lines):
                        near |= fuzz_anchors(lines[j])
    return keys, near - keys


def fuzz_others(letter):
    return re.compile(r"x[%s]\d{3}x" % "".join(c for c in "ABC" if c != letter))


def fuzz_strip(line, col, tokens):
    """The line without the tokens matched, and the column moved with it
    (a caret inside such a token at its start)."""
    cut = 0
    for m in tokens.finditer(line):
        if m.end() <= col:
            cut += m.end() - m.start()
        elif m.start() < col:
            cut += col - m.start()
    return tokens.sub("", line), col - cut


# ── A run ────────────────────────────────────────────────────────────────────

class FuzzPerson:
    def __init__(self, i, spec):
        self.i, self.name, self.surface = i, spec["name"], spec["surface"]
        self.letter = FUZZ_LETTERS[self.name]
        self.page = None
        self.held = []          # routes waiting: dicts (route, gen, due, fate, save, dirty, n)
        self.asked = 0          # requests seen
        self.gen = 0            # documents loaded
        self.typed = {}         # token -> "alive" or "deleted" (by its typist)
        self.count = 0
        self.failed_save = False
        self.answer = None
        self.reset(0)

    def reset(self, sync):
        self.dirty = {}         # anchor -> the step it was last changed at, typed since the last save
        self.near = set()
        self.sync = sync        # the save log's length when its editor last caught up
        self.engaged = False    # its caret placed since it opened (focus expected)
        self.sel = None


FUZZ_RUNS = iter(range(1, 10 ** 6))


class FuzzRun:
    def __init__(self, case, new_page, wiki, plant=None, calm=False):
        self.case, self.seed = case, case["seed"]
        self.new_page, self.wiki = new_page, wiki
        self.slug = layout.page(layout.MAIN, f"plans{next(FUZZ_RUNS)}")   # the wiki rel
        self.people = [FuzzPerson(i, spec) for i, spec in enumerate(case["people"])]
        self.rng = random.Random(f"{self.seed}:net")
        self.log = []           # successful saves: (who, anchors or "*", near)
        self.tick = 0
        self.at = None
        self.calm = True        # setting up or settling: every request goes at once and succeeds
        self.always_calm = calm
        self.plant = plant
        # Tokens a banner's choice may take out of the page, if a version
        # of the page's history holds them: Reload theirs, the typist's own
        # tokens its editor held (set aside); Keep mine, the tokens the page
        # held that the overwriting editor didn't (overwritten, their
        # writer's draft committed first). Nothing typed after is excused.
        self.excused = set()
        self.clashes = []       # (who, "same" | "adjacent" | "after Keep mine", step)
        self.ctxs = []
        self.undone = 0         # steps that found nothing to act on

    def summary(self):
        typed = sum(len(p.typed) for p in self.people)
        deleted = sum(list(p.typed.values()).count("deleted") for p in self.people)
        return (f"seed {self.seed} {[p.surface for p in self.people]}: {typed} tokens typed, {deleted} deleted, "
                f"{self.undone} steps with nothing to act on, clashes {self.clashes}, "
                f"failed saves by {[p.name for p in self.people if p.failed_save]}")

    # The network.

    def hold(self, p, route):
        req = route.request
        body = req.post_data_buffer or b""
        if "leaving=1" in req.url or b'name="leaving"' in body or b'name="keep_left"' in body:
            try:
                route.continue_()   # the page is going: its last word goes at once
            except PlaywrightError:
                pass
            return
        n = p.asked
        p.asked += 1
        rng = random.Random(f"{self.seed}:{p.name}:{n}")
        hold, r = rng.choice(FUZZ_HOLDS), rng.random()
        fate = "abort" if r < FUZZ_ABORTS else "500" if r < FUZZ_ABORTS + FUZZ_500S else "pass"
        if self.calm or self.always_calm:
            hold, fate = 0, "pass"
        p.held.append({"route": route, "gen": p.gen, "due": self.tick + hold, "fate": fate, "n": n,
                       "save": "/api/save/" in req.url, "dirty": dict(p.dirty), "near": set(p.near),
                       "answer": p.answer})

    def dropped(self, p, req):
        """A request the page aborted itself (a poll's question as a save
        is queued, a time limit): no longer held, nothing to answer."""
        p.held = [h for h in p.held if h["route"].request != req]

    def holder(self, p):
        return lambda route: self.hold(p, route)

    def caught_up(self, p):
        """Waits until p's page has sent every request it will (each held
        here) and taken every answer it was given."""
        end = time.monotonic() + FUZZ_QUIET_S
        while True:
            try:
                st = p.page.evaluate("() => window.__fz ? [__fz.sent - __fz.settled, __fz.reading] : null")
            except PlaywrightError:
                st = None   # between documents
            if st and st[0] == sum(1 for h in p.held if h["gen"] == p.gen) and st[1] == 0:
                return
            if time.monotonic() > end:
                raise FuzzStuck(f"{p.name}'s page: {st}, {len(p.held)} held")
            fuzz_wait(p.page)

    def release(self, p, h, fate=None):
        p.held.remove(h)
        route, fate = h["route"], fate or h["fate"]
        status, body = None, None
        try:
            if h["gen"] != p.gen:
                route.continue_()   # an old document's
                return
            if fate == "abort":
                route.abort()
            elif self.plant == "clash" and h["save"]:   # a fault planted: a clash where nothing met
                self.plant = "clashed"
                status, body = 409, json.dumps({"by": "someone"}).encode()
                route.fulfill(status=409, content_type="application/json", body=body)
            elif fate == "500":
                route.fulfill(status=500, content_type="text/plain", body="a fuzz test's failure")
            else:
                data = route.request.post_data_buffer
                if self.plant == "drop" and h["save"] and data and FUZZ_TOKEN.search(data.decode("utf-8", "replace")):
                    self.plant = "dropped"   # once: one token lost on its way to the server
                    data = FUZZ_TOKEN.sub("", data.decode("utf-8"), count=1).encode("utf-8")
                    resp = route.fetch(post_data=data)
                else:
                    resp = route.fetch()
                status, body = resp.status, resp.body()
                route.fulfill(response=resp)
        except PlaywrightError:
            return
        if h["save"] and fate != "pass":
            p.failed_save = True
        if self.plant == "clashed":
            self.plant = "judged"
            self.caught_up(p)
            self.took(p, h, 409, body)
            return
        self.caught_up(p)
        self.took(p, h, status, body)

    def took(self, p, h, status, body):
        """What a page was answered means for the log: a save written, a
        clash, a page caught up."""
        try:
            json_ = json.loads(body) if body and body[:1] == b"{" else {}
        except ValueError:
            json_ = {}
        if not h["save"]:
            if status == 200 and not p.dirty and not self.banner(p):
                p.sync = len(self.log)
            return
        if status == 200:
            if h["answer"] == "keep":
                self.log.append((p.name, "*", set()))
            else:
                self.log.append((p.name, set(h["dirty"]), set(h["near"])))
            typed_on = any(p.dirty.get(k) != v for k, v in h["dirty"].items()) or set(p.dirty) - set(h["dirty"])
            for k, v in h["dirty"].items():
                if p.dirty.get(k) == v:
                    del p.dirty[k]
            if not p.dirty:
                p.near = set()
            if not (json_.get("merged") and typed_on):
                p.sync = len(self.log)
        elif status == 409:
            self.judge_clash(p, h)

    def net(self):
        """Lets go of the requests due, in a seeded order, until none is."""
        for _ in range(50):
            for p in self.people:
                self.caught_up(p)
            due = [(p, h) for p in self.people for h in sorted(p.held, key=lambda h: h["n"])
                   if self.calm or h["due"] <= self.tick]
            if not due:
                return
            self.rng.shuffle(due)
            for p, h in due:
                if h in p.held:
                    self.release(p, h, "pass" if self.calm else None)
        raise FuzzStuck("requests keep coming")

    def advance(self, ms):
        """Every clock on by ms, in chunks, the network served between."""
        while ms > 0:
            chunk = min(FUZZ_CHUNK_MS, ms)
            ms -= chunk
            for p in self.people:
                p.page.clock.run_for(chunk)
            self.net()
            self.tick += 1

    # People's pages.

    def open(self, p):
        """p's editor, opened (the clock running): on p's surface, its first
        question answered, then the clock held."""
        page_editor(p.page)
        if p.page.locator("#editor-form").get_attribute("data-surface") != p.surface:
            switch_editor(p.page, p.surface)
        expect(p.page.locator(f"#editor-form[data-surface={p.surface}]")).to_have_count(1)
        page_editor(p.page)
        while True:
            self.caught_up(p)
            if not p.held:
                break
            self.release(p, p.held[0], "pass")
        p.page.clock.pause_at(p.page.evaluate("Date.now()") / 1000 + 0.5)   # seconds, ahead of the running clock
        # Each opening at the same place of the editor's 2 s question
        # (whileUsed), whatever the time it took to load.
        started, now = p.page.evaluate(f"() => [(__fz.every[{FUZZ_POLL_MS}] || []).at(-1), Date.now()]")
        if started is not None:
            p.page.clock.run_for((FUZZ_POLL_PHASE_MS - (now - started)) % FUZZ_POLL_MS)
        self.caught_up(p)
        for h in list(p.held):
            self.release(p, h, "pass")
        p.reset(len(self.log))

    def start(self):
        self.wiki.write(self.slug, fuzz_page_text())
        self.wiki.git("add", "-A")
        self.wiki.git("commit", "-qm", f"The fuzz's page {self.slug}")
        for p in self.people:
            pg = self.new_page()
            p.page = pg
            self.ctxs.append(pg.context)
            pg.request.post("/login", form={"username": p.name, "password": "pw"})
            pg.clock.install(time=1_800_000_000)   # seconds
            pg.add_init_script(FUZZ_WATCH)   # after the clock: it notes the clock's timers
            for url in ("**/api/save/main/**", "**/api/page-hash/main/**"):
                pg.route(url, self.holder(p))
            pg.on("framenavigated", lambda frame, p=p: setattr(p, "gen", p.gen + 1)
                  if frame == p.page.main_frame else None)
            pg.on("requestfailed", lambda req, p=p: self.dropped(p, req))
            pg.goto(f"/edit/{self.slug}")
            self.open(p)
        self.calm = False

    def banner(self, p):
        try:
            return p.page.locator(".conflict-banner").count() > 0
        except PlaywrightError:
            return False

    def look(self, p):
        f = field_now(p.page)
        state = p.page.evaluate(FUZZ_PAGE_STATE)
        text = f.text()
        state.update(spot=f.caret_spot(400), sel=selection_spot(f), focus=editor_focused(p.page), text=text,
                     markers=any(FUZZ_MARKER.match(line) for line in text.split("\n")), gen=p.gen)
        return state

    # Steps.

    def token(self, p):
        p.count += 1
        tok = f"x{p.letter}{p.count:03d}x"
        p.typed[tok] = "alive"
        return tok

    def target(self, lines, pick, want):
        cands = [line for line in lines if want(line)]
        if not cands:
            return None
        return cands[min(len(cands) - 1, int(pick * len(cands)))]

    def do(self, p, step):
        """Does p's step; False when it couldn't be done (nothing to act on,
        or a change of the text under the banner, where the field is
        read-only)."""
        if step["kind"] in ("type", "delete", "undo", "redo") and self.banner(p):
            return False
        f = field_now(p.page)
        kb = p.page.keyboard
        kind = step["kind"]
        text = f.text()
        lines = text.split("\n")
        if kind == "type":
            place = step["place"]
            if place == "middle":
                line = self.target(lines, step["pick"], lambda line: re.search(r"\bw\d\d alpha", line))
                if not line:
                    return False
                f.caret_after(re.search(r"\bw\d\d al", line).group(0))
            else:
                want = {"item": lambda line: line.startswith("- "),
                        "line": lambda line: not line.startswith(("- ", "#"))}.get(place, lambda line: True)
                line = self.target(lines, step["pick"], lambda line: want(line) and FUZZ_ANCHOR.search(line))
                if not line:
                    return False
                f.caret_after(FUZZ_ANCHOR.search(line).group(0))
                kb.press("Home" if place == "start" else "End")
                if place in ("line", "item"):
                    kb.press("Enter")
            kb.type(self.token(p))
        elif kind == "delete":
            mine = [t for t, s in sorted(p.typed.items()) if s == "alive" and t in text]
            if not mine:
                return False
            tok = mine[min(len(mine) - 1, int(step["pick"] * len(mine)))]
            f.caret_after(tok)
            for _ in tok:
                kb.press("Shift+ArrowLeft")
            kb.press("Backspace")
            if tok not in f.text():
                p.typed[tok] = "deleted"
        elif kind in ("move", "select"):
            line = self.target(lines, step["pick"], FUZZ_ANCHOR.search)
            if not line:
                return False
            f.caret_after(FUZZ_ANCHOR.search(line).group(0))
            if kind == "move" or step["back"]:
                for _ in range(step["n"]):
                    kb.press("ArrowLeft" if kind == "move" else "Shift+ArrowLeft")
            else:
                for _ in range(step["n"]):
                    kb.press("ArrowLeft")
                for _ in range(step["n"]):
                    kb.press("Shift+ArrowRight")
        elif kind in ("undo", "redo"):
            f.focus()
            kb.press("Control+z" if kind == "undo" else "Control+Shift+z")
            if self.plant == "undo":   # a fault planted: the undo takes another's token too
                theirs = fuzz_others(p.letter).search(f.text())
                if theirs:
                    f.caret_after(theirs.group(0))
                    for _ in theirs.group(0):
                        kb.press("Backspace")
            self.check_undo(p, text, f.text())
        elif kind == "answer":
            return self.answer(p, step["button"], f)
        elif kind == "done":
            return self.done(p)
        return True

    def answer(self, p, button, f):
        banner = p.page.locator(".conflict-banner")
        names = {"reload": "Reload theirs", "keep": "Keep mine", "merge": "Merge by hand"}
        if not self.banner(p) or not banner.get_by_role("button", name=names[button]).count():
            return False
        p.answer = button
        held = set(FUZZ_TOKEN.findall(f.text()))
        if button == "reload":
            self.excused |= {t for t in held if t in p.typed}
        elif button == "keep":
            self.excused |= set(FUZZ_TOKEN.findall(self.wiki.read(self.slug))) - held
        if button == "reload":
            p.page.clock.resume()
        gen = p.gen
        banner.get_by_role("button", name=names[button]).dispatch_event("click")
        try:
            if button == "reload":
                end = time.monotonic() + FUZZ_QUIET_S
                while p.gen == gen:
                    for h in list(p.held):
                        self.release(p, h, "pass")
                    if time.monotonic() > end:
                        raise FuzzStuck(f"{p.name}'s Reload theirs didn't reload")
                    fuzz_wait(p.page)
                self.open(p)
                return True
            self.caught_up(p)
            for h in list(p.held):
                self.release(p, h, "pass")
            if button == "merge":
                f = field_now(p.page)   # markdown now
                kept = "\n".join(line for line in f.text().split("\n") if not FUZZ_MARKER.match(line))
                f.select_all()
                f.insert(kept)
            p.engaged = False
            p.sel = None
            return True
        finally:
            p.answer = None

    def done(self, p):
        """Done, then the editor opened again (Done that met a clash stays,
        its banner up)."""
        dirty, near = set(p.dirty), set(p.near)
        p.page.evaluate("() => document.getElementById('editor-form').requestSubmit()")
        end = time.monotonic() + FUZZ_QUIET_S
        while "/edit/" in p.page.url:
            for h in list(p.held):
                self.release(p, h, "pass")
            if self.banner(p) and not p.held:
                self.caught_up(p)
                return True
            if time.monotonic() > end:
                raise FuzzStuck(f"{p.name}'s Done went nowhere")
            fuzz_wait(p.page)
        self.log.append((p.name, dirty, near))
        p.page.clock.resume()
        p.page.goto(f"/edit/{self.slug}")
        self.open(p)
        return True

    # The checks after a step.

    def check_undo(self, p, before, after):
        """4: an undo or redo takes back or puts back only p's own typing."""
        others = fuzz_others(p.letter)
        gone = set(others.findall(before)) - set(others.findall(after))
        came = set(others.findall(after)) - set(others.findall(before))
        if gone or came:
            raise FuzzFailure("4", p.name, f"the others' tokens {sorted(gone)} went, {sorted(came)} came", self.at)
        mine = re.compile(r"x%s\d{3}x" % p.letter)
        for tok in set(mine.findall(before)) - set(mine.findall(after)):
            if p.typed.get(tok) == "alive":
                p.typed[tok] = "deleted"
        for tok in set(mine.findall(after)) - set(mine.findall(before)):
            p.typed[tok] = "alive"

    def check_still(self, q, was, now):
        """3a–3d for q, whose own step this wasn't. Not under the banner:
        no change lands there, and the field is read-only (the visual one
        neither editable nor focused, so no caret to keep)."""
        if now["gen"] != was["gen"] or now["banner"]:
            return
        others = fuzz_others(q.letter)
        (b1, a1, top1), (b2, a2, top2) = was["spot"], now["spot"]
        r1, r2 = fuzz_strip(b1 + a1, len(b1), others), fuzz_strip(b2 + a2, len(b2), others)
        if r1 != r2:
            alltok = FUZZ_TOKEN
            if fuzz_strip(b1 + a1, len(b1), alltok) != fuzz_strip(b2 + a2, len(b2), alltok):
                raise FuzzFailure("3a", q.name, f"the caret stood at {b1!r}|{a1!r}, now at {b2!r}|{a2!r}", self.at)
        # A selection holding part of a token (an x left outside the whole
        # ones) may lose it to its typist: not checked.
        if q.sel and q.sel.text and "x" not in FUZZ_TOKEN.sub("", q.sel.text):
            s1, s2 = q.sel, now["sel"]
            if (others.sub("", s1.text), s1.backward) != (others.sub("", s2.text), s2.backward):
                raise FuzzFailure("3b", q.name, f"the selection held {s1}, now {s2}", self.at)
        if q.engaged and was["focus"] and not now["focus"]:
            raise FuzzFailure("3c", q.name, "the focus left the editor", self.at)
        if now["dialogs"] < was["dialogs"]:
            raise FuzzFailure("3c", q.name, "an open dialog or completion closed", self.at)
        # What moved the whole editor (a banner, a note above it) is the
        # page's, not the change's: taken out.
        moved = (top2 - top1) - (now["formY"] - was["formY"])
        if (b1, a1) == (b2, a2) and was["scrolls"] and abs(moved) > FUZZ_TOP_TOLERANCE_PX \
                and was["text"] != now["text"]:
            if now["scrollY"] == 0 < was["scrollY"]:
                raise FuzzFailure("3d", q.name, f"the window scrolled to the top, from {was['scrollY']:.0f}: the caret's "
                                  f"line from y {top1:.0f} to {top2:.0f}", self.at)
            raise FuzzFailure("3d", q.name, f"the caret's line moved from y {top1:.0f} to {top2:.0f}, the editor "
                              f"by {now['formY'] - was['formY']:.0f} (the window scrolled {was['scrollY']:.0f} to "
                              f"{now['scrollY']:.0f})", self.at)

    def judge_clash(self, p, h):
        """5: a clash only where p's unsaved lines and the lines others
        saved since p's editor caught up are the same or next to each other."""
        mine, mine_near = set(h["dirty"]), set(h["near"])
        theirs, theirs_near, star = set(), set(), False
        for who, keys, near in self.log[p.sync:]:
            if who == p.name:
                continue
            if keys == "*":
                star = True
            else:
                theirs |= keys
                theirs_near |= near
        if mine & theirs:
            kind = "same"
        elif star:
            kind = "after Keep mine"
        elif mine & theirs_near or mine_near & theirs or mine_near & theirs_near:
            kind = "adjacent"   # next to each other, or put in next to the same line
        else:
            lines = self.wiki.read(self.slug).split("\n")
            rows = {k: [i for i, line in enumerate(lines) if k in fuzz_anchors(line)] for k in mine | theirs}
            raise FuzzFailure("5", p.name, f"a clash: their lines {sorted(mine)}, the others' saved since "
                              f"{sorted(theirs)}; rows in the saved page {rows}", self.at)
        self.clashes.append((p.name, kind, self.at))

    # The run.

    def play(self):
        try:
            self.start()
            for i, step in enumerate(self.case["steps"]):
                self.at = i
                p = self.people[step["who"]]
                was = {q.name: self.look(q) for q in self.people}
                before = was[p.name]["text"]
                acted = self.do(p, step)
                self.undone += not acted
                if acted and p.page.url.endswith(f"/edit/{self.slug}") and p.gen == was[p.name]["gen"]:
                    keys, near = fuzz_changed(before, field_now(p.page).text())
                    for k in keys:
                        p.dirty[k] = i
                    p.near |= near
                if acted and step["kind"] in ("type", "delete", "move", "select"):
                    p.engaged = True
                if acted and step["kind"] != "pause":
                    p.sel = selection_spot(field_now(p.page)) if step["kind"] == "select" else None
                self.advance(step.get("ms", FUZZ_STEP_MS))
                for q in self.people:
                    if q is not p or step["kind"] == "pause" or not acted:
                        self.check_still(q, was[q.name], self.look(q))
            self.settle()
            self.check_end()
            print(self.summary())
        except FuzzFailure as e:
            print(self.summary())
            return e
        finally:
            for ctx in self.ctxs:
                try:
                    ctx.close()
                except PlaywrightError:
                    pass
        return None

    def settle(self):
        """Everyone pauses: saves go, idle editors ask, until each editor
        holds the saved page or shows a clash (a bounded number of rounds)."""
        self.calm = True
        self.at = None
        for _ in range(FUZZ_SETTLE_ROUNDS):
            for ms in (2500, 5500):
                for p in self.people:
                    p.page.mouse.move(5, 5)
                    p.page.mouse.move(9, 9)
                self.advance(ms)
            page = self.wiki.read(self.slug)
            if all(s["text"] == page or s["banner"] or s["markers"] for s in map(self.look, self.people)):
                return

    def check_end(self):
        page = self.wiki.read(self.slug)
        looks = {p.name: self.look(p) for p in self.people}
        drafts = "".join(f.read_text(encoding="utf-8") for f in (self.wiki.root / ".zone/drafts").glob(f"*/{self.slug}.json"))
        history = None
        for p in self.people:
            for tok, state in sorted(p.typed.items()):
                if state != "alive":
                    continue
                n = page.count(tok)
                if n > 1:
                    raise FuzzFailure("1", p.name, f"{tok} is in the page {n} times")
                mine = looks[p.name]
                shown = mine["text"] if mine["banner"] or mine["markers"] else ""   # a clash shown to its typist
                if n == 1 or tok in shown or tok in drafts:
                    continue
                if tok in self.excused:
                    if history is None:
                        history = self.wiki.git("log", "-p", "--format=%s", "--", f"{self.slug.removeprefix(layout.MAIN + '/')}.md")
                    if tok in history:
                        continue
                raise FuzzFailure("1", p.name, f"{tok} is lost" + (" (a save of theirs had failed)" if p.failed_save else ""))
        for p in self.people:
            s = looks[p.name]
            if not (s["text"] == page or s["banner"] or s["markers"]):
                raise FuzzFailure("2", p.name, "the editor shows other text than the saved page, and no clash"
                                  + (" (a save of theirs had failed)" if p.failed_save else ""))


# ── Running, replaying, cutting down ─────────────────────────────────────────

# Cases found by the fuzz: (the check that fails, why), the case. Each is
# expected to fail that check until its finding is fixed.
FUZZ_CASES = {}


def fuzz_named(case):
    """A case of FUZZ_CASES as a run takes it."""
    return {**case, "people": [{"name": n, "surface": x} for n, x in case["people"]]}   # detail: what the failure says


def fuzz_env_seeds():
    spec = os.environ.get("FUZZ_SEEDS", "")
    seeds = []
    for part in filter(None, spec.split(",")):
        a, _, b = part.partition("-")
        seeds += range(int(a), int(b or a) + 1)
    return seeds or [0]


# Real seconds kept back from conftest's TEST_TIMEOUT, which stops a test
# with nothing said: the shrinker starts no run that might end after it.
FUZZ_SHRINK_SPARE_S = 10


def fuzz_kind(failure):
    """What a failure is, whatever its places and tokens: its check and its
    words without quoted text and numbers."""
    return failure.check, re.sub(r"'[^']*'|\[[^]]*\]|-?\d+", "#", failure.detail)


def fuzz_shrink(case, failure, run, deadline):
    """The steps cut down while a failure of the same kind comes: those
    after the failing step, then halves, smaller runs, single steps; no
    run started that might end after the deadline (time.monotonic())."""
    def cut(steps, f):
        return steps[:f.step + 1] if f.step is not None else steps
    steps, kind, longest = cut(case["steps"], failure), fuzz_kind(failure), 0.0
    size = len(steps) // 2
    while size >= 1:
        i = 0
        while i < len(steps):
            if time.monotonic() + longest > deadline:
                return {**case, "steps": steps}, failure
            smaller = steps[:i] + steps[i + size:]
            t = time.monotonic()
            f = smaller and run({**case, "steps": smaller})
            longest = max(longest, time.monotonic() - t)
            if f and fuzz_kind(f) == kind:
                steps, failure = cut(smaller, f), f
            else:
                i += size
        size //= 2
    return {**case, "steps": steps}, failure


@pytest.fixture()
def together(new_page, wiki, monkeypatch):
    """Runs a case: the failure (FuzzFailure) or None."""
    monkeypatch.setattr(settings, "USERS", {name: ("pw", f"t{i}") for i, name in enumerate(FUZZ_PEOPLE)})

    def run(case, **kw):
        return FuzzRun(case, new_page, wiki, **kw).play()
    return run


def fuzz_check(together, case):
    deadline = time.monotonic() + TEST_TIMEOUT - FUZZ_SHRINK_SPARE_S
    failure = together(case)
    if not failure:
        return
    if os.environ.get("FUZZ_SHRINK"):
        case, failure = fuzz_shrink(case, failure, together, deadline)
    pytest.fail(f"seed {case['seed']}: {failure}\ncase: {json.dumps(case)}\n"
                "(FUZZ_REPLAY='<the case>' replays it; FUZZ_SHRINK=1 cuts it down)", pytrace=False)


@pytest.mark.parametrize("seed", FUZZ_SHORT_SEEDS)
def test_people_editing_one_page_keep_what_must_hold(together, seed):
    fuzz_check(together, fuzz_case(seed, FUZZ_SHORT_STEPS))


@pytest.mark.skipif(not os.environ.get("FUZZ_SEEDS"), reason="a long run, on demand: FUZZ_SEEDS=1-40 [FUZZ_STEPS=60]")
@pytest.mark.parametrize("seed", fuzz_env_seeds())
def test_people_editing_one_page_at_length(together, seed):
    fuzz_check(together, fuzz_case(seed, int(os.environ.get("FUZZ_STEPS", "60"))))


@pytest.mark.skipif(not os.environ.get("FUZZ_REPLAY"), reason="replays FUZZ_REPLAY: a case's JSON or a name in FUZZ_CASES")
def test_replay_a_case(together):
    spec = os.environ["FUZZ_REPLAY"]
    fuzz_check(together, fuzz_named(FUZZ_CASES[spec][2]) if spec in FUZZ_CASES else json.loads(spec))


@pytest.mark.parametrize("name", [pytest.param(name, marks=pytest.mark.xfail(strict=True, raises=FuzzFailure, reason=why))
                                  for name, (_, why, _) in FUZZ_CASES.items()])
def test_a_case_found(together, name):
    check, _, case = FUZZ_CASES[name]
    failure = together(fuzz_named(case))
    if failure and failure.check == check and re.search(case.get("detail", ""), failure.detail):
        raise failure
    pytest.fail(f"{name}: expected check {check} to fail, got {failure or 'none'}")


# Found by the fuzz: the markdown editor's screen when another's change
# landed (rule 3, 3d): a line put in above moved the caret's line down; a
# change of lines above it scrolled the window to the top (the browser's
# insert showed what it put in). The line being read is held now.
SCREEN_HELD = {
    'a_line_put_in_above_pushes_the_markdown_caret_down': {"seed": 23, "people": [('alice', 'markdown'), ('bob', 'markdown'), ('carol', 'visual')],
         "steps": [
             {'who': 0, 'kind': 'type', 'pick': 0.007, 'place': 'line'},
             {'who': 1, 'kind': 'type', 'pick': 0.042, 'place': 'start'},
             {'who': 2, 'kind': 'select', 'pick': 0.433, 'n': 5, 'back': True},
             {'who': 2, 'kind': 'select', 'pick': 0.32, 'n': 3, 'back': False},
             {'who': 1, 'kind': 'select', 'pick': 0.328, 'n': 4, 'back': True},
             {'who': 1, 'kind': 'answer', 'button': 'keep'},
             {'who': 2, 'kind': 'type', 'pick': 0.033, 'place': 'end'},
             {'who': 2, 'kind': 'select', 'pick': 0.453, 'n': 5, 'back': True},
             {'who': 0, 'kind': 'type', 'pick': 0.01, 'place': 'start'},
         ]},
    'a_take_scrolls_the_window_to_the_top': {"seed": 46, "people": [('alice', 'visual'), ('bob', 'markdown')],
         "steps": [
             {'who': 0, 'kind': 'type', 'pick': 0.018, 'place': 'middle'},
             {'who': 0, 'kind': 'type', 'pick': 0.34, 'place': 'item'},
             {'who': 1, 'kind': 'type', 'pick': 0.572, 'place': 'start'},
             {'who': 1, 'kind': 'pause', 'ms': 6000},
         ]},
}


@pytest.mark.parametrize("name", SCREEN_HELD)
def test_a_change_landing_holds_the_markdown_screen(together, name):
    fuzz_check(together, fuzz_named(SCREEN_HELD[name]))


# Found by the fuzz: the visual editor's screen when another's change
# landed (rule 3, 3d): a list item put in above moved the caret's line down
# on the screen. The line being read is held now.
VISUAL_SCREEN_HELD = {
    'a_block_put_in_above_pushes_the_visual_caret_down':
        {"seed": 16, "people": [('alice', 'visual'), ('bob', 'visual'), ('carol', 'visual')],
         "steps": [
             {'who': 2, 'kind': 'type', 'pick': 0.216, 'place': 'item'},
             {'who': 0, 'kind': 'type', 'pick': 0.489, 'place': 'start'},
             {'who': 0, 'kind': 'pause', 'ms': 6000},
         ]},
}


@pytest.mark.parametrize("name", VISUAL_SCREEN_HELD)
def test_a_change_landing_holds_the_visual_screen(together, name):
    fuzz_check(together, fuzz_named(VISUAL_SCREEN_HELD[name]))


# Found by the fuzz when undo was the browser's: alice's undo after bob's
# change landed took that change back. The field's own history takes back
# only her typing (rule 4).
UNDO_AFTER_A_LANDING = {"seed": 19, "people": [('alice', 'markdown'), ('bob', 'markdown')],
         "steps": [
             {'who': 1, 'kind': 'type', 'pick': 0.598, 'place': 'middle'},
             {'who': 0, 'kind': 'answer', 'button': 'merge'},
             {'who': 0, 'kind': 'type', 'pick': 0.847, 'place': 'start'},
             {'who': 1, 'kind': 'undo'},
             {'who': 0, 'kind': 'type', 'pick': 0.172, 'place': 'start'},
             {'who': 1, 'kind': 'undo'},
             {'who': 0, 'kind': 'redo'},
             {'who': 0, 'kind': 'answer', 'button': 'merge'},
             {'who': 0, 'kind': 'delete', 'pick': 0.152},
             {'who': 0, 'kind': 'type', 'pick': 0.392, 'place': 'start'},
             {'who': 1, 'kind': 'type', 'pick': 0.916, 'place': 'line'},
             {'who': 0, 'kind': 'pause', 'ms': 2500},
             {'who': 1, 'kind': 'select', 'pick': 0.183, 'n': 5, 'back': False},
             {'who': 0, 'kind': 'delete', 'pick': 0.008},
             {'who': 1, 'kind': 'undo'},
         ]}


def test_undo_after_a_landing_takes_back_only_my_typing(together):
    fuzz_check(together, fuzz_named(UNDO_AFTER_A_LANDING))


@pytest.mark.parametrize("seed", [pytest.param(seed, marks=pytest.mark.xfail(strict=True, raises=FuzzFailure, reason=why))
                                  for seed, (_, _, why) in FUZZ_SHORT_KNOWN.items()])
def test_a_short_seed_known_to_fail(together, seed):
    check, words, _ = FUZZ_SHORT_KNOWN[seed]
    failure = together(fuzz_case(seed, FUZZ_SHORT_STEPS))
    if failure and failure.check == check and words in failure.detail:
        raise failure
    pytest.fail(f"seed {seed}: expected check {check} to fail ({words}), got {failure or 'none'}")


def test_a_token_lost_on_the_way_fails_check_1(together):
    """The checks can fail: a save that loses one token on its way to the
    server (a route takes it out) leaves it in alice's editor alone."""
    case = {"seed": 0, "people": [{"name": "alice", "surface": "markdown"}, {"name": "bob", "surface": "visual"}],
            "steps": [{"who": 0, "kind": "type", "place": "end", "pick": 0.1},
                      {"who": 0, "kind": "pause", "ms": 2500}]}
    failure = together(case, plant="drop", calm=True)
    assert failure is not None and failure.check == "1", failure


def test_an_undo_that_takes_anothers_token_fails_check_4(together):
    """The checks can fail: an undo that also takes out a token of bob's
    (a fault planted after the key) fails check 4. bob's token is saved
    before alice's key, so her editor holds it before her undo, whichever
    takes it in, her save or one of her questions in her pause."""
    case = {"seed": 0, "people": [{"name": "alice", "surface": "markdown"}, {"name": "bob", "surface": "markdown"}],
            "steps": [{"who": 1, "kind": "type", "place": "end", "pick": 0.1},
                      {"who": 1, "kind": "pause", "ms": 2500},
                      {"who": 0, "kind": "type", "place": "end", "pick": 0.9},
                      {"who": 0, "kind": "pause", "ms": 6000},
                      {"who": 0, "kind": "type", "place": "end", "pick": 0.5},
                      {"who": 0, "kind": "undo"}]}
    failure = together(case, plant="undo", calm=True)
    assert failure is not None and failure.check == "4", failure


def test_a_clash_where_nothing_met_fails_check_5(together):
    """The checks can fail: a 409 a route answers alice's first save with,
    though no one else saved, fails check 5."""
    case = {"seed": 0, "people": [{"name": "alice", "surface": "markdown"}, {"name": "bob", "surface": "visual"}],
            "steps": [{"who": 0, "kind": "type", "place": "end", "pick": 0.1},
                      {"who": 0, "kind": "pause", "ms": 2500}]}
    failure = together(case, plant="clash", calm=True)
    assert failure is not None and failure.check == "5", failure
