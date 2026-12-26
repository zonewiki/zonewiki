// Task lists: a list is a place a task is in, kept in a registry beside the
// task files (lists.json; package taskfiles) in the folder of the list's
// space: the main space's lists in main/_tasks/, a user's own in
// ~/<user>/home/_tasks/, a made space's in <name>/_tasks/. A task
// names its list (Task.List), and its file says which registry that name
// is in, so a task is seen by whoever is in its list's space (OwnerPlace).
// Here: the lists a user sees, their pins, and the operations on lists
// (make, pin, settings, tabs), which the routes and the MCP tools share, with
// the errors of their landing. A list deleted, shared or moved to another
// place is listmove.go's, its rename listrename.go's.

package tasks

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// listRegistries: the registries user reads, those of the owners whose
// task files they read (Store.Owners, which the access code tells the
// store): the shared one (empty for who isn't in the main space), with
// users their own (nil without, and for a connection that wasn't given
// it), and those of the groups they are in and of their private spaces
// (groups). A visitor sees no list.
func (tk *Tasks) listRegistries(user access.Asker) (shared, own *taskfiles.Registry, groups []*taskfiles.Registry) {
	shared = &taskfiles.Registry{}
	if user.Name == store.Visitor {
		return shared, nil, nil
	}
	for _, o := range tk.TaskFiles.Owners(user) {
		_, space := o.Space()
		switch {
		case o.Shared():
			shared = tk.TaskFiles.ReadLists(o)
		case o.Personal() && !space:
			own = tk.TaskFiles.ReadLists(o)
		default:
			groups = append(groups, tk.TaskFiles.ReadLists(o))
		}
	}
	return shared, own, groups
}

// TaskLists: the lists user sees, by their addresses where there is no
// page (ListInfo.Ref, ListRef): the main space's by name, their own as
// private/<name>, a space's as <space>/<name>. A name is one list's in its
// space (tasksyntax.RegTaken), so an address is one list's.
func (tk *Tasks) TaskLists(user access.Asker) map[string]tasksyntax.ListInfo {
	shared, own, groups := tk.listRegistries(user)
	out := map[string]tasksyntax.ListInfo{}
	regs := append(groups, shared)
	if own != nil {
		regs = append(regs, own)
	}
	for _, reg := range regs {
		for _, l := range reg.Lists {
			ref := tasksyntax.ListRef(l.Owner, l.Name)
			if _, taken := out[ref]; taken {
				continue // a name kept twice in one registry (a merge, a hand edit): the first counts
			}
			if info := tasksyntax.ListInfoOf(l, ref); l.Owner.Personal() || tk.CanSeeList(user, info) {
				out[ref] = info
			}
		}
	}
	return out
}

// ListOnPage: the list an embed's list=<address> shows on page: a plain
// name is the list of the page's space (ListsOwnerAt), so a page shows everyone
// who reads it the same list; off any page (page "") the main space's.
func (tk *Tasks) ListOnPage(ref, page string, lists map[string]tasksyntax.ListInfo) (tasksyntax.ListInfo, bool) {
	if page == "" {
		return tasksyntax.ResolveList(ref, lists)
	}
	return tasksyntax.ResolveListIn(ref, tk.ListsOwnerAt(page), lists)
}

// ListRefsOn: the addresses of lists as page writes them (ListRefOn): a
// list of the page's space by its name alone, the main space's from another
// space's page main/<name>; sorted. What the editor offers for an embed's
// list= on that page, so that what it writes shows the list picked.
func (tk *Tasks) ListRefsOn(page string, lists map[string]tasksyntax.ListInfo) []string {
	home := tk.ListsOwnerAt(page)
	refs := make([]string, 0, len(lists))
	for _, l := range lists {
		refs = append(refs, tasksyntax.ListRefOn(l.Owner, l.Name, home))
	}
	slices.Sort(refs)
	return refs
}

// ListHomeOf: the space a plain list name is read in on page, as an
// address names it (ListSpace: main, private, a space's name): what the
// browser reads its embeds' filter words in.
func (tk *Tasks) ListHomeOf(page string) string { return tasksyntax.ListSpace(tk.ListsOwnerAt(page)) }

// InboxOwner: whose files hold the tasks of user's Inbox, and whose
// registry their pins and the settings, tabs and order of their own views:
// their own. One with no private folder (Zonewiki, a visitor, a nameless
// asker) has none of these: the shared owner, which no write puts a task
// in no list of (inboxRefused), nor anything of one user's
// (OwnRegistryRefused).
func (tk *Tasks) InboxOwner(user access.Asker) access.Owner {
	if tk.PrivateFolder(user) != "" {
		return taskmodel.UserOwner(user.Name)
	}
	return taskmodel.SharedOwner()
}

// ListOwner: whose a task user puts in the list ref would be, as a
// write's "list" names it (listWritten, applyList's reading: for a new
// task, fresh, a space's general not made yet too): the Inbox's ("" too)
// their own; false where ref names no list they see, or the Inbox of one
// who has none (inboxRefused). For what depends on where its texts are
// kept (their links' space); whether user may put a task there is the
// write's to ask.
func (tk *Tasks) ListOwner(user access.Asker, ref string, fresh bool) (access.Owner, bool) {
	l, ok := tk.listWritten(user, ref, fresh)
	if !ok || l.Name == "" && tk.inboxRefused(user) != nil {
		return access.Owner{}, false
	}
	return l.Owner, true
}

// listWritten: the list a write's list ref (cleaned here) puts a task of
// user's in: for the Inbox ("" too) no name and their InboxOwner, else
// the list writtenList names (fresh: a new task's), false where that is
// none or one they don't see.
func (tk *Tasks) listWritten(user access.Asker, ref string, fresh bool) (tasksyntax.ListInfo, bool) {
	ref = tasksyntax.CleanList(ref)
	lists := tk.TaskLists(user)
	if ref == "" || tasksyntax.IsInbox(ref, lists) {
		return tasksyntax.ListInfo{Owner: tk.InboxOwner(user)}, true
	}
	l, ok := tk.writtenList(user, ref, lists, fresh)
	if !ok || !tk.CanSeeList(user, l) {
		return tasksyntax.ListInfo{}, false
	}
	return l, true
}

// inboxRefused: why user has no Inbox, pins nor My tasks of their own to
// write, if not: one with no private folder (InboxOwner's shared owner,
// whose Inbox, pins and settings are no one's), or one whose connection
// wasn't given it (LacksPrivate), refused as every task write refuses it
// the place (MayPutAt): a refusal, not a viewer's ReadOnly.
func (tk *Tasks) inboxRefused(user access.Asker) error {
	switch {
	case tk.PrivateFolder(user) == "":
		return refusal.Refuse(MsgTaskNoInbox)
	case tk.LacksPrivate(user):
		return tk.PrivateRefused(user)
	}
	return nil
}

// intoInbox: t put in user's Inbox: in no list, theirs, and no one's to do;
// refused, t as it was, for one who has none (inboxRefused).
func (tk *Tasks) intoInbox(user access.Asker, t *access.Task) error {
	if err := tk.inboxRefused(user); err != nil {
		return err
	}
	t.List, t.Owner, t.Assignee = "", tk.InboxOwner(user), ""
	return nil
}

// PinnedLists: the lists user pinned, in order: the pills of their list
// switcher, and nothing else. A user's pins are their own (their registry;
// none until they pin one); one with no private folder has none.
func (tk *Tasks) PinnedLists(user access.Asker, lists map[string]tasksyntax.ListInfo) []tasksyntax.ListInfo {
	owner := tk.InboxOwner(user)
	if owner.Shared() || tk.LacksPrivate(user) {
		return nil
	}
	var out []tasksyntax.ListInfo
	seen := map[string]bool{}
	for _, ref := range tk.TaskFiles.ReadLists(owner).Pinned {
		if l, ok := tasksyntax.ResolveList(ref, lists); ok && !seen[l.Ref] {
			seen[l.Ref] = true
			out = append(out, l)
		}
	}
	return out
}

// ---- My tasks ----

// HasMine: user has My tasks (access.HasMyTasks, by the settings now): an
// admin or an editor; a viewer, the visitor and a name the settings don't
// know have none, and list=mine shows them All tasks.
func (tk *Tasks) HasMine(user access.Asker) bool {
	return tk.HasMyTasks(tk.Settings(), user.Name)
}

// MineFilter: My tasks, the home view the Tasks links open and count: what
// is user's. A task of their own (a private one: in their Inbox or a
// private list) unless its list is left out (ListInfo.LeftOut), and a
// shared task assigned to them, wherever it is, while it is theirs: one
// that counts as no one's (AssigneeGone: they only read its space now) is
// in nobody's; a private task has no assignee, whatever name is on it. An
// unassigned shared task is its list's, not anyone's. Only who has My
// tasks (HasMine: no viewer) is shown it (ScopeFilter), and they can be
// given tasks. The browser has the same rule (TasksCore.inMine;
// go/testdata/mine_cases.json runs through both).
func (tk *Tasks) MineFilter(user access.Asker, lists map[string]tasksyntax.ListInfo) func(*access.Task) bool {
	return func(t *access.Task) bool {
		ref := tasksyntax.TaskListRef(t, lists)
		return tasksyntax.InMine(t, ref != "" && lists[ref].LeftOut(), user) && (t.Private() || !tk.AssigneeGone(t))
	}
}

// hasUpdates: user has an Updates view: anyone named who sees tasks (news
// is what someone else did).
func (tk *Tasks) hasUpdates(user access.Asker) bool {
	return user.Name != "" && user.Name != store.Visitor
}

// ScopeFilter: the tasks a view of scope shows user: My tasks (MineScope;
// every task to who has none, HasMine, whatever door named it), Updates
// (UpdatesScope: those with news for them), or what InScope says of a
// list's ref, "none" or "".
func (tk *Tasks) ScopeFilter(user access.Asker, scope string, lists map[string]tasksyntax.ListInfo) func(*access.Task) bool {
	if scope == tasksyntax.MineScope && tk.HasMine(user) {
		return tk.MineFilter(user, lists)
	} else if scope == tasksyntax.MineScope {
		scope = ""
	}
	if scope == tasksyntax.UpdatesScope {
		has := tk.hasUpdates(user)
		return func(t *access.Task) bool { return has && tk.NewsFor(t, user).Kind != "" }
	}
	inbox := tk.InboxOwner(user)
	return func(t *access.Task) bool { return tasksyntax.InScope(t, scope, lists, inbox) }
}

// mineRegistry: the registry My tasks' settings and order are in
// (InboxOwner's: the user's own), as user reads it: an empty one
// for an asker its user's private place isn't there for.
func (tk *Tasks) mineRegistry(user access.Asker) *taskfiles.Registry {
	if tk.LacksPrivate(user) {
		return &taskfiles.Registry{}
	}
	return tk.TaskFiles.ReadLists(tk.InboxOwner(user))
}

// MineParams: the params of My tasks (/tasks?list=mine) for user: its own
// settings ("mine" in InboxOwner's registry: the tab, Plan), of the source
// list=mine. A value that can't be read is left out, the others stay
// (ValidSettings).
func (tk *Tasks) MineParams(user access.Asker) tasksyntax.TasksParams {
	return tk.viewParams(tk.InboxOwner(user), tk.mineRegistry(user).Mine, tasksyntax.MineSettingKeys).With("list", tasksyntax.MineRef)
}

// InboxParams: the params of user's Inbox (/tasks?list=inbox): its own
// settings ("inbox" in the registry My tasks' are in: the tab, Plan), of
// the list inbox; as MineParams. None to who has no Inbox of their own
// (inboxRefused: never the shared registry's, as TabsOf).
func (tk *Tasks) InboxParams(user access.Asker) tasksyntax.TasksParams {
	var settings map[string]string
	if tk.inboxRefused(user) == nil {
		settings = tk.mineRegistry(user).Inbox
	}
	return tk.viewParams(tk.InboxOwner(user), settings, tasksyntax.MineSettingKeys).With("list", tasksyntax.InboxRef)
}

// AllParams: the params of All tasks (/tasks) for user: everyone's
// settings of it ("all" in the shared registry: AllSettingKeys), of every
// list. The registry is the main space's, so only who sees its tasks gets
// them (SeesShared); anyone else the defaults, as for a wiki that set none.
func (tk *Tasks) AllParams(user access.Asker) tasksyntax.TasksParams {
	var settings map[string]string
	if tk.SeesShared(user) {
		settings = tk.TaskFiles.ReadLists(taskmodel.SharedOwner()).All
	}
	return tk.viewParams(taskmodel.SharedOwner(), settings, tasksyntax.AllSettingKeys)
}

// viewParams: the params of a view no page's embed holds (My tasks, the
// Inbox, All tasks), from its settings as owner's registry has them: keys
// alone, a value that can't be read left out (ValidSettings); Src of no
// page, with the params as the dialog sees them.
func (tk *Tasks) viewParams(owner access.Owner, settings map[string]string, keys []string) tasksyntax.TasksParams {
	raw := tasksyntax.SetEmbedArgs("", tasksyntax.ValidSettings(settings, keys, tk.TaskFiles.ListsPath(owner)))
	p := tasksyntax.ParseTasksParams(raw)
	p.Src = &tasksyntax.EmbedSrc{Index: -1, Raw: raw}
	return p
}

// SeesShared: user sees the shared lists and their registry, kept in the
// main space (OwnerPlace): they are in it, and no visitor (CanSeeTask's
// rule).
func (tk *Tasks) SeesShared(user access.Asker) bool {
	return user.Name != store.Visitor && tk.Sees(tk.OwnerPlace(taskmodel.SharedOwner()), user)
}

// TabsOf: set s of user's tabs as a view shows them (TabsIn), what the page
// draws and a save of them compares with (SetTabs' was): My tasks' and the
// Inbox's from user's own registry, to who has one (inboxRefused: never the
// shared registry's, where InboxOwner would point one with no private
// folder); those of All tasks as AllTabs gives them. nil: not user's to
// see, whom the view shows its default (or nothing of their own) instead.
func (tk *Tasks) TabsOf(user access.Asker, s tasksyntax.TabSet) []tasksyntax.TaskTab {
	if s == tasksyntax.MineTabs || s == tasksyntax.InboxTabs {
		if tk.inboxRefused(user) != nil {
			return nil
		}
		return tasksyntax.TabsIn(tk.mineRegistry(user), s, tk.TaskFiles.ListsPath(tk.InboxOwner(user)))
	}
	shared, own := tk.AllTabs(user)
	if s == tasksyntax.SharedAllTabs {
		return shared
	}
	return own
}

// AllTabs: the two sets of tabs of All tasks user gets, from one read of
// their registries (listRegistries): everyone's to who sees the shared
// registry (SeesShared), their own to who has a registry of their own;
// nil where not (TabsOf).
func (tk *Tasks) AllTabs(user access.Asker) (shared, own []tasksyntax.TaskTab) {
	sharedReg, ownReg, _ := tk.listRegistries(user)
	if tk.SeesShared(user) {
		shared = tasksyntax.TabsIn(sharedReg, tasksyntax.SharedAllTabs, tk.TaskFiles.ListsPath(taskmodel.SharedOwner()))
	}
	if ownReg != nil {
		own = tasksyntax.TabsIn(ownReg, tasksyntax.OwnAllTabs, tk.TaskFiles.ListsPath(taskmodel.UserOwner(user.Name)))
	}
	return shared, own
}

// ListTabs: the tabs of the list l (one of user's TaskLists) as they are
// drawn for user: its shared set (ListTabsOf), and user's own of it
// (OwnListTabs) from their own registry as listRegistries reads it, never
// another's: nil for one who has none (a visitor, a connection not given
// it) and on a private list, whose tabs are the list's alone (own ones
// stored before it was made private are left in the registry, unread),
// none where it can't be read (ReadLists' empty registry).
func (tk *Tasks) ListTabs(user access.Asker, l tasksyntax.ListInfo) (shared, own []tasksyntax.TaskTab) {
	if _, ownReg, _ := tk.listRegistries(user); ownReg != nil && !l.Private() {
		own = tasksyntax.OwnListTabs(ownReg, l.Ref, tk.TaskFiles.ListsPath(taskmodel.UserOwner(user.Name)))
	}
	return tasksyntax.ListTabsOf(l), own
}

// SetMineParams writes user's settings of My tasks with those of set
// changed, in a commit by user; was: the params as the dialog saw them.
func (tk *Tasks) SetMineParams(user access.Asker, was string, set map[string]string) error {
	return tk.setOwnViewParams(user, was, set, commitwords.MySettingsChanged, viewSettings{shown: tk.MineParams,
		kept: func(reg *taskfiles.Registry) *map[string]string { return &reg.Mine }})
}

// SetInboxParams writes user's settings of their Inbox ("inbox" in their
// registry) as SetMineParams does My tasks'.
func (tk *Tasks) SetInboxParams(user access.Asker, was string, set map[string]string) error {
	return tk.setOwnViewParams(user, was, set, commitwords.InboxSettingsChanged, viewSettings{shown: tk.InboxParams,
		kept: func(reg *taskfiles.Registry) *map[string]string { return &reg.Inbox }})
}

// SetAllParams writes everyone's settings of All tasks ("all" in the
// shared registry) as SetMineParams does My tasks', for who may change them
// (AllTasksRefused).
func (tk *Tasks) SetAllParams(user access.Asker, was string, set map[string]string) error {
	if err := tk.AllTasksRefused(user); err != nil {
		return err
	}
	return tk.setViewParams(user, was, set, commitwords.AllSettingsChanged, viewSettings{owner: taskmodel.SharedOwner(),
		keys: tasksyntax.AllSettingKeys, shown: tk.AllParams,
		kept: func(reg *taskfiles.Registry) *map[string]string { return &reg.All }})
}

// OwnRegistryRefused: why user may not write their own registry (their
// pins, My tasks' order, the settings and tabs of My tasks and the Inbox,
// their own tabs of All tasks and of lists), nil when they may: what every
// such write asks before it reads a list or a registry, and what a page
// offers the settings and tabs by. The account and the connection first
// (CapRefused), so that who changes nothing anywhere is told that alone,
// nothing of their private place; then whether there is one to write
// (inboxRefused).
func (tk *Tasks) OwnRegistryRefused(user access.Asker) error {
	if err := tk.CapRefused(user, tk.OwnerPlace(tk.InboxOwner(user))); err != nil {
		return err
	}
	return tk.inboxRefused(user)
}

// setOwnViewParams: setViewParams of a view whose settings are user's own
// (My tasks', the Inbox's), for who may write their registry
// (OwnRegistryRefused, asked before InboxOwner would name another's).
func (tk *Tasks) setOwnViewParams(user access.Asker, was string, set map[string]string, words commitwords.Word, v viewSettings) error {
	if err := tk.OwnRegistryRefused(user); err != nil {
		return err
	}
	v.owner, v.keys = tk.InboxOwner(user), tasksyntax.MineSettingKeys
	return tk.setViewParams(user, was, set, words, v)
}

// viewSettings: where the settings of a view no page's embed holds are
// kept, for a write of them (setViewParams).
type viewSettings struct {
	owner access.Owner // whose registry
	keys  []string     // the settings the view has
	shown func(access.Asker) tasksyntax.TasksParams
	kept  func(*taskfiles.Registry) *map[string]string // their field of the registry
}

// setViewParams: v's settings with those of set changed, set checked, was
// (the params as the dialog saw them) compared under the lock, in a commit
// by user with words. Its callers ask first who may.
func (tk *Tasks) setViewParams(user access.Asker, was string, set map[string]string, words commitwords.Word, v viewSettings) error {
	set, err := tasksyntax.CheckEmbedSettings(set, v.keys)
	if err != nil {
		return err
	}
	return tk.changeRegistry(user, v.owner, words.Say(), func(reg *taskfiles.Registry) error {
		if v.shown(user).Src.Raw != was {
			return tasksyntax.ErrEmbedChanged
		}
		kept := v.kept(reg)
		*kept = tasksyntax.KeepOtherSettings(tasksyntax.ParseTasksParams(tasksyntax.SetEmbedArgs(was, set)).M, *kept, v.keys)
		return nil
	})
}

// errRegistryUnchanged: what a change of ChangeRegistry answers when it
// changes nothing: no write and no commit, and nil to the caller.
var errRegistryUnchanged = errors.New("registry unchanged")

// changeRegistry: owner's registry, read strictly under the lock (one that
// can't be read refuses), changed by change (its error refuses;
// errRegistryUnchanged writes nothing), written and committed by user with
// words.
func (tk *Tasks) changeRegistry(user access.Asker, owner access.Owner, words commitwords.Subject, change func(*taskfiles.Registry) error) error {
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	return tk.changeRegistryLocked(user, owner, words, change)
}

// changeRegistryLocked: ChangeRegistry, under the task files' lock its
// caller holds.
func (tk *Tasks) changeRegistryLocked(user access.Asker, owner access.Owner, words commitwords.Subject, change func(*taskfiles.Registry) error) error {
	reg, err := tk.TaskFiles.ReadListsStrict(owner)
	if err != nil {
		return err
	}
	if err := change(reg); err != nil {
		if errors.Is(err, errRegistryUnchanged) {
			return nil
		}
		return err
	}
	path, err := tk.TaskFiles.WriteListsLocked(user, owner, reg)
	if err != nil {
		return err
	}
	return tk.commitLists(user, words, path)
}

// AllTasksRefused: why user may not change All tasks (its settings,
// everyone's tabs of it), nil when they may: it is kept in the shared
// registry, the main space's, which is no registry to who isn't in it (not
// found) and its owners' to change (OwnsTasksAt), as they would manage one
// of its lists.
func (tk *Tasks) AllTasksRefused(user access.Asker) error {
	p := tk.OwnerPlace(taskmodel.SharedOwner())
	if !tk.Sees(p, user) {
		return refusal.RefuseAs(refusal.RefusedNotFound, shared.MsgNoList, "all")
	}
	if err := tk.MayWriteTasksAt(user, p); err != nil {
		return err
	}
	if !tk.OwnsTasksAt(user, p) {
		return refusal.RefuseAs(refusal.RefusedReadOnly, msgAllTasksNotOwner)
	}
	return nil
}

// TabsRefused: why user may not change set s of their tabs, nil when they
// may; what a save asks (SetTabs) and the page offers by (data-tabs-whose).
// Everyone's of All tasks are the shared registry's (AllTasksRefused); My
// tasks', the Inbox's and one's own of All tasks are in user's registry, so one with
// no private folder, or not given it, has none and is refused before any
// registry is named (InboxOwner would name the shared one).
func (tk *Tasks) TabsRefused(user access.Asker, s tasksyntax.TabSet) error {
	if s == tasksyntax.SharedAllTabs {
		return tk.AllTasksRefused(user)
	}
	return tk.OwnRegistryRefused(user)
}

// SetTabs writes set s of user's tabs (My tasks', the Inbox's, everyone's
// of All tasks, their own of All tasks) as tabs, in a commit by user; own
// tabs of none take the key out (everyone's tabs alone then), and write
// nothing where there is none. was: the set as the page
// showed it (TabsIn), compared under the lock with a strict read of the one
// registry written: anything else is ErrTabsChanged, a registry that can't
// be read refuses (never "no tabs").
func (tk *Tasks) SetTabs(user access.Asker, s tasksyntax.TabSet, was, tabs []tasksyntax.TaskTab) error {
	if err := tk.TabsRefused(user, s); err != nil {
		return err
	}
	owner := taskmodel.UserOwner(user.Name)
	if s == tasksyntax.SharedAllTabs {
		owner = taskmodel.SharedOwner()
	}
	tabs, err := tasksyntax.CheckTabs(tabs, s)
	if err != nil {
		return err
	}
	words := commitwords.MyTabsChanged.Say()
	switch s {
	case tasksyntax.SharedAllTabs:
		words = commitwords.AllTabsChanged.Say()
	case tasksyntax.OwnAllTabs:
		words = commitwords.OwnAllTabsChanged.Say()
	case tasksyntax.InboxTabs:
		words = commitwords.InboxTabsChanged.Say()
	}
	return tk.changeRegistry(user, owner, words, func(reg *taskfiles.Registry) error {
		if !slices.Equal(tasksyntax.TabsIn(reg, s, tk.TaskFiles.ListsPath(owner)), was) {
			return tasksyntax.ErrTabsChanged
		}
		if len(tabs) == 0 && reg.Raw(s.Key()) == nil {
			return errRegistryUnchanged
		}
		raw := tasksyntax.EncodeTabs(tabs, 4)
		if len(tabs) == 0 {
			raw = nil
		}
		reg.SetRaw(s.Key(), raw)
		return nil
	})
}

// MineOrder: the manual order of user's My tasks as the view shows it, task
// ids first to last. It is the view's own (their registry's "order"): a list's order (Task.SortOrder) is the list's,
// for everyone who looks at it, and what one ranks in My tasks, across
// lists, moves nothing there. Until they rank something it is the order
// a view over several spaces shows their tasks in (OpenOrder).
func (tk *Tasks) MineOrder(user access.Asker) []string {
	return tasksyntax.MineOrderOf(tk.mineRegistry(user), tk.TaskFiles.Open(user), tk.MineFilter(user, tk.TaskLists(user)), tk.SpaceOrder(user))
}

// ReorderMine changes the manual order of user's My tasks by the moves that
// moves gives for the order as it is (tasksyntax.MineOrderOf: a task not yet placed
// there is placed where it is shown, first), in a commit by user: no task
// is written, and no list's order changes. The moves are given, and move,
// only what user sees; they are made in the whole order
// (tasksyntax.MineOrderToSave), so a task a limited connection wasn't given,
// or that can't be read now, keeps its place in it.
func (tk *Tasks) ReorderMine(user access.Asker, message commitwords.Subject, moves func(order []string) ([]tasksyntax.TaskMove, error)) error {
	if err := tk.mineOrderRefused(user); err != nil {
		return err
	}
	// Read before the lock (Store.Lock): a task made or reopened since is one
	// not seen, and keeps its place.
	open, in := tk.TaskFiles.Open(user), tk.MineFilter(user, tk.TaskLists(user))
	return tk.changeRegistry(user, tk.InboxOwner(user), message, func(reg *taskfiles.Registry) error {
		shown := tasksyntax.MineOrderOf(reg, open, in, tk.SpaceOrder(user))
		made, err := moves(slices.Clone(shown))
		if err != nil {
			return err
		}
		closed := map[string]bool{} // as of now, under the lock: what is let go is closed
		_, done := tk.taskRecords(user)
		for _, d := range done {
			closed[d.Task.ID] = true
		}
		order := tasksyntax.MineOrderToSave(reg, shown, closed)
		reg.Order, reg.OrderSet = tasksyntax.MoveIDs(order, tasksyntax.MovesAmong(shown, made)), true
		return nil
	})
}

// mineOrderRefused: why user can't change the order of their My tasks:
// OwnRegistryRefused, but in the order's own words to one whose private
// place not being there for them is all there is against it (LacksPrivate).
func (tk *Tasks) mineOrderRefused(user access.Asker) error {
	if tk.LacksPrivate(user) && tk.CapRefused(user, tk.OwnerPlace(tk.InboxOwner(user))) == nil {
		return refusal.Refuse(msgListMineNoPrivate)
	}
	return tk.OwnRegistryRefused(user)
}

// minePlaceRefused: what PositionMine would refuse to put the task id at
// pos with, were the open tasks open: asked before they are written, under
// the task files' lock the caller holds, so that the task isn't changed by
// a call that is then refused. Its registry unread is an error too.
func (tk *Tasks) minePlaceRefused(user access.Asker, open []*access.Task, id string, pos tasklogic.OrderPos) error {
	if err := tk.mineOrderRefused(user); err != nil {
		return err
	}
	reg, err := tk.TaskFiles.ReadListsStrict(tk.InboxOwner(user))
	if err != nil {
		return err
	}
	_, err = movesToPlace(tasksyntax.MineOrderOf(reg, open, tk.MineFilter(user, tk.TaskLists(user)), tk.SpaceOrder(user)), []string{id}, pos)
	return err
}

// PositionMine puts the tasks ids, in that order, at pos in the manual
// order of user's My tasks (an assistant's update_task with mine): the
// first at the top, at the bottom, or right after or before pos's task,
// each next one after the one before it. Refused with nothing changed for
// a task that isn't in My tasks.
func (tk *Tasks) PositionMine(user access.Asker, ids []string, pos tasklogic.OrderPos, message commitwords.Subject) error {
	return tk.ReorderMine(user, message, func(order []string) ([]tasksyntax.TaskMove, error) { return movesToPlace(order, ids, pos) })
}

// movesToPlace: PositionMine's moves in the order of My tasks as it is, or
// its refusal.
func movesToPlace(order, ids []string, pos tasklogic.OrderPos) ([]tasksyntax.TaskMove, error) {
	for _, id := range append(slices.Clone(ids), pos.Task) {
		if id != "" && !slices.Contains(order, id) {
			return nil, refusal.Refuse(msgListMineNotInOrder)
		}
	}
	if slices.Contains(ids, pos.Task) {
		return nil, refusal.Refuse(tasklogic.MsgPositionItself)
	}
	var rest []string
	for _, id := range order {
		if !slices.Contains(ids, id) {
			rest = append(rest, id)
		}
	}
	var after, before string
	switch pos.At {
	case "top":
	case "bottom":
		if len(rest) > 0 {
			after = rest[len(rest)-1]
		}
	case "after":
		after = pos.Task
	case "before":
		before = pos.Task
	default:
		return nil, refusal.Refuse(tasklogic.MsgPositionUnknown)
	}
	var moves []tasksyntax.TaskMove
	for _, id := range ids {
		if !slices.ContainsFunc(moves, func(m tasksyntax.TaskMove) bool { return m.ID == id }) {
			moves = append(moves, tasksyntax.TaskMove{ID: id, After: after, Before: before})
			after, before = id, ""
		}
	}
	return moves, nil
}

// ---- operations ----

// ListUnread: why the lists of the space ref names (a plain name's: the
// main space) can't be read, so that ref, which no list has, may be one of
// them; nil where they can, and where user doesn't see that space's lists:
// to them its names are as those of a space that isn't there.
func (tk *Tasks) ListUnread(user access.Asker, ref string) error {
	at, _, ok := tasksyntax.AddressedList(ref, taskmodel.SharedOwner(), taskmodel.UserOwner(user.Name))
	if !ok || !slices.Contains(tk.TaskFiles.Owners(user), at) || !at.Personal() && !tk.SeesTasksAt(user, tk.OwnerPlace(at)) {
		return nil
	}
	_, err := tk.TaskFiles.ReadListsStrict(at)
	return err
}

// noList: what a write to the list ref, which user sees none of, is
// refused with: that there is no such list, or ErrCorrupt where it can't be
// told (ListUnread).
func (tk *Tasks) noList(user access.Asker, ref string) error {
	if err := tk.ListUnread(user, ref); err != nil {
		return err
	}
	return refusal.RefuseAs(refusal.RefusedNotFound, shared.MsgNoList, tasksyntax.CleanList(ref))
}

// listForWrite: the list ref names for user, which they may change; none is
// refused by noList.
func (tk *Tasks) listForWrite(user access.Asker, ref string, lists map[string]tasksyntax.ListInfo) (tasksyntax.ListInfo, error) {
	if err := tk.MayWriteTasks(user); err != nil {
		return tasksyntax.ListInfo{}, err
	}
	l, ok := tasksyntax.ResolveList(ref, lists)
	if !ok || !tk.CanSeeList(user, l) {
		return tasksyntax.ListInfo{}, tk.noList(user, ref)
	}
	return l, tk.MayWriteTasksAt(user, tk.OwnerPlace(l.Owner))
}

// listForManage: the list ref names for user, which they may rename,
// delete and set (CanManageList): its owners and its space's owners, for a
// shared list.
func (tk *Tasks) listForManage(user access.Asker, ref string, lists map[string]tasksyntax.ListInfo) (tasksyntax.ListInfo, error) {
	l, err := tk.listForWrite(user, ref, lists)
	if err != nil {
		return l, err
	}
	if !tk.CanManageList(user, l) {
		return tasksyntax.ListInfo{}, refusal.RefuseSaid(refusal.RefusedReadOnly, tasksyntax.NotOwnerMsg(l))
	}
	return l, nil
}

// listFilesApart: of the files a list's op wrote (paths), those of
// user's commit, of the place of owner (the list's), and the others by
// place (RepointedApart), for Zonewiki's landings after it (LandApart):
// the pins in users' own registries (the actor's, those a rename takes
// along or a delete drops), the pages of other places a rename rewrites.
func (tk *Tasks) listFilesApart(user access.Asker, owner access.Owner, paths []string) (mine []string, theirs []shared.PlaceFiles) {
	return tk.RepointedApart(user, []place.Place{tk.OwnerPlace(owner)}, nil, tasksyntax.NonEmpty(paths))
}

// commitLists lands what a list operation wrote, by user, under the task
// files' lock the caller holds: its registries, pending until then
// (WriteListsOf), in one version (CommitFilesLocked); its error as
// listsLanded tells it.
func (tk *Tasks) commitLists(user access.Asker, message commitwords.Subject, paths []string) error {
	paths = tasksyntax.NonEmpty(paths)
	if len(paths) == 0 {
		return nil
	}
	return listsLanded(tk.TaskFiles.CommitFilesLocked(user, message, false, paths...))
}

// cleanGroup: the space a list is to be of, as it is named ("dev" or "@dev";
// "" or "everyone", NoGroupsWord: none, a shared list), or why that can't
// be: a space's list is its members', so it is one of a space user is in
// (SpacesFor, a group's or a made one), or a list they would no longer
// see. A space user isn't in and one there is not are refused in the same
// words: the refusal tells no one which spaces there are. Who may reopen a
// closed one is told it is closed (WriteRefused), and refused though it is
// open again by now: "" without an error would be the main space.
func (tk *Tasks) cleanGroup(user access.Asker, text string) (string, error) {
	g := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(text)), "@")
	at, ok := tk.GroupPlace(g)
	switch {
	case g == "" || g == people.NoGroupsWord:
		return "", nil
	case strings.HasPrefix(g, tasksyntax.NoSpaceMark):
		return "", refusal.Refuse(msgListGroupNotMember, strings.TrimPrefix(g, tasksyntax.NoSpaceMark))
	case !place.GroupNameRE.MatchString(g):
		return "", refusal.Refuse(msgListGroupUnknown, g)
	case ok && tk.MayRestore(user, at):
		return "", refusal.RefuseSaid(refusal.RefusedReadOnly, tk.WriteRefused(user, at))
	case !ok || !tk.Sees(at, user):
		return "", refusal.Refuse(msgListGroupNotMember, g)
	}
	return g, nil
}

// ListSpaceOwner: whose lists the word word of a list's address names
// (ListAddress.Space, "" read as where there is no page: the main space;
// "main", "private" user's own, "private/<space>" one of their private
// spaces, a made space's name), and whether user
// sees the tasks kept there (SeesTasksAt). False alike for a word that
// names no space, a space they aren't in and one their connection wasn't
// given, so what says so tells nothing of which spaces there are.
func (tk *Tasks) ListSpaceOwner(user access.Asker, word string) (access.Owner, bool) {
	if strings.Contains(word, "/") && tasksyntax.ParseListAddress(word+"/x").Space != word {
		return access.Owner{}, false
	}
	owner, _, ok := tasksyntax.AddressedList(word+"/x", taskmodel.SharedOwner(), tk.InboxOwner(user))
	if word == "" {
		owner, ok = taskmodel.SharedOwner(), true
	}
	return owner, ok && tk.SeesTasksAt(user, tk.OwnerPlace(owner))
}

// newListAsked: the name and the place of the list user asks to make
// (CreateListOp's name, private and group), refused where it won't do.
func (tk *Tasks) newListAsked(user access.Asker, name string, private bool, group string) (list string, owner access.Owner, err error) {
	if err := tk.MayWriteTasks(user); err != nil {
		return "", owner, err
	}
	if list, err = tasksyntax.CheckListName(name); err != nil {
		return "", owner, err
	}
	if owner, err = tk.newListOwner(user, private, group); err != nil {
		return "", owner, err
	}
	if err := tk.MayPutAt(user, owner); err != nil {
		return "", owner, err
	}
	if err := tk.GeneralNameRefused(user, list, owner, false); err != nil {
		return "", owner, err
	}
	return list, owner, nil
}

// generalNameRefused: refused where user would give a list of owner's
// place the name general, or one that looks like it (tasksyntax.IsGeneral), and
// doesn't own that place (OwnsTasksAt, which is false where who owns it
// can't be read): that list takes the place's tasks that lose theirs, and
// is its owners' alone (CanManageList). A user's own place and private
// spaces are theirs. Another name or place, or the place's owners, mend
// it, so it is invalid (Refuse), which the dialogs say again in place;
// brought: the list comes there by its name (Who sees…, Make shared…),
// so no other name is chosen.
func (tk *Tasks) GeneralNameRefused(user access.Asker, name string, owner access.Owner, brought bool) error {
	switch {
	case !tasksyntax.IsGeneral(name) || owner.Personal() || tk.OwnsTasksAt(user, tk.OwnerPlace(owner)):
		return nil
	case brought:
		return refusal.Refuse(MsgListGeneralMoveNotOwner, name, tasksyntax.PlaceWords(owner))
	}
	return refusal.Refuse(MsgListGeneralNotOwner, name, tasksyntax.PlaceWords(owner))
}

// broughtNameRefused: why user can't bring a list called name to the shared
// place to by Who sees… or Make shared…: its name has a lock
// (mdtext.HasLockSign), from before that was refused, and would read as
// private to those who see it there; or it is general
// (GeneralNameRefused).
func (tk *Tasks) broughtNameRefused(user access.Asker, name string, to access.Owner) error {
	if mdtext.HasLockSign(name) {
		return refusal.Refuse(msgListLockMove, name)
	}
	return tk.GeneralNameRefused(user, name, to, true)
}

// newListOwner: whose a new list is, or one moved (listPlaceFor), by CreateListOp's private and group:
// the main space's, a made space's (cleanGroup), user's own, or with
// private and group, user's private space of that name, which their
// connection was given and whose file is there (ListSpaceOwner): any
// other name, theirs or not, is refused alike, so what says so tells
// nothing of another's spaces, and the list is never made among their own
// instead.
func (tk *Tasks) newListOwner(user access.Asker, private bool, group string) (access.Owner, error) {
	if !private {
		g, err := tk.cleanGroup(user, group)
		if err != nil || g == "" {
			return taskmodel.SharedOwner(), err
		}
		return taskmodel.SpaceOwner(g), nil
	}
	space := strings.ToLower(strings.TrimSpace(group))
	switch {
	case tk.PrivateFolder(user) == "":
		return taskmodel.SharedOwner(), refusal.Refuse(msgListPrivateNameless)
	case tk.LacksPrivate(user):
		return taskmodel.SharedOwner(), tk.PrivateRefused(user)
	case space == "":
		return taskmodel.UserOwner(user.Name), nil
	}
	owner, ok := tk.ListSpaceOwner(user, tasksyntax.AddressPrivate+"/"+space)
	if _, kept := owner.Space(); !ok || !kept {
		return taskmodel.SharedOwner(), refusal.Refuse(msgListNoPrivateSpace, strings.TrimSpace(group))
	}
	return owner, nil
}

// newListRegistry: the registry of owner the new list called list goes
// into, read under the task files' lock, which the caller holds; refused
// where a list of that space has the name (tasksyntax.RegTaken), which user sees, as
// they may put a list there (MayPutAt): a list of a space they aren't in
// leaves every name free.
func (tk *Tasks) newListRegistry(user access.Asker, list string, owner access.Owner) (*taskfiles.Registry, error) {
	reg, err := tk.TaskFiles.ReadListsStrict(owner)
	if err != nil {
		return nil, err
	}
	if tasksyntax.RegTaken(reg, list) {
		return nil, refusal.RefuseAs(refusal.RefusedExists, msgListExists, list)
	}
	return reg, nil
}

// CheckNewList: why CreateListOp of the same name, private and group would
// be refused, nil when it would make the list; nothing is written. New
// list…'s dialog says its refusal again from it, of the name alone.
func (tk *Tasks) CheckNewList(user access.Asker, name string, private bool, group string) error {
	list, owner, err := tk.newListAsked(user, name, private, group)
	if err != nil {
		return err
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	_, err = tk.newListRegistry(user, list, owner)
	return err
}

// NewListAt: the list the address ref names where no list has it, read on
// page ("": where there is no page, the main space's for a plain name), as
// CreateListOp takes it: its name, and private or the made space whose it
// is (NewListPlace: private and the name for one of user's private spaces); false where user may not make it (CheckNewList: they aren't in that
// space, don't write there, the name is refused or taken), which answers a
// space they aren't in as one there isn't.
func (tk *Tasks) NewListAt(user access.Asker, ref, page string) (name string, private bool, space string, ok bool) {
	home := taskmodel.SharedOwner()
	if page != "" {
		home = tk.ListsOwnerAt(page)
	}
	own := tk.InboxOwner(user)
	owner, name, named := tasksyntax.AddressedList(ref, home, own)
	whose, _ := owner.User()
	mine, _ := own.User()
	if !named || owner.Personal() && (!own.Personal() || whose != mine) {
		return "", false, "", false
	}
	private, space = tasksyntax.NewListPlace(owner)
	return name, private, space, tk.CheckNewList(user, name, private, space) == nil
}

// NewListPrivateSpaces: user's private spaces besides the personal one
// where they may make a list (New list…'s For), each its name and its
// label (MarkLabel), asked as CreateListOp asks (newListOwner: their own,
// their connection given Private, its file there and read; MayPutAt).
func (tk *Tasks) NewListPrivateSpaces(user access.Asker) []access.Choice {
	var out []access.Choice
	for _, sp := range tk.PrivateSpaces(user) {
		if owner, err := tk.newListOwner(user, true, sp.Name); err == nil && tk.MayPutAt(user, owner) == nil {
			out = append(out, access.Choice{Value: sp.Name, Label: tk.MarkLabel(tk.OwnerPlace(owner), user)})
		}
	}
	return out
}

// CreateListOp makes a list called name, shared or (private) user's own,
// or (private and group) one of their private spaces' (newListOwner);
// returns its address (ListRef). A name of a list they see is refused. pin:
// the new list is pinned for user, last (it would else be out of sight
// under More): in the same commit where the pin is in the list's own
// registry, else in Zonewiki's commit right after (listFilesApart). group: a group user is in whose list it
// is (cleanGroup; "": a shared list, for everyone), kept in its folder.
func (tk *Tasks) CreateListOp(ph shared.PagesHeld, user access.Asker, name string, private, pin bool, group string, suffix commitwords.Subject) (string, error) {
	if err := tk.CheckHeld(ph, "CreateListOp"); err != nil {
		return "", err
	}
	list, owner, err := tk.newListAsked(user, name, private, group)
	if err != nil {
		return "", err
	}
	// The pin is kept with the user's own lists: none for an asker who has
	// none, or whom they aren't there for (inboxRefused).
	pin = pin && tk.inboxRefused(user) == nil
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	reg, err := tk.newListRegistry(user, list, owner)
	if err != nil {
		return "", err
	}
	made := tasksyntax.NewListEntry(list)
	made.Owner = owner
	// A shared or group's list belongs to who made it.
	if !owner.Personal() && tk.PrivateFolder(user) != "" {
		made.SetOwners([]string{user.Name})
	}
	reg.Lists = append(reg.Lists, made)
	pins, err := tk.newListPinned(user, owner, list, reg, pin)
	if err != nil {
		return "", err
	}
	path, err := tk.TaskFiles.WriteListsLocked(user, owner, reg)
	if err != nil {
		return "", err
	}
	paths := path
	if pins != reg {
		if path, err = tk.TaskFiles.WriteListsLocked(user, tk.InboxOwner(user), pins); err != nil {
			return "", err
		}
		paths = append(paths, path...)
	}
	mine, theirs := tk.listFilesApart(user, owner, paths)
	ref := tasksyntax.ListRef(owner, list)
	err = tk.commitLists(user, commitwords.ListCreated.Say(list)+suffix, mine)
	if err != nil && !pagefiles.WrittenAnyway(err) {
		return ref, err // refused, nothing saved: the pin goes with the list
	}
	// Who followed a list of this name that a start took away (ErrListStays,
	// ErrListPartly) didn't ask for this one.
	tk.listFollowsMoved(owner, list, taskmodel.SharedOwner(), "")
	// The list is made (its commit may have failed): so is its pin.
	return ref, errors.Join(err, tk.LandApart(ph, user, commitwords.NewListPinned.Say(), shared.PinsApart(theirs), nil))
}

// newListPinned: CreateListOp's registry that holds user's pins, with the
// new list list of owner pinned where pin: the user's registry, which is
// reg, the list's own, unless the list is shared. Under TaskFiles' lock.
func (tk *Tasks) newListPinned(user access.Asker, owner access.Owner, list string, reg *taskfiles.Registry, pin bool) (*taskfiles.Registry, error) {
	if !pin {
		return reg, nil
	}
	pins := reg
	if tk.InboxOwner(user) != owner {
		var err error
		if pins, err = tk.TaskFiles.ReadListsStrict(tk.InboxOwner(user)); err != nil {
			return nil, err
		}
	}
	pins.Pinned = append(pins.Pinned, tasksyntax.ListRef(owner, list))
	return pins, nil
}

// GeneralFor: the list "general" of the place owner (the main space's, a
// space's), where a task of that place goes that loses its list (with
// users), and whether there is one there or can be: every place but a
// user's own has its own, whatever other places have, so a space's task
// never goes to another place's general. A user's own place has none: their tasks go to their
// Inbox. A list of the place whose name looks like general (tasksyntax.RegLike) is
// that list, as its name would be taken for it.
func (tk *Tasks) GeneralFor(owner access.Owner) (tasksyntax.ListInfo, bool) {
	if owner.Personal() {
		return tasksyntax.ListInfo{}, false
	}
	name := tasksyntax.GeneralListName
	if l := tasksyntax.RegLike(tk.TaskFiles.ReadLists(owner), tasksyntax.GeneralListName); l != nil {
		name = l.Name
	}
	return tasksyntax.ListInfo{Ref: tasksyntax.ListRef(owner, name), Name: name, Owner: owner}, true
}

// EnsureGeneralLocked: the list "general" of the place owner, made when
// it has none, nor one whose name looks the same (tasksyntax.GeneralIn); refused for
// a user's own place, which has none. Where a task of that place goes that loses its
// list. Returns the registry's path when it was written, "" when it wasn't.
func (tk *Tasks) EnsureGeneralLocked(owner access.Owner) (string, error) {
	reg, err := tk.TaskFiles.ReadListsStrict(owner)
	if err != nil {
		return "", err
	}
	if _, made := tasksyntax.GeneralIn(reg); !made {
		return "", nil
	}
	if owner.Personal() {
		return "", ErrListsChanged
	}
	paths, err := tk.TaskFiles.WriteListsOf(owner, reg)
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return tk.TaskFiles.ListsPath(owner), nil
}

// PinListOp pins the list user names ref ("1": last), makes it their first
// pinned list ("first"), or unpins it ("0"). The pins are the user's own
// (their registry); one with no private folder has none (inboxRefused).
func (tk *Tasks) PinListOp(user access.Asker, ref, pin string) error {
	if err := tk.OwnRegistryRefused(user); err != nil {
		return err
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	lists := tk.TaskLists(user)
	l, ok := tasksyntax.ResolveList(ref, lists)
	if !ok {
		return tk.noList(user, ref)
	}
	is := func(r string) bool { x, ok := tasksyntax.ResolveList(r, lists); return ok && x.Ref == l.Ref }
	words := commitwords.ListPinned.Say(l.Name)
	switch pin {
	case "0":
		words = commitwords.ListUnpinned.Say(l.Name)
	case "first":
		words = commitwords.ListPinnedFirst.Say(l.Name)
	}
	return tk.changeRegistryLocked(user, tk.InboxOwner(user), words, func(reg *taskfiles.Registry) error {
		switch pin {
		case "0":
			reg.Pinned = slices.DeleteFunc(reg.Pinned, is)
		case "1":
			if !slices.ContainsFunc(reg.Pinned, is) {
				reg.Pinned = append(reg.Pinned, l.Ref)
			}
		case "first":
			reg.Pinned = append([]string{l.Ref}, slices.DeleteFunc(reg.Pinned, is)...)
		default:
			return refusal.Refuse(msgListPinInvalid)
		}
		reg.PinsSet = true
		return nil
	})
}

// PinOrderOp puts user's pinned lists in the order refs names them (the
// row's pills, dragged): the pinned lists among refs first, as named, then
// the pinned ones it leaves out, as they were. Nothing is pinned or unpinned by it: a pin
// whose list user doesn't see now (its space closed or unreadable, a
// connection not given it) stays at its place among them (pinsReordered).
// An order that is the one they have writes nothing.
func (tk *Tasks) PinOrderOp(user access.Asker, refs []string) error {
	if err := tk.OwnRegistryRefused(user); err != nil {
		return err
	}
	return tk.changeRegistry(user, tk.InboxOwner(user), commitwords.PinsReordered.Say(), func(reg *taskfiles.Registry) error {
		pins, changed := pinsReordered(reg.Pinned, refs, tk.TaskLists(user))
		if !changed {
			return errRegistryUnchanged
		}
		reg.Pinned, reg.PinsSet = pins, true
		return nil
	})
}

// pinsReordered: the saved pins with those of lists (what the user sees) in
// the order refs names them, those it leaves out after them; a pin of no
// list there stays where it is in the row. changed: those of lists are in
// another order than before.
func pinsReordered(pins, refs []string, lists map[string]tasksyntax.ListInfo) (out []string, changed bool) {
	seen := func(ref string) string { l, _ := tasksyntax.ResolveList(ref, lists); return l.Ref }
	var was, now []string
	for _, pin := range pins {
		if ref := seen(pin); ref != "" && !slices.Contains(was, ref) {
			was = append(was, ref)
		}
	}
	for _, ref := range refs {
		if ref = seen(tasksyntax.CleanList(ref)); slices.Contains(was, ref) && !slices.Contains(now, ref) {
			now = append(now, ref)
		}
	}
	for _, ref := range was {
		if !slices.Contains(now, ref) {
			now = append(now, ref)
		}
	}
	changed = !slices.Equal(was, now)
	for _, pin := range pins {
		if seen(pin) == "" {
			out = append(out, pin)
		} else if len(now) > 0 { // none left: a list pinned twice (a hand edit) is so once
			out, now = append(out, now[0]), now[1:]
		}
	}
	return out, changed
}

// SetListTabs writes the shared set of tabs of the list user names ref
// (its entry's "tabs"), in a commit by user, as its settings are
// (changeListEntry): was, the set as the page showed it (ListTabsOf), is
// compared with the entry under the lock, another set ErrTabsChanged; the
// same set again writes nothing.
func (tk *Tasks) SetListTabs(user access.Asker, ref string, was, tabs []tasksyntax.TaskTab) error {
	tabs, err := tasksyntax.CheckTabs(tabs, tasksyntax.SharedAllTabs)
	if err != nil {
		return err
	}
	return tk.changeListEntry(user, ref, commitwords.ListTabsChanged, func(l tasksyntax.ListInfo, entry *taskfiles.List) error {
		shown := tasksyntax.ListTabsOf(tasksyntax.ListInfoOf(entry, l.Ref))
		if !slices.Equal(shown, was) {
			return tasksyntax.ErrTabsChanged
		}
		if slices.Equal(shown, tabs) {
			return errRegistryUnchanged
		}
		if entry.Extra == nil {
			entry.Extra = map[string]json.RawMessage{}
		}
		entry.Extra["tabs"] = tasksyntax.EncodeTabs(tabs, 6)
		return nil
	})
}

// SetOwnListTabs writes user's own tabs of the list they name ref (as
// their own of All tasks are: no Open; none takes them out) into their own
// registry's list_tabs, under the list's key (l.Ref) alone, in a commit by
// user. Who sees the list may, one who reads its space alone too; who has
// no own registry, a viewer and a read-only connection are refused before
// any list is read (OwnRegistryRefused), and then an unseen list and an
// unknown one alike (noList); a private list has no own tabs (ListTabs),
// so those are refused too (msgListPrivateOwnTabs). was: the tabs as the page showed them
// (OwnListTabs), compared under the lock with a strict read of user's
// registry (one that can't be read refuses, never an empty one written);
// a list_tabs that is no object is ErrCorrupt before that, kept as it is. No other
// key is touched, none pruned for a list TaskLists didn't give: a group
// registry it couldn't read would lose good tabs.
func (tk *Tasks) SetOwnListTabs(user access.Asker, ref string, was, tabs []tasksyntax.TaskTab) error {
	if err := tk.OwnRegistryRefused(user); err != nil {
		return err
	}
	tabs, err := tasksyntax.CheckTabs(tabs, tasksyntax.OwnAllTabs)
	if err != nil {
		return err
	}
	owner := taskmodel.UserOwner(user.Name)
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	l, ok := tasksyntax.ResolveList(ref, tk.TaskLists(user))
	if !ok || !tk.CanSeeList(user, l) {
		return tk.noList(user, ref)
	}
	if l.Private() {
		return refusal.Refuse(msgListPrivateOwnTabs)
	}
	return tk.changeRegistryLocked(user, owner, commitwords.OwnListTabsChanged.Say(l.Name), func(reg *taskfiles.Registry) error {
		shown := tasksyntax.OwnListTabs(reg, l.Ref, tk.TaskFiles.ListsPath(owner))
		before := string(reg.Raw("list_tabs"))
		if err := tasksyntax.SetOwnListTabs(reg, l.Ref, tabs); err != nil {
			return err
		}
		if !slices.Equal(shown, was) {
			return tasksyntax.ErrTabsChanged
		}
		// None saved over a key that holds no set (read as none) takes it out.
		if slices.Equal(shown, tabs) && (len(tabs) > 0 || string(reg.Raw("list_tabs")) == before) {
			return errRegistryUnchanged
		}
		return nil
	})
}

// SetListSettingsOp changes the settings of the list user names ref: set
// maps a setting (ListSettingKeys) to its value, "" taking it out.
func (tk *Tasks) SetListSettingsOp(user access.Asker, ref string, set map[string]string) error {
	set, err := tasksyntax.CheckEmbedSettings(set, tasksyntax.ListSettingKeys)
	if err != nil {
		return err
	}
	return tk.changeListEntry(user, ref, commitwords.ListSettingsChanged, func(_ tasksyntax.ListInfo, entry *taskfiles.List) error {
		for k, v := range set {
			if v == "" {
				delete(entry.Settings, k)
			} else {
				entry.Settings[k] = v
			}
		}
		return nil
	})
}

// changeListEntry: change made to the registry entry of the list user
// names ref, which they must be able to manage (listForManage), written
// and committed by user in words of the list's name; under the task files'
// lock, from a strict read of the list's registry: one that can't be read
// refuses (never an empty registry written over it), an entry gone since
// is msgListsChanged (never one added). change answering
// errRegistryUnchanged writes nothing.
func (tk *Tasks) changeListEntry(user access.Asker, ref string, words commitwords.Word, change func(tasksyntax.ListInfo, *taskfiles.List) error) error {
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	l, err := tk.listForManage(user, ref, tk.TaskLists(user))
	if err != nil {
		return err
	}
	return tk.changeRegistryLocked(user, l.Owner, words.Say(l.Name), func(reg *taskfiles.Registry) error {
		entry := reg.Find(l.Name)
		if entry == nil {
			return ErrListsChanged
		}
		return change(l, entry)
	})
}

// ErrListsChanged: a list operation refused as the lists changed since they
// were read, nothing written: a door tells it apart with errors.Is, as its
// dialog can't tell it from the names.
var ErrListsChanged = refusal.RefuseAs(refusal.RefusedConflict, msgListsChanged)

// ErrListMoveInPart: a list's move across stores made in part
// (msgListMoveInPart), told apart by its dialog, which can't tell it from
// the names.
var ErrListMoveInPart = refusal.RefuseAs(refusal.RefusedConflict, msgListMoveInPart)

// listsLanded: the error of the landing of a list op's registries,
// pending till then (CommitFilesLocked), as its user is told: placed
// and not committed (storage.ErrNotCommitted, ErrTakeBack too) is
// NotCommitted; refused before anything was placed (ErrChanged, ErrBusy,
// a step before placing), the registries are dropped at Unlock and
// nothing is saved: never NotCommitted. ErrChanged (a hand edit since
// the read) is msgListsChanged's refusal, read again; a refusal, a
// WriteError (its words and whether written) and ErrTakeBack (placed,
// taken back in part) are themselves; any other (a full disk) is a
// change not made (a WriteError not written: MsgListsNotSaved),
// never the store's text, which may name a path on the server.
func listsLanded(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, storage.ErrNotCommitted):
		return pagefiles.NotCommitted(err)
	case errors.Is(err, storage.ErrChanged):
		oplog.Logf("lists' landing refused: %v", err)
		return ErrListsChanged
	}
	var said *pagefiles.WriteError
	if _, refused := refusal.RefusalOf(err); refused || errors.As(err, &said) || errors.Is(err, storage.ErrTakeBack) {
		return err // its own words, and whether it was written, kept
	}
	return pagefiles.WriteFailed(shared.MsgListsNotSaved.With().String(), err)
}
