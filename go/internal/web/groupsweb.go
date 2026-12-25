// The Groups page (/groups, docs/spec/users.md, Groups): the groups a
// user is in or owns, each with the spaces naming it that the user is in,
// and an admin's every group and the folders in spaces/ no one sees; the
// forms that make a group, set its people, its owners, its name and what
// it includes, leave it and end it, each a route that asks an operation of
// groups.go and says what it did or why it refused. A group is people: it
// has no folder or pages to link to.

package web

import (
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/spaces"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
)

func (sv *Server) groupsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /groups", sv.groupsRoute)
	mux.HandleFunc("POST /groups", sv.newGroupRoute)
	mux.HandleFunc("POST /groups/includes", sv.adminOnly(sv.groupIncludesRoute))
	mux.HandleFunc("POST /groups/{group}/people", sv.groupPeopleRoute)
	mux.HandleFunc("POST /groups/{group}/rename", sv.groupRenameRoute)
	mux.HandleFunc("POST /groups/{group}/leave", sv.groupLeaveRoute)
	mux.HandleFunc("POST /groups/{group}/remove", sv.groupRemoveRoute)
}

// namedMost: up to how many people a group is said by their names; a
// larger one by their number ("14 people").
const namedMost = 8

// groupsView: /groups (groups.html): the groups the user is in or owns, and
// for an admin every other group too.
type groupsView struct {
	view
	BreadcrumbHTML template.HTML
	Groups         []groupLink
	Others         []groupLink // an admin's: the groups they are in nor own
	Admin          bool        // the fields only an admin has: what a group includes, a group of groups
	MayMake        bool        // the user may write: the form that makes a group
	People         []string    // the wiki's users, for the fields to choose from
	AllGroups      []string    // every group there is, for an admin's fields to choose from
	Stray          []string    // an admin's: folders in spaces/ that no one sees
	Done, Error    string      // what the last change did, or why it was refused
	// What the form that makes a group held when it was refused.
	NewName, NewPeople     string
	NewOfName, NewIncludes string // the group of groups' form's
	NewOpen                bool   // one of the two was refused: New group is open, and says why
}

// groupLink: a group as /groups lists it: who is in it and by which way (up
// to namedMost by name: those it is named on, Direct, then each group it
// includes with its people, Via; a larger one by Count, with how many it is
// named on), the groups it is made of, the spaces naming it that the user
// is in, its owners, and for who manages it the fields' values.
type groupLink struct {
	Name     string
	Direct   []string
	Via      []groupVia
	Count    int  // everyone in it, by whatever way
	Named    int  // of them, those it is named on
	Counted  bool // too many to name: Count says it
	Includes []string
	// Spaces: the titles of the spaces whose member list names it, those
	// the user is in alone (GroupSpacesSeen): no space is named to anyone
	// outside it.
	Spaces  []string
	Owns    bool // the user is an owner
	Owners  []string
	Manages bool
	Leaves  bool // they may take themselves out (MayLeave)
	// Remove…, for who manages it: why it can't be removed yet ("": it can:
	// a group includes it and the user is no admin).
	KeptBy string
	// The fields: who is in it by name (not by way of a group it includes),
	// its owners, and (an admin's) the groups it includes.
	PeopleText, OwnersText, IncludesText string
}

// groupVia: a group another includes, and who is in it now.
type groupVia struct {
	Name    string
	Members []string
}

// groupsRoute: GET /groups: the groups the signed-in user is in, and those
// they own, each with who is in it; for who manages one the fields that set
// its people, its owners and its name, and for who may write the form that
// makes one. 404 to who is no user (a visitor, no name).
func (sv *Server) groupsRoute(w http.ResponseWriter, r *http.Request) {
	if u := sv.wk.Store.Settings().Users[userOf(r).Name]; u == nil || u.Disabled {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	done := sv.groupsDone(userOf(r), q.Get("done"), q.Get("group"), q.Get("left"))
	if g := q.Get("group"); q.Get("done") == "left" && place.GroupNameRE.MatchString(g) && !sv.wk.Store.Settings().MemberOf(userOf(r).Name, g) {
		done = "You are no longer in " + g + ", nor in the spaces you were in only by it. Its owners can put you back."
	}
	if q.Get("done") == "removed" {
		done = sv.groupRemoved(q.Get("group"))
	}
	sv.showGroups(w, r, http.StatusOK, done, "", "", "")
}

// groupsDone: what the change before did, from a fixed set and names that
// are a group's and users' (a link can't make the page say anything else),
// and only to who the Groups page shows the group's people anyway: who is
// in it, its owners and an admin. To anyone else the link says nothing,
// not even that there is such a group.
func (sv *Server) groupsDone(user asker.Asker, done, group, left string) string {
	s := sv.wk.Store.Settings()
	if !s.IsAdmin(user.Name) && !s.OwnerOf(user.Name, group) && !s.MemberOf(user.Name, group) {
		return ""
	}
	// A group an admin made of no groups any more may be gone: that is said.
	if !place.GroupNameRE.MatchString(group) || (done != "includes" && !slices.Contains(access.KnownGroups(s), group)) {
		return ""
	}
	switch done {
	case "made":
		return "Made the group " + group + ". A space whose member list names @" + group + " is its people's: no list names it yet."
	case "renamed":
		return "The group is called " + group + " now. Every space's member list that named it names @" + group + ", so its people are where they were."
	case "renamed-lost":
		return "The group is called " + group + " now, but some spaces' member lists that name a group of its old name too had @" + group + " taken off, as Zonewiki couldn't tell which group was meant there. Have it put back where it is missing."
	case "people", "includes":
		out := spaces.GroupLine(s, group) + "."
		var gone []string
		for _, n := range strings.Split(left, ",") {
			if s.Users[n] != nil && !s.MemberOf(n, group) {
				gone = append(gone, n)
			}
		}
		if len(gone) > 0 {
			out += " No longer in it: " + strings.Join(gone, ", ") + ". What is for @" + group + " they no longer see."
		}
		return out
	}
	return ""
}

// showGroups renders /groups, with what was done or refused.
func (sv *Server) showGroups(w http.ResponseWriter, r *http.Request, status int, done, refused, newName, newPeople string) {
	s, user := sv.wk.Store.Settings(), userOf(r)
	rq := sv.newReq(r)
	admin := s.IsAdmin(user.Name) && !user.ReadOnly && !sv.wk.Access.IsViewer(s, user.Name)
	v := &groupsView{BreadcrumbHTML: sv.breadcrumb(rq, []access.Crumb{{Label: "Groups", Href: ""}}, "/groups", true, "Groups", ""),
		MayMake: sv.wk.Access.MayMakeGroup(s, user), Admin: admin, Done: done, Error: refused, NewName: newName, NewPeople: newPeople}
	v.openNew(r)
	mine := slices.Clone(s.GroupsOf(user.Name))
	for _, g := range tasksyntax.SortedKeys(s.Owners) {
		if s.OwnerOf(user.Name, g) && !slices.Contains(mine, g) {
			mine = append(mine, g)
		}
	}
	slices.Sort(mine)
	v.Groups = sv.groupLinks(s, user, mine)
	if admin {
		var others []string
		for _, g := range access.KnownGroups(s) {
			if !slices.Contains(mine, g) {
				others = append(others, g)
			}
		}
		v.Others = sv.groupLinks(s, user, others)
		v.AllGroups = access.KnownGroups(s)
		v.Stray = sv.adminsFolders(user, "the Groups page", sv.wk.Access.StraySpaces)
	}
	if v.MayMake {
		for _, name := range tasksyntax.SortedKeys(s.Users) {
			if u := s.Users[name]; !u.Disabled {
				v.People = append(v.People, name)
			}
		}
	}
	sv.page(w, rq, status, "groups.html", "Groups", shell{settings: "groups"}, v)
}

// openNew: New group is open where r was refused making a group, or a group
// of groups, whose fields the page then has as they were sent.
func (v *groupsView) openNew(r *http.Request) {
	ofGroups := r.URL.Path == "/groups/includes" && r.PostFormValue("new") == "1"
	if ofGroups {
		v.NewOfName, v.NewIncludes = r.PostFormValue("group"), r.PostFormValue("includes")
	}
	v.NewOpen = v.Error != "" && (v.MayMake || v.Admin) && (ofGroups || r.Method == http.MethodPost && r.URL.Path == "/groups")
}

// adminsFolders: the folders list gives, as page shows them to an admin
// alone: none where user is none in the settings they are listed under
// (ForAdmin). One that can't be listed is logged.
func (sv *Server) adminsFolders(user asker.Asker, page string, list func() ([]string, error)) []string {
	var folders []string
	if !sv.wk.Spaces.ForAdmin(user, func() {
		var err error
		folders, err = list()
		logUnlisted(page, err)
	}) {
		return nil
	}
	return folders
}

// groupLinks: the groups named, as /groups lists them for user.
func (sv *Server) groupLinks(s *wiki.Settings, user asker.Asker, groups []string) []groupLink {
	var out []groupLink
	user.Under = s // the spaces naming a group too, of the set its people are
	for _, g := range groups {
		who := s.GroupMembers(g)
		link := groupLink{Name: g, Count: len(who), Includes: s.Includes[g], Owners: s.Owners[g], Spaces: sv.wk.Spaces.GroupSpacesSeen(user, g),
			Owns: s.OwnerOf(user.Name, g), Manages: sv.wk.Access.ManagesGroup(s, user.Name, g), Leaves: sv.wk.Access.MayLeave(s, user, g)}
		for _, name := range who {
			if slices.Contains(s.Users[name].Groups, g) {
				link.Direct = append(link.Direct, name)
			}
		}
		link.Named = len(link.Direct)
		if len(who) <= namedMost {
			for _, in := range s.Includes[g] {
				link.Via = append(link.Via, groupVia{in, s.GroupMembers(in)})
			}
		} else {
			link.Direct, link.Counted = nil, true
		}
		if link.Manages {
			if err := sv.wk.Access.GroupKept(s, user, g); err != nil {
				link.KeptBy = err.Error()
			}
			link.PeopleText, link.OwnersText = strings.Join(s.DirectMembers(g), ", "), strings.Join(s.Owners[g], ", ")
			link.IncludesText = strings.Join(s.Includes[g], ", ")
		}
		out = append(out, link)
	}
	return out
}

// refuseGroups: the change wasn't made; /groups again, saying why (a
// refusal's own status, 409 for anything else).
func (sv *Server) refuseGroups(w http.ResponseWriter, r *http.Request, err error, newName, newPeople string) {
	status := http.StatusConflict
	if ref, ok := refusal.RefusalOf(err); ok {
		if ref.Kind == refusal.RefusedNotFound {
			http.NotFound(w, r)
			return
		}
		status = refusalStatus(ref.Kind)
	}
	sv.showGroups(w, r, status, "", sv.withoutDataPath(err), newName, newPeople)
}

// groupRemoveRoute: POST /groups/{group}/remove: the group ends, and its
// entries leave every space's member list (RemoveGroupOp).
func (sv *Server) groupRemoveRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	group := r.PathValue("group")
	if err := sv.wk.Spaces.RemoveGroupOp(userOf(r), group); err != nil {
		sv.refuseGroups(w, r, err, "", "")
		return
	}
	http.Redirect(w, r, "/groups?done=removed&group="+url.QueryEscape(group), http.StatusSeeOther)
}

// groupRemoved: what a removal did, of a name that is a group's (a link
// can't make the page say anything else): "" unless the group is gone.
func (sv *Server) groupRemoved(group string) string {
	if !place.GroupNameRE.MatchString(group) || slices.Contains(access.KnownGroups(sv.wk.Store.Settings()), group) {
		return ""
	}
	return "Removed the group " + group + ". No space's member list names it any more."
}

// noGroupsHere: the request is by no user who can use the wiki (a
// visitor, no name): answered 404, as GET /groups is.
func (sv *Server) noGroupsHere(w http.ResponseWriter, r *http.Request) bool {
	if u := sv.wk.Store.Settings().Users[userOf(r).Name]; u == nil || u.Disabled {
		http.NotFound(w, r)
		return true
	}
	return false
}

// newGroupRoute: POST /groups: a new group, name and people (MakeGroupOp),
// and then /groups again, saying it was made: a group has no home.
func (sv *Server) newGroupRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) || !formRead(w, r) {
		return
	}
	name, err := sv.wk.Spaces.MakeGroupOp(userOf(r), r.PostFormValue("name"), r.PostFormValue("people"))
	if err != nil {
		sv.refuseGroups(w, r, err, r.PostFormValue("name"), r.PostFormValue("people"))
		return
	}
	http.Redirect(w, r, "/groups?done=made&group="+url.QueryEscape(name), http.StatusSeeOther)
}

// groupPeopleRoute: POST /groups/{group}/people: who is in the group by
// name, and its owners (GroupPeopleOp).
func (sv *Server) groupPeopleRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) || !formRead(w, r, "people", "owners") {
		return
	}
	group := r.PathValue("group")
	left, err := sv.wk.Spaces.GroupPeopleOp(userOf(r), group, r.PostFormValue("people"), r.PostFormValue("owners"))
	if err != nil {
		sv.refuseGroups(w, r, err, "", "")
		return
	}
	http.Redirect(w, r, "/groups?done=people&group="+url.QueryEscape(group)+"&left="+url.QueryEscape(strings.Join(left, ",")),
		http.StatusSeeOther)
}

// groupLeaveRoute: POST /groups/{group}/leave: whoever asks is no longer
// in the group (LeaveGroupOp).
func (sv *Server) groupLeaveRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	group := r.PathValue("group")
	if err := sv.wk.Spaces.LeaveGroupOp(userOf(r), group); err != nil {
		sv.refuseGroups(w, r, err, "", "")
		return
	}
	http.Redirect(w, r, "/groups?done=left&group="+url.QueryEscape(group), http.StatusSeeOther)
}

// groupIncludesRoute: POST /groups/includes, an admin's: the groups the
// group `group` is made of from now, as the field names them (dev, design;
// empty: none, the group is its name on users again), each a group there
// is. `group` may be a new name: a group made of groups. Who is in one of
// them is in it (Groups in docs/spec/users.md). The answer says who is in
// it now, and who no longer is.
func (sv *Server) groupIncludesRoute(w http.ResponseWriter, r *http.Request) {
	group, err := access.OneGroupName(r.PostFormValue("group"))
	if !sv.wk.Access.AdminWrites(userOf(r)) { // the body is read
		http.NotFound(w, r)
		return
	}
	if !formRead(w, r, "includes") {
		return
	}
	if err != nil {
		sv.refuseGroups(w, r, err, "", "")
		return
	}
	before := sv.wk.Store.Settings()
	known := slices.Contains(access.KnownGroups(before), group)
	// new: the form that makes a group of groups. It makes one, and never
	// changes what a group there is includes (Manage… does).
	if r.PostFormValue("new") == "1" && known {
		sv.refuseGroups(w, r, refusal.RefuseAs(refusal.RefusedExists, wiki.MsgGroupExists, group), "", "")
		return
	}
	// A group that isn't there is made, by either form (Manage… of one that
	// went meanwhile too), and takes no name something goes by, as no new
	// group does.
	if !known && access.GroupNameTaken(before, group) {
		sv.refuseGroups(w, r, refusal.RefuseSaid(refusal.RefusedExists, access.GroupTakenMsg(group)), "", "")
		return
	}
	includes, err := access.GroupsNamed(r.PostFormValue("includes"), access.KnownGroups(before))
	if err != nil {
		sv.refuseGroups(w, r, err, "", "")
		return
	}
	if !sv.adminMade(w, r, func(w http.ResponseWriter, r *http.Request, err error) { sv.refuseGroups(w, r, err, "", "") }, sv.wk.Spaces.ChangeGroupsAsAdmin(userOf(r), func(f *settingsfile.File) error {
		spaces.SetIncludes(f, group, includes)
		return nil
	})) {
		return
	}
	// Who left it, by name.
	http.Redirect(w, r, "/groups?done=includes&group="+url.QueryEscape(group)+
		"&left="+url.QueryEscape(strings.Join(spaces.LeftGroup(before, sv.wk.Store.Settings(), group), ",")), http.StatusSeeOther)
}

// groupRenameRoute: POST /groups/{group}/rename: the group's new name
// (RenameGroupOp); one that is made but lost some lists is answered as made
// (spaces.ErrRenamedLost), the page after it saying so.
func (sv *Server) groupRenameRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	name, err := sv.wk.Spaces.RenameGroupOp(userOf(r), r.PathValue("group"), r.PostFormValue("name"))
	done := "renamed"
	if errors.Is(err, spaces.ErrRenamedLost) {
		done, err = "renamed-lost", nil
	}
	if err != nil {
		sv.refuseGroups(w, r, err, "", "")
		return
	}
	http.Redirect(w, r, "/groups?done="+done+"&group="+url.QueryEscape(name), http.StatusSeeOther)
}
