// Task lists' names: a list's name checked and cleaned, the general list,
// the Inbox and the scopes (mine, updates), a list's entry in its place
// (ListInfo) and who manages it, and a list's references in text renamed.

package tasksyntax

import (
	"encoding/json"
	"fmt"
	"golang.org/x/text/unicode/norm"
	"net/url"
	"slices"
	"strings"
	"zonewiki/internal/asker"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/said"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// GeneralListName: the shared list that takes a shared task that loses its
// list (a shared task is always in one): a deleted list's when no other is
// named, an imported task whose list is gone. Made when first needed;
// otherwise a list as any other, made, renamed, moved and deleted as any,
// but while it is called so managed by its space's owners alone
// (ListInfoOf).
const GeneralListName = "general"

// ListInfo: a list as one user sees it.
type ListInfo struct {
	Ref    string          // its address where there is no page (ListRef): todo, private/todo, dev/todo
	Name   string          // as its registry has it
	Owner  taskmodel.Owner // whose it is, its place (OwnerPlace): everyone's, a user's private list, a group's
	Params TasksParams     // its settings as an embed's params, with list=<Ref>
	Owners []string        // a shared or group's list's owners (CanManageList); none: a list from before owners, and a general (ListInfoOf)
	Tabs   json.RawMessage // its shared set of tabs as its entry has it ("tabs"; nil none), read when drawn (ListTabsOf)
	// MineUnassigned: the user has its unassigned tasks in their My tasks
	// too (their registry's mine_unassigned; Tasks.TaskLists): a shared
	// list's alone.
	MineUnassigned bool
}

// Private: only its owner sees the list and the tasks in it.
func (l ListInfo) Private() bool { return l.Owner.Personal() }

// Group: the group whose list it is (its members see it), "" for any other.
func (l ListInfo) Group() string {
	g, _ := l.Owner.Group()
	return g
}

// LeftOut: the list's tasks are left out of My tasks (its setting home=off):
// a catalogue, a someday list. It counts for a list that is its user's own
// (a private one): a shared task is in My tasks by its assignee.
func (l ListInfo) LeftOut() bool { return strings.EqualFold(l.Params.Get("home"), "off") }

// ListSettingKeys: what List settings… sets on a list (the registry's
// keys), in the order they are kept.
var ListSettingKeys = []string{"view", "group", "new", "keep", "home"}

// ListInfoOf: a registry's list as the user who names it ref sees it. A
// general's owners are none (a name that looks the same too, IsGeneral), whatever its entry says (an older Zonewiki
// gave one the owners of a list deleted into it, a member made it): it
// holds the tasks of whoever's list goes or comes back, so it is its
// space's owners' alone, to manage (CanManageList) and in what a refusal
// names (NotOwnerMsg). A rename away writes them none (PlanListRename).
func ListInfoOf(l *taskfiles.List, ref string) ListInfo {
	owners := l.Owners()
	if IsGeneral(l.Name) {
		owners = nil
	}
	args := []string{"list=" + ref}
	for _, k := range taskfiles.ListSettings {
		if v := l.Settings[k]; v != "" && len(strings.Fields(v)) == 1 {
			args = append(args, k+"="+v)
		}
	}
	return ListInfo{Ref: ref, Name: l.Name, Owner: l.Owner, Params: ParseTasksParams(strings.Join(args, " ")),
		Owners: owners, Tabs: l.Extra["tabs"]}
}

// ResolveList: the list the address ref names among lists where there is
// no page (the Tasks page, the API, a tool, a pin): a plain name is the
// main space's (ResolveListIn).
func ResolveList(ref string, lists map[string]ListInfo) (ListInfo, bool) {
	return ResolveListIn(ref, taskmodel.SharedOwner(), lists)
}

// ResolveListIn: the list the address ref names among lists, read in the
// space home: a plain name is home's list of that name and never another
// space's, whatever other lists there are. A list of a space the user isn't
// in is none of lists, so its address names nothing, as a name no list has.
func ResolveListIn(ref string, home taskmodel.Owner, lists map[string]ListInfo) (ListInfo, bool) {
	l, ok := lists[ListRefIn(ref, home)]
	return l, ok
}

// TaskListRef: the address of the list a task is in (ListRef), among the
// lists the user sees; "" for none, and for a list they don't see.
func TaskListRef(t *taskmodel.Task, lists map[string]ListInfo) string {
	if t.List == "" {
		return ""
	}
	ref := ListRef(t.Owner, t.List)
	if l, ok := lists[ref]; ok && l.Owner == t.Owner {
		return ref
	}
	return ""
}

// InboxRef: what names the Inbox where a list is named: the tasks in no
// list (/tasks?list=inbox, [[tasks: list=inbox]], the filter word
// list:inbox). Those are each user's own, private: a new task goes there
// unless it is made in a list or names one, and a shared task is always in
// a list. No list is called so
// (CheckListName). "none" names them too.
const InboxRef = "inbox"

// IsInbox: ref names the Inbox: "inbox" or "none", but for a user who sees
// a list of that name (one made before the name was kept).
func IsInbox(ref string, lists map[string]ListInfo) bool {
	return namesKept(ref, lists, InboxRef, "none")
}

// MineRef and AllRef: what names My tasks and All tasks where a list is
// named (/tasks?list=mine, [[tasks: list=all]]). No list is called so
// (CheckListName).
const (
	MineRef = "mine"
	AllRef  = "all"
)

// IsMine: ref names My tasks: "mine", but for a user who sees a list of
// that name (one made before the name was kept), as IsInbox.
func IsMine(ref string, lists map[string]ListInfo) bool {
	return namesKept(ref, lists, MineRef)
}

// IsAll: ref names All tasks: "all", but for a user who sees a list of
// that name, as IsInbox.
func IsAll(ref string, lists map[string]ListInfo) bool {
	return namesKept(ref, lists, AllRef)
}

// namesKept: ref is one of the kept names (cleaned), and no list the user
// sees (lists) has it: for them the name is the list.
func namesKept(ref string, lists map[string]ListInfo, kept ...string) bool {
	if !slices.Contains(kept, CleanList(ref)) {
		return false
	}
	_, ok := ResolveList(ref, lists)
	return !ok
}

// InScope: a task belongs to a view: scope is a list's address (its tasks,
// read where there is no page), several joined by "|" (any of theirs),
// "inbox" for the tasks in no list kept in inbox's files or its user's
// private spaces', the viewer's Inbox (IsInbox, InboxOwner: a shared task
// in no list is in no one's), or "" for every task.
func InScope(t *taskmodel.Task, scope string, lists map[string]ListInfo, inbox taskmodel.Owner) bool {
	if scope == "" {
		return true
	}
	if IsInbox(scope, lists) {
		user, mine := t.Owner.User()
		return t.List == "" && (t.Owner == inbox || mine && taskmodel.UserOwner(user) == inbox)
	}
	ref := TaskListRef(t, lists)
	return ref != "" && slices.ContainsFunc(strings.Split(scope, "|"), func(s string) bool { return ListRefIn(s, taskmodel.SharedOwner()) == ref })
}

// MineScope: the scope of My tasks (MineFilter), as paramsScope and
// queryScope give it. No list's ref: a name has no "|".
const MineScope = "|mine"

// InMine: MineFilter's rule for one task: out, its list is left out of My
// tasks; unassigned, its list's unassigned tasks are in it
// (ListInfo.MineUnassigned); gone, whether a shared task's assignee no
// longer has it. A private task is user's unless out, a shared one by its
// assignee, and one that is no one's where unassigned.
func InMine(t *taskmodel.Task, out, unassigned bool, gone func(*taskmodel.Task) bool, user asker.Asker) bool {
	switch {
	case t.Private():
		return !out
	case t.Assignee != user.Name && !unassigned:
		return false // whoever has it: gone isn't asked
	case t.Assignee == "" || gone(t):
		return unassigned
	}
	return t.Assignee == user.Name
}

// SourceScope: the scope a list= names among the lists the user sees:
// "mine" My tasks (MineScope) to who has them (hasMine), All tasks to who
// hasn't, "all" and none every task (""), any other a list's ref, as
// CleanList makes it, "inbox" the Inbox's (IsInbox). A kept name the user
// sees a list of is that list (IsMine, IsAll).
func SourceScope(list string, lists map[string]ListInfo, hasMine bool) string {
	switch {
	case IsMine(list, lists) && hasMine:
		return MineScope
	case IsMine(list, lists):
		return ""
	case IsAll(list, lists):
		return ""
	}
	return CleanList(list)
}

// UpdatesScope: the scope of Updates (/updates, updates.go): the tasks with
// news for the user (NewsFor), wherever they are, the closed ones of this
// month and the last among them (UpdatesFor). No list's ref, as MineScope.
const UpdatesScope = "|updates"

// MineSettingKeys: what My tasks' and the Inbox's settings dialogs set
// (their tabs' names and limits are their tabs').
var MineSettingKeys = []string{"view", "group"}

// MinePlaces: the open tasks (of open) the user gave a place in My tasks'
// order, as reg keeps it; nil where they ranked nothing there.
func MinePlaces(reg *taskfiles.Registry, open []*taskmodel.Task) []string {
	if !reg.OrderSet {
		return nil
	}
	left := make(map[string]bool, len(open))
	for _, t := range open {
		left[t.ID] = true
	}
	places := []string{}
	for _, id := range reg.Order {
		if left[id] {
			places, left[id] = append(places, id), false
		}
	}
	return places
}

// MineOrderOf: My tasks' order as reg keeps it, of the open tasks open, in
// two parts, shown one after the other. order: those with a place in it, and
// on top, newest first, those of My tasks (in) without: a task given to the
// user, a capture, until they place it (TasksCore.byOpenOrder shows them so,
// and placeUnplaced places a list's). unplaced: those without a place that
// are in My tasks only because the user shows their list's unassigned tasks
// there (noOnes: no one has them), newest first.
// Before anything is ranked there, order is the spaces' order (OpenOrder, the
// made spaces in the order spaces names them), each space's tasks in its
// own. What is closed or gone is not in it. The browser's rule is mineOrder
// in public/tasks-core.js; both run through go/testdata/mineorder_cases.json.
func MineOrderOf(reg *taskfiles.Registry, open []*taskmodel.Task, in, noOnes func(*taskmodel.Task) bool, spaces []string) (order, unplaced []string) {
	newest := func(a, b *taskmodel.Task) int { return strings.Compare(b.CreatedAt, a.CreatedAt) }
	rule := OpenOrder(spaces)
	if reg.OrderSet {
		rule = newest
	}
	ranked, placed := MinePlaces(reg, open), map[string]bool{}
	for _, id := range ranked {
		placed[id] = true
	}
	var own, free []*taskmodel.Task
	for _, t := range slices.Backward(open) { // as the views do: of two made at one moment, the later in the file first
		if placed[t.ID] || !in(t) {
			continue
		}
		if noOnes(t) {
			free = append(free, t)
		} else {
			own = append(own, t)
		}
	}
	slices.SortStableFunc(own, rule)
	slices.SortStableFunc(free, newest)
	order = make([]string, 0, len(own)+len(ranked))
	for _, t := range own {
		order, placed[t.ID] = append(order, t.ID), true
	}
	for _, t := range free {
		if !placed[t.ID] { // not another owner's task of one id: they have one place
			unplaced, placed[t.ID] = append(unplaced, t.ID), true
		}
	}
	return append(order, ranked...), unplaced
}

// MineOrderToSave: the whole of My tasks' order, for a write: shown, the
// order as who moves sees it (MineOrderOf's order), and the ids of reg's order that
// aren't in it, each where it stands there: a task that isn't seen now (its
// space closed or not given to the connection, its file unreadable) keeps
// its place.
// Only an id closed names, a task known to be closed, is let go. One of a
// deleted task stays, and is shown to nobody (MineOrderOf shows open tasks
// alone): that it is in no space, a closed private one too, is known only
// from a strict read of every space's files (taskfiles' TakenLocked), which
// a move doesn't make; Tasks.TasksOfIDs calls a task of such a space gone.
func MineOrderToSave(reg *taskfiles.Registry, shown []string, closed map[string]bool) []string {
	saved, open := make(map[string]bool, len(reg.Order)), make(map[string]bool, len(shown))
	for _, id := range reg.Order {
		saved[id] = true
	}
	var order []string
	for _, id := range shown {
		if open[id] = true; !saved[id] {
			order = append(order, id) // new, on top: before all of reg's
		}
	}
	for _, id := range reg.Order {
		if !closed[id] || open[id] {
			order = append(order, id)
		}
	}
	return order
}

// MineOrderMoved: what a move in My tasks saves: order (MineOrderToSave) and
// the unplaced tasks shown under it (MineOrderOf), after moves. An unplaced
// one gets a place only where it needs one: moved itself, or above a task
// that was put there; those below the last such task stay without, as none of
// them has to stay above anything. (TasksCore.withoutUnplaced)
func MineOrderMoved(order, unplaced []string, moves []TaskMove) []string {
	order = MoveIDs(slices.Concat(order, unplaced), moves)
	for i := len(order) - 1; i >= 0; i-- {
		moved := slices.ContainsFunc(moves, func(m TaskMove) bool { return m.ID == order[i] })
		if moved || !slices.Contains(unplaced, order[i]) {
			return order[:i+1]
		}
	}
	return order[:0]
}

// MovesAmong: moves as one who is shown the ids shown can make them: of
// those ids alone, and put by those alone, so that a move naming another
// is one naming no task (MoveIDs).
func MovesAmong(shown []string, moves []TaskMove) []TaskMove {
	var out []TaskMove
	for _, m := range moves {
		if !slices.Contains(shown, m.ID) {
			continue
		}
		if !slices.Contains(shown, m.After) {
			m.After = ""
		}
		if !slices.Contains(shown, m.Before) {
			m.Before = ""
		}
		out = append(out, m)
	}
	return out
}

// MoveIDs: the order of ids order after moves, one after the other: each
// moved id right after the id After names, else right before the one Before
// names, else first. As a list's moves (tasklogic.PlaceTasks), it is the order the
// server has that they are made in, so a view that is stale in one browser
// doesn't put its old order back over what was ranked in another. An id
// that isn't in order is not moved.
func MoveIDs(order []string, moves []TaskMove) []string {
	for _, m := range moves {
		i := slices.Index(order, m.ID)
		if i < 0 {
			continue
		}
		order = slices.Delete(order, i, i+1)
		at := 0
		if j := slices.Index(order, m.After); m.After != "" && j >= 0 {
			at = j + 1
		} else if j := slices.Index(order, m.Before); m.Before != "" && j >= 0 {
			at = j
		}
		order = slices.Insert(order, at, m.ID)
	}
	return order
}

// ErrSharedListed: a shared task can't be taken out of its list into its
// user's own place (the Inbox): a shared task is always in a shared list.
var ErrSharedListed = refusal.Refuse(msgListSharedTaskListed)

// ErrSharedStays: a shared task can't be made private: others have seen
// it.
var ErrSharedStays = refusal.Refuse(msgListSharedTaskStays)

// CheckListName: a list's name as it is kept (CleanList), or why it can't
// be one, without the name: a dialog says it again from the name in its
// address, which any link can fill (a length first, so no sentence of any
// length is said back).
func CheckListName(name string) (string, error) {
	// In its composed form (NFC): "café" typed with a combining accent is
	// the café of a keyboard that has é, as a file system may give either.
	list := norm.NFC.String(CleanList(strings.TrimLeft(strings.TrimSpace(name), "#")))
	switch {
	case list == "":
		return "", refusal.Refuse(msgListNameMissing)
	case len(list) > 60:
		return "", refusal.Refuse(msgListNameTooLong)
	case strings.ContainsAny(list, "[],|=\"/`\n"), strings.ContainsFunc(list, mdtext.BadNameRune):
		return "", refusal.Refuse(msgListNameBadChars)
	case mdtext.HasLockSign(list):
		return "", refusal.Refuse(msgListNameLock)
	case list == InboxRef || list == "none":
		return "", refusal.Refuse(msgListNameInbox, list)
	case list == MineRef:
		return "", refusal.Refuse(msgListNameView, list, "My tasks")
	case list == AllRef:
		return "", refusal.Refuse(msgListNameView, list, "All tasks")
	case !taskfiles.ListFolderNameable(list):
		// git~1 or zone~2: a folder the store won't name, so its tasks
		// could be neither read nor written.
		return "", refusal.Refuse(msgListNameStore, list)
	}
	return list, nil
}

// NotOwnerMsg: why a member who is no owner can't change the list itself.
func NotOwnerMsg(l ListInfo) said.Said {
	if len(l.Owners) == 0 {
		return msgListNotOwnerSpace.With(l.Name)
	}
	// "anna's and bo's and cy": each owner but the last with the words after it.
	var owners fmt.Stringer = NameList(l.Owners[len(l.Owners)-1])
	for i := len(l.Owners) - 2; i >= 0; i-- {
		owners = msgListOwnersAnd.With(l.Owners[i], owners)
	}
	return msgListNotOwner.With(l.Name, owners)
}

// listNameKey: what tells list names apart to who reads them: their
// compatibility form (NFKC: "ﬁ" is "fi", a full-width "ｔｅａｍ" is "team",
// a combining accent its letter's) in lower case. Two names with one key
// look alike, so in one space one list's name is taken for the other
// (NameTaken, RegTaken): no list sits beside another of the same look to
// take its tasks. In another space a name is free: a list is named with
// its space (ListRef).
func listNameKey(name string) string { return strings.ToLower(norm.NFKC.String(name)) }

// NameTaken: user sees a list of the space owner called name, or by a name
// that looks the same (listNameKey), but for the list except names (its own
// address, for a rename).
func NameTaken(name string, owner taskmodel.Owner, lists map[string]ListInfo, except ...string) bool {
	_, ok := ListLike(name, owner, lists, except...)
	return ok
}

// ListLike: the list of the space owner user sees (lists) called name, or
// by a name that looks the same (listNameKey), but for the list except
// names; false for none.
func ListLike(name string, owner taskmodel.Owner, lists map[string]ListInfo, except ...string) (ListInfo, bool) {
	key := listNameKey(name)
	for ref, l := range lists {
		if l.Owner == owner && listNameKey(l.Name) == key && !slices.Contains(except, ref) {
			return l, true
		}
	}
	return ListInfo{}, false
}

// IsGeneral: name is general, or looks the same (listNameKey): the list
// that takes its place's lost tasks (GeneralIn), its space's owners'
// (ListInfoOf).
func IsGeneral(name string) bool { return listNameKey(name) == listNameKey(GeneralListName) }

// RegTaken: the registry reg has a list called name, or by a name that
// looks the same (listNameKey), but except.
func RegTaken(reg *taskfiles.Registry, name string, except ...string) bool {
	return RegLike(reg, name, except...) != nil
}

// RegLike: the list of the registry reg called name, or by a name that
// looks the same (listNameKey), but except; nil for none.
func RegLike(reg *taskfiles.Registry, name string, except ...string) *taskfiles.List {
	key := listNameKey(name)
	for _, l := range reg.Lists {
		if listNameKey(l.Name) == key && !slices.Contains(except, l.Name) {
			return l
		}
	}
	return nil
}

// NonEmpty: paths without the empty ones (a file that didn't change).
func NonEmpty(paths []string) []string {
	return slices.DeleteFunc(paths, func(p string) bool { return p == "" })
}

// NoSpaceMark starts a group's name that names no space (NoSpace): no
// group's name has it.
const NoSpaceMark = "\x00"

// NoSpace: the group a new list's place takes for text, which names no
// space (a For that is none of New list…'s): cleanGroup refuses it as it
// refuses a space the asker isn't in, so a For mistyped makes the list
// nowhere else and tells nothing.
func NoSpace(text string) string { return NoSpaceMark + text }

// NoSpaceName: whether a space's name as a For says it after group: or @
// names none, which cleanGroup takes for the main space: empty or
// everyone (NoGroupsWord).
func NoSpaceName(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	return name == "" || name == people.NoGroupsWord
}

// NewListPlace: owner as CreateListOp's private and group take it: a
// user's own (private alone), a private space's (private, its name), a
// made space's (its name), the main space's (neither).
func NewListPlace(owner taskmodel.Owner) (private bool, group string) {
	if space, ok := owner.Space(); ok {
		return true, space
	}
	group, _ = owner.Group()
	return owner.Personal(), group
}

// GeneralIn: the name of the list of the registry reg that takes the
// tasks of its place that lose their list: one called general or by a
// name that looks the same (RegLike), else general, made in reg (made)
// with no owners of its own: its space's owners' (CanManageList), not
// who brought the tasks, since later deletes, restores and imports put
// others' tasks there.
func GeneralIn(reg *taskfiles.Registry) (name string, made bool) {
	if l := RegLike(reg, GeneralListName); l != nil {
		return l.Name, false
	}
	reg.Lists = append(reg.Lists, NewListEntry(GeneralListName))
	return GeneralListName, true
}

// NewListEntry: a registry's entry for a list made now (CreateListOp,
// GeneralIn), its set of tabs stored from the start: the default, Open
// alone.
func NewListEntry(name string) *taskfiles.List {
	return &taskfiles.List{Name: name, Settings: map[string]string{},
		Extra: map[string]json.RawMessage{"tabs": EncodeTabs(DefaultTabs(), 6)}}
}

// RenameRefs: a registry's pins, its lists with their unassigned tasks in
// My tasks (mine_unassigned) and the keys of its own tabs of lists
// (list_tabs, renameListTabs) with the refs rename changes renamed; how
// many were, of any (a registry whose tabs alone follow is written
// too). where: the registry's file, for the log.
func RenameRefs(reg *taskfiles.Registry, rename func(ref string) string, where string) int {
	renamed := renameListTabs(reg, rename, where)
	for _, refs := range [][]string{reg.Pinned, reg.MineUnassigned} {
		for i, ref := range refs {
			if n := rename(ref); n != ref {
				refs[i] = n
				renamed++
			}
		}
	}
	return renamed
}

// DropRefs: a registry's pins, lists with their unassigned tasks in My
// tasks (mine_unassigned) and own tabs of lists (list_tabs, dropListTabs)
// without those drop names; true when one went, of any.
// where: the registry's file, for the log.
func DropRefs(reg *taskfiles.Registry, drop func(ref string) bool, where string) bool {
	n := len(reg.Pinned) + len(reg.MineUnassigned)
	reg.Pinned, reg.MineUnassigned = slices.DeleteFunc(reg.Pinned, drop), slices.DeleteFunc(reg.MineUnassigned, drop)
	return dropListTabs(reg, drop, where) || len(reg.Pinned)+len(reg.MineUnassigned) != n
}

// RenameListInText: page or task text of the space home with the lists its
// [[tasks: list=…]] embeds and its links to /tasks?list= name renamed as
// rename says (an address, and the space it is read in, to an address; the
// same for one it leaves): an embed's address is read in home, as the page
// shows it (ListOnPage), a link's in the main space, as the Tasks page
// reads it (ResolveList). Code stays as written.
func RenameListInText(text string, home taskmodel.Owner, rename func(ref string, home taskmodel.Owner) string) string {
	return RewriteListRefs(text, home, func(ref string, home taskmodel.Owner, _ bool) string { return rename(ref, home) })
}

// RewriteListRefs: RenameListInText, rename told also whether the address
// is a link's (link: read where there is no page) or an embed's.
func RewriteListRefs(text string, home taskmodel.Owner, rename func(ref string, home taskmodel.Owner, link bool) string) string {
	masked, stash := mdtext.MaskCode(text)
	masked = TasksRE.ReplaceAllStringFunc(masked, func(m string) string {
		at := TasksRE.FindStringSubmatchIndex(m) // at[2:4]: the args
		args := embedWordRE.ReplaceAllStringFunc(m[at[2]:at[3]], func(word string) string {
			k, v, ok := strings.Cut(word, "=")
			if ok && strings.ToLower(k) == "list" {
				if n := rename(CleanList(v), home, false); n != CleanList(v) {
					return k + "=" + n
				}
			}
			return word
		})
		return m[:at[2]] + args + m[at[3]:]
	})
	masked = tasksURLRE.ReplaceAllStringFunc(masked, func(m string) string {
		at := strings.Index(m, "/tasks?") + len("/tasks?")
		parts := strings.Split(m[at:], "&")
		for i, part := range parts {
			k, v, _ := strings.Cut(part, "=")
			value, err := url.QueryUnescape(v)
			if err != nil || k != "list" {
				continue
			}
			if n := rename(CleanList(value), taskmodel.SharedOwner(), true); n != CleanList(value) {
				parts[i] = k + "=" + strings.TrimPrefix(ListHref(n), "/tasks?list=")
			}
		}
		return m[:at] + strings.Join(parts, "&")
	})
	return mdtext.UnmaskCode(masked, stash)
}

// ListDeletePlan: what a list's delete will do, worked out under the task
// files' lock and not yet written (the wiki's planListDelete): the list; the tasks
// user writes, the list's moved where they go (and its open ones closed,
// with wontDo); the registries that name it, the list gone from its
// owner's and the refs to it from the others'; whose of them change, in
// the order they are written; and how many tasks moved. Making it writes
// nothing; the wiki's applyListDelete does it.
type ListDeletePlan struct {
	List           ListInfo
	Active, Closed []*taskmodel.Task
	Regs           map[taskmodel.Owner]*taskfiles.Registry
	Writes         []taskmodel.Owner
	Moved          int
}

// PlaceWords: a list's place as a commit or a message says it: "the main
// space", "the space dev", "the private space shed" (by its name, as the
// commits that make one say it).
func PlaceWords(owner taskmodel.Owner) said.Said {
	if g, ok := owner.Group(); ok {
		return msgListPlaceGroup.With(g)
	}
	if s, ok := owner.Space(); ok {
		return msgListPlacePrivateSpace.With(s)
	}
	return MsgSpaceMain.With()
}
