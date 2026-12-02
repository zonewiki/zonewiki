// The Groups page (/groups, docs/spec/users.md, Groups): the groups a
// user is in or owns, and an admin's every group and the folders in
// groups/ no one sees; the forms that make a group, set its people, its
// owners, its name and what it includes, leave it and end it, each a
// route that asks an operation of groups.go and says what it did or why
// it refused.
package main

import (
	"html/template"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/settingsfile"
)

func (sv *server) groupsRoutes(mux *http.ServeMux) {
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
	Stray          []string    // an admin's: folders in groups/ that no one sees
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
	Folder   bool // groups/<name>/ is there (said to an admin who isn't in it)
	Member   bool // the user is in it (an owner may be none: no way to its pages then)
	Owners   []string
	Manages  bool
	Leaves   bool // they may take themselves out (mayLeave)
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
func (sv *server) groupsRoute(w http.ResponseWriter, r *http.Request) {
	if u := sv.wk.latestSettings().Users[userOf(r).Name]; u == nil || u.Disabled {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	done := sv.groupsDone(userOf(r), q.Get("done"), q.Get("group"), q.Get("left"))
	if g := q.Get("group"); q.Get("done") == "left" && groupNameRE.MatchString(g) && !sv.wk.latestSettings().memberOf(userOf(r).Name, g) {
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
func (sv *server) groupsDone(user asker, done, group, left string) string {
	s := sv.wk.latestSettings()
	if !s.isAdmin(user.Name) && !s.ownerOf(user.Name, group) && !s.memberOf(user.Name, group) {
		return ""
	}
	// A group an admin made of no groups any more may be gone: that is said.
	if !groupNameRE.MatchString(group) || (done != "includes" && !slices.Contains(knownGroups(s), group)) {
		return ""
	}
	switch done {
	case "made":
		return "Made the group " + group + ": only its people see its pages and the task lists that are for it. New list beside it starts a list for it, and a link on its home a page."
	case "renamed":
		return "The group is called " + group + " now. Its people see its pages and its lists as before: what was for it is for @" + group + " (its folder is " + groupFolder(group) + "/)."
	case "people", "includes":
		out := groupLine(s, group) + "."
		var gone []string
		for _, n := range strings.Split(left, ",") {
			if s.Users[n] != nil && !s.memberOf(n, group) {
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
func (sv *server) showGroups(w http.ResponseWriter, r *http.Request, status int, done, refused, newName, newPeople string) {
	s, user := sv.wk.latestSettings(), userOf(r)
	rq := sv.newReq(r)
	admin := s.isAdmin(user.Name) && !user.ReadOnly && !s.isViewer(sv.wk, user.Name)
	v := &groupsView{BreadcrumbHTML: sv.breadcrumb(rq, []crumb{{"Groups", ""}}, "/groups", true, "Groups", ""),
		MayMake: sv.wk.mayMakeGroup(s, user), Admin: admin, Done: done, Error: refused, NewName: newName, NewPeople: newPeople}
	mine := slices.Clone(s.groupsOf(user.Name))
	for _, g := range sortedKeys(s.Owners) {
		if s.ownerOf(user.Name, g) && !slices.Contains(mine, g) {
			mine = append(mine, g)
		}
	}
	slices.Sort(mine)
	v.Groups = sv.groupLinks(rq, s, user, mine)
	if admin {
		var others []string
		for _, g := range knownGroups(s) {
			if !slices.Contains(mine, g) {
				others = append(others, g)
			}
		}
		v.Others = sv.groupLinks(rq, s, user, others)
		v.AllGroups = knownGroups(s)
		v.Stray = sv.wk.strayGroups()
	}
	if v.MayMake {
		for _, name := range sortedKeys(s.Users) {
			if u := s.Users[name]; !u.Disabled {
				v.People = append(v.People, name)
			}
		}
	}
	sv.page(w, rq, status, "groups.html", "Groups", shell{settings: "groups"}, v)
}

// groupLinks: the groups named, as /groups lists them for user.
func (sv *server) groupLinks(rq *Req, s *Settings, user asker, groups []string) []groupLink {
	var out []groupLink
	for _, g := range groups {
		who := s.groupMembers(g)
		link := groupLink{Name: g, Count: len(who), Includes: s.Includes[g], Owners: s.Owners[g],
			Folder: isDir(filepath.Join(sv.wk.cfg.Data, groupFolder(g))),
			Member: s.memberOf(user.Name, g), Manages: s.managesGroup(sv.wk, user.Name, g), Leaves: sv.wk.mayLeave(s, user, g)}
		for _, name := range who {
			if slices.Contains(s.Users[name].Groups, g) {
				link.Direct = append(link.Direct, name)
			}
		}
		link.Named = len(link.Direct)
		if len(who) <= namedMost {
			for _, in := range s.Includes[g] {
				link.Via = append(link.Via, groupVia{in, s.groupMembers(in)})
			}
		} else {
			link.Direct, link.Counted = nil, true
		}
		if link.Member {
			link.Pages = len(sv.wk.pagesIn(rq, groupFolder(g)))
		}
		if link.Manages {
			if err := sv.wk.groupKept(s, user, g); err != nil {
				link.KeptBy = err.Error()
			}
			link.PeopleText, link.OwnersText = strings.Join(s.directMembers(g), ", "), strings.Join(s.Owners[g], ", ")
			link.IncludesText = strings.Join(s.Includes[g], ", ")
		}
		out = append(out, link)
	}
	return out
}

// refuseGroups: the change wasn't made; /groups again, saying why (a
// refusal's own status, 409 for anything else).
func (sv *server) refuseGroups(w http.ResponseWriter, r *http.Request, err error, newName, newPeople string) {
	status := http.StatusConflict
	if ref, ok := refusalOf(err); ok {
		if ref.kind == refusedNotFound {
			http.NotFound(w, r)
			return
		}
		status = refusalStatus(ref.kind)
	}
	sv.showGroups(w, r, status, "", err.Error(), newName, newPeople)
}

// groupRemoveRoute: POST /groups/{group}/remove: the group ends, and its
// pages go to the wiki (pages=move, folder) or are deleted (pages=delete)
// (removeGroupOp).
func (sv *server) groupRemoveRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	group := r.PathValue("group")
	folder, err := sv.wk.removeGroupOp(userOf(r), group, r.PostFormValue("pages"), r.PostFormValue("folder"))
	pages := ""
	if folder == "" && r.PostFormValue("pages") == pagesDelete {
		pages = pagesDelete
	}
	if err != nil && writtenAnyway(err) {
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
func (sv *server) groupRemoved(group, folder, pages string) string {
	if !groupNameRE.MatchString(group) || slices.Contains(knownGroups(sv.wk.latestSettings()), group) {
		return ""
	}
	switch {
	case folder != "" && folder == mdtext.ToSlug(folder) && sv.wk.placeOf(folder+"/page").shared() && isDir(filepath.Join(sv.wk.cfg.Data, filepath.FromSlash(folder))):
		return "Removed the group " + group + ": its pages are in " + folder + "/ now, for everyone who uses the wiki."
	case pages == pagesDelete:
		return "Removed the group " + group + ", and deleted its pages (they are in git still, on the host)."
	}
	return "Removed the group " + group + "."
}

// noGroupsHere: the request is by no user who can use the wiki (a wiki
// without users has no groups): answered 404, as GET /groups is.
func (sv *server) noGroupsHere(w http.ResponseWriter, r *http.Request) bool {
	if u := sv.wk.latestSettings().Users[userOf(r).Name]; u == nil || u.Disabled {
		http.NotFound(w, r)
		return true
	}
	return false
}

// newGroupRoute: POST /groups: a new group, name and people (makeGroupOp),
// and then its home, where its first page and list are started (groupRoute,
// which makes the home; ?made says the group was just made).
func (sv *server) newGroupRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	name, err := sv.wk.makeGroupOp(userOf(r), r.PostFormValue("name"), r.PostFormValue("people"))
	if err != nil {
		sv.refuseGroups(w, r, err, r.PostFormValue("name"), r.PostFormValue("people"))
		return
	}
	http.Redirect(w, r, groupHomeURL(name)+"?made", http.StatusSeeOther)
}

// groupPeopleRoute: POST /groups/{group}/people: who is in the group by
// name, and its owners (groupPeopleOp).
func (sv *server) groupPeopleRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	group := r.PathValue("group")
	left, err := sv.wk.groupPeopleOp(userOf(r), group, r.PostFormValue("people"), r.PostFormValue("owners"))
	if err != nil {
		sv.refuseGroups(w, r, err, "", "")
		return
	}
	http.Redirect(w, r, "/groups?done=people&group="+url.QueryEscape(group)+"&left="+url.QueryEscape(strings.Join(left, ",")),
		http.StatusSeeOther)
}

// groupLeaveRoute: POST /groups/{group}/leave: whoever asks is no longer
// in the group (leaveGroupOp).
func (sv *server) groupLeaveRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	group := r.PathValue("group")
	if err := sv.wk.leaveGroupOp(userOf(r), group); err != nil {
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
func (sv *server) groupIncludesRoute(w http.ResponseWriter, r *http.Request) {
	group, err := oneGroupName(r.PostFormValue("group"))
	if err != nil {
		sv.refuseGroups(w, r, err, "", "")
		return
	}
	before := sv.wk.latestSettings()
	known := slices.Contains(knownGroups(before), group)
	// new: the form that makes a group of groups. It makes one, and never
	// changes what a group there is includes (Manage… does).
	if r.PostFormValue("new") == "1" && known {
		sv.refuseGroups(w, r, refuseAs(refusedExists, msgGroupExists, group), "", "")
		return
	}
	// A group that isn't there is made, by either form (Manage… of one that
	// went meanwhile too), and takes no name something goes by, as no new
	// group does.
	if !known && sv.wk.groupNameTaken(before, group, "") {
		sv.refuseGroups(w, r, refuseSaid(refusedExists, groupTakenMsg(group)), "", "")
		return
	}
	includes, err := groupsNamed(r.PostFormValue("includes"), knownGroups(before))
	if err != nil {
		sv.refuseGroups(w, r, err, "", "")
		return
	}
	if err := sv.wk.changeSettings(userOf(r).Name, func(f *settingsfile.File) error {
		setIncludes(f, group, includes)
		return nil
	}); err != nil {
		sv.refuseGroups(w, r, err, "", "")
		return
	}
	// Who left it, by name.
	http.Redirect(w, r, "/groups?done=includes&group="+url.QueryEscape(group)+
		"&left="+url.QueryEscape(strings.Join(leftGroup(before, sv.wk.latestSettings(), group), ",")), http.StatusSeeOther)
}

// groupRenameRoute: POST /groups/{group}/rename: the group's new name
// (renameGroupOp).
func (sv *server) groupRenameRoute(w http.ResponseWriter, r *http.Request) {
	if sv.noGroupsHere(w, r) {
		return
	}
	name, err := sv.wk.renameGroupOp(userOf(r), r.PathValue("group"), r.PostFormValue("name"))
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
