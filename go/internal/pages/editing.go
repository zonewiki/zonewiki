// Who else is editing a page (Several editors in docs/spec/editor.md):
// whose editors of a page asked lately whether it changed (the editor's
// poll, POST /api/page-hash), on which section and in which line, kept in
// memory only.

package pages

import (
	"slices"
	"strings"
	"sync"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// editingFor: how long an editor's poll counts as its user editing the
// page. The poll asks every 2 s, but only while the editor is used
// (whileUsed): a reader who pauses asks nothing, so the window is for
// those pauses, not a few polls.
const editingFor = 30 * time.Second

// editingCap: past this many pages with an editor noted, the whole map is
// swept of the entries older than editingFor (a slug's own are on each
// call for it).
const editingCap = 1000

// editingSectionMax: the runes of a section's heading kept, a heading
// sent by the editor, not read from the page.
const editingSectionMax = 120

// editingLineDigits: the most digits of a line an editor sends (at).
const editingLineDigits = 6

// EditingUser: someone else with a page's editor open (editingNow): their
// name, the heading text of the section they edit ("" for the whole
// page), and, told to an editor of the page alone (EditingAt), the
// 0-based line their caret is in, in the asker's frame (nil: none).
type EditingUser struct {
	Name    string `json:"name"`
	Section string `json:"section,omitempty"`
	Line    *int   `json:"line,omitempty"`
}

// editingSeen: when a user's editor of a page last asked, its section,
// and the page line its caret was in (-1: none) at the page's hash then.
type editingSeen struct {
	section string
	at      time.Time
	line    int
	hash    string
}

// editingFrame: the lines of a page an editor holds, from the page's
// line first, n of them: the whole page, or a section's lines.
type editingFrame struct{ first, n int }

// editingMap: who edits which page (Pages.editing), by slug and user, under
// its own lock, never the pages lock.
type editingMap struct {
	sync.Mutex
	by map[string]map[string]editingSeen
}

// SeenEditing: rq's user has slug's editor open at now, on the section
// whose heading line is h, as the editor sends it, in page, the page's
// text as it stands: its heading's text is kept (sectionHeading), cut to
// editingSectionMax runes; "" (the whole page) where h is "" or heads no
// section of page, so a section told is always one of the page's. Its
// caret is in line at of its frame (the whole page, or with inSection,
// the editor holding a section, the one h heads), noted as a line of
// page where held, the hash of the editor's text, is page's
// (editingLine); else none.
// Noted only for a signed-in user who may write the page, not a visitor,
// not in sharing mode; nothing else is noted, and a check that fails
// notes nothing.
func (pg *Pages) SeenEditing(rq *shared.Req, slug, page, h string, inSection bool, held, at string, now time.Time) {
	user, ok := editingAsker(rq)
	if !ok || !pg.CanWrite(user, slug) {
		return
	}
	section := sectionHeading(page, h)
	if r := []rune(section); len(r) > editingSectionMax {
		section = string(r[:editingSectionMax])
	}
	line, hash := editingLine(page, h, inSection, held, at)
	ed := &pg.editing
	ed.Lock()
	defer ed.Unlock()
	if ed.by == nil {
		ed.by = map[string]map[string]editingSeen{}
	}
	if ed.by[slug] == nil && len(ed.by) >= editingCap {
		for s := range ed.by {
			ed.pruneLocked(s, now)
		}
	}
	if ed.by[slug] == nil {
		ed.by[slug] = map[string]editingSeen{}
	}
	ed.by[slug][user.Name] = editingSeen{section: section, at: now, line: line, hash: hash}
}

// LeftEditing: rq's user left slug's editor (its save on leaving, or
// Done): no longer told as editing it.
func (pg *Pages) LeftEditing(rq *shared.Req, slug string) {
	user, ok := editingAsker(rq)
	if !ok {
		return
	}
	ed := &pg.editing
	ed.Lock()
	defer ed.Unlock()
	delete(ed.by[slug], user.Name)
	if len(ed.by[slug]) == 0 {
		delete(ed.by, slug)
	}
}

// editingNow: who else than rq's user has slug's editor open, seen within
// editingFor of now, by name, without their lines. Told only a signed-in
// user who sees the page, never a visitor or in sharing mode; nil where
// nothing is told.
func (pg *Pages) editingNow(rq *shared.Req, slug string, now time.Time) []EditingUser {
	user, ok := editingAsker(rq)
	if !ok || !pg.CanSee(user, slug) {
		return nil
	}
	return pg.editing.others(user.Name, slug, now, nil)
}

// EditingAt: editingNow's list for the editor of slug that asks, rq's,
// with each other's line in its frame, page's whole text or, with
// inSection, the section whose heading line is h (found once): only a line noted at page's hash,
// page the text as it stands, and inside that frame. Lines are told only
// to who may be noted (SeenEditing: may write the page); where a check
// fails or the section isn't there once, no lines, never the page's.
func (pg *Pages) EditingAt(rq *shared.Req, slug, page, h string, inSection bool, now time.Time) []EditingUser {
	user, ok := editingAsker(rq)
	if !ok || !pg.CanSee(user, slug) {
		return nil
	}
	if !pg.CanWrite(user, slug) {
		return pg.editing.others(user.Name, slug, now, nil)
	}
	frame, found := frameOf(page, h, inSection)
	if !found {
		return pg.editing.others(user.Name, slug, now, nil)
	}
	hash := mdtext.ContentHash(page)
	return pg.editing.others(user.Name, slug, now, func(seen editingSeen) *int {
		if seen.line < 0 || seen.hash != hash || seen.line < frame.first || seen.line >= frame.first+frame.n {
			return nil
		}
		line := seen.line - frame.first
		return &line
	})
}

// IsEditingNow: whether name has slug's editor open now, as rq's user is
// told it (editingNow).
func (pg *Pages) IsEditingNow(rq *shared.Req, slug, name string, now time.Time) bool {
	return slices.ContainsFunc(pg.editingNow(rq, slug, now), func(e EditingUser) bool { return e.Name == name })
}

// others: who else than name has slug's editor open, seen within
// editingFor of now, sorted by name, each with the line lineOf tells of
// them (none where lineOf is nil); nil where no one. Takes ed's lock.
func (ed *editingMap) others(name, slug string, now time.Time, lineOf func(editingSeen) *int) []EditingUser {
	ed.Lock()
	defer ed.Unlock()
	ed.pruneLocked(slug, now)
	var others []EditingUser
	for other, seen := range ed.by[slug] {
		if other == name {
			continue
		}
		e := EditingUser{Name: other, Section: seen.section}
		if lineOf != nil {
			e.Line = lineOf(seen)
		}
		others = append(others, e)
	}
	slices.SortFunc(others, func(a, b EditingUser) int { return strings.Compare(a.Name, b.Name) })
	return others
}

// pruneLocked: slug's entries seen longer than editingFor before now (or
// after it: a clock set back) dropped, and slug with them when none is
// left. Under ed's lock.
func (ed *editingMap) pruneLocked(slug string, now time.Time) {
	for name, seen := range ed.by[slug] {
		if age := now.Sub(seen.at); age < 0 || age > editingFor {
			delete(ed.by[slug], name)
		}
	}
	if len(ed.by[slug]) == 0 {
		delete(ed.by, slug)
	}
}

// editingAsker: rq's user, where who edits may be noted or told: a request,
// a named user, not a visitor, not in sharing mode.
func editingAsker(rq *shared.Req) (user access.Asker, ok bool) {
	if rq == nil || rq.Sharing {
		return user, false
	}
	user = rq.Who()
	return user, user.Name != "" && user.Name != store.Visitor
}

// sectionHeading: the text of the heading of page's section whose
// heading line is h, as a section's editor sends it (render.FindSection,
// as its saves find it), without inline marks ("## **Setup**", or a
// setext "Setup" over its underline, give "Setup"); "" where page has no
// such section once (a line made up, a section gone or doubled).
func sectionHeading(page, h string) string {
	if h == "" {
		return ""
	}
	_, start, end, ok := render.FindSection(page, 0, render.HeadingKey(h))
	if !ok {
		return ""
	}
	headings := render.HeadingsIn(mdtext.RuneSlice(page, start, end))
	if len(headings) == 0 {
		return ""
	}
	return mdtext.PlainHeading(headings[0].Text)
}

// editingLine: the page line an editor's caret is in, its line at (1 to
// editingLineDigits ASCII digits) of its frame (frameOf: page, or with
// inSection the section h heads, found once), with page's hash; -1 and no hash where
// held, the hash of the editor's text, isn't page's, at is no such line
// or the section isn't there once.
func editingLine(page, h string, inSection bool, held, at string) (int, string) {
	n := 0
	if at == "" || len(at) > editingLineDigits {
		return -1, ""
	}
	for _, c := range []byte(at) {
		if c < '0' || c > '9' {
			return -1, ""
		}
		n = n*10 + int(c-'0')
	}
	frame, found := frameOf(page, h, inSection)
	if !found || n >= frame.n {
		return -1, ""
	}
	hash := mdtext.ContentHash(page)
	if held != hash {
		return -1, ""
	}
	return frame.first + n, hash
}

// frameOf: the lines of page an editor holds: all of them for a whole
// page's editor (not inSection: it sends no h), else the section whose
// heading line h is (render.FindSection, as a save finds it), its
// trailing line ends trimmed as its editor holds it (editPage: "\r\n",
// so a CRLF page's blank lines too); false where page has no such
// section once, or h is "": a section's editor whose heading line was
// blanked holds a section, never the whole page.
func frameOf(page, h string, inSection bool) (editingFrame, bool) {
	if !inSection {
		return editingFrame{first: 0, n: strings.Count(page, "\n") + 1}, true
	}
	if h == "" {
		return editingFrame{}, false
	}
	_, start, end, ok := render.FindSection(page, 0, render.HeadingKey(h))
	if !ok {
		return editingFrame{}, false
	}
	body := strings.TrimRight(mdtext.RuneSlice(page, start, end), "\r\n")
	return editingFrame{first: strings.Count(mdtext.RuneSlice(page, 0, start), "\n"), n: strings.Count(body, "\n") + 1}, true
}
