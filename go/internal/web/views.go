// Zonewiki's views: the page shell every view shares, the
// breadcrumb and sidebar, menus and dialogs, side columns, around
// each view's template (templates/, html/template, auto-escaped). A value
// that is HTML Zonewiki built itself is a template.HTML; nothing else is.

package web

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"html"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/news"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pages"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/spaces"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
)

//go:embed templates
var templateFS embed.FS

// M is a template's data.
type M = map[string]any

// wikiFolders: the folders /new and /import name to their reader, as the
// wiki's layout keeps them.
type wikiFolders struct {
	user string // the reader's name
}

// Space: the folder of the made space name.
func (f wikiFolders) Space(name string) string { return place.SpaceFolder(name) }

// Own: the folder of the reader's personal space, where "Only you" puts
// a page (Access.PrivateFolder), not the one their private spaces lie in too.
func (f wikiFolders) Own() string { return place.UserFolder(f.user) }

// PrivateSpace: the folder of the reader's private space name, one the
// wiki has (Access.PrivateSpaces), so never without a folder.
func (f wikiFolders) PrivateSpace(name string) string {
	folder, _ := place.PrivateSpaceFolder(f.user, name)
	return folder
}

var funcs = template.FuncMap{
	"url": mdtext.PathURL,
	// public: the URL of a file of public/, under its stamp (publicURL).
	"public": publicURL,
	"dict": func(kv ...any) M {
		m := M{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	},
	"add":      func(a, b int) int { return a + b },
	"lockName": lockName,
	// text escapes only what HTML needs: html/template also writes "+" as
	// &#43;, which reads the same but isn't the text a test looks for.
	"text": func(s string) template.HTML { return template.HTML(html.EscapeString(s)) },
	// initial: a name's first letter, upper case (the user button's face).
	"initial": func(s string) string {
		if s == "" {
			return ""
		}
		r, _ := utf8.DecodeRuneInString(s)
		return strings.ToUpper(string(r))
	},
	"lowerFirst": func(s string) string {
		r, n := utf8.DecodeRuneInString(s)
		return strings.ToLower(string(r)) + s[n:]
	},
}

// partials: the layout and partials, whose named templates Go code renders
// too (the breadcrumb, the task list embed, macros); views: each view's
// template with them.
var partials = template.Must(template.New("").Funcs(funcs).ParseFS(templateFS,
	"templates/layout.html", "templates/partials/*.html"))

var views = func() map[string]*template.Template {
	views := map[string]*template.Template{}
	for _, name := range []string{"login.html", "view.html", "edit.html", "new.html", "folder.html", "notes.html",
		"hidden.html", "nosuchpage.html", "deleted_page.html", "tasks_page.html", "updates.html", "search.html", "history/changes.html", "history/deleted.html",
		"history/diff.html", "history/diff_uncommitted.html", "history/history.html",
		"history/revision.html", "history/uncommitted.html", "users.html", "admin_wiki.html", "groups.html", "spaces.html", "welcome.html", "signup.html", "forgot.html", "assistant.html",
		"password.html", "appearance.html", "email.html", "usage.html", "oauth.html", "help.html",
		"setup.html", "import.html"} {
		views[name] = template.Must(template.Must(partials.Clone()).ParseFS(templateFS, "templates/"+name))
	}
	return views
}()

// macro renders a named template of the partials to HTML.
func macro(name string, data any) template.HTML {
	var b bytes.Buffer
	if err := partials.ExecuteTemplate(&b, name, data); err != nil {
		oplog.Logf("rendering %s: %v", name, err)
	}
	return template.HTML(b.String())
}

// iconSign is the interface's sign name (sign_… in partials/icons.html) as
// HTML, for markup put together in Go: read by a screen reader as label,
// hidden with "", where the words beside it say it.
func iconSign(name, label string) string { return string(macro("sign_"+name, label)) }

// privateSaid: a label that says "Private" by itself (js/icons.js placeLabel).
var privateSaid = regexp.MustCompile(`^Private(/| · | \(|$)`)

// lockName: how a screen reader reads the lock before a place's label:
// "" where the label says "Private" itself.
func lockName(label string) string {
	if privateSaid.MatchString(label) {
		return ""
	}
	return "Private"
}

// diffLine is a line of a unified diff with its class.
type diffLine struct{ Class, Text string }

// diffLines: a unified diff as classed lines: git's file headers (before a
// file's first @@) are left out; a hunk header is a quiet "⋯".
func diffLines(diff string) []diffLine {
	var lines []diffLine
	inHeader := false
	for _, l := range mdtext.SplitLines(diff) {
		line := mdtext.LineBody(l)
		if strings.HasPrefix(line, "diff --git ") {
			inHeader = true
		}
		switch {
		case strings.HasPrefix(line, "@@"):
			inHeader = false
			lines = append(lines, diffLine{"diff-hunk", "⋯"})
		case inHeader:
		case strings.HasPrefix(line, "+"):
			lines = append(lines, diffLine{"diff-add", line})
		case strings.HasPrefix(line, "-"):
			lines = append(lines, diffLine{"diff-del", line})
		default:
			lines = append(lines, diffLine{"diff-ctx", line})
		}
	}
	return lines
}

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
	name := hostCookieName(r, tasksPlaceCookie)
	if c, err := r.Cookie(name); err == nil && c.Value == value {
		return
	}
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/",
		HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode})
}

// forgetRemembered: clears what this browser remembers of its user's
// views (tasksPlaceCookie, recentSpacesCookie), as a session ends or
// begins: they name spaces, which the next person on the browser may not
// be in. Only a cookie the request has is cleared; over https the plain
// names too, left from before the cookies were named for the scheme.
func forgetRemembered(w http.ResponseWriter, r *http.Request) {
	names := []string{hostCookieName(r, tasksPlaceCookie), hostCookieName(r, recentSpacesCookie)}
	if isHTTPS(r) {
		names = append(names, tasksPlaceCookie, recentSpacesCookie)
	}
	for _, name := range names {
		if _, err := r.Cookie(name); err == nil {
			http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: "/", MaxAge: -1,
				HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode})
		}
	}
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
	old, cookie := "", hostCookieName(r, recentSpacesCookie)
	if c, err := r.Cookie(cookie); err == nil {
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
	if value == old {
		return
	}
	http.SetCookie(w, &http.Cookie{Name: cookie, Value: value, Path: "/", MaxAge: 365 * 24 * 3600,
		HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode})
}

// moduleLinks: the module links (where each goes, whether it is the current
// view's, the Tasks's counts, the group it is shown in, whether only you see
// it). Private follows Wiki, Tasks and Notes are a group of their
// own. The list ends with the menu ("menu": the desktop's button at the top
// right; who is signed in and Sign out too), for everyone but a public
// wiki's visitor.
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

// moduleLinks: the sidebar's modules for who asks, current the view's and at
// its place (currentPlace).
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

// breadcrumbView: what the breadcrumb template shows.
type breadcrumbView struct {
	Crumbs     []access.Crumb
	Key, Title string // the view's name for the navigation trail
	Sign       string // the last crumb's, kept in the trail beside the title
	HasKey     bool   // false: no trail stop
	RightHTML  template.HTML
	AppName    string
}

// breadcrumb: a phone's logo, then crumbs. key and title name the
// view for the navigation trail (js/chrome.js); hasKey false: no trail stop.
func (sv *Server) breadcrumb(rq *shared.Req, crumbs []access.Crumb, key string, hasKey bool, title string, right template.HTML) template.HTML {
	sign := "" // a place's own folder's alone: any other view ends in a crumb without one
	if len(crumbs) > 0 {
		sign = crumbs[len(crumbs)-1].Sign
	}
	return macro("breadcrumb", breadcrumbView{Crumbs: crumbs, Key: key, HasKey: hasKey, Title: title, Sign: sign,
		RightHTML: right, AppName: store.AppName})
}

// buildBreadcrumb: a page's breadcrumb: its folders (folderCrumbs, each
// leading to its folder view), the page, and extra crumbs after it. The
// page is a link when more follows or with a query (added to it, e.g.
// "?tag=task").
//
// A page in a private or a group's folder names its place, not its path:
// "Private › Diary" and "dev › Roadmap", the first crumb with the place's
// sign and leading to its folder view, so such a folder is never taken for
// one of the wiki's; a page of the main space names its top first (folderCrumbs), for
// who is in it. A folder its asker finds nothing in is a plain word, as its view
// would answer 404: for a page they find, none (it is in each); for one
// they read but don't find (HiddenPage: the wiki's guide's pulls, outside
// the main space), one not made yet or deleted, those below the deepest
// they find something in (FoundFolder: a walk of those folders alone),
// and the top (the main space's folder) where its view would list nothing.
func (sv *Server) buildBreadcrumb(rq *shared.Req, slug, title string, right template.HTML, query string, extra ...access.Crumb) template.HTML {
	dir := path.Dir(slug)
	crumbs := sv.folderCrumbs(rq, dir)
	// A page the store couldn't tell is there is shown as one not there:
	// its crumbs those of the folders found, no more.
	if there, err := sv.wk.Pages.PageThere(rq, slug); len(crumbs) > 0 && (err != nil || !there || sv.wk.Pages.HiddenPage(rq, slug)) {
		found := map[string]bool{}
		f, ok := sv.wk.Pages.FoundFolder(rq, dir)
		top := place.MainFolder()
		found[folderURL(top)] = ok // a folder of the main space found: the top lists it
		if !ok && crumbs[0].Href == folderURL(top) {
			// or any page of it, as its view would list
			_, found[folderURL(top)] = sv.wk.Pages.FoundFolder(rq, top)
		}
		for ; ok && f != "."; f = path.Dir(f) {
			found[folderURL(f)] = true
		}
		for i := range crumbs {
			if !found[crumbs[i].Href] {
				crumbs[i].Href = ""
			}
		}
	}
	href := ""
	if len(extra) > 0 || query != "" {
		href = mdtext.PathURL("page", slug) + query
	}
	crumbs = append(crumbs, access.Crumb{Label: title, Href: href})
	return sv.breadcrumb(rq, append(crumbs, extra...), slug, true, title, right)
}

// builtInBreadcrumb: the breadcrumb of a view in no space (Deleted Pages,
// Uncommitted Changes): its name first, a link to href when more follows.
// key: the view's in the navigation trail, which no page's slug can be.
func (sv *Server) builtInBreadcrumb(rq *shared.Req, key, title, href string, right template.HTML, extra ...access.Crumb) template.HTML {
	if len(extra) == 0 {
		href = ""
	}
	return sv.breadcrumb(rq, append([]access.Crumb{{Label: title, Href: href}}, extra...), key, true, title, right)
}

// pageShell: what every page's layout shows (templates/layout.html and the
// partials it calls with it: shortcuts, top_actions, action_bar), the same
// for every view. Templates reach it as .Shell.
type pageShell struct {
	Title              string       // the window's title, and a view's heading
	Editing, Wide      bool         // the editor's page (body.editing), in its page's frame; a page view's side columns
	ShowActions        bool         // new note, new task, search (not on the login page)
	BadgeInForm        bool         // the remote badge in the view's form (the login page), not the corner
	Module             string       // the module the page is in (currentPlace)
	ModuleLinks        []moduleLink // the sidebar's and the action bar's links (moduleLinks); none before a login
	Sharing, Users     bool
	SharingCookie      string       // the sharing mode cookie's name for the scheme (hostCookieName), for the script to write
	NavFirst           []moduleLink // the sidebar's lines before its sections, and
	NavSections        []navSection // those (navSections)
	NavCookie          string       // navCookie's, likewise; "" where there is no sidebar
	FoldCookie         string       // foldCookie's, likewise
	NavCollapsed       bool         // the sidebar is a strip of icons at every width (navCookie)
	Theme              string       // light or dark, chosen for this browser (themeCookie); "": as the device
	LightMedia         string       // the media the light stylesheets are linked for, and the dark ones (themeMedia)
	DarkMedia          string
	Semantic           string // SemanticStatus
	AppName, Version   string
	Build, SourceURL   string
	Commit             string // the build's commit, "" when unknown
	Dirty, AllowRemote bool
	Locale, DateFormat string
	SignOut            bool   // signed in, so Sign out is offered
	Notice             string // the notice setting: a line at the top of every page, for everyone
	Imprint, Privacy   string // the imprint and privacy settings' links, for whoever isn't signed in; "" for the signed in and in the editor
	ChangePassword     bool   // signed in, and the password is theirs to change (no shared account's)
	// Settings: the settings pages as tabs (settingsTabs): the menu's
	// Settings opens the first; nil where there is one page alone, which the
	// menu then names. SettingsTab: the one this view is, "" on any other.
	Settings    []settingsTab
	SettingsTab string
	User        string // who is signed in; "" for a visitor
	Watches     bool   // they can watch pages: the menu has Watched pages
	Changes     bool   // git keeps the wiki's history: the menu has Changes
	// Updates: they have Updates (hasUpdates): the sidebar has its bell,
	// with UpdatesNew, how many things are new for them (updatesCount);
	// UpdatesOpen: this view is it.
	Updates     bool
	UpdatesNew  int
	UpdatesOpen bool
	Admin       bool // they are an admin: the user menu offers Admin
	Usage       bool // they see the wiki's usage (seesUsage): the help dialog links to it
	Viewer      bool // they are a viewer: nothing to make (no New note, New task)
	// Visitor: nobody is signed in, and the wiki is public (access.go): the
	// wiki's pages alone, no tasks or notes; SignIn: where they sign in, to
	// come back to this view.
	Visitor bool
	SignIn  string
	// Report: the "Report a problem" dialog (report.go); nil where there is
	// none: the menu then has no item for it.
	Report *reportForm
	// Team: someone besides them uses the wiki (team): the doors that make
	// team things (Assign, Follow, Tell, Discuss, By person, the Changes'
	// By) show; body data-team for the JS. CanAssign: someone else may be
	// given their tasks (canAssign): the ? dialog names a, Assign.
	Team, CanAssign bool
	// Groups: the groups whose places are theirs (SpacesFor), for the
	// search modal's Where menu; nil for a visitor.
	Groups []string
	// SpaceLabels: what each of Groups is called on the screen, by its
	// name, for every menu and form that offers a space: they show the
	// title and the name (SpaceLabel) and send the name.
	SpaceLabels map[string]string
	// MainLabel: what those menus call the main space (wiki.MainLabel).
	MainLabel string
	// PrivateWhere: the user's private spaces besides the personal one,
	// for search's Where, each its in: (private/<name>) and its label
	// (MarkLabel); none in sharing mode.
	PrivateWhere []access.Choice
	// SpaceOrder: the names of Groups in the order a view of tasks over
	// several spaces shows them (wiki.SpaceOrder), a space between two.
	SpaceOrder string
}

// view: what every view's data embeds, its fields the template's; page
// sets its Shell (.Shell in the templates).
type view struct{ Shell *pageShell }

func (v *view) setShell(s *pageShell) { v.Shell = s }

// viewData: a view's data, a struct embedding view (nil: a view that
// shows only the shell).
type viewData interface{ setShell(*pageShell) }

// shellSpaces: what the page shell says of the spaces the user is in
// (SpacesFor): what each is called, for a view's own forms too (a new page's For),
// and, but in sharing mode, which names no space around the page, them
// in search's Where and the order of the tasks' views. A signed-out page's
// frame (no name) is no one's and names no space, though Zonewiki itself,
// nameless too, is in the main space.
func (sv *Server) shellSpaces(rq *shared.Req, sh *pageShell, spaces []string) {
	if rq.User.Name == "" {
		return
	}
	sh.SpaceLabels = sv.spaceLabels(rq.User, spaces)
	sh.MainLabel = sv.wk.Access.MainLabel(rq.User)
	if !rq.Sharing {
		sh.Groups = labelled(spaces, sh.SpaceLabels)
		sh.SpaceOrder = strings.Join(sv.wk.Access.SpaceOrder(rq.User), " ")
		sh.PrivateWhere = sv.wk.Access.PrivateWhere(rq.Who())
	}
}

// page renders a view (its template) in the page shell. noActions drops
// the action buttons, new note and search (the login page has nothing to
// search or write). wide: a page view with side columns on big screens;
// editing: the editor, in its page's frame (no imprint).
func (sv *Server) page(w http.ResponseWriter, rq *shared.Req, status int, name, title string, o shell, data viewData) {
	s := sv.wk.Store.Settings()
	sh := &pageShell{
		Title: title, Editing: o.editing, Wide: o.wide, ShowActions: !o.noActions,
		BadgeInForm: o.badgeInForm, Sharing: rq.Sharing, Semantic: sv.wk.Search.SemanticStatus(),
		AppName: store.AppName, Version: store.Version, Build: sv.wk.Store.Cfg.Build, SourceURL: store.SourceURL, AllowRemote: sv.wk.Store.Cfg.AllowRemote,
		Locale: s.Locale, DateFormat: s.DateFormat,
		// Only signed in: the login page has no one to sign out.
		SignOut: s.AuthOn() && rq.SignedIn(), ChangePassword: sv.mayChangePassword(rq), User: rq.User.Name, Users: s.Users != nil, Admin: s.IsAdmin(rq.User.Name),
		Viewer: sv.wk.Access.IsViewer(s, rq.User.Name), Notice: s.Notice,
	}
	if !o.editing && !rq.SignedIn() {
		sh.Imprint, sh.Privacy = s.Imprint, s.Privacy
	}
	if rq.User.Name == store.Visitor {
		// No name, nothing of users (private pages, assignees), nothing to
		// make but, where visitors edit, pages.
		sh.User, sh.Users, sh.Viewer, sh.Visitor = "", false, true, true
		sh.SignIn = rq.Asked.SignIn
	}
	sh.SharingCookie = prefCookieName(rq, sharingCookie)
	carrySharingOn(w, rq)
	sh.Theme = chosenTheme(rq)
	sh.LightMedia, sh.DarkMedia = themeMedia(sh.Theme)
	sh.Team, sh.CanAssign = sv.team(s, sh.User), sv.canAssignIn(s, sh.User)
	if sh.Users {
		sv.shellSpaces(rq, sh, sv.wk.Access.SpacesFor(rq.User))
	}
	sh.Settings, sh.SettingsTab = sv.settingsTabs(rq), o.settings
	sh.Usage = sv.seesUsage(rq)
	module, at := sv.currentPlace(rq, o.settings)
	sh.Module = module
	if sh.ShowActions {
		sh.ModuleLinks = sv.moduleLinks(rq, module, at)
		sh.NavFirst, sh.NavSections = navSections(sh.ModuleLinks, navFolded(rq), rq.Who().Name == store.Visitor)
		sh.NavCookie, sh.NavCollapsed = prefCookieName(rq, navCookie), navCollapsed(rq)
		sh.FoldCookie = prefCookieName(rq, foldCookie)
		sh.Changes = sv.wk.Store.Cfg.Caps.History
		if sh.Updates = sv.wk.Tasks.HasUpdatesFor(rq); sh.Updates {
			sh.UpdatesNew, sh.UpdatesOpen = sv.updatesCount(rq), rq.Asked != nil && rq.Asked.Path == tasklogic.UpdatesHref
		}
		sh.Watches = sv.wk.Shared.MayWatch(rq.User) && sv.wk.Store.Cfg.Caps.History
		sh.Report = sv.reportFormOf(rq)
	}
	// The build's commit, shown in the page's corner (zone_build): "abc1234 2026-09-26 12:00 +dirty".
	if fields := strings.Fields(sv.wk.Store.Cfg.Build); sv.wk.Store.Cfg.Build != "unknown" && len(fields) > 0 {
		sh.Commit, sh.Dirty = fields[0], strings.Contains(sv.wk.Store.Cfg.Build, "+dirty")
	}
	if data == nil {
		data = &view{}
	}
	data.setShell(sh)
	drawView(w, status, name, data, o.undrawn)
}

// drawView draws the view name of data in its layout and answers with it.
// Where the template fails undrawn answers, a 500 where it is nil.
func drawView(w http.ResponseWriter, status int, name string, data viewData, undrawn func()) {
	var buf bytes.Buffer
	if err := views[name].ExecuteTemplate(&buf, "layout", data); err != nil {
		oplog.Logf("rendering %s: %v", name, err)
		if undrawn != nil {
			undrawn()
			return
		}
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

// team: some user besides me uses the wiki (not disabled, not waiting
// for approval; a viewer counts: they read and are told), so the doors
// that make team things show. False for a visitor and for no name (a
// wiki not named yet): fewer doors, never more rights.
func (sv *Server) team(s *wiki.Settings, me string) bool {
	if me == "" || me == store.Visitor {
		return false
	}
	for name, u := range s.Users {
		if name != me && u != nil && !u.Disabled && !u.Pending {
			return true
		}
	}
	return false
}

// shell: how a view sits in the page shell.
//
// settings: the view is one of the settings pages, this tab of theirs
// (settingsTabs).
//
// undrawn: answers in place of a 500 where the view can't be drawn
// (drawView).
type shell struct {
	editing, noActions, wide, badgeInForm bool
	settings                              string
	undrawn                               func()
}

// settingsTab: one of the settings pages, a tab of the row they share.
type settingsTab struct{ Key, Label, Href string }

// mayChangePassword: who asks is signed in with a password that is theirs
// to change in the browser: a user's of the settings (passwordUser, as
// /password asks), not a shared account's.
func (sv *Server) mayChangePassword(rq *shared.Req) bool {
	u := passwordUser(sv.wk.Store.Settings(), rq.User.Name)
	return rq.SignedIn() && u != nil && !u.Shared
}

// settingsTabs: the pages about whoever is signed in, which the menu has
// as one entry, Settings, and which show each other as a row of tabs
// (partials/settings_tabs.html): Connect an assistant, Change password
// where there is one of theirs to change, Notifications for a user of a
// wiki that sends mail (email.go), Appearance, Groups, Spaces, and Usage
// for an admin (seesUsage). Each keeps its own address; the menu's entry
// opens the first. Nil for a visitor.
func (sv *Server) settingsTabs(rq *shared.Req) []settingsTab {
	if rq == nil || rq.Asked == nil || rq.User.Name == store.Visitor {
		return nil
	}
	tabs := []settingsTab{{"assistant", "Assistant", "/assistant"}}
	if sv.mayChangePassword(rq) {
		tabs = append(tabs, settingsTab{"password", "Password", "/password"})
	}
	if sv.hasMailTab(rq) {
		tabs = append(tabs, settingsTab{"notifications", "Notifications", "/notifications"})
	}
	tabs = append(tabs, settingsTab{"appearance", "Appearance", "/appearance"})
	if rq.User.Name != "" {
		tabs = append(tabs, settingsTab{"groups", "Groups", "/groups"}, settingsTab{"spaces", "Spaces", "/spaces"})
	}
	if sv.seesUsage(rq) {
		tabs = append(tabs, settingsTab{"usage", "Usage", "/usage"})
	}
	if len(tabs) < 2 {
		return nil
	}
	return tabs
}

// settingsCrumb: a settings page's breadcrumb: Settings where the pages are
// tabs, the page's own name (own) where it stands alone.
func (sv *Server) settingsCrumb(rq *shared.Req, own string) []access.Crumb {
	if sv.settingsTabs(rq) != nil {
		return []access.Crumb{{Label: "Settings", Href: ""}}
	}
	return []access.Crumb{{Label: own, Href: ""}}
}

// sharingCookie: set to 1 by a browser in sharing mode, to 0 out of it
// (js/actions.js), under the name hostCookieName gives, which the page
// tells the script (pageShell.SharingCookie).
const sharingCookie = "zone-sharing"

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

// prefCookieName: what the preference cookie name, one the browser's script
// writes, is called (hostCookieName) for the request rq was made of
// (newReq); the plain name for one made without.
func prefCookieName(rq *shared.Req, name string) string {
	return cookieNameFor(rq.Asked != nil && rq.Asked.HTTPS, name)
}

// carrySharingOn: over https, sharing mode on from a plain zone-sharing
// cookie alone (sharingOn's fallback) is set as __Host-zone-sharing=1 too,
// as the script sets it (not HttpOnly, as the script turns it off), so it
// no longer rests on a cookie an http:// response of the host could clear.
func carrySharingOn(w http.ResponseWriter, rq *shared.Req) {
	if !rq.Sharing || rq.Asked == nil || !rq.Asked.HTTPS {
		return
	}
	if _, ok := rq.Asked.Cookie(sharingCookie); ok {
		return
	}
	http.SetCookie(w, &http.Cookie{Name: prefCookieName(rq, sharingCookie), Value: "1", Path: "/", MaxAge: 365 * 24 * 3600,
		Secure: true, SameSite: http.SameSiteLaxMode})
}

// newReq: the Req of a request r: who asks, its sharing mode and its
// context (the store's reads end with it), read
// now, and what the views ask of it later (RequestFacts): its host,
// path and way to sign in read now, whether a session holds and a cookie
// asked of r when a view asks.
func (sv *Server) newReq(r *http.Request) *shared.Req {
	return &shared.Req{User: userOf(r), Sharing: sharingOn(r), Ctx: r.Context(), Asked: &wiki.RequestFacts{Host: r.Host, Path: r.URL.Path, SignIn: loginHref(r), HTTPS: isHTTPS(r),
		SignedIn: func() bool { return sv.isSignedIn(r) },
		Cookie: func(name string) (string, bool) {
			c, err := r.Cookie(hostCookieName(r, name))
			if err != nil {
				return "", false
			}
			return c.Value, true
		}}}
}

// sharingOn: the request comes from a browser in sharing mode. Over https
// __Host-zone-sharing decides when there is one. Else any plain cookie of
// that name at 1 turns it on, not just the first: over http, so one planted
// with a longer Path can't turn it off; over https, where it is left from
// before the cookies were named for the scheme. A planted one can then only
// turn sharing on (visible, and turned off for good over https, as off is
// a __Host- cookie at 0), never off.
func sharingOn(r *http.Request) bool {
	if r == nil {
		return false
	}
	if c, err := r.Cookie(hostCookieName(r, sharingCookie)); err == nil && isHTTPS(r) {
		return c.Value == "1"
	}
	return slices.ContainsFunc(r.CookiesNamed(sharingCookie), func(c *http.Cookie) bool { return c.Value == "1" })
}

// isSignedIn: r's session holds, for what a page's frame shows; one that
// can't be judged doesn't (the pages that need no session, as the login's,
// show without it).
func (sv *Server) isSignedIn(r *http.Request) bool {
	if r == nil {
		return false
	}
	_, ok, _, _ := sv.signedIn(sv.wk.Store.Settings(), r)
	return ok
}

// hiddenPageView: what a page not for sharing shows in sharing mode:
// neither its title nor its text.
func (sv *Server) hiddenPageView(w http.ResponseWriter, rq *shared.Req) {
	sv.page(w, rq, http.StatusOK, "hidden.html", "Hidden page", shell{}, &hiddenView{
		BreadcrumbHTML: sv.breadcrumb(rq, []access.Crumb{{Label: "Hidden page", Href: ""}}, "", false, "", "")})
}

// hiddenView: a page not for sharing, in sharing mode (hidden.html), and
// the answer for no page (nosuchpage.html): the crumb alone.
type hiddenView struct {
	view
	BreadcrumbHTML template.HTML
}

// pageLinks: pages as links.
func pageLinks(pages []wiki.PageRef) []pageLink {
	out := []pageLink{}
	for _, p := range pages {
		out = append(out, pageLink{Href: mdtext.PathURL("page", p.Slug), Title: p.Title})
	}
	return out
}

// pageLink: a link in a page's link sections: to a page, or (Linked tasks)
// to a task, with the section of the page it links to (Section as written,
// Anchor its heading's id), how many comments it has, and its id where the
// reader opens its dialog on the page (Task: js/discuss.js; "" for who
// changes no task, whose link leads to the tasks).
type pageLink struct {
	Href, Title, Section, Anchor string
	Task                         string
	Comments                     int
}

// linkSection: Backlinks, Linked tasks or Related: a heading over links
// (the link_section template).
type linkSection struct {
	ID, Heading string
	Links       []pageLink
}

// linkSections: the sections at a page's end (and in the right column):
// Backlinks and Linked tasks.
func (sv *Server) linkSections(rq *shared.Req, backlinks []wiki.PageRef, tasks []wiki.TaskLink) []linkSection {
	var sections []linkSection
	if len(backlinks) > 0 {
		sections = append(sections, linkSection{ID: "backlinks", Heading: "Backlinks", Links: pageLinks(backlinks)})
	}
	if len(tasks) > 0 {
		lists := sv.wk.Tasks.NamedListsFor(rq)
		var links []pageLink
		for _, t := range tasks {
			l := pageLink{Href: tasksyntax.TaskHref(t.ID, "open", tasksyntax.TaskListRef(tasksyntax.TaskLinkObj(t), lists), ""),
				Title: mdtext.PlainTaskTitle(t.Title), Section: t.Section, Anchor: t.Anchor, Comments: t.Comments}
			if sv.opensTaskHere(rq, t) {
				l.Task = t.ID
			}
			links = append(links, l)
		}
		sections = append(sections, linkSection{ID: "task-backlinks", Heading: "Linked tasks", Links: links})
	}
	return sections
}

// opensTaskHere: a page's linked task t opens in its dialog on the page
// (data-task on its link, js/discuss.js) for who may change the tasks kept
// where it is; for anyone else, and in sharing mode, the link leads to the
// tasks.
func (sv *Server) opensTaskHere(rq *shared.Req, t wiki.TaskLink) bool {
	return rq != nil && !rq.Sharing && sv.wk.Access.MayWriteTasksAt(rq.Who(), sv.wk.Access.OwnerPlace(t.Owner)) == nil
}

// commentsNote: the sign of comments and their number after a linked task
// that has some ("" with none), as HTML.
func commentsNote(n int) string {
	if n == 0 {
		return ""
	}
	s := "s"
	if n == 1 {
		s = ""
	}
	return fmt.Sprintf(` <span class="task-bl-comments" title="%d comment%s">%s %d</span>`, n, s, iconSign("comments", "Comments"), n)
}

// Big screens show a page with a column on its right: the table of contents
// above what links to the page.
const railTocMinHeadings = 3

// railToc: the right column's "On this page": the page's ## and ###
// headings as its render parsed them (render.Env.TOC, the renderer's
// tocLabel: their links
// flattened, no link inside a link) when there are at least three (""
// otherwise; the column stays for the links).
func railToc(toc []render.TOCEntry) template.HTML {
	if len(toc) < railTocMinHeadings {
		return ""
	}
	items := make([]string, len(toc))
	for i, e := range toc {
		cls := ""
		if e.Level == 3 {
			cls = ` class="toc-h3"`
		}
		items[i] = `<li` + cls + `><a href="#` + html.EscapeString(e.ID) + `">` + e.Label + `</a></li>`
	}
	return template.HTML("<ul>\n" + strings.Join(items, "\n") + "\n</ul>")
}

// outlinks: the right column's "Links to": the existing pages this page
// links to, A–Z by title.
func (sv *Server) outlinks(rq *shared.Req, slug, path string) []pageLink {
	_, targets := sv.wk.Pages.PageMeta(path, slug)
	var pages []wiki.PageRef
	for t := range targets {
		if t == slug || sv.wk.Pages.HiddenPage(rq, t) {
			continue
		}
		if !sv.wk.Access.PageNamed(t) {
			continue
		}
		// A page the store couldn't tell is there is left out.
		if there, err := sv.wk.Pages.PageThere(rq, t); err == nil && there {
			title, _ := sv.wk.Pages.PageMeta("", t)
			pages = append(pages, wiki.PageRef{Slug: t, Title: title})
		}
	}
	sort.SliceStable(pages, func(i, j int) bool {
		a, b := strings.ToLower(pages[i].Title), strings.ToLower(pages[j].Title)
		if a != b {
			return a < b
		}
		return pages[i].Slug < pages[j].Slug
	})
	return pageLinks(pages)
}

// shownFile: one of a page's Files: the upload's link, its name, size and
// kind (fileKind, its icon).
type shownFile struct{ Href, Name, Size, Kind string }

// fileKinds: a file's kind by its extension, for its icon in Files (the
// icon_file template): pictures, sound and film, documents, spreadsheets,
// archives; any other is a "file". By the extension, not the host's mime
// table, which knows no office types in the container.
var fileKinds = func() map[string]string {
	fileKinds := map[string]string{}
	for kind, exts := range map[string]string{
		"image":   "png jpg jpeg gif webp avif svg bmp ico tif tiff heic",
		"media":   "mp3 m4a ogg oga opus wav flac aac mp4 m4v webm mov mkv ogv avi",
		"doc":     "pdf doc docx odt rtf txt md pages ppt pptx odp key epub",
		"sheet":   "xls xlsx ods csv tsv numbers",
		"archive": "zip gz tgz tar bz2 xz 7z rar zst",
	} {
		for _, ext := range strings.Fields(exts) {
			fileKinds["."+ext] = kind
		}
	}
	return fileKinds
}()

func fileKind(name string) string {
	if kind := fileKinds[strings.ToLower(filepath.Ext(name))]; kind != "" {
		return kind
	}
	return "file"
}

// pageFiles: a page's Files: the uploads its text links to or shows (links
// and images, the targets its render parsed, in the page's order, each once),
// those the reader may open (UploadFile, the door an assistant's read_file
// asks too: a shared upload, their own private ones, a group's they are in,
// a task's they see), as the store has them (StatUpload). A link to an
// upload that isn't there, or isn't theirs, is left out alike, so the list
// says nothing of another's files; one the store couldn't look at is left
// out too, and said in the log. A link
// with the wiki's address before it counts, one to another site doesn't.
func (sv *Server) pageFiles(rq *shared.Req, targets []string) []shownFile {
	var files []shownFile
	seen := map[string]bool{}
	for _, target := range targets {
		if !strings.Contains(target, "_assets/") && !strings.Contains(target, place.UploadsPrefix) {
			continue
		}
		u, err := url.Parse(strings.TrimSpace(target))
		if err != nil || u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https" ||
			u.Host != "" && !strings.EqualFold(u.Host, requestHost(rq)) {
			continue
		}
		owner, name, ok := sv.tools().UploadFile(u.Path, rq.User)
		rel, _ := sv.wk.Shared.UploadPath(owner, name)
		if !ok || seen[rel] {
			continue
		}
		seen[rel] = true
		st, err := sv.wk.Shared.StatUpload(owner, name)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				oplog.Logf("a page's file %s can't be looked at: %v", rel, err)
			}
			continue
		}
		files = append(files, shownFile{Href: mdtext.PathURL(strings.Split(strings.TrimPrefix(u.Path, "/"), "/")...),
			Name: name, Size: store.FormatSize(st.Size()), Kind: fileKind(name)})
	}
	return files
}

// pasteHint: the editor's hint after Move to wiki (?paste=<slug>): the
// moved page's link, copied (copied) or to copy.
// pasteHintView: the editor's hint after Move to wiki: the moved page's
// link, copied already or to copy.
type pasteHintView struct {
	Link   string
	Copied bool
}

func (sv *Server) pasteHint(rq *shared.Req, slug string, copied bool) *pasteHintView {
	if slug == "" {
		return nil
	}
	if sv.wk.Access.NameFor(rq.User, slug) != access.NameKept || sv.wk.Pages.HiddenPage(rq, slug) {
		return nil
	}
	text, err := sv.wk.Pages.PageText(rq, slug) // not there, or not read: no hint
	if err != nil {
		return nil
	}
	link := pasteLink(slug, mdtext.PageTitle(text, slug))
	if link == "" {
		return nil
	}
	return &pasteHintView{Link: link, Copied: copied}
}

// pasteLink: the wikilink to the page slug, titled title, copied to be
// pasted anywhere: written from no space (place.FromNowhere), so where each space is a store
// it names its space ("/dev/x"); "" where slug is no one's.
func pasteLink(slug, title string) string {
	page := place.LinkFor(place.FromNowhere(), "", slug)
	if page == "" {
		return ""
	}
	return mdtext.PageWikilink(page, title)
}

// buildDeleteDialog: the page view's delete confirmation; none for the home
// page. It promises a way back only where facts, what git says of the page
// (fileRow's), leave one.
func (sv *Server) buildDeleteDialog(slug, title string, facts wiki.ChangeFacts) template.HTML {
	if sv.wk.Pages.IsProtected(slug) {
		return ""
	}
	return macro("delete_dialog", struct {
		Slug, Title string
		Git         bool
		Facts       wiki.ChangeFacts
	}{slug, title, sv.wk.Store.Cfg.Caps.History, facts})
}

// pageMenu: what the page view's ⋯ menu and its dialogs need.
// pageMenuView: the page view's ⋯ menu and the dialogs behind it
// (page_menu). The fields after SharedTarget are a note's: Move to wiki and
// Append to page.
type pageMenuView struct {
	Slug, Title             string
	Git                     bool                 // History
	Quicknote               bool                 // a note: Move to wiki…, Append to page…
	Renamable               bool                 // Rename…, Delete… (renamable)
	Editing                 bool                 // the editor's (editorMenu): the switch, Rename… and Delete… alone
	Contents                bool                 // On this page, a phone's: a page with a list of its headings, the editor always
	Watches                 bool                 // Watch or Unwatch: the reader can watch pages
	Watching                bool                 // and watches this one
	WatchedBy               string               // the watched folder it is in, "" for none
	Discuss                 bool                 // Discuss…: a task about the page, for who reads it (mayDiscuss)
	Group                   string               // the group whose page it is, "" for everyone's: what Discuss… says of a list more people see
	GroupTitle              string               // what the screen calls that group's space (SpaceTitle)
	ListHome                string               // the page's space as a list's address names it (ListHomeOf: main, private, a space's name): Discuss…'s List field offers its lists first, and its New list… is for it
	TellNames               []string             // Tell…: who else reads the page and can be told of it (news's tell.go)
	TellGroups              []news.TellGroup     // and the reader's groups with some of them in
	Told                    string               // back from Tell…: who was told, of TellNames alone (toldOf)
	RenameError, RenameName string               // a refused rename: the refusal, said again from the name alone (renameAsk)
	RenameAsk               string               // a rename to another space, asked first: what it would do, put again of RenameName (renameAsk)
	RenameConfirm           string               // and the yes to it the form sends (shared.AskError.Confirm)
	SharedTarget            *spaces.ShareTarget  // Make shared…: where the private page would go, the main space alone (nil: not offered)
	ShareTargets            []spaces.ShareTarget // Move to space…: the spaces the page can go to, more than one, or from any space but the personal one
	Date                    string               // the note's date, to keep in front of its name
	Folders                 []wiki.FolderChoice
	PromoteError            string // a refused Move to wiki, said again from PromoteTo (promoteAsk)
	PromoteAsk              string // Move to wiki to another space, asked first: what it would do, put again of PromoteTo
	PromoteConfirm          string // and the yes to it the form sends (shared.AskError.Confirm)
	PromoteTo               string // the name the dialog came back with
	PromoteFolder           string // that name's folder and its own name, to fill the dialog in with
	PromoteName             string
	PromoteLink             string // the page to link from that was typed
	AppendError             string // a refused Append to page, said again from AppendPage and AppendHeading (appendAsk)
	AppendAsk               string // Append to page into another space, asked first: what it would do, put again of AppendPage
	AppendConfirm           string // and the yes to it the form sends (shared.AskError.Confirm)
	AppendPage              string // the page typed the dialog came back with
	AppendHeading           string
	WikiPages               []wiki.PageRef // the pages a note can be linked from or appended to: those the user writes
}

// toldOf: who Tell… told, as the page says it back (js/pagemenu.js): the
// names told= holds (tellRoute), "anna, bo", where each is one who can be
// told of the page (tellable); else "", and nothing is said: no words of a
// link are shown as the wiki's.
func toldOf(told string, tellable []string) string {
	names := strings.Split(told, ",")
	if told == "" || slices.ContainsFunc(names, func(n string) bool { return !slices.Contains(tellable, n) }) {
		return ""
	}
	return strings.Join(names, ", ")
}

// shareOffer: where the page menu offers to move the page at slug, in
// the place at. A private page with nowhere to go but the main space
// keeps the plain Make shared… (shared); with spaces to go to, or from
// any other space, Move to space… (targets), but not in sharing mode, which
// names no space around the page.
func (sv *Server) shareOffer(rq *shared.Req, slug string, at wiki.Place) (shared *spaces.ShareTarget, targets []spaces.ShareTarget) {
	targets = sv.wk.Spaces.ShareTargets(rq.Who(), slug)
	switch {
	case len(targets) == 1 && at.Personal() && sv.wk.Access.PlaceOf(targets[0].Slug).Shared():
		return &targets[0], nil
	case rq.Sharing:
		return nil, nil
	}
	return nil, targets
}

func (sv *Server) pageMenu(rq *shared.Req, slug, title string, q url.Values) *pageMenuView {
	// A visitor moves nothing: no Rename…, Delete… or Move to wiki….
	visits := rq.Who().Name == store.Visitor
	m := &pageMenuView{Slug: slug, Title: title, Git: sv.wk.Store.Cfg.Caps.History, Quicknote: sv.wk.Access.IsQuicknote(slug) && !visits}
	sv.menuRename(rq, slug, q, m)
	sv.menuWatches(rq, slug, m)
	at := sv.wk.Access.PlaceOf(slug)
	_, group, _ := access.MarkedAs(at)
	m.Discuss, m.Group = sv.mayDiscuss(rq, slug), group
	if m.Discuss {
		m.ListHome = sv.wk.Tasks.ListHomeOf(slug)
		if group != "" {
			m.GroupTitle = sv.wk.Access.SpaceTitleTo(at, rq.Who())
		}
	}
	if !rq.Sharing && !sv.wk.Access.IsQuicknote(slug) {
		m.TellNames, m.TellGroups = sv.wk.News.Tellables(rq.Who(), slug)
		m.Told = toldOf(q.Get("told"), m.TellNames)
	}
	m.SharedTarget, m.ShareTargets = sv.shareOffer(rq, slug, at)
	if m.Quicknote {
		sv.quicknoteMenu(rq, slug, title, q, m)
	}
	return m
}

// menuRename: Rename… and Delete… of the page menu m, for who may move
// the page (a visitor moves nothing, the home page stays), with a rename
// asked or refused before as q's rename_name says (renameAsk).
func (sv *Server) menuRename(rq *shared.Req, slug string, q url.Values, m *pageMenuView) {
	if m.Renamable = !sv.wk.Pages.IsProtected(slug) && sv.wk.Access.CanWrite(rq.Who(), slug) && rq.Who().Name != store.Visitor; m.Renamable {
		m.RenameName, m.RenameAsk, m.RenameConfirm, m.RenameError = sv.renameAsk(rq.Who(), slug, q.Get("rename_name"), q.Get("refused"))
	}
}

// menuWatches: Watch or Unwatch of the page menu m, where its reader can
// watch pages.
func (sv *Server) menuWatches(rq *shared.Req, slug string, m *pageMenuView) {
	if m.Watches = sv.wk.Shared.MayWatch(rq.Who()) && sv.wk.Store.Cfg.Caps.History && !sv.wk.Access.IsQuicknote(slug); m.Watches {
		w := sv.wk.Shared.WatchesOf(rq.Who().Name)
		_, m.Watching = w.Watch[slug]
		m.WatchedBy = w.FolderOf(slug)
	}
}

// quicknoteMenu: what the page menu m of a note offers: Move to wiki… and
// Append to page…, back from a refusal or a question as q says.
func (sv *Server) quicknoteMenu(rq *shared.Req, slug, title string, q url.Values, m *pageMenuView) {
	writable := sv.notePages(rq)
	m.Date = sv.wk.Pages.NoteDate(slug)
	m.Folders = sv.wk.Pages.FolderChoices(rq)
	// Append to page back from a refusal or a question, with the page and
	// the heading typed alone: either is said again from them.
	if q.Has("append_page") {
		m.AppendPage = q.Get("append_page")
		m.AppendError, m.AppendAsk, m.AppendConfirm = sv.appendAsk(rq.Who(), slug, m.AppendPage, q.Get("append_heading"), q.Get("refused"))
	}
	// The refusal and the question are put again here, of the name the
	// redirect carries (a name as promotePage sends it, else none): no
	// words of the request are shown.
	if to := q.Get("promote_to"); q.Has("promote_to") && to == place.Slug(to) {
		m.PromoteError, m.PromoteAsk, m.PromoteConfirm = sv.promoteAsk(rq.Who(), slug, to, q.Get("promote_link"), q.Get("refused"))
	}
	if m.PromoteError != "" || m.PromoteAsk != "" {
		m.PromoteTo, m.PromoteLink = q.Get("promote_to"), q.Get("promote_link")
		if m.PromoteTo != "" {
			m.PromoteFolder, m.PromoteName = path.Dir(m.PromoteTo), path.Base(m.PromoteTo)
		}
		if m.PromoteFolder == "." {
			m.PromoteFolder = ""
		}
	}
	m.AppendHeading = sv.wk.Pages.AppendHeading(slug, title)
	if m.AppendError != "" || m.AppendAsk != "" {
		m.AppendHeading = q.Get("append_heading")
	}
	m.WikiPages = writable
}

// notePages: the pages a note can be linked from or appended to, those
// the reader writes, by slug; titled as listed (ListedTitle). A space that
// can't be listed takes no other's away (StatsApart).
func (sv *Server) notePages(rq *shared.Req) []wiki.PageRef {
	var pages []wiki.PageRef
	stats, _, err := rq.StatsApart(sv.wk.Shared)
	if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		oplog.Logf("a note's page choices couldn't be listed: %v", err)
	}
	for _, p := range stats {
		if !sv.wk.Access.IsQuicknote(p.Slug) && !sv.wk.Pages.HiddenPage(rq, p.Slug) && sv.wk.Access.CanWrite(rq.Who(), p.Slug) {
			pages = append(pages, wiki.PageRef{Slug: p.Slug, Title: sv.wk.Pages.ListedTitle(rq, p)})
		}
	}
	sort.Slice(pages, func(i, j int) bool {
		if pages[i].Slug != pages[j].Slug {
			return pages[i].Slug < pages[j].Slug
		}
		return pages[i].Title < pages[j].Title
	})
	return pages
}

// renameAsk: the rename dialog's (the page view's, the editor's bar) name,
// question, the yes to it and refusal, sent back to it by renamePage with
// the name alone (name, the request's rename_name): what a rename to that
// name asks or refuses is put again from the names, so a link can't put
// words of its own in the dialog; a refusal only the landing knew comes
// back as its code (code, the request's refused: landingRefusedSaid), said
// where the names refuse nothing now. Asked, the name comes back as the slug
// the question is of, and the yes (shared.AskError.Confirm) carries the
// question's digest: a question changed by the time it is sent asks again.
func (sv *Server) renameAsk(user access.Asker, slug, name, code string) (shown, ask, confirm, refused string) {
	newSlug := sv.typedNewSlug(slug, name)
	if newSlug == "" && strings.TrimSpace(name) != "" {
		return name, "", "", pages.NameUnusable(name).Error() // a climb, "!!!": said, never slugged into another name
	}
	if newSlug == "" || newSlug == slug {
		return name, "", "", ""
	}
	_, _, err := sv.wk.Pages.CheckRename(user, slug, newSlug, "")
	if a := (*shared.AskError)(nil); errors.As(err, &a) {
		return newSlug, a.Text(), a.Confirm(newSlug), landingRefusedSaid(code)
	}
	if pe, ok := refusal.RefusalOf(err); ok {
		return name, "", "", pe.Text()
	}
	return name, "", "", landingRefusedSaid(code)
}

// promoteAsk: Move to wiki's refusal, question and the yes to it, put again
// of the name promotePage sent back (to; "" for a name that was empty) and
// the page to link from typed (link), as renameAsk does a rename's; a
// refusal its landing alone knows (code, the request's refused:
// landingRefusedSaid) where the name's checks refuse nothing, beside the
// question put again.
func (sv *Server) promoteAsk(user access.Asker, slug, to, link, code string) (refused, ask, confirm string) {
	// Not named: the name is the request's, and it stays in its field.
	if _, ok := sv.linkFrom(user, slug, link); !ok {
		return "There is no page of that name to link from", "", ""
	}
	err := sv.wk.Pages.CheckQuicknoteMove(user, slug, to, "")
	if a := (*shared.AskError)(nil); errors.As(err, &a) {
		return landingRefusedSaid(code), a.Text(), a.Confirm(to)
	}
	if pe, ok := refusal.RefusalOf(err); ok {
		return pe.Text(), "", ""
	}
	return landingRefusedSaid(code), "", ""
}

// mayDiscuss: the page's ⋯ menu has Discuss… (a task that links to the
// page or one of its sections, made in a list others see: js/pagemenu.js).
// For a user in a team (team) who may make tasks, on a page others read
// too: a private page and a note have nobody to discuss with. Not in
// sharing mode, which shows no names.
func (sv *Server) mayDiscuss(rq *shared.Req, slug string) bool {
	user := rq.Who()
	return sv.team(sv.wk.Store.Settings(), user.Name) && sv.wk.Access.MayWriteTasks(user) == nil && !rq.Sharing &&
		!sv.wk.Access.IsQuicknote(slug) && !sv.wk.Access.PlaceOf(slug).Personal()
}

// fileRowView: what holds of a page's file (fileRow): who sees the page, in
// the row above its title (file_row), and when it last changed, with Commit
// while that change is uncommitted (page_changed), in the view last in the
// tags' row (meta_row), in the editor at the end of the row above.
type fileRowView struct {
	Private bool        // the page is the user's own: 🔒, in words
	Mark    access.Mark // or its space's: who sees it, leading to the space's home (PageMark)
	Changed *changedView
	Commit  *commitView
	Ignored string           // that no versions are kept of the page (ignoredSaid), beside when it changed; "" where they are
	Facts   wiki.ChangeFacts // what git said of the page, for its delete dialog, which only who may write it gets
	Draft   *draftView       // whose edits its uncommitted text is, where one is noted (draftOf)
	Editing bool             // the editor's: who else is editing, after who sees it (js/editor.js editingNote)
	Watch   *watchMark       // the view's, while the reader watches the page: 👁 after "Changed …" (watchMarkOf)
}

// watchMark: 👁 in the tags' row of a page its reader watches: the page
// (Slug, and the mark unwatches it) or the folder it is in (Folder, and
// the mark leads to the list where the folder is unwatched), as the page
// menu's Unwatch and Watched with folder/ say it.
type watchMark struct {
	Slug   string
	Folder string // the watched folder the page is in, "" when the page itself is watched
}

// metaRowView: the row below a page's title (meta_row): its tags and tldr,
// what the page's author wrote of it, then when it changed (File).
type metaRowView struct {
	TagsHTML template.HTML
	Tldr     string
	File     fileRowView
}

// changedView: when a page last changed (Rel, "3 days ago", shown; At, its
// day and time, on hover and on paper; ISO, for <time>); commitView: the file
// its Commit button commits, and whether its change is ticks alone
// (ChangeFacts.OnlyTicks: no draft's writer is named).
type changedView struct{ At, ISO, Rel string }
type commitView struct {
	Filepath, Title string
	OnlyTicks       bool
}

// draftView: whose edits a page's text not yet in a version is, said in
// "Changed …" in place of "uncommitted" (draftOf): Words, the reader's
// own among them ("Your and bob's edits, not saved yet": Own, with
// Continue editing where Edit may, Save as a version where Commit
// shows), or others' ("alice's and bob's edits, not saved yet", as the
// history names them; a public wiki's visitor unnamed), with the
// changes a link away; Now, after Words, which other writers have the
// page's editor open now (Pages.IsEditingNow), or Words itself where
// that is every writer ("bob is editing now").
type draftView struct {
	Own   bool
	Words string
	Now   string
	Slug  string
	Edit  bool
}

// lastChanged: when a page last changed, and its Commit button while it has
// changes not committed. What git says is kept per page (pageChanges) for as
// long as neither the page's file nor the repository changed, so a view of a
// page seen before starts no git. A page the store can't look at (Stat)
// shows neither, and nothing is kept for it. facts: that answer of git's;
// changed is, of a file git ignores, when the file did.
func (sv *Server) lastChanged(slug, path, title string) (changed *changedView, commit *commitView, facts wiki.ChangeFacts) {
	if !sv.wk.Store.Cfg.Caps.History {
		return nil, nil, facts
	}
	pi, err := sv.wk.Access.PageStore().Stat(context.Background(), slug) // a stat: nothing to cancel
	if err != nil {
		return nil, nil, wiki.ChangeFacts{Unknown: true}
	}
	c := sv.changeOf(slug, path, pi)
	switch {
	case c.Ignored:
		return sv.changedAt(pi.Modified), nil, c
	case c.Dirty:
		return sv.changedAt(pi.Modified), &commitView{slug + ".md", title, c.OnlyTicks}, c
	case !c.At.IsZero():
		return sv.changedAt(c.At), nil, c
	}
	return nil, nil, c
}

func (sv *Server) changedAt(t time.Time) *changedView {
	t = t.In(sv.wk.Store.Zone())
	return &changedView{t.Format("2006-01-02 15:04"), t.Format(time.RFC3339), sv.wk.Store.RelativeTime(t)}
}

const changesMax = 20000

// changeOf: slug's ChangeFacts, from pageChanges while its stamp holds.
func (sv *Server) changeOf(slug, path string, pi storage.PageInfo) wiki.ChangeFacts {
	stamp, stamped := sv.changeStamp(pi)
	if stamped {
		sv.pageChanges.Lock()
		c, ok := sv.pageChanges.pages[slug]
		sv.pageChanges.Unlock()
		if ok && c.Stamp == stamp {
			return c
		}
	}
	sv.changeLookups.Add(1)
	c := wiki.ChangeFacts{Stamp: stamp}
	var ok bool
	c.Dirty, c.Ignored, c.At, ok = sv.wk.Shared.PageChange(slug+".md", path)
	c.Unknown = !ok
	if c.Dirty && ok {
		// Read once per change: the newest version's text. What can't be
		// told names no writer (ticks), and isn't kept.
		var err error
		if c.OnlyTicks, err = sv.wk.Pages.DraftOnlyTicks(slug + ".md"); err != nil {
			c.OnlyTicks, ok = true, false
		}
	}
	// The stamp is from before git was asked: a change meanwhile makes it
	// differ at the next view, which asks again. What git couldn't say is
	// not kept: the next view asks again.
	if stamped && ok {
		sv.pageChanges.Lock()
		if len(sv.pageChanges.pages) >= changesMax {
			sv.pageChanges.pages = map[string]wiki.ChangeFacts{}
		}
		sv.pageChanges.pages[slug] = c
		sv.pageChanges.Unlock()
	}
	return c
}

// changeStamp: what a page's ChangeFacts depend on, as a string that differs
// when any of it changed: the page's stamp from the store (PageInfo.At: a
// hand edit moves nothing of git's), and the stamp of the history the
// page is kept in (Shared.HistoryStampAt), which every commit, checkout, pull, reset, add and rm moves, Zonewiki's
// own and those made in a terminal. Where the history's stamp can't be told
// (no reflog, or a .git that is a file) nothing is kept, and git is asked
// at every view, as before.
func (sv *Server) changeStamp(page storage.PageInfo) (string, bool) {
	history, err := sv.wk.Shared.HistoryStampAt(context.Background(), page.Slug+".md") // a stat: nothing to cancel
	if err != nil {
		return "", false
	}
	return page.At.String() + " " + history.String(), true
}
