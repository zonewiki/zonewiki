// Groups in the browser (docs/spec/users.md, Groups): /groups lists the
// groups a user is in and lets whoever may write make one, of named people,
// without an admin: they are its owner (owners in its [group …] section),
// and its owners say who is in it and what it is called. An admin sees every
// group there and manages each, also what it includes (a group made of
// groups) and the folders in groups/ no one sees. Who is in a group
// is still said in one place, on the users (groups in their sections): an
// owner's change writes it there, for their group alone, as an admin's
// does for any. A rename takes the group's folder, the lists that are for
// it and the settings along (renameGroupOp). A group's name is never
// reused for another while a folder of it is there or has a history
// (groupNameTaken). What is done to the group's folder (moved with all
// that is in it, its pages moved to the wiki or deleted) is
// placefolders.go's, which this file calls and which uses nothing of it.
package main

import (
	"html/template"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/taskmodel"
)

func (wk *Wiki) groupsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /groups", wk.groupsRoute)
	mux.HandleFunc("POST /groups", wk.newGroupRoute)
	mux.HandleFunc("POST /groups/includes", wk.adminOnly(wk.groupIncludesRoute))
	mux.HandleFunc("POST /groups/{group}/people", wk.groupPeopleRoute)
	mux.HandleFunc("POST /groups/{group}/rename", wk.writesPages(wk.groupRenameRoute))
	mux.HandleFunc("POST /groups/{group}/leave", wk.groupLeaveRoute)
	mux.HandleFunc("POST /groups/{group}/remove", wk.writesPages(wk.groupRemoveRoute))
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
func (wk *Wiki) groupsRoute(w http.ResponseWriter, r *http.Request) {
	if u := wk.latestSettings().Users[userOf(r).Name]; u == nil || u.Disabled {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	done := wk.groupsDone(userOf(r), q.Get("done"), q.Get("group"), q.Get("left"))
	if g := q.Get("group"); q.Get("done") == "left" && groupNameRE.MatchString(g) && !wk.latestSettings().memberOf(userOf(r).Name, g) {
		done = "You are no longer in " + g + ": what is for @" + g + " you no longer see. Its owners can put you back."
	}
	if q.Get("done") == "removed" {
		done = wk.groupRemoved(q.Get("group"), q.Get("folder"), q.Get("pages"))
	}
	wk.showGroups(w, r, http.StatusOK, done, "", "", "")
}

// groupsDone: what the change before did, from a fixed set and names that
// are a group's and users' (a link can't make the page say anything else),
// and only to who the Groups page shows the group's people anyway: who is
// in it, its owners and an admin. To anyone else the link says nothing,
// not even that there is such a group.
func (wk *Wiki) groupsDone(user asker, done, group, left string) string {
	s := wk.latestSettings()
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
func (wk *Wiki) showGroups(w http.ResponseWriter, r *http.Request, status int, done, refused, newName, newPeople string) {
	s, user := wk.latestSettings(), userOf(r)
	rq := newReq(r)
	admin := s.isAdmin(user.Name) && !user.ReadOnly && !s.isViewer(wk, user.Name)
	v := &groupsView{BreadcrumbHTML: wk.breadcrumb(rq, []crumb{{"Groups", ""}}, "/groups", true, "Groups", ""),
		MayMake: wk.mayMakeGroup(s, user), Admin: admin, Done: done, Error: refused, NewName: newName, NewPeople: newPeople}
	mine := slices.Clone(s.groupsOf(user.Name))
	for _, g := range sortedKeys(s.Owners) {
		if s.ownerOf(user.Name, g) && !slices.Contains(mine, g) {
			mine = append(mine, g)
		}
	}
	slices.Sort(mine)
	v.Groups = wk.groupLinks(rq, s, user, mine)
	if admin {
		var others []string
		for _, g := range knownGroups(s) {
			if !slices.Contains(mine, g) {
				others = append(others, g)
			}
		}
		v.Others = wk.groupLinks(rq, s, user, others)
		v.AllGroups = knownGroups(s)
		v.Stray = wk.strayGroups()
	}
	if v.MayMake {
		for _, name := range sortedKeys(s.Users) {
			if u := s.Users[name]; !u.Disabled {
				v.People = append(v.People, name)
			}
		}
	}
	wk.page(w, rq, status, "groups.html", "Groups", shell{settings: "groups"}, v)
}

// groupLinks: the groups named, as /groups lists them for user.
func (wk *Wiki) groupLinks(rq *Req, s *Settings, user asker, groups []string) []groupLink {
	var out []groupLink
	for _, g := range groups {
		who := s.groupMembers(g)
		link := groupLink{Name: g, Count: len(who), Includes: s.Includes[g], Owners: s.Owners[g],
			Folder: isDir(filepath.Join(wk.cfg.Data, groupFolder(g))),
			Member: s.memberOf(user.Name, g), Manages: s.managesGroup(wk, user.Name, g), Leaves: wk.mayLeave(s, user, g)}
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
			link.Pages = len(wk.pagesIn(rq, groupFolder(g)))
		}
		if link.Manages {
			if err := wk.groupKept(s, user, g); err != nil {
				link.KeptBy = err.Error()
			}
			link.PeopleText, link.OwnersText = strings.Join(s.directMembers(g), ", "), strings.Join(s.Owners[g], ", ")
			link.IncludesText = strings.Join(s.Includes[g], ", ")
		}
		out = append(out, link)
	}
	return out
}

// knownGroups: every group there is: someone is in it, it has a section
// (what it includes, its owners, even with nobody in it), or a group is
// said to include it. What a field takes as a group's name is one of these
// (groupsNamed).
func knownGroups(s *Settings) []string {
	out := s.groups()
	more := sortedKeys(s.Owners)
	for _, in := range s.Includes {
		more = append(more, in...)
	}
	for _, g := range more {
		if !slices.Contains(out, g) {
			out = append(out, g)
		}
	}
	slices.Sort(out)
	return out
}

// strayGroupNames: the groups whose folder in groups/ no one sees, by the
// folder's name: an admin puts someone in one of them, and the folder is
// that group's again.
func (wk *Wiki) strayGroupNames() []string {
	var out []string
	for _, p := range wk.strayGroups() {
		if g := strings.ToLower(path.Base(p)); groupNameRE.MatchString(g) && isDir(filepath.Join(wk.cfg.Data, p)) {
			out = append(out, g)
		}
	}
	return out
}

// groupsNamed: the groups text names, each one of those given (a field
// takes only a group there is), or why not.
func groupsNamed(text string, known []string) ([]string, error) {
	named, bad := parseGroups(text)
	if bad != "" {
		return nil, refuseText(`"` + bad + `" isn't a group's name: ` + groupNameRule + ".")
	}
	for _, g := range named {
		if !slices.Contains(known, g) {
			return nil, refuseText(`There is no group called ` + g + `. A group is made on Groups first.`)
		}
	}
	return named, nil
}

// refuseGroups: the change wasn't made; /groups again, saying why (a
// refusal's own status, 409 for anything else).
func (wk *Wiki) refuseGroups(w http.ResponseWriter, r *http.Request, err error, newName, newPeople string) {
	status := http.StatusConflict
	if ref, ok := refusalOf(err); ok {
		if ref.kind == refusedNotFound {
			http.NotFound(w, r)
			return
		}
		status = ref.kind.status()
	}
	wk.showGroups(w, r, status, "", err.Error(), newName, newPeople)
}

// mayMakeGroup: user may make a group: a user who may write (no viewer,
// not disabled).
func (wk *Wiki) mayMakeGroup(s *Settings, user asker) bool {
	u := s.Users[user.Name]
	return u != nil && !u.Disabled && !user.ReadOnly && !s.isViewer(wk, user.Name)
}

// groupNameTaken: something goes by the group name already, so a new group
// (or one renamed) can't take it: a group there is (someone is in it, or it
// has a section), a name a group is said to include, a folder in groups/
// (whose pages would be the new group's: a group nobody is in keeps its
// folder), or a task list that is for it (which would be the new group's
// too). The names of the groups are no secret among a wiki's users (a
// list's Who it is for… completes from them), so saying "taken" tells
// nothing new.
//
// And what a group of that name left behind: its folder's history (a group
// renamed or ended: its pages' versions are still read at groups/<name>/…,
// by who is in a group of that name). A new group of the name would be
// shown it, so the name stays taken; but for the group that went by it
// (as: the group being renamed, whose was names it), which takes its own
// name back, and which alone does: a name in any group's was is taken for
// every other.
func (wk *Wiki) groupNameTaken(s *Settings, name, as string) bool {
	if wk.groupNameUsed(s, name) {
		return true
	}
	// A name another group went by is that group's to take back, with its
	// folder's history under it, whether the history holds a page yet or
	// not: else a group renamed before it had one would leave the name to
	// the next group, and take it back with that group's past once that one
	// moved on. And two that went by it (written so by hand) take it back
	// neither: its history is no one group's.
	for g, was := range s.Was {
		if g != as && slices.Contains(was, name) {
			return true
		}
	}
	if as != "" && slices.Contains(s.Was[as], name) {
		return false
	}
	return wk.folderHasHistory(groupFolder(name))
}

// groupNameUsed: something goes by the name now (groupNameTaken).
func (wk *Wiki) groupNameUsed(s *Settings, name string) bool {
	if s.isGroup(name) {
		return true
	}
	entries, _ := os.ReadDir(filepath.Join(wk.cfg.Data, groupsFolder()))
	for _, e := range entries {
		if strings.ToLower(e.Name()) == name {
			return true
		}
	}
	return false
}

// groupTakenMsg: what who asks for a name that is taken is told.
func groupTakenMsg(name string) string {
	return "The name " + name + " is taken (by a group, a folder in " + groupsFolder() + "/ or a task list that is for it, now or before). Choose another."
}

// oneGroupName: the one group's name text names, or why it is none.
func oneGroupName(text string) (string, error) {
	named, bad := parseGroups(text)
	if bad != "" || len(named) != 1 {
		return "", refuseText(`"` + strings.TrimSpace(text) + `" isn't a group's name: ` + groupNameRule + ".")
	}
	return named[0], nil
}

// usersNamed: the users text names, or the first that is none.
func usersNamed(s *Settings, text string) ([]string, error) {
	names, bad := parseNames(text)
	if bad == "" {
		for _, n := range names {
			if s.Users[n] == nil {
				bad = n
				break
			}
		}
	}
	if bad != "" {
		return nil, refuseText(`"` + bad + `" is not a user of this wiki.`)
	}
	return names, nil
}

// setMembers writes who is in group by name, in the file f whose settings
// are s: each user's groups gain or lose that one name, and nothing else of
// theirs changes.
func setMembers(f *settingsfile.File, s *Settings, group string, members []string) {
	for _, name := range sortedKeys(s.Users) {
		groups := s.Users[name].Groups
		has, wanted := slices.Contains(groups, group), slices.Contains(members, name)
		if has == wanted {
			continue
		}
		groups = slices.DeleteFunc(slices.Clone(groups), func(g string) bool { return g == group })
		if wanted {
			groups = append(groups, group)
			slices.Sort(groups)
		}
		setGroups(f, name, groups)
	}
}

// makeGroupOp makes the group name for user, who is in it and its owner,
// with the people named (users of the wiki). Refused for who may not write,
// and for a name that is taken (groupNameTaken).
func (wk *Wiki) makeGroupOp(user asker, nameText, people string) (string, error) {
	s := wk.latestSettings()
	if !wk.mayMakeGroup(s, user) {
		return "", errReadOnly
	}
	name, err := oneGroupName(nameText)
	if err != nil {
		return "", err
	}
	members, err := usersNamed(s, people)
	if err != nil {
		return "", err
	}
	if !slices.Contains(members, user.Name) {
		members = append(members, user.Name)
	}
	return name, wk.changeSettings(user.Name, func(f *settingsfile.File) error {
		// Judged on the file as it is read for the change, not as it was a
		// moment ago: two who make the same group don't both get it.
		now := settingsOf(f.Text())
		if wk.groupNameTaken(now, name, "") {
			return refuseTextAs(refusedExists, groupTakenMsg(name))
		}
		for _, m := range members {
			if now.Users[m] == nil {
				return refuseText(`"` + m + `" is not a user of this wiki.`)
			}
		}
		setMembers(f, now, name, members)
		setOwners(f, name, []string{user.Name})
		return nil
	})
}

// groupPeopleOp sets who is in group by name, and its owners, for one who
// manages it (an owner, an admin); to anyone else there is no such group.
// Who is in it by way of a group it includes is not this field's. A group
// keeps an owner unless an admin takes the last out (it is an admin's
// then, as a group made on the host). Returns who is no longer in it.
func (wk *Wiki) groupPeopleOp(user asker, group, people, owners string) (left []string, err error) {
	before := wk.latestSettings()
	if !groupNameRE.MatchString(group) || !slices.Contains(knownGroups(before), group) || !before.managesGroup(wk, user.Name, group) {
		return nil, errNotFound
	}
	members, err := usersNamed(before, people)
	if err != nil {
		return nil, err
	}
	own, err := usersNamed(before, owners)
	if err != nil {
		return nil, err
	}
	if len(own) == 0 && !before.isAdmin(user.Name) {
		return nil, refuseText("A group keeps an owner: name who takes it over before you take yourself out.")
	}
	err = wk.changeSettings(user.Name, func(f *settingsfile.File) error {
		now := settingsOf(f.Text())
		if !now.managesGroup(wk, user.Name, group) {
			return errNotFound
		}
		setMembers(f, now, group, members)
		setOwners(f, group, own)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return leftGroup(before, wk.latestSettings(), group), nil
}

// mayLeave: user may take themselves out of group: its name is on them
// (who is in it by way of a group it includes leaves that one), it has
// owners (a group without is an admin's, and who is in it is the admin's
// to say), and they don't manage it (who does has Manage…, where a group
// keeps an owner). A viewer changes nothing.
func (wk *Wiki) mayLeave(s *Settings, user asker, group string) bool {
	u := s.Users[user.Name]
	return u != nil && !u.Disabled && !user.ReadOnly && !s.isViewer(wk, user.Name) && slices.Contains(u.Groups, group) &&
		len(s.Owners[group]) > 0 && !s.managesGroup(wk, user.Name, group)
}

// leaveGroupOp takes user out of group, for themselves: the group's name
// goes from their groups, and with it what is the group's from their sight
// (to fewer, and only for the one who asks). Its owners put them back.
func (wk *Wiki) leaveGroupOp(user asker, group string) error {
	if !groupNameRE.MatchString(group) || !wk.mayLeave(wk.latestSettings(), user, group) {
		return errNotFound
	}
	return wk.changeSettings(user.Name, func(f *settingsfile.File) error {
		now := settingsOf(f.Text())
		if !wk.mayLeave(now, user, group) {
			return errNotFound
		}
		setGroups(f, user.Name, slices.DeleteFunc(slices.Clone(now.Users[user.Name].Groups), func(g string) bool { return g == group }))
		return nil
	})
}

// renameGroupInFile gives the group old the name name wherever the settings
// file f (whose settings are s) names it: on the users, in the groups that
// include it, and its own section.
func renameGroupInFile(f *settingsfile.File, s *Settings, old, name string) {
	swap := func(groups []string) []string {
		out := slices.Clone(groups)
		for i, g := range out {
			if g == old {
				out[i] = name
			}
		}
		slices.Sort(out)
		return out
	}
	for _, u := range sortedKeys(s.Users) {
		if groups := s.Users[u].Groups; slices.Contains(groups, old) {
			setGroups(f, u, swap(groups))
		}
	}
	for _, g := range sortedKeys(s.Includes) {
		if in := s.Includes[g]; slices.Contains(in, old) {
			setIncludes(f, g, swap(in))
		}
	}
	f.RenameGroup(old, name)
	// The names it went by: its folder's history under them is its own.
	was := slices.DeleteFunc(append(slices.Clone(s.Was[old]), old), func(g string) bool { return g == name })
	slices.Sort(was)
	setGroupKey(f, name, "was", slices.Compact(was))
}

// renameGroupOp gives the group old the name nameText, for one who manages
// it: what is the group's by its name follows, so nobody loses anything.
// The lists that are for it are for the new name (one commit), its folder
// groups/<old>/ moves to groups/<name>/ with every link to its pages
// re-pointed and its files along (moveFolder's commit, and one for the
// files no page shows), and then the settings name it anew (the users, the
// groups that include it, its section). Until that last step nobody is in
// the new name's group, so what has moved is seen by no one for that
// moment, never by more. A step that fails puts the ones before it back;
// one that is made but for its commit counts as made, and the rename goes
// on to the settings: it returns the new name with that error, and the
// change is in the Uncommitted list. The caller holds pagesMu.
func (wk *Wiki) renameGroupOp(user asker, old, nameText string) (string, error) {
	s := wk.latestSettings()
	if !groupNameRE.MatchString(old) || !slices.Contains(knownGroups(s), old) || !s.managesGroup(wk, user.Name, old) {
		return "", errNotFound
	}
	name, err := oneGroupName(nameText)
	if err != nil {
		return "", err
	}
	if name == old {
		return "", refuseTextAs(refusedUnchanged, "The group is called "+old+" already.")
	}
	if wk.groupNameTaken(s, name, old) {
		return "", refuseTextAs(refusedExists, groupTakenMsg(name))
	}
	if err := wk.folderMoveRefused(user, groupFolder(old), groupFolder(name)); err != nil {
		return "", err
	}
	// The settings as they will be are good, before anything moves.
	f, err := readConfigFile(wk.configPath())
	if err != nil || f == nil {
		return "", writeFailed("The settings file can't be read", errOr(err, os.ErrNotExist))
	}
	renameGroupInFile(f, settingsOf(f.Text()), old, name)
	parsed, err := parseConfig(f.Text())
	if err == nil {
		_, err = loadSettings(parsed)
	}
	if err != nil {
		return "", err
	}
	// A step that fails undoes the ones before it and stops. One that is
	// made but for its commit (writtenAnyway) is made: the rename goes on,
	// since stopping there would leave the group's lists or pages under a
	// name the settings don't know, seen by no one, and says so at the end.
	// The group's lists and tasks are in its folder (groups/<group>/_tasks/),
	// so they go along with it.
	var uncommitted error
	if err := wk.moveGroupFolder(user, old, name); err != nil {
		if !writtenAnyway(err) {
			return "", err
		}
		uncommitted = err
	}
	err = wk.changeSettings(user.Name, func(f *settingsfile.File) error {
		renameGroupInFile(f, settingsOf(f.Text()), old, name)
		return nil
	})
	if err != nil {
		if back := wk.moveGroupFolder(user, name, old); back != nil && !writtenAnyway(back) {
			logf("renaming the group %s to %s failed (%v), and its pages are in %s still: %v", old, name, err, groupFolder(name), back)
		}
		return "", err
	}
	wk.watchesMoved(user, nil, groupFolder(old), groupFolder(name), true) // who watches its pages watches them where they are now
	return name, uncommitted
}

// groupKept: why the group can't be removed by user yet (nil: it can): it
// has task lists (a list has its own owners: theirs to move or delete
// first), or another group includes it and user is no admin (what a group
// is made of is an admin's). The lists user doesn't see are counted, not
// named.
func (wk *Wiki) groupKept(s *Settings, user asker, group string) error {
	var named []string
	hidden := 0
	at, _ := wk.placeAt(groupFolder(group)) // no one's for what is no group's name, and without users
	for _, l := range wk.taskFiles.ReadLists(taskmodel.GroupOwner(group)).Lists {
		if at.sees(wk, user) {
			named = append(named, "#"+l.Name)
		} else {
			hidden++
		}
	}
	if len(named)+hidden > 0 {
		what := strings.Join(named, ", ")
		if hidden > 0 && what != "" {
			what += " and " + itoa(hidden) + " you don't see"
		} else if hidden > 0 {
			what = itoa(hidden) + " you don't see"
		}
		return refuseTextAs(refusedConflict, "The group has a task list ("+what+"): its owners move it to everyone (Who sees it…), or delete it, first.")
	}
	if s.isAdmin(user.Name) {
		return nil
	}
	for _, g := range sortedKeys(s.Includes) {
		if slices.Contains(s.Includes[g], group) {
			return refuseTextAs(refusedConflict, "The group "+g+" is made of "+group+" among others: an admin takes it out of "+g+" first, or removes it.")
		}
	}
	return nil
}

// removeGroupInFile takes the group name out of the settings file f (whose
// settings are s): off the users, out of the groups that include it, and
// its section.
func removeGroupInFile(f *settingsfile.File, s *Settings, name string) {
	without := func(groups []string) []string {
		return slices.DeleteFunc(slices.Clone(groups), func(g string) bool { return g == name })
	}
	for _, u := range sortedKeys(s.Users) {
		if groups := s.Users[u].Groups; slices.Contains(groups, name) {
			setGroups(f, u, without(groups))
		}
	}
	for _, g := range sortedKeys(s.Includes) {
		if in := s.Includes[g]; g != name && slices.Contains(in, name) {
			setIncludes(f, g, without(in))
		}
	}
	f.RemoveGroup(name)
}

// The answers to what becomes of a removed group's pages.
const (
	pagesMove   = "move"
	pagesDelete = "delete"
)

// removeGroupOp ends the group, for one who manages it. What is in its
// folder goes first, as pages says: **move** takes the pages to the folder
// folderText of the shared wiki (the group's name when empty: groups/dev/x
// is dev/x, its home dev/index), with every link re-pointed and the files
// they show, so everyone who uses the wiki sees them; **delete** deletes
// the pages and their files (they stay in git). A folder with anything in
// it wants one of the two. Then the settings forget the group: off its
// people, out of the groups made of it, its section. In that order, so
// nothing is in a folder no group is named as while the group is still
// there; a step that is made but for its commit counts as made
// (writtenAnyway), and the removal goes on and says so. A list that is for
// the group keeps it (groupKept). Returns the folder the pages are in now
// ("" when none moved). The caller holds pagesMu.
func (wk *Wiki) removeGroupOp(user asker, group, pages, folderText string) (folder string, err error) {
	s := wk.latestSettings()
	if !groupNameRE.MatchString(group) || !slices.Contains(knownGroups(s), group) || !s.managesGroup(wk, user.Name, group) {
		return "", errNotFound
	}
	if err := wk.groupKept(s, user, group); err != nil {
		return "", err
	}
	from := groupFolder(group)
	paths, holds := wk.folderHolds(from)
	var uncommitted error
	switch {
	case !holds:
	case pages == pagesMove:
		if folder = mdtext.ToSlug(strings.Trim(strings.TrimSpace(folderText), "/")); folder == "" {
			folder = group
		}
		if uncommitted, err = wk.moveFolderToShared(user, from, folder, paths, "Remove the group "+group, "removing the group "+group); err != nil {
			return "", err
		}
	case pages == pagesDelete:
		if uncommitted, err = wk.deletePlaceFolder(user, from, paths, "Remove the group "+group+": its pages"); err != nil {
			return "", err
		}
	default:
		return "", refuseText("The group has pages: say what becomes of them, move them to the wiki or delete them.")
	}
	if err := wk.changeSettings(user.Name, func(f *settingsfile.File) error {
		now := settingsOf(f.Text())
		if !now.managesGroup(wk, user.Name, group) {
			return errNotFound
		}
		removeGroupInFile(f, now, group)
		return nil
	}); err != nil {
		return folder, err
	}
	return folder, uncommitted
}

// groupRemoveRoute: POST /groups/{group}/remove: the group ends, and its
// pages go to the wiki (pages=move, folder) or are deleted (pages=delete)
// (removeGroupOp).
func (wk *Wiki) groupRemoveRoute(w http.ResponseWriter, r *http.Request) {
	if wk.noGroupsHere(w, r) {
		return
	}
	group := r.PathValue("group")
	folder, err := wk.removeGroupOp(userOf(r), group, r.PostFormValue("pages"), r.PostFormValue("folder"))
	pages := ""
	if folder == "" && r.PostFormValue("pages") == pagesDelete {
		pages = pagesDelete
	}
	if err != nil && writtenAnyway(err) {
		// Removed, but not all of it is committed: the page says both.
		wk.showGroups(w, r, http.StatusInternalServerError, wk.groupRemoved(group, folder, pages), err.Error(), "", "")
		return
	}
	if err != nil {
		wk.refuseGroups(w, r, err, "", "")
		return
	}
	http.Redirect(w, r, "/groups?done=removed&group="+url.QueryEscape(group)+"&folder="+url.QueryEscape(folder)+"&pages="+pages, http.StatusSeeOther)
}

// groupRemoved: what a removal did, from names that are a group's and a
// folder's (a link can't make the page say anything else): "" unless the
// group is gone, and the folder named is one of the wiki's.
func (wk *Wiki) groupRemoved(group, folder, pages string) string {
	if !groupNameRE.MatchString(group) || slices.Contains(knownGroups(wk.latestSettings()), group) {
		return ""
	}
	switch {
	case folder != "" && folder == mdtext.ToSlug(folder) && wk.placeOf(folder+"/page").shared() && isDir(filepath.Join(wk.cfg.Data, filepath.FromSlash(folder))):
		return "Removed the group " + group + ": its pages are in " + folder + "/ now, for everyone who uses the wiki."
	case pages == pagesDelete:
		return "Removed the group " + group + ", and deleted its pages (they are in git still, on the host)."
	}
	return "Removed the group " + group + "."
}

// moveGroupFolder moves the folder of the group old to that of the group
// name (movePlaceFolder), said as the group's: its commits say "The group
// old is called name", and a home that still says what Zonewiki wrote for
// old says the new name. Nothing to do for a group without a folder.
func (wk *Wiki) moveGroupFolder(user asker, old, name string) error {
	return wk.movePlaceFolder(user, groupFolder(old), groupFolder(name), "The group "+old+" is called "+name, "renaming the group "+old+" to "+name,
		"the group's", func(text string) (string, bool) { return groupHomeText(name), isGroupHomeText(text, old) })
}

// noGroupsHere: the request is by no user who can use the wiki (a wiki
// without users has no groups): answered 404, as GET /groups is.
func (wk *Wiki) noGroupsHere(w http.ResponseWriter, r *http.Request) bool {
	if u := wk.latestSettings().Users[userOf(r).Name]; u == nil || u.Disabled {
		http.NotFound(w, r)
		return true
	}
	return false
}

// dropOwner takes user out of the owners of every group, in the settings
// file f: a user who is removed owns nothing, and whoever is added by that
// name later doesn't either.
func dropOwner(f *settingsfile.File, user string) {
	s := settingsOf(f.Text())
	for _, g := range sortedKeys(s.Owners) {
		if owners := s.Owners[g]; slices.Contains(owners, user) {
			setOwners(f, g, slices.DeleteFunc(slices.Clone(owners), func(o string) bool { return o == user }))
		}
	}
}

// newGroupRoute: POST /groups: a new group, name and people (makeGroupOp),
// and then its home, where its first page and list are started (groupRoute,
// which makes the home; ?made says the group was just made).
func (wk *Wiki) newGroupRoute(w http.ResponseWriter, r *http.Request) {
	if wk.noGroupsHere(w, r) {
		return
	}
	name, err := wk.makeGroupOp(userOf(r), r.PostFormValue("name"), r.PostFormValue("people"))
	if err != nil {
		wk.refuseGroups(w, r, err, r.PostFormValue("name"), r.PostFormValue("people"))
		return
	}
	http.Redirect(w, r, groupHomeURL(name)+"?made", http.StatusSeeOther)
}

// groupPeopleRoute: POST /groups/{group}/people: who is in the group by
// name, and its owners (groupPeopleOp).
func (wk *Wiki) groupPeopleRoute(w http.ResponseWriter, r *http.Request) {
	if wk.noGroupsHere(w, r) {
		return
	}
	group := r.PathValue("group")
	left, err := wk.groupPeopleOp(userOf(r), group, r.PostFormValue("people"), r.PostFormValue("owners"))
	if err != nil {
		wk.refuseGroups(w, r, err, "", "")
		return
	}
	http.Redirect(w, r, "/groups?done=people&group="+url.QueryEscape(group)+"&left="+url.QueryEscape(strings.Join(left, ",")),
		http.StatusSeeOther)
}

// groupLeaveRoute: POST /groups/{group}/leave: whoever asks is no longer
// in the group (leaveGroupOp).
func (wk *Wiki) groupLeaveRoute(w http.ResponseWriter, r *http.Request) {
	if wk.noGroupsHere(w, r) {
		return
	}
	group := r.PathValue("group")
	if err := wk.leaveGroupOp(userOf(r), group); err != nil {
		wk.refuseGroups(w, r, err, "", "")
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
func (wk *Wiki) groupIncludesRoute(w http.ResponseWriter, r *http.Request) {
	group, err := oneGroupName(r.PostFormValue("group"))
	if err != nil {
		wk.refuseGroups(w, r, err, "", "")
		return
	}
	before := wk.latestSettings()
	known := slices.Contains(knownGroups(before), group)
	// new: the form that makes a group of groups. It makes one, and never
	// changes what a group there is includes (Manage… does).
	if r.PostFormValue("new") == "1" && known {
		wk.refuseGroups(w, r, refuseTextAs(refusedExists, "There is a group "+group+" already. What it includes is under its Manage…."), "", "")
		return
	}
	// A group that isn't there is made, by either form (Manage… of one that
	// went meanwhile too), and takes no name something goes by, as no new
	// group does.
	if !known && wk.groupNameTaken(before, group, "") {
		wk.refuseGroups(w, r, refuseTextAs(refusedExists, groupTakenMsg(group)), "", "")
		return
	}
	includes, err := groupsNamed(r.PostFormValue("includes"), knownGroups(before))
	if err != nil {
		wk.refuseGroups(w, r, err, "", "")
		return
	}
	if err := wk.changeSettings(userOf(r).Name, func(f *settingsfile.File) error {
		setIncludes(f, group, includes)
		return nil
	}); err != nil {
		wk.refuseGroups(w, r, err, "", "")
		return
	}
	// Who left it, by name.
	http.Redirect(w, r, "/groups?done=includes&group="+url.QueryEscape(group)+
		"&left="+url.QueryEscape(strings.Join(leftGroup(before, wk.latestSettings(), group), ",")), http.StatusSeeOther)
}

// groupRenameRoute: POST /groups/{group}/rename: the group's new name
// (renameGroupOp).
func (wk *Wiki) groupRenameRoute(w http.ResponseWriter, r *http.Request) {
	if wk.noGroupsHere(w, r) {
		return
	}
	name, err := wk.renameGroupOp(userOf(r), r.PathValue("group"), r.PostFormValue("name"))
	if err != nil && name != "" {
		// Renamed, but not all of it is committed: the page says both.
		wk.showGroups(w, r, http.StatusInternalServerError, wk.groupsDone(userOf(r), "renamed", name, ""), err.Error(), "", "")
		return
	}
	if err != nil {
		wk.refuseGroups(w, r, err, "", "")
		return
	}
	http.Redirect(w, r, "/groups?done=renamed&group="+url.QueryEscape(name), http.StatusSeeOther)
}
