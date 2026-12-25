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
	"zonewiki/internal/tasksyntax"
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
	Tasks   *tasksLine
	Notes   *notesLine
	Account bool // the user menu, everyone's but a public wiki's visitor's, whose line stands in no section
	Apart   bool // they have private spaces: the bar sets their tools (Tasks, Notes) apart from the pages
	Folded  foldedSections
}

// foldedSections: the sections of the sidebar of which this browser shows only
// the line of the view (foldCookie).
type foldedSections struct{ Private, Spaces, Tasks bool }

// wikiLine: the main space's. Title: the space's (Wiki where its file sets
// none), "" in sharing mode; the bar keeps the word Wiki.
type wikiLine struct {
	Current bool
	Title   string
}

// Called: what the line is called, and its tooltip, for where it cuts a long
// title.
func (l wikiLine) Called() string { return tasklogic.FirstNonEmpty(l.Title, "Wiki") }

// spacesLine: the made spaces'. With one space it leads to its home and is
// called by its title (Name); with several it opens Menu, some of them with a
// line of their own (Lines). The bar's tab goes to /spaces then.
type spacesLine struct {
	Current   bool
	Elsewhere bool // the view is of a space the sidebar doesn't name (an archived one): the line called by another isn't current, the tab is
	Href      string
	Name      string
	Tip       string // the tooltip: the one space and who sees it, or "Your spaces"
	Menu      spaceMenu
	Lines     []placeLine
}

// LineCurrent: the aria-current of the line in the sidebar (lineCurrent).
func (l spacesLine) LineCurrent() string { return lineCurrent(l.Current && !l.Elsewhere, l.Lines) }

// privateLine: the private spaces', to /private. With one besides the
// personal space it opens Menu, and they have lines of their own (Lines) in a
// section; More: not all of them, and a last line opens the menu.
type privateLine struct {
	Current bool
	Menu    spaceMenu
	Lines   []placeLine
	More    bool
}

// LineCurrent: the aria-current of the line in the sidebar (lineCurrent).
func (l privateLine) LineCurrent() string { return lineCurrent(l.Current, l.Lines) }

// tasksLine: the tasks'. First: My tasks (All tasks for who has none, and in a
// wiki without lists) with the counts, which are the line's too; Last: the
// view it goes back to where that is another (lastTasksPlace), without a
// number. Both stand under the line on every view but /tasks, which has the
// lists there.
type tasksLine struct {
	Current bool
	First   TaskPlace
	Last    *TaskPlace
}

// Href: where the Tasks links go: back to the view last shown, else to First.
func (l tasksLine) Href() string {
	if l.Last != nil {
		return l.Last.Href
	}
	return l.First.Href
}

// Places: the lines under Tasks.
func (l tasksLine) Places() []TaskPlace {
	if l.Last != nil {
		return []TaskPlace{l.First, *l.Last}
	}
	return []TaskPlace{l.First}
}

// notesLine: the quick notes'. Own: only the user sees them, so it has a lock.
type notesLine struct{ Current, Own bool }

// spaceMenu: the menu a line of several spaces opens (js/chrome.js); none
// without Items. Find, more than menuFindFrom of them: it has a field that
// narrows them.
type spaceMenu struct {
	Label string
	Items []access.Choice
	Find  bool
}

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

// newTasksLine: the Tasks line, naming no space.
func (sv *Server) newTasksLine(rq *shared.Req, current bool) *tasksLine {
	first := allTasksPlace()
	if len(sv.wk.Tasks.TaskListsFor(rq)) > 0 && sv.wk.Tasks.HasMine(rq.Who()) {
		first = TaskPlace{Key: "mine", Label: "My tasks", Title: "Your own tasks and what is assigned to you", Href: tasklogic.MineHref}
	}
	first.Counts = sv.taskCountsOnce(rq)
	first.Counts.New = 0 // the news is Updates', on the bell
	first.Current = rq.TasksPlace == first.Key
	return &tasksLine{Current: current, First: first}
}

// allTasksPlace: All tasks as a line under Tasks.
func allTasksPlace() TaskPlace {
	return TaskPlace{Key: "all", Label: "All tasks", Title: "Every task you see, in whatever list", Href: "/tasks"}
}

// lastTasksPlace: the view of the list switcher /tasks showed last in this
// browser (tasksPlaceCookie), while the user still sees it there; nil without
// one, in a wiki without lists, and where it is first, the line's own. named:
// it says a space's name, its address too: every list's but the main space's.
func (sv *Server) lastTasksPlace(rq *shared.Req, first string) (last *TaskPlace, named bool) {
	lists := sv.wk.Tasks.TaskListsFor(rq)
	key := rq.TasksPlace // on /tasks the view it shows, else the cookie's
	if key == "" && rq.Asked != nil {
		if value, ok := rq.Asked.Cookie(tasksPlaceCookie); ok {
			key, _ = url.QueryUnescape(value)
		}
	}
	if len(lists) == 0 || key == first || sv.wk.Tasks.PlaceHrefFor(rq, key) == "" {
		return nil, false
	}
	at := allTasksPlace()
	if ref, isList := strings.CutPrefix(key, "list:"); isList {
		l, ok := tasksyntax.ResolveList(ref, lists)
		if !ok {
			return nil, false
		}
		at, named = sv.listPlace(rq.Who(), l), !l.Owner.Shared()
	} else if key == tasksyntax.InboxRef {
		at = sv.inboxPlace(rq.Who())
	}
	at.Current = rq.TasksPlace == at.Key
	return &at, named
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

// linesMost: the most made spaces, and the most private spaces besides the
// personal one, with a line of their own in the sidebar.
const linesMost = 5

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

// menuFindFrom: the most spaces the sidebar's menu lists without a field
// to find one by typing, as More on the Tasks page does with lists.
const menuFindFrom = 10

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
// place (currentPlace). Each line is made naming no space, as sharing mode
// shows it around the page; the names are put in last (nameLines), in the one
// place that asks for the mode, so a line that forgets it names none.
func (sv *Server) sidebarOf(rq *shared.Req, current string, at wiki.Place) *sidebar {
	who := rq.Who()
	sb := &sidebar{Account: who.Name != store.Visitor, Folded: navFolded(rq)}
	names := sidebarNames{at: at, main: sv.wk.Access.SpaceTitleTo(place.Everyone(), who)}
	if names.main != "" { // else they don't see the main space
		sb.Wiki = &wikiLine{Current: current == "wiki"}
	}
	if sb.Account { // a visitor has the wiki's pages alone
		names.made = sv.wk.Access.MenuSpaces(who) // the made spaces the user is in, but the archived ones
		names.private = sv.wk.Access.PrivatePlaces(who)
		names.last = sv.addOwnLines(rq, sb, current, names)
	}
	if !rq.Sharing {
		sv.nameLines(rq, sb, names)
	}
	return sb
}

// sidebarNames: what the lines may name, but in sharing mode: the main space's
// title, the made spaces by name, the private ones, the personal one first,
// and the view the Tasks line goes back to. at: the place of the view, one the
// user sees (currentPlace), or none.
type sidebarNames struct {
	main    string
	made    []string
	private []wiki.Place
	last    *TaskPlace
	at      wiki.Place
}

// addOwnLines: the lines beside the wiki's of who isn't a visitor, in sb,
// naming no space. last: the view the Tasks line goes back to, there already
// where it names none.
func (sv *Server) addOwnLines(rq *shared.Req, sb *sidebar, current string, names sidebarNames) (last *TaskPlace) {
	viewer := sv.wk.Access.IsViewer(sv.wk.Store.Settings(), rq.Who().Name)
	sb.Apart = len(names.private) > 0
	if len(names.made) > 0 {
		sb.Spaces = &spacesLine{Current: current == "spaces", Href: "/spaces", Tip: "Your spaces"}
	}
	if !viewer { // who makes nothing: no private pages, no notes
		if sb.Apart {
			sb.Private = &privateLine{Current: current == "private"}
		}
		sb.Notes = &notesLine{Current: current == "notes", Own: sb.Apart}
	}
	sb.Tasks = sv.newTasksLine(rq, current == "tasks")
	last, named := sv.lastTasksPlace(rq, sb.Tasks.First.Key)
	if !named {
		sb.Tasks.Last = last
	}
	return last
}

// nameLines: names in the lines of sb, for who isn't in sharing mode
// (sidebarOf).
func (sv *Server) nameLines(rq *shared.Req, sb *sidebar, names sidebarNames) {
	if sb.Wiki != nil {
		sb.Wiki.Title = names.main
	}
	if sb.Spaces != nil {
		sv.nameSpaces(rq, sb.Spaces, names.made, names.at)
	}
	if sb.Private != nil {
		sv.namePrivate(rq, sb.Private, names.private, names.at)
	}
	if sb.Tasks != nil {
		sb.Tasks.Last = names.last
	}
}

// nameSpaces: the Spaces line names the made spaces the user is in
// (MenuSpaces). One space: its home, under its title. Several: a menu of them,
// and lines for some (shownOf), at's among them. One of spaces the user was
// taken off since is left out (spaceLabels), and with none left the line names
// none.
func (sv *Server) nameSpaces(rq *shared.Req, line *spacesLine, spaces []string, at wiki.Place) {
	labels := sv.spaceLabels(rq.Who(), spaces)
	spaces = labelled(spaces, labels)
	here := access.SpaceKey(at)
	switch len(spaces) {
	case 0:
		return
	case 1:
		line.Href, line.Tip = access.GroupHomeURL(spaces[0]), ""
		if p, ok := sv.wk.Access.PlaceAt(place.SpaceFolder(spaces[0])); ok {
			line.Tip = sv.wk.Access.SpaceTip(p, rq.Who())
			crumb, _ := sv.wk.Access.PlaceCrumb(p, rq.Who())
			line.Name = crumb.Label // the name too where titles meet, as on the lines below
		}
		line.Elsewhere = here != "" && here != spaces[0]
		return
	}
	var recent []string
	if rq.Asked != nil {
		if value, ok := rq.Asked.Cookie(recentSpacesCookie); ok {
			recent = recentSpaces(value)
		}
	}
	line.Menu = spaceMenu{Label: "Your spaces", Find: len(spaces) > menuFindFrom}
	choice := func(name string) access.Choice {
		return access.Choice{Value: access.GroupHomeURL(name), Label: labels[name]}
	}
	for _, name := range byRecent(spaces, recent) { // the ones opened last first
		line.Menu.Items = append(line.Menu.Items, choice(name))
	}
	for _, name := range shownOf(spaces, recent, here) {
		one := choice(name)
		if p, ok := sv.wk.Access.PlaceAt(place.SpaceFolder(name)); ok {
			if crumb, ok := sv.wk.Access.PlaceCrumb(p, rq.Who()); ok {
				one.Label = crumb.Label // the name too only where titles meet
			}
		}
		line.Lines = append(line.Lines, placeLine{one, name == here})
	}
}

// namePrivate: the Private line names the user's private spaces, the personal
// one first (PrivatePlaces). With one besides the personal space a menu of
// them, each leading to its home and called by 🔒 (modules.html) and its label
// (MarkLabel), as the Spaces line's; without, the link to /private alone. The
// others have lines too, the first by title and at's, the place of the view
// (shownOf).
func (sv *Server) namePrivate(rq *shared.Req, line *privateLine, places []wiki.Place, at wiki.Place) {
	if len(places) < 2 {
		return
	}
	var names []string
	for _, p := range places[1:] {
		names = append(names, p.Space)
	}
	here := ""
	if slices.Contains(places, at) {
		here = at.Space
	}
	line.Menu = spaceMenu{Label: "Your private spaces", Find: len(places) > menuFindFrom}
	shown := shownOf(names, nil, here)
	for _, p := range places {
		choice := access.Choice{Value: sv.wk.Access.HomeURL(p), Label: sv.wk.Access.MarkLabel(p, rq.Who())}
		line.Menu.Items = append(line.Menu.Items, choice)
		if slices.Contains(shown, p.Space) {
			line.Lines = append(line.Lines, placeLine{choice, p == at})
		}
	}
	line.More = len(names) > linesMost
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
	return foldedSections{Private: slices.Contains(keys, "private"), Spaces: slices.Contains(keys, "spaces"), Tasks: slices.Contains(keys, "tasks")}
}
