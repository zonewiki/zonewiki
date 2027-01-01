// The views My tasks, Inbox and All, and what a user keeps for how they see
// lists: which tasks a view shows, its settings and its tabs, the order of
// My tasks, the pinned lists and a list's tabs.

package tasks

import (
	"encoding/json"
	"errors"
	"slices"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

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

// PinsChosen: user has chosen which lists are pinned, be it none, as their
// registry says ("pinned"): only the pinned ones have a line in the sidebar
// then. false for who has no registry of their own to choose in, or whose
// connection isn't given it, as PinnedLists has no pins for them.
func (tk *Tasks) PinsChosen(user access.Asker) bool {
	owner := tk.InboxOwner(user)
	return !owner.Shared() && !tk.LacksPrivate(user) && tk.TaskFiles.ReadLists(owner).PinsSet
}

// allHidden: the key of a user's own registry, true once they took the line All
// tasks out of their sidebar (Registry.Raw: an older Zonewiki keeps it).
const allHidden = "all_hidden"

// AllTasksHidden: user took the line All tasks out of their sidebar; false for
// whom PinsChosen is.
func (tk *Tasks) AllTasksHidden(user access.Asker) bool {
	owner := tk.InboxOwner(user)
	return !owner.Shared() && !tk.LacksPrivate(user) && string(tk.TaskFiles.ReadLists(owner).Raw(allHidden)) == "true"
}

// PinAllTasksOp gives All tasks its line in user's sidebar ("1"), or takes it
// away ("0"): their own choice, kept in their registry, and none of which lists
// are pinned.
func (tk *Tasks) PinAllTasksOp(user access.Asker, pin string) error {
	if pin != "0" && pin != "1" {
		return refusal.Refuse(msgListPinInvalid)
	}
	if err := tk.OwnRegistryRefused(user); err != nil {
		return err
	}
	words, value := commitwords.AllTasksShown, json.RawMessage(nil)
	if pin == "0" {
		words, value = commitwords.AllTasksHidden, json.RawMessage("true")
	}
	return tk.changeRegistry(user, tk.InboxOwner(user), words.Say(), func(reg *taskfiles.Registry) error {
		if string(reg.Raw(allHidden)) == string(value) {
			return errRegistryUnchanged
		}
		reg.SetRaw(allHidden, value)
		return nil
	})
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
// unassigned shared task, or one that counts as no one's, is its list's,
// not anyone's, and in the My tasks of who chose that for its list
// (ListInfo.MineUnassigned, SetMineUnassignedOp). Only who has My
// tasks (HasMine: no viewer) is shown it (ScopeFilter), and they can be
// given tasks. The browser has the same rule (TasksCore.inMine;
// go/testdata/mine_cases.json runs through both).
func (tk *Tasks) MineFilter(user access.Asker, lists map[string]tasksyntax.ListInfo) func(*access.Task) bool {
	return func(t *access.Task) bool {
		ref := tasksyntax.TaskListRef(t, lists)
		l := lists[ref] // none for "": no list has it
		return tasksyntax.InMine(t, l.LeftOut(), l.MineUnassigned, tk.AssigneeGone, user)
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
// for an asker its user's private place isn't there for, or where it can't
// be read. What My tasks shows until they save any is in it (fillMine), for
// who has My tasks.
func (tk *Tasks) mineRegistry(user access.Asker) *taskfiles.Registry {
	if tk.LacksPrivate(user) {
		return &taskfiles.Registry{}
	}
	reg, err := tk.TaskFiles.ReadListsStrict(tk.InboxOwner(user))
	if err != nil {
		return &taskfiles.Registry{}
	}
	if tk.HasMine(user) {
		fillMine(reg)
	}
	return reg
}

// fillMine puts what My tasks shows until its user saves tabs or settings
// of it into reg, as read from their registry: Open and Today, opening on
// Today. Not where reg has the key of its tabs, whatever it holds: every
// save writes it, so a Today renamed or deleted stays so.
func fillMine(reg *taskfiles.Registry) {
	if reg.Raw(tasksyntax.MineTabs.Key()) != nil {
		return
	}
	first := append(tasksyntax.DefaultTabs(), tasksyntax.TaskTab{Name: "Today", Filter: "by:today"})
	reg.SetRaw(tasksyntax.MineTabs.Key(), tasksyntax.EncodeTabs(first, 4))
	if reg.Mine["view"] == "" {
		if reg.Mine == nil {
			reg.Mine = map[string]string{}
		}
		reg.Mine["view"] = "Today"
	}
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
	sharedReg, ownReg, _, _ := tk.listRegistries(user)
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
	if _, ownReg, _, _ := tk.listRegistries(user); ownReg != nil && !l.Private() {
		own = tasksyntax.OwnListTabs(ownReg, l.Ref, tk.TaskFiles.ListsPath(taskmodel.UserOwner(user.Name)))
	}
	return tasksyntax.ListTabsOf(l), own
}

// SetMineParams writes user's settings of My tasks with those of set
// changed, in a commit by user; was: the params as the dialog saw them.
// The tabs shown until now are saved with them (fillMine), or a view taken
// out would be back at the next read.
func (tk *Tasks) SetMineParams(user access.Asker, was string, set map[string]string) error {
	return tk.setOwnViewParams(user, was, set, commitwords.MySettingsChanged, viewSettings{shown: tk.MineParams,
		kept: func(reg *taskfiles.Registry) *map[string]string {
			fillMine(reg)
			return &reg.Mine
		}})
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
		if s == tasksyntax.MineTabs {
			fillMine(reg)
		}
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
// a view over several spaces shows their tasks in (OpenOrder). Under it all
// stand the unassigned tasks they show there (SetMineUnassignedOp) and gave
// no place.
func (tk *Tasks) MineOrder(user access.Asker) []string {
	return slices.Concat(tasksyntax.MineOrderOf(tk.mineRegistry(user), tk.TaskFiles.Open(user), tk.MineFilter(user, tk.TaskLists(user)), tk.NoOnes, tk.SpaceOrder(user)))
}

// ReorderMine changes the manual order of user's My tasks by the moves that
// moves gives for the order as it is (tasksyntax.MineOrderOf: a task not yet placed
// there is placed where it is shown, first, an unassigned one only where the
// move needs it, tasksyntax.MineOrderMoved), in a commit by user: no task
// is written, and no list's order changes. The moves are given, and move,
// only what user sees; they are made in the whole order
// (tasksyntax.MineOrderToSave), so a task a limited connection wasn't given,
// or that can't be read now, keeps its place in it. The order is kept by the
// tasks' ids alone: two owners' tasks of one id have one place there, and a
// move of one beside the other is none.
func (tk *Tasks) ReorderMine(user access.Asker, message commitwords.Subject, moves func(order []string) ([]tasksyntax.TaskMove, error)) error {
	if err := tk.mineOrderRefused(user); err != nil {
		return err
	}
	// Read before the lock (Store.Lock): a task made or reopened since is one
	// not seen, and keeps its place.
	open, in := tk.TaskFiles.Open(user), tk.MineFilter(user, tk.TaskLists(user))
	return tk.changeRegistry(user, tk.InboxOwner(user), message, func(reg *taskfiles.Registry) error {
		order, unplaced := tasksyntax.MineOrderOf(reg, open, in, tk.NoOnes, tk.SpaceOrder(user))
		shown := slices.Concat(order, unplaced)
		made, err := moves(slices.Clone(shown))
		if err != nil {
			return err
		}
		made = tasksyntax.MovesAmong(shown, movesByID(open, made))
		closed := map[string]bool{} // as of now, under the lock: what is let go is closed
		_, done := tk.taskRecords(user)
		for _, d := range done {
			closed[d.task.ID] = true
		}
		reg.Order, reg.OrderSet = tasksyntax.MineOrderMoved(tasksyntax.MineOrderToSave(reg, order, closed), unplaced, made), true
		return nil
	})
}

// movesByID: moves with the tasks of open they name by their ids, as the
// order of My tasks keeps them, a neighbour that names none as "" and a move
// of none, or beside another task of its own id, left out.
func movesByID(open []*access.Task, moves []tasksyntax.TaskMove) (made []tasksyntax.TaskMove) {
	named := tasklogic.ByRef(open)
	id := func(ref string) string {
		if t := named(ref); t != nil {
			return t.ID
		}
		return ""
	}
	for _, m := range moves {
		m = tasksyntax.TaskMove{ID: id(m.ID), After: id(m.After), Before: id(m.Before)}
		if m.ID != "" && m.ID != m.After && m.ID != m.Before {
			made = append(made, m)
		}
	}
	return made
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

// PositionMine puts the tasks ids, in that order, at pos in the manual
// order of user's My tasks (an assistant's update_task with mine): the
// first at the top, at the bottom, or right after or before pos's task,
// each next one after the one before it. Refused with nothing changed for
// a task that isn't in My tasks.
func (tk *Tasks) PositionMine(user access.Asker, ids []string, pos tasklogic.OrderPos, message commitwords.Subject) error {
	named := tasklogic.ByRef(tk.TaskFiles.Open(user))
	id := func(ref string) string {
		if t := named(ref); t != nil {
			return t.ID
		}
		return ref // in no order: refused
	}
	ids, pos.Task = slices.Clone(ids), id(pos.Task)
	for i, ref := range ids {
		ids[i] = id(ref)
	}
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

// PinListOp pins the list user names ref ("1": last), makes it their first
// pinned list ("first"), or unpins it ("0"). The pins are the user's own
// (their registry); one with no private folder has none (inboxRefused). shown:
// the lists with a line in their sidebar, pinned with this first change
// (pinsBegun).
func (tk *Tasks) PinListOp(user access.Asker, ref, pin string, shown ...string) error {
	words := commitwords.ListPinned
	switch pin {
	case "0":
		words = commitwords.ListUnpinned
	case "first":
		words = commitwords.ListPinnedFirst
	}
	return tk.changeListRefs(user, ref, words, func(reg *taskfiles.Registry, l tasksyntax.ListInfo, is func(string) bool) error {
		pins, _, err := tk.pinsBegun(user, reg, shown)
		if err != nil {
			return err
		}
		switch pin {
		case "0":
			reg.Pinned = slices.DeleteFunc(pins, is)
		case "1":
			if !slices.ContainsFunc(pins, is) {
				pins = append(pins, l.Ref)
			}
			if slices.Equal(pins, reg.Pinned) {
				return errRegistryUnchanged
			}
			reg.Pinned = pins
		case "first":
			reg.Pinned = append([]string{l.Ref}, slices.DeleteFunc(pins, is)...)
		default:
			return refusal.Refuse(msgListPinInvalid)
		}
		reg.PinsSet = true
		return nil
	})
}

// changeListRefs changes what user's own registry says of the list they
// name ref (its pin, its unassigned tasks in My tasks), in a commit by user
// that says words of it: change gets the list and whether an address the
// registry holds is the list's.
func (tk *Tasks) changeListRefs(user access.Asker, ref string, words commitwords.Word,
	change func(reg *taskfiles.Registry, l tasksyntax.ListInfo, is func(string) bool) error) error {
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
	return tk.changeRegistryLocked(user, tk.InboxOwner(user), words.Say(l.Name), func(reg *taskfiles.Registry) error { return change(reg, l, is) })
}

// OffersMineUnassigned: the unassigned tasks of the list l can be in a
// user's My tasks: a shared list's, in a space that isn't archived.
func (tk *Tasks) OffersMineUnassigned(l tasksyntax.ListInfo) bool {
	return !l.Private() && !tk.Archived(tk.OwnerPlace(l.Owner))
}

// SetMineUnassignedOp puts the unassigned tasks of the shared list user
// names ref in their My tasks ("1"), or takes them out again ("0"): the
// user's own choice, kept in their registry as a pin is.
func (tk *Tasks) SetMineUnassignedOp(user access.Asker, ref, show string) error {
	words := commitwords.ListUnassignedShown
	if show == "0" {
		words = commitwords.ListUnassignedHidden
	}
	return tk.changeListRefs(user, ref, words, func(reg *taskfiles.Registry, l tasksyntax.ListInfo, is func(string) bool) error {
		switch {
		case l.Private():
			return refusal.Refuse(msgListUnassignedPrivate, l.Name)
		case show == "0":
			reg.MineUnassigned = slices.DeleteFunc(reg.MineUnassigned, is)
		case show != "1":
			return refusal.Refuse(msgListUnassignedInvalid)
		case !slices.ContainsFunc(reg.MineUnassigned, is):
			reg.MineUnassigned = append(reg.MineUnassigned, l.Ref)
		}
		return nil
	})
}

// PinOrderOp puts user's pinned lists in the order refs names them (the
// row's pills or edit mode's rows, dragged): the pinned lists among refs first, as named, then
// the pinned ones it leaves out, as they were. Nothing is pinned or unpinned by it: a pin
// whose list user doesn't see now (its space closed or unreadable, a
// connection not given it) stays at its place among them (PinsReordered).
// An order that is the one they have writes nothing. shown: as PinListOp's.
func (tk *Tasks) PinOrderOp(user access.Asker, refs []string, shown ...string) error {
	if err := tk.OwnRegistryRefused(user); err != nil {
		return err
	}
	return tk.changeRegistry(user, tk.InboxOwner(user), commitwords.PinsReordered.Say(), func(reg *taskfiles.Registry) error {
		begun, known, err := tk.pinsBegun(user, reg, shown)
		if err != nil {
			return err
		}
		pins, changed := shared.PinsReordered(begun, refs, known)
		if !changed && slices.Equal(begun, reg.Pinned) {
			return errRegistryUnchanged
		}
		reg.Pinned, reg.PinsSet = pins, true
		return nil
	})
}

// pinsBegun: reg's pins as a change of them finds them (shared.PinsBegun, of
// shown) and what tells which list of user's a ref is. Refused while they never
// chose and some lists, or a space's own file (PlacesTold), can't be read: one
// of those may have a line that shown lacks.
func (tk *Tasks) pinsBegun(user access.Asker, reg *taskfiles.Registry, shown []string) ([]string, func(string) string, error) {
	lists := tk.TaskLists(user)
	known := func(ref string) string {
		l, _ := tasksyntax.ResolveList(tasksyntax.CleanList(ref), lists)
		return l.Ref
	}
	if !reg.PinsSet {
		if err := tk.ListsUnread(user); err != nil {
			return nil, nil, err
		} else if err := tk.PlacesTold(user); err != nil {
			return nil, nil, errors.Join(taskfiles.ErrCorrupt, err)
		}
	}
	return shared.PinsBegun(reg.Pinned, reg.PinsSet, shown, known), known, nil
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
