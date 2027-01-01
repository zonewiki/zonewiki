// The sidebar and the phone's bar: whose lines they have, where each goes and
// what it is called, and which is the view's; drawn by
// templates/partials/sidebar.html and modules.html.

package web

import (
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/spaces"
	"zonewiki/internal/store"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/wiki"
)

// sidebar: a view's lines of Zonewiki's modules: the wiki, the made spaces,
// your private spaces, the tasks and the notes, a field for each kind, nil
// where its reader has none. The sidebar (sidebar.html) and the phone's bar
// (modules.html action_bar) are both drawn from it, each in its own order.
// Every view names the module it belongs to (<body data-module>, currentPlace);
// the matching links are aria-current, and js/actions.js makes "New" create
// that module's kind.
type sidebar struct {
	Wiki    *wikiLine // nil for who isn't in the main space too: the logo alone, still leading to /, which takes them to their personal space's home (Server.home)
	Spaces  *spacesLine
	Private *privateLine
	More    *moreMenu // the spaces' beyond their lines; the sidebar's alone, not the bar's, nil for a visitor
	Tasks   *tasksLine
	Notes   *notesLine
	Account bool // the user menu, everyone's but a public wiki's visitor's, whose line stands in no section
	Apart   bool // they have private spaces: the bar sets their tools (Tasks, Notes) apart from the pages
	Folded  foldedSections
}

// foldedSections: the sections of the sidebar of which this browser shows only
// the line of the view (foldCookie).
type foldedSections struct{ Spaces, Tasks bool }

// wikiLine: the main space's. Title: the space's (Wiki where its file sets
// none); the bar keeps the word Wiki.
type wikiLine struct {
	Current bool
	Title   string
}

// spacesLine: the made spaces'. With one space it leads to its home and is
// called by its title (Name); with several they have lines of their own
// (Lines), and it is the strip's icon alone, which opens Menu. The bar's tab
// goes to /spaces then.
type spacesLine struct {
	Current   bool
	Elsewhere bool // the view is of a space the sidebar doesn't name (an archived one): the line called by another isn't current, the tab is
	Strip     bool // the strip's icon alone: where the names show, the spaces have Lines, or none (pins of others)
	Href      string
	Name      string
	Tip       string // the tooltip: the one space and who sees it, or "Your spaces"
	Menu      spaceMenu
	Lines     []placeLine
}

// LineCurrent: the aria-current of the line in the sidebar (lineCurrent).
func (l spacesLine) LineCurrent() string {
	return lineCurrent(l.Current && !l.Elsewhere, l.Lines)
}

// privateLine: the default private space's (the personal one), to /private,
// called by its label (Title). With another private space it opens Menu on the
// strip and the bar, and the others have lines of their own (Lines).
type privateLine struct {
	Current bool
	Title   string
	Menu    spaceMenu
	Lines   []placeLine
}

// LineCurrent: the aria-current of the line in the sidebar (lineCurrent).
func (l privateLine) LineCurrent() string { return lineCurrent(l.Current, l.Lines) }

// moreMenu: what a section of the sidebar has beyond its lines: the menu the ⋯ at
// its heading opens, with those that aren't pinned (Left), each to go to and, for
// who may, to pin, and its edit mode, with the pinned ones (Edits). The lists' menu is the strip's Tasks icon's
// too, which has them all (Switch; none without a list to switch to). Of: its key in the page; What: "space",
// "list"; Href: where both go without scripts. First: what
// stands first and apart, the private spaces without the default one, whose line always
// shows, or of the lists the view All tasks, the one that can go (rowAll). In each half the ticked ones come first, in
// their order. Unread: some may be missing, as their files can't be read; of a
// made space's file nobody is told, as on Spaces (SpacesUntold).
type moreMenu struct {
	Of, What, Title, Href string
	MayPin, Unread        bool
	Chosen                bool // they chose which have a line, be it none (lists: but who may not pin and has no pin)
	PinsUnread            bool // which spaces they pinned can't be read: nothing to choose until it can
	moreHalves
	Switch []switchRow
}

// switchRow: a view of the tasks in the lists' menu. Kept: its line is there to
// stay, one of the views' or a ticked list's (moreRow), so that only the strip's
// icon shows it; Counted: its counts too.
type switchRow struct {
	TaskPlace
	Kept, Counted bool
}

// switchRows: the switcher's rows as the Tasks page's row has them: the views
// but All tasks (their last), the pinned lists, the others, All tasks; none
// with no list to switch to. ticked: the lists edit mode has.
func (l *tasksLine) switchRows(lists []TaskPlace, ticked []string) []switchRow {
	if len(lists) == 0 && !l.More.Unread {
		return nil
	}
	var out []switchRow
	last := len(l.Views) - 1
	for _, p := range l.Views[:last] {
		p.Private = false // the Inbox, always yours, has no lock
		out = append(out, switchRow{p, true, true})
	}
	for _, p := range l.Pins {
		out = append(out, switchRow{p, true, true})
	}
	for _, p := range lists {
		if !p.Pinned {
			out = append(out, switchRow{p, slices.Contains(ticked, p.Key), false})
		}
	}
	return append(out, switchRow{l.Views[last], l.More.known(rowAll) == "" || l.More.First[0].Ticked, l.Views[last].Counts.Title != ""})
}

type moreHalves struct{ First, Rows []moreRow }

// moreRow: a space or a list in it. Key: what a pin of it names (a space's
// folder, as Watched.Pins keeps it; a list's place, TaskPlace.Key). Ticked: it
// is pinned or, while they never chose, has a line (withLines); with a Line but
// not Ticked it is the one on screen. Fixed: its place is, it can't be moved.
type moreRow struct {
	Key, Label, Href string
	Private          bool
	Group            string // a list's space, for its mark (TaskPlace.Group)
	Ticked, Line     bool
	Fixed            bool
}

// rowAll: the Key of All tasks, which is no list's (list:…).
const rowAll = "all"

// Count: how many there are in both halves.
func (h moreHalves) Count() int { return len(h.First) + len(h.Rows) }

// Left: those that aren't ticked, the one on screen too: it can be pinned.
func (m moreMenu) Left() moreHalves { return m.halves(false) }

// Ticked: the pinned ones, or while they never chose those with a line.
func (m moreMenu) Ticked() moreHalves { return m.halves(true) }

func (m moreMenu) halves(ticked bool) moreHalves {
	other := func(row moreRow) bool { return row.Ticked != ticked }
	return moreHalves{slices.DeleteFunc(slices.Clone(m.First), other), slices.DeleteFunc(slices.Clone(m.Rows), other)}
}

// Edits: there is a line to take away or to move, for who may.
func (m moreMenu) Edits() bool { return m.MayPin && m.Ticked().Count() > 0 }

// ManyLeft: the menu of those left needs a field that narrows it, as spaceMenu.Many.
func (m moreMenu) ManyLeft() bool { return m.Left().Count() > spacesFew }

// Many: the strip's menu needs a field that narrows it, as spaceMenu.Many.
func (m moreMenu) Many() bool { return len(m.Switch) > spacesFew }

// known: key where it has a row for it, else "".
func (m *moreMenu) known(key string) string {
	is := func(row moreRow) bool { return row.Key == key }
	if m != nil && (slices.ContainsFunc(m.First, is) || slices.ContainsFunc(m.Rows, is)) {
		return key
	}
	return ""
}

// moreRows: names as the rows row makes of them, the ticked ones first in their
// order.
func moreRows(names, ticked, lines []string, row func(name string) moreRow) []moreRow {
	var out []moreRow
	for _, name := range byRecent(names, ticked) {
		r := row(name)
		r.Ticked, r.Line = slices.Contains(ticked, name), slices.Contains(lines, name)
		out = append(out, r)
	}
	return out
}

// tasksLine: the tasks'. Href: the Tasks links', back to the view last shown;
// Counts: theirs. Under it, the same on every view: Views (My tasks, the Inbox,
// All tasks unless hidden; without a list All tasks alone), the pinned lists (Pins) with
// their counts, and those with a line without a pin (Lists).
type tasksLine struct {
	Current            bool
	Href               string
	Counts             wiki.TaskCounts
	Views, Pins, Lists []TaskPlace
	More               moreMenu
}

// notesLine: the quick notes'. Own: only the user sees them, so it has a lock.
type notesLine struct{ Current, Own bool }

// menuSpace: a space in a menu of them. Default: it is the default private
// space, which has a mark of its own.
type menuSpace struct {
	access.Choice
	Default bool
}

// spaceMenu: the menu the strip's or the phone's icon of several private or
// made spaces opens (js/chrome.js); without Items there is none.
type spaceMenu struct {
	Label string
	Items []menuSpace
}

// Many: the menu needs a field that narrows them, more than spacesFew.
func (m spaceMenu) Many() bool { return len(m.Items) > spacesFew }

// taskCountsTitle: the Tasks links' tooltip, "Tasks: 5 for today · 1
// overdue · 1 due today", in the page and in what refreshes it (apiDueCount).
// Not the news: that is Updates', counted on the bell.
func taskCountsTitle(c wiki.TaskCounts) string {
	var parts []string
	if c.Focus > 0 {
		parts = append(parts, store.Itoa(c.Focus)+" for today")
	}
	if c.Overdue > 0 {
		parts = append(parts, store.Itoa(c.Overdue)+" overdue")
	}
	if c.Today > 0 {
		parts = append(parts, store.Itoa(c.Today)+" due today")
	}
	if len(parts) == 0 {
		return "Tasks"
	}
	return "Tasks: " + strings.Join(parts, " · ")
}

// taskCountsOnce: taskCounts once per request, with its tooltip.
func (sv *Server) taskCountsOnce(rq *shared.Req) wiki.TaskCounts {
	if rq.Counts == nil {
		c := sv.taskCounts(rq)
		c.Title = taskCountsTitle(c)
		rq.Counts = &c
	}
	return *rq.Counts
}

// newTasksLine: the Tasks line, the lines under it and what else there is.
// All tasks has the counts where it is the first line (a viewer has no My
// tasks).
func (sv *Server) newTasksLine(rq *shared.Req, current bool) *tasksLine {
	counts := sv.taskCountsOnce(rq)
	counts.New = 0 // the news is Updates', on the bell
	line := &tasksLine{Current: current, Href: "/tasks", Counts: counts,
		More: moreMenu{Of: "lists", What: "list", Title: "Lists", Href: "/tasks", MayPin: sv.mayPinLists(rq), Chosen: sv.wk.Tasks.PinsChosen(rq.Who()),
			Unread: sv.wk.Tasks.ListsUnread(rq.Who()) != nil || sv.wk.Access.SpacesUntold(rq.Who())}}
	lists := sv.listPlaces(rq)
	last, back := sv.lastTasksPlace(rq)
	if len(lists) > 0 {
		for _, p := range sv.taskPlaces(rq) {
			p.Current = p.Key == rq.TasksPlace
			if p.Pinned {
				line.Pins = append(line.Pins, p)
			} else {
				line.Views = append(line.Views, p)
			}
		}
		if sv.wk.Tasks.HasMine(rq.Who()) {
			line.Href = tasklogic.MineHref
		}
		if back != "" {
			line.Href = back
		}
	}
	all := TaskPlace{Key: "all", Label: "All tasks", Title: "Every task you see, in whatever list", Href: "/tasks", Current: rq.TasksPlace == "all"}
	if len(line.Views) == 0 || line.Views[0].Key != "mine" {
		all.Counts = counts
	}
	line.Views = append(line.Views, all)
	names, rows := named{here: rq.TasksPlace, recent: []string{last}}, map[string]moreRow{}
	for _, p := range line.Pins {
		names.pins = append(names.pins, p.Key)
	}
	if !line.More.MayPin && len(names.pins) == 0 { // no Edit to get a line back with: as if they never chose
		line.More.Chosen = false
	}
	for i := range lists {
		p := &lists[i]
		p.Current = p.Key == rq.TasksPlace
		names.names = append(names.names, p.Key)
		rows[p.Key] = moreRow{Key: p.Key, Label: p.Label, Href: p.Href, Private: p.Private, Group: p.Group}
	}
	lines, ticked := withLines(line.More.Chosen, names)
	line.More.Rows = moreRows(names.names, ticked[0], lines[0], func(key string) moreRow { return rows[key] })
	line.fillMenu(lists, ticked[0], sv.allTasksHidden(rq, line.More.MayPin))
	line.Lists = slices.DeleteFunc(lists, func(p TaskPlace) bool { return p.Pinned || !slices.Contains(lines[0], p.Key) })
	return line
}

// allTasksHidden: the user hid All tasks' line. Who may pin no more (a viewer
// now) has it again, as they couldn't get it back; sharing mode ends by itself.
func (sv *Server) allTasksHidden(rq *shared.Req, mayPin bool) bool {
	return (mayPin || rq.Sharing) && sv.wk.Tasks.AllTasksHidden(rq.Who())
}

// fillMenu: the menu's rows, and All tasks (the last of the views) without its
// line where the user hid it, but for its own page; without a list it is the
// only line, and stays.
func (l *tasksLine) fillMenu(lists []TaskPlace, ticked []string, hidden bool) {
	last := len(l.Views) - 1
	all := l.Views[last]
	if len(lists) > 0 {
		l.More.First = []moreRow{{Key: rowAll, Label: all.Label, Href: all.Href, Ticked: !hidden, Line: !hidden || all.Current, Fixed: true}}
	}
	l.More.Switch = l.switchRows(lists, ticked)
	if len(lists) > 0 && hidden && !all.Current {
		l.Views = l.Views[:last]
	}
}

// linedLists: the lists with a line in the sidebar of r's browser, or those
// pinned, each a ref: what a first pin made outside edit mode keeps, as a tick
// there does (PinListOp, CreateListOp).
func (sv *Server) linedLists(r *http.Request) []string {
	refs := []string{}
	for _, row := range sv.newTasksLine(sv.newReq(r), false).More.Rows {
		if row.Ticked {
			refs = append(refs, strings.TrimPrefix(row.Key, "list:"))
		}
	}
	return refs
}

// mayPinLists: the user may pin lists here: who may write their own registry,
// which holds the pins (as Pinned in a list's settings), and not while sharing.
func (sv *Server) mayPinLists(rq *shared.Req) bool {
	who := rq.Who()
	return !rq.Sharing && sv.wk.Access.MayWriteTasksAt(who, sv.wk.Access.OwnerPlace(sv.wk.Tasks.InboxOwner(who))) == nil
}

// lastTasksPlace: the view of the list switcher /tasks shows, elsewhere the
// one it showed last in this browser (tasksPlaceCookie), and where that is: ""
// where the user doesn't see it (any more).
func (sv *Server) lastTasksPlace(rq *shared.Req) (key, href string) {
	key = rq.TasksPlace
	if key == "" && rq.Asked != nil {
		if value, ok := rq.Asked.Cookie(tasksPlaceCookie); ok {
			key, _ = url.QueryUnescape(value)
		}
	}
	return key, sv.wk.Tasks.PlaceHrefFor(rq, key)
}

// tasksPlaceCookie: the view /tasks showed last (a key of the list
// switcher: "mine", "inbox", "list:<ref>", "all"), for the Tasks links to
// go back to. A cookie of the browser's session: it holds nothing but the
// key, and PlaceHrefFor asks again whether the user sees that view.
const tasksPlaceCookie = "zone-tasks-place"

// rememberTasksPlace: /tasks shows place; the Tasks links go there from now.
func rememberTasksPlace(w http.ResponseWriter, r *http.Request, place string) {
	value := url.QueryEscape(place)
	if c, err := r.Cookie(hostCookieName(r, tasksPlaceCookie)); err == nil && c.Value == value {
		return
	}
	setPrefCookie(w, isHTTPS(r), tasksPlaceCookie, value)
}

// recentSpacesCookie: the made spaces this browser opened last (a page or
// folder of theirs, or their home), by name, the latest first, at most
// recentSpacesMost, joined by dots: the Spaces menu lists them first, and
// they have the sidebar's lines (shownOf). A
// long-lived cookie, as the space one works in is the same from one
// session to the next. It is the browser's word: it orders and chooses only
// among the spaces the asker is in (MenuSpaces), a name of none of theirs counts for nothing
// and is never said back, and a cookie with a name no space can have, or
// too many, counts for nothing whole.
const recentSpacesCookie = "zone-recent-spaces"

const recentSpacesMost = 8

// recentSpaces: the names value (the cookie's) holds, nil for a broken one.
func recentSpaces(value string) []string {
	if value == "" || len(value) > recentSpacesMost*41 {
		return nil
	}
	names := strings.Split(value, ".")
	if len(names) > recentSpacesMost {
		return nil
	}
	for _, name := range names {
		if n, err := spaces.SpaceNameOf(name); err != nil || n != name {
			return nil
		}
	}
	return names
}

// recentOf: the names in recent that are among spaces, once each, in
// recent's order.
func recentOf(recent, spaces []string) []string {
	var out []string
	for _, name := range recent {
		if slices.Contains(spaces, name) && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// byRecent: spaces, those in recent first in its order, the rest in theirs.
func byRecent(spaces, recent []string) []string {
	out := recentOf(recent, spaces)
	for _, name := range spaces {
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// rememberSpace: the user opened a page or a folder of the place at; if
// that is a made space, it goes first in the cookie, which keeps only the
// spaces they see, for the menus of the pages after this one.
func (sv *Server) rememberSpace(w http.ResponseWriter, r *http.Request, user access.Asker, at wiki.Place) {
	space := access.SpaceKey(at)
	if space == "" {
		return
	}
	old := ""
	if c, err := r.Cookie(hostCookieName(r, recentSpacesCookie)); err == nil {
		old = c.Value
	}
	var names []string
	for _, name := range append([]string{space}, recentSpaces(old)...) {
		if len(names) == recentSpacesMost || slices.Contains(names, name) {
			continue
		}
		if p, ok := sv.wk.Access.PlaceAt(place.SpaceFolder(name)); ok && sv.wk.Access.Sees(p, user) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return
	}
	value := strings.Join(names, ".")
	if value != old {
		setPrefCookie(w, isHTTPS(r), recentSpacesCookie, value)
	}
}

// placeLine: a space's own line in the sidebar, one of its Menu's Items;
// Current: the view is of that space.
type placeLine struct {
	access.Choice
	Current bool
}

// spacesFew: up to so many spaces besides the personal and the main one, and up
// to so many lists, each have a line in the sidebar until the user chooses, and a
// menu of the strip's or the phone's lists so many without a field to find one
// by typing, as More on the Tasks page does with lists.
const spacesFew = 10

// linesMost: the most made spaces, the most private ones and the most lists
// with a line where the section has more than spacesFew and the user never chose.
const linesMost = 5

// named: names that can have a line in a section of the sidebar, in the order of
// their lines: its private spaces, its made ones or its lists. pins: those of
// them the user pinned, in their own order; here: the one on screen, "" for none; recent: those
// this browser opened last.
type named struct {
	names, pins, recent []string
	here                string
}

// withLines: of each of a section's halves those with a line: once the user has
// chosen, be it none, the pinned ones and the one on screen; before, all of a
// few, else some of each half (shownOf). Which have one is said here alone, for
// spaces and lists. ticked: those edit mode has ticked: the pinned ones, or
// before a choice those with a line.
func withLines(chosen bool, halves ...named) (lines, ticked [][]string) {
	count := 0
	for _, h := range halves {
		count += len(h.names)
	}
	for _, h := range halves {
		shown := h.names
		switch {
		case chosen:
			shown = recentOf(append(slices.Clone(h.pins), h.here), h.names)
		case count > spacesFew:
			shown = shownOf(h.names, h.recent, h.here)
		}
		lines = append(lines, shown)
		if chosen {
			shown = h.pins
		}
		ticked = append(ticked, shown)
	}
	return lines, ticked
}

// shownOf: which of names, at most linesMost, have a line in sight: the one
// on screen (current), then those in recent, then the first of the others;
// in names' own order, so a line keeps its place. current and recent only
// choose: what isn't among names is in no line.
func shownOf(names, recent []string, current string) []string {
	first := byRecent(names, append([]string{current}, recent...))
	first = first[:min(len(first), linesMost)]
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool { return !slices.Contains(first, name) })
}

// lineCurrent: the aria-current of a line in the sidebar over lines of single
// spaces: "page", "true" where one of those is the view's (the strip, which
// hides them, shades this one), "" where it isn't the view's.
func lineCurrent(current bool, lines []placeLine) string {
	switch {
	case !current:
		return ""
	case slices.ContainsFunc(lines, func(line placeLine) bool { return line.Current }):
		return "true"
	}
	return "page"
}

// spaceLabels: what each of the spaces named is called where it is
// offered among others, its title and its name (SpaceLabel), by its name;
// those user is in alone, asked again of the set of settings the titles are
// of (SpaceLabelTo), as names may have been listed under one before.
func (sv *Server) spaceLabels(user access.Asker, names []string) map[string]string {
	out := map[string]string{}
	for _, name := range names {
		if p, ok := sv.wk.Access.PlaceAt(place.SpaceFolder(name)); ok {
			if label := sv.wk.Access.SpaceLabelTo(p, user); label != "" {
				out[name] = label
			}
		}
	}
	return out
}

// labelled: those of the spaces names that labels has (spaceLabels).
func labelled(names []string, labels map[string]string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool { return labels[name] == "" })
}

// sidebarOf: the sidebar of who asks, current the view's module and at its
// place, one the user sees, or none (currentPlace). The same in sharing mode:
// its lines show names alone, of spaces and task lists.
func (sv *Server) sidebarOf(rq *shared.Req, current string, at wiki.Place) *sidebar {
	sb := sv.spacesOf(rq, current, at)
	sb.Folded = navFolded(rq)
	if sb.Account { // a visitor has the wiki's pages alone
		if !sv.makesNothing(rq.Who()) {
			sb.Notes = &notesLine{Current: current == "notes", Own: sb.Apart}
		}
		sb.Tasks = sv.newTasksLine(rq, current == "tasks")
	}
	return sb
}

// spacesOf: sidebarOf's section of spaces alone, for which no task is counted:
// what a change of the pinned spaces draws again.
func (sv *Server) spacesOf(rq *shared.Req, current string, at wiki.Place) *sidebar {
	who := rq.Who()
	sb := &sidebar{Account: who.Name != store.Visitor}
	if title := sv.wk.Access.SpaceTitleTo(place.Everyone(), who); title != "" { // else they don't see the main space
		sb.Wiki = &wikiLine{Current: current == "wiki", Title: title}
	}
	if !sb.Account {
		return sb
	}
	private := sv.wk.Access.PrivatePlaces(who)
	sb.Apart = len(private) > 0
	if sv.makesNothing(who) {
		private = nil
	}
	sv.addSpaceLines(rq, sb, private, sv.wk.Access.MenuSpaces(who), current, at)
	return sb
}

// makesNothing: user is a viewer, who has no line of private pages or notes.
func (sv *Server) makesNothing(user access.Asker) bool {
	return sv.wk.Access.IsViewer(sv.wk.Store.Settings(), user.Name)
}

// addSpaceLines: the lines of the user's private spaces, private (the personal
// one first), of names, the made ones they are in but the archived ones
// (MenuSpaces), and what else there is, in sb; at the place of the view. A
// space the user was taken off since is left out (spaceLabels), and a pin of
// one they aren't in has no line.
func (sv *Server) addSpaceLines(rq *shared.Req, sb *sidebar, private []wiki.Place, names []string, current string, at wiki.Place) {
	labels := sv.spaceLabels(rq.Who(), names)
	mine, others := named{}, named{names: labelled(names, labels), here: access.SpaceKey(at), recent: recentSpacesOf(rq)}
	pins, unread := sv.wk.Shared.PinsOf(rq.Who()), sv.wk.Shared.PinsUnread(rq.Who())
	made, own := map[string]string{}, map[string]string{} // their names by their folders
	for _, name := range others.names {
		made[place.SpaceFolder(name)] = name
	}
	for _, p := range private {
		if p.Space != "" {
			mine.names = append(mine.names, p.Space)
			own[p.LinkedFolder()] = p.Space
		}
		if p == at {
			mine.here = p.Space
		}
	}
	for _, pin := range pins {
		if name, ok := made[pin]; ok {
			others.pins = append(others.pins, name)
		} else if name, ok := own[pin]; ok {
			mine.pins = append(mine.pins, name)
		}
	}
	lines, ticked := withLines(pins != nil, mine, others)
	alone := len(mine.names) == 0 && pins == nil
	if len(private) > 0 {
		sb.Private = &privateLine{Current: current == "private", Title: "Private"}
		sv.namePrivate(rq, sb.Private, private, lines[0], at)
	}
	if len(others.names) > 0 {
		sb.Spaces = &spacesLine{Current: current == "spaces", Href: "/spaces", Tip: "Your spaces"}
		sv.nameSpaces(rq, sb.Spaces, others, alone, lines[1], labels)
	}
	sb.More = &moreMenu{Of: "spaces", What: "space", Title: "Spaces", Href: "/spaces", MayPin: sv.wk.Shared.MayWatch(rq.Who()) && !unread, Chosen: pins != nil,
		Unread: sv.wk.Access.SpacesUntold(rq.Who()), PinsUnread: unread}
	rows := map[string]moreRow{}
	for i, p := range private {
		if p.Space != "" { // the menu has them all then, in this order
			item := sb.Private.Menu.Items[i]
			rows[p.Space] = moreRow{Key: p.LinkedFolder(), Label: item.Label, Href: item.Value, Private: true}
		}
	}
	sb.More.First = moreRows(mine.names, ticked[0], lines[0], func(name string) moreRow { return rows[name] })
	sb.More.Rows = moreRows(others.names, ticked[1], lines[1], func(name string) moreRow {
		return moreRow{Key: place.SpaceFolder(name), Label: labels[name], Href: access.GroupHomeURL(name)}
	})
}

// recentSpacesOf: the made spaces the request's browser opened last
// (recentSpacesCookie).
func recentSpacesOf(rq *shared.Req) []string {
	if rq.Asked == nil {
		return nil
	}
	value, _ := rq.Asked.Cookie(recentSpacesCookie)
	return recentSpaces(value)
}

// nameSpaces: the Spaces line names the made spaces, called by labels (alone:
// the user has no private one but the default, and never chose). One: its home,
// under its title. Several: a menu of them, the ones opened last first, and a
// line for each of shown. One not alone has its line as those of several do, as
// what is pinned can take it away, and the line called by it is the strip's
// alone.
func (sv *Server) nameSpaces(rq *shared.Req, line *spacesLine, others named, alone bool, shown []string, labels map[string]string) {
	if len(others.names) == 1 {
		only := others.names[0]
		line.Href, line.Tip = access.GroupHomeURL(only), ""
		if p, ok := sv.wk.Access.PlaceAt(place.SpaceFolder(only)); ok {
			line.Tip = sv.wk.Access.SpaceTip(p, rq.Who())
			crumb, _ := sv.wk.Access.PlaceCrumb(p, rq.Who())
			line.Name = crumb.Label // the name too where titles meet, as on the lines below
		}
		line.Elsewhere = others.here != "" && others.here != only
		if alone {
			return
		}
	} else {
		line.Menu.Label = "Your spaces"
		for _, name := range byRecent(others.names, others.recent) {
			line.Menu.Items = append(line.Menu.Items, menuSpace{Choice: access.Choice{Value: access.GroupHomeURL(name), Label: labels[name]}})
		}
	}
	line.Strip = true
	for _, name := range shown {
		one := access.Choice{Value: access.GroupHomeURL(name), Label: labels[name]}
		if p, ok := sv.wk.Access.PlaceAt(place.SpaceFolder(name)); ok {
			if crumb, ok := sv.wk.Access.PlaceCrumb(p, rq.Who()); ok {
				one.Label = crumb.Label // the name too only where titles meet
			}
		}
		line.Lines = append(line.Lines, placeLine{one, name == others.here})
	}
}

// namePrivate: the Private line names the user's private spaces, the personal
// one first (PrivatePlaces), which the line itself is called by (its label,
// MarkLabel). With one besides it a menu of them, each leading to its home and
// called by its lock (modules.html) and its label, as the Spaces line's;
// without, the link to /private alone. Those of the others in shown have lines
// too. While the personal space is being deleted for good it isn't among
// places: the line keeps the name it has, and the others stay what they are.
func (sv *Server) namePrivate(rq *shared.Req, line *privateLine, places []wiki.Place, shown []string, at wiki.Place) {
	var items []menuSpace
	lines := map[string]placeLine{}
	for _, p := range places {
		home := p.Space == ""
		choice := access.Choice{Value: sv.wk.Access.HomeURL(p), Label: sv.wk.Access.MarkLabel(p, rq.Who())}
		items = append(items, menuSpace{choice, home})
		if home {
			line.Title = choice.Label
		} else {
			lines[p.Space] = placeLine{choice, p == at}
		}
	}
	for _, name := range shown {
		line.Lines = append(line.Lines, lines[name])
	}
	if slices.ContainsFunc(items, func(s menuSpace) bool { return !s.Default }) {
		line.Menu = spaceMenu{"Your private spaces", items}
	}
}

var moduleViewRE = regexp.MustCompile(`^/(page|history|folder)/(.+)$`)

// currentPlace: the module the request's view belongs to: "tasks",
// "notes", "private" (a page or folder in one of your private spaces),
// "spaces" (in a made space), "wiki", or "" for views of none (search
// results, login, a settings page), and for a page or folder in one of the
// user's private spaces or in a made space they see that place, which the
// sidebar marks; no place for any other view, one they don't see included.
// settings: the settings tab the view is (shell.settings), of which Spaces
// alone is a module.
func (sv *Server) currentPlace(rq *shared.Req, settings string) (module string, at wiki.Place) {
	switch {
	case rq == nil || rq.Asked == nil:
		return "", at
	case settings == "spaces":
		return "spaces", at
	case settings != "":
		return "", at
	}
	p := rq.Asked.Path
	switch p {
	case "/tasks":
		return "tasks", at
	case "/notes":
		return "notes", at
	case "/search", "/login", "/oauth/authorize", "/updates":
		return "", at
	}
	if p == "/admin" || strings.HasPrefix(p, "/admin/") { // in no module
		return "", at
	}
	if rq.Who().Name == store.Visitor {
		return "wiki", at // a public wiki's visitor has the pages alone
	}
	return sv.placeViewed(rq.Who(), p)
}

// placeViewed: currentPlace of the view at path, a page's, its history's or
// a folder's. A place user doesn't see is told by nothing, its module
// neither: another's notes, a space made or not, are the wiki's alike.
func (sv *Server) placeViewed(user access.Asker, path string) (module string, at wiki.Place) {
	m := moduleViewRE.FindStringSubmatch(path)
	if m == nil {
		return "wiki", wiki.Place{}
	}
	folder := m[1] == "folder"
	if folder {
		at = sv.wk.Access.PlaceIn(m[2])
	} else {
		at = sv.wk.Access.PlaceOf(m[2])
	}
	switch {
	case !sv.wk.Access.Sees(at, user):
	case !folder && sv.wk.Access.IsQuicknote(m[2]):
		return "notes", wiki.Place{}
	case slices.Contains(sv.wk.Access.PrivatePlaces(user), at):
		return "private", at
	case at.ForMembers():
		return "spaces", at
	}
	return "wiki", wiki.Place{}
}

// navCookie: set to 1 by a browser whose sidebar is collapsed, cleared when
// it is opened again (js/sidebar.js), named as sharingCookie is
// (pageShell.NavCookie). It says that and no more: of its value only
// whether it is 1 is read, and it names no space, so signing out leaves it.
const navCookie = "zone-nav"

// navCollapsed: the request comes from a browser whose sidebar is collapsed.
func navCollapsed(rq *shared.Req) bool {
	if rq.Asked == nil {
		return false
	}
	v, _ := rq.Asked.Cookie(navCookie)
	return v == "1"
}

// foldCookie: the keys of the sidebar's sections this browser has folded
// (foldedSections), joined by dots, cleared when none is (js/sidebar.js), named as
// sharingCookie is (pageShell.FoldCookie). Only whether a section's key is
// among them is read; it names no space, so signing out leaves it.
const foldCookie = "zone-nav-folded"

// navFolded: the sections the request's foldCookie holds.
func navFolded(rq *shared.Req) foldedSections {
	if rq.Asked == nil {
		return foldedSections{}
	}
	v, _ := rq.Asked.Cookie(foldCookie)
	keys := strings.Split(v, ".")
	return foldedSections{Spaces: slices.Contains(keys, "spaces"), Tasks: slices.Contains(keys, "tasks")}
}
