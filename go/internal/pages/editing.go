// Who else is editing a page (Several editors in docs/spec/editor.md):
// whose editors of a page asked lately whether it changed (the editor's
// poll, GET /api/page-hash), and on which section, kept in memory only.

package pages

import (
	"slices"
	"strings"
	"sync"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// editingFor: how long an editor's poll counts as its user editing the
// page; the poll asks every 5 s while the editor is used.
const editingFor = 30 * time.Second

// editingCap: past this many pages with an editor noted, the whole map is
// swept of the entries older than editingFor (a slug's own are on each
// call for it).
const editingCap = 1000

// editingSectionMax: the runes of a section's heading kept, a heading
// sent by the editor, not read from the page.
const editingSectionMax = 120

// EditingUser: someone else with a page's editor open (EditingNow): their
// name, and the heading text of the section they edit ("" for the whole
// page).
type EditingUser struct {
	Name    string `json:"name"`
	Section string `json:"section,omitempty"`
}

// editingSeen: when a user's editor of a page last asked, and its section.
type editingSeen struct {
	section string
	at      time.Time
}

// editingMap: who edits which page (Pages.editing), by slug and user, under
// its own lock, never the pages lock.
type editingMap struct {
	sync.Mutex
	by map[string]map[string]editingSeen
}

// SeenEditing: rq's user has slug's editor open at now, on the section
// whose heading line is heading, as the editor sends it ("" the whole
// page; its text is kept, cut to editingSectionMax runes). Noted only for a
// signed-in user who may write the page, not a visitor, not in sharing
// mode; nothing else is noted, and a check that fails notes nothing.
func (pg *Pages) SeenEditing(rq *shared.Req, slug, heading string, now time.Time) {
	user, ok := editingAsker(rq)
	if !ok || !pg.CanWrite(user, slug) {
		return
	}
	section := headingText(heading)
	if r := []rune(section); len(r) > editingSectionMax {
		section = string(r[:editingSectionMax])
	}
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
	ed.by[slug][user.Name] = editingSeen{section, now}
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

// EditingNow: who else than rq's user has slug's editor open, seen within
// editingFor of now, by name. Told only a signed-in user who sees the page,
// never a visitor or in sharing mode; nil where nothing is told.
func (pg *Pages) EditingNow(rq *shared.Req, slug string, now time.Time) []EditingUser {
	user, ok := editingAsker(rq)
	if !ok || !pg.CanSee(user, slug) {
		return nil
	}
	ed := &pg.editing
	ed.Lock()
	defer ed.Unlock()
	ed.pruneLocked(slug, now)
	var others []EditingUser
	for name, seen := range ed.by[slug] {
		if name != user.Name {
			others = append(others, EditingUser{name, seen.section})
		}
	}
	slices.SortFunc(others, func(a, b EditingUser) int { return strings.Compare(a.Name, b.Name) })
	return others
}

// IsEditingNow: whether name has slug's editor open now, as rq's user is
// told it (EditingNow).
func (pg *Pages) IsEditingNow(rq *shared.Req, slug, name string, now time.Time) bool {
	return slices.ContainsFunc(pg.EditingNow(rq, slug, now), func(e EditingUser) bool { return e.Name == name })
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

// headingText: the text of the heading line h ("## Setup" gives "Setup"),
// as a section's editor sends it; "" for a line that isn't one.
func headingText(h string) string {
	line, _, _ := strings.Cut(h, "\n")
	t := strings.TrimSpace(line)
	if !strings.HasPrefix(t, "#") {
		return ""
	}
	t = strings.TrimSpace(strings.TrimLeft(t, "#"))
	if i := strings.LastIndexFunc(t, func(r rune) bool { return r != '#' }); i >= 0 && strings.HasSuffix(t[:i+1], " ") {
		t = strings.TrimSpace(t[:i+1]) // a closing sequence of #s
	}
	return t
}
