// The Spaces page (/spaces, docs/spec/users.md, Making and
// managing a space): a tab of
// Settings beside Groups. A user sees the spaces they are in, each with
// its member list as written and the people it comes to and their role,
// makes a space, manages one they own (its list, its title, Archive,
// Close), marks it listed, leaves one their name is in, and finds under
// Closed the closed spaces they own, to reopen one or delete it for good;
// an admin besides sees and manages every space there is, adds the main
// space while nobody is in it (MainToAdd), and is told of those without an
// owner, the folders in spaces/ that are no space and the entries that name no one, and is led
// into the pages of none. Each form is a route that asks an operation of
// the spaces package and says what it did, why it refused, or what it
// asks first.
// A space's name is shown to no one who isn't in it but an admin: not in
// a choice, a message or a redirect; a listed one's name, title and owners
// alone, under Listed spaces.

package web

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/pages"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/spaces"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

func (sv *Server) spacesRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /spaces", sv.spacesRoute)
	mux.HandleFunc("POST /spaces", sv.newSpaceRoute)
	mux.HandleFunc("POST /spaces/{space}/members", sv.spaceMembersRoute)
	mux.HandleFunc("POST /spaces/{space}/title", sv.spaceTitleRoute)
	mux.HandleFunc("POST /spaces/{space}/listed", sv.spaceListedRoute)
	mux.HandleFunc("POST /spaces/{space}/archive", sv.spaceArchiveRoute)
	mux.HandleFunc("POST /spaces/{space}/ask", sv.spaceAskRoute)
	mux.HandleFunc("POST /spaces/{space}/leave", sv.spaceLeaveRoute)
	mux.HandleFunc("POST /spaces/{space}/end", sv.writesPages(sv.spaceEndRoute))
	mux.HandleFunc("POST /spaces/{space}/restore", sv.writesPages(sv.spaceRestoreRoute))
	mux.HandleFunc("POST /spaces/{space}/delete", sv.writesPages(sv.spaceDeleteRoute))
	mux.HandleFunc("POST /spaces/private/{space}/title", sv.privateTitleRoute)
	mux.HandleFunc("POST /spaces/private/{user}/{space}/end", sv.writesPages(sv.spaceEndRoute))
	mux.HandleFunc("POST /spaces/private/{user}/{space}/restore", sv.writesPages(sv.spaceRestoreRoute))
	mux.HandleFunc("POST /spaces/private/{user}/{space}/delete", sv.writesPages(sv.spaceDeleteRoute))
	mux.HandleFunc("POST /spaces/private/{user}/delete", sv.writesPages(sv.spaceDeleteRoute))
}

// spacesView: /spaces (spaces.html).
type spacesView struct {
	view
	BreadcrumbHTML template.HTML
	Spaces         []spaceRow           // the spaces the user is in, but the archived ones
	Archived       []spaceRow           // the archived spaces the user is in: Archived
	Others         []spaceRow           // an admin's: every other space there is, but the ended ones
	Ended          []spaceRow           // the closed spaces the user may reopen, an admin's every one (EndedSpaces): Closed
	Listed         []spaces.ListedSpace // the listed spaces the user isn't in (ListedSpaces)
	Listing        bool                 // the wiki lists spaces: Manage… offers Listed (ListingOn)
	Admin          bool
	AddMain        []spaceRow   // the main space, where nobody is in it and the user adds it (MainToAdd); else none
	MainFirst      string       // the list it gets for everyone (people.MainFirstList)
	MayMake        bool         // the form that makes a space
	MayMakePrivate bool         // the form's Only me (MayMakePrivateSpace)
	Private        []privateRow // the user's private spaces, Only you
	Untold         bool         // some of the user's spaces may be missing here (SpacesUntold)
	// The private spaces under Closed: the user's own, and to an admin the
	// other users', by their name and owner alone (ClosedPrivate).
	User        string
	EndedOwn    []wiki.Space
	EndedOthers []spaces.PrivateClosed
	Removed     []spaces.PrivateClosed // an admin's: removed users' private spaces and homes (RemovedPrivate)
	Deletes     map[string]bool        // the closed ones the user may delete for good, by their files' names (DeletesSpace)
	Names       spaces.MemberNames     // what a member list's field completes (js/rolepick.js)
	NoSpace     []string               // an admin's: folders in spaces/ that are no space
	Done, Error string
	Ask         *spaceAsk // a question to answer before the change is made
	// What the form that makes a space held when it was refused.
	NewName, NewTitle, NewMembers string
	NewOnlyMe                     bool // Only me was chosen
	NewOpen                       bool // it was refused: New space is open, and says why
	// Twins: the titles more than one space the page shows has, whatever
	// their case: each one's name stands beside it (sharedTitles).
	Twins map[string]bool
}

// spaceRow: a space as /spaces lists it.
type spaceRow struct {
	spaces.SpaceShown
	MembersText   string               // its list as written, for the field
	Was           string               // the list the form was opened on, for the save to compare (SpaceListShown)
	TitleText     string               // its title, for the field: the one typed where that was refused (keepTitle)
	Retitled      bool                 // a new title was refused: Manage… is open
	Counted       bool                 // more people than namedMost: said by their number
	Changes       []spaces.SpaceChange // the changes to its list, newest first (Manage…)
	SeesChanges   bool                 // who it is shown to is in it or manages it: its Changes unfold
	ChangesUnread bool                 // they can't be read: said, not shown as none
	Alone         bool                 // a made space whose people are the user alone: "only you so far"
	Shares        []pages.ShareRow     // the share links into it, for who manages it (Manage…); none while they are off
	SharesUnread  bool                 // they can't be told: said, not shown as none
	Guides        *guidesKept          // its guide, for who writes it (Manage…, spacesGuides); else nil
}

// SharesChanged: a share link made or revoked is among the Changes, whose
// heading then speaks of them.
func (s spaceRow) SharesChanged() bool {
	return slices.ContainsFunc(s.Changes, func(c spaces.SpaceChange) bool { return c.Share != "" })
}

// privateRow: a private space of the user's as /spaces lists it, with the
// address of its home and of its folder's view, where its pages are moved;
// FolderURL "" where the folder has no page, and so no view.
type privateRow struct {
	wiki.Space
	HomeURL, FolderURL string
	Default            bool // the personal space: neither closed nor moved as a whole
}

// spaceAsk: what a change asks before it is made, and the form that says
// yes: where it goes and what it sends again.
type spaceAsk struct {
	Text, Action string
	Fields       map[string]string
	Typed        bool // Delete for good: a word is typed too
}

// spacesRoute: GET /spaces. 404 for who is no user that can sign in (a
// visitor, no name).
func (sv *Server) spacesRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	sv.showSpaces(w, r, http.StatusOK, sv.spacesDone(r), "", nil)
}

// spacesDone: what the change before did, from a fixed set, and of a space
// only to who manages it or is in it (a link can't make the page say
// anything else, nor name a space to anyone outside it).
func (sv *Server) spacesDone(r *http.Request) string {
	q, user := r.URL.Query(), userOf(r)
	if said, ok := spacesDoneSaid[q.Get("done")]; ok {
		return said
	}
	if title := sv.wk.Access.PrivateSpaceTitle(user, q.Get("private")); title != "" {
		return privateDone(q.Get("done"), q.Get("private"), title)
	}
	sp, told := sv.wk.Spaces.SpaceToldTo(user, q.Get("space"))
	if !told {
		return ""
	}
	done := q.Get("done")
	if sp.Name == place.MainSpaceFile && done != "members" && done != "title" {
		return "" // the main space is never made, listed, archived or reopened
	}
	switch done {
	case "made":
		return "Made the space " + sp.Title + "."
	case "members":
		return "Saved who is in " + sp.Title + ". It holds at their next request."
	case "title":
		return "The space is called " + sp.Title + " now."
	case "listed":
		if sp.Listed {
			return "Listed " + sp.Title + ": every user sees its name, title and owners on Spaces."
		}
		return sp.Title + " isn't listed now: only who is in it sees it."
	case "archived":
		return "Archived " + sp.Title + ": nothing in it changes until it is unarchived."
	case "unarchived":
		return "Unarchived " + sp.Title + ": its members write in it again as their roles say."
	case "restored":
		return "Reopened " + sp.Title + ": its members see it again."
	}
	return ""
}

// spacesDoneSaid: what a change that names no space did (spacesDone).
var spacesDoneSaid = map[string]string{
	"left":                 "You left the space. Its owners can put you back.",
	"ended":                "Closed the space. It is kept under Closed, to reopen from there.",
	"private-restored-for": "Reopened the private space. Only its owner sees it.",
}

// privateDone: what done did to the asker's private space name, titled title
// (spacesDone asks it only of one of theirs, so another user's name in the
// link says nothing). The personal space is only ever retitled.
func privateDone(done, name, title string) string {
	if name == place.HomeSpaceName && done != "private-title" {
		return ""
	}
	switch done {
	case "private-made":
		return "Made the private space " + title + "."
	case "private-title":
		return "The private space is called " + title + " now."
	case "private-restored":
		return "Reopened the private space " + title + ". Only you see it."
	}
	return ""
}

// showSpaces renders /spaces, with what was done, refused or asked: made of
// one set of settings (UnderOneSet), so that spaces missing for a failed read
// are said to be by the page that lacks them, and by no other.
func (sv *Server) showSpaces(w http.ResponseWriter, r *http.Request, status int, done, refused string, ask *spaceAsk) {
	rq := sv.newReq(r)
	var v *spacesView
	sv.wk.Access.UnderOneSet(rq.User, func(*wiki.Settings) { v = sv.spacesShown(rq, r, done, refused, ask) })
	sv.page(w, rq, status, "spaces.html", "Spaces", shell{settings: "spaces"}, v)
}

// spacesShown: what /spaces shows rq's user, for showSpaces.
func (sv *Server) spacesShown(rq *shared.Req, r *http.Request, done, refused string, ask *spaceAsk) *spacesView {
	user := rq.User
	admin := sv.wk.Store.Settings().IsAdmin(user.Name)
	v := &spacesView{Untold: sv.wk.Access.SpacesUntold(user), BreadcrumbHTML: sv.breadcrumb(rq, []access.Crumb{{Label: "Spaces", Href: ""}}, "/spaces", true, "Spaces", ""),
		MayMake: sv.wk.Spaces.MayMakeSpace(user), Names: sv.wk.Spaces.MemberChoices(rq), Admin: admin, Listed: sv.wk.Spaces.ListedSpaces(rq, r.URL.Query().Get("asked")), Listing: sv.wk.Spaces.ListingOn(), Done: done, Error: refused, Ask: ask,
		NewName: r.PostFormValue("name"), NewTitle: r.PostFormValue("title"), NewMembers: r.PostFormValue("members")}
	v.MayMakePrivate, v.Private, v.NewOnlyMe = sv.privateShown(rq, r, v.MayMake)
	v.User = user.Name
	v.EndedOwn, v.EndedOthers = sv.wk.Spaces.ClosedPrivate(rq)
	removed, err := sv.wk.Spaces.RemovedPrivate(rq)
	logUnlisted("the Spaces page", err)
	v.Removed = removed
	if r.URL.Path != "/spaces" || r.Method != http.MethodPost {
		v.NewName, v.NewTitle, v.NewMembers = "", "", ""
	} else {
		v.NewOpen = refused != "" && (v.MayMake || v.MayMakePrivate)
	}
	mine, ended := sv.wk.Spaces.SpacesOf(rq), sv.wk.Spaces.EndedSpaces(rq)
	var others []spaces.SpaceShown
	if admin {
		for _, sp := range sv.wk.Spaces.EverySpace(rq) {
			if !slices.ContainsFunc(mine, func(m spaces.SpaceShown) bool { return m.Name == sp.Name }) {
				others = append(others, sp)
			}
		}
		v.NoSpace = sv.adminsFolders(user, "the Spaces page", sv.wk.Spaces.FoldersNoSpace)
	}
	var names []string
	for _, sp := range slices.Concat(mine, others, ended) {
		names = append(names, sp.Name)
	}
	changes, unread := sv.wk.Spaces.SpacesChanges(user, names...)
	v.Spaces, v.Others, v.Ended = spaceRows(mine, changes, unread), spaceRows(others, changes, unread), spaceRows(ended, changes, unread)
	if admin && sv.wk.Spaces.MainToAdd(user) { // its line stands for its row
		v.MainFirst = spaces.SpaceEntriesText(people.MainFirstList())
		v.AddMain = slices.DeleteFunc(slices.Clone(v.Others), func(s spaceRow) bool { return !s.Main })
		v.Others = slices.DeleteFunc(v.Others, func(s spaceRow) bool { return s.Main })
	}
	sv.spacesShares(r.Context(), rq, v.Spaces, v.Others)
	sv.spacesGuides(rq, v.Spaces)
	if refused != "" {
		keepTitle(r, v.Spaces, v.Others)
	}
	v.Archived = slices.DeleteFunc(slices.Clone(v.Spaces), func(s spaceRow) bool { return !s.Archived })
	v.Spaces = slices.DeleteFunc(v.Spaces, func(s spaceRow) bool { return s.Archived })
	v.Deletes = sv.closedDeletes(rq, v)
	v.Twins = sharedTitles(v)
	return v
}

// sharedTitles: the titles that more than one of the spaces v shows by
// title has, in any case: a title is anyone's to give, so where two read
// alike their names tell them apart.
func sharedTitles(v *spacesView) map[string]bool {
	var titles []string
	for _, sp := range slices.Concat(v.Spaces, v.Archived, v.Others, v.Ended) {
		titles = append(titles, sp.Title)
	}
	for _, sp := range v.Private {
		titles = append(titles, sp.Title)
	}
	for _, sp := range v.EndedOwn {
		titles = append(titles, sp.Title)
	}
	for _, sp := range v.Listed {
		titles = append(titles, sp.Title)
	}
	count, twins := map[string]int{}, map[string]bool{}
	for _, title := range titles {
		count[strings.ToLower(title)]++
	}
	for _, title := range titles {
		twins[title] = count[strings.ToLower(title)] > 1
	}
	return twins
}

// closedDeletes: which of the closed spaces v shows rq's user deletes for
// good (DeletesSpace), by their files' names.
func (sv *Server) closedDeletes(rq *shared.Req, v *spacesView) map[string]bool {
	out := map[string]bool{}
	for _, sp := range v.Ended {
		out[sp.Name] = sv.wk.Spaces.DeletesSpace(rq.User, sp.Name)
	}
	for _, sp := range v.EndedOwn {
		file := spaces.PrivateSpaceFile(rq.User.Name, sp.Name)
		out[file] = sv.wk.Spaces.DeletesSpace(rq.User, file)
	}
	for _, sp := range v.EndedOthers {
		file := spaces.PrivateSpaceFile(sp.User, sp.Name)
		out[file] = sv.wk.Spaces.DeletesSpace(rq.User, file)
	}
	return out
}

// privateShown: what Spaces shows of the asker's private spaces: whether
// the form offers Only me (MayMakePrivateSpace), their private spaces for
// Only you, the personal one first for who may title it (the same
// question); and whether Only me is chosen: sent
// with the form that was refused, or the only choice there is (mayMake:
// no With others).
func (sv *Server) privateShown(rq *shared.Req, r *http.Request, mayMake bool) (may bool, private []privateRow, onlyMe bool) {
	may = sv.wk.Spaces.MayMakePrivateSpace(rq.User)
	sent := r.URL.Path == "/spaces" && r.Method == http.MethodPost && r.PostFormValue("for") == "me"
	add := func(row privateRow, folder string) {
		if found, ok := sv.wk.Pages.FoundFolder(rq, folder); ok && found == folder {
			row.FolderURL = folderURL(folder)
		}
		private = append(private, row)
	}
	if may {
		home := wiki.Space{Name: place.HomeSpaceName, Title: sv.wk.Access.PrivateSpaceTitle(rq.User, place.HomeSpaceName)}
		add(privateRow{Space: home, HomeURL: "/private", Default: true}, sv.wk.Access.PrivateFolder(rq.User))
	}
	for _, sp := range sv.wk.Access.PrivateSpaces(rq.User) {
		if folder, ok := place.PrivateSpaceFolder(rq.User.Name, sp.Name); ok {
			add(privateRow{Space: sp, HomeURL: "/private/" + sp.Name}, folder)
		}
	}
	return may, private, may && (sent || !mayMake)
}

// spaceRows: shown, the spaces as /spaces lists them, each with its changes from
// changes and whether they are unread (SpacesChanges, asked for the user they
// are shown to).
func spaceRows(shown []spaces.SpaceShown, changes map[string][]spaces.SpaceChange, unread bool) []spaceRow {
	var out []spaceRow
	for _, sp := range shown {
		got := changes[sp.Name]
		out = append(out, spaceRow{SpaceShown: sp, MembersText: spaces.SpaceEntriesText(sp.Entries), Was: spaces.SpaceListShown(sp.Space), TitleText: sp.Title,
			Counted: len(sp.People) > namedMost, Changes: got, SeesChanges: got != nil, ChangesUnread: unread, Alone: sp.In && !sp.Main && len(sp.People) == 1})
	}
	return out
}

// keepTitle: the title r sent for one of the spaces of lists
// (spaceTitleRoute), which was refused, kept in that space's field.
func keepTitle(r *http.Request, lists ...[]spaceRow) {
	for _, rows := range lists {
		for i := range rows {
			if r.URL.Path == "/spaces/"+rows[i].Name+"/title" {
				rows[i].TitleText, rows[i].Retitled = r.PostFormValue("title"), true
			}
		}
	}
}

// spaceAnswer: what a space's route answers for err: a question (the page
// again, asking, with the form that says yes), a 404 for a space that
// isn't there for the asker, or the page again saying why (withoutDataPath).
func (sv *Server) spaceAnswer(w http.ResponseWriter, r *http.Request, err error, yes func(ask *shared.AskError) *spaceAsk) {
	if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
		sv.showSpaces(w, r, http.StatusOK, "", "", yes(ask))
		return
	}
	status := http.StatusConflict
	if ref, ok := refusal.RefusalOf(err); ok {
		if ref.Kind == refusal.RefusedNotFound {
			http.NotFound(w, r)
			return
		}
		if status = refusalStatus(ref.Kind); ref.Kind == refusal.RefusedExists {
			status = http.StatusConflict // a name that is taken
		}
	} else if err != nil {
		serverError(w, r, err)
		return
	}
	sv.showSpaces(w, r, status, "", sv.withoutDataPath(err), nil)
}

// newSpaceRoute: POST /spaces: a new space, its name, title and the other
// entries (MakeSpaceOp), then its home, which the first visit makes. A
// name that is taken counts as a wrong try (spaceNameThrottle): "taken"
// tells that a space of the name is or was. Only a space made clears the
// count; any other refusal leaves it as it was, so it buys no more tries.
func (sv *Server) newSpaceRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) || !formRead(w, r) {
		return
	}
	user := userOf(r)
	if r.PostFormValue("for") == "me" {
		sv.writesPages(sv.newPrivateSpace)(w, r)
		return
	}
	var name string
	var err error
	_, wait := sv.spaceNameThrottle.TryTold(sv.wk.Store, sv.clientKey(r), "spaces "+user.Name, func() store.TryOutcome {
		var entries []wiki.SpaceEntry
		if entries, err = spaces.ParseSpaceEntries(sv.wk.Store.Settings(), r.PostFormValue("members")); err == nil {
			name, err = sv.wk.Spaces.MakeSpaceOp(user, r.PostFormValue("name"), r.PostFormValue("title"), entries)
		}
		if err == nil {
			return store.TryRight
		}
		if ref, refused := refusal.RefusalOf(err); refused && ref.Kind == refusal.RefusedExists {
			return store.TryWrong
		}
		return store.TryNeither
	})
	if wait > 0 {
		sv.showSpaces(w, r, http.StatusTooManyRequests, "", waitMessage(wait), nil)
		return
	}
	if err != nil {
		sv.spaceAnswer(w, r, err, nil)
		return
	}
	http.Redirect(w, r, access.GroupHomeURL(name)+"?made", http.StatusSeeOther)
}

// newPrivateSpace: POST /spaces with for=me (Only me): a private space of
// the asker's, its name and title (MakePrivateSpaceOp), the members field
// not read; then its home, which the first visit makes. Its name is
// checked against the asker's own private spaces alone, so no try tells
// anything of anyone else's and none is counted. Under the page lock
// (writesPages).
func (sv *Server) newPrivateSpace(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	name, err := sv.wk.Spaces.MakePrivateSpaceOp(ph, userOf(r), r.PostFormValue("name"), r.PostFormValue("title"))
	if err != nil {
		sv.spaceAnswer(w, r, err, nil)
		return
	}
	http.Redirect(w, r, "/private/"+url.PathEscape(name)+"?made", http.StatusSeeOther)
}

// privateTitleRoute: POST /spaces/private/{space}/title: the title of the
// asker's private space of that name, home the personal one
// (PrivateSpaceTitleOp); 404 for a name they have none of, another user's too.
func (sv *Server) privateTitleRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) || !formRead(w, r, "title") {
		return
	}
	name := r.PathValue("space")
	if err := sv.wk.Spaces.PrivateSpaceTitleOp(userOf(r), name, r.PostFormValue("title")); err != nil {
		sv.spaceAnswer(w, r, err, nil)
		return
	}
	http.Redirect(w, r, "/spaces?done=private-title&private="+url.QueryEscape(name), http.StatusSeeOther)
}

// spaceMembersRoute: POST /spaces/{space}/members: the space's member list
// (SpaceMembersOp), asked first where it takes the space from anyone or
// shows it to anyone new; confirmed is the yes to the change the question
// was about, from the list it had then: the Digest of the question the
// op returned, so the yes is to the words shown; was is the list the form
// was opened with, refused where the space has another by now.
func (sv *Server) spaceMembersRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) || !formRead(w, r, "members", "was") {
		return
	}
	name, text, was := r.PathValue("space"), r.PostFormValue("members"), r.PostFormValue("was")
	if !sv.wk.Spaces.ManagesSpace(userOf(r), name) {
		sv.spaceAnswer(w, r, sv.wk.Spaces.SpaceMembersOp(userOf(r), name, was, nil, ""), nil)
		return
	}
	entries, err := spaces.ParseSpaceEntries(sv.wk.Store.Settings(), text)
	if err == nil {
		err = sv.wk.Spaces.SpaceMembersOp(userOf(r), name, was, entries, r.PostFormValue("confirmed"))
	}
	if err != nil {
		sv.spaceAnswer(w, r, err, func(ask *shared.AskError) *spaceAsk {
			return &spaceAsk{Text: ask.Text(), Action: "/spaces/" + url.PathEscape(name) + "/members",
				Fields: map[string]string{"members": text, "was": was, "confirmed": ask.Digest()}}
		})
		return
	}
	http.Redirect(w, r, "/spaces?done=members&space="+url.QueryEscape(name), http.StatusSeeOther)
}

// spaceTitleRoute: POST /spaces/{space}/title: the space's title
// (SpaceTitleOp).
func (sv *Server) spaceTitleRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) || !formRead(w, r, "title") {
		return
	}
	name := r.PathValue("space")
	if err := sv.wk.Spaces.SpaceTitleOp(userOf(r), name, r.PostFormValue("title")); err != nil {
		sv.spaceAnswer(w, r, err, nil)
		return
	}
	http.Redirect(w, r, "/spaces?done=title&space="+url.QueryEscape(name), http.StatusSeeOther)
}

// spaceListedRoute: POST /spaces/{space}/listed: the space listed, or
// not (listed=yes, no; SpaceListedOp).
func (sv *Server) spaceListedRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) || !formRead(w, r) {
		return
	}
	name := r.PathValue("space")
	if err := sv.wk.Spaces.SpaceListedOp(userOf(r), name, r.PostFormValue("listed") == "yes"); err != nil {
		sv.spaceAnswer(w, r, err, nil)
		return
	}
	http.Redirect(w, r, "/spaces?done=listed&space="+url.QueryEscape(name), http.StatusSeeOther)
}

// spaceArchiveRoute: POST /spaces/{space}/archive: archived=yes archives
// the space, no brings it back (SpaceArchiveOp).
func (sv *Server) spaceArchiveRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) || !formRead(w, r) {
		return
	}
	name, archived := r.PathValue("space"), r.PostFormValue("archived") != "no"
	if err := sv.wk.Spaces.SpaceArchiveOp(userOf(r), name, archived); err != nil {
		sv.spaceAnswer(w, r, err, nil)
		return
	}
	done := map[bool]string{true: "archived", false: "unarchived"}[archived]
	http.Redirect(w, r, "/spaces?done="+done+"&space="+url.QueryEscape(name), http.StatusSeeOther)
}

// spaceAskRoute: POST /spaces/{space}/ask: Ask to join a listed space
// (AskToJoin), and back to Spaces, whose row says Asked whatever came of
// it. Whoever may not ask of it, a visitor: not found, as for a space that
// isn't there.
func (sv *Server) spaceAskRoute(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("space")
	if sv.noGroupsHere(w, r) {
		return
	}
	if sv.wk.Spaces.AskToJoin(sv.newReq(r).Who(), name) != nil {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, "/spaces?asked="+url.QueryEscape(name)+"#listed-spaces", http.StatusSeeOther)
}

// spaceLeaveRoute: POST /spaces/{space}/leave: whoever asks takes their
// entry out (LeaveSpaceOp). The page after names no space: they are no
// longer in it.
func (sv *Server) spaceLeaveRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	if err := sv.wk.Spaces.LeaveSpaceOp(userOf(r), r.PathValue("space")); err != nil {
		sv.spaceAnswer(w, r, err, nil)
		return
	}
	http.Redirect(w, r, "/spaces?done=left", http.StatusSeeOther)
}

// spaceEndRoute: POST /spaces/{space}/end, and of a private space
// /spaces/private/{user}/{space}/end: Close…, the space closed with
// everything in it kept (EndSpaceOp), asked first; confirmed is the yes to
// that question (its Digest). Under the page lock (writesPages).
func (sv *Server) spaceEndRoute(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) || sv.noPrivateHere(w, r) {
		return
	}
	sv.spaceStepped(w, r, "/spaces?done=ended", sv.wk.Spaces.EndSpaceOp(ph, userOf(r), closingFile(r), r.PostFormValue("confirmed")))
}

// closingFile: the space a route of Close or Reopen is of, by its file's
// name (EndSpaceOp): {space}, or {user}'s private one, ~{user}/{space}. A
// {space} that is itself a private one's file is none (noPrivateHere).
func closingFile(r *http.Request) string {
	if user := r.PathValue("user"); user != "" {
		return spaces.PrivateSpaceFile(user, r.PathValue("space"))
	}
	return r.PathValue("space")
}

// noPrivateHere answers 404 to a made space's route (no {user}) whose
// {space} is a private one's file or a home's ("~alice%2Fjournal" comes
// decoded); true where it did.
func (sv *Server) noPrivateHere(w http.ResponseWriter, r *http.Request) bool {
	space := r.PathValue("space") // no made space's name has a slash or begins with ~
	if r.PathValue("user") != "" || !strings.Contains(space, "/") && !strings.HasPrefix(space, spaces.HomeFile("")) {
		return false
	}
	http.NotFound(w, r)
	return true
}

// spaceStepped: the answer to a step of a space that asked first or was
// made (err): its question's form, which sends the yes (confirmed) to the
// same route, a refusal, or the page then.
func (sv *Server) spaceStepped(w http.ResponseWriter, r *http.Request, then string, err error) {
	if err != nil {
		sv.spaceAnswer(w, r, err, func(ask *shared.AskError) *spaceAsk {
			return &spaceAsk{Text: ask.Text(), Action: r.URL.EscapedPath(), Fields: map[string]string{"confirmed": ask.Digest()}}
		})
		return
	}
	http.Redirect(w, r, then, http.StatusSeeOther)
}

// spaceRestoreRoute: POST /spaces/{space}/restore, and of a private space
// /spaces/private/{user}/{space}/restore: Reopen…, the closed space open
// again (RestoreSpaceOp), asked first with who will see it again;
// confirmed is the yes to that question (its Digest). The page after names
// a private space to its user alone. Under the page lock (writesPages).
func (sv *Server) spaceRestoreRoute(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) || sv.noPrivateHere(w, r) {
		return
	}
	name := url.QueryEscape(r.PathValue("space"))
	then := "/spaces?done=restored&space=" + name
	switch r.PathValue("user") {
	case "":
	case userOf(r).Name:
		then = "/spaces?done=private-restored&private=" + name
	default:
		then = "/spaces?done=private-restored-for"
	}
	sv.spaceStepped(w, r, then, sv.wk.Spaces.RestoreSpaceOp(ph, userOf(r), closingFile(r), r.PostFormValue("confirmed")))
}

// spaceDeleteRoute: POST /spaces/{space}/delete, of a private space
// /spaces/private/{user}/{space}/delete and of a removed user's home
// /spaces/private/{user}/delete: Delete for good…, a closed space, or a
// removed user's, erased (DeleteSpaceOp), asked first; confirmed is the yes
// to that question (its Digest), typed the word it asks for. The question
// comes again, as it is now, beside why nothing was deleted: another word
// was typed, or the yes was to another question. The
// page after is this answer, as no link could name the space. Under the
// page lock (writesPages).
func (sv *Server) spaceDeleteRoute(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) || sv.noPrivateHere(w, r) {
		return
	}
	file := closingFile(r)
	if r.PathValue("space") == "" {
		file = spaces.HomeFile(r.PathValue("user"))
	}
	step := func(typed, confirmed string) (string, error) {
		return sv.wk.Spaces.DeleteSpaceOp(ph, userOf(r), file, typed, confirmed, sv.wk.Search.DropSpace)
	}
	confirmed := r.PostFormValue("confirmed")
	done, err := step(r.PostFormValue("typed"), confirmed)
	status, refused, ask := http.StatusOK, "", (*shared.AskError)(nil)
	if ref, ok := refusal.RefusalOf(err); ok && ref.Kind == refusal.RefusedInvalid { // another word typed
		status, refused = refusalStatus(ref.Kind), err.Error()
		_, err = step("", "")
	}
	switch {
	case err == nil:
		sv.showSpaces(w, r, status, done, "", nil)
		return
	case !errors.As(err, &ask):
		sv.spaceAnswer(w, r, err, nil)
		return
	case refused == "" && confirmed != "":
		refused = "Nothing was deleted: something has changed since you were asked. This is the question as it is now."
	}
	sv.showSpaces(w, r, status, "", refused, &spaceAsk{Text: ask.Text(), Action: r.URL.EscapedPath(), Fields: map[string]string{"confirmed": ask.Digest()}, Typed: true})
}
