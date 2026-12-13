// Task lists: a list is a place a task is in, kept in a registry beside the
// task files (lists.json; package taskfiles) in the folder of the list's
// space: the main space's lists in _tasks/, a user's own in
// spaces/~/<user>/_tasks/, a made space's in spaces/<name>/_tasks/. A task
// names its list (Task.List), and its file says which registry that name
// is in, so a task is seen by whoever is in its list's space (OwnerPlace).
// Here: the lists a user sees, their pins, and the operations on lists
// (make, rename, delete, share, pin, settings, tabs), which the routes and the
// MCP tools share.

package content

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	saidpkg "zonewiki/internal/said"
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
func (cn *Content) listRegistries(user access.Asker) (shared, own *taskfiles.Registry, groups []*taskfiles.Registry) {
	shared = &taskfiles.Registry{}
	if user.Name == store.Visitor {
		return shared, nil, nil
	}
	for _, o := range cn.TaskFiles.Owners(user) {
		_, space := o.Space()
		switch {
		case o.Shared():
			shared = cn.TaskFiles.ReadLists(o)
		case o.Personal() && !space:
			own = cn.TaskFiles.ReadLists(o)
		default:
			groups = append(groups, cn.TaskFiles.ReadLists(o))
		}
	}
	return shared, own, groups
}

// TaskLists: the lists user sees, by their addresses where there is no
// page (ListInfo.Ref, ListRef): the main space's by name, their own as
// private/<name>, a space's as <space>/<name>. A name is one list's in its
// space (tasksyntax.RegTaken), so an address is one list's.
func (cn *Content) TaskLists(user access.Asker) map[string]tasksyntax.ListInfo {
	shared, own, groups := cn.listRegistries(user)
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
			if info := tasksyntax.ListInfoOf(l, ref); l.Owner.Personal() || cn.CanSeeList(user, info) {
				out[ref] = info
			}
		}
	}
	return out
}

// ListOnPage: the list an embed's list=<address> shows on page: a plain
// name is the list of the page's space (ListsHome), so a page shows everyone
// who reads it the same list; off any page (page "") the main space's.
func (cn *Content) ListOnPage(ref, page string, lists map[string]tasksyntax.ListInfo) (tasksyntax.ListInfo, bool) {
	if page == "" {
		return tasksyntax.ResolveList(ref, lists)
	}
	return tasksyntax.ResolveListIn(ref, cn.ListsHome(page), lists)
}

// ListsHome: whose lists a plain name means on page (ListsOwnerAt): its
// space's.
func (cn *Content) ListsHome(page string) access.Owner { return cn.ListsOwnerAt(page) }

// ListRefsOn: the addresses of lists as page writes them (ListRefOn): a
// list of the page's space by its name alone, the main space's from another
// space's page main/<name>; sorted. What the editor offers for an embed's
// list= on that page, so that what it writes shows the list picked.
func (cn *Content) ListRefsOn(page string, lists map[string]tasksyntax.ListInfo) []string {
	home := cn.ListsHome(page)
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
func (cn *Content) ListHomeOf(page string) string { return tasksyntax.ListSpace(cn.ListsHome(page)) }

// InboxOwner: whose files hold the tasks of user's Inbox: their own. One
// with no private folder (Zonewiki, a visitor, a nameless asker) has no
// Inbox: the shared owner, which no write puts a task in no list of
// (inboxRefused).
func (cn *Content) InboxOwner(user access.Asker) access.Owner {
	if cn.PrivateFolder(user) != "" {
		return taskmodel.UserOwner(user.Name)
	}
	return taskmodel.SharedOwner
}

// inboxRefused: why user has no Inbox, pins nor My tasks of their own to
// write, if not: one with no private folder (InboxOwner's shared owner,
// whose Inbox, pins and settings are no one's), or one whose connection
// wasn't given it (LacksPrivate), refused as every task write refuses it
// the place (MayPutAt): a refusal, not a viewer's ReadOnly.
func (cn *Content) inboxRefused(user access.Asker) error {
	switch {
	case cn.PrivateFolder(user) == "":
		return refusal.Refuse(MsgTaskNoInbox)
	case cn.LacksPrivate(user):
		return refusal.Refuse(msgNoPrivate)
	}
	return nil
}

// PinnedLists: the lists user pinned, in order: the pills of their list
// switcher, and nothing else. A user's pins are their own (their registry;
// none until they pin one); one with no private folder has none.
func (cn *Content) PinnedLists(user access.Asker, lists map[string]tasksyntax.ListInfo) []tasksyntax.ListInfo {
	owner := cn.pinOwner(user)
	if owner.Shared() || cn.LacksPrivate(user) {
		return nil
	}
	var out []tasksyntax.ListInfo
	seen := map[string]bool{}
	for _, ref := range cn.TaskFiles.ReadLists(owner).Pinned {
		if l, ok := tasksyntax.ResolveList(ref, lists); ok && !seen[l.Ref] {
			seen[l.Ref] = true
			out = append(out, l)
		}
	}
	return out
}

// ---- My tasks ----

// MineAssigns: tasks can be assigned to user, so assignment counts in their
// My tasks. Not for one no task can be given to (a viewer): there no task
// is anyone's.
func (cn *Content) MineAssigns(user access.Asker) bool {
	return cn.Settings().Assignable(user.Name)
}

// MineFilter: My tasks, the home view the Tasks links open and count: what
// is user's. A task of their own (a private one: in their Inbox or a
// private list) unless its list is left out (ListInfo.LeftOut), and a
// shared task assigned to them, wherever it is, while it is theirs: one
// that counts as no one's (AssigneeGone: they only read its space now) is
// in nobody's; a private task has no assignee, whatever name is on it. An unassigned shared task is its list's, not anyone's. Where no task can be assigned (a
// viewer: MineAssigns) every list is the user's own: every task
// but those of a list left out. The browser has the same rule
// (TasksCore.inMine; go/testdata/mine_cases.json runs through both).
func (cn *Content) MineFilter(user access.Asker, lists map[string]tasksyntax.ListInfo) func(*access.Task) bool {
	assigns := cn.MineAssigns(user)
	return func(t *access.Task) bool {
		ref := tasksyntax.TaskListRef(t, lists)
		return tasksyntax.InMine(t, ref != "" && lists[ref].LeftOut(), user, assigns) && !(assigns && !t.Private() && cn.AssigneeGone(t))
	}
}

// hasUpdates: user has an Updates view: anyone named who sees tasks (news
// is what someone else did).
func (cn *Content) hasUpdates(user access.Asker) bool {
	return user.Name != "" && user.Name != store.Visitor
}

// ScopeFilter: the tasks a view of scope shows user: My tasks (MineScope),
// Updates (UpdatesScope: those with news for them), or what InScope says
// of a list's ref, "none" or "".
func (cn *Content) ScopeFilter(user access.Asker, scope string, lists map[string]tasksyntax.ListInfo) func(*access.Task) bool {
	if scope == tasksyntax.MineScope {
		return cn.MineFilter(user, lists)
	}
	if scope == tasksyntax.UpdatesScope {
		has := cn.hasUpdates(user)
		return func(t *access.Task) bool { return has && cn.NewsFor(t, user).Kind != "" }
	}
	inbox := cn.InboxOwner(user)
	return func(t *access.Task) bool { return tasksyntax.InScope(t, scope, lists, inbox) }
}

// MineOwner: whose registry holds user's settings of My tasks: their own
// (one with no private folder has none to write: inboxRefused).
func (cn *Content) MineOwner(user access.Asker) access.Owner {
	if cn.PrivateFolder(user) != "" {
		return taskmodel.UserOwner(user.Name)
	}
	return taskmodel.SharedOwner
}

// mineRegistry: the registry My tasks' settings and order are in
// (MineOwner's: the user's own), as user reads it: an empty one
// for an asker its user's private place isn't there for.
func (cn *Content) mineRegistry(user access.Asker) *taskfiles.Registry {
	if cn.LacksPrivate(user) {
		return &taskfiles.Registry{}
	}
	return cn.TaskFiles.ReadLists(cn.MineOwner(user))
}

// MineParams: the params of My tasks (/tasks?mine=1) for user: its own
// settings ("mine" in MineOwner's registry: the tab, Plan, the limit, the
// tabs' names), of the scope mine=1. A value that can't be read is left
// out, the others stay (ValidSettings).
func (cn *Content) MineParams(user access.Asker) tasksyntax.TasksParams {
	mine := maps.Clone(cn.mineRegistry(user).Mine)
	// What mail a user wants was kept here once; it is in their watch file
	// now (news's notify.go), and what is left here says nothing.
	delete(mine, "mail")
	keys := slices.Concat(tasksyntax.MineSettingKeys, tasksyntax.TabLegacyKeys)
	set := tasksyntax.ValidSettings(mine, keys, cn.TaskFiles.ListsPath(cn.MineOwner(user)))
	raw := tasksyntax.SetEmbedArgs("", set)
	p := tasksyntax.ParseTasksParams(raw).With("mine", "1")
	p.Src = &tasksyntax.EmbedSrc{Index: -1, Raw: raw}
	return p
}

// SeesShared: user sees the shared lists and their registry, kept in the
// main space (OwnerPlace): they are in it, and no visitor (CanSeeTask's
// rule).
func (cn *Content) SeesShared(user access.Asker) bool {
	return user.Name != store.Visitor && cn.Sees(cn.OwnerPlace(taskmodel.SharedOwner), user)
}

// TabsOf: set s of user's tabs as a view shows them (TabsIn), what the page
// draws and a save of them compares with (SetTabs' was): My tasks' from
// user's own registry, to who has one (inboxRefused: never the shared
// registry's, where MineOwner would point one with no private folder);
// those of All tasks as AllTabs gives them. nil: not user's to see, whom
// the view shows its default (or nothing of their own) instead.
func (cn *Content) TabsOf(user access.Asker, s tasksyntax.TabSet) []tasksyntax.TaskTab {
	if s == tasksyntax.MineTabs {
		if cn.inboxRefused(user) != nil {
			return nil
		}
		return tasksyntax.TabsIn(cn.mineRegistry(user), s, cn.TaskFiles.ListsPath(cn.MineOwner(user)))
	}
	shared, own := cn.AllTabs(user)
	if s == tasksyntax.SharedAllTabs {
		return shared
	}
	return own
}

// AllTabs: the two sets of tabs of All tasks user gets, from one read of
// their registries (listRegistries): everyone's to who sees the shared
// registry (SeesShared), their own to who has a registry of their own;
// nil where not (TabsOf).
func (cn *Content) AllTabs(user access.Asker) (shared, own []tasksyntax.TaskTab) {
	sharedReg, ownReg, _ := cn.listRegistries(user)
	if cn.SeesShared(user) {
		shared = tasksyntax.TabsIn(sharedReg, tasksyntax.SharedAllTabs, cn.TaskFiles.ListsPath(taskmodel.SharedOwner))
	}
	if ownReg != nil {
		own = tasksyntax.TabsIn(ownReg, tasksyntax.OwnAllTabs, cn.TaskFiles.ListsPath(taskmodel.UserOwner(user.Name)))
	}
	return shared, own
}

// ListTabs: the tabs of the list l (one of user's TaskLists) as they are
// drawn for user: its shared set (ListTabsOf), and user's own of it
// (OwnListTabs) from their own registry as listRegistries reads it, never
// another's: nil for one who has none (a visitor, a connection not given
// it), none where it can't be read (ReadLists' empty registry).
func (cn *Content) ListTabs(user access.Asker, l tasksyntax.ListInfo) (shared, own []tasksyntax.TaskTab) {
	if _, ownReg, _ := cn.listRegistries(user); ownReg != nil {
		own = tasksyntax.OwnListTabs(ownReg, l.Ref, cn.TaskFiles.ListsPath(taskmodel.UserOwner(user.Name)))
	}
	return tasksyntax.ListTabsOf(l), own
}

// SetMineParams writes user's settings of My tasks with those of set
// changed, in a commit by user; was: the params as the dialog saw them.
func (cn *Content) SetMineParams(user access.Asker, was string, set map[string]string) error {
	owner := cn.MineOwner(user)
	if err := cn.CapRefused(user, cn.OwnerPlace(owner)); err != nil {
		return err
	}
	if err := cn.inboxRefused(user); err != nil {
		return err
	}
	set, err := tasksyntax.CheckEmbedSettings(set, tasksyntax.MineSettingKeys)
	if err != nil {
		return err
	}
	return cn.changeRegistry(user, owner, commitwords.MySettingsChanged.Say(), func(reg *taskfiles.Registry) error {
		if cn.MineParams(user).Src.Raw != was {
			return tasksyntax.ErrEmbedChanged
		}
		reg.Mine = tasksyntax.ParseTasksParams(tasksyntax.SetEmbedArgs(was, set)).M
		return nil
	})
}

// errRegistryUnchanged: what a change of changeRegistry answers when it
// changes nothing: no write and no commit, and nil to the caller.
var errRegistryUnchanged = errors.New("registry unchanged")

// changeRegistry: owner's registry, read strictly under the lock (one that
// can't be read refuses), changed by change (its error refuses;
// errRegistryUnchanged writes nothing), written and committed by user with
// words.
func (cn *Content) changeRegistry(user access.Asker, owner access.Owner, words string, change func(*taskfiles.Registry) error) error {
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	return cn.changeRegistryLocked(user, owner, words, change)
}

// changeRegistryLocked: changeRegistry, under the task files' lock its
// caller holds.
func (cn *Content) changeRegistryLocked(user access.Asker, owner access.Owner, words string, change func(*taskfiles.Registry) error) error {
	reg, err := cn.TaskFiles.ReadListsStrict(owner)
	if err != nil {
		return err
	}
	if err := change(reg); err != nil {
		if errors.Is(err, errRegistryUnchanged) {
			return nil
		}
		return err
	}
	path, err := cn.TaskFiles.WriteListsLocked(user, owner, reg)
	if err != nil {
		return err
	}
	return cn.CommitLists(user, words, path)
}

// AllTasksRefused: why user may not change All tasks (its settings,
// everyone's tabs of it), nil when they may: it is kept in the shared
// registry, the main space's, which is no registry to who isn't in it (not
// found) and its owners' to change (OwnsTasksAt), as they would manage one
// of its lists.
func (cn *Content) AllTasksRefused(user access.Asker) error {
	p := cn.OwnerPlace(taskmodel.SharedOwner)
	if !cn.Sees(p, user) {
		return refusal.RefuseAs(refusal.RefusedNotFound, MsgNoList, "all")
	}
	if err := cn.MayWriteTasksAt(user, p); err != nil {
		return err
	}
	if !cn.OwnsTasksAt(user, p) {
		return refusal.RefuseAs(refusal.RefusedReadOnly, msgAllTasksNotOwner)
	}
	return nil
}

// TabsRefused: why user may not change set s of their tabs, nil when they
// may; what a save asks (SetTabs) and the page offers by (data-tabs-whose).
// Everyone's of All tasks are the shared registry's (AllTasksRefused); My
// tasks' and one's own of All tasks are in user's registry, so one with
// no private folder, or not given it, has none and is refused before any
// registry is named (MineOwner would name the shared one).
func (cn *Content) TabsRefused(user access.Asker, s tasksyntax.TabSet) error {
	if s == tasksyntax.SharedAllTabs {
		return cn.AllTasksRefused(user)
	}
	return cn.OwnListTabsRefused(user)
}

// OwnListTabsRefused: why user may not change tabs of their own (My
// tasks', theirs of All tasks or of a list they see), nil when they may:
// those are in user's registry, so one with no private folder, or not
// given it, has none (inboxRefused), and a viewer or a read-only
// connection writes none (CapRefused); asked before any list is read, so
// an unseen list and an unknown one are refused alike afterwards.
func (cn *Content) OwnListTabsRefused(user access.Asker) error {
	if err := cn.inboxRefused(user); err != nil {
		return err
	}
	return cn.CapRefused(user, cn.OwnerPlace(taskmodel.UserOwner(user.Name)))
}

// SetTabs writes set s of user's tabs (My tasks', everyone's of All tasks,
// their own of All tasks) as tabs, in a commit by user (the view's old
// labels and limit stay: TabLegacyKeys); own tabs of none
// take the key out (everyone's tabs alone then), and write nothing where
// there is none. was: the set as the page
// showed it (TabsIn), compared under the lock with a strict read of the one
// registry written: anything else is ErrTabsChanged, a registry that can't
// be read refuses (never "no tabs").
func (cn *Content) SetTabs(user access.Asker, s tasksyntax.TabSet, was, tabs []tasksyntax.TaskTab) error {
	if err := cn.TabsRefused(user, s); err != nil {
		return err
	}
	owner := taskmodel.UserOwner(user.Name)
	if s == tasksyntax.SharedAllTabs {
		owner = taskmodel.SharedOwner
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
	}
	return cn.changeRegistry(user, owner, words, func(reg *taskfiles.Registry) error {
		if !slices.Equal(tasksyntax.TabsIn(reg, s, cn.TaskFiles.ListsPath(owner)), was) {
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
func (cn *Content) MineOrder(user access.Asker) []string {
	return tasksyntax.MineOrderOf(cn.mineRegistry(user), cn.TaskFiles.Open(user), cn.MineFilter(user, cn.TaskLists(user)), cn.SpaceOrder(user))
}

// ReorderMine changes the manual order of user's My tasks by the moves that
// moves gives for the order as it is (tasksyntax.MineOrderOf: a task not yet placed
// there is placed where it is shown, first), in a commit by user: no task
// is written, and no list's order changes.
func (cn *Content) ReorderMine(user access.Asker, message string, moves func(order []string) ([]tasksyntax.TaskMove, error)) error {
	owner := cn.MineOwner(user)
	if err := cn.CapRefused(user, cn.OwnerPlace(owner)); err != nil {
		return err
	}
	if cn.LacksPrivate(user) {
		return refusal.Refuse(msgListMineNoPrivate)
	}
	if err := cn.inboxRefused(user); err != nil {
		return err
	}
	open, in := cn.TaskFiles.Open(user), cn.MineFilter(user, cn.TaskLists(user))
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	reg, err := cn.TaskFiles.ReadListsStrict(owner)
	if err != nil {
		return err
	}
	order := tasksyntax.MineOrderOf(reg, open, in, cn.SpaceOrder(user))
	made, err := moves(order)
	if err != nil {
		return err
	}
	reg.Order, reg.OrderSet = tasksyntax.MoveIDs(order, made), true
	path, err := cn.TaskFiles.WriteListsLocked(user, owner, reg)
	if err != nil {
		return err
	}
	return cn.CommitLists(user, message, path)
}

// PositionMine puts the tasks ids, in that order, at pos in the manual
// order of user's My tasks (an assistant's update_task with mine): the
// first at the top, at the bottom, or right after or before pos's task,
// each next one after the one before it. Refused with nothing changed for
// a task that isn't in My tasks.
func (cn *Content) PositionMine(user access.Asker, ids []string, pos tasklogic.OrderPos, message string) error {
	return cn.ReorderMine(user, message, func(order []string) ([]tasksyntax.TaskMove, error) {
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
	})
}

// ---- operations ----

// listForWrite: the list ref names for user, which they may change.
func (cn *Content) listForWrite(user access.Asker, ref string, lists map[string]tasksyntax.ListInfo) (tasksyntax.ListInfo, error) {
	if err := cn.MayWriteTasks(user); err != nil {
		return tasksyntax.ListInfo{}, err
	}
	l, ok := tasksyntax.ResolveList(ref, lists)
	if !ok || !cn.CanSeeList(user, l) {
		return tasksyntax.ListInfo{}, refusal.RefuseAs(refusal.RefusedNotFound, MsgNoList, tasksyntax.CleanList(ref))
	}
	return l, cn.MayWriteTasksAt(user, cn.OwnerPlace(l.Owner))
}

// listForManage: the list ref names for user, which they may rename,
// delete and set (CanManageList): its owners and its space's owners, for a
// shared list.
func (cn *Content) listForManage(user access.Asker, ref string, lists map[string]tasksyntax.ListInfo) (tasksyntax.ListInfo, error) {
	l, err := cn.listForWrite(user, ref, lists)
	if err != nil {
		return l, err
	}
	if !cn.CanManageList(user, l) {
		return tasksyntax.ListInfo{}, refusal.RefuseSaid(refusal.RefusedReadOnly, tasksyntax.NotOwnerMsg(l))
	}
	return l, nil
}

// listFilesApart: of the files a list's op wrote (paths), those of
// user's commit, of the place of owner (the list's), and the others by
// place (repointedApart), for Zonewiki's landings after it (landApart):
// the pins in users' own registries (the actor's, those a rename takes
// along or a delete drops), the pages of other places a rename rewrites.
func (cn *Content) listFilesApart(user access.Asker, owner access.Owner, paths []string) (mine []string, theirs []placeFiles) {
	return cn.repointedApart(user, []place.Place{cn.OwnerPlace(owner)}, nil, tasksyntax.NonEmpty(paths))
}

// CommitLists lands what a list operation wrote, by user, under the task
// files' lock the caller holds: its registries, pending until then
// (WriteListsOf), in one version (CommitFilesLocked); its error as
// listsLanded tells it.
func (cn *Content) CommitLists(user access.Asker, message string, paths []string) error {
	paths = tasksyntax.NonEmpty(paths)
	if len(paths) == 0 {
		return nil
	}
	return listsLanded(cn.TaskFiles.CommitFilesLocked(user, message, false, paths...))
}

// pinOwner: whose registry holds user's pins: their own; for one with no
// private folder the shared one, which holds no one's (inboxRefused).
func (cn *Content) pinOwner(user access.Asker) access.Owner {
	if cn.PrivateFolder(user) != "" {
		return taskmodel.UserOwner(user.Name)
	}
	return taskmodel.SharedOwner
}

// cleanGroup: the space a list is to be of, as it is named ("dev" or "@dev";
// "" or "everyone", NoGroupsWord: none, a shared list), or why that can't
// be: a space's list is its members', so it is one of a space user is in
// (SpacesFor, a group's or a made one), or a list they would no longer
// see. A space user isn't in and one there is not are refused in the same
// words: the refusal tells no one which spaces there are.
func (cn *Content) cleanGroup(user access.Asker, text string) (string, error) {
	g := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(text)), "@")
	at, ok := cn.GroupPlace(g)
	switch {
	case g == "" || g == people.NoGroupsWord:
		return "", nil
	case strings.HasPrefix(g, tasksyntax.NoSpaceMark):
		return "", refusal.Refuse(msgListGroupNotMember, strings.TrimPrefix(g, tasksyntax.NoSpaceMark))
	case !place.GroupNameRE.MatchString(g):
		return "", refusal.Refuse(msgListGroupUnknown, g)
	case !ok || !cn.Sees(at, user):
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
func (cn *Content) ListSpaceOwner(user access.Asker, word string) (access.Owner, bool) {
	if strings.Contains(word, "/") && tasksyntax.ParseListAddress(word+"/x").Space != word {
		return taskmodel.SharedOwner, false
	}
	owner, _, ok := tasksyntax.AddressedList(word+"/x", taskmodel.SharedOwner, cn.InboxOwner(user))
	if word == "" {
		owner, ok = taskmodel.SharedOwner, true
	}
	return owner, ok && cn.SeesTasksAt(user, cn.OwnerPlace(owner))
}

// newListAsked: the name and the place of the list user asks to make
// (CreateListOp's name, private and group), refused where it won't do.
func (cn *Content) newListAsked(user access.Asker, name string, private bool, group string) (list string, owner access.Owner, err error) {
	if err := cn.MayWriteTasks(user); err != nil {
		return "", owner, err
	}
	if list, err = tasksyntax.CheckListName(name); err != nil {
		return "", owner, err
	}
	if owner, err = cn.newListOwner(user, private, group); err != nil {
		return "", owner, err
	}
	if err := cn.MayPutAt(user, owner); err != nil {
		return "", owner, err
	}
	if err := cn.GeneralNameRefused(user, list, owner, false); err != nil {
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
func (cn *Content) GeneralNameRefused(user access.Asker, name string, owner access.Owner, brought bool) error {
	switch {
	case !tasksyntax.IsGeneral(name) || owner.Personal() || cn.OwnsTasksAt(user, cn.OwnerPlace(owner)):
		return nil
	case brought:
		return refusal.Refuse(MsgListGeneralMoveNotOwner, name, tasksyntax.PlaceWords(owner))
	}
	return refusal.Refuse(MsgListGeneralNotOwner, name, tasksyntax.PlaceWords(owner))
}

// newListOwner: whose a new list is by CreateListOp's private and group:
// the main space's, a made space's (cleanGroup), user's own, or with
// private and group, user's private space of that name, which their
// connection was given and whose file is there (ListSpaceOwner): any
// other name, theirs or not, is refused alike, so what says so tells
// nothing of another's spaces, and the list is never made among their own
// instead.
func (cn *Content) newListOwner(user access.Asker, private bool, group string) (access.Owner, error) {
	if !private {
		g, err := cn.cleanGroup(user, group)
		if err != nil || g == "" {
			return taskmodel.SharedOwner, err
		}
		return taskmodel.SpaceOwner(g), nil
	}
	space := strings.ToLower(strings.TrimSpace(group))
	switch {
	case cn.PrivateFolder(user) == "":
		return taskmodel.SharedOwner, refusal.Refuse(msgListPrivateNameless)
	case cn.LacksPrivate(user):
		return taskmodel.SharedOwner, refusal.Refuse(msgNoPrivate)
	case space == "":
		return taskmodel.UserOwner(user.Name), nil
	}
	owner, ok := cn.ListSpaceOwner(user, tasksyntax.AddressPrivate+"/"+space)
	if _, kept := owner.Space(); !ok || !kept {
		return taskmodel.SharedOwner, refusal.Refuse(msgListNoPrivateSpace, strings.TrimSpace(group))
	}
	return owner, nil
}

// newListRegistry: the registry of owner the new list called list goes
// into, read under the task files' lock, which the caller holds; refused
// where a list of that space has the name (tasksyntax.RegTaken), which user sees, as
// they may put a list there (MayPutAt): a list of a space they aren't in
// leaves every name free.
func (cn *Content) newListRegistry(user access.Asker, list string, owner access.Owner) (*taskfiles.Registry, error) {
	reg, err := cn.TaskFiles.ReadListsStrict(owner)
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
func (cn *Content) CheckNewList(user access.Asker, name string, private bool, group string) error {
	list, owner, err := cn.newListAsked(user, name, private, group)
	if err != nil {
		return err
	}
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	_, err = cn.newListRegistry(user, list, owner)
	return err
}

// NewListAt: the list the address ref names where no list has it, read on
// page ("": where there is no page, the main space's for a plain name), as
// CreateListOp takes it: its name, and private or the made space whose it
// is (NewListPlace: private and the name for one of user's private spaces); false where user may not make it (CheckNewList: they aren't in that
// space, don't write there, the name is refused or taken), which answers a
// space they aren't in as one there isn't.
func (cn *Content) NewListAt(user access.Asker, ref, page string) (name string, private bool, space string, ok bool) {
	home := taskmodel.SharedOwner
	if page != "" {
		home = cn.ListsHome(page)
	}
	own := cn.InboxOwner(user)
	owner, name, named := tasksyntax.AddressedList(ref, home, own)
	whose, _ := owner.User()
	mine, _ := own.User()
	if !named || owner.Personal() && (!own.Personal() || whose != mine) {
		return "", false, "", false
	}
	private, space = tasksyntax.NewListPlace(owner)
	return name, private, space, cn.CheckNewList(user, name, private, space) == nil
}

// NewListPrivateSpaces: user's private spaces besides the personal one
// where they may make a list (New list…'s For), each its name and its
// label (MarkLabel), asked as CreateListOp asks (newListOwner: their own,
// their connection given Private, its file there and read; MayPutAt).
func (cn *Content) NewListPrivateSpaces(user access.Asker) []access.Choice {
	var out []access.Choice
	for _, sp := range cn.PrivateSpaces(user) {
		if owner, err := cn.newListOwner(user, true, sp.Name); err == nil && cn.MayPutAt(user, owner) == nil {
			out = append(out, access.Choice{Value: sp.Name, Label: cn.MarkLabel(cn.OwnerPlace(owner), user)})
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
func (cn *Content) CreateListOp(user access.Asker, name string, private, pin bool, group, suffix string) (string, error) {
	list, owner, err := cn.newListAsked(user, name, private, group)
	if err != nil {
		return "", err
	}
	// The pin is kept with the user's own lists: none for an asker who has
	// none, or whom they aren't there for (inboxRefused).
	pin = pin && cn.inboxRefused(user) == nil
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	reg, err := cn.newListRegistry(user, list, owner)
	if err != nil {
		return "", err
	}
	made := &taskfiles.List{Name: list, Settings: map[string]string{}, Owner: owner}
	// A shared or group's list belongs to who made it.
	if !owner.Personal() && cn.PrivateFolder(user) != "" {
		made.SetOwners([]string{user.Name})
	}
	reg.Lists = append(reg.Lists, made)
	// The pin is in the user's registry, which is the list's own unless the
	// list is shared.
	pins := reg
	if pin && cn.pinOwner(user) != owner {
		if pins, err = cn.TaskFiles.ReadListsStrict(cn.pinOwner(user)); err != nil {
			return "", err
		}
	}
	if pin {
		pins.Pinned = append(pins.Pinned, tasksyntax.ListRef(owner, list))
	}
	path, err := cn.TaskFiles.WriteListsLocked(user, owner, reg)
	if err != nil {
		return "", err
	}
	paths := path
	if pins != reg {
		if path, err = cn.TaskFiles.WriteListsLocked(user, cn.pinOwner(user), pins); err != nil {
			return "", err
		}
		paths = append(paths, path...)
	}
	mine, theirs := cn.listFilesApart(user, owner, paths)
	ref := tasksyntax.ListRef(owner, list)
	err = cn.CommitLists(user, commitwords.ListCreated.Say(list)+suffix, mine)
	if err != nil && !pagefiles.WrittenAnyway(err) {
		return ref, err // refused, nothing saved: the pin goes with the list
	}
	// The list is made (its commit may have failed): so is its pin.
	return ref, errors.Join(err, cn.landApart(user, commitwords.NewListPinned.Say(), pinsApart(theirs), nil))
}

// GeneralFor: the list "general" of the place owner (the main space's, a
// space's), where a task of that place goes that loses its list (with
// users), and whether there is one there or can be: every place but a
// user's own has its own, whatever other places have, so a space's task
// never goes to another place's general. A user's own place has none: their tasks go to their
// Inbox. A list of the place whose name looks like general (tasksyntax.RegLike) is
// that list, as its name would be taken for it.
func (cn *Content) GeneralFor(owner access.Owner) (tasksyntax.ListInfo, bool) {
	if owner.Personal() {
		return tasksyntax.ListInfo{}, false
	}
	name := tasksyntax.GeneralListName
	if l := tasksyntax.RegLike(cn.TaskFiles.ReadLists(owner), tasksyntax.GeneralListName); l != nil {
		name = l.Name
	}
	return tasksyntax.ListInfo{Ref: tasksyntax.ListRef(owner, name), Name: name, Owner: owner}, true
}

// EnsureGeneralLocked: the list "general" of the place owner, made when
// it has none, nor one whose name looks the same (tasksyntax.GeneralIn); refused for
// a user's own place, which has none. Where a task of that place goes that loses its
// list. Returns the registry's path when it was written, "" when it wasn't.
func (cn *Content) EnsureGeneralLocked(owner access.Owner) (string, error) {
	reg, err := cn.TaskFiles.ReadListsStrict(owner)
	if err != nil {
		return "", err
	}
	if _, made := tasksyntax.GeneralIn(reg); !made {
		return "", nil
	}
	if owner.Personal() {
		return "", refusal.RefuseAs(refusal.RefusedConflict, MsgListsChanged)
	}
	paths, err := cn.TaskFiles.WriteListsOf(owner, reg)
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return cn.TaskFiles.ListsPath(owner), nil
}

// moveListTasks puts the tasks of the list from (of those tasks holds)
// into to (nil: no list, which for a private list's tasks is their user's
// Inbox: they stay private); a task that leaves a private list for a shared
// one is shared, and its history says so and gives it to user (sharedBy);
// one that leaves a shared list for a private one (Make private) is no
// one's to do or follow any more.
// The open ones that change their space go on top of its order there, in
// their order (tasklogic.PutOnTop), the closed ones leave their old space's order
// (tasklogic.LeftItsSpace). Returns how many moved.
func (cn *Content) moveListTasks(user access.Asker, tasks []*access.Task, from tasksyntax.ListInfo, to *tasksyntax.ListInfo) int {
	n := 0
	var open, arrived []*access.Task
	defer func() { tasklogic.PutOnTop(open, arrived) }()
	for _, t := range tasks {
		if t.IsOpen() {
			open = append(open, t)
		}
		if t.List != from.Name || t.Owner != from.Owner {
			continue
		}
		t.List, n = "", n+1
		owner := from.Owner
		if to != nil {
			t.List, owner = to.Name, to.Owner
		}
		if t.Owner != owner {
			switch {
			case t.Owner.Personal() && !owner.Personal():
				cn.sharedBy(t, user.Name, true)
			case !t.Owner.Personal() && owner.Personal(): // a made space's made private
				t.Assignee, t.Followers = "", nil
			}
			t.Owner = owner
			if t.IsOpen() {
				arrived = append(arrived, t)
			} else {
				tasklogic.LeftItsSpace(t)
			}
		}
	}
	return n
}

// DeleteListOp deletes the list user names ref; its tasks go to the list
// to names, never away. With no list named (""), a private list's go to
// their user's Inbox, and a shared list's, which are always in a list, to
// the list "general" of the list's own place, the main space's or a
// space's (made for them when there is none; refused where it can't be,
// GeneralFor), so they never leave the place. wontDo: its open tasks are closed
// undone on the way, as Won't do closes one (no next occurrence, a keep
// task too), so a list that is over leaves no open tasks behind; they can
// be reopened from Closed. Pins of it go; embeds that name it stay, and say
// that there is no such list.
//
// Into a list of another space (a private list's into a shared one too)
// its tasks go as a task moves there: it asks first (AskError,
// listTasksQuestion), until yes is the digest of that question
// (AskError.Digest): a yes to a question changed since asks again.
func (cn *Content) DeleteListOp(user access.Asker, ref, to string, wontDo bool, yes, suffix string) (int, error) {
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	l, target, err := cn.ListDeleteAsked(user, ref, to)
	if err != nil {
		return 0, err
	}
	plan, err := cn.PlanListDelete(user, l, target, wontDo, yes)
	if err != nil {
		return 0, err
	}
	return cn.ApplyListDelete(user, plan, suffix)
}

// CheckListDelete: why DeleteListOp of the same list, target and choices
// would be refused or asked first (its AskError, no yes given), nil when it
// would go on; nothing is written. Delete…'s dialog says its refusal and its
// question again from it, of the names alone.
func (cn *Content) CheckListDelete(user access.Asker, ref, to string, wontDo bool) error {
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	l, target, err := cn.ListDeleteAsked(user, ref, to)
	if err != nil {
		return err
	}
	active, closed, err := cn.TaskFiles.ReadForWriteLocked(user)
	if err != nil {
		return err
	}
	_, err = cn.listDeleteTarget(l, target, slices.Concat(active, closed), "")
	return err
}

// ListDeleteAsked: the list user names ref, one they may manage, and the
// list to names, one they may write (nil: none named), as what user asks
// to delete, under the task files' lock, which DeleteListOp takes first:
// refused when the two are one.
func (cn *Content) ListDeleteAsked(user access.Asker, ref, to string) (tasksyntax.ListInfo, *tasksyntax.ListInfo, error) {
	lists := cn.TaskLists(user)
	l, err := cn.listForManage(user, ref, lists)
	if err != nil {
		return tasksyntax.ListInfo{}, nil, err
	}
	var target *tasksyntax.ListInfo
	if tasksyntax.CleanList(to) != "" {
		t, err := cn.listForWrite(user, to, lists)
		if err != nil {
			return tasksyntax.ListInfo{}, nil, err
		}
		if t.Ref == l.Ref {
			return tasksyntax.ListInfo{}, nil, refusal.Refuse(msgListDeleteSameTarget)
		}
		target = &t
	}
	return l, target, nil
}

// planListDelete: what deleting the list l takes, its tasks going to
// target (nil: none named), read under the task files' lock, which the
// caller holds until the plan is written: the tasks and the registries,
// refused or asked first where its tasks can't go there yet
// (listDeleteTarget); then the list
// taken out of its owner's registry (with general made for its tasks when
// they go there and there is none), its open tasks closed with wontDo, its
// tasks moved, and the refs to it dropped. Nothing is written.
func (cn *Content) PlanListDelete(user access.Asker, l tasksyntax.ListInfo, target *tasksyntax.ListInfo, wontDo bool, yes string) (*tasksyntax.ListDeletePlan, error) {
	active, closed, err := cn.TaskFiles.ReadForWriteLocked(user)
	if err != nil {
		return nil, err
	}
	general, err := cn.listDeleteTarget(l, target, slices.Concat(active, closed), yes)
	if err != nil {
		return nil, err
	}
	toGeneral := general != nil
	if toGeneral {
		target = general
	}
	owners := cn.listRefOwners(user, l)
	plan := &tasksyntax.ListDeletePlan{List: l, Regs: map[access.Owner]*taskfiles.Registry{}}
	for _, o := range owners {
		if plan.Regs[o], err = cn.TaskFiles.ReadListsStrict(o); err != nil {
			return nil, err
		}
	}
	reg := plan.Regs[l.Owner]
	reg.Lists = slices.DeleteFunc(reg.Lists, func(x *taskfiles.List) bool { return x.Name == l.Name })
	if toGeneral {
		// As the registry read for the write has it.
		target.Name, _ = tasksyntax.GeneralIn(reg)
		target.Ref = tasksyntax.ListRef(l.Owner, target.Name)
	}
	if wontDo {
		stamp := cn.Timestamp()
		closing, closingIDs := tasklogic.SelectTasks(active, func(t *access.Task) bool { return t.List == l.Name && t.Owner == l.Owner && t.IsOpen() })
		for _, t := range closing {
			t.ClosedAt, t.WontDo = stamp, true
			cn.LogEvent(t, user.Name, "wontdo", "", "")
		}
		active = tasklogic.WithoutIDs(active, closingIDs)
		closed = append(closed, closing...)
	}
	plan.Active, plan.Closed = active, closed
	plan.Moved = cn.moveListTasks(user, slices.Concat(active, closed), l, target)
	for _, o := range owners {
		gone := tasksyntax.DropRefs(plan.Regs[o], func(r string) bool { return addressNames(r, taskmodel.SharedOwner, o, l) }, cn.TaskFiles.ListsPath(o))
		if o == l.Owner || gone {
			plan.Writes = append(plan.Writes, o)
		}
	}
	return plan, nil
}

// listRefOwners: the registries that hold refs to the list l (pins, own
// tabs), which its delete by user reads and drops them from: its owner's,
// and of who sees it (PinOwners), as their follows go; of a private
// space's list, its user's own too, where their pins and tabs are, where
// user's write reaches it as a rename's would (followsInto); no other
// place's.
func (cn *Content) listRefOwners(user access.Asker, l tasksyntax.ListInfo) []access.Owner {
	owners := []access.Owner{l.Owner}
	if _, inSpace := l.Owner.Space(); inSpace {
		name, _ := l.Owner.User()
		if own := taskmodel.UserOwner(name); cn.followsInto(user, []place.Place{cn.OwnerPlace(l.Owner)})(cn.OwnerPlace(own)) {
			owners = append(owners, own)
		}
		return owners
	}
	if !l.Private() {
		owners = append(owners, slices.DeleteFunc(cn.PinOwners(l), func(o access.Owner) bool { return o == l.Owner })...)
	}
	return owners
}

// listDeleteTarget: why the list l's tasks (of those tasks holds) can't go
// to target (nil: none named) as DeleteListOp would move them, if not:
// refused, or asked first where target is in another space
// (listTasksQuestion) and yes isn't the digest of that question; and
// general, the list "general" of l's own place (GeneralFor) they go to
// when none is named and they are shared (nil otherwise):
// refused where that place's general can't be made. Nothing is changed.
func (cn *Content) listDeleteTarget(l tasksyntax.ListInfo, target *tasksyntax.ListInfo, tasks []*access.Task, yes string) (general *tasksyntax.ListInfo, err error) {
	has := slices.ContainsFunc(tasks, func(t *access.Task) bool { return t.List == l.Name && t.Owner == l.Owner })
	switch {
	case has && !l.Private() && target != nil && target.Private():
		return nil, tasksyntax.ErrSharedStays
	case has && !l.Private() && target == nil && tasksyntax.IsGeneral(l.Name):
		// It would take its own tasks (GeneralFor).
		return nil, refusal.Refuse(msgListDeleteNeedsTarget, l.Name)
	}
	if has && !l.Private() && target == nil {
		g, ok := cn.GeneralFor(l.Owner)
		if !ok {
			return nil, refusal.Refuse(msgListDeleteNeedsTarget, l.Name)
		}
		general = &g
	}
	if has && target != nil {
		if err := cn.leavesAsked(cn.listTasksQuestion(l, *target, tasks), yes); err != nil {
			return nil, err
		}
	}
	return general, nil
}

// applyListDelete writes what plan says, under the task files' lock the
// caller still holds: the registries that change, then the tasks, in one
// commit of the list's place, and the pins it drops from users' own
// registries in Zonewiki's commits right after (listFilesApart); then,
// once the delete is placed (committed or not), nobody follows the list
// any more, whatever the unpins' landings do. Its landing's errors as
// listsLanded says them. Returns how many tasks moved.
func (cn *Content) ApplyListDelete(user access.Asker, plan *tasksyntax.ListDeletePlan, suffix string) (int, error) {
	l, n := plan.List, plan.Moved
	var paths []string
	for _, o := range plan.Writes {
		path, err := cn.TaskFiles.WriteListsOf(o, plan.Regs[o])
		if err != nil {
			return 0, err
		}
		paths = append(paths, path...)
	}
	mine, theirs := cn.listFilesApart(user, l.Owner, paths)
	err := listsLanded(cn.TaskFiles.WriteBothLocked(user, plan.Active, plan.Closed, commitwords.ListDeleted.Say(l.Name)+suffix, mine...))
	if err != nil && !pagefiles.WrittenAnyway(err) {
		return n, err
	}
	err = errors.Join(err, cn.landApart(user, commitwords.DeletedListUnpinned.Say(), pinsApart(theirs), nil))
	cn.listFollowsMoved(l.Owner, l.Name, taskmodel.SharedOwner, "") // nobody follows what is gone
	return n, err
}

// listShareAsked: the private list user names ref, the group (cleanGroup)
// and the place it is to be shared with, as ShareListOp asks, under the
// task files' lock, which the caller holds, with the tasks read for the
// write: refused where it is shared already, a list of the place it goes
// to has its name or it is general where user doesn't own that place
// (generalNameRefused), and asked first (AskError, listMoveQuestion) as
// any list's move to another space is, where yes isn't the digest of its
// question.
func (cn *Content) listShareAsked(user access.Asker, ref, group, yes string) (l tasksyntax.ListInfo, g string, to access.Owner, active, closed []*access.Task, err error) {
	if g, err = cn.cleanGroup(user, group); err != nil {
		return
	}
	to = taskmodel.SharedOwner
	if g != "" {
		to = taskmodel.SpaceOwner(g)
	}
	if err = cn.MayPutAt(user, to); err != nil {
		return
	}
	if l, err = cn.listForWrite(user, ref, cn.TaskLists(user)); err != nil {
		return
	}
	switch {
	case !l.Private():
		err = refusal.RefuseAs(refusal.RefusedUnchanged, msgListSharedAlready, l.Name)
	case tasksyntax.RegTaken(cn.TaskFiles.ReadLists(to), l.Name):
		err = refusal.RefuseAs(refusal.RefusedExists, msgListSharedExists, l.Name)
	default:
		err = cn.GeneralNameRefused(user, l.Name, to, true)
	}
	if err != nil {
		return
	}
	if active, closed, err = cn.TaskFiles.ReadForWriteLocked(user); err != nil {
		return
	}
	err = cn.leavesAsked(cn.listMoveQuestion(l, slices.Concat(active, closed), to), yes)
	return
}

// CheckShareList: why ShareListOp of the same list and group would be
// refused or asked first (its AskError, no yes given), nil when it would
// go on; nothing is written. Make shared…'s dialog says its refusal and
// its question again from it, of the names alone.
func (cn *Content) CheckShareList(user access.Asker, ref, group string) error {
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	_, _, _, _, _, err := cn.listShareAsked(user, ref, group, "")
	return err
}

// ShareListOp makes user's private list ref a shared one, its tasks with
// it: everyone who uses the wiki then sees them, or the members of group
// (cleanGroup: one user is in; "": everyone), once asked and said yes to
// (yes: the digest of its question, listShareAsked). Never the other way.
// What names it follows where every reader sees it there (MoveListTo); the
// door holds PagesMu (it writes pages).
func (cn *Content) ShareListOp(user access.Asker, ref, group, yes, suffix string, check ...func(pages []string) error) (string, error) {
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	l, g, to, _, _, err := cn.listShareAsked(user, ref, group, yes)
	if err != nil {
		return "", err
	}
	msg := commitwords.ListShared.Say(l.Name)
	if g != "" {
		msg = commitwords.ListSharedWith.Say(l.Name, g)
	}
	// Shared now, and theirs to manage.
	err = cn.MoveListTo(user, l, to, msg+suffix, func(e *taskfiles.List) { e.SetOwners([]string{user.Name}) }, check)
	return tasksyntax.ListRef(to, l.Name), err
}

// MoveListTo moves the list l with its tasks to the place to, once asked
// and said yes to (the callers), under the task files' lock they hold,
// nothing written above the store: what names it (pages, tasks' text,
// pins) re-pointed to its address there where every reader sees it there
// and in user's personal space, as a rename re-points (newListPlan,
// listPlanAsked); its entry taken from its place's registry into to's
// (with what made does to it), and its tasks moved (moveListTasks), in
// one landing by user of message with what is re-pointed in to's place
// that user writes (landListPlace); the rest in Zonewiki's landings
// right after, one per place (landApart), the re-pointed text of the
// place it leaves too. Stopped or refused before its own landing, it
// leaves nothing anywhere: no place names an address no list has. Once
// that is placed, who followed it and sees it there follows it there
// (listFollowsMoved), whatever the other places' landings do. check (a
// door's own) is asked as a rename asks it (RenameListOp).
func (cn *Content) MoveListTo(user access.Asker, l tasksyntax.ListInfo, to access.Owner, message string, made func(*taskfiles.List), check []func(pages []string) error) error {
	plan, err := cn.newMovePlan(user, l, to)
	if err != nil {
		return err
	}
	plan.check = check
	if plan.regs[l.Owner].Find(l.Name) == nil || plan.regs[to].Find(l.Name) != nil {
		return refusal.RefuseAs(refusal.RefusedConflict, MsgListsChanged)
	}
	if err := plan.scanTasks(cn); err != nil {
		return err
	}
	if err := plan.scanPages(cn, user); err != nil {
		return err
	}
	regs, over, err := cn.listPlanAsked(user, plan)
	if err != nil {
		return err
	}
	defer func() { cn.ForgetGuideReadings(slices.Collect(maps.Keys(over))) }()
	active, closed, err := cn.TaskFiles.ReadForWriteLocked(user)
	if err != nil {
		return err
	}
	moved, err := plan.entryMoved(cn, user, made)
	if err != nil {
		return listsLanded(err)
	}
	own, theirs, err := cn.renameApart(user, plan, append(regs, moved...))
	if err != nil {
		return err
	}
	both := func(beside []taskfiles.File) (taskfiles.TaskLanding, error) {
		plan.movedInMemory(cn, user, beside, slices.Concat(active, closed))
		return cn.TaskFiles.PlanBothLocked(user, active, closed)
	}
	err = listsLanded(cn.landListPlace(user, plan, own, message, both))
	if err != nil && !pagefiles.WrittenAnyway(err) {
		return err
	}
	cn.listFollowsMoved(l.Owner, l.Name, to, l.Name) // followed there by who sees it there
	return errors.Join(err, cn.landApart(user, commitwords.MovedListPointed.Say(), theirs, plan.follows(cn)))
}

// entryMoved: the moving list's entry taken from its place's registry
// into the one of the place it goes to (with what made does to it), both
// pended for user (WriteListsLocked: nothing written); their paths.
func (p *listRenamePlan) entryMoved(cn *Content, user access.Asker, made func(*taskfiles.List)) ([]string, error) {
	from, dest := p.regs[p.l.Owner], p.regs[p.to]
	entry := from.Find(p.l.Name)
	from.Lists = slices.DeleteFunc(from.Lists, func(x *taskfiles.List) bool { return x.Name == p.l.Name })
	entry.Owner = p.to
	if made != nil {
		made(entry)
	}
	dest.Lists = append(dest.Lists, entry)
	var paths []string
	for _, o := range []access.Owner{p.l.Owner, p.to} {
		path, err := cn.TaskFiles.WriteListsLocked(user, o, p.regs[o])
		if err != nil {
			return nil, err
		}
		paths = append(paths, path...)
	}
	return paths, nil
}

// movedInMemory: tasks (user's, read for the move's write) as the move
// lands them: those of the owners of beside (the task files of its
// landing, where the list goes: renameApart) with their text re-pointed
// (follows), the list's own with their text read where they go
// (ownTextMoved) and moved there (moveListTasks). The text of the place
// it leaves is Zonewiki's to re-point, in its landing after.
func (p *listRenamePlan) movedInMemory(cn *Content, user access.Asker, beside []taskfiles.File, tasks []*access.Task) {
	follows := p.follows(cn)
	for _, t := range tasks {
		if slices.ContainsFunc(beside, func(f taskfiles.File) bool { return f.Owner == t.Owner }) {
			follows(t.Owner, t)
		}
	}
	p.ownTextMoved(tasks)
	cn.moveListTasks(user, tasks, p.l, &tasksyntax.ListInfo{Name: p.l.Name, Owner: p.to})
}

// newMovePlan: newListPlan for the move of the list l to the place to,
// refused first where user can't write both registries (WritesLists):
// found at the second's write, after the first was written, the list
// would be in neither.
func (cn *Content) newMovePlan(user access.Asker, l tasksyntax.ListInfo, to access.Owner) (*listRenamePlan, error) {
	if cn.TaskFiles.WritesLists(user, l.Owner, to) != nil {
		// The door asked who writes where already: what differs now are the places since.
		return nil, refusal.RefuseAs(refusal.RefusedConflict, MsgListsChanged)
	}
	return cn.newListPlan(user, l, to, l.Name)
}

// PinListOp pins the list user names ref ("1": last), makes it their first
// pinned list ("first"), or unpins it ("0"). The pins are the user's own
// (their registry); one with no private folder has none (inboxRefused).
func (cn *Content) PinListOp(user access.Asker, ref, pin string) error {
	owner := cn.pinOwner(user)
	if err := cn.CapRefused(user, cn.OwnerPlace(owner)); err != nil {
		return err
	}
	if err := cn.inboxRefused(user); err != nil {
		return err
	}
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	lists := cn.TaskLists(user)
	l, ok := tasksyntax.ResolveList(ref, lists)
	if !ok {
		return refusal.RefuseAs(refusal.RefusedNotFound, MsgNoList, tasksyntax.CleanList(ref))
	}
	reg, err := cn.TaskFiles.ReadListsStrict(owner)
	if err != nil {
		return err
	}
	is := func(r string) bool { x, ok := tasksyntax.ResolveList(r, lists); return ok && x.Ref == l.Ref }
	msg := commitwords.ListPinned.Say(l.Name)
	switch pin {
	case "0":
		reg.Pinned = slices.DeleteFunc(reg.Pinned, is)
		msg = commitwords.ListUnpinned.Say(l.Name)
	case "1":
		if !slices.ContainsFunc(reg.Pinned, is) {
			reg.Pinned = append(reg.Pinned, l.Ref)
		}
	case "first":
		reg.Pinned = append([]string{l.Ref}, slices.DeleteFunc(reg.Pinned, is)...)
		msg = commitwords.ListPinnedFirst.Say(l.Name)
	default:
		return refusal.Refuse(msgListPinInvalid)
	}
	reg.PinsSet = true
	path, err := cn.TaskFiles.WriteListsLocked(user, owner, reg)
	if err != nil {
		return err
	}
	return cn.CommitLists(user, msg, path)
}

// PinOrderOp puts user's pinned lists in the order refs names them (the
// row's pills, dragged): the pinned lists among refs first, as named, then
// the pinned ones it leaves out, as they were. Nothing is pinned or unpinned by it; an order that is the one
// they have writes nothing.
func (cn *Content) PinOrderOp(user access.Asker, refs []string) error {
	owner := cn.pinOwner(user)
	if err := cn.CapRefused(user, cn.OwnerPlace(owner)); err != nil {
		return err
	}
	if err := cn.inboxRefused(user); err != nil {
		return err
	}
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	lists := cn.TaskLists(user)
	var was, now []string
	for _, l := range cn.PinnedLists(user, lists) {
		was = append(was, l.Ref)
	}
	for _, ref := range refs {
		if l, ok := tasksyntax.ResolveList(tasksyntax.CleanList(ref), lists); ok && slices.Contains(was, l.Ref) && !slices.Contains(now, l.Ref) {
			now = append(now, l.Ref)
		}
	}
	for _, ref := range was {
		if !slices.Contains(now, ref) {
			now = append(now, ref)
		}
	}
	if slices.Equal(was, now) {
		return nil
	}
	reg, err := cn.TaskFiles.ReadListsStrict(owner)
	if err != nil {
		return err
	}
	reg.Pinned, reg.PinsSet = now, true
	path, err := cn.TaskFiles.WriteListsLocked(user, owner, reg)
	if err != nil {
		return err
	}
	return cn.CommitLists(user, commitwords.PinsReordered.Say(), path)
}

// SetListPlaceOp moves the shared or group's list user names ref, with its
// tasks, to the place group says (cleanGroup: a group user is in; "":
// everyone's), for who manages it (CanManageList): its entry goes to that
// place's registry and its tasks' files to that place's folder, in one
// commit. It asks first (AskError, listMoveQuestion: who will see it, who
// no longer will), until yes is the digest of that question
// (AskError.Digest; a question changed since asks again); tasks given to
// someone who no longer sees them keep their names and count as no one's
// (AssigneeGone). What names it follows where every reader sees it there
// (MoveListTo); the door holds PagesMu (it writes pages). Returns the
// list's address there (ListRef).
func (cn *Content) SetListPlaceOp(user access.Asker, ref, group, yes, suffix string, check ...func(pages []string) error) (string, error) {
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	l, to, _, _, err := cn.listPlaceAsked(user, ref, group, yes)
	if err != nil {
		return "", err
	}
	return tasksyntax.ListRef(to, l.Name), cn.MoveListTo(user, l, to, commitwords.ListMovedTo.Say(l.Name, tasksyntax.PlaceWords(to).String())+suffix, nil, check)
}

// CheckListPlace: why SetListPlaceOp of the same list and group would be
// refused or asked first (its AskError, no yes given), nil when it would go
// on; nothing is written. Who sees…'s dialog says its refusal and its
// question again from it, of the names alone.
func (cn *Content) CheckListPlace(user access.Asker, ref, group string) error {
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	_, _, _, _, err := cn.listPlaceAsked(user, ref, group, "")
	return err
}

// listPlaceAsked: the list user names ref and the place group says, as
// SetListPlaceOp asks to move it there, under the task files' lock, which
// the caller holds; with the tasks read for the write. Refused where it
// can't go there, asked first (AskError, listMoveQuestion) where yes is
// not the digest of its question.
func (cn *Content) listPlaceAsked(user access.Asker, ref, group, yes string) (l tasksyntax.ListInfo, to access.Owner, active, closed []*access.Task, err error) {
	if l, err = cn.listForManage(user, ref, cn.TaskLists(user)); err != nil {
		return
	}
	if l.Private() {
		err = refusal.Refuse(msgListPlacePrivate, l.Name)
		return
	}
	g, err := cn.cleanGroup(user, group)
	if err != nil {
		return
	}
	to = taskmodel.SharedOwner
	if g != "" {
		to = taskmodel.SpaceOwner(g)
	}
	if err = cn.MayPutAt(user, to); err != nil {
		return
	}
	if to == l.Owner {
		err = refusal.RefuseAs(refusal.RefusedUnchanged, msgListPlaceUnchanged, l.Name, tasksyntax.PlaceWords(to))
		return
	}
	if tasksyntax.RegTaken(cn.TaskFiles.ReadLists(to), l.Name) {
		err = refusal.Refuse(MsgListPlaceTaken, l.Name, tasksyntax.PlaceWords(to))
		return
	}
	if err = cn.GeneralNameRefused(user, l.Name, to, true); err != nil {
		return
	}
	if active, closed, err = cn.TaskFiles.ReadForWriteLocked(user); err != nil {
		return
	}
	err = cn.leavesAsked(cn.listMoveQuestion(l, slices.Concat(active, closed), to), yes)
	return
}

// AskError: an operation that wants a yes first: what it would do, said;
// the door asks, and calls again confirmed. As an error it says its
// Text. facts: what the question stands for beyond its words, which its
// yes is to as well ("" for none): a move's every page and everyone it
// takes them from and to by name, and the lists it goes between with
// their roles (MoveQuestion), where its words say a few of them.
type AskError struct {
	saidpkg.Said
	Facts string
	name  string // what a yes to a move names (Yes): where the task or list goes; "" for other questions
}

// Text: the question for the user, the key's text with its values.
func (e *AskError) Text() string { return e.Said.String() }

func (e *AskError) Error() string { return e.Text() }

// Digest: what the yes to the question carries of it: the digest
// (questionDigest) of its text and its facts, so a yes is to the facts
// the question stood for, not only to its words.
func (e *AskError) Digest() string { return questionDigest(e.digested()) }

// Confirm: the yes a door sends back to the question, of a move to the
// name to (ConfirmValue of its text and its facts).
func (e *AskError) Confirm(to string) string { return ConfirmValue(to, e.digested()) }

// Yes: the yes a door sends back to the question of a task's or a list's
// move to another space (spaceMoveQuestion), of the name it goes to: the
// list's address (Confirm of that name).
func (e *AskError) Yes() string { return e.Confirm(e.name) }

// digested: what Digest is of: the text, and its facts after it.
func (e *AskError) digested() string {
	if e.Facts == "" {
		return e.Text()
	}
	return e.Text() + "\n\n" + e.Facts
}

// SetListTabs writes the shared set of tabs of the list user names ref
// (its entry's "tabs"), in a commit by user, as its settings are
// (changeListEntry): was, the set as the page showed it (ListTabsOf), is
// compared with the entry under the lock, another set ErrTabsChanged; the
// same set again writes nothing. The list's labels and limit stay (its
// default's).
func (cn *Content) SetListTabs(user access.Asker, ref string, was, tabs []tasksyntax.TaskTab) error {
	tabs, err := tasksyntax.CheckTabs(tabs, tasksyntax.SharedAllTabs)
	if err != nil {
		return err
	}
	return cn.changeListEntry(user, ref, commitwords.ListTabsChanged, func(l tasksyntax.ListInfo, entry *taskfiles.List) error {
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
// any list is read (OwnListTabsRefused), and then an unseen list and an
// unknown one alike (MsgNoList). was: the tabs as the page showed them
// (OwnListTabs), compared under the lock with a strict read of user's
// registry (one that can't be read refuses, never an empty one written);
// a list_tabs that is no object is ErrCorrupt before that, kept as it is. No other
// key is touched, none pruned for a list TaskLists didn't give: a group
// registry it couldn't read would lose good tabs.
func (cn *Content) SetOwnListTabs(user access.Asker, ref string, was, tabs []tasksyntax.TaskTab) error {
	if err := cn.OwnListTabsRefused(user); err != nil {
		return err
	}
	tabs, err := tasksyntax.CheckTabs(tabs, tasksyntax.OwnAllTabs)
	if err != nil {
		return err
	}
	owner := taskmodel.UserOwner(user.Name)
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	l, ok := tasksyntax.ResolveList(ref, cn.TaskLists(user))
	if !ok || !cn.CanSeeList(user, l) {
		return refusal.RefuseAs(refusal.RefusedNotFound, MsgNoList, tasksyntax.CleanList(ref))
	}
	return cn.changeRegistryLocked(user, owner, commitwords.OwnListTabsChanged.Say(l.Name), func(reg *taskfiles.Registry) error {
		shown := tasksyntax.OwnListTabs(reg, l.Ref, cn.TaskFiles.ListsPath(owner))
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
func (cn *Content) SetListSettingsOp(user access.Asker, ref string, set map[string]string) error {
	set, err := tasksyntax.CheckEmbedSettings(set, tasksyntax.ListSettingKeys)
	if err != nil {
		return err
	}
	return cn.changeListEntry(user, ref, commitwords.ListSettingsChanged, func(_ tasksyntax.ListInfo, entry *taskfiles.List) error {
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
// is MsgListsChanged (never one added). change answering
// errRegistryUnchanged writes nothing.
func (cn *Content) changeListEntry(user access.Asker, ref string, words commitwords.Word, change func(tasksyntax.ListInfo, *taskfiles.List) error) error {
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	l, err := cn.listForManage(user, ref, cn.TaskLists(user))
	if err != nil {
		return err
	}
	reg, err := cn.TaskFiles.ReadListsStrict(l.Owner)
	if err != nil {
		return err
	}
	entry := reg.Find(l.Name)
	if entry == nil {
		return refusal.RefuseAs(refusal.RefusedConflict, MsgListsChanged)
	}
	if err := change(l, entry); errors.Is(err, errRegistryUnchanged) {
		return nil
	} else if err != nil {
		return err
	}
	path, err := cn.TaskFiles.WriteListsLocked(user, l.Owner, reg)
	if err != nil {
		return err
	}
	return cn.CommitLists(user, words.Say(l.Name), path)
}
