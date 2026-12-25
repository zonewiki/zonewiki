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

// Zonewiki's modules: the wiki, the tasks, your Private home, and the
// notes. Every view names the one it belongs to (<body data-module>:
// "private" for a page in your private folder); the matching links are
// aria-current, and js/actions.js makes "New" create that module's kind.
// The phone's bar has two groups by kind, the pages (Wiki, Private)
// and your tools (Tasks, Notes); the sidebar has an order of its own
// (navSections). Private and Notes carry a lock, as only you see them. Who has no private folder (a visitor) has one group.
var modules = [][3]string{{"wiki", "Wiki", "/"}, {"spaces", "Spaces", "/spaces"}, {"private", "Private", "/private"}, {"tasks", "Tasks", "/tasks"}, {"notes", "Notes", "/notes"}}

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

// tasksLinkHref: where the Tasks links go: back to the view of the list
// switcher /tasks showed last in this browser (tasksPlaceCookie), while
// the user still sees it there and the page may link to it (linksPlace);
// else My tasks (/tasks?list=mine), or All tasks (/tasks) to who has none
// (a viewer: HasMine). With no list in the wiki /tasks, which is the same
// tasks.
func (sv *Server) tasksLinkHref(rq *shared.Req) string {
	_, href := sv.tasksLinkPlace(rq)
	return href
}

// tasksLinkPlace: the key of the view the Tasks links go to (tasksLinkHref),
// and where it is.
func (sv *Server) tasksLinkPlace(rq *shared.Req) (place, href string) {
	if len(sv.wk.Tasks.TaskListsFor(rq)) == 0 {
		return "all", "/tasks"
	}
	place = rq.TasksPlace // on /tasks the view it shows, else the cookie's
	if place == "" && rq.Asked != nil {
		if value, ok := rq.Asked.Cookie(tasksPlaceCookie); ok {
			place, _ = url.QueryUnescape(value)
		}
	}
	if href := sv.wk.Tasks.PlaceHrefFor(rq, place); href != "" && sv.linksPlace(rq, place) {
		return place, href
	}
	if !sv.wk.Tasks.HasMine(rq.Who()) {
		return "all", "/tasks"
	}
	return "mine", tasklogic.MineHref
}

// linksPlace: the page around may link to the view place. In sharing mode,
// which names no space there, a list only if it is known to be the main
// space's: its address has its space's name.
func (sv *Server) linksPlace(rq *shared.Req, place string) bool {
	ref, isList := strings.CutPrefix(place, "list:")
	if !rq.Sharing || !isList {
		return true
	}
	l, ok := tasksyntax.ResolveList(ref, sv.wk.Tasks.TaskListsFor(rq))
	return ok && l.Owner.Shared()
}

// tasksLines: the lines of the sidebar's section Tasks where the lists
// themselves don't stand (every view but /tasks): My tasks (All tasks for who
// has none, and in a wiki without lists) with the Tasks link's counts, which
// are its, and the view the link goes back to (tasksLinkPlace) where that is
// another, without a number: in sharing mode no space's list but the main's.
func (sv *Server) tasksLines(rq *shared.Req, counts wiki.TaskCounts) []TaskPlace {
	all := TaskPlace{Key: "all", Label: "All tasks", Title: "Every task you see, in whatever list", Href: "/tasks"}
	mine := TaskPlace{Key: "mine", Label: "My tasks", Title: "Your own tasks and what is assigned to you", Href: tasklogic.MineHref}
	place, _ := sv.tasksLinkPlace(rq)
	first := all
	if len(sv.wk.Tasks.TaskListsFor(rq)) > 0 && sv.wk.Tasks.HasMine(rq.Who()) {
		first = mine
	}
	first.Counts = counts
	out := []TaskPlace{first}
	switch ref, isList := strings.CutPrefix(place, "list:"); {
	case place == first.Key:
	case isList:
		if l, ok := tasksyntax.ResolveList(ref, sv.wk.Tasks.TaskListsFor(rq)); ok {
			out = append(out, sv.listPlace(rq.Who(), l))
		}
	case place == tasksyntax.InboxRef:
		out = append(out, sv.inboxPlace(rq.Who()))
	default:
		out = append(out, all)
	}
	for i := range out {
		out[i].Current = rq.TasksPlace == out[i].Key
	}
	return out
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

// moduleLink: a module's line in the sidebar and tab in the phone's
// bar. Counts: the Tasks link's (nil for the others); Own: only the user sees what is
// behind it (Private, Notes); Menu: not a link but the entry
// that stands for the menu (the user menu).
type moduleLink struct {
	Key, Label, Href string
	Current          bool
	Counts           *wiki.TaskCounts
	Group            int
	Own              bool
	Menu             bool
	Tip              string // the Spaces link's tooltip: the one space and who sees it, or "Your spaces"
	// Name: the title of the one space the user is in, which the Spaces
	// line is called by. Items: what the line opens as a menu
	// (js/chrome.js), MenuLabel the menu's name: the several made spaces
	// the user is in (spacesLink), their private spaces (privateLink);
	// Find, more than menuFindFrom of them: the menu has a field that
	// narrows them. The tab bar's Spaces goes to /spaces, its Private opens
	// the menu as the line does.
	// The Wiki line's Name is the main space's title; LogoOnly: the user
	// isn't in the main space, and there is no Wiki line and no tab, the logo
	// alone (wikiLink).
	Name      string
	LogoOnly  bool
	Items     []access.Choice
	MenuLabel string
	Find      bool
	// Lines: those of Items the sidebar shows beside this link where its
	// names stand, at most linesMost, in the order of their names. More:
	// there are others, and a last line opens the menu (Private; the Spaces
	// line does it itself).
	Lines []placeLine
	More  bool
	// Tasks: the Tasks link's lines in the sidebar (tasksLines).
	Tasks []TaskPlace
	// NotHere: the view is of a space the sidebar doesn't name (an archived
	// one), so the line called by another isn't current; the tab is.
	NotHere bool
}

// placeLine: a space's own line in the sidebar, one of its link's Items;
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

// LineCurrent: the aria-current of its line in the sidebar: "page", "true"
// where one of its Lines is the view's (the strip, which hides those, shades
// this one), "" where it isn't the view's.
func (l moduleLink) LineCurrent() string {
	switch {
	case !l.Current || l.NotHere:
		return ""
	case slices.ContainsFunc(l.Lines, func(line placeLine) bool { return line.Current }):
		return "true"
	}
	return "page"
}

// LineLabel: what its line in the sidebar is called.
func (l moduleLink) LineLabel() string {
	switch {
	case l.Name != "":
		return l.Name
	case l.Key == "spaces":
		return "All your spaces"
	}
	return l.Label
}

// TaskLines: the Tasks link's lines (tasksLines), for the sidebar.
func (sh *pageShell) TaskLines() []TaskPlace {
	for _, l := range sh.ModuleLinks {
		if l.Key == "tasks" {
			return l.Tasks
		}
	}
	return nil
}

// navSection: a section of the sidebar (Key, its name in foldCookie), its
// heading and the lines under it. Folded: this browser shows of them only the
// one of the view.
type navSection struct {
	Key, Title string
	Links      []moduleLink
	Folded     bool
}

// navSections: links (moduleLinks) as the sidebar has them: first the lines
// before its sections, Notes and with one private space Private; then the
// sections: Private spaces with several, Spaces (the main space's line and the
// made spaces'), and Tasks. visitor: a public wiki's, who has the wiki's line
// alone and no section to fold.
func navSections(links []moduleLink, folded []string, visitor bool) (first []moduleLink, sections []navSection) {
	private, spaces, tasks := navSection{Key: "private", Title: "Private spaces"}, navSection{Key: "spaces", Title: "Spaces"}, navSection{Key: "tasks", Title: "Tasks"}
	for _, l := range links {
		switch {
		case l.Menu || l.LogoOnly:
		case l.Key == "notes" || visitor:
			first = append([]moduleLink{l}, first...)
		case l.Key == "private" && len(l.Lines) == 0:
			first = append(first, l)
		case l.Key == "private":
			private.Links = append(private.Links, l)
		case l.Key == "tasks":
			tasks.Links = append(tasks.Links, l)
		default:
			spaces.Links = append(spaces.Links, l)
		}
	}
	for _, s := range []navSection{private, spaces, tasks} {
		if len(s.Links) > 0 {
			s.Folded = slices.Contains(folded, s.Key)
			sections = append(sections, s)
		}
	}
	return first, sections
}

// LineTitle: the tooltip of its line in the sidebar, which names it where
// the strip shows the icon alone.
func (l moduleLink) LineTitle() string {
	switch {
	case l.Tip != "":
		return l.Tip
	case l.Counts != nil:
		return l.Counts.Title
	case l.Own:
		return l.Label + ": only you see it"
	}
	return l.Label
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

// spacesLink: the Spaces link of the sidebar, for the made spaces the
// user is in (MenuSpaces). One space: its home, under its title. Several: a
// menu of them, and lines for some (shownOf), at's among them. In sharing
// mode, which names no space around the page, neither: All your spaces,
// leading to their list, as several do without the menu. at: the place of
// the view, one the user sees (currentPlace), or none. One of spaces the
// user was taken off since is left out (spaceLabels).
func (sv *Server) spacesLink(rq *shared.Req, link *moduleLink, spaces []string, at wiki.Place) {
	labels := sv.spaceLabels(rq.Who(), spaces)
	spaces = labelled(spaces, labels)
	here := access.SpaceKey(at)
	switch {
	case rq.Sharing || len(spaces) == 0:
		link.Tip = "Your spaces"
	case len(spaces) == 1:
		link.Href = access.GroupHomeURL(spaces[0])
		if p, ok := sv.wk.Access.PlaceAt(place.SpaceFolder(spaces[0])); ok {
			link.Tip = sv.wk.Access.SpaceTip(p, rq.Who())
			crumb, _ := sv.wk.Access.PlaceCrumb(p, rq.Who())
			link.Name = crumb.Label // the name too where titles meet, as on the lines below
		}
		link.NotHere = here != "" && here != spaces[0]
	default:
		var recent []string
		if rq.Asked != nil {
			if value, ok := rq.Asked.Cookie(recentSpacesCookie); ok {
				recent = recentSpaces(value)
			}
		}
		choice := func(name string) access.Choice {
			return access.Choice{Value: access.GroupHomeURL(name), Label: labels[name]}
		}
		for _, name := range byRecent(spaces, recent) { // the ones opened last first
			link.Items = append(link.Items, choice(name))
		}
		for _, name := range shownOf(spaces, recent, here) {
			line := choice(name)
			if p, ok := sv.wk.Access.PlaceAt(place.SpaceFolder(name)); ok {
				if crumb, ok := sv.wk.Access.PlaceCrumb(p, rq.Who()); ok {
					line.Label = crumb.Label // the name too only where titles meet
				}
			}
			link.Lines = append(link.Lines, placeLine{line, name == here})
		}
		link.Tip, link.MenuLabel, link.Find = "Your spaces", "Your spaces", len(spaces) > menuFindFrom
	}
}

// wikiLink: the Wiki link of the sidebar, the main space's. Who sees the
// main space finds it called by the space's title (Wiki where its file sets
// none), as the Spaces line is by its one space's; the tab bar keeps the
// word Wiki. Who doesn't (its list narrowed, or off for all but its owners)
// keeps the logo alone, still leading to /, which takes them to their
// personal space's home (Server.home), with no line and no tab. In sharing
// mode, which names no space around the page, the line says Wiki.
func (sv *Server) wikiLink(rq *shared.Req, link *moduleLink) {
	title := sv.wk.Access.SpaceTitleTo(place.Everyone(), rq.Who())
	link.LogoOnly = title == "" // they don't see it
	if link.LogoOnly || rq.Sharing {
		return
	}
	link.Name = title
	link.Tip = link.Name // the whole title, where the line cuts a long one
}

// privateLink: the Private link of the sidebar, for the private spaces
// of the user, the personal one first (PrivatePlaces). With one besides
// the personal space a menu of them, each leading to its home and called
// by 🔒 (modules.html) and its label (MarkLabel), as the Spaces line's; without, or in
// sharing mode, which names no space around the page, the link to
// /private alone. The others have lines too, the first by title and at's,
// the place of the view (shownOf).
func (sv *Server) privateLink(rq *shared.Req, link *moduleLink, places []wiki.Place, at wiki.Place) {
	if rq.Sharing || len(places) < 2 {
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
	shown := shownOf(names, nil, here)
	for _, p := range places {
		choice := access.Choice{Value: sv.wk.Access.HomeURL(p), Label: sv.wk.Access.MarkLabel(p, rq.Who())}
		link.Items = append(link.Items, choice)
		if slices.Contains(shown, p.Space) {
			link.Lines = append(link.Lines, placeLine{choice, p == at})
		}
	}
	link.More = len(names) > linesMost
	link.MenuLabel, link.Find = "Your private spaces", len(places) > menuFindFrom
}

// moduleLinks: the module links (where each goes, whether it is the current
// view's, the Tasks's counts, the group it is shown in, whether only you see
// it). Private follows Wiki, Tasks and Notes are a group of their
// own. The list ends with the menu ("menu": the desktop's button at the top
// right; who is signed in and Sign out too), for everyone but a public
// wiki's visitor. current is the view's module and at its place (currentPlace).
func (sv *Server) moduleLinks(rq *shared.Req, current string, at wiki.Place) []moduleLink {
	private := sv.wk.Access.PrivatePlaces(rq.Who())
	users := len(private) > 0 // a user with Private: the pages and their tools apart
	viewer := sv.wk.Access.IsViewer(sv.wk.Store.Settings(), rq.Who().Name)
	var out []moduleLink
	spaces := sv.wk.Access.MenuSpaces(rq.Who()) // the made spaces the user is in, but the archived ones: Spaces, for who is in one
	for _, m := range modules {
		if m[0] == "private" && !users || viewer && (m[0] == "private" || m[0] == "notes") {
			continue // a viewer makes nothing: no private pages, no notes
		}
		if m[0] == "spaces" && len(spaces) == 0 {
			continue
		}
		if rq.Who().Name == store.Visitor && m[0] != "wiki" {
			continue // a visitor has the wiki's pages alone
		}
		group := 0
		if users && (m[0] == "tasks" || m[0] == "notes") {
			group = 1
		}
		href := m[2]
		if m[0] == "tasks" {
			href = sv.tasksLinkHref(rq)
		}
		own := users && (m[0] == "private" || m[0] == "notes")
		link := moduleLink{Key: m[0], Label: m[1], Href: href, Current: current == m[0], Group: group, Own: own}
		if m[0] == "wiki" {
			sv.wikiLink(rq, &link)
		}
		if m[0] == "spaces" {
			sv.spacesLink(rq, &link, spaces, at)
		}
		if m[0] == "private" {
			sv.privateLink(rq, &link, private, at)
		}
		if m[0] == "tasks" {
			counts := sv.taskCountsOnce(rq)
			counts.New = 0 // the news is Updates', on the bell
			link.Counts, link.Tasks = &counts, sv.tasksLines(rq, counts)
		}
		out = append(out, link)
	}
	if rq.Who().Name != store.Visitor {
		out = append(out, moduleLink{Key: "menu", Label: "Account", Menu: true})
	}
	return out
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
// (navSection), joined by dots, cleared when none is (js/sidebar.js), named as
// sharingCookie is (pageShell.FoldCookie). Only whether a section's key is
// among them is read; it names no space, so signing out leaves it.
const foldCookie = "zone-nav-folded"

// navFolded: what the request's foldCookie holds.
func navFolded(rq *shared.Req) []string {
	if rq.Asked == nil {
		return nil
	}
	v, _ := rq.Asked.Cookie(foldCookie)
	return strings.Split(v, ".")
}
