"""The look's scale (Styling guidelines in docs/spec/rendering.md), read from
the stylesheets, no browser: every text size and corner is one of the few
steps or an exception named here with its reason, --btn-primary is a filled
button's ground and nothing else, every var() names a variable that is
defined, every opacity is on a list with its reason, and the pairs of colours
listed here (:root's text colours on its grounds, the callouts, a search's
hit, the Sharing chip) have the contrast they need, light and dark. A colour
written out in a rule, one set anew inside a part of the page, and what an
opacity leaves of a contrast are not measured.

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
    "--radius-s": "4px", "--radius-m": "8px", "--radius-l": "12px", "--radius-round": "999px",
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
    (".edit-bar", "10px 10px 0 0"): "the card's 12px less its ring",
    (".tasks-places-group", "var(--places-radius)"): "worked out from the pill's height",
    (".tasks-places.more-before::before", "var(--places-radius) 0 0 var(--places-radius)"): "the same capsule's end",
    (".tasks-places.more-after::after", "0 var(--places-radius) var(--places-radius) 0"): "the same capsule's end",
}

# --btn-primary where it isn't a filled button's ground: (selector, property)
# and who changes it. Empty once the redesign's task rows (L5) are in; then
# this list goes.
L4_TABS = "L4: a chosen tab, sort or date turns neutral"
L5_ROWS = "L5: the task rows and chips get their own colours"
FILL_AS_TEXT = {
    (".view-tabs", "border"): L4_TABS,
    (".view-tabs button + button", "border-left"): L4_TABS,
    (".view-tabs button:hover", "background"): L4_TABS,
    (".tasks-toolbar select.tasks-sort--on", "border-color"): L4_TABS,
    (".tasks-toolbar select.tasks-sort--on", "background-color"): L4_TABS,
    (".tasks-datepicker .dp-quick-btn.dp-selected", "border-color"): L4_TABS,
    (".task-ref-due.due-today", "color"): L5_ROWS,
    (".board-day-divider.board-drop-over", "border-color"): L5_ROWS,
    (".board-day-divider.board-drop-over", "color"): L5_ROWS,
    (".board-day-divider.board-drop-over", "background"): L5_ROWS,
    (".task-drag-chip", "border"): L5_ROWS,
    (".task-item.task-drag-over", "border-color"): L5_ROWS,
    (".task-item.task-drag-over", "box-shadow"): L5_ROWS,
    (".task-item:is(.task-drop-before, .task-drop-after)::before", "background"): L5_ROWS,
    (".task-item.task-selected", "outline"): L5_ROWS,
    (".task-item.task-selected", "box-shadow"): L5_ROWS,
    (".task-due.task-due-today", "color"): L5_ROWS,
    (".task-subtasks-done", "color"): L5_ROWS,
}

# Variables no stylesheet defines: what sets them.
SET_FROM_JS = {"--edit-bar-shift": "js/editor.js"}

# Every opacity under 1 (outside @keyframes): (selector, value) and why. Text
# takes --muted instead; what a later piece of the redesign changes names it.
DISABLED = "can't be used now"
DRAGGED = "being dragged"
FADES = "on its way out"
HOVER = "a sign shown only under the pointer or with the focus"
SIGN = "a sign that keeps 3:1"
L3_SIGNS = "L3: signs on a page and a slide"
L5_DIMMED = "L5: rows, marks and dates are muted instead"
OPACITIES = {
    (".tldr-toggle", "0"): "a checkbox its label stands for",
    (":is(.page-header, .page-content) :is(.heading-link, .heading-discuss)", "0"): HOVER,
    (":is(h1, h2, h3):hover > :is(.heading-link, .heading-discuss)", ".7"): HOVER,
    (".page-content .section-fold", "0"): HOVER,
    (":is(h2, h3):hover > .section-fold, .section-folded .section-fold", ".7"): SIGN,
    (".import-page .btn:disabled", ".6"): DISABLED,
    (".wikilink-private::after", ".6"): L3_SIGNS,
    (".wikilink-group::after", ".6"): L3_SIGNS,
    (".wikilink-shared-new::after", ".6"): L3_SIGNS,
    (".search-mode::before", ".6"): "a dot, the word beside it says the same",
    ('.search-mode[data-state="indexing"]::before', ".45"): "a dot, the word beside it says the same",
    (".changed-fading", "0"): FADES,
    (".zv-toolbar .fmt-btn:disabled", ".4"): DISABLED,
    ('.version-nav [aria-disabled="true"]', ".4"): DISABLED,
    (".pres-edit-btn", ".2"): L3_SIGNS,
    (".pres-edit-btn:hover", ".85"): L3_SIGNS,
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
        if selector == ":root" and (not around or dark and around == ("@media screen and (prefers-color-scheme: dark)",)):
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


# ── The accent's two colours ─────────────────────────────────────────────────

def test_the_filled_buttons_green_is_only_a_ground(look_rules):
    fill = "var(--btn-primary)"
    other = set()
    for _, selector, decls in look_rules:
        # The filled ground, plain or under a sign (a tick), and its own frame.
        grounds = [v for p, v in decls if p in ("background", "background-color") and v.startswith(fill)]
        for prop, value in decls:
            if fill in value and value not in grounds and not (grounds and prop == "border-color"):
                other.add((selector, prop))
    assert other - set(FILL_AS_TEXT) == set(), "text, frames, rings and dots take --accent"
    assert set(FILL_AS_TEXT) - other == set(), "changed since: take it off the list"


# ── Opacities ────────────────────────────────────────────────────────────────

def test_every_opacity_is_on_the_list(look_rules):
    thinned = {(selector, value) for around, selector, decls in look_rules for prop, value in decls
               if prop == "opacity" and value != "1" and not any(a.startswith("@keyframes") for a in around)}
    assert thinned - set(OPACITIES) == set(), "text takes --muted, not an opacity; anything else its reason on the list"
    assert set(OPACITIES) - thinned == set(), "an opacity that is gone: take it off the list"


# ── Contrast ─────────────────────────────────────────────────────────────────

def css_colour(value, names):
    """(r, g, b, alpha) of a value: #hex, transparent, var(), color-mix()."""
    if m := re.fullmatch(r"var\((--[\w-]+)\)", value):
        return css_colour(names[m[1]], names)
    if value == "transparent":
        return 0, 0, 0, 0
    if m := re.fullmatch(r"#([0-9a-f]{3}|[0-9a-f]{6})", value):
        h = m[1] if len(m[1]) == 6 else "".join(c * 2 for c in m[1])
        return *(int(h[i:i + 2], 16) for i in (0, 2, 4)), 1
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


GROUNDS = ("--bg", "--surface", "--btn-bg", "--picked", "--row-picked")
TEXTS = ("--fg", "--muted", "--link", "--accent", "--link-missing", "--due", "--overdue", "--warning-text", "--sharing-text")
CALLOUTS = ("note", "tip", "important", "warning", "caution")


@pytest.mark.parametrize("dark", [False, True], ids=["light", "dark"])
def test_the_listed_pairs_of_colours_have_their_contrast(look_rules, dark):
    names = look_colours(look_rules, dark)
    faint = []

    def pair(what, text, ground, least=4.5):
        ratio = contrast(laid_on(text, ground), ground)
        if ratio < least:
            faint.append(f"{what}: {ratio:.2f}, under {least}")

    def colour(value):
        return css_colour(value, names)

    for ground in GROUNDS:
        on = colour(f"var({ground})")
        for text in TEXTS:
            pair(f"{text} on {ground}", colour(f"var({text})"), on)
        pair(f"a muted sign at .8 on {ground}", (*colour("var(--muted)")[:3], .8), on, 3)
    for ground in ("--btn-primary", "--btn-primary-hover"):
        pair(f"a filled button's word on {ground}", colour("var(--btn-primary-fg)"), colour(f"var({ground})"))
    for under in ("--surface", "--bg"):
        base = colour(f"var({under})")
        for kind in CALLOUTS:
            on = laid_on(colour(f"color-mix(in srgb, var(--callout-{kind}) 8%, transparent)"), base)
            for text in ("--fg", "--link", "--link-missing", f"--callout-{kind}"):
                pair(f"{text} in a {kind} on {under}", colour(f"var({text})"), on)
        pair(f"--fg in a search's hit on {under}", colour("var(--fg)"), laid_on(colour("var(--hit-ground)"), base))
        for share in (18, 28):   # the Sharing chip, and under the pointer
            chip = laid_on(colour(f"color-mix(in srgb, var(--sharing) {share}%, transparent)"), base)
            pair(f"--sharing-text on its chip at {share}% on {under}", colour("var(--sharing-text)"), chip)
    assert faint == []
