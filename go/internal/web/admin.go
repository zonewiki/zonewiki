// The admin page (/admin, docs/spec/users.md, Managing users): its
// section tabs, of which Users (/admin/users) is the one so far. There an
// admin sees the wiki's users and changes their roles, disables, enables and removes them
// in the browser, as zonewiki user does on the host (not themselves: an
// admin can't disable or remove their own account here). It changes the
// settings file the way the commands do (SaveConfig: checked, locked, only
// onto the file as read), so the file stays the one place, and every rule
// of the commands holds here too (never back to no admin). An admin never
// sees another user's password or private pages: there is nothing here
// that shows or sets one.

package web

import (
	"cmp"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/spaces"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
)

func (sv *Server) adminRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /admin", sv.adminOnly(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, adminTabs[0].Href, http.StatusFound) // the first tab
	}))
	mux.HandleFunc("GET /admin/users", sv.usersPage)
	mux.HandleFunc("POST /admin/users/{name}/role", sv.adminOnly(sv.userRoleRoute))
	mux.HandleFunc("POST /admin/users/{name}/groups", sv.adminOnly(sv.userGroupsRoute))
	mux.HandleFunc("POST /admin/users/{name}/disable", sv.adminOnly(sv.userDisableRoute))
	mux.HandleFunc("POST /admin/users/{name}/enable", sv.adminOnly(sv.userDisableRoute))
	mux.HandleFunc("POST /admin/users/{name}/remove", sv.adminOnly(sv.writesPages(sv.userRemoveRoute)))
	mux.HandleFunc("POST /admin/users/invite", sv.adminOnly(sv.inviteRoute))
	mux.HandleFunc("POST /admin/users/{name}/reset", sv.adminOnly(sv.resetRoute))
	mux.HandleFunc("POST /admin/users/{name}/revoke", sv.adminOnly(sv.revokeRoute))
	mux.HandleFunc("GET /admin/wiki", sv.adminOnly(sv.adminWikiPage))
	mux.HandleFunc("POST /admin/wiki/timezone", sv.adminOnly(sv.timezoneRoute))
	mux.HandleFunc("POST /admin/wiki/listed-spaces", sv.adminOnly(sv.listedSpacesRoute))
	mux.HandleFunc("POST /admin/wiki/editor", sv.adminOnly(sv.editorDefaultRoute))
	mux.HandleFunc("GET /welcome/{token}", sv.welcomeRoute)
	mux.HandleFunc("POST /welcome/{token}", sv.welcomeRoute)
}

// adminOnly: the route answers admins only, as a write is asked
// (AdminWrites: one demoted meanwhile is refused);
// anyone else gets a 404, as for a page that isn't there. What the route
// changes is asked again as it is made (adminChange, adminMade): the
// request's body is read after this. A form that can't be read whole changes
// nothing (formRead).
func (sv *Server) adminOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !sv.wk.Access.AdminWrites(userOf(r)) {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodPost && !formRead(w, r) {
			return
		}
		h(w, r)
	}
}

// refusing: how a route answers a change that wasn't made.
type refusing func(w http.ResponseWriter, r *http.Request, err error)

// adminChange: every admin route's change of the settings file, made only
// while the asker is an admin still (ChangeAsAdmin). false: it wasn't made,
// and the answer is given (adminMade).
func (sv *Server) adminChange(w http.ResponseWriter, r *http.Request, refuse refusing, edit func(f *settingsfile.File) error) bool {
	return sv.adminMade(w, r, refuse, sv.wk.Spaces.ChangeAsAdmin(userOf(r), edit))
}

// adminMade: an admin's change was made (err nil). Where it wasn't it
// answers: with adminOnly's 404 if the asker is no admin any more, also
// where that came between the change's look and its write, else as refuse
// says.
func (sv *Server) adminMade(w http.ResponseWriter, r *http.Request, refuse refusing, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, refusal.ErrNotFound) || !sv.wk.Access.AdminWrites(userOf(r)):
		http.NotFound(w, r)
	default:
		refuse(w, r, err)
	}
	return false
}

// usersView: the Users tab (users.html).
type usersView struct {
	view
	Users []userRow
	Me    string
	Done  string // what the last change did ("" none), said above the list
	Error string // why the last change was refused
	Roles []string
	// Groups: every group there is, for the Groups fields to choose from
	// (they take nothing else: UserGroupsOp).
	Groups []string
	// Stray: what lies in spaces/ as a user's folder that no one sees (the
	// folder of a user who is gone), by its path alone. The rest of what no
	// one sees in spaces/ is on /groups.
	Stray []string
	Tabs  []adminTab // the admin page's section tabs
	Tab   string     // the one shown
	// Sequences: the notice of changes across spaces left half done
	// (adminsequences.go), on every tab.
	Sequences sequenceNotice
	// The sidebar and Admin › Users, as on every view, so the top
	// row stays put; not in the navigation trail.
	BreadcrumbHTML template.HTML
	Links          []linkRow // the open invite and reset links
	// LinksUnreadable: they can't be read: said, not shown as none.
	LinksUnreadable bool
	// Sign-up, when it is on: the role it gives, the domains it takes,
	// whether an admin approves.
	Signup         bool
	SignupRole     string
	SignupDomains  []string
	SignupApproval bool
	// NobodyInMain: nobody is in the main space, so who is invited or signs up
	// sees no shared page: said at Invite user and at the sign-up's line.
	NobodyInMain bool
	Mail         bool // the wiki sends mail: a user's address is set here
	// Invite user's form: open, with why, as an invite was refused; the
	// name and role sent with it.
	NewOpen          bool
	NewName, NewRole string
	RowOpen          bool // a user's row says why instead (openRow)
	// A link just made, shown once: its address, for whom, which kind.
	Link, LinkUser, LinkKind string
	LinkHere                 bool // it leads to this computer alone (thisComputerOnly)
}

// userRow: a user as the Users tab lists them.
type userRow struct {
	Name, Role      string
	Email           string
	EmailPending    string // an address not confirmed yet
	Groups          string // the groups their section names, "dev, hiring"
	GroupsWas       string // those with their ids, as the Groups form says what it showed (spaces.GroupsWithIDs)
	Also            string // the groups they are in by way of those ("product"), "" none
	Token, Disabled bool
	Shared          bool // an account several people sign in to
	Pending         bool // signed up, waiting for approval
	NoAddress       bool // asked for a mail address at sign-in (require-email, NeedsEmail)
	Me, Private     bool // the admin themselves; has a private folder
	PrivateUnread   bool // whether they have one couldn't be read
	// PrivateFolder: where their private pages lie (privateStoresNamed).
	PrivateFolder string
	// Tasks: the main space's open tasks assigned to them, for an admin who
	// is in it (SeesShared); TasksUnseen: the admin isn't, which the dialog of
	// Remove says alike of every user; HandOn: they can't be given any
	// (disabled, a viewer), so the row says them, to hand on.
	Tasks       int
	TasksUnread bool // they couldn't be counted (a task file can't be read)
	TasksUnseen bool
	HandOn      bool
	// Refused: the form of the row a POST was refused in (role, groups,
	// email), "" none; Typed: what its field said.
	Refused, Typed string
}

// adminTab: a section tab of the admin page.
type adminTab struct{ Key, Label, Href string }

// adminTabs: the admin page's sections, in order; /admin opens the first.
var adminTabs = []adminTab{{"users", "Users", "/admin/users"}, {"wiki", "Wiki", "/admin/wiki"}}

// removedKept, removedUnread: ?done= of a removed user whose private
// folder holds something, and of one for whom that couldn't be read
// ("remove": it holds nothing). The removal says which, as it asks before
// it: once they are gone, no store of theirs is listed.
const (
	removedKept   = "remove-kept"
	removedUnread = "remove-unread"
)

// removedSaid: what the page says of the removed user name for ?done=did,
// where their private pages lie in folder; "" for any other.
func removedSaid(did, name, folder string) string {
	switch did {
	case "remove":
		return "Removed " + name + "."
	case removedKept:
		return "Removed " + name + ". Their private pages and tasks stay in the wiki, in " + folder + "/, seen by no one."
	case removedUnread:
		return "Removed " + name + ". Whether they have private pages or tasks couldn't be read: any there are stay in the wiki, in " + folder + "/, seen by no one."
	}
	return ""
}

// usersPage: GET /admin/users, the list. ?done= says what the change before did,
// from a fixed set (a link can't make the page say anything else).
func (sv *Server) usersPage(w http.ResponseWriter, r *http.Request) {
	if !sv.wk.Store.Settings().IsAdmin(userOf(r).Name) {
		http.NotFound(w, r)
		return
	}
	done := ""
	name := r.URL.Query().Get("user")
	if r.URL.Query().Get("done") == "revoke" && place.UserNameRE.MatchString(name) {
		done = "Revoked the link for " + name + ": it no longer works."
	} else if u := sv.wk.Store.Settings().Users[name]; u != nil {
		done = usersEmailDone(r.URL.Query().Get("done"), name)
		switch r.URL.Query().Get("done") {
		case "role":
			done = name + " is " + people.WithArticle(u.Role) + " now."
		case "groups":
			if done = name + " is in no group now."; len(u.Groups) > 0 {
				done = name + " is in " + strings.Join(u.Groups, ", ") + " now."
			}
		case "disable":
			done = "Disabled " + name + ": they can't sign in, and their MCP token no longer works. Their files stay."
		case "enable":
			done = "Enabled " + name + ": they can sign in again."
		case "approve":
			done = "Approved " + name + ": they can sign in now."
		}
	} else if place.UserNameRE.MatchString(name) {
		done = removedSaid(r.URL.Query().Get("done"), name, privateStoresNamed(name))
	}
	sv.showUsers(w, r, http.StatusOK, done, "")
}

// showUsers renders the Users tab, with what was done or refused. It lists
// the users as the settings in effect have them, a change this admin just
// made with them. A 404 for who is no admin any more: a form is refused
// after its body, which may come slowly, is read.
func (sv *Server) showUsers(w http.ResponseWriter, r *http.Request, status int, done, refused string) {
	var v *usersView
	if !sv.wk.Spaces.ForAdmin(userOf(r), func() { v = sv.usersData(r) }) {
		http.NotFound(w, r)
		return
	}
	v.Done, v.Error = done, refused
	if refused != "" && r.URL.Path == "/admin/users/invite" {
		v.NewOpen, v.NewName = true, r.PostFormValue("name")
		if role := r.PostFormValue("role"); slices.Contains(v.Roles, role) { // none chosen, a browser takes the first: admin
			v.NewRole = role
		}
	} else if refused != "" {
		v.openRow(r)
	}
	sv.page(w, sv.newReq(r), status, "users.html", "Admin · Users", shell{}, v)
}

// openRow: where r, refused, was a Save of a user's role, groups or mail
// address, their row is open at its form, with what was sent. One whose
// row or form isn't there has why at the top.
func (v *usersView) openRow(r *http.Request) {
	form := filepath.Base(r.URL.Path) // its field's name too
	if form != "role" && form != "groups" && (form != "email" || !v.Mail) {
		return
	}
	for i := range v.Users {
		if u := &v.Users[i]; u.Name == r.PathValue("name") {
			u.Refused, u.Typed, v.RowOpen = form, r.PostFormValue(form), true
			if form == "groups" && r.PostFormValue("was") != u.GroupsWas {
				u.Typed = u.Groups // what was typed was for others: the groups as they are now
			}
		}
	}
}

// usersData: what the Users tab lists, the users and the open links.
func (sv *Server) usersData(r *http.Request) *usersView {
	s, me := sv.wk.Store.Settings(), userOf(r)
	v := &usersView{Me: me.Name, Mail: sv.wk.Store.Cfg.Mail.On(), Roles: people.Roles, NewRole: people.RoleEditor, Groups: access.KnownGroups(s), Tabs: adminTabs, Tab: "users", Sequences: sv.sequenceNotice(r),
		Signup: sv.wk.Spaces.SignupOn(s), SignupRole: s.SignupRole, SignupDomains: s.SignupDomains, SignupApproval: s.SignupApproval, NobodyInMain: s.NobodyInMain(),
		BreadcrumbHTML: sv.breadcrumb(sv.newReq(r), []access.Crumb{{Label: "Admin", Href: "/admin"}, {Label: "Users", Href: ""}}, "", false, "", "")}
	v.Links, v.LinksUnreadable = sv.openLinks()
	var err error
	v.Stray, err = sv.wk.Access.StrayPrivate()
	logUnlisted("the Users tab", err)
	var assigned map[string]int
	var uncounted error
	inMain := sv.wk.Tasks.SeesShared(me)
	if inMain { // an admin who isn't in the main space is told nothing of what tasks it has
		assigned, uncounted = sv.wk.Tasks.AssignedOpen()
	}
	held, unread := sv.privateFolders(r)
	for _, name := range tasksyntax.SortedKeys(s.Users) {
		u := s.Users[name]
		row := userRow{Name: name, Role: u.Role, Email: u.Email, EmailPending: u.EmailPending, Groups: strings.Join(u.Groups, ", "), GroupsWas: spaces.GroupsWithIDs(s, u.Groups), Token: u.MCPToken != "" || u.MCPReadToken != "",
			Also:     strings.Join(slices.DeleteFunc(slices.Clone(u.In), func(g string) bool { return slices.Contains(u.Groups, g) }), ", "),
			Disabled: u.Disabled, Pending: u.Pending, Shared: u.Shared, NoAddress: sv.wk.Store.NeedsEmail(s, u),
			Me: name == me.Name, Private: held(name), PrivateUnread: unread(name), PrivateFolder: privateStoresNamed(name),
			Tasks: assigned[name], TasksUnread: uncounted != nil, TasksUnseen: !inMain, HandOn: !s.Assignable(name)}
		v.Users = append(v.Users, row)
	}
	return v
}

// targetUser: the user a POST /admin/users/{name}/… names, nil if there is none
// (the page answers 404, as for a page that isn't there).
func (sv *Server) targetUser(w http.ResponseWriter, r *http.Request) *wiki.User {
	u := sv.wk.Store.Settings().Users[r.PathValue("name")]
	if u == nil {
		http.NotFound(w, r)
	}
	return u
}

// afterChange: back to the list, saying what was done; to the wiki's home
// if the admin is an admin no longer (they demoted themselves), as the
// list is no longer theirs.
func (sv *Server) afterChange(w http.ResponseWriter, r *http.Request, done, name string) {
	to := "/admin/users?done=" + url.QueryEscape(done) + "&user=" + url.QueryEscape(name)
	if !sv.wk.Store.Settings().IsAdmin(userOf(r).Name) {
		to = "/"
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// refuseChange: the change wasn't made; the list again, saying why
// (withoutDataPath: the settings file a change reads and writes,
// ChangeSettings, by its name in the wiki's folder, as a removal not
// begun is, BeginRemoval).
func (sv *Server) refuseChange(w http.ResponseWriter, r *http.Request, err error) {
	status := http.StatusConflict // what the settings file itself refuses (SaveConfig): no refusal of a kind
	if ref, ok := refusal.RefusalOf(err); ok {
		status = refusalStatus(ref.Kind)
	}
	sv.showUsers(w, r, status, "", sv.withoutDataPath(err))
}

func (sv *Server) userRoleRoute(w http.ResponseWriter, r *http.Request) {
	u := sv.targetUser(w, r)
	if u == nil {
		return
	}
	role := r.PostFormValue("role")
	if !sv.wk.Access.AdminWrites(userOf(r)) { // the body is read
		http.NotFound(w, r)
		return
	}
	if !slices.Contains(people.Roles, role) {
		badRequestPage(w)
		return
	}
	if !sv.adminChange(w, r, sv.refuseChange, func(f *settingsfile.File) error {
		spaces.SetUserRole(f, u.Name, role)
		return nil
	}) || !sv.adminMade(w, r, sv.refuseChange, sv.wk.Spaces.TookEffect(u.Name, "role", func(now *wiki.User) bool {
		return now != nil && now.Role == role
	})) {
		return
	}
	sv.afterChange(w, r, "role", u.Name)
}

// userGroupsRoute: POST /admin/users/{name}/groups: the groups the user is
// in from now, as the field names them (groups = dev, hiring; empty: none):
// groups there are (a new one is made on /groups), where they are in those
// the form was opened with, was (UserGroupsOp).
func (sv *Server) userGroupsRoute(w http.ResponseWriter, r *http.Request) {
	u := sv.targetUser(w, r)
	if u == nil || !formRead(w, r, "groups", "was") {
		return
	}
	if !sv.adminMade(w, r, sv.refuseChange, sv.wk.Spaces.UserGroupsOp(userOf(r), u.Name, r.PostFormValue("was"), r.PostFormValue("groups"))) {
		return
	}
	sv.afterChange(w, r, "groups", u.Name)
}

// userDisableRoute: POST /admin/users/{name}/disable or /enable.
func (sv *Server) userDisableRoute(w http.ResponseWriter, r *http.Request) {
	u := sv.targetUser(w, r)
	if u == nil {
		return
	}
	disable := filepath.Base(r.URL.Path) == "disable"
	if disable && u.Name == userOf(r).Name {
		sv.refuseChange(w, r, refusal.Refuse(wiki.MsgAdminNoDisablingSelf))
		return
	}
	done := filepath.Base(r.URL.Path)
	if !sv.adminChange(w, r, sv.refuseChange, func(f *settingsfile.File) error {
		spaces.SetUserDisabled(f, u.Name, disable)
		return nil
	}) || !sv.adminMade(w, r, sv.refuseChange, sv.wk.Spaces.TookEffect(u.Name, done, func(now *wiki.User) bool {
		return now != nil && now.Disabled == disable // waiting for approval is disabled too
	})) {
		return
	}
	if !disable && u.Pending {
		done = "approve"
	}
	sv.afterChange(w, r, done, u.Name)
}

// userRemoveRoute: POST /admin/users/{name}/remove. Under the page lock
// (writesPages), as the user's stores leave the wiki with the change: a
// page's move into or out of them ends first.
func (sv *Server) userRemoveRoute(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	u := sv.targetUser(w, r)
	if u == nil {
		return
	}
	if u.Name == userOf(r).Name {
		// Not here: a slip would lock the admin out, and whenever it would
		// be allowed (another admin left) that admin can do it. The last
		// user is always the admin themselves, so this also keeps the wiki
		// from losing its last user, which is for the host on purpose.
		sv.refuseChange(w, r, refusal.Refuse(wiki.MsgAdminNoRemovingSelf, u.Name))
		return
	}
	done := "remove"
	if held, unread := sv.privateFolders(r); unread(u.Name) {
		done = removedUnread
	} else if held(u.Name) {
		done = removedKept
	}
	ended := "" // of the user's, by a removal that then fails
	refuse := func(w http.ResponseWriter, r *http.Request, err error) {
		sv.refuseChange(w, r, fmt.Errorf("%w%s", err, ended))
	}
	if !sv.adminChange(w, r, refuse, func(f *settingsfile.File) (err error) {
		// Out of the file as read first: where what is left can't be saved,
		// nothing of theirs is ended.
		if err := sv.wk.Spaces.RemoveUserInFile(f, u.Name); err != nil {
			return err
		}
		// Noted before the save, so no stranger signs up as them; a name that
		// can't be noted isn't removed, nor one whose connections or open link
		// can't be ended.
		if ended, err = sv.wk.BeginRemoval(ph, u.Name); err != nil {
			return err
		}
		return nil
	}) {
		return
	}
	if err := sv.wk.Spaces.TookEffect(u.Name, "removal", func(now *wiki.User) bool { return now == nil }); err != nil {
		sv.adminMade(w, r, refuse, err)
		return
	}
	sv.afterChange(w, r, done, u.Name)
}

// adminWikiView: the admin page's Wiki tab (admin_wiki.html): the settings
// of the wiki an admin sets in the browser. The timezone for now.
type adminWikiView struct {
	view
	Tabs      []adminTab
	Tab       string
	Sequences sequenceNotice // as on usersView
	Done      string
	Error     string
	// Timezone: the setting, "" when unset; Typed: what a refused form
	// said; Now: the wiki's time as it is with it; ServerZone: what unset
	// means here.
	Timezone, Typed, Now, ServerZone string
	Zones                            []string
	BreadcrumbHTML                   template.HTML
	ListedSpaces                     bool   // listed-spaces: a space its owners mark listed is shown to every user
	Editor                           string // editor: the editor a page opens in for who hasn't chosen, visual or markdown
	Guide                            guidesKept
}

// commonZones: what the timezone field offers to pick from; it takes any
// name of the IANA database.
var commonZones = []string{"UTC", "Europe/London", "Europe/Lisbon", "Europe/Dublin", "Europe/Paris", "Europe/Berlin", "Europe/Vienna",
	"Europe/Zurich", "Europe/Amsterdam", "Europe/Brussels", "Europe/Madrid", "Europe/Rome", "Europe/Stockholm", "Europe/Oslo",
	"Europe/Copenhagen", "Europe/Prague", "Europe/Warsaw", "Europe/Budapest", "Europe/Helsinki", "Europe/Athens", "Europe/Kyiv",
	"Europe/Istanbul", "Africa/Cairo", "Africa/Lagos", "Africa/Nairobi", "Africa/Johannesburg", "Asia/Dubai", "Asia/Karachi",
	"Asia/Kolkata", "Asia/Dhaka", "Asia/Bangkok", "Asia/Jakarta", "Asia/Singapore", "Asia/Hong_Kong", "Asia/Shanghai", "Asia/Seoul",
	"Asia/Tokyo", "Australia/Perth", "Australia/Adelaide", "Australia/Sydney", "Pacific/Auckland", "Pacific/Honolulu",
	"America/Anchorage", "America/Los_Angeles", "America/Vancouver", "America/Denver", "America/Phoenix", "America/Chicago",
	"America/Mexico_City", "America/New_York", "America/Toronto", "America/Bogota", "America/Lima", "America/Halifax",
	"America/Sao_Paulo", "America/Argentina/Buenos_Aires", "America/Santiago"}

// adminWikiPage: GET /admin/wiki.
func (sv *Server) adminWikiPage(w http.ResponseWriter, r *http.Request) {
	done := ""
	if r.URL.Query().Get("done") == "listed-spaces" {
		done = "Spaces their owners mark listed are shown to who isn't in them no longer."
		if sv.wk.Store.Settings().ListedSpaces {
			done = "Spaces their owners mark listed are shown to every user now."
		}
	}
	if r.URL.Query().Get("done") == "editor" {
		done = "Pages open in the markdown editor for who hasn't chosen one."
		if sv.wk.Store.Settings().Editor == people.EditorVisual {
			done = "Pages open in the visual editor for who hasn't chosen one."
		}
	}
	if r.URL.Query().Get("done") == "timezone" {
		if tz := sv.wk.Store.Settings().Timezone; tz != "" {
			done = "The wiki's timezone is " + tz + " now."
		} else {
			done = "The wiki has no timezone of its own now: it keeps the server's."
		}
	}
	sv.showAdminWiki(w, r, http.StatusOK, done, "", "")
}

// showAdminWiki renders the Wiki tab, with what was done or refused; a 404
// for who is no admin any more, as showUsers.
func (sv *Server) showAdminWiki(w http.ResponseWriter, r *http.Request, status int, done, refused, typed string) {
	var v *adminWikiView
	if !sv.wk.Spaces.ForAdmin(userOf(r), func() { v = sv.adminWikiData(r, typed) }) {
		http.NotFound(w, r)
		return
	}
	rq := sv.newReq(r)
	v.Done, v.Error, v.Guide = done, refused, sv.wikiGuideKept(rq)
	sv.page(w, rq, status, "admin_wiki.html", "Admin · Wiki", shell{}, v)
}

// adminWikiData: what the Wiki tab shows; typed: the timezone as a refused
// form sent it ("": the wiki's).
func (sv *Server) adminWikiData(r *http.Request, typed string) *adminWikiView {
	s := sv.wk.Store.Settings()
	loc := store.ServerZone()
	if s.Zone != nil {
		loc = s.Zone
	}
	v := &adminWikiView{Tabs: adminTabs, Tab: "wiki", Sequences: sv.sequenceNotice(r), Timezone: s.Timezone, Typed: cmp.Or(typed, s.Timezone), Zones: commonZones,
		ListedSpaces:   s.ListedSpaces,
		Editor:         cmp.Or(s.Editor, people.EditorMarkdown),
		Now:            time.Now().In(loc).Format("Monday 2 January 2006, 15:04"),
		ServerZone:     time.Now().In(store.ServerZone()).Format("UTC-07:00"),
		BreadcrumbHTML: sv.breadcrumb(sv.newReq(r), []access.Crumb{{Label: "Admin", Href: "/admin"}, {Label: "Wiki", Href: ""}}, "", false, "", "")}
	return v
}

// setAdminWiki: an admin's edit of the setting name on the Wiki tab, and
// back to the tab, saying it is made, where holds says so of the settings in
// effect after (SettingsTook); else why not, typed in the timezone's field.
func (sv *Server) setAdminWiki(w http.ResponseWriter, r *http.Request, name, typed string, edit func(f *settingsfile.File), holds func(now *wiki.Settings) bool) {
	err := sv.wk.Spaces.ChangeAsAdmin(userOf(r), func(f *settingsfile.File) error { edit(f); return nil })
	if err == nil {
		err = sv.wk.Spaces.SettingsTook(userOf(r).Name, "change of the "+name, holds)
	}
	if !sv.adminMade(w, r, func(w http.ResponseWriter, r *http.Request, err error) {
		sv.showAdminWiki(w, r, http.StatusConflict, "", sv.withoutDataPath(err), typed)
	}, err) {
		return
	}
	http.Redirect(w, r, "/admin/wiki?done="+name, http.StatusSeeOther)
}

// timezoneRoute: POST /admin/wiki/timezone: the wiki's timezone from now
// (timezone = Europe/Vienna; empty: the server's again).
func (sv *Server) timezoneRoute(w http.ResponseWriter, r *http.Request) {
	if !formRead(w, r, "timezone") {
		return
	}
	name := strings.TrimSpace(r.PostFormValue("timezone"))
	if name != "" {
		if _, err := people.LoadZone(name); err != nil || len(name) > 64 {
			sv.showAdminWiki(w, r, http.StatusBadRequest, "",
				"That isn't a timezone Zonewiki knows. Use a name like Europe/Vienna or America/New_York, or UTC.", name)
			return
		}
	}
	sv.setAdminWiki(w, r, "timezone", name, func(f *settingsfile.File) {
		if name == "" {
			f.Unset("", "timezone")
		} else {
			f.Set("", "timezone", name)
		}
	}, func(now *wiki.Settings) bool { return now.Timezone == name })
}

// listedSpacesRoute: POST /admin/wiki/listed-spaces: whether a space its
// owners mark listed is shown to every user (listed-spaces; on, the
// default, unsets it).
func (sv *Server) listedSpacesRoute(w http.ResponseWriter, r *http.Request) {
	on := r.PostFormValue("listed") == "yes"
	sv.setAdminWiki(w, r, "listed-spaces", "", func(f *settingsfile.File) {
		if on {
			f.Unset("", "listed-spaces")
		} else {
			f.Set("", "listed-spaces", "no")
		}
	}, func(now *wiki.Settings) bool { return now.ListedSpaces == on })
}

// editorDefaultRoute: POST /admin/wiki/editor: the editor a page opens in
// for who hasn't chosen one with the editor's switch (editor = visual;
// markdown, the default, unsets it). Another value is refused before the
// settings file is touched.
func (sv *Server) editorDefaultRoute(w http.ResponseWriter, r *http.Request) {
	editor := people.EditorChoice(r.PostFormValue("editor"))
	if editor == "" {
		sv.showAdminWiki(w, r, http.StatusBadRequest, "", "That isn't an editor: choose visual or markdown.", "")
		return
	}
	sv.setAdminWiki(w, r, "editor", "", func(f *settingsfile.File) {
		if editor == people.EditorVisual {
			f.Set("", "editor", editor)
		} else {
			f.Unset("", "editor")
		}
	}, func(now *wiki.Settings) bool { return cmp.Or(now.Editor, people.EditorMarkdown) == editor })
}

// privateStoresNamed: the folder all of the user name's private spaces'
// folders lie in (PrivateStoresFolder), else their personal
// space's: what a removal names, never a private space's own name.
func privateStoresNamed(name string) string {
	if f, ok := place.PrivateStoresFolder(name); ok {
		return f
	}
	return place.UserFolder(name)
}

// privateFolders: whether a user's folder holds something, and whether that
// couldn't be read, which a page says rather than that nothing stays
// (UserFoldersHeld): of every user where none could be told, logged.
func (sv *Server) privateFolders(r *http.Request) (held, unread func(user string) bool) {
	holds, untold, err := sv.wk.Pages.UserFoldersHeld(r.Context())
	if err != nil {
		oplog.Logf("the users' private folders couldn't be listed: %v", err)
	}
	return func(user string) bool { return holds[user] }, func(user string) bool { return err != nil || untold[user] }
}
