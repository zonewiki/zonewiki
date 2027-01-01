// Zonewiki's views: the page shell every view shares, the
// breadcrumb, menus and dialogs, side columns (the sidebar: sidebar.go), around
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
	"io"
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

// templates: the layout, the partials and every view's parts in one set, so
// each partial is in memory once, not once per view. A view's own parts are
// named after its file ("view.html/body"), which Shell.Part finds. Go code
// renders partials too (macro).
var templates = parseTemplates(templateFS)

// parseTemplates parses files and escapes every template in one go, so an
// error in any stops the start. One go is needed for the escaping too:
// html/template makes the copy of a template called in another context (an
// attribute, a script) from its tree as it is then, which after an earlier
// go already holds the text's escapers. Each call has an if of its own, so
// what one template leaves open isn't closed by the next.
func parseTemplates(files fs.FS) *template.Template {
	set := template.Must(template.New("").Funcs(funcs).ParseFS(files,
		"templates/*.html", "templates/*/*.html"))
	var calls strings.Builder
	for _, t := range set.Templates() {
		if t.Tree != nil {
			fmt.Fprintf(&calls, "{{if false}}{{template %q}}{{end}}", t.Name())
		}
	}
	template.Must(set.New("every template").Parse(calls.String()))
	if err := set.ExecuteTemplate(io.Discard, "every template", nil); err != nil {
		panic(err)
	}
	return set
}

// macro renders a partial to HTML.
func macro(name string, data any) template.HTML {
	var b bytes.Buffer
	if err := templates.ExecuteTemplate(&b, name, data); err != nil {
		oplog.Logf("rendering %s: %v", name, err)
	}
	return template.HTML(b.String())
}

func htmlOf(s string) template.HTML { return template.HTML(s) }

// quote percent-encodes s for a URL: letters, digits, _.-~ and / stay.
func quote(s string) string { return mdtext.PathURL(s)[1:] }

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
// they read but don't find (HiddenPage: the wiki's guide, outside the
// main space), one not made yet or deleted, those below the deepest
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
	view               string   // the view's file in templates/, whose parts Part renders
	Title              string   // the window's title, and a view's heading
	Editing, Wide      bool     // the editor's page (body.editing), in its page's frame; a page view's side columns
	ShowActions        bool     // new note, new task, search (not on the login page)
	BadgeInForm        bool     // the remote badge in the view's form (the login page), not the corner
	Module             string   // the module the page is in (currentPlace)
	Sidebar            *sidebar // the sidebar's and the action bar's lines (sidebarOf); nil before a login
	Sharing, Users     bool
	Posted             bool   // the page answers a posted form (RequestFacts.Posted): js/unsaved.js reloads no such page
	SharingCookie      string // the sharing mode cookie's name for the scheme (hostCookieName), for the script to write
	NavCookie          string // navCookie's, likewise; "" where there is no sidebar
	FoldCookie         string // foldCookie's, likewise
	NavCollapsed       bool   // the sidebar is a strip of icons at every width (navCookie)
	Theme              string // light or dark, chosen for this browser (themeCookie); "": as the device
	LightMedia         string // the media the light stylesheets are linked for, and the dark ones (themeMedia)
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
	// WikiGuide: the page of the wiki's guide, for the user menu; "" where
	// it has no line (wikiGuideLink).
	WikiGuide string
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
	// (MarkLabel).
	PrivateWhere []access.Choice
	// SpaceOrder: the names of Groups in the order a view of tasks over
	// several spaces shows them (wiki.SpaceOrder), a space between two.
	SpaceOrder string
}

// view: what every view's data embeds, its fields the template's; page
// sets its Shell (.Shell in the templates).
type view struct{ Shell *pageShell }

// Part: the part name of the view shown ("body", "crumbs", "frame_main" …)
// drawn with data, for the layout and the page's frame: a template can't
// call another by a name worked out.
func (sh *pageShell) Part(name string, data any) (template.HTML, error) {
	var b strings.Builder
	err := templates.ExecuteTemplate(&b, sh.view+"/"+name, data)
	return template.HTML(b.String()), err
}

func (v *view) setShell(s *pageShell) { v.Shell = s }

// viewData: a view's data, a struct embedding view (nil: a view that
// shows only the shell).
type viewData interface{ setShell(*pageShell) }

// shellSpaces: what the page shell says of the spaces the user is in
// (SpacesFor): what each is called, for a view's own forms too (a new page's For),
// them in search's Where and the order of the tasks' views. A signed-out page's
// frame (no name) is no one's and names no space, though Zonewiki itself,
// nameless too, is in the main space.
func (sv *Server) shellSpaces(rq *shared.Req, sh *pageShell, spaces []string) {
	if rq.User.Name == "" {
		return
	}
	sh.SpaceLabels = sv.spaceLabels(rq.User, spaces)
	sh.MainLabel = sv.wk.Access.MainLabel(rq.User)
	sh.Groups = labelled(spaces, sh.SpaceLabels)
	sh.SpaceOrder = strings.Join(sv.wk.Access.SpaceOrder(rq.User), " ")
	sh.PrivateWhere = sv.wk.Access.PrivateWhere(rq.Who())
}

// page renders a view (its template) in the page shell. noActions drops
// the action buttons, new note and search (the login page has nothing to
// search or write). wide: a page view with side columns on big screens;
// editing: the editor, in its page's frame (no imprint).
func (sv *Server) page(w http.ResponseWriter, rq *shared.Req, status int, name, title string, o shell, data viewData) {
	s := sv.wk.Store.Settings()
	sh := &pageShell{
		view: name, Title: title, Editing: o.editing, Wide: o.wide, ShowActions: !o.noActions,
		BadgeInForm: o.badgeInForm, Sharing: rq.Sharing, Semantic: sv.wk.Search.SemanticStatus(),
		AppName: store.AppName, Version: store.Version, Build: sv.wk.Store.Cfg.Build, SourceURL: store.SourceURL, AllowRemote: sv.wk.Store.Cfg.AllowRemote,
		Locale: s.Locale, DateFormat: s.DateFormat,
		// Only signed in: the login page has no one to sign out.
		SignOut: rq.SignedIn(), ChangePassword: sv.mayChangePassword(rq), User: rq.User.Name, Users: s.Users != nil, Admin: s.IsAdmin(rq.User.Name),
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
	sh.SharingCookie, sh.Posted = prefCookieName(rq, sharingCookie), rq.Asked != nil && rq.Asked.Posted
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
		sh.Sidebar = sv.sidebarOf(rq, module, at)
		sh.NavCookie, sh.NavCollapsed = prefCookieName(rq, navCookie), navCollapsed(rq)
		sh.FoldCookie = prefCookieName(rq, foldCookie)
		sh.Changes = sv.wk.Store.Cfg.Caps.History
		if sh.Updates = sv.wk.Tasks.HasUpdatesFor(rq); sh.Updates {
			sh.UpdatesNew, sh.UpdatesOpen = sv.updatesCount(rq), rq.Asked != nil && rq.Asked.Path == tasklogic.UpdatesHref
		}
		sh.Watches = sv.wk.Shared.MayWatch(rq.User) && sv.wk.Store.Cfg.Caps.History
		sh.Report = sv.reportFormOf(rq)
		sh.WikiGuide = sv.wikiGuideLink(rq)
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
	if err := templates.ExecuteTemplate(&buf, "layout", data); err != nil {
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
	setPrefCookie(w, true, sharingCookie, "1")
}

// newReq: the Req of a request r: who asks, its sharing mode and its
// context (the store's reads end with it), read
// now, and what the views ask of it later (RequestFacts): its host,
// path and way to sign in read now, whether a session holds and a cookie
// asked of r when a view asks.
func (sv *Server) newReq(r *http.Request) *shared.Req {
	return &shared.Req{User: userOf(r), Sharing: sharingOn(r), Ctx: r.Context(), Asked: &wiki.RequestFacts{Host: r.Host, Path: r.URL.Path, SignIn: loginHref(r), HTTPS: isHTTPS(r), Posted: r.Method == http.MethodPost,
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
	sv.hiddenThing(w, rq, http.StatusOK, "page")
}

// hiddenFileView: hiddenPageView for an uploaded file, without its name.
// 403, not a page's 200: Firefox and Safari ask for a Download link's file
// as they do for one opened, and would save this answer under its name.
func (sv *Server) hiddenFileView(w http.ResponseWriter, rq *shared.Req) {
	sv.hiddenThing(w, rq, http.StatusForbidden, "file")
}

// hiddenThing: the answer for a page or a file (what) not for sharing.
func (sv *Server) hiddenThing(w http.ResponseWriter, rq *shared.Req, status int, what string) {
	sv.page(w, rq, status, "hidden.html", "Hidden "+what, shell{}, &hiddenView{What: what,
		BreadcrumbHTML: sv.breadcrumb(rq, []access.Crumb{{Label: "Hidden " + what, Href: ""}}, "", false, "", "")})
}

// hiddenView: a page or a file not for sharing (What), in sharing mode
// (hidden.html), and the answer for no page (nosuchpage.html): the crumb alone.
type hiddenView struct {
	view
	What           string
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
// Anchor its heading's id), how many comments it has, and its name (place.TaskRefText) where the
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
		lists, names := sv.wk.Tasks.TaskListsFor(rq), sv.wk.Tasks.TaskNames(rq.Who())
		var links []pageLink
		for _, t := range tasks {
			task := tasksyntax.TaskLinkObj(t)
			l := pageLink{Href: sv.wk.Tasks.TaskLinkNamed(names, task, tasksyntax.TaskListRef(task, lists)),
				Title: mdtext.PlainTaskTitle(t.Title), Section: t.Section, Anchor: t.Anchor, Comments: t.Comments}
			if sv.opensTaskHere(rq, t) {
				l.Task = place.TaskRefText(task.ID, task.Owner)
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

// pasteHintView: the editor's hint after Move to wiki: the moved page's
// link, copied already or to copy.
type pasteHintView struct {
	Link   string
	Copied bool
}

// pasteHint: the editor's hint after Move to wiki (?paste=<slug>): the
// moved page's link, copied (copied) or to copy.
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
// (fileRow's), leave one: who may delete it sees its history (SeesPast).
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

// pageMenuView: the page view's ⋯ menu and the dialogs behind it
// (page_menu). The fields after SharedTarget are a note's: Move to wiki and
// Append to page.
type pageMenuView struct {
	Slug, Title   string
	Git           bool                 // History
	Quicknote     bool                 // a note: Move to wiki…, Append to page…
	Renamable     bool                 // Rename…, Delete… (renamable)
	Editing       bool                 // the editor's (editorMenu): the switch, Rename… and Delete… alone
	Contents      bool                 // On this page, a phone's: a page with a list of its headings, the editor always
	Watches       bool                 // Watch or Unwatch: the reader can watch pages
	Watching      bool                 // and watches this one
	WatchedBy     string               // the watched folder it is in, "" for none
	Discuss       bool                 // Discuss…: a task about the page, for who reads it (mayDiscuss)
	Group         string               // the group whose page it is, "" for everyone's: what Discuss… says of a list more people see
	GroupTitle    string               // what the screen calls that group's space (SpaceTitle)
	ListHome      string               // the page's space as a list's address names it (ListHomeOf: main, private, a space's name): Discuss…'s List field offers its lists first, and its New list… is for it
	TellNames     []string             // Tell…: who else reads the page and can be told of it (news's tell.go)
	TellGroups    []news.TellGroup     // and the reader's groups with some of them in
	Told          string               // back from Tell…: who was told, of TellNames alone (toldOf)
	Rename        comeback             // a rename refused, or one to another space asked first, said again from the name alone (renameAsk)
	RenameName    string               // the name the dialog came back with
	SharedTarget  *spaces.ShareTarget  // Make shared…: where the private page would go, the main space alone (nil: not offered)
	ShareTargets  []spaces.ShareTarget // Move to space…: the spaces the page can go to, more than one, or from any space but the personal one
	Date          string               // the note's date, to keep in front of its name
	Folders       []wiki.FolderChoice
	Promote       comeback // Move to wiki refused, or to another space asked first, said again from PromoteTo (promoteAsk)
	PromoteTo     string   // the name the dialog came back with
	PromoteFolder string   // that name's folder and its own name, to fill the dialog in with
	PromoteName   string
	PromoteLink   string   // the page to link from that was typed
	Append        comeback // Append to page refused, or into another space asked first, said again from AppendPage and AppendHeading (appendAsk)
	AppendPage    string   // the page typed the dialog came back with
	AppendHeading string
	ShareLink     *shareDialogView // Share link… (shareDialog); nil: not offered
	WikiPages     []wiki.PageRef   // the pages a note can be linked from or appended to: those the user writes

	// Where the note goes with the folder left empty (pages' NoteFolder),
	// and whether that is the user's private folder: the field's hint.
	PromoteUnnamed string
	PromotePrivate bool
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
// any other space, Move to space… (targets), but not in sharing mode, as its
// question may name pages.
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

// pageMenu: what the page view's ⋯ menu and its dialogs need.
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
	m.ShareLink = sv.shareDialog(rq, pages.ShareTarget{Slug: slug})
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
		m.RenameName, m.Rename = sv.renameAsk(rq.Who(), slug, q.Get("rename_name"), q.Get("refused"))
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
	m.PromoteUnnamed = sv.wk.Pages.NoteFolder(rq.Who())
	m.PromotePrivate = m.PromoteUnnamed != place.MainFolder()
	// Append to page back from a refusal or a question, with the page and
	// the heading typed alone: either is said again from them.
	if q.Has("append_page") {
		m.AppendPage = q.Get("append_page")
		m.Append = sv.appendAsk(rq.Who(), slug, m.AppendPage, q.Get("append_heading"), q.Get("refused"))
	}
	// The refusal and the question are put again here, of the name the
	// redirect carries (a name as promotePage sends it, else none): no
	// words of the request are shown.
	if to := q.Get("promote_to"); q.Has("promote_to") && to == place.Slug(to) {
		m.Promote = sv.promoteAsk(rq.Who(), slug, to, q.Get("promote_link"), q.Get("refused"))
	}
	if m.Promote != (comeback{}) {
		m.PromoteTo, m.PromoteLink = q.Get("promote_to"), q.Get("promote_link")
		if m.PromoteTo != "" {
			m.PromoteFolder, m.PromoteName = path.Dir(m.PromoteTo), path.Base(m.PromoteTo)
		}
		if m.PromoteFolder == "." {
			m.PromoteFolder = ""
		}
	}
	m.AppendHeading = sv.wk.Pages.AppendHeading(slug, title)
	if m.Append != (comeback{}) {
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

// renameAsk: the rename dialog's (the page view's, the editor's bar) name
// and what it says again (comebackOf), sent back to it by renamePage with
// the name alone (name, the request's rename_name) and a landing's code
// (code, its refused): what a rename to that name asks or refuses is put
// again from the names, so a link can't put words of its own in the
// dialog. Asked, the name comes back as the slug
// the question is of, and the yes (shared.AskError.Confirm) carries the
// question's digest: a question changed by the time it is sent asks again.
func (sv *Server) renameAsk(user access.Asker, slug, name, code string) (shown string, back comeback) {
	newSlug := sv.typedNewSlug(slug, name)
	if newSlug == "" && strings.TrimSpace(name) != "" {
		return name, comeback{Refused: pages.NameUnusable(name).Error()} // a climb, "!!!": said, never slugged into another name
	}
	if newSlug == "" || newSlug == slug {
		return name, comeback{}
	}
	_, _, err := sv.wk.Pages.CheckRename(user, slug, newSlug, "")
	if back = comebackOf(err, newSlug, code); back.Ask != "" {
		return newSlug, back
	}
	return name, back
}

// promoteAsk: what Move to wiki's dialog says again (comebackOf) of the
// name promotePage sent back (to; "" for a name that was empty), the page
// to link from typed (link) and a landing's code (code), as renameAsk does
// a rename's.
func (sv *Server) promoteAsk(user access.Asker, slug, to, link, code string) comeback {
	// Not named: the name is the request's, and it stays in its field.
	if _, ok := sv.linkFrom(user, slug, link); !ok {
		return comeback{Refused: "There is no page of that name to link from"}
	}
	return comebackOf(sv.wk.Pages.CheckQuicknoteMove(user, slug, to, ""), to, code)
}

// mayDiscuss: the page's ⋯ menu has Discuss… (a task that links to the
// page or one of its sections, made in a list others see: js/pagemenu.js).
// For a user in a team (team) who may make tasks, on a page others read
// too: a private page and a note have nobody to discuss with. Not in
// sharing mode either, though it would tell of no other page: it names the
// page on screen and lists.
func (sv *Server) mayDiscuss(rq *shared.Req, slug string) bool {
	user := rq.Who()
	return sv.team(sv.wk.Store.Settings(), user.Name) && sv.wk.Access.MayWriteTasks(user) == nil && !rq.Sharing &&
		!sv.wk.Access.IsQuicknote(slug) && !sv.wk.Access.PlaceOf(slug).Personal()
}

// fileRowView: what holds of a page's file (fileRow): who sees the page
// and when it last changed, with Commit while that change is uncommitted
// (page_changed): the row above its title (file_row).
type fileRowView struct {
	Private bool        // the page is the user's own: the mark's sign is 🔒
	Mark    access.Mark // who sees it, where that isn't everyone, leading to the space's home (PageMark)
	Shares  *sharesView // the open share links that show it to strangers (sharesOf); nil for none
	Changed *changedView
	Commit  *commitView
	Ignored string           // that no versions are kept of the page (ignoredSaid), beside when it changed; "" where they are
	Facts   wiki.ChangeFacts // what git said of the page, for its delete dialog, which only who may write it gets
	Draft   *draftView       // whose edits its uncommitted text is, where one is noted (draftOf)
	Editing bool             // the editor's: who else is editing, after who sees it (js/editor.js editingNote)
	Watch   *watchMark       // the view's, while the reader watches the page: 👁 after "Changed …" (watchMarkOf)
}

// sharesView: the share links that show a page to strangers, in its file row
// (share_line), or that it can't be told (Unread). Asked: beside a Restore
// (share_restored), the text it brings back was asked and doesn't hide itself.
type sharesView struct {
	pages.ShareSaid
	Unread, Asked bool
}

// watchMark: 👁 in the file row of a page its reader watches: the page
// (Slug, and the mark unwatches it) or the folder it is in (Folder, and
// the mark leads to the list where the folder is unwatched), as the page
// menu's Unwatch and Watched with folder/ say it.
type watchMark struct {
	Slug   string
	Folder string // the watched folder the page is in, "" when the page itself is watched
}

// metaRowView: the row below a page's title (meta_row): its tags and tldr,
// what the page's author wrote of it.
type metaRowView struct {
	TagsHTML template.HTML
	Tldr     string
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
