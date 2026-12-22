// The Spaces page (/spaces, docs/spec/users.md, Making and
// managing a space): a tab of
// Settings beside Groups. A user sees the spaces they are in, each with
// its member list as written and the people it comes to and their role,
// makes a space, manages one they own (its list, its title, Remove) and
// leaves one their name is in, marks one they own listed, and finds the ended spaces they were in
// under Ended, with their history, and brings back one they own; an admin besides sees and manages every
// space there is, and is told of those without an owner, the folders in
// spaces/ that are no space and the entries that name no one, and is led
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
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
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
	mux.HandleFunc("POST /spaces/{space}/restore", sv.spaceRestoreRoute)
	mux.HandleFunc("POST /spaces/{space}/make-private", sv.writesPages(sv.spaceMakePrivateRoute))
	mux.HandleFunc("POST /spaces/private/{space}/title", sv.privateTitleRoute)
	mux.HandleFunc("POST /spaces/private/{space}/remove", sv.writesPages(sv.privateRemoveRoute))
	mux.HandleFunc("POST /spaces/private/{space}/share", sv.writesPages(sv.privateShareRoute))
}

// spacesView: /spaces (spaces.html).
type spacesView struct {
	view
	BreadcrumbHTML template.HTML
	Spaces         []spaceRow           // the spaces the user is in, but the archived ones
	Archived       []spaceRow           // the archived spaces the user is in: Archived
	Others         []spaceRow           // an admin's: every other space there is, but the ended ones
	Ended          []spaceRow           // the ended spaces the user is in, an admin's every one: Ended
	Listed         []spaces.ListedSpace // the listed spaces the user isn't in (ListedSpaces)
	Listing        bool                 // the wiki lists spaces: Manage… offers Listed (ListingOn)
	Admin          bool
	MayMake        bool               // the form that makes a space
	MayMakePrivate bool               // the form's Only me (MayMakePrivateSpace), never in sharing mode
	ShareKeepsName bool               // Share… keeps a private space's name (SpaceStores: its folder is renamed whole, design M8): its form asks none
	Private        []wiki.Space       // the user's private spaces, Only you; none in sharing mode
	Names          spaces.MemberNames // what a member list's field completes (js/rolepick.js)
	NoSpace        []string           // an admin's: folders in spaces/ that are no space
	TakesFolders   bool               // space add --existing-folder can take one of them (else space adopt, or moved away)
	Done, Error    string
	Ask            *spaceAsk // a question to answer before the change is made
	// What the form that makes a space held when it was refused.
	NewName, NewTitle, NewMembers string
	NewOnlyMe                     bool // Only me was chosen
}

// target: a space an ended space's pages can go to: its name, which the
// form sends, and its title and name, which it shows (SpaceLabel).
type target struct{ Name, Label string }

// spaceRow: a space as /spaces lists it.
type spaceRow struct {
	spaces.SpaceShown
	Folder      string               // its folder, for an ended one's Changes (/changes?under=)
	MembersText string               // its list as written, for the field
	Counted     bool                 // more people than namedMost: said by their number
	Changes     []spaces.SpaceChange // the changes to its list, newest first (Manage…)
	SeesChanges bool                 // who it is shown to is in it or manages it: Manage… lists Changes
	EndTargets  []target             // where its pages may go when it ends: the other spaces the user writes in
	MakePrivate bool                 // Manage… offers Make private (OffersMakePrivate), never in sharing mode
}

// spaceAsk: what a change asks before it is made, and the form that says
// yes: where it goes and what it sends again.
type spaceAsk struct {
	Text, Action string
	Fields       map[string]string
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
		return privateDone(q.Get("done"), title)
	}
	name := q.Get("space")
	sp, ok := sv.wk.Access.Space(name)
	p, in := sv.wk.Access.PlaceAt(sv.wk.Store.Layout().SpaceFolder(name))
	if !ok || sp.Ended || !(in && sv.wk.Access.Sees(p, user)) && !sv.wk.Spaces.ManagesSpace(user, name) {
		return ""
	}
	switch q.Get("done") {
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
		return "Restored the space " + sp.Title + ". Its pages are in its Deleted Pages, to restore from there."
	}
	return ""
}

// spacesDoneSaid: what a change that names no space did (spacesDone).
var spacesDoneSaid = map[string]string{
	"left":            "You left the space. Its owners can put you back.",
	"ended":           "Removed the space. Its name stays taken.",
	"private-removed": "Removed the private space: its pages are a folder of Private again.",
}

// privateDone: what done did to the asker's private space titled title
// (spacesDone asks it only of one of theirs, so another user's name in the
// link says nothing).
func privateDone(done, title string) string {
	switch done {
	case "private-made":
		return "Made the private space " + title + "."
	case "private-title":
		return "The private space is called " + title + " now."
	}
	return ""
}

// showSpaces renders /spaces, with what was done, refused or asked.
func (sv *Server) showSpaces(w http.ResponseWriter, r *http.Request, status int, done, refused string, ask *spaceAsk) {
	user, rq := userOf(r), sv.newReq(r)
	admin := sv.wk.Store.Settings().IsAdmin(user.Name)
	v := &spacesView{BreadcrumbHTML: sv.breadcrumb(rq, []access.Crumb{{Label: "Spaces", Href: ""}}, "/spaces", true, "Spaces", ""),
		MayMake: sv.wk.Spaces.MayMakeSpace(user), Names: sv.wk.Spaces.MemberChoices(rq), Admin: admin, Listed: sv.wk.Spaces.ListedSpaces(rq, r.URL.Query().Get("asked")), Listing: sv.wk.Spaces.ListingOn(), Done: done, Error: refused, Ask: ask,
		NewName: r.PostFormValue("name"), NewTitle: r.PostFormValue("title"), NewMembers: r.PostFormValue("members")}
	v.MayMakePrivate, v.Private, v.NewOnlyMe = sv.privateShown(rq, r, v.MayMake)
	v.ShareKeepsName = sv.wk.Store.Layout() == place.SpaceStores
	if r.URL.Path != "/spaces" || r.Method != http.MethodPost {
		v.NewName, v.NewTitle, v.NewMembers = "", "", ""
	}
	mine, ended := sv.wk.Spaces.SpacesOf(rq), sv.wk.Spaces.EndedSpaces(rq)
	var others []spaces.SpaceShown
	if admin {
		for _, sp := range sv.wk.Spaces.EverySpace(rq) {
			if !slices.ContainsFunc(mine, func(m spaces.SpaceShown) bool { return m.Name == sp.Name }) {
				others = append(others, sp)
			}
		}
		var err error
		v.NoSpace, err = sv.wk.Spaces.FoldersNoSpace()
		v.TakesFolders = sv.wk.Spaces.TakesFolders()
		logUnlisted("the Spaces page", err)
	}
	var names []string
	for _, sp := range slices.Concat(mine, others, ended) {
		names = append(names, sp.Name)
	}
	changes, l := sv.wk.Spaces.SpacesChanges(user, names...), sv.wk.Store.Layout()
	v.Spaces = spaceRows(l, mine, changes)
	// Where an ended space's pages may go: the made spaces the user writes
	// in, then the main space where they write in it; never the space
	// itself.
	var targets []target
	for _, sp := range mine {
		if p, ok := sv.wk.Access.PlaceAt(sv.wk.Store.Layout().SpaceFolder(sp.Name)); ok && !sp.Main && sv.wk.Access.Writes(p, user) {
			targets = append(targets, target{sp.Name, sv.wk.Access.SpaceLabel(p)})
		}
	}
	if main := place.Everyone(); sv.wk.Access.Sees(main, user) && sv.wk.Access.Writes(main, user) {
		targets = append(targets, target{place.MainSpaceName, "the main space"})
	}
	for i := range v.Spaces {
		v.Spaces[i].EndTargets = slices.DeleteFunc(slices.Clone(targets), func(t target) bool { return t.Name == v.Spaces[i].Name })
		v.Spaces[i].MakePrivate = !rq.Sharing && sv.wk.Spaces.OffersMakePrivate(user, v.Spaces[i].Name)
	}
	v.Others, v.Ended = spaceRows(l, others, changes), spaceRows(l, ended, changes)
	v.Archived = slices.DeleteFunc(slices.Clone(v.Spaces), func(s spaceRow) bool { return !s.Archived })
	v.Spaces = slices.DeleteFunc(v.Spaces, func(s spaceRow) bool { return s.Archived })
	sv.page(w, rq, status, "spaces.html", "Spaces", shell{settings: "spaces"}, v)
}

// privateShown: what Spaces shows of the asker's private spaces: whether
// the form offers Only me (MayMakePrivateSpace), their private spaces for
// Only you, neither in sharing mode; and whether Only me is chosen: sent
// with the form that was refused, or the only choice there is (mayMake:
// no With others).
func (sv *Server) privateShown(rq *shared.Req, r *http.Request, mayMake bool) (may bool, private []wiki.Space, onlyMe bool) {
	if rq.Sharing {
		return false, nil, false
	}
	may = sv.wk.Spaces.MayMakePrivateSpace(rq.User)
	sent := r.URL.Path == "/spaces" && r.Method == http.MethodPost && r.PostFormValue("for") == "me"
	return may, sv.wk.Access.PrivateSpaces(rq.User), may && (sent || !mayMake)
}

// spaceRows: shown, the spaces as /spaces lists them, each with its changes from
// changes (SpacesChanges, asked for the user they are shown to), each
// with its folder under l.
func spaceRows(l place.StoreLayout, shown []spaces.SpaceShown, changes map[string][]spaces.SpaceChange) []spaceRow {
	var out []spaceRow
	for _, sp := range shown {
		got := changes[sp.Name]
		out = append(out, spaceRow{SpaceShown: sp, Folder: l.SpaceFolder(sp.Name), MembersText: spaces.SpaceEntriesText(sp.Entries),
			Counted: len(sp.People) > namedMost, Changes: got, SeesChanges: got != nil})
	}
	return out
}

// spaceAnswer: what a space's route answers for err: a question (the page
// again, asking, with the form that says yes), a 404 for a space that
// isn't there for the asker, or the page again saying why.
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
	sv.showSpaces(w, r, status, "", err.Error(), nil)
}

// newSpaceRoute: POST /spaces: a new space, its name, title and the other
// entries (MakeSpaceOp), then its home, which the first visit makes. A
// name that is taken counts as a wrong try (spaceNameThrottle): "taken"
// tells that a space of the name is or was. Only a space made clears the
// count; any other refusal leaves it as it was, so it buys no more tries.
func (sv *Server) newSpaceRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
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
// anything of anyone else's and none is counted. Not in sharing mode.
// Under the page lock (writesPages): it may rewrite the folder's pages.
func (sv *Server) newPrivateSpace(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	if sv.newReq(r).Sharing {
		http.NotFound(w, r)
		return
	}
	name, err := sv.wk.Spaces.MakePrivateSpaceOp(ph, userOf(r), r.PostFormValue("name"), r.PostFormValue("title"))
	if err != nil {
		sv.spaceAnswer(w, r, err, nil)
		return
	}
	http.Redirect(w, r, "/private/"+url.PathEscape(name)+"?made", http.StatusSeeOther)
}

// privateTitleRoute: POST /spaces/private/{space}/title: the title of the
// asker's private space of that name (PrivateSpaceTitleOp); 404 for a
// name they have none of, another user's too, and in sharing mode.
func (sv *Server) privateTitleRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	name, err := r.PathValue("space"), refusal.ErrNotFound
	if !sv.newReq(r).Sharing {
		err = sv.wk.Spaces.PrivateSpaceTitleOp(userOf(r), name, r.PostFormValue("title"))
	}
	if err != nil {
		sv.spaceAnswer(w, r, err, nil)
		return
	}
	http.Redirect(w, r, "/spaces?done=private-title&private="+url.QueryEscape(name), http.StatusSeeOther)
}

// privateRemoveRoute: POST /spaces/private/{space}/remove: the asker's
// private space of that name taken away, its pages left a folder of
// Private (RemovePrivateSpaceOp), asked first; confirmed is the yes to
// that question, its digest (one read of what closes with it, of this
// space). 404 as privateTitleRoute.
func (sv *Server) privateRemoveRoute(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	name, err := r.PathValue("space"), refusal.ErrNotFound
	if !sv.newReq(r).Sharing {
		err = sv.wk.Spaces.RemovePrivateSpaceOp(ph, userOf(r), name, r.PostFormValue("confirmed"))
	}
	if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
		sv.showSpaces(w, r, http.StatusOK, "", "", &spaceAsk{Text: ask.Text(), Action: "/spaces/private/" + url.PathEscape(name) + "/remove",
			Fields: map[string]string{"confirmed": ask.Digest()}})
		return
	}
	if err != nil {
		sv.spaceAnswer(w, r, err, nil)
		return
	}
	http.Redirect(w, r, "/spaces?done=private-removed", http.StatusSeeOther)
}

// privateShareRoute: POST /spaces/private/{space}/share: Share… of the
// asker's private space of that name, into the made space the form names
// with its title and members (SharePrivateOp), asked first with who will
// see its pages; confirmed is the yes to that question, sent back with
// the form's values. A taken name counts as a wrong try, as on Make a space (spaceNameThrottle). 404 as
// privateTitleRoute.
func (sv *Server) privateShareRoute(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	user, space, text := userOf(r), r.PathValue("space"), r.PostFormValue("members")
	if sv.newReq(r).Sharing {
		http.NotFound(w, r)
		return
	}
	var name string
	var err error
	_, wait := sv.spaceNameThrottle.TryTold(sv.wk.Store, sv.clientKey(r), "spaces "+user.Name, func() store.TryOutcome {
		var entries []wiki.SpaceEntry
		if entries, err = spaces.ParseSpaceEntries(sv.wk.Store.Settings(), text); err == nil {
			name, err = sv.wk.Spaces.SharePrivateOp(ph, user, space, r.PostFormValue("name"), r.PostFormValue("title"), entries, r.PostFormValue("confirmed"))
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
	if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
		sv.showSpaces(w, r, http.StatusOK, "", "", &spaceAsk{Text: ask.Text(), Action: "/spaces/private/" + url.PathEscape(space) + "/share",
			Fields: map[string]string{"name": r.PostFormValue("name"), "title": r.PostFormValue("title"), "members": text, "confirmed": ask.Digest()}})
		return
	}
	if _, err = pages.Partly(err); err != nil {
		sv.spaceAnswer(w, r, err, nil)
		return
	}
	http.Redirect(w, r, access.GroupHomeURL(name), http.StatusSeeOther)
}

// spaceMembersRoute: POST /spaces/{space}/members: the space's member list
// (SpaceMembersOp), asked first where it takes the space from anyone or
// shows it to anyone new; confirmed is the yes to the change the question
// was about, from the list it had then: the Digest of the question the
// op returned, so the yes is to the words shown.
func (sv *Server) spaceMembersRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	name, text := r.PathValue("space"), r.PostFormValue("members")
	if !sv.wk.Spaces.ManagesSpace(userOf(r), name) {
		sv.spaceAnswer(w, r, sv.wk.Spaces.SpaceMembersOp(userOf(r), name, nil, ""), nil)
		return
	}
	entries, err := spaces.ParseSpaceEntries(sv.wk.Store.Settings(), text)
	if err == nil {
		err = sv.wk.Spaces.SpaceMembersOp(userOf(r), name, entries, r.PostFormValue("confirmed"))
	}
	if err != nil {
		sv.spaceAnswer(w, r, err, func(ask *shared.AskError) *spaceAsk {
			return &spaceAsk{Text: ask.Text(), Action: "/spaces/" + url.PathEscape(name) + "/members",
				Fields: map[string]string{"members": text, "confirmed": ask.Digest()}}
		})
		return
	}
	http.Redirect(w, r, "/spaces?done=members&space="+url.QueryEscape(name), http.StatusSeeOther)
}

// spaceTitleRoute: POST /spaces/{space}/title: the space's title
// (SpaceTitleOp).
func (sv *Server) spaceTitleRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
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
	if sv.noGroupsHere(w, r) {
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
	if sv.noGroupsHere(w, r) {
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
// it. Whoever may not ask of it, a visitor, sharing mode: not found, as for
// a space that isn't there.
func (sv *Server) spaceAskRoute(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	name := r.PathValue("space")
	if sv.noGroupsHere(w, r) {
		return
	}
	if rq.Sharing || sv.wk.Spaces.AskToJoin(rq.Who(), name) != nil {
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

// spaceEndRoute: POST /spaces/{space}/end: the space ends, its pages
// deleted or moved as the form says (EndSpaceOp), asked first; confirmed
// is what the question was about. Under the page lock
// (writesPages).
func (sv *Server) spaceEndRoute(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	name, pageFate, to, folder := r.PathValue("space"), r.PostFormValue("pages"), r.PostFormValue("to"), r.PostFormValue("folder")
	_, err := sv.wk.Spaces.EndSpaceOp(ph, userOf(r), name, pageFate, to, folder, r.PostFormValue("confirmed"), sharingOn(r))
	if _, err = pages.Partly(err); pagefiles.WrittenAnyway(err) {
		err = nil // done, but not all of it committed: it shows in Uncommitted
	}
	if err != nil {
		sv.spaceAnswer(w, r, err, func(ask *shared.AskError) *spaceAsk {
			return &spaceAsk{Text: ask.Text(), Action: "/spaces/" + url.PathEscape(name) + "/end", Fields: map[string]string{"pages": pageFate, "to": to,
				"folder": folder, "confirmed": ask.Digest()}}
		})
		return
	}
	http.Redirect(w, r, "/spaces?done=ended", http.StatusSeeOther)
}

// spaceMakePrivateRoute: POST /spaces/{space}/make-private: the made
// space becomes a private space of the asker's (MakePrivateOp), asked
// first; confirmed is the yes to that question (its Digest). Not in
// sharing mode: 404, as for a space that isn't there. Under the page
// lock (writesPages).
func (sv *Server) spaceMakePrivateRoute(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	name, err := r.PathValue("space"), refusal.ErrNotFound
	if !sv.newReq(r).Sharing {
		err = sv.wk.Spaces.MakePrivateOp(ph, userOf(r), name, r.PostFormValue("confirmed"))
	}
	if _, err = pages.Partly(err); pagefiles.WrittenAnyway(err) {
		err = nil // done, but not all of it committed: it shows in Uncommitted
	}
	if err != nil {
		sv.spaceAnswer(w, r, err, func(ask *shared.AskError) *spaceAsk {
			return &spaceAsk{Text: ask.Text(), Action: "/spaces/" + url.PathEscape(name) + "/make-private",
				Fields: map[string]string{"confirmed": ask.Digest()}}
		})
		return
	}
	http.Redirect(w, r, "/spaces?done=private-made&private="+url.QueryEscape(name), http.StatusSeeOther)
}

// spaceRestoreRoute: POST /spaces/{space}/restore: the ended space comes
// back (RestoreSpaceOp), asked first with who will see it again;
// confirmed is the yes to that question (its Digest).
func (sv *Server) spaceRestoreRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	name := r.PathValue("space")
	if err := sv.wk.Spaces.RestoreSpaceOp(userOf(r), name, r.PostFormValue("confirmed")); err != nil {
		sv.spaceAnswer(w, r, err, func(ask *shared.AskError) *spaceAsk {
			return &spaceAsk{Text: ask.Text(), Action: "/spaces/" + url.PathEscape(name) + "/restore",
				Fields: map[string]string{"confirmed": ask.Digest()}}
		})
		return
	}
	http.Redirect(w, r, "/spaces?done=restored&space="+url.QueryEscape(name), http.StatusSeeOther)
}
