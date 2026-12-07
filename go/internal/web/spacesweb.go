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
// spaceops.go and says what it did, why it refused, or what it asks first.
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
}

// spacesView: /spaces (spaces.html).
type spacesView struct {
	view
	BreadcrumbHTML template.HTML
	Spaces         []spaceRow         // the spaces the user is in, but the archived ones
	Archived       []spaceRow         // the archived spaces the user is in: Archived
	Others         []spaceRow         // an admin's: every other space there is, but the ended ones
	Ended          []spaceRow         // the ended spaces the user is in, an admin's every one: Ended
	Listed         []wiki.ListedSpace // the listed spaces the user isn't in (ListedSpaces)
	Listing        bool               // the wiki lists spaces: Manage… offers Listed (ListingOn)
	Admin          bool
	MayMake        bool             // the form that makes a space
	Names          wiki.MemberNames // what a member list's field completes (js/rolepick.js)
	NoSpace        []string         // an admin's: folders in spaces/ that are no space
	Done, Error    string
	Ask            *spaceAsk // a question to answer before the change is made
	// What the form that makes a space held when it was refused.
	NewName, NewTitle, NewMembers string
}

// target: a space an ended space's pages can go to: its name, which the
// form sends, and its title and name, which it shows (SpaceLabel).
type target struct{ Name, Label string }

// spaceRow: a space as /spaces lists it.
type spaceRow struct {
	wiki.SpaceShown
	Folder      string             // its folder, for an ended one's Changes (/changes?under=)
	MembersText string             // its list as written, for the field
	Counted     bool               // more people than namedMost: said by their number
	Changes     []wiki.SpaceChange // the changes to its list, newest first (Manage…)
	SeesChanges bool               // who it is shown to is in it or manages it: Manage… lists Changes
	EndTargets  []target           // where its pages may go when it ends: the other spaces the user writes in
}

// spaceAsk: what a change asks before it is made, and the form that says
// yes: where it goes and what it sends again.
type spaceAsk struct {
	Text, Action string
	Fields       map[string]string
}

// spacesRoute: GET /spaces. 404 for who is no user that can sign in (a
// visitor, a wiki without users).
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
	switch q.Get("done") {
	case "left":
		return "You left the space. Its owners can put you back."
	case "ended":
		return "Removed the space. Its name stays taken."
	}
	name := q.Get("space")
	sp, ok := sv.wk.Space(name)
	p, in := sv.wk.PlaceAt(wiki.SpaceFolder(name))
	if !ok || sp.Ended || !(in && p.Sees(sv.wk, user)) && !sv.wk.ManagesSpace(user, name) {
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

// showSpaces renders /spaces, with what was done, refused or asked.
func (sv *Server) showSpaces(w http.ResponseWriter, r *http.Request, status int, done, refused string, ask *spaceAsk) {
	user, rq := userOf(r), sv.newReq(r)
	admin := sv.wk.Settings().IsAdmin(user.Name)
	v := &spacesView{BreadcrumbHTML: sv.breadcrumb(rq, []wiki.Crumb{{Label: "Spaces", Href: ""}}, "/spaces", true, "Spaces", ""),
		MayMake: sv.wk.MayMakeSpace(user), Names: sv.wk.MemberChoices(rq), Admin: admin, Listed: sv.wk.ListedSpaces(rq, r.URL.Query().Get("asked")), Listing: sv.wk.ListingOn(), Done: done, Error: refused, Ask: ask,
		NewName: r.PostFormValue("name"), NewTitle: r.PostFormValue("title"), NewMembers: r.PostFormValue("members")}
	if r.URL.Path != "/spaces" || r.Method != http.MethodPost {
		v.NewName, v.NewTitle, v.NewMembers = "", "", ""
	}
	mine, ended := sv.wk.SpacesOf(rq), sv.wk.EndedSpaces(rq)
	var others []wiki.SpaceShown
	if admin {
		for _, sp := range sv.wk.EverySpace(rq) {
			if !slices.ContainsFunc(mine, func(m wiki.SpaceShown) bool { return m.Name == sp.Name }) {
				others = append(others, sp)
			}
		}
		v.NoSpace = sv.wk.FoldersNoSpace()
	}
	var names []string
	for _, sp := range slices.Concat(mine, others, ended) {
		names = append(names, sp.Name)
	}
	changes := sv.wk.SpacesChanges(user, names...)
	v.Spaces = spaceRows(mine, changes)
	// Where an ended space's pages may go: the made spaces the user writes
	// in, then the main space where they write in it; never the space
	// itself.
	var targets []target
	for _, sp := range mine {
		if p, ok := sv.wk.PlaceAt(wiki.SpaceFolder(sp.Name)); ok && !sp.Main && p.Writes(sv.wk, user) {
			targets = append(targets, target{sp.Name, sv.wk.SpaceLabel(p)})
		}
	}
	if main := wiki.Everyone(); main.Sees(sv.wk, user) && main.Writes(sv.wk, user) {
		targets = append(targets, target{wiki.MainSpaceName, "the main space"})
	}
	for i := range v.Spaces {
		v.Spaces[i].EndTargets = slices.DeleteFunc(slices.Clone(targets), func(t target) bool { return t.Name == v.Spaces[i].Name })
	}
	v.Others, v.Ended = spaceRows(others, changes), spaceRows(ended, changes)
	v.Archived = slices.DeleteFunc(slices.Clone(v.Spaces), func(s spaceRow) bool { return !s.Archived })
	v.Spaces = slices.DeleteFunc(v.Spaces, func(s spaceRow) bool { return s.Archived })
	sv.page(w, rq, status, "spaces.html", "Spaces", shell{settings: "spaces"}, v)
}

// spaceRows: the spaces as /spaces lists them, each with its changes from
// changes (SpacesChanges, asked for the user they are shown to).
func spaceRows(spaces []wiki.SpaceShown, changes map[string][]wiki.SpaceChange) []spaceRow {
	var out []spaceRow
	for _, sp := range spaces {
		got := changes[sp.Name]
		out = append(out, spaceRow{SpaceShown: sp, Folder: wiki.SpaceFolder(sp.Name), MembersText: wiki.SpaceEntriesText(sp.Entries),
			Counted: len(sp.People) > namedMost, Changes: got, SeesChanges: got != nil})
	}
	return out
}

// spaceAnswer: what a space's route answers for err: a question (the page
// again, asking, with the form that says yes), a 404 for a space that
// isn't there for the asker, or the page again saying why.
func (sv *Server) spaceAnswer(w http.ResponseWriter, r *http.Request, err error, yes func(ask string) *spaceAsk) {
	if ask := (*wiki.AskError)(nil); errors.As(err, &ask) {
		sv.showSpaces(w, r, http.StatusOK, "", "", yes(ask.Text()))
		return
	}
	status := http.StatusConflict
	if ref, ok := wiki.RefusalOf(err); ok {
		if ref.Kind == wiki.RefusedNotFound {
			http.NotFound(w, r)
			return
		}
		if status = refusalStatus(ref.Kind); ref.Kind == wiki.RefusedExists {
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
// name that is taken counts as a wrong try (SpaceNameThrottle): "taken"
// tells that a space of the name is or was. Only a space made clears the
// count; any other refusal leaves it as it was, so it buys no more tries.
func (sv *Server) newSpaceRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	user := userOf(r)
	var name string
	var err error
	_, wait := sv.wk.SpaceNameThrottle.TryTold(sv.wk, sv.clientKey(r), "spaces "+user.Name, func() wiki.TryOutcome {
		var entries []wiki.SpaceEntry
		if entries, err = wiki.ParseSpaceEntries(sv.wk.Settings(), r.PostFormValue("members")); err == nil {
			name, err = sv.wk.MakeSpaceOp(user, r.PostFormValue("name"), r.PostFormValue("title"), entries)
		}
		if err == nil {
			return wiki.TryRight
		}
		if ref, refused := wiki.RefusalOf(err); refused && ref.Kind == wiki.RefusedExists {
			return wiki.TryWrong
		}
		return wiki.TryNeither
	})
	if wait > 0 {
		sv.showSpaces(w, r, http.StatusTooManyRequests, "", waitMessage(wait), nil)
		return
	}
	if err != nil {
		sv.spaceAnswer(w, r, err, nil)
		return
	}
	http.Redirect(w, r, wiki.GroupHomeURL(name)+"?made", http.StatusSeeOther)
}

// spaceMembersRoute: POST /spaces/{space}/members: the space's member list
// (SpaceMembersOp), asked first where it takes the space from anyone or
// shows it to anyone new; confirmed is the yes to the change the question
// was about, from the list it had then (SpaceMembersYes).
func (sv *Server) spaceMembersRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	name, text := r.PathValue("space"), r.PostFormValue("members")
	if !sv.wk.ManagesSpace(userOf(r), name) {
		sv.spaceAnswer(w, r, sv.wk.SpaceMembersOp(userOf(r), name, nil, ""), nil)
		return
	}
	entries, err := wiki.ParseSpaceEntries(sv.wk.Settings(), text)
	if err == nil {
		err = sv.wk.SpaceMembersOp(userOf(r), name, entries, r.PostFormValue("confirmed"))
	}
	if err != nil {
		sv.spaceAnswer(w, r, err, func(ask string) *spaceAsk {
			return &spaceAsk{Text: ask, Action: "/spaces/" + url.PathEscape(name) + "/members",
				Fields: map[string]string{"members": text, "confirmed": sv.wk.SpaceMembersYes(name, entries)}}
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
	if err := sv.wk.SpaceTitleOp(userOf(r), name, r.PostFormValue("title")); err != nil {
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
	if err := sv.wk.SpaceListedOp(userOf(r), name, r.PostFormValue("listed") == "yes"); err != nil {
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
	if err := sv.wk.SpaceArchiveOp(userOf(r), name, archived); err != nil {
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
	if rq.Sharing || sv.wk.AskToJoin(rq.Who(), name) != nil {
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
	if err := sv.wk.LeaveSpaceOp(userOf(r), r.PathValue("space")); err != nil {
		sv.spaceAnswer(w, r, err, nil)
		return
	}
	http.Redirect(w, r, "/spaces?done=left", http.StatusSeeOther)
}

// spaceEndRoute: POST /spaces/{space}/end: the space ends, its pages
// deleted or moved as the form says (EndSpaceOp), asked first; confirmed
// is what the question was about. Holds PagesMu (writesPages).
func (sv *Server) spaceEndRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	name, pages, to, folder := r.PathValue("space"), r.PostFormValue("pages"), r.PostFormValue("to"), r.PostFormValue("folder")
	_, err := sv.wk.EndSpaceOp(userOf(r), name, pages, to, folder, r.PostFormValue("confirmed"))
	if _, err = wiki.Partly(err); wiki.WrittenAnyway(err) {
		err = nil // done, but not all of it committed: it shows in Uncommitted
	}
	if err != nil {
		sv.spaceAnswer(w, r, err, func(ask string) *spaceAsk {
			return &spaceAsk{Text: ask, Action: "/spaces/" + url.PathEscape(name) + "/end", Fields: map[string]string{"pages": pages, "to": to,
				"folder": folder, "confirmed": sv.wk.EndSpaceYes(userOf(r), name, pages, to, folder)}}
		})
		return
	}
	http.Redirect(w, r, "/spaces?done=ended", http.StatusSeeOther)
}

// spaceRestoreRoute: POST /spaces/{space}/restore: the ended space comes
// back (RestoreSpaceOp), asked first with who will see it again;
// confirmed is the yes to that question (RestoreSpaceYes).
func (sv *Server) spaceRestoreRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	name := r.PathValue("space")
	if err := sv.wk.RestoreSpaceOp(userOf(r), name, r.PostFormValue("confirmed")); err != nil {
		sv.spaceAnswer(w, r, err, func(ask string) *spaceAsk {
			return &spaceAsk{Text: ask, Action: "/spaces/" + url.PathEscape(name) + "/restore",
				Fields: map[string]string{"confirmed": sv.wk.RestoreSpaceYes(name)}}
		})
		return
	}
	http.Redirect(w, r, "/spaces?done=restored&space="+url.QueryEscape(name), http.StatusSeeOther)
}
