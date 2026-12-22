"""The look's scale (Styling guidelines in docs/spec/rendering.md), read from
the stylesheets, no browser: every text size and corner is one of the few
steps or an exception named here with its reason, what is filled with the
accent has the ink made for it and a focus ring to be seen there, every var() names a variable that is defined,
every opacity is on a list with its reason, and the pairs of colours listed
here (:root's text colours on its grounds, the callouts, a search's hit, the
Sharing chip, notices, a diff, the task cards, the fields' frames, what the
diagrams number) have the contrast they need, light and dark, a see-through colour laid on what is under it. A colour
written out in a rule and what an opacity leaves of a contrast are not
measured.

An exception that no longer occurs fails too, so the lists only hold what is
there."""

import re
from pathlib import Path

import pytest

PUBLIC = Path(__file__).parent.parent / "public"
SHEETS = ("style.css", "tasks.css")

STEPS = {
    "--text-xs": ".8125rem", "--text-s": ".875rem", "--text-m": "1rem",
    "--text-l": "1.125rem", "--text-xl": "1.5rem", "--text-xxl": "2.125rem",
    "--radius-s": "4px", "--radius-m": "8px", "--radius-l": "12px", "--radius-xl": "18px",
    "--radius-round": "999px",
}
# Beside the steps: the page's own size, a page's text, and a phone's fields
# (iOS zooms the page on focusing one under 16px).
OTHER_SIZES = {"--text-body", "--text-page", "--text-input"}

# What is off the scale on purpose: (selector, value) and why.
OFF_THE_SCALE = {
    (".save-dot", ".5rem"): "a dot drawn as text",
    (".action-buttons .action-module, .action-buttons button", "var(--text-tab)"):
        "seven tabs on a 320px phone are about 40px wide each",
    (".action-buttons :is(.module-due, .module-focus)", "var(--text-tab-count)"):
        "a count beside such a tab's icon",
    (".place-pill.place-bar", "2px"): "a 3px bar",
    (".slide-body :is(h1, h2, h3)::after", "2px"): "a 3px bar",
    (".edit-bar", "16px 16px 0 0"): "the sheet's 18px less its ring",
    (".tasks-places-group", "var(--places-radius)"): "worked out from the pill's height",
    (".tasks-places.more-before::before", "var(--places-radius) 0 0 var(--places-radius)"): "the same capsule's end",
    (".tasks-places.more-after::after", "0 var(--places-radius) var(--places-radius) 0"): "the same capsule's end",
}

# Filled with the accent and sets no ink: why. (A ::before is a mask or a dot.)
FILLED_WITHOUT_TEXT = {
    ".changed-out": "a line",
    ".slide-progress-fill": "a bar",
    ".bulk-tag-row[aria-checked=\"true\"] .bulk-tag-box": "its tick has the box's own ink, --bg",
    ".tasks-datepicker .dp-selected:hover": "the ink is .dp-selected's",
}

# Filled with the accent, and the keyboard never stops on it: a count, a badge.
NEVER_FOCUSED = {".menu-count", ".module-new", ".place-pill", ".hist-badge", ".changes-new", ".updates-count",
                 ".mention-me", ".task-new"}

# Variables no stylesheet defines: what sets them.
SET_FROM_JS = {"--edit-bar-shift": "js/editor.js"}

# Every opacity under 1 (outside @keyframes): (selector, value) and why. Text
# takes --muted instead; what a later piece of the redesign changes names it.
DISABLED = "can't be used now"
DRAGGED = "being dragged"
FADES = "on its way out"
HOVER = "a sign shown only under the pointer or with the focus"
SIGN = "a sign that keeps 3:1"
L5_DIMMED = "L5: rows, marks and dates are muted instead"
OPACITIES = {
    (".tldr-toggle", "0"): "a checkbox its label stands for",
    (":is(.page-header, .page-content) :is(.heading-link, .heading-discuss)", "0"): HOVER,
    (":is(h1, h2, h3):hover > :is(.heading-link, .heading-discuss)", ".7"): HOVER,
    (".page-content .section-fold", "0"): HOVER,
    (":is(h2, h3):hover > .section-fold, .section-folded .section-fold", ".7"): SIGN,
    (".import-page .btn:disabled", ".6"): DISABLED,
    (".search-mode::before", ".6"): "a dot, the word beside it says the same",
    ('.search-mode[data-state="indexing"]::before', ".45"): "a dot, the word beside it says the same",
    (".changed-fading", "0"): FADES,
    (".zv-toolbar .fmt-btn:disabled", ".4"): DISABLED,
    ('.version-nav [aria-disabled="true"]', ".4"): DISABLED,
    (".updates-row.updates-read > :not(.updates-row-actions)", ".55"): L5_DIMMED,
    (".tasks-place-view::before", ".8"): SIGN,
    (".tasks-places .tasks-place.is-dragging", ".45"): DRAGGED,
    (".lists-rail-item::before", ".8"): SIGN,
    (".lists-rail-mark", ".8"): SIGN,
    (".lists-rail .lists-rail-item.is-dragging", ".45"): DRAGGED,
    (".view-tabs[data-tab-menu] button.active[data-menu]::after", ".85"): SIGN,
    (".tag-chip-list::before, .task-tag.task-tag-list::before", ".8"): SIGN,
    (".board-day--empty .board-day-count", ".5"): L5_DIMMED,
    (".task-item.task-closed", ".6"): L5_DIMMED,
    (".task-item.task-dragging", ".4"): DRAGGED,
    (".task-meta", ".85"): L5_DIMMED,
    (".task-meta--hover-only", "0"): HOVER,
    (".task-item:hover .task-meta--hover-only", ".85"): L5_DIMMED,
    (".task-private", ".75"): L5_DIMMED,
    (".task-assignee-former, .tag-chip-former .tag-chip-label", ".7"): L5_DIMMED,
    (".tasks-app .task-item .task-meta, .tasks-app .task-item .task-meta--hover-only, "
     ".tasks-app .task-item:hover .task-meta--hover-only", ".85"): L5_DIMMED,
    (".tasks-app .task-meta > *", ".85"): L5_DIMMED,
    (".task-date-empty", ".6"): L5_DIMMED,
    (".tasks-datepicker .dp-disabled", ".3"): DISABLED,
    (".tasks-datepicker .dp-quick-btn:disabled", ".3"): DISABLED,
    (".tasks-selbar .btn:disabled", ".45"): DISABLED,
    (".task-item.task-completing", ".45"): FADES,
    (".task-item.task-update.task-read > :not(.task-news)", ".6"): L5_DIMMED,
    (".task-item.task-update.task-read .task-news > :not(.task-read-btn)", ".6"): L5_DIMMED,
    (".task-field input:disabled, .task-field select:disabled", ".4"): DISABLED,
    (".task-prop :disabled", ".45"): DISABLED,
    (".task-comment-btn", "0"): HOVER,
    (".bulk-list-row:disabled", ".55"): DISABLED,
    (".tasks-app .task-item.task-reads .task-checkbox", "0.5"): DISABLED,
}


# ── Reading the stylesheets ──────────────────────────────────────────────────

def css_rules(text):
    """(at-rules around it, selector, [(property, value)]) of every rule."""
    text = re.sub(r"/\*.*?\*/", "", text, flags=re.S)
    around, decls, part = [], [], ""
    out = []

    def declare():
        name, colon, value = part.partition(":")
        if colon:
            decls[-1].append((name.strip(), " ".join(value.split())))

    # A string or url(…) whole, so a brace or semicolon in it ends nothing.
    for token in re.findall(r'"[^"]*"|\'[^\']*\'|[{};]|[^{};"\']+', text):
        if token == "{":
            around.append(" ".join(part.split()))
            decls.append([])
            part = ""
        elif token == "}":
            declare()
            part = ""
            selector, own = around.pop(), decls.pop()
            if own:
                out.append((tuple(around), selector, own))
        elif token == ";":
            if decls:
                declare()
            part = ""
        else:
            part += token
    assert not around, f"unclosed: {around}"
    return out


@pytest.fixture(scope="module")
def look_rules():
    return [rule for name in SHEETS for rule in css_rules((PUBLIC / name).read_text(encoding="utf-8"))]


def look_colours(rules, dark):
    """The variables of :root, in dark with the dark block's over them."""
    found = {}
    for around, selector, decls in rules:
        if ":root" in selector.split(", ") and (not around or dark and around == ("@media screen and (prefers-color-scheme: dark)",)):
            found.update(d for d in decls if d[0].startswith("--"))
    return found


def test_every_variable_used_is_defined(look_rules):
    decls = [d for _, _, own in look_rules for d in own]
    defined = {prop for prop, _ in decls if prop.startswith("--")}
    used = {name for _, value in decls for name in re.findall(r"var\(\s*(--[\w-]+)", value)}
    assert used - defined - set(SET_FROM_JS) == set(), "no such variable: the rule has no value"
    for name, script in SET_FROM_JS.items():
        assert name in used - defined and name in (PUBLIC / script).read_text(encoding="utf-8"), f"{name}: take it off the list"


# ── Sizes and corners ────────────────────────────────────────────────────────

def test_the_steps_are_the_scales(look_rules):
    root = look_colours(look_rules, dark=False)
    assert {name: root.get(name) for name in STEPS} == STEPS
    named = {n for n in root if re.match(r"--(text|radius)-", n)} - set(STEPS) - OTHER_SIZES
    assert named == {"--text-tab", "--text-tab-count", "--text-w"}, "a new size or corner: take a step"


def test_every_text_size_and_corner_is_a_step_or_a_named_exception(look_rules):
    size = {f"var({n})" for n in STEPS if n.startswith("--text")} | {f"var({n})" for n in OTHER_SIZES}
    corner = {f"var({n})" for n in STEPS if n.startswith("--radius")} | {"0", "50%"}
    off = []
    for _, selector, decls in look_rules:
        if selector == "@font-face":
            continue
        for prop, value in decls:
            value = value.removesuffix("!important").strip()
            if prop == "font-size":
                fits = value in size or value in ("0", "inherit") or re.fullmatch(r"[\d.]+em", value)
            elif prop == "font":
                # The shorthand's size: the one part with a unit or a variable before the family.
                fits = value == "inherit" or any(re.search(rf"(^| ){re.escape(s)}(/| )", value) for s in size)
            elif re.fullmatch(r"border(-[a-z]+)*-radius", prop):
                fits = all(p in corner for p in value.split())
            else:
                continue
            if not fits:
                off.append((selector, value))
    assert set(off) - set(OFF_THE_SCALE) == set(), "off the scale: take a step (--text-…, --radius-…)"
    assert set(OFF_THE_SCALE) - set(off) == set(), "an exception that is gone: take it off the list"


# ── What is filled with the accent ───────────────────────────────────────────

FILLS = ("--btn-primary", "--accent", "--link")
INKS = ("var(--btn-primary-fg)", "var(--bg)")   # what is dark on dark's light accent


def test_the_filled_buttons_ground_is_the_accent(look_rules):
    """So it may be text, a frame or a ring too. The rule before, that it is a
    ground and nothing else, was for a dark mode whose button was a dark green
    (2.5:1 as a ring); its accent is a light mint now, for both."""
    for dark in (False, True):
        names = look_colours(look_rules, dark)
        assert names["--btn-primary"] == names["--accent"] == names["--link"]


def test_text_on_the_accent_has_the_ink_made_for_it(look_rules):
    """Dark on the light mint, white or paper on the light mode's green: a
    colour written out (white) is right in one of them only."""
    bare = set()
    for _, selector, decls in look_rules:
        own = dict(decls)
        ground = own.get("background", own.get("background-color", ""))
        if any(ground.startswith(f"var({fill})") for fill in FILLS) and own.get("color") not in INKS \
                and not selector.endswith(("::before", "::after")):
            bare.add(selector)
    assert bare - set(FILLED_WITHOUT_TEXT) == set(), "give it --btn-primary-fg, or say on the list why it has no text"
    assert set(FILLED_WITHOUT_TEXT) - bare == set(), "changed since: take it off the list"


def test_the_focus_ring_shows_on_what_the_accent_fills(look_rules):
    """The browser's ring takes the accent, which is the ground there: these
    have one inside, in the ink they are filled for."""
    filled = {selector.removesuffix(":hover") for _, selector, decls in look_rules
              if dict(decls).get("color") in INKS and "::" not in selector
              and any(dict(decls).get("background", "").startswith(f"var({fill})") for fill in FILLS)}
    # The ring's rule is one :is(…):focus-visible.
    [(ringed, ring)] = [(selector, dict(decls)) for _, selector, decls in look_rules
                        if "var(--btn-primary-fg)" in dict(decls).get("outline", "")]
    named = {s.removesuffix(":hover") for s in re.fullmatch(r":is\((.+)\):focus-visible", ringed)[1].split(", ")}
    assert ring["outline"].startswith("2px solid") and int(ring["outline-offset"].removesuffix("px")) <= -2
    assert filled - NEVER_FOCUSED - named == set(), "add it to the ring's rule, or to the list if nothing focuses it"
    assert (named | NEVER_FOCUSED) - filled == set(), "no longer filled: take it off the rule or the list"


def test_a_fields_frame_is_the_fields_own(look_rules):
    """--field-border around what one types into or picks from, --border around
    everything else (a file field's own button is a button)."""
    field = re.compile(r"(^|[\s:(,>])(input|select|textarea)\b|-textarea\b|#modal-(filter|sort|where)\b"
                       r"|\.(chip-input|pick|task-prop|date-trigger|task-comment-open|zv-box-raw)$")
    wrong = [(selector, value) for _, selector, decls in look_rules for prop, value in decls
             if prop in ("border", "border-color") and "::" not in selector and ":hover" not in selector
             and ("var(--border)" if field.search(selector) else "var(--field-border)") in value]
    assert wrong == []


def diagram_colours():
    """(the function of js/figures.js that gives Mermaid its colours, the
    variables what is numbered takes in turn)."""
    script = (PUBLIC / "js/figures.js").read_text(encoding="utf-8")
    body = script[script.index("function diagramColours("):script.index("const MERMAID_CODE")]
    return body, re.findall(r"'(--[\w-]+)'", re.search(r"const turns = \[(.+?)\]", body)[1])


@pytest.mark.parametrize("dark", [False, True], ids=["light", "dark"])
def test_what_the_diagrams_read_is_plain_hex(look_rules, dark):
    """Mermaid computes with its colours, so js/figures.js may read only #hex."""
    read = set(re.findall(r"'(--[\w-]+)'", diagram_colours()[0]))
    names = look_colours(look_rules, dark)

    def plain(value):
        inner = re.fullmatch(r"var\((--[\w-]+)\)", value)
        return plain(names[inner[1]]) if inner else bool(re.fullmatch(r"#[0-9a-f]{6}", value))
    assert read and {name for name in read if not plain(names[name])} == set()


# ── Opacities ────────────────────────────────────────────────────────────────

def test_every_opacity_is_on_the_list(look_rules):
    thinned = {(selector, value) for around, selector, decls in look_rules for prop, value in decls
               if prop == "opacity" and value != "1" and not any(a.startswith("@keyframes") for a in around)}
    assert thinned - set(OPACITIES) == set(), "text takes --muted, not an opacity; anything else its reason on the list"
    assert set(OPACITIES) - thinned == set(), "an opacity that is gone: take it off the list"


# ── Contrast ─────────────────────────────────────────────────────────────────

def css_colour(value, names):
    """(r, g, b, alpha) of a value: #hex, rgba(), transparent, var(), color-mix()."""
    value = re.sub(r"var\((--[\w-]+)\)(?=%?, )", lambda m: names[m[1]], value) if value.startswith("color-mix") else value
    if m := re.fullmatch(r"var\((--[\w-]+)\)", value):
        return css_colour(names[m[1]], names)
    if value == "transparent":
        return 0, 0, 0, 0
    if m := re.fullmatch(r"#([0-9a-f]{3}|[0-9a-f]{6})", value):
        h = m[1] if len(m[1]) == 6 else "".join(c * 2 for c in m[1])
        return *(int(h[i:i + 2], 16) for i in (0, 2, 4)), 1
    if m := re.fullmatch(r"rgba\(([\d.]+), ([\d.]+), ([\d.]+), ([\d.]+)\)", value):
        return tuple(float(part) for part in m.groups())
    m = re.fullmatch(r"color-mix\(in srgb, (.+) ([\d.]+)%, (.+)\)", value)
    assert m, f"a colour this test can't read: {value}"
    one, two, share = css_colour(m[1], names), css_colour(m[3], names), float(m[2]) / 100
    alpha = one[3] * share + two[3] * (1 - share)
    return *((a * one[3] * share + b * two[3] * (1 - share)) / alpha for a, b in zip(one[:3], two[:3])), alpha


def laid_on(top, ground):
    return *(a * top[3] + b * (1 - top[3]) for a, b in zip(top[:3], ground[:3])), 1


def contrast(one, two):
    """WCAG 2's ratio."""
    def light(colour):
        r, g, b = (c / 12.92 if c <= .04045 else ((c + .055) / 1.055) ** 2.4 for c in (v / 255 for v in colour[:3]))
        return .2126 * r + .7152 * g + .0722 * b
    a, b = sorted((light(one), light(two)))
    return (b + .05) / (a + .05)


# What lies under everything: the paper, a sidebar and the sheet, all opaque;
# and what is laid on them, some of it see-through in dark.
UNDER = ("--bg", "--nav-bg", "--surface")
ON_IT = ("--field", "--btn-bg", "--code-bg", "--picked", "--row-picked")
TEXTS = ("--fg", "--btn-fg", "--muted", "--link", "--link-hover", "--accent", "--link-missing", "--due", "--overdue",
         "--warning-text", "--sharing-text", "--start-today", "--start-later", "--over-limit", "--unplan",
         "--importance-high", "--wontdo")
CALLOUTS = ("note", "tip", "important", "warning", "caution")
CARD_TINTS = (("--overdue", 8), ("--due-today", 7), ("--due-soon", 5), ("--due-upcoming", 4))   # tasks.css .task-urg-…
NOTICES = (("--error-text", "--error-bg"), ("--conflict-text", "--conflict-bg"),
           ("--diff-add-text", "--diff-add-bg"), ("--diff-del-text", "--diff-del-bg"))


@pytest.mark.parametrize("dark", [False, True], ids=["light", "dark"])
def test_the_listed_pairs_of_colours_have_their_contrast(look_rules, dark):
    names = look_colours(look_rules, dark)
    faint = []

    def pair(what, text, ground, least=4.5):
        ratio = contrast(laid_on(text, ground), ground)
        if ratio < least:
            faint.append(f"{what}: {ratio:.2f}, under {least}")

    def colour(value):
        return css_colour(f"var({value})" if value.startswith("--") else value, names)

    for ground in ("--btn-primary", "--btn-primary-hover"):
        pair(f"a filled button's word on {ground}", colour("--btn-primary-fg"), colour(ground))
    # A field's frame lies on its own ground, on the sheet. 2:1 is under the 3:1
    # WCAG asks for a control's edge: Gernot's choice (2026-12-22).
    field = laid_on(colour("--field"), colour("--surface"))
    frame = laid_on(colour("--field-border"), field)
    pair("a field's frame on the field", frame, field, 2)
    pair("a field's frame on the sheet", frame, colour("--surface"), 2)
    for turn in (*diagram_colours()[1], "--muted", "--overdue"):   # the last two: a gantt's done and critical
        pair(f"a diagram's word on {turn}", colour("--btn-primary-fg"), colour(turn))
    pair("#111 on the hit jumped to", colour("#111"), colour("--hit-current"))
    for under in UNDER:
        base = colour(under)
        assert base[3] == 1, f"{under} lies under everything"
        pair(f"{under} as text on the accent", base, colour("--accent"))
        for name in (None, *ON_IT):
            on, where = (laid_on(colour(name), base), f"{name} on {under}") if name else (base, under)
            for text in TEXTS:
                pair(f"{text} on {where}", colour(text), on)
            pair(f"a muted sign at .8 on {where}", (*colour("--muted")[:3], .8), on, 3)
        for kind in CALLOUTS:
            on = laid_on(colour(f"color-mix(in srgb, var(--callout-{kind}) var(--callout-tint), transparent)"), base)
            for text in ("--fg", "--muted", "--link", "--link-hover", "--link-missing", f"--callout-{kind}"):
                pair(f"{text} in a {kind} on {under}", colour(text), on)
        pair(f"--fg in a search's hit on {under}", colour("--fg"), laid_on(colour("--hit-ground"), base))
        for text, ground in NOTICES:
            pair(f"{text} on {ground} on {under}", colour(text), laid_on(colour(ground), base))
        for share in (18, 28):   # the Sharing chip, and under the pointer
            chip = laid_on(colour(f"color-mix(in srgb, var(--sharing) {share}%, transparent)"), base)
            pair(f"--sharing-text on its chip at {share}% on {under}", colour("--sharing-text"), chip)
    for text in (*(t for t in names if t.startswith("--code-") and t != "--code-bg"), "--fg"):
        pair(f"{text} in code", colour(text), colour("--code-bg"))
    chosen = laid_on(colour("--row-picked"), colour("--code-bg"))
    for text in ("--fg", "--link"):
        pair(f"{text}, a task chip's title with its card open", colour(text), chosen)
    for text, ground in NOTICES[2:]:
        pair(f"{text} in code", colour(text), laid_on(colour(ground), colour("--code-bg")))
    # A task's card, plain, tinted by its deadline, selected.
    card = colour(card_ground(look_rules, dark))
    for tint, share in ((None, 0), *CARD_TINTS):
        on = laid_on((*colour(tint)[:3], share / 100), card) if tint else card
        for ground, where in ((on, "a card"), (laid_on(colour("--row-picked"), on), "a selected card")):
            for text in TEXTS:
                pair(f"{text} on {where} tinted {tint}", colour(text), ground)
    assert faint == []


def card_ground(rules, dark):
    """A sheet's --card-bg: the last one set for it."""
    media = "(prefers-color-scheme: dark)"
    return [value for around, selector, decls in rules for prop, value in decls
            if prop == "--card-bg" and ".sheet" in selector and (dark or not any(media in a for a in around))][-1]
