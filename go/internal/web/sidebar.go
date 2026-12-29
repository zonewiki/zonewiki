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
	All     *allSpacesLine // the sidebar's alone, not the bar's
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
	Strip     bool // the strip's icon alone: where the names show, the spaces have Lines, or none (pins)
	Listed    bool // the view is Spaces, and All your spaces has a line for it: the one called by a space is current on the strip alone
	Href      string
	Name      string
	Tip       string // the tooltip: the one space and who sees it, or "Your spaces"
	Menu      spaceMenu
	Lines     []placeLine
}

// LineCurrent: the aria-current of the line in the sidebar (lineCurrent).
func (l spacesLine) LineCurrent() string {
	if l.Current && l.Listed {
		return "true"
	}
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

// allSpacesLine: All your spaces, the last of the section Spaces, which opens
// the menu of the private and the made ones; for who has several besides the
// personal and the main one. Where the sidebar shows its names; the strip has
// Private's and Spaces' menus.
type allSpacesLine struct {
	Current bool // the view is Spaces, or of a space without a line (an archived one)
	Menu    spaceMenu
}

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

// menuSpace: a space in a menu of them. Key: its folder, by which a pin of it
// is kept (Watched.Pins); Pinned: the user pinned it. Default: it is the
// default private space, which has a mark of its own and no pin, as its line
// always shows.
type menuSpace struct {
	access.Choice
	Key     string
	Pinned  bool
	Default bool
}

// spaceMenu: the menu a line of several spaces opens (js/chrome.js), the
// private ones before the made ones; none without either.
type spaceMenu struct {
	Label         string
	Private, Made []menuSpace
}

// Many: the menu needs a field that narrows them, more than spacesFew. All
// your spaces' has one, and a button to pin each, at any number.
func (m spaceMenu) Many() bool { return len(m.Private)+len(m.Made) > spacesFew }

// Parted: a line of a shared space, or the wiki's, stands under the private
// ones, so a thin line does between them.
func (sb sidebar) Parted() bool {
	return sb.Wiki != nil || sb.Spaces != nil && (len(sb.Spaces.Lines) > 0 || !sb.Spaces.Strip)
}

// offers: All your spaces has the space of this key in its menu, to pin.
func (sb sidebar) offers(key string) bool {
	is := func(s menuSpace) bool { return s.Key == key && !s.Default }
	return sb.All != nil && (slices.ContainsFunc(sb.All.Menu.Private, is) || slices.ContainsFunc(sb.All.Menu.Made, is))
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

// newTasksLine: the Tasks line, without the view it goes back to.
func (sv *Server) newTasksLine(rq *shared.Req, current bool) *tasksLine {
	first := allTasksPlace()
	if len(sv.wk.Tasks.TaskListsFor(rq)) > 0 && sv.wk.Tasks.HasMine(rq.Who()) {
		first = TaskPlace{Key: "mine", Label: "My tasks", Title: "Your tasks, and the unassigned ones of lists you choose", Href: tasklogic.MineHref}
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
// one, in a wiki without lists, and where it is first, the line's own.
func (sv *Server) lastTasksPlace(rq *shared.Req, first string) *TaskPlace {
	lists := sv.wk.Tasks.TaskListsFor(rq)
	key := rq.TasksPlace // on /tasks the view it shows, else the cookie's
	if key == "" && rq.Asked != nil {
		if value, ok := rq.Asked.Cookie(tasksPlaceCookie); ok {
			key, _ = url.QueryUnescape(value)
		}
	}
	if len(lists) == 0 || key == first || sv.wk.Tasks.PlaceHrefFor(rq, key) == "" {
		return nil
	}
	at := allTasksPlace()
	if ref, isList := strings.CutPrefix(key, "list:"); isList {
		l, ok := tasksyntax.ResolveList(ref, lists)
		if !ok {
			return nil
		}
		at = sv.listPlace(rq.Who(), l)
	} else if key == tasksyntax.InboxRef {
		at = sv.inboxPlace(rq.Who())
	}
	at.Current = rq.TasksPlace == at.Key
	return &at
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

// spacesFew: up to so many spaces besides the personal and the main one each
// have a line in the sidebar while none is pinned, and a menu of the strip's
// or the phone's lists so many without a field to find one by typing, as More
// on the Tasks page does with lists.
const spacesFew = 10

// linesMost: the most made spaces, and the most private ones, with a line
// where they are more than spacesFew together and none is pinned.
const linesMost = 5

// otherSpaces: the names of the spaces the user is in besides the personal
// and the main one, each half in the order of its lines; of each the one on
// screen, "" for none; those of each that the user pinned; and the made ones
// this browser opened last.
type otherSpaces struct {
	private, made         []string
	privatePins, madePins []string
	privateHere, madeHere string
	recent                []string
}

// count: how many they are.
func (o otherSpaces) count() int { return len(o.private) + len(o.made) }

// lines: those with a line in the sidebar: with a pin the pinned ones and the
// one on screen; without, all of a few, else some of each half (shownOf).
// Which have one is said here alone.
func (o otherSpaces) lines() (private, made []string) {
	switch {
	case len(o.privatePins)+len(o.madePins) > 0:
		return pinnedOf(o.private, o.privatePins, o.privateHere), pinnedOf(o.made, o.madePins, o.madeHere)
	case o.count() <= spacesFew:
		return o.private, o.made
	}
	return shownOf(o.private, nil, o.privateHere), shownOf(o.made, o.recent, o.madeHere)
}

// pinnedOf: those of names that are among pins, and the one on screen
// (current), in names' own order.
func pinnedOf(names, pins []string, current string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool { return name != current && !slices.Contains(pins, name) })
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
		sb.Tasks.Last = sv.lastTasksPlace(rq, sb.Tasks.First.Key)
	}
	return sb
}

// spacesOf: sidebarOf's section of spaces alone, for which no task is counted:
// what pinSpaceRoute draws again.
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
// one first), of made, the made ones they are in but the archived ones
// (MenuSpaces), and All your spaces, in sb; at the place of the view. A space
// the user was taken off since is left out (spaceLabels), and a pin of one
// they aren't in counts for nothing.
func (sv *Server) addSpaceLines(rq *shared.Req, sb *sidebar, private []wiki.Place, made []string, current string, at wiki.Place) {
	labels := sv.spaceLabels(rq.Who(), made)
	others := otherSpaces{made: labelled(made, labels), madeHere: access.SpaceKey(at), recent: recentSpacesOf(rq)}
	pins := sv.wk.Shared.PinsOf(rq.Who())
	for _, name := range others.made {
		if slices.Contains(pins, place.SpaceFolder(name)) {
			others.madePins = append(others.madePins, name)
		}
	}
	for _, p := range private {
		if p.Space != "" {
			others.private = append(others.private, p.Space)
			if slices.Contains(pins, p.LinkedFolder()) {
				others.privatePins = append(others.privatePins, p.Space)
			}
		}
		if p == at {
			others.privateHere = p.Space
		}
	}
	privateLines, madeLines := others.lines()
	all := spaceMenu{Label: "Your spaces"}
	if len(private) > 0 {
		sb.Private = &privateLine{Current: current == "private", Title: "Private"}
		all.Private = sv.namePrivate(rq, sb.Private, private, privateLines, at)
	}
	if len(others.made) > 0 {
		sb.Spaces = &spacesLine{Current: current == "spaces", Href: "/spaces", Tip: "Your spaces"}
		all.Made = sv.nameSpaces(rq, sb.Spaces, others, madeLines, labels)
	}
	for _, half := range [][]menuSpace{all.Private, all.Made} {
		for i := range half {
			half[i].Pinned = slices.Contains(pins, half[i].Key)
		}
	}
	if others.count() > 1 {
		sb.All = &allSpacesLine{Current: current == "spaces" && !slices.Contains(others.made, others.madeHere), Menu: all}
		if sb.Spaces != nil {
			sb.Spaces.Listed = len(others.made) == 1 && others.madeHere == ""
		}
	}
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

// nameSpaces: the Spaces line names the made spaces among others, called by
// labels. One: its home, under its title. Several: a menu of them, the ones
// opened last first, and a line for each of shown. One beside private ones
// has its line as those of several do, as pins of others take it away, and
// the line called by it is the strip's alone. It gives the menu's items, one
// space's too.
func (sv *Server) nameSpaces(rq *shared.Req, line *spacesLine, others otherSpaces, shown []string, labels map[string]string) []menuSpace {
	var items []menuSpace
	for _, name := range byRecent(others.made, others.recent) {
		items = append(items, menuSpace{Choice: access.Choice{Value: access.GroupHomeURL(name), Label: labels[name]}, Key: place.SpaceFolder(name)})
	}
	if len(others.made) == 1 {
		only := others.made[0]
		line.Href, line.Tip = access.GroupHomeURL(only), ""
		if p, ok := sv.wk.Access.PlaceAt(place.SpaceFolder(only)); ok {
			line.Tip = sv.wk.Access.SpaceTip(p, rq.Who())
			crumb, _ := sv.wk.Access.PlaceCrumb(p, rq.Who())
			line.Name = crumb.Label // the name too where titles meet, as on the lines below
		}
		line.Elsewhere = others.madeHere != "" && others.madeHere != only
		if others.count() == 1 {
			return items
		}
	} else {
		line.Menu = spaceMenu{Label: "Your spaces", Made: items}
	}
	line.Strip = true
	for _, name := range shown {
		one := access.Choice{Value: access.GroupHomeURL(name), Label: labels[name]}
		if p, ok := sv.wk.Access.PlaceAt(place.SpaceFolder(name)); ok {
			if crumb, ok := sv.wk.Access.PlaceCrumb(p, rq.Who()); ok {
				one.Label = crumb.Label // the name too only where titles meet
			}
		}
		line.Lines = append(line.Lines, placeLine{one, name == others.madeHere})
	}
	return items
}

// namePrivate: the Private line names the user's private spaces, the personal
// one first (PrivatePlaces), which the line itself is called by (its label,
// MarkLabel). With one besides it a menu of them, each leading to its home and
// called by its lock (modules.html) and its label, as the Spaces line's;
// without, the link to /private alone. Those of the others in shown have lines
// too. While the personal space is being deleted for good it isn't among
// places: the line keeps the name it has, and the others stay what they are.
// It gives the items of them all.
func (sv *Server) namePrivate(rq *shared.Req, line *privateLine, places []wiki.Place, shown []string, at wiki.Place) []menuSpace {
	var items []menuSpace
	for _, p := range places {
		home := p.Space == ""
		choice := access.Choice{Value: sv.wk.Access.HomeURL(p), Label: sv.wk.Access.MarkLabel(p, rq.Who())}
		items = append(items, menuSpace{Choice: choice, Key: p.LinkedFolder(), Default: home})
		if home {
			line.Title = choice.Label
		} else if slices.Contains(shown, p.Space) {
			line.Lines = append(line.Lines, placeLine{choice, p == at})
		}
	}
	if slices.ContainsFunc(items, func(s menuSpace) bool { return !s.Default }) {
		line.Menu = spaceMenu{Label: "Your private spaces", Private: items}
	}
	return items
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
