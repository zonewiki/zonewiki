// The [[tasks:]] embed: its HTML, its settings dialog (an embed's params
// written back into the page, a list's and All tasks' into the lists'
// registry), and the counts the Tasks links and the pinned lists show.

package web

import (
	"bytes"
	"cmp"
	"encoding/json"
	"html/template"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
)

const tasksPlaceholder = "ZONETASKSPLACEHOLDER"

// tasksEmbedView: what the tasks_embed template shows: a task app as its
// embed's params and the page it stands on say.
type tasksEmbedView struct {
	Tag, View     string           // View: the tab the embed's own view= opens on (openedTab), "" none: the tab the browser tab remembers, else SourceView
	SourceView    string           // the tab its source's Opens on names (openedTab), "" none: the leftmost
	List          string           // the list it shows, by its address (a ref); "" none
	ListHome      string           // the space a plain list name is read in (ListSpace; data-list-home): an embed's page's, "" where there is no page
	Out           string           // My tasks: the lists left out of it, their refs, "|" between
	Mine          string           // My tasks (list=mine, to who has it: HasMine): "1"; assignment counts there
	Updates       bool             // Updates (/updates): the tasks with news for the user, in no tab and no order
	Group         string           // none, day, person, list (tasksGroups) or "": the embed doesn't say
	Limit         string           // the Open tab's WIP limit, "" none (data-init-limit; the browser reads each filter tab's, data-tab-limit)
	Tabs          viewTabs         // the tabs it shows (tabsOf)
	TabHints      bool             // each filter tab says its filter on hover: not in sharing mode, where it may name a hidden list
	InstanceID    int              // which embed of the page
	Sfx           string           // "-<InstanceID>" after the first: its elements' ids end in it
	Headless      bool             // hidden: only its edit modal is used (the editor's Make task, a new task from any page)
	Keep          string           // "1": new tasks here are keep tasks
	Home          bool             // the Inbox or My tasks (data-home): its New task is the one the phone's Task tab clicks on its page
	NewTags       string           // new tasks' tags, comma-separated
	CanAssign     bool             // in a team, with someone to assign to: the modal has the Assignee field
	Team          bool             // someone else is in the wiki (team): Follow, and the tooltip's is:following
	News          bool             // the user has Updates (HasUpdatesFor): the tooltip's is:updated
	Assignee      string           // assignee=: whose tasks it shows
	PrivateFolder string           // the user's private folder: where a private task's pasted files go
	ListsJSON     string           // the lists the user sees, [{ref, name, space …}], as JSON: the List field's choices, and which the user follows
	ListPlaces    string           // the spaces New list… may make a list in, [{for, label}] as JSON (newListPlaces); "" none
	ListFor       string           // what New list…'s For starts with (newListFor): the space of the list shown or of the embed's page
	Unfollowed    string           // the tasks of lists the user follows that they unfollowed, ids with commas (listfollow.go)
	InboxPrivate  bool             // a task without a list is in the user's Inbox, private
	NewList       string           // the list a new task starts in, by its ref (data-new-list; embedNewList): its page's space's general; "" as the view says
	NewListMade   bool             // NewList is there; false: the server makes it with the first task (data-new-list-pending)
	Settings      *embedSettingsAt // where the settings dialog writes; nil: no dialog (List settings… in the ⋯ menu)
	Menu          bool             // the ⋯ menu: Export tasks for whoever sees them, the rest as Writes and Settings say
	Writes        bool             // the user may write tasks here (data-writes): the menu's Import tasks…, Updates' Mark all read
	Data          template.HTML    // the page's data block of tasks (tasksInitial), as the first list's first child; "" none
}

// embedSettingsAt: where a task app's settings are written, for its
// dialog: the Index-th embed of Page as written (Raw; Index < 0: All
// tasks' with All, My tasks' with Mine, the Inbox's with Inbox; the
// browser saves to none of them without its marker), and the list it
// shows (List, a ref; its
// settings as JSON), "" for none.
// A list's own settings go to its registry, the embed's (the tab, a
// filter) to the page.
type embedSettingsAt struct {
	Page         string
	Index        int
	Raw          string
	Embed        bool // an embed on a page, whose params can be written there
	All          bool // All tasks on /tasks: its settings are everyone's (AllParams)
	Mine         bool // My tasks on /tasks: its settings are the user's (MineParams)
	Inbox        bool // the Inbox on /tasks: its settings are the user's (InboxParams)
	List         string
	ListSettings string
	Home         bool // the list can be left out of the user's My tasks (its setting home)
}

// viewKind: which tasks a task app shows, as a kind. The zero kind is a list
// the user doesn't see (noListHTML), and is never All tasks.
type viewKind int

const (
	viewUnseen viewKind = iota
	viewAll
	viewMine
	viewInbox
	viewUpdates
	viewList
	viewHeadless // hidden, for its edit modal alone (the editor's Make task, c t on any page): no view of any tasks
)

// appView: what a task app shows, worked out once (appViewOf) and handed to
// whatever draws a part of it.
type appView struct {
	kind   viewKind
	scope  string           // its tasks (paramsScope)
	list   wiki.ListInfo    // viewList: the list, as the user sees it
	params wiki.TasksParams // its settings, with an embed's own over them (onPage)
	page   string           // the page whose text holds the embed's params (params.Src); "" none: not an embed, or in a preview or an old version
	home   string           // the space a plain list name of its filter is read in (ListHome); "" where there is no page
}

// appViewOf: what a task app with params shows rq's user, a list's by its
// ref as they name it; page and home: appView's.
func (sv *Server) appViewOf(rq *shared.Req, params wiki.TasksParams, page, home string) appView {
	lists := sv.wk.Tasks.TaskListsFor(rq)
	v := appView{scope: paramsScope(params, lists, sv.wk.Tasks.HasMine(rq.Who())), params: params, page: page, home: home}
	list, seen := tasksyntax.ResolveList(params.Get("list"), lists)
	switch {
	case v.scope == tasksyntax.UpdatesScope:
		v.kind = viewUpdates
	case v.scope == tasksyntax.MineScope:
		v.kind = viewMine
	case v.scope == "":
		v.kind = viewAll
	case seen:
		v.kind, v.list = viewList, list
	case tasksyntax.IsInbox(v.scope, lists):
		v.kind = viewInbox
	}
	return v
}

// embedded: it is a [[tasks: …]] of a text, no page of its own.
func (v appView) embedded() bool { return v.params.Src != nil && v.params.Src.Index >= 0 }

// instance: which embed of its text it is, 0 the first and what is no embed.
func (v appView) instance() int {
	if v.embedded() {
		return v.params.Src.Index
	}
	return 0
}

// own: My tasks or the Inbox, each reader's own.
func (v appView) own() bool { return v.kind == viewMine || v.kind == viewInbox }

// onPage: what an embed on a page shows, with the settings of what it is
// (shown: a list's, My tasks', the Inbox's or All tasks'), and the page's
// own over them: the tab, the grouping, a filter (EmbedSettingKeys). An
// embed says which tasks and how it looks at them; what they are (a WIP
// limit, the tabs' names, keep and a new task's tags) is said once, where
// they are.
func onPage(shown, embed wiki.TasksParams) wiki.TasksParams {
	p := shown
	for _, k := range tasksyntax.EmbedSettingKeys {
		if embed.Has(k) {
			p = p.With(k, embed.Get(k))
		}
	}
	p.Src = embed.Src
	return p
}

// paramsScope: which tasks a view with these params shows, among the lists
// the user sees: Updates (updates=1: UpdatesScope, the Updates page's
// alone: no embed's), else its source (SourceScope): My tasks (list=mine:
// MineScope) to who has them (hasMine: Tasks.HasMine), one list's ref, or
// "" for every task (list=all, no list=, and list=mine to who has no My
// tasks). (Several lists as one are a request's, ?lists=: queryScope.)
func paramsScope(p wiki.TasksParams, lists map[string]wiki.ListInfo, hasMine bool) string {
	if tasksyntax.IsTrue(p.Get("updates")) {
		return tasksyntax.UpdatesScope
	}
	return tasksyntax.SourceScope(p.Get("list"), lists, hasMine)
}

// canAssign: Assign and its kin (the Assignee field, Assign…, the a key,
// Filter by person) are offered to me: in a team (team), with someone
// else to give a task to.
func (sv *Server) canAssign(me string) bool { return sv.canAssignIn(sv.wk.Store.Settings(), me) }

// canAssignIn: canAssign by the settings s, read once with the caller's.
func (sv *Server) canAssignIn(s *wiki.Settings, me string) bool {
	return sv.team(s, me) && slices.ContainsFunc(s.AssignableUsers(), func(n string) bool { return n != me })
}

// buildTasksEmbed renders the task app that shows shown for rq's user; a
// text's embeds are numbered as they stand in it (Src.Index); data: the
// page's block of tasks, "" none. It has the settings dialog (the ⋯ menu)
// where something can be written: the page's embed, the list it shows, the
// settings of All tasks; not for a viewer nor in sharing mode. The ⋯ menu
// itself is for whoever sees the tasks (Export tasks), not in sharing mode.
//
//zone:complex 21
func (sv *Server) buildTasksEmbed(rq *shared.Req, shown appView, data string) string {
	user, params := rq.Who(), shown.params
	if shown.kind == viewUnseen { // else tasks.js takes it for All tasks
		return sv.noListHTML(rq, tasksyntax.CleanList(params.Get("list")), shown.page, shown.instance())
	}
	lists := sv.wk.Tasks.TaskListsFor(rq)
	var settingsAt *embedSettingsAt
	menus := shown.kind != viewHeadless && rq != nil && !rq.Sharing
	if menus {
		settingsAt = sv.embedSettingsFor(user, shown)
	}
	keep := ""
	if tasksyntax.IsTrue(params.Get("keep")) {
		keep = "1"
	}
	tabs := sv.tabsOf(rq, shown)
	newList, made, choices := sv.embedNewList(rq, shown, lists)
	// view=: the tab (a view's name or one of the tabs drawn: openedTab), the
	// embed's own and its source's Opens on apart, the tab this browser tab
	// remembers between them (tasks.js).
	own, source := sv.embedViews(user, shown)
	v := tasksEmbedView{
		View: openedTab(own, tabs, sv.openedWhere(rq, shown, shown.page)), SourceView: openedTab(source, tabs, sv.openedWhere(rq, shown, "")),
		NewList: newList, NewListMade: made,
		Tag: params.Get("tag"), Group: tasksyntax.EmbedGroup(params), Settings: settingsAt, ListHome: shown.home,
		Limit: openLimit(tabs), Tabs: tabs, InstanceID: shown.instance(), Sfx: embedSfx(shown.instance()), Headless: shown.kind == viewHeadless,
		TabHints: rq != nil && !rq.Sharing,
		Keep:     keep, Home: shown.own(),
		NewTags:       strings.Join(tasksyntax.NewTaskTags(params), ","),
		CanAssign:     sv.canAssign(user.Name),
		Team:          sv.team(sv.wk.Store.Settings(), user.Name),
		News:          sv.wk.Tasks.HasUpdatesFor(rq),
		Assignee:      sv.assigneeParam(params),
		PrivateFolder: sv.wk.Access.PrivateFolder(user),
		ListsJSON:     sv.listChoicesJSON(rq, choices),
		Unfollowed:    strings.Join(sv.wk.Shared.WatchesOf(user.Name).Unfollowed, ","),
		InboxPrivate:  !sv.wk.Tasks.InboxOwner(user).Shared(),
		Data:          template.HTML(data),
		// The ⋯ menu where there are settings, or where the tasks are shown
		// for themselves: on /tasks, or an embed on its page's own view, not
		// in a preview or an old version.
		Menu: settingsAt != nil || menus && (shown.page != "" || !shown.embedded()),
	}
	// Import… is for who may write the tasks where they go, as apiImport
	// asks: into the list shown (CanWriteList, below), else each where its
	// own list says, which is no one place.
	v.Writes = v.Menu && sv.wk.Access.MayWriteTasks(user) == nil
	switch shown.kind {
	case viewUpdates:
		// Updates: news, in no tab; nothing to set, export or import.
		// Writes: Mark all read, for who may write tasks (what they have read
		// is kept with no list, in Zonewiki's own folder: no place's).
		v.Updates, v.Menu, v.Settings = true, false, nil
		v.Writes = rq != nil && sv.wk.Access.MayWriteTasks(user) == nil
	case viewMine:
		// My tasks: the browser needs the lists left out of it
		// (TasksCore.inMine, as mineFilter). Who has My tasks (HasMine: no
		// viewer) is one a task can be assigned to, so assignment counts.
		refs := slices.DeleteFunc(tasksyntax.SortedKeys(lists), func(ref string) bool { return !lists[ref].LeftOut() })
		v.Out, v.Mine = strings.Join(refs, "|"), "1"
	case viewList:
		v.List, v.Writes = shown.list.Ref, v.Menu && sv.wk.Access.CanWriteList(user, shown.list)
	case viewInbox:
		v.List = tasksyntax.InboxRef // the Inbox: the tasks in no list; a new one there is in none
	}
	// New list…'s For: where the user may make a list,
	// starting with the space of the embed's page, else of the list shown.
	if sv.wk.Access.PrivateFolder(user) != "" {
		places, view := sv.newListPlaces(user), homeFor(shown.home)
		if shown.home == "" && shown.kind == viewList {
			view = listFor(shown.list)
		}
		v.ListPlaces, v.ListFor = jsonobj.Text(places), newListFor(places, view)
	}
	var b bytes.Buffer
	if err := partials.ExecuteTemplate(&b, "tasks_embed", v); err != nil {
		oplog.Logf("task list embed: %v", err)
	}
	return b.String()
}

// embedSfx: what the ids of a text's i-th embed end in: "-<i>" after the
// first.
func embedSfx(i int) string {
	if i == 0 {
		return ""
	}
	return "-" + strconv.Itoa(i)
}

// embedNewList: the list a new task made in an embed of every task (no
// list, mine or updates; a tag filter too) on a page starts in, for who looks
// (rq): on a page of the main space or of a made space (v.home, its ListSpace)
// whose tasks they write (MayPutAt), that space's general (GeneralFor), so
// that the page's readers see what is typed there; whether it is there
// (made), and the lists the List field offers (choices): lists, with the
// general that isn't there yet, which CreateTask makes with the first task
// (writtenList). "" elsewhere, where the view decides (newTaskList in
// tasks.js): their own and private spaces' pages, a reader who doesn't
// write there, a view of one list, My tasks, the Inbox, an embed filtered
// by person (assignee=, whatever it names: a personal view, as My tasks,
// whose new task stays its typist's), c t's hidden app, and sharing mode.
func (sv *Server) embedNewList(rq *shared.Req, v appView, lists map[string]wiki.ListInfo) (ref string, made bool, choices map[string]wiki.ListInfo) {
	if rq == nil || rq.Sharing || v.kind != viewAll || v.page == "" || v.params.Has("assignee") || sv.wk.Access.PrivateFolder(rq.Who()) == "" {
		return "", false, lists
	}
	owner, ok := sv.wk.Tasks.ListSpaceOwner(rq.Who(), v.home)
	if !ok || owner.Personal() || sv.wk.Access.MayPutAt(rq.Who(), owner) != nil {
		return "", false, lists
	}
	g, _ := sv.wk.Tasks.GeneralFor(owner)
	if _, made = lists[g.Ref]; !made {
		choices = maps.Clone(lists)
		choices[g.Ref] = g
		return g.Ref, false, choices
	}
	return g.Ref, true, lists
}

// embedSettingsFor: where the settings dialog of a task app that shows v
// writes for user (buildTasksEmbed asks only where a dialog may be: not
// headless, not in sharing mode): the page's embed when user may write the
// page, else the view's own (sourceSettingsAt), and the settings of the
// list it shows when user may manage it. nil: nowhere.
func (sv *Server) embedSettingsFor(user asker.Asker, v appView) *embedSettingsAt {
	var at *embedSettingsAt
	switch src := v.params.Src; {
	case v.embedded() && v.page != "" && sv.wk.Access.CanWrite(user, v.page):
		at = &embedSettingsAt{Page: v.page, Index: src.Index, Raw: src.Raw, Embed: true}
	case src != nil && !v.embedded():
		at = sv.sourceSettingsAt(user, v)
	}
	if v.kind == viewList && sv.wk.Access.CanManageList(user, v.list) {
		at = withListSettings(at, v.list)
	}
	return at
}

// sourceSettingsAt: where the settings of a view that is no page's embed
// (params.Src.Index < 0) go, marked by what they are: My tasks' and the
// Inbox's, kept with the user's own lists (SetMineParams, SetInboxParams),
// where user's save of them would pass (OwnRegistryRefused); All
// tasks', in the shared registry, the main space's, where user owns it
// (setsAllTasks, SetAllParams), and a list's page alike, unmarked
// (its list's settings are withListSettings'). nil: user may set none.
func (sv *Server) sourceSettingsAt(user asker.Asker, v appView) *embedSettingsAt {
	sets := sv.setsAllTasks(user)
	if v.own() {
		sets = sv.wk.Tasks.OwnRegistryRefused(user) == nil
	}
	if !sets {
		return nil
	}
	return &embedSettingsAt{Index: -1, Raw: v.params.Src.Raw, Mine: v.kind == viewMine, Inbox: v.kind == viewInbox, All: v.kind == viewAll}
}

// withListSettings: at (a new one where nil) with the settings of list,
// which the user may manage, for its dialog (embedSettingsFor).
func withListSettings(at *embedSettingsAt, list wiki.ListInfo) *embedSettingsAt {
	if at == nil {
		at = &embedSettingsAt{Index: -1}
	}
	set := map[string]string{}
	for _, k := range tasksyntax.ListSettingKeys {
		if v := list.Params.Get(k); v != "" {
			set[k] = v
		}
	}
	if list.NoShare {
		set["noshare"] = "1"
	}
	at.List, at.ListSettings = list.Ref, jsonobj.Text(set)
	// Left out of My tasks counts for a list that is the user's own.
	at.Home = list.Private()
	return at
}

// listChoice: a list the user sees, as the task app's List field offers it
// and as it knows whether the user follows it.
type listChoice struct {
	Ref     string `json:"ref"` // its address (ListRef), what a task's "list" says
	Name    string `json:"name"`
	Private bool   `json:"private"`
	// Its space, as its address names it (ListSpace: main, private or a
	// space's name), and what the screen calls that space (SpaceTitle).
	Space      string `json:"space"`
	SpaceTitle string `json:"space_title"`
	// Store: the key of the space its tasks' texts resolve their links
	// from (place.OwnerSpace, as a task's "space": APITask), what a new
	// task's text or one moved to the list completes from
	// (js/completion.js taskTextPage).
	Store string `json:"store,omitempty"`
	// A group's list: the group, and its members, who see it (who of them
	// its tasks can be given to: WritersSaid, with the people).
	Group   string   `json:"group,omitempty"`
	Members []string `json:"members,omitempty"`
	// Following: the minute the user began to follow the list
	// (listfollow.go), what the browser's news rule reads; none: not.
	Following string `json:"following,omitempty"`
	// Owns: a shared list whose space the user owns
	// (OwnsTasksAt): its tasks are theirs to delete for good, and its
	// comments to remove, whoever made them (the task menu's Delete for
	// good…, a comment's ×). A private list's are its user's anyway.
	Owns bool `json:"owns,omitempty"`
	// Reads: the user sees the list but writes nothing in it (not
	// CanWriteList: who reads its space alone, a viewer): the task app
	// offers its tasks to read, nothing to change (tasklistrules.js writesTask).
	Reads bool `json:"reads,omitempty"`
	// Hidden: sharing mode hides the list (Req.ListHidden): the task app
	// shows its tasks and says its name nowhere (tasklistrules.js listLabel).
	Hidden bool `json:"hidden,omitempty"`
	// Unnamed: sharing mode says the list's name nowhere unasked (not
	// namesUnasked: Hidden, or a private or made space's): on no card, By
	// list heading or page's box; what the user opens names it
	// (tasklistrules.js unaskedLabel).
	Unnamed bool `json:"unnamed,omitempty"`
}

// listChoicesJSON: the lists rq's user sees, by their refs in order, as JSON
// (tasksEmbedView.ListsJSON).
func (sv *Server) listChoicesJSON(rq *shared.Req, lists map[string]wiki.ListInfo) string {
	choices := []listChoice{}
	follows := sv.wk.Tasks.FollowsList(rq.Who(), lists)
	for _, ref := range tasksyntax.SortedKeys(lists) {
		choices = append(choices, sv.listChoiceOf(rq, lists[ref], follows[ref]))
	}
	return jsonobj.Text(choices)
}

// listChoiceOf: the list l as the task app knows it (listChoice), for
// rq's user, who follows it since following ("" not).
func (sv *Server) listChoiceOf(rq *shared.Req, l wiki.ListInfo, following string) listChoice {
	user := rq.Who()
	return listChoice{Hidden: rq.ListHidden(l), Unnamed: !namesUnasked(rq, l), Ref: l.Ref, Name: l.Name, Private: l.Private(), Space: tasksyntax.ListSpace(l.Owner),
		SpaceTitle: sv.wk.Access.SpaceTitleTo(sv.wk.Access.OwnerPlace(l.Owner), user), Group: l.Group(), Members: sv.wk.Access.ListMembersTo(l, user), Following: following,
		Owns:  !l.Private() && sv.wk.Access.OwnsTasksAt(user, sv.wk.Access.OwnerPlace(l.Owner)),
		Reads: !sv.wk.Access.CanWriteList(user, l), Store: listStore(l.Owner)}
}

// listStore: listChoice's Store of a list of owner.
func listStore(owner taskmodel.Owner) string {
	key, _ := place.OwnerSpace(owner)
	return key
}

// noListHTML: what stands in the place of an embed whose list=<ref> no
// list has, on page ("": the Tasks page), for whoever looks: a line that
// says so, and a button that makes the list the address names there
// (NewListAt) for who may make it; instance: which embed of the page (its
// id, by which js/forms.js knows its form is Zonewiki's). In sharing mode it
// doesn't say the name: a list whose registry can't be read is none here too,
// and may be one that hides when sharing.
func (sv *Server) noListHTML(rq *shared.Req, ref, page string, instance int) string {
	data := map[string]any{"Ref": ref, "Name": tasksyntax.ParseListAddress(ref).Name, "Sfx": embedSfx(instance)}
	if rq != nil && rq.Sharing {
		data["Ref"] = ""
	} else if rq != nil {
		if name, private, space, ok := sv.wk.Tasks.NewListAt(rq.Who(), ref, page); ok {
			data["Create"], data["Name"], data["Private"], data["Group"] = true, name, private, space
		}
	}
	var b bytes.Buffer
	if err := partials.ExecuteTemplate(&b, "tasks_no_list", data); err != nil {
		oplog.Logf("task list embed: %v", err)
	}
	return b.String()
}

// setsAllTasks: user changes the settings of All tasks, kept in the shared
// registry, the main space's: AllTasksRefused, which a write asks, lets
// them, so the dialog is offered exactly when its save would pass.
func (sv *Server) setsAllTasks(user asker.Asker) bool {
	return sv.wk.Tasks.AllTasksRefused(user) == nil
}

// viewTab: a tab as the tab control draws it: Index counts the filter
// tabs before it (data-tab; Open's is -1), Own: one of the user's own
// tabs of All tasks or of the list shown (data-tab-own).
type viewTab struct {
	tasksyntax.TaskTab
	Index int
	Own   bool
	Over  bool // an own tab in the place of everyone's of its name (MergeTabs)
}

// viewTabs: the tabs a view shows (tabsOf), and for the save of a set of
// them (P4's dialog) each set the view has, as the save's was_tabs wants it
// (EncodeTabs; "" not this view's): Mine My tasks', Inbox the Inbox's,
// Shared everyone's of All tasks or of the list shown, Own the user's own
// of it; Whose: the sets the user may save here, by name ("mine"; "inbox";
// "own", "shared"), spaces
// between; List: the list shown (ListInfo.Ref, data-tabs-list), whose sets
// these are, "" for any other view.
type viewTabs struct {
	Tabs        []viewTab
	Mine, Inbox string
	Shared, Own string
	Whose       string
	List        string
}

// tabsOf: the tabs the view v shows rq's user. My tasks, on its page
// or in a list=mine embed on any page, and the Inbox, on its page or in a
// list=inbox embed: the viewer's own set (MineTabs, InboxTabs), to who has
// one, never the page writer's. All tasks, on /tasks or in an embed of no
// list on any page: everyone's (the shared registry's) to who sees the
// main space (SeesShared), else the default, then their own (OwnAllTabs)
// where they have a private place, MergeTabs. The list shown (one of rq's
// TaskLists), on its page or in a list= embed:
// listTabs, unless sharing mode hides it (ListHidden). Updates, the
// headless app, a list hidden and My tasks or the Inbox of one
// with no own registry: the default (DefaultTabs).
func (sv *Server) tabsOf(rq *shared.Req, v appView) viewTabs {
	user := rq.Who()
	switch v.kind {
	case viewMine:
		if tabs := sv.wk.Tasks.TabsOf(user, tasksyntax.MineTabs); tabs != nil {
			return viewTabs{Tabs: tabViews(tabs, nil), Whose: sv.tabsWhose(user, tasksyntax.MineTabs), Mine: string(tasksyntax.EncodeTabs(tabs, 4))}
		}
	case viewInbox:
		if tabs := sv.wk.Tasks.TabsOf(user, tasksyntax.InboxTabs); tabs != nil {
			return viewTabs{Tabs: tabViews(tabs, nil), Whose: sv.tabsWhose(user, tasksyntax.InboxTabs), Inbox: string(tasksyntax.EncodeTabs(tabs, 4))}
		}
	case viewAll:
		return sv.allTasksTabs(user)
	case viewList:
		if !rq.ListHidden(v.list) {
			return sv.listTabs(user, v.list)
		}
	}
	return viewTabs{Tabs: tabViews(tasksyntax.DefaultTabs(), nil)}
}

// openLimit: the WIP limit of the Open tab of tabs, "" none.
func openLimit(tabs viewTabs) string {
	for _, t := range tabs.Tabs {
		if t.Open {
			return t.Limit
		}
	}
	return ""
}

// openedTab: the tab view (a view= as written) opens on (OpenedTab): a
// view's name or one of tabs by its name, else ""; where: what a name no
// tab has is logged with, "" not at all (openedWhere).
func openedTab(view string, tabs viewTabs, where string) string {
	set := make([]tasksyntax.TaskTab, len(tabs.Tabs))
	for i, t := range tabs.Tabs {
		set[i] = t.TaskTab
	}
	return tasksyntax.OpenedTab(tasksyntax.EmbedView(wiki.TasksParams{M: map[string]string{"view": view}}), set, where)
}

// embedViews: the view= of v apart: the embed's own (an embed on a
// page, its view= as written there; "" elsewhere), and its source's Opens
// on (the view setting of the list, My tasks, the Inbox or All tasks).
// Where the page says none, params' view is the source's (onPage); where
// it says one, the source's is read again.
func (sv *Server) embedViews(user asker.Asker, v appView) (own, source string) {
	if !v.embedded() || !tasksyntax.ParseTasksParams(v.params.Src.Raw).Has("view") {
		return "", v.params.Get("view")
	}
	switch v.kind {
	case viewMine:
		source = sv.wk.Tasks.MineParams(user).Get("view")
	case viewList:
		source = v.list.Params.Get("view")
	case viewInbox:
		source = sv.wk.Tasks.InboxParams(user).Get("view")
	case viewAll:
		source = sv.wk.Tasks.AllParams(user).Get("view")
	}
	return v.params.Get("view"), source
}

// openedWhere: what a view= no tab has is logged with (the page, or the
// list on /tasks), "" where the reader isn't shown the set it was written
// for: a box on a page of each reader's own tabs (My tasks', the Inbox's),
// a list hidden or not seen, All tasks to who isn't shown everyone's.
func (sv *Server) openedWhere(rq *shared.Req, v appView, page string) string {
	switch {
	case v.own() && page != "", v.kind == viewList && rq.ListHidden(v.list), v.kind == viewUnseen,
		v.kind == viewAll && !sv.wk.Tasks.SeesShared(rq.Who()):
		return ""
	}
	return cmp.Or(page, "/tasks list="+v.params.Get("list"))
}

// listTabs: the tabs of the list l for user: its shared set, then their
// own of it (ListTabs), as All tasks merges them; whose: "shared" for who
// manages l (CanManageList), "own" where OwnRegistryRefused lets them, as
// the saves ask, but on a private list, whose tabs are the list's alone
// (its owner manages it): a new tab there asks no Just me / Everyone.
func (sv *Server) listTabs(user asker.Asker, l wiki.ListInfo) viewTabs {
	shared, own := sv.wk.Tasks.ListTabs(user, l)
	v := viewTabs{List: l.Ref, Shared: string(tasksyntax.EncodeTabs(shared, 4)), Tabs: tabsOver(tasksyntax.MergeTabs(shared, own), shared, own)}
	if own != nil {
		v.Own = string(tasksyntax.EncodeTabs(own, 4))
	}
	var whose []string
	if !l.Private() && sv.wk.Tasks.OwnRegistryRefused(user) == nil {
		whose = append(whose, "own")
	}
	if sv.wk.Access.CanManageList(user, l) {
		whose = append(whose, "shared")
	}
	v.Whose = strings.Join(whose, " ")
	return v
}

// allTasksTabs: the tabs of All tasks for user, as tabsOf says.
func (sv *Server) allTasksTabs(user asker.Asker) viewTabs {
	var v viewTabs
	shared, own := sv.wk.Tasks.AllTabs(user)
	if shared != nil {
		v.Shared = string(tasksyntax.EncodeTabs(shared, 4))
	} else {
		shared = tasksyntax.DefaultTabs()
	}
	if own != nil {
		v.Own = string(tasksyntax.EncodeTabs(own, 4))
	}
	v.Tabs, v.Whose = tabsOver(tasksyntax.MergeTabs(shared, own), shared, own), sv.tabsWhose(user, tasksyntax.OwnAllTabs, tasksyntax.SharedAllTabs)
	return v
}

// tabsOver: merged (MergeTabs of shared and own) as the tab control draws
// it (tabViews), each own tab in the place of a shared one of its name
// marked Over.
func tabsOver(merged, shared, own []tasksyntax.TaskTab) []viewTab {
	tabs := tabViews(merged, own)
	for i, t := range tabs {
		tabs[i].Over = t.Own && slices.ContainsFunc(shared, func(s tasksyntax.TaskTab) bool { return !s.Open && strings.EqualFold(s.Name, t.Name) })
	}
	return tabs
}

// tabsWhose: of sets, those user may save (TabsRefused, which the save
// asks), by name as data-tabs-whose has them, spaces between.
func (sv *Server) tabsWhose(user asker.Asker, sets ...tasksyntax.TabSet) string {
	names := map[tasksyntax.TabSet]string{tasksyntax.MineTabs: "mine", tasksyntax.InboxTabs: "inbox", tasksyntax.OwnAllTabs: "own", tasksyntax.SharedAllTabs: "shared"}
	var whose []string
	for _, s := range sets {
		if sv.wk.Tasks.TabsRefused(user, s) == nil {
			whose = append(whose, names[s])
		}
	}
	return strings.Join(whose, " ")
}

// tabViews: tabs as the tab control draws them (viewTab), those of own's
// names (a filter tab, as MergeTabs takes them) marked Own.
func tabViews(tabs, own []tasksyntax.TaskTab) []viewTab {
	out, n := make([]viewTab, 0, len(tabs)), 0
	for _, t := range tabs {
		v := viewTab{TaskTab: t, Index: -1}
		if !t.Open {
			v.Index, n = n, n+1
			v.Own = slices.ContainsFunc(own, func(o tasksyntax.TaskTab) bool { return strings.EqualFold(o.Name, t.Name) })
		}
		out = append(out, v)
	}
	return out
}

// ---- the settings dialog ----

// setEmbedParamsOp changes the params of the index-th [[tasks: …]] of the
// page slug (SetEmbedParams), in a commit by user.
func (sv *Server) setEmbedParamsOp(ph shared.PagesHeld, user asker.Asker, slug string, index int, was string, set map[string]string) error {
	set, err := tasksyntax.CheckEmbedSettings(set, tasksyntax.EmbedSettingKeys)
	if err != nil {
		return err
	}
	_, _, _, err = sv.wk.Pages.ChangePageOp(ph, user, slug, "Change the task list's settings on", "", func(old string) (string, error) {
		text, err := tasksyntax.SetEmbedParams(old, index, was, set)
		if err == nil && text == old {
			return "", refusal.RefuseAs(refusal.RefusedUnchanged, wiki.MsgTaskEmbedNothingToChange)
		}
		return text, err
	})
	if pe, ok := refusal.RefusalOf(err); ok && pe.Kind == refusal.RefusedUnchanged {
		return nil
	}
	return err
}

// tasksSettingsBody: what the settings dialog saves (tasksSettingsRoute).
type tasksSettingsBody struct {
	Page    string            `json:"page"`
	Index   int               `json:"index"`
	All     bool              `json:"all"`
	Mine    bool              `json:"mine"`
	Inbox   bool              `json:"inbox"`
	Own     bool              `json:"own"`
	List    string            `json:"list"`
	Was     string            `json:"was"`
	Set     map[string]string `json:"set"`
	Tabs    json.RawMessage   `json:"tabs"`
	WasTabs json.RawMessage   `json:"was_tabs"`
}

// setTabsOp writes a set of tabs as body names it: {mine: true} My
// tasks', {inbox: true} the Inbox's, {all: true} everyone's of All tasks,
// {all: true, own: true} the
// user's own of All tasks ([] takes them out) (SetTabs), {list: ref} the
// list's shared set (SetListTabs), {list: ref, own: true} the user's own
// tabs of it ([] takes them out) (SetOwnListTabs), each with tabs and
// was_tabs (the set as the page showed it). tabs goes with nothing else:
// a body of no such shape, or with set, page, index or was too, is
// refused before anything is read, so it never reaches another write.
func (sv *Server) setTabsOp(user asker.Asker, body tasksSettingsBody) error {
	if !body.namesOneTabSet() {
		return refusal.Refuse(wiki.MsgTabsBodyInvalid)
	}
	tabs, ok := tasksyntax.DecodeTabs(body.Tabs)
	was, wasOK := tasksyntax.DecodeTabs(body.WasTabs)
	if !ok || !wasOK {
		return refusal.Refuse(wiki.MsgTabsBodyInvalid)
	}
	if body.List != "" && body.Own {
		return sv.wk.Tasks.SetOwnListTabs(user, body.List, was, tabs)
	} else if body.List != "" {
		return sv.wk.Tasks.SetListTabs(user, body.List, was, tabs)
	}
	set := tasksyntax.MineTabs
	switch {
	case body.Own:
		set = tasksyntax.OwnAllTabs
	case body.All:
		set = tasksyntax.SharedAllTabs
	case body.Inbox:
		set = tasksyntax.InboxTabs
	}
	return sv.wk.Tasks.SetTabs(user, set, was, tabs)
}

// namesOneTabSet: body is a set of tabs alone (setTabsOp): tabs, exactly
// one of mine, inbox, all and list, own only with all or list, and none of set,
// page, index and was.
func (body tasksSettingsBody) namesOneTabSet() bool {
	shapes := 0
	for _, is := range []bool{body.Mine, body.Inbox, body.All, body.List != ""} {
		if is {
			shapes++
		}
	}
	return body.Tabs != nil && body.Set == nil && body.Page == "" && body.Index == 0 && body.Was == "" &&
		shapes == 1 && (!body.Own || body.All || body.List != "")
}

// namesOnePlace: a settings body (not of tabs) names one place, a page,
// All tasks, My tasks, the Inbox or a list: one naming several is refused
// before anything is read, rather than written to whichever is asked first.
func (body tasksSettingsBody) namesOnePlace() bool {
	n := 0
	for _, is := range []bool{body.Page != "", body.All, body.Mine, body.Inbox, body.List != ""} {
		if is {
			n++
		}
	}
	return n <= 1
}

// tasksSettingsRoute: the settings dialog's Save: {page, index, was, set}
// for an embed on a page, {all: true, was, set} for All tasks, {mine: true,
// was, set} for the user's My tasks, {inbox: true, was, set} for their
// Inbox, {list, set} for a list's own settings
// (list: its ref); set: the params to change, "" taking one out. A set of
// tabs, with tabs and was_tabs (of a list too): setTabsOp. Answers {ok}.
func (sv *Server) tasksSettingsRoute(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) error {
	var body tasksSettingsBody
	raw, err := io.ReadAll(r.Body)
	if err != nil || json.Unmarshal(raw, &body) != nil {
		return refusal.Refuse(wiki.MsgTaskBodyNotObject)
	}
	user := userOf(r)
	if body.Tabs != nil || body.Own || body.WasTabs != nil {
		err = sv.setTabsOp(user, body)
	} else if !body.namesOnePlace() {
		err = refusal.Refuse(wiki.MsgSettingsBodyInvalid)
	} else if body.List != "" {
		err = sv.wk.Tasks.SetListSettingsOp(user, body.List, body.Set)
	} else if body.Mine {
		err = sv.wk.Tasks.SetMineParams(user, body.Was, body.Set)
	} else if body.Inbox {
		err = sv.wk.Tasks.SetInboxParams(user, body.Was, body.Set)
	} else if body.All {
		err = sv.wk.Tasks.SetAllParams(user, body.Was, body.Set)
	} else {
		err = sv.setEmbedParamsOp(ph, user, body.Page, body.Index, body.Was, body.Set)
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	return nil
}

type tasksEmbed struct{ placeholder, html string }

// processTasksEmbeds swaps each [[tasks: …]] for a placeholder; the embeds'
// HTML replaces them after rendering (injectTasksEmbeds). page: the page
// rendered ("" none): a list=<name> there is the list of that name as the
// page has it (ListOnPage), and a name no list has a line that says so.
// settings: text is that page's as its file has it (a page view, not a
// preview or an old version), so the embeds get the settings dialog.
func (sv *Server) processTasksEmbeds(rq *shared.Req, text, page string, settings bool) (string, []tasksEmbed) {
	text, written := sv.maskTasksEmbeds(rq, text)
	if len(written) == 0 {
		return text, nil
	}
	at := ""
	if settings {
		at = page
	}
	lists, home := sv.wk.Tasks.TaskListsFor(rq), ""
	if page != "" {
		home = sv.wk.Tasks.ListHomeOf(page)
	}
	var embeds []tasksEmbed
	// What the page's lists show: the tasks it brings along are those
	// (tasksInitial), in the first list's own element.
	var found []appView
	var scopes []string
	for i, args := range written {
		params := tasksyntax.ParseTasksParams(args)
		params.Src = &wiki.EmbedSrc{Index: i, Raw: args}
		shown := appView{params: params} // viewUnseen: list=<name> that no list has
		if source, ok := sv.sourceShown(rq.Who(), tasksyntax.CleanList(params.Get("list")), page, lists); ok {
			shown = sv.appViewOf(rq, onPage(source, params), at, home)
			scopes = append(scopes, shown.scope)
		}
		found = append(found, shown)
	}
	data := ""
	if settings && len(scopes) > 0 {
		data = sv.tasksInitial(rq, scopes...)
	}
	for i, shown := range found {
		html := ""
		if shown.kind == viewUnseen {
			html = sv.noListHTML(rq, tasksyntax.CleanList(shown.params.Get("list")), page, i)
		} else {
			html = sv.buildTasksEmbed(rq, shown, data)
			data = ""
		}
		embeds = append(embeds, tasksEmbed{tasksPlaceholderOf(i), html})
	}
	return text, embeds
}

// tasksPlaceholderOf: what stands for a text's i-th [[tasks: …]].
func tasksPlaceholderOf(i int) string { return tasksPlaceholder + "_" + strconv.Itoa(i) }

// maskTasksEmbeds: text with each [[tasks: …]] as its placeholder, and what
// each says (tasksyntax.EmbedArgs), in their order. A public wiki's visitor
// sees no task, so no task list: the text reads as without its embeds.
func (sv *Server) maskTasksEmbeds(rq *shared.Req, text string) (masked string, written []string) {
	if rq.Who().Name == store.Visitor {
		return sv.tasksRE.ReplaceAllString(text, ""), nil
	}
	masked = sv.tasksRE.ReplaceAllStringFunc(text, func(m string) string {
		written = append(written, tasksyntax.EmbedArgs(sv.tasksRE.FindStringSubmatch(m)))
		return tasksPlaceholderOf(len(written) - 1)
	})
	return masked, written
}

// sourceShown: what an embed on page ("" none) whose list= is name shows
// (processTasksEmbeds): no list= or list=all, All tasks; list=mine,
// My tasks, to who has them (HasMine; All tasks to who hasn't);
// list=inbox, the Inbox (the tasks in no list); else the list of that name
// (ListOnPage). Each with its own settings, as /tasks shows it. false: no
// list the user sees has the name.
func (sv *Server) sourceShown(who asker.Asker, name, page string, lists map[string]wiki.ListInfo) (wiki.TasksParams, bool) {
	switch {
	case tasksyntax.IsMine(name, lists) && sv.wk.Tasks.HasMine(who):
		return sv.wk.Tasks.MineParams(who), true
	case tasksyntax.IsInbox(name, lists):
		return sv.wk.Tasks.InboxParams(who), true
	case name == "" || tasksyntax.IsMine(name, lists) || tasksyntax.IsAll(name, lists):
		return sv.wk.Tasks.AllParams(who), true
	}
	l, ok := sv.wk.Tasks.ListOnPage(name, page, lists)
	return l.Params, ok
}

// assignablePeople: who a task can be assigned to, and who asks ("me"): for
// the browser's completion, its cards and its @me; and by space, who writes
// there where not everyone does (WritersSaid). No names in sharing mode.
func (sv *Server) assignablePeople(r *http.Request) map[string]any {
	return sv.peopleToAssign(sharingOn(r), userOf(r))
}

// peopleToAssign: assignablePeople of a request in sharing mode or not,
// by user: those a text on no page can name (MentionableOn), nobody
// for who can't sign in (any more).
func (sv *Server) peopleToAssign(sharing bool, user asker.Asker) map[string]any {
	out := map[string]any{"users": []string{}, "me": user.Name}
	if sharing {
		return out
	}
	names := sv.wk.News.MentionableOn(user, "", true)
	if names == nil {
		return out
	}
	out["users"] = names
	if writers := sv.wk.Access.WritersSaid(user); len(writers) > 0 {
		out["writers"] = writers
	}
	return out
}

// tasksInitial: what a page view with a task list brings along, so the list
// is drawn when the page is, with no request of its own: the user's open
// tasks as GET /api/tasks answers them, and their notes' and comments' HTML
// as POST /api/render-notes would, in the tasks' order (js/taskdata.js
// initialTasks, js/tasktexts.js textsOf). A data block, which no browser
// runs; json.Marshal writes <, > and & as \u escapes, so no text in a task
// ends it.
//
// scopes: what the page's lists show (appView.scope of each): the tasks of
// any of them come along, and no others, so a page that shows My tasks or
// one list doesn't carry every open task the user sees, with every
// description rendered. A list of every task ("": All tasks, a tag's view)
// takes them all.
func (sv *Server) tasksInitial(rq *shared.Req, scopes ...string) string {
	if rq != nil && rq.Sharing { // Updates holds no task then (newsReader)
		scopes = slices.DeleteFunc(slices.Clone(scopes), func(s string) bool { return s == tasksyntax.UpdatesScope })
	}
	word := sv.wk.Tasks.TasksWord(rq.Who(), scopes...) // of these tasks: read before them (tasksapi.go, Zone-Tasks)
	tasks := sv.wk.Tasks.ViewTasks(rq.Who(), sv.wk.Tasks.OpenTasksFor(rq), sv.wk.Tasks.TaskListsFor(rq), func() []*access.Task { return sv.wk.Tasks.RecentClosedFor(rq) }, scopes...)
	block := map[string]any{}
	// Who a task can be assigned to and who looks, as GET
	// /api/tasks/assignable answers (js/taskutil.js setPeople): for a
	// signed-in name only, never a visitor (Visitor would list every name).
	if name := rq.Who().Name; name != "" && name != store.Visitor {
		// The request's sharing mode and user as newReq read them: none
		// for a Req made without a request.
		sharing, user := false, asker.Asker{}
		if rq.Asked != nil {
			sharing, user = rq.Sharing, rq.User
		}
		block["people"] = sv.peopleToAssign(sharing, user)
	}
	// Not a long list: its tasks are megabytes, and a page goes as it is
	// while GET /api/tasks answers gzipped (gzipTasks), a tenth of it. The
	// list then asks for its tasks when it starts, as one that starts later
	// does; it renders a card's texts when its details are opened anyway
	// (js/taskdata.js lazyTexts).
	if len(tasks) > lazyTextsFrom {
		return taskData(block)
	}
	block["word"], block["order"], block["tasks"] = word, sv.wk.Tasks.MineOrder(rq.Who()), sv.wk.Tasks.APITasks(newsReader(rq.Who(), rq != nil && rq.Sharing), tasks)
	notes := taskTexts(tasks, false)
	texts := make([]string, len(notes))
	for i, n := range notes {
		texts[i] = n.Text
	}
	block["notes"], block["comments"] = sv.renderNotes(rq, notes, false), sv.renderNotes(rq, taskTexts(tasks, true), true)
	block["keys"] = noteKeys(texts)
	return taskData(block)
}

// taskData: block as the page's data block of tasks (tasksInitial): a
// <script> of JSON (no browser runs it) in the first list's own element
// (buildTasksEmbed's data), where js/taskdata.js looks for it. Not found
// by an id: a page's raw HTML could give one of its elements that id
// first, with tasks of its own whose notes' "rendered HTML" would go
// into the cards as it is, and it can't make a <script> (the renderer's defuseHTML).
func taskData(block map[string]any) string {
	data, err := json.Marshal(block)
	if err != nil {
		oplog.Logf("task list embed: %v", err)
		return ""
	}
	return `<script type="application/json" class="tasks-initial">` + string(data) + `</script>`
}

// lazyTextsFrom: a page whose lists show more tasks than this doesn't bring
// them (the list asks for them), and such a list renders a card's texts
// when its details are opened (LAZY_FROM in js/taskdata.js is the same
// number).
const lazyTextsFrom = 150

// injectTasksEmbeds: the last first, as _1 is a prefix of _10.
func injectTasksEmbeds(html string, embeds []tasksEmbed) string {
	for i := len(embeds) - 1; i >= 0; i-- {
		e := embeds[i]
		html = strings.ReplaceAll(html, "<p>"+e.placeholder+"</p>", e.html)
		html = strings.ReplaceAll(html, e.placeholder, e.html)
	}
	return html
}

// taskCounts: the open tasks in Focus (started, or due today or earlier)
// and of those how many are overdue or due today, of My tasks (MineFilter):
// what the Tasks links open. With no list in the wiki that is every task.
// New only where the request has Updates: the counts kept are the user's,
// in sharing mode too.
func (sv *Server) taskCounts(rq *shared.Req) wiki.TaskCounts {
	kept := sv.wk.Tasks.KeptCountsFor(rq, "mine", func() wiki.TaskCounts {
		c := sv.countTasks(rq.Who(), sv.wk.Tasks.OpenTasksFor(rq), sv.wk.Tasks.TaskListsFor(rq), mineScopeParams)
		// New: every task with news for the user, wherever it is and also one
		// closed lately: what they gave away is not in My tasks.
		c.New = len(sv.wk.Tasks.UpdatesFor(rq.Who(), sv.wk.Tasks.OpenTasksFor(rq), sv.wk.Tasks.RecentClosedFor(rq)))
		return c
	})
	if !sv.wk.Tasks.HasUpdatesFor(rq) {
		kept.New = 0
	}
	return kept
}

// updatesParams: the params of the task app on Updates (/updates): which
// view it is, and nothing to set.
var updatesParams = wiki.TasksParams{}.With("updates", "1")

// mineScopeParams: params of the scope of My tasks, without its settings
// (MineParams has those), for counting.
var mineScopeParams = wiki.TasksParams{}.With("list", tasksyntax.MineRef)

// listLink: a list as a link under a heading: the list at /tasks?list=
// ("#name").
type listLink struct{ Href, Label string }

// leftOutLinks: the lists left out of the user's My tasks (LeftOut), as far
// as that counts for them: their own (private ones), A–Z; none in sharing
// mode (namesUnasked).
func (sv *Server) leftOutLinks(rq *shared.Req) []listLink {
	var links []listLink
	lists := sv.wk.Tasks.TaskListsFor(rq)
	for _, ref := range tasksyntax.SortedKeys(lists) {
		if l := lists[ref]; l.LeftOut() && l.Private() && namesUnasked(rq, l) {
			links = append(links, listLink{tasksyntax.ListHref(l.Ref), sv.listLabel(rq.Who(), l)})
		}
	}
	return links
}

// assigneeParam: an embed's assignee= as the browser gets it: lowercase,
// without "@".
func (sv *Server) assigneeParam(p wiki.TasksParams) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(p.Get("assignee"))), "@", "")
}

// countTasks: taskCounts of the open tasks the views with params show
// user (any of them; none: every task); lists: those user sees.
func (sv *Server) countTasks(user asker.Asker, tasks []*access.Task, lists map[string]wiki.ListInfo, params ...wiki.TasksParams) wiki.TaskCounts {
	day := tasksyntax.IsoDay(sv.wk.Tasks.Today())
	in := make([]func(*access.Task) bool, len(params))
	for i, p := range params {
		in[i] = sv.wk.Tasks.ScopeFilter(user, paramsScope(p, lists, sv.wk.Tasks.HasMine(user)), lists)
	}
	shows := func(t *access.Task) bool {
		for i, p := range params {
			if in[i](t) && tasksyntax.TagParamMatches(t, p.Get("tag")) &&
				sv.wk.Tasks.AssigneeParamMatches(t, p.Get("assignee"), user) {
				return true
			}
		}
		return len(params) == 0
	}
	var c wiki.TaskCounts
	for _, t := range tasks {
		if !shows(t) {
			continue
		}
		if tasklogic.TaskFocus(t, day) {
			c.Focus++
		}
		if tasklogic.TaskOverdue(t, day) {
			c.Overdue++
		} else if t.DueDate == day {
			c.Today++
		}
	}
	c.Count = c.Overdue + c.Today
	return c
}

// TaskPlace is an entry of the task list switcher (tasks_page.html): a
// list, or My tasks. Key names it for the counts' refresh (js/chrome.js):
// "list:<ref>", "all", "mine", "inbox". Pinned: a pinned list.
type TaskPlace struct {
	Key, Label, Title, Href  string
	Pinned, Private, Current bool
	Group                    string // a group's list: the group, for its 👥
	Space                    string // a group's list: what the screen calls its space (SpaceTitle), for its tooltip
	Counts                   wiki.TaskCounts
}

// namesUnasked: the list l is named where the user didn't ask for it (the
// list switcher, a card, a By list heading, a page's box or [[task:]] chip):
// in sharing mode only a list of the main space, unless that one is not for
// sharing. In the switcher one line stands for the lists of private and made
// spaces (TasksMore.Folded).
func namesUnasked(rq *shared.Req, l wiki.ListInfo) bool {
	return rq == nil || !rq.Sharing || l.Owner.Shared() && !rq.ListHidden(l)
}

// listsNamedUnasked: the lists rq's user sees that a page may name beside
// their tasks (namesUnasked); one not among them is linked to and named
// nowhere there (tasksyntax.TaskListRef is "").
func (sv *Server) listsNamedUnasked(rq *shared.Req) map[string]wiki.ListInfo {
	lists := sv.wk.Tasks.NamedListsFor(rq) // a copy
	maps.DeleteFunc(lists, func(_ string, l wiki.ListInfo) bool { return !namesUnasked(rq, l) })
	return lists
}

// taskPlaces: the pills of the list switcher: My tasks for who has it
// (HasMine; /tasks?list=mine, with the counts the Tasks links have, but
// the news: that is the bell's, Updates being a page of its own, not a
// place of Tasks), the Inbox (for who has one: not a
// viewer among users), then the pinned lists in their order, each at
// /tasks?list=, each with its counts; in sharing mode only those it names
// (namesUnasked), and no user's Inbox. What isn't pinned is under More
// (taskMore).
func (sv *Server) taskPlaces(rq *shared.Req) []TaskPlace {
	user := rq.Who()
	pinned, lists := sv.wk.Tasks.PinnedListsFor(rq), sv.wk.Tasks.TaskListsFor(rq)
	// My tasks: the Tasks links' counts but the news, which is the bell's.
	var out []TaskPlace
	if sv.wk.Tasks.HasMine(user) {
		mine := sv.taskCounts(rq)
		mine.New = 0
		out = append(out, TaskPlace{Key: "mine", Label: "My tasks", Title: "Your own tasks and what is assigned to you", Href: tasklogic.MineHref, Counts: mine})
	}
	if sv.wk.Tasks.HasInboxFor(rq) {
		p := sv.inboxPlace(user)
		p.Counts = sv.wk.Tasks.KeptCountsFor(rq, tasksyntax.InboxRef, func() wiki.TaskCounts {
			return sv.countTasks(user, sv.wk.Tasks.OpenTasksFor(rq), lists, sv.wk.Tasks.InboxParams(user))
		})
		out = append(out, p)
	}
	for _, l := range pinned {
		if !namesUnasked(rq, l) {
			continue
		}
		p := sv.listPlace(user, l)
		p.Title, p.Pinned = "Pinned list "+p.Label, true
		p.Counts = sv.wk.Tasks.KeptCountsFor(rq, "list:"+l.Ref, func() wiki.TaskCounts { return sv.countTasks(user, sv.wk.Tasks.OpenTasksFor(rq), lists, l.Params) })
		out = append(out, p)
	}
	return out
}

// inboxPlace: user's Inbox as a place of the switcher, without its counts.
func (sv *Server) inboxPlace(user asker.Asker) TaskPlace {
	return TaskPlace{Key: tasksyntax.InboxRef, Label: "Inbox", Title: "Inbox: new tasks land here", Href: tasksyntax.ListHref(tasksyntax.InboxRef),
		Private: !sv.wk.Tasks.InboxOwner(user).Shared()}
}

// listPlace: the list l as user sees it among the switcher's places, without
// counts.
func (sv *Server) listPlace(user asker.Asker, l wiki.ListInfo) TaskPlace {
	label := sv.listLabel(user, l)
	return TaskPlace{Key: "list:" + l.Ref, Label: label, Title: "List " + label, Href: tasksyntax.ListHref(l.Ref),
		Private: l.Private(), Group: l.Group(), Space: sv.groupSpaceTitle(user, l)}
}

// listLabel: the list l as a person reads it on the Tasks page (its
// pills, More, a list's heading; listLabel in tasklistrules.js the same in the
// browser): its name, and for every list but the main space's the title of
// its space before it ("Recipes / todo", one's own "Private / todo"), so
// two lists of one name in different spaces read apart. The name alone
// where user doesn't see its space (any more: SpaceTitleTo).
func (sv *Server) listLabel(user asker.Asker, l wiki.ListInfo) string {
	if l.Owner.Shared() {
		return l.Name
	}
	if title := sv.wk.Access.SpaceTitleTo(sv.wk.Access.OwnerPlace(l.Owner), user); title != "" {
		return title + " / " + l.Name
	}
	return l.Name
}

// groupSpaceTitle: what the screen calls the space of a group's list l,
// for the tooltip that says only its members see it; "" for any other,
// and where user doesn't see it (any more: SpaceTitleTo).
func (sv *Server) groupSpaceTitle(user asker.Asker, l wiki.ListInfo) string {
	if l.Group() == "" {
		return ""
	}
	return sv.wk.Access.SpaceTitleTo(sv.wk.Access.OwnerPlace(l.Owner), user)
}

// TasksMore: the switcher's last pill, More: the lists the user sees and
// hasn't pinned (Lists, A–Z, their own before the shared one of a name; no
// counts) and All tasks. Label: "More", or the view the page shows
// when that is one of these (Current: the pill is the shaded one; All: it
// is All tasks). Filter: enough lists that a field to find one by name
// helps. The pill has no number.
type TasksMore struct {
	Label        string
	Current, All bool
	Lists        []TaskPlace
	// Others: the lists for everyone that the user has nothing
	// in; Lists are then theirs: their private ones, those for some that
	// they are one of, and those for everyone with a task assigned to them.
	// Among forty lists of a company the few that are one's own come first.
	Others []TaskPlace
	Filter bool
	// Folded: sharing mode is on, and the line All your lists stands for the
	// lists namesUnasked leaves out: always, as a missing line would say
	// that there is none.
	Folded bool
}

// moreFilterFrom: how many lists More holds before it has a filter field.
const moreFilterFrom = 8

// taskMore: More for a page whose view is place (a TaskPlace's key, "all",
// or "" for none); nil when the wiki has no list to switch between, and so
// no switcher; in sharing mode there is always one (TasksMore.Folded).
//
//zone:complex 19
func (sv *Server) taskMore(rq *shared.Req, place string) *TasksMore {
	lists := sv.wk.Tasks.TaskListsFor(rq)
	isPinned := map[string]bool{}
	for _, l := range sv.wk.Tasks.PinnedListsFor(rq) {
		isPinned[l.Ref] = true
	}
	more, user := &TasksMore{Label: "More", Folded: rq.Sharing}, rq.Who()
	places := map[string]TaskPlace{} // by the list's ref, each worked out once
	any := more.Folded
	rest := make([]wiki.ListInfo, 0, len(lists))
	for _, l := range lists {
		if !namesUnasked(rq, l) {
			continue
		}
		any = true
		if !isPinned[l.Ref] {
			rest = append(rest, l)
			places[l.Ref] = sv.listPlace(user, l)
		}
	}
	if !any {
		return nil
	}
	// The main space's lists first, then the others by space and name, as
	// their labels read (listLabel).
	slices.SortFunc(rest, func(a, b wiki.ListInfo) int {
		if c := cmp.Compare(btoi(!a.Owner.Shared()), btoi(!b.Owner.Shared())); c != 0 {
			return c
		}
		if c := strings.Compare(strings.ToLower(places[a.Ref].Label), strings.ToLower(places[b.Ref].Label)); c != 0 {
			return c
		}
		return strings.Compare(a.Ref, b.Ref)
	})
	// Which of them are the user's.
	var has map[string]bool
	if sv.wk.Access.PrivateFolder(user) != "" {
		has = map[string]bool{}
		for _, t := range sv.wk.Tasks.OpenTasksFor(rq) {
			if !t.Owner.Personal() && t.Assignee == user.Name {
				has[tasksyntax.TaskListRef(t, lists)] = true
			}
		}
	}
	for _, l := range rest {
		p := places[l.Ref]
		p.Current = place == p.Key
		if p.Current {
			more.Label, more.Current = p.Label, true
		}
		if has == nil || l.Private() || l.Group() != "" || has[l.Ref] {
			more.Lists = append(more.Lists, p)
		} else {
			more.Others = append(more.Others, p)
		}
	}
	if place == "all" {
		more.Label, more.Current, more.All = "All tasks", true, true
	}
	more.Filter = len(more.Lists)+len(more.Others) >= moreFilterFrom
	return more
}

// placeCounts: each place's counts by its key (GET /api/tasks/due-count?places=1):
// the pills'.
func (sv *Server) placeCounts(rq *shared.Req) map[string]wiki.TaskCounts {
	out := map[string]wiki.TaskCounts{}
	for _, p := range sv.taskPlaces(rq) {
		out[p.Key] = p.Counts
	}
	return out
}
