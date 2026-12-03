// The Groups page (/groups, docs/spec/users.md, Groups): the groups a
// user is in or owns, and an admin's every group and the folders in
// spaces/ no one sees; the forms that make a group, set its people, its
// owners, its name and what it includes, leave it and end it, each a
// route that asks an operation of groups.go and says what it did or why
// it refused.

package web

import (
	"html/template"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/asker"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/wiki"
)

func (sv *Server) groupsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /groups", sv.groupsRoute)
	mux.HandleFunc("POST /groups", sv.newGroupRoute)
	mux.HandleFunc("POST /groups/includes", sv.adminOnly(sv.groupIncludesRoute))
	mux.HandleFunc("POST /groups/{group}/people", sv.groupPeopleRoute)
	mux.HandleFunc("POST /groups/{group}/rename", sv.writesPages(sv.groupRenameRoute))
	mux.HandleFunc("POST /groups/{group}/leave", sv.groupLeaveRoute)
	mux.HandleFunc("POST /groups/{group}/remove", sv.writesPages(sv.groupRemoveRoute))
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
	NewName, NewPeople string
}

// groupLink: a group as /groups lists it: who is in it and by which way (up
// to namedMost by name: those it is named on, Direct, then each group it
// includes with its people, Via; a larger one by Count, with how many it is
// named on), the groups it is made of, how many pages its folder holds, its
// owners, and for who manages it the fields' values.
type groupLink struct {
	Name     string
	Direct   []string
	Via      []groupVia
	Count    int  // everyone in it, by whatever way
	Named    int  // of them, those it is named on
	Counted  bool // too many to name: Count says it
	Includes []string
	Pages    int
	Folder   bool // spaces/<name>/ is there (said to an admin who isn't in it)
	Member   bool // the user is in it (an owner may be none: no way to its pages then)
	Owners   []string
	Manages  bool
	Leaves   bool // they may take themselves out (MayLeave)
	// Remove…, for who manages it: why it can't be removed yet ("": it can:
	// a list is for it, or a group includes it and the user is no admin).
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
// makes one. 404 without users (and for a visitor, who is no user).
func (sv *Server) groupsRoute(w http.ResponseWriter, r *http.Request) {
	if u := sv.wk.LatestSettings().Users[userOf(r).Name]; u == nil || u.Disabled {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	done := sv.groupsDone(userOf(r), q.Get("done"), q.Get("group"), q.Get("left"))
	if g := q.Get("group"); q.Get("done") == "left" && wiki.GroupNameRE.MatchString(g) && !sv.wk.LatestSettings().MemberOf(userOf(r).Name, g) {
		done = "You are no longer in " + g + ": what is for @" + g + " you no longer see. Its owners can put you back."
	}
	if q.Get("done") == "removed" {
		done = sv.groupRemoved(q.Get("group"), q.Get("folder"), q.Get("pages"))
	}
	sv.showGroups(w, r, http.StatusOK, done, "", "", "")
}

// groupsDone: what the change before did, from a fixed set and names that
// are a group's and users' (a link can't make the page say anything else),
// and only to who the Groups page shows the group's people anyway: who is
// in it, its owners and an admin. To anyone else the link says nothing,
// not even that there is such a group.
func (sv *Server) groupsDone(user asker.Asker, done, group, left string) string {
	s := sv.wk.LatestSettings()
	if !s.IsAdmin(user.Name) && !s.OwnerOf(user.Name, group) && !s.MemberOf(user.Name, group) {
		return ""
	}
	// A group an admin made of no groups any more may be gone: that is said.
	if !wiki.GroupNameRE.MatchString(group) || (done != "includes" && !slices.Contains(wiki.KnownGroups(s), group)) {
		return ""
	}
	switch done {
	case "made":
		return "Made the group " + group + ": only its people see its pages and the task lists that are for it. New list beside it starts a list for it, and a link on its home a page."
	case "renamed":
		return "The group is called " + group + " now. Its people see its pages and its lists as before: what was for it is for @" + group + " (its folder is " + wiki.GroupFolder(group) + "/)."
	case "people", "includes":
		out := wiki.GroupLine(s, group) + "."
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
	s, user := sv.wk.LatestSettings(), userOf(r)
	rq := sv.newReq(r)
	admin := s.IsAdmin(user.Name) && !user.ReadOnly && !s.IsViewer(sv.wk, user.Name)
	v := &groupsView{BreadcrumbHTML: sv.breadcrumb(rq, []wiki.Crumb{{Label: "Groups", Href: ""}}, "/groups", true, "Groups", ""),
		MayMake: sv.wk.MayMakeGroup(s, user), Admin: admin, Done: done, Error: refused, NewName: newName, NewPeople: newPeople}
	mine := slices.Clone(s.GroupsOf(user.Name))
	for _, g := range wiki.SortedKeys(s.Owners) {
		if s.OwnerOf(user.Name, g) && !slices.Contains(mine, g) {
			mine = append(mine, g)
		}
	}
	slices.Sort(mine)
	v.Groups = sv.groupLinks(rq, s, user, mine)
	if admin {
		var others []string
		for _, g := range wiki.KnownGroups(s) {
			if !slices.Contains(mine, g) {
				others = append(others, g)
			}
		}
		v.Others = sv.groupLinks(rq, s, user, others)
		v.AllGroups = wiki.KnownGroups(s)
		v.Stray = sv.wk.StraySpaces()
	}
	if v.MayMake {
		for _, name := range wiki.SortedKeys(s.Users) {
			if u := s.Users[name]; !u.Disabled {
				v.People = append(v.People, name)
			}
		}
	}
	sv.page(w, rq, status, "groups.html", "Groups", shell{settings: "groups"}, v)
}

// groupLinks: the groups named, as /groups lists them for user.
func (sv *Server) groupLinks(rq *wiki.Req, s *wiki.Settings, user asker.Asker, groups []string) []groupLink {
	var out []groupLink
	for _, g := range groups {
		who := s.GroupMembers(g)
		link := groupLink{Name: g, Count: len(who), Includes: s.Includes[g], Owners: s.Owners[g],
			Folder: wiki.IsDir(filepath.Join(sv.wk.Cfg.Data, wiki.GroupFolder(g))),
			Member: s.MemberOf(user.Name, g), Manages: s.ManagesGroup(sv.wk, user.Name, g), Leaves: sv.wk.MayLeave(s, user, g)}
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
		if link.Member {
			link.Pages = len(sv.wk.PagesIn(rq, wiki.GroupFolder(g)))
		}
		if link.Manages {
			if err := sv.wk.GroupKept(s, user, g); err != nil {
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
	if ref, ok := wiki.RefusalOf(err); ok {
		if ref.Kind == wiki.RefusedNotFound {
			http.NotFound(w, r)
			return
		}
		status = refusalStatus(ref.Kind)
	}
	sv.showGroups(w, r, status, "", err.Error(), newName, newPeople)
}

// groupRemoveRoute: POST /groups/{group}/remove: the group ends, and its
// pages go to the wiki (pages=move, folder) or are deleted (pages=delete)
// (RemoveGroupOp).
func (sv *Server) groupRemoveRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	group := r.PathValue("group")
	folder, err := sv.wk.RemoveGroupOp(userOf(r), group, r.PostFormValue("pages"), r.PostFormValue("folder"))
	pages := ""
	if folder == "" && r.PostFormValue("pages") == wiki.PagesDelete {
		pages = wiki.PagesDelete
	}
	if err != nil && wiki.WrittenAnyway(err) {
		// Removed, but not all of it is committed: the page says both.
		sv.showGroups(w, r, http.StatusInternalServerError, sv.groupRemoved(group, folder, pages), err.Error(), "", "")
		return
	}
	if err != nil {
		sv.refuseGroups(w, r, err, "", "")
		return
	}
	http.Redirect(w, r, "/groups?done=removed&group="+url.QueryEscape(group)+"&folder="+url.QueryEscape(folder)+"&pages="+pages, http.StatusSeeOther)
}

// groupRemoved: what a removal did, from names that are a group's and a
// folder's (a link can't make the page say anything else): "" unless the
// group is gone, and the folder named is one of the wiki's.
func (sv *Server) groupRemoved(group, folder, pages string) string {
	if !wiki.GroupNameRE.MatchString(group) || slices.Contains(wiki.KnownGroups(sv.wk.LatestSettings()), group) {
		return ""
	}
	switch {
	case folder != "" && folder == mdtext.ToSlug(folder) && sv.wk.PlaceOf(folder+"/page").Shared() && wiki.IsDir(filepath.Join(sv.wk.Cfg.Data, filepath.FromSlash(folder))):
		return "Removed the group " + group + ": its pages are in " + folder + "/ now, for everyone who uses the wiki."
	case pages == wiki.PagesDelete:
		return "Removed the group " + group + ", and deleted its pages (they are in git still, on the host)."
	}
	return "Removed the group " + group + "."
}

// noGroupsHere: the request is by no user who can use the wiki (a wiki
// without users has no groups): answered 404, as GET /groups is.
func (sv *Server) noGroupsHere(w http.ResponseWriter, r *http.Request) bool {
	if u := sv.wk.LatestSettings().Users[userOf(r).Name]; u == nil || u.Disabled {
		http.NotFound(w, r)
		return true
	}
	return false
}

// newGroupRoute: POST /groups: a new group, name and people (MakeGroupOp),
// and then its home, where its first page and list are started (groupRoute,
// which makes the home; ?made says the group was just made).
func (sv *Server) newGroupRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	name, err := sv.wk.MakeGroupOp(userOf(r), r.PostFormValue("name"), r.PostFormValue("people"))
	if err != nil {
		sv.refuseGroups(w, r, err, r.PostFormValue("name"), r.PostFormValue("people"))
		return
	}
	http.Redirect(w, r, wiki.GroupHomeURL(name)+"?made", http.StatusSeeOther)
}

// groupPeopleRoute: POST /groups/{group}/people: who is in the group by
// name, and its owners (GroupPeopleOp).
func (sv *Server) groupPeopleRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	group := r.PathValue("group")
	left, err := sv.wk.GroupPeopleOp(userOf(r), group, r.PostFormValue("people"), r.PostFormValue("owners"))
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
	if err := sv.wk.LeaveGroupOp(userOf(r), group); err != nil {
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
	group, err := wiki.OneGroupName(r.PostFormValue("group"))
	if err != nil {
		sv.refuseGroups(w, r, err, "", "")
		return
	}
	before := sv.wk.LatestSettings()
	known := slices.Contains(wiki.KnownGroups(before), group)
	// new: the form that makes a group of groups. It makes one, and never
	// changes what a group there is includes (Manage… does).
	if r.PostFormValue("new") == "1" && known {
		sv.refuseGroups(w, r, wiki.RefuseAs(wiki.RefusedExists, wiki.MsgGroupExists, group), "", "")
		return
	}
	// A group that isn't there is made, by either form (Manage… of one that
	// went meanwhile too), and takes no name something goes by, as no new
	// group does.
	if !known && sv.wk.GroupNameTaken(before, group, "") {
		sv.refuseGroups(w, r, wiki.RefuseSaid(wiki.RefusedExists, wiki.GroupTakenMsg(group)), "", "")
		return
	}
	includes, err := wiki.GroupsNamed(r.PostFormValue("includes"), wiki.KnownGroups(before))
	if err != nil {
		sv.refuseGroups(w, r, err, "", "")
		return
	}
	if err := sv.wk.ChangeSettings(userOf(r).Name, func(f *settingsfile.File) error {
		wiki.SetIncludes(f, group, includes)
		return nil
	}); err != nil {
		sv.refuseGroups(w, r, err, "", "")
		return
	}
	// Who left it, by name.
	http.Redirect(w, r, "/groups?done=includes&group="+url.QueryEscape(group)+
		"&left="+url.QueryEscape(strings.Join(wiki.LeftGroup(before, sv.wk.LatestSettings(), group), ",")), http.StatusSeeOther)
}

// groupRenameRoute: POST /groups/{group}/rename: the group's new name
// (RenameGroupOp).
func (sv *Server) groupRenameRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	name, err := sv.wk.RenameGroupOp(userOf(r), r.PathValue("group"), r.PostFormValue("name"))
	if err != nil && name != "" {
		// Renamed, but not all of it is committed: the page says both.
		sv.showGroups(w, r, http.StatusInternalServerError, sv.groupsDone(userOf(r), "renamed", name, ""), err.Error(), "", "")
		return
	}
	if err != nil {
		sv.refuseGroups(w, r, err, "", "")
		return
	}
	http.Redirect(w, r, "/groups?done=renamed&group="+url.QueryEscape(name), http.StatusSeeOther)
}
