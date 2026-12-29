// The Tasks page in the browser (docs/spec/tasks.md): its cases (all,
// mine, a list) and its view. The route table is in routes.go.

package web

import (
	"html/template"
	"net/http"
	"net/url"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/oplog"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
)

// tasksPage: /tasks, every task (?list=all too); with ?list= that list
// (by its ref), with its settings, ?list=none the tasks in no list; with
// ?list=mine My tasks, the user's home view (mineFilter); with ?tag= every
// task, filtered by the tag (tasks.js reads it). ?mine=1, the address of
// before (bookmarks, mails sent), redirects to ?list=mine, the rest kept. Every link to "the tasks" goes here; [[tasks: …]] embeds are
// for views on ordinary pages.
func (sv *Server) tasksPage(w http.ResponseWriter, r *http.Request) {
	if !formRead(w, r) {
		return
	}
	rq := sv.newReq(r)
	q := r.URL.Query()
	c, status := tasksCase{}, http.StatusOK
	lists := sv.wk.Tasks.TaskListsFor(rq)
	switch ref := tasksyntax.CleanList(q.Get("list")); {
	case q.Get("mine") != "":
		// A list= it names stays; an empty one names none (CleanList), as
		// before, when mine=1 was My tasks over it.
		q.Del("mine")
		if ref == "" {
			q.Set("list", tasksyntax.MineRef)
		}
		http.Redirect(w, r, (&url.URL{Path: "/tasks", RawQuery: q.Encode()}).String(), http.StatusFound)
		return
	case tasksyntax.IsMine(ref, lists):
		// ?list=mine: My tasks, one task app; with no list in the wiki that
		// is every task, and to who has no My tasks (a viewer: HasMine) All
		// tasks: at /tasks, with the rest of what the link asks (the tab,
		// the grouping, the filter).
		if len(lists) == 0 || !sv.wk.Tasks.HasMine(rq.Who()) {
			q.Del("list")
			to := url.URL{Path: "/tasks", RawQuery: q.Encode()}
			http.Redirect(w, r, to.String(), http.StatusFound)
			return
		}
		c = sv.mineTasksCase(rq)
	case ref != "" && !tasksyntax.IsAll(ref, lists):
		if c = sv.listTasksCase(rq, ref); c.missing != "" {
			status = http.StatusNotFound
			if err := sv.listsUnread(rq.Who(), ref); err != nil { // the list may be there
				partUnread(w, r, err, "")
				return
			}
		}
	case q.Get("updates") != "":
		// ?updates=1: where Updates was, a view of the tasks until it became
		// a page of its own (updates.go), which sends who has none on.
		http.Redirect(w, r, tasklogic.UpdatesHref, http.StatusFound)
		return
	default:
		c = sv.allTasksCase(rq.Who())
	}
	if c.place != "" {
		rq.TasksPlace = c.place
		rememberTasksPlace(w, r, c.place)
	}
	// Wide: a sheet as wide as a page's, without its column.
	sv.page(w, rq, status, "tasks_page.html", c.title, shell{wide: true}, sv.tasksPageViewOf(rq, q, c))
}

// tasksCase: which view /tasks shows (All tasks, a list, the Inbox, My
// tasks, or a list that isn't there) and what it is called. place is the
// view's key in the list switcher ("all", "list:<ref>", the Inbox's,
// "mine"; "" for a missing list: nothing in the switcher is current); key
// names the view for the navigation trail (the breadcrumb's; no page has
// it); sections and chip: a list's Backlinks.
type tasksCase struct {
	params         wiki.TasksParams
	title, heading string
	list           *wiki.ListInfo
	missing        string // the name ?list= gave when no list has it
	linksUnread    bool   // its Backlinks may lack some (pageFrame.LinksUnread)
	sections       []linkSection
	chip           template.HTML
	crumbs         []access.Crumb
	key, place     string
}

// allTasksCase: /tasks, every task.
func (sv *Server) allTasksCase(user asker.Asker) tasksCase {
	return tasksCase{params: sv.wk.Tasks.AllParams(user), title: "Tasks", heading: "All tasks",
		crumbs: []access.Crumb{{Label: "Tasks", Href: ""}}, key: "/tasks", place: "all"}
}

// mineTasksCase: ?list=mine, My tasks.
func (sv *Server) mineTasksCase(rq *shared.Req) tasksCase {
	return tasksCase{params: sv.wk.Tasks.MineParams(rq.Who()), title: "My tasks", heading: "My tasks",
		crumbs: []access.Crumb{{Label: "Tasks", Href: "/tasks"}, {Label: "My tasks", Href: ""}}, key: tasklogic.MineHref, place: "mine"}
}

// listsUnread: the error of a space whose lists user sees and that can't be
// read, nil where all can: ref, which no list has, may be one of its. A ref
// with its space asks that space alone (Tasks.ListUnread), one user doesn't
// see as one that isn't there: nil.
func (sv *Server) listsUnread(user asker.Asker, ref string) error {
	if tasksyntax.ParseListAddress(ref).Space != "" {
		return sv.wk.Tasks.ListUnread(user, ref)
	}
	files := sv.wk.Access.TaskFiles
	for _, o := range files.Owners(user) {
		if _, err := files.ReadListsStrict(o); err != nil {
			return err
		}
	}
	return nil
}

// listTasksCase: ?list=<ref>: the list of that ref, the Inbox (?list=inbox,
// the tasks in no list), or, when there is neither, the name it gave.
func (sv *Server) listTasksCase(rq *shared.Req, ref string) tasksCase {
	c := tasksCase{key: "/tasks?list=" + ref}
	name := ref
	if l, ok := tasksyntax.ResolveList(ref, sv.wk.Tasks.TaskListsFor(rq)); ok {
		c.list, c.params, name, c.place = &l, l.Params, sv.listLabel(rq.Who(), l), "list:"+l.Ref // the name as the list has it, with its space
		// Backlinks: the pages that embed the list, as a page's are; where
		// they couldn't all be read, that is said (links_unread).
		pages, unread, err := sv.wk.Content.ListPages(rq, l.Ref)
		if err != nil {
			oplog.Logf("the Backlinks of a list are left out: %v", err)
		}
		c.linksUnread = err != nil || unread != nil
		if len(pages) > 0 {
			c.sections = []linkSection{{ID: "backlinks", Heading: "Backlinks", Links: pageLinks(pages)}}
			c.chip = macro("backlinks_chip", pageLinks(pages))
		}
		c.title, c.heading = "List: "+name, "List: "+name
	} else if tasksyntax.IsInbox(ref, sv.wk.Tasks.TaskListsFor(rq)) && sv.wk.Tasks.HasInboxFor(rq) {
		c.params, name, c.place, c.title, c.heading = sv.wk.Tasks.InboxParams(rq.Who()), "Inbox", tasksyntax.InboxRef, "Inbox", "Inbox"
	} else {
		c.missing, c.title, c.heading = ref, "List: "+name, "List: "+name
	}
	c.crumbs = []access.Crumb{{Label: "Tasks", Href: "/tasks"}, {Label: name, Href: ""}}
	return c
}

// tasksPageViewOf: the data of /tasks for the view c: its tasks, the list
// switcher, the ⋯ menu and its dialogs (q: a dialog back from a refusal).
func (sv *Server) tasksPageViewOf(rq *shared.Req, q url.Values, c tasksCase) *tasksPageView {
	var shown appView
	var tasksHTML string
	if c.missing != "" {
		tasksHTML = sv.noListHTML(rq, c.missing, "", 0)
	} else {
		shown = sv.appViewOf(rq, c.params, "", "")
		tasksHTML = sv.buildTasksEmbed(rq, shown, sv.tasksInitial(rq, shown.scope))
	}
	all := sv.listPlaces(rq)
	more, places := sv.taskSwitcher(rq, all, c.place)
	v := &tasksPageView{Heading: c.heading, Missing: c.missing,
		Menu: !rq.Sharing && (c.missing == "" || sv.wk.Access.MayWriteTasks(rq.Who()) == nil), Write: sv.wk.Access.MayWriteTasks(rq.Who()) == nil, Users: sv.wk.Access.PrivateFolder(rq.User) != "",
		Mine: shown.kind == viewMine, Inbox: shown.kind == viewInbox, InboxPrivate: shown.kind == viewInbox && !sv.wk.Tasks.InboxOwner(rq.Who()).Shared(),
		NewListName: q.Get("newlist_name"), Places: places, More: more, Lists: all, TasksHTML: htmlOf(tasksHTML), LinkSections: c.sections, LinksUnread: c.linksUnread,
		BreadcrumbHTML: sv.breadcrumb(rq, c.crumbs, c.key, true, c.title, c.chip)}
	v.HalfMoves = sv.ownHalfMoves(rq)
	v.NewListPlaces = sv.newListPlaces(rq.Who())
	v.Main, v.Groups = sv.wk.Access.SpacesWritten(rq.Who())
	sv.newListDialog(rq, q, v, c.list)
	if v.Mine {
		v.LeftOutLists = sv.listLinks(rq, func(l wiki.ListInfo) bool { return l.LeftOut() && l.Private() })
		v.UnassignedLists = sv.listLinks(rq, func(l wiki.ListInfo) bool { return l.MineUnassigned })
		v.Given, v.GivenHref = tasklogic.GivenToOthers(rq.Who(), sv.wk.Tasks.OpenTasksFor(rq)), tasklogic.GivenHref
	}
	if c.list != nil {
		sv.listMenuOf(rq, q, v, c.list)
	} else {
		sv.tagMenuOf(rq, q, v, c.place)
	}
	return v
}

// ownHalfMoves: the rows of the moves between spaces a crash cut off that the
// reader made (content.HalfMovesOf); none, logged, where they can't be listed.
func (sv *Server) ownHalfMoves(rq *shared.Req) (rows []halfMoveRow) {
	moves, err := sv.wk.Content.HalfMovesOf(rq.Who(), rq.Sharing)
	if err != nil {
		oplog.Logf("the Tasks page's rows of moves cut off are left out: %v", err)
	}
	for _, m := range moves {
		rows = append(rows, halfMoveRowOf(m, sv.wk.Store.Zone()))
	}
	return rows
}

// taskSwitcher: the list switcher: the pills, the view at place the current
// one; a view that has no pill is under More, which then names it. all: the
// lists the user sees (listPlaces).
func (sv *Server) taskSwitcher(rq *shared.Req, all []TaskPlace, place string) (*TasksMore, []TaskPlace) {
	more := sv.taskMore(rq, all, place)
	var places []TaskPlace
	if more != nil {
		places = sv.taskPlaces(rq)
		for i := range places {
			places[i].Current = places[i].Key == place
		}
	}
	return more, places
}

// tasksPageView: /tasks (tasks_page.html). List: the list shown, nil for
// all tasks and My tasks; Missing: the name ?list= gave when no
// list has it; Tag: the one tag ?tag= names; Places: the list switcher's
// pills and More its last one (nil: no switcher); Lists: every list the user
// sees, for Pin lists (listPlaces);
// Mine: the view is My tasks, LeftOutLists: the lists left out of it,
// UnassignedLists: those whose unassigned tasks are in it; Inbox:
// the view is the Inbox (InboxPrivate: the user's own);
// Unassigned: a shared list's open tasks that no one has (in a team);
// LeftOut: the list is left out of the user's My tasks; DeleteToGeneral: a
// deleted shared list's tasks go to the #general of its place when no list
// is named, DeleteGeneral (its ref: a space's is named with its space);
// LinkSections: a list's Backlinks. Menu: the ⋯ menu (Export tasks; with Write, for who may change
// tasks, New list…, a list's pin, Make shared…, a tag's Rename tag…, the
// pills' order; with Manage a list's Rename…, Delete…); Users: the user has a private folder (not a viewer), so New list… has its For. Pin: how the
// user pinned List ("", "1", "first": their first pinned list); Follow: whether they follow it; MoveTo: where its tasks can go
// when it is deleted. The …Name and …Error fields: a dialog back from a
// refusal.
type tasksPageView struct {
	view
	HalfMoves                       []halfMoveRow // the reader's own moves cut off (ownHalfMoves)
	LinksUnread                     bool          // a list's Backlinks may lack some (pageFrame.LinksUnread)
	Heading, Missing, Tag           string
	List                            *wiki.ListInfo
	Pin                             string
	Follow                          int // in a team, a shared or group's list: 1 the user follows it, -1 not; 0 no Follow in the menu
	MineUnassigned                  int // a shared list, to who has My tasks: 1 its unassigned tasks are in it, -1 not; 0 not offered in the menu
	MoveTo                          []wiki.ListInfo
	OpenInList                      int // the list's open tasks (Delete…'s "Close its open tasks")
	RenameName, RenameError         string
	RenameMerge                     string // a name in use: the yes to merging into it the form sends (tagRenameAsk)
	RenamedInPart                   string // a rename of the tag that left some with the old one, said (renamed=, kept=, kept_tabs=: pages.TagRenamedInPartSaid)
	SettingsKept                    int    // the tabs and tags of new tasks a rename of the tag would leave as the user can't change them (Rename tag… says it)
	ListRenameName, ListRenameError string
	DeleteError, ShareError         string // a refusal or question said again (listMenuOf)
	DeleteTo                        string // the list Delete… came back with (its tasks to go there)
	DeleteConfirm                   string // and the yes to its question the form sends (shared.ConfirmValue)
	DeleteClose                     bool   // the box it came back with
	ShareFor                        string // the For Make shared… came back with
	ShareConfirm                    string // and the yes to its question the form sends (shared.ConfirmValue)
	Menu, Write, Users              bool
	Manage                          bool   // the list is the user's to rename, delete and set (CanManageList)
	WritesList                      bool   // the user writes its tasks (CanWriteList): its unassigned ones are theirs to take
	ReadsAlone                      string // and where not, why (listReadsWhy), said below the heading as a page says it
	// Who sees it… (a shared or group's list's, for its owners): why the
	// dialog came back; Members: a group's list's members by name; Main
	// and Groups: whether the main space and which made spaces a For
	// offers, those the user writes in (SpacesWritten).
	ForError                  string
	ForValue                  string // what its For starts with: the list's place, or the one the dialog came back with
	ForConfirm                string // the yes to its question the form sends (shared.ConfirmValue): Save again goes on
	Members, Groups           []string
	Main                      bool
	Mine                      bool
	NewListName, NewListError string
	NewListFor                string      // what New list…'s For starts with ("group:dev"): the view's space, or what the dialog came back with
	NewListOpen               bool        // New list… opens with the page: back from a refusal, or a link's ?newlist_for=@dev (New list on a group's entry of Groups)
	NewListPlaces             []listPlace // the spaces New list… offers (newListPlaces)
	Places                    []TaskPlace
	More                      *TasksMore
	Lists                     []TaskPlace
	Inbox, InboxPrivate       bool
	LeftOutLists              []listLink
	UnassignedLists           []listLink // My tasks: the lists whose unassigned tasks are in it
	Unassigned                int
	GivenHref                 string
	Given                     int // My tasks: the open tasks the user made that someone else has (tasklogic.GivenToOthers)
	LeftOut, DeleteToGeneral  bool
	DeleteGeneral             string
	LinkSections              []linkSection
	TasksHTML, BreadcrumbHTML template.HTML
}

// MayPin: the user may pin lists here: not without the right to write tasks
// (as Pin in a list's ⋯ menu), nor while sharing.
func (v *tasksPageView) MayPin() bool { return v.Menu && v.Write }

// HasPins: a pinned list is among the places (More lists starts folded).
func (v *tasksPageView) HasPins() bool {
	for _, p := range v.Places {
		if p.Pinned {
			return true
		}
	}
	return false
}
