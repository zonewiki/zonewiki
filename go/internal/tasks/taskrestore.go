// Tasks put back and brought in whole (docs/spec/tasks.md): RestoreTasksOp,
// the undo of a delete, which re-inserts task snapshots, and ImportTasksOp,
// which adds an export's tasks; both take the page lock's value (ph), so
// the routes /api/tasks/restore and /api/tasks/import call them under it.

package tasks

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// readWithIDsLocked: what a restore or an import reads under the task
// files' lock: the tasks user sees, for a write, and every owner's ids
// (IDsLocked: ids stay unique across the files; refused while a file of
// any owner can't be read).
func (tk *Tasks) readWithIDsLocked(user access.Asker) (active, closed []*access.Task, ids map[string]bool, err error) {
	if active, closed, err = tk.TaskFiles.ReadForWriteLocked(user); err != nil {
		return nil, nil, nil, err
	}
	if ids, err = tk.TaskFiles.IDsLocked(); err != nil {
		return nil, nil, nil, err
	}
	return active, closed, ids, nil
}

// RestoreTasksOp re-inserts user's task snapshots snaps (undo after
// delete), their ids and dates kept, each where placeSnapshot puts it (its
// list, else its place's general); ids that exist already are skipped, and
// a snapshot that isn't an object or a task is left out. Refused, nothing
// written, when user may not put one where it would go, or a task file
// can't be read. The restored tasks, written in one commit. Under the page
// lock (ph), as every one that makes a list does (a place's general
// here), so no task lands in a space while it ends.
func (tk *Tasks) RestoreTasksOp(ph shared.PagesHeld, user access.Asker, snaps []json.RawMessage) ([]*access.Task, error) {
	if err := tk.CheckHeld(ph, "RestoreTasksOp"); err != nil {
		return nil, err
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	active, closed, existing, err := tk.readWithIDsLocked(user)
	if err != nil {
		return nil, err
	}
	restored := []*access.Task{}
	lists, generals := tk.TaskLists(user), map[access.Owner]bool{}
	for _, s := range snaps {
		snap, ok := jsonobj.As[jsonobj.Obj](s)
		if !ok {
			continue
		}
		t := tk.sanitizeSnapshot(snap)
		if t == nil {
			continue
		}
		known := tk.checkArrived(user.Name, t)
		// Where it would go is asked before its id: who may not put a task
		// there is told the same whether a task of that id is there or not.
		toGeneral, err := tk.placedToPut(user, t, func() (bool, error) { return tk.placeSnapshot(user, t, snap, lists) })
		if err != nil {
			return nil, err
		}
		// Nor one whose id has files in another space's folder: a stranger's
		// leftover, a dialog's not saved, which it would take up.
		if existing[strings.ToLower(t.ID)] || tk.TaskFolderElsewhere(t.ID, t.Owner) {
			continue
		}
		if toGeneral {
			generals[t.Owner] = true
		}
		// Its assignee as any write takes one: one of its list's members,
		// unless it comes back as Zonewiki had it (the undo of a delete).
		if !known && !t.Private() && tk.AssigneeGone(t) {
			t.Assignee = ""
		}
		existing[strings.ToLower(t.ID)] = true
		if !t.IsOpen() {
			closed = append(closed, t)
		} else {
			active = append(active, t)
		}
		restored = append(restored, t)
	}
	if err := tk.writeRestoredLocked(user, restored, active, closed, generals); err != nil {
		return nil, err
	}
	return restored, nil
}

// placedToPut: place puts the task t where it goes (placeSnapshot,
// placeImported: true for its place's general), then user is asked
// whether they may put a task there (MayPutAt); refused where either
// refuses.
func (tk *Tasks) placedToPut(user access.Asker, t *access.Task, place func() (general bool, err error)) (bool, error) {
	general, err := place()
	if err != nil {
		return false, err
	}
	return general, tk.MayPutAt(user, t.Owner)
}

// writeRestoredLocked: RestoreTasksOp's tasks written, the open and the
// closed with those restored among them, in one commit with the generals
// of the places they went to that weren't made yet (ensureGenerals);
// nothing where none was restored. Under TaskFiles' lock.
func (tk *Tasks) writeRestoredLocked(user access.Asker, restored, active, closed []*access.Task, generals map[access.Owner]bool) error {
	if len(restored) == 0 {
		return nil
	}
	also, err := tk.ensureGenerals(generals)
	if err != nil {
		return err
	}
	return tk.TaskFiles.WriteBothLocked(user, active, closed, commitwords.TasksRestored.Say(), also...)
}

// importMax: the most tasks one import takes.
const importMax = 10000

// importIDRE: an id an imported task may keep (a UUID, as Zonewiki makes them).
var importIDRE = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// ImportTasksOp adds an export's tasks for user. file is what the export
// wrote ({zone_tasks: 1, …, tasks}, or a bare list of tasks); list the list
// imported into (its ref), where the tasks go, and tag and newTags the
// params of that view, whose tags they get as a new task there would
// (NewTaskTags). Without list (All tasks, a tag's view) a task goes where
// its own list says, as an undo's does (placeSnapshot). A task exported
// private stays private wherever it is imported: into a shared list it
// goes to the user's Inbox instead; one with no private folder (an
// anonymous visitor) leaves it out. A task keeps its id, and one whose id
// is here already is skipped, so the same file imported twice adds
// nothing. also: more tags for them, the user's own for this import.
// Refused, nothing written, for one who may write no tasks, a file that
// isn't an export or holds a task that can't be read, a list user may not
// write, or a task file that can't be read. The added tasks are written in
// one commit, and noted as user's to delete again (noteBrought). What it
// did, as Imported says. Under the page lock (ph), as every one that makes
// a list does (a place's general here), so no task lands in a space while
// it ends.
func (tk *Tasks) ImportTasksOp(ph shared.PagesHeld, user access.Asker, file json.RawMessage, list, tag, newTags, also string) (Imported, error) {
	if err := tk.CheckHeld(ph, "ImportTasksOp"); err != nil {
		return Imported{}, err
	}
	if err := tk.MayWriteTasks(user); err != nil {
		return Imported{}, err
	}
	snaps, add, err := importAsked(file, tag, newTags, also)
	if err != nil {
		return Imported{}, err
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	to, err := tk.importTargetOf(user, list)
	if err != nil {
		return Imported{}, err
	}
	plan, err := tk.planImport(user, snaps, add, to)
	if err != nil {
		return Imported{}, err
	}
	ids := plan.got.IDs
	added := tasklogic.IDSet(ids)
	// The undo deletes them again (mayDeleteTask).
	tk.noteBrought(user.Name, tasklogic.SelectTasks(slices.Concat(plan.active, plan.closed), func(t *access.Task) bool { return added[t.ID] }))
	if len(ids) > 0 {
		also, err := tk.ensureGenerals(plan.generals)
		if err != nil {
			return Imported{}, err
		}
		if err := tk.TaskFiles.WriteBothLocked(user, plan.active, plan.closed, commitwords.TasksImported.Say(strconv.Itoa(len(ids))), also...); err != nil {
			return Imported{}, err
		}
	}
	return plan.got, nil
}

// Imported: what ImportTasksOp did. IDs, the added tasks', in the file's
// order, for the notice's Undo (batch-delete); Skipped, how many it left
// out because their id is here already; Elsewhere, how many because their
// id's files are in another space's folder, or may be
// (TaskFolderElsewhere): never which; Private, how many it left out
// because they were exported private and the importer has no private
// folder to keep them in (an anonymous visitor's import); Unassigned, how
// many lost their assignee.
type Imported struct {
	IDs                                     []string
	Skipped, Elsewhere, Private, Unassigned int
}

// ensureGenerals: the lists "general" of the places owners (the main
// space's, a space's) made where there is none, under the task files' lock,
// which the caller holds: where a restore's or an import's tasks whose list
// is gone go (placeSnapshot), each its space's owners' (EnsureGeneralLocked),
// not the one who brings them. The registries written.
func (tk *Tasks) ensureGenerals(owners map[access.Owner]bool) ([]string, error) {
	var paths []string
	for _, o := range slices.SortedFunc(maps.Keys(owners), access.Owner.Compare) {
		path, err := tk.EnsureGeneralLocked(o)
		if err != nil {
			return nil, err
		}
		paths = append(paths, path)
	}
	return tasksyntax.NonEmpty(paths), nil
}

// notExport: the refusal of a file that isn't one of tasks exported from
// Zonewiki, or holds a task that can't be read.
func notExport() error { return refusal.Refuse(msgTaskNotExport) }

// importAsked: what an import asks, before any lock: the tasks of its file
// (an export's, or a bare list), at most importMax, and the tags they get
// (newTags, else those of tag as a new task in that view gets them, and
// also, the user's own for this import).
func importAsked(file json.RawMessage, tag, newTags, also string) (snaps []json.RawMessage, add []string, err error) {
	snaps, ok := jsonobj.As[[]json.RawMessage](file)
	if !ok {
		export, isObj := jsonobj.As[jsonobj.Obj](file)
		if snaps, ok = jsonobj.As[[]json.RawMessage](export["tasks"]); !isObj || !ok {
			return nil, nil, notExport()
		}
	}
	if len(snaps) > importMax {
		return nil, nil, refusal.Refuse(msgTaskImportTooMany, importMax)
	}
	add = taskmodel.CleanTags(strings.Split(newTags, ","))
	if len(add) == 0 {
		add = tasksyntax.NewTaskTags(tasksyntax.ParseTasksParams("tag=" + strings.Join(strings.Fields(tag), "")))
	}
	// also: tags of the user's own for this import, to find its tasks by.
	add = taskmodel.CleanTags(append(add, strings.Split(also, ",")...))
	return snaps, add, nil
}

// importTarget: where an import's tasks go: into the list shown (list),
// into the Inbox (inbox), or, with neither, each where its own list says
// (lists: those the user sees).
type importTarget struct {
	list  *tasksyntax.ListInfo
	inbox bool
	lists map[string]tasksyntax.ListInfo
}

// importTargetOf: where the tasks of user's import into the list ref (""
// none) go, under the task files' lock, which the caller holds: refused
// when ref is no list user may write.
func (tk *Tasks) importTargetOf(user access.Asker, ref string) (importTarget, error) {
	to := importTarget{lists: tk.TaskLists(user)}
	to.inbox = tasksyntax.IsInbox(ref, to.lists)
	if to.inbox && tk.PrivateFolder(user) == "" {
		// The Inbox is a signed-in user's own: there is no shared one.
		return importTarget{}, refusal.Refuse(MsgTaskNoInbox)
	}
	if ref := tasksyntax.CleanList(ref); ref != "" && !to.inbox {
		l, ok := tasksyntax.ResolveList(ref, to.lists)
		if !ok || !tk.CanSeeList(user, l) {
			return importTarget{}, refusal.Refuse(shared.MsgNoList, ref)
		}
		if err := tk.MayWriteTasksAt(user, tk.OwnerPlace(l.Owner)); err != nil {
			return importTarget{}, err
		}
		to.list = &l
	}
	return to, nil
}

// taskImport: what an import will add, worked out under the task files'
// lock and not yet written (planImport): the open and closed tasks user
// writes, the imported ones among them; what the import does (Imported);
// and the places whose list general takes some (placeSnapshot), which the
// write makes where there is none.
type taskImport struct {
	got            Imported
	active, closed []*access.Task
	generals       map[access.Owner]bool
}

// planImport: the tasks of snaps as user's import adds them to, with the
// tags add, each placed as to says (placeImported), read under the task
// files' lock, which the caller holds until it is written. A task keeps its
// id unless it is no UUID; one whose id is here already is skipped, or whose
// id's files are in another space (importSkips), as is one exported
// private when user has no private folder. It writes no
// file; refused when a task can't be read.
func (tk *Tasks) planImport(user access.Asker, snaps []json.RawMessage, add []string, to importTarget) (*taskImport, error) {
	active, closed, existing, err := tk.readWithIDsLocked(user)
	if err != nil {
		return nil, err
	}
	plan := &taskImport{got: Imported{IDs: []string{}}, generals: map[access.Owner]bool{}}
	for _, s := range snaps {
		snap, _ := jsonobj.As[jsonobj.Obj](s)
		t, err := tk.importedTask(user, snap)
		if err != nil {
			return nil, err
		}
		if t == nil {
			plan.got.Private++
			continue
		}
		// Assigned to someone who can't be given tasks here (another
		// wiki's user): imported as no one's, and said so.
		who, _ := jsonobj.As[string](snap["assignee"])
		lost := taskmodel.CleanAssignee(who) != "" && t.Assignee == ""
		// An admin's import keeps the file's names and series (a wiki
		// moved, a backup put back); anyone else's only their own.
		known := tk.knownTask(t)
		if !tk.AdminWrites(user) {
			tk.checkArrived(user.Name, t)
		}
		// Where it would go is asked before its id: who may not put a task
		// there is told the same whether a task of that id is there or not.
		toGeneral, err := tk.placedToPut(user, t, func() (bool, error) { return tk.placeImported(user, t, snap, to) })
		if err != nil {
			return nil, err
		}
		if tk.importSkips(t, existing, &plan.got) {
			continue
		}
		existing[strings.ToLower(t.ID)] = true
		t.Tags = tasksyntax.Retag(t.Tags, add, nil)
		if toGeneral {
			plan.generals[t.Owner] = true
		}
		// Its assignee as any write takes one: one of its list's members,
		// unless it comes back as Zonewiki had it.
		if !known && !t.Private() && tk.AssigneeGone(t) {
			t.Assignee, lost = "", true
		}
		if lost {
			plan.got.Unassigned++
		}
		if t.IsOpen() {
			active = append(active, t)
		} else {
			closed = append(closed, t)
		}
		plan.got.IDs = append(plan.got.IDs, t.ID)
	}
	plan.active, plan.closed = active, closed
	return plan, nil
}

// importSkips: the import leaves t out, counted in got: its id is one of
// existing, or its id's files are another space's (TaskFolderElsewhere).
func (tk *Tasks) importSkips(t *access.Task, existing map[string]bool, got *Imported) bool {
	switch {
	case existing[strings.ToLower(t.ID)]:
		got.Skipped++
	case tk.TaskFolderElsewhere(t.ID, t.Owner):
		got.Elsewhere++
	default:
		return false
	}
	return true
}

// importedTask: the task an import makes of snap (sanitizeSnapshot), with
// a new id unless the file's is a UUID; nil when it was exported private
// and user has no private folder to keep it in (snapshotPrivate), which the
// import leaves out and counts. Refused when snap is no task.
func (tk *Tasks) importedTask(user access.Asker, snap jsonobj.Obj) (*access.Task, error) {
	t := tk.sanitizeSnapshot(snap)
	if t == nil {
		return nil, notExport()
	}
	if jsonobj.True(snap["private"]) && tk.PrivateFolder(user) == "" {
		return nil, nil
	}
	if id, _ := jsonobj.As[string](snap["id"]); !importIDRE.MatchString(id) {
		t.ID = tasklogic.UUID4()
	}
	return t, nil
}

// placeImported: the list and owner of the imported task t (snap, as the
// file has it) as to says. Into the Inbox: the importer's own (one with no
// private folder has none: importTargetOf refuses it). Into no list: where its own list
// says (placeSnapshot); true when that is its place's general. A task exported private
// stays private, wherever it is imported: into a shared list it goes to the
// importer's Inbox instead; one with no private folder is refused it
// (snapshotPrivate), never puts it in the shared list.
func (tk *Tasks) placeImported(user access.Asker, t *access.Task, snap jsonobj.Obj, to importTarget) (general bool, err error) {
	into := to.list
	private, err := tk.snapshotPrivate(user, snap)
	if err != nil {
		return false, err
	}
	switch {
	case to.inbox:
		// Into the Inbox: the importer's own, whatever the file says.
		t.List, t.Owner, t.Assignee = "", taskmodel.UserOwner(user.Name), ""
	case into == nil:
		return tk.placeSnapshot(user, t, snap, to.lists)
	case private && !into.Private():
		// A task exported private stays private, wherever it is
		// imported: in the importer's Inbox.
		t.List, t.Owner, t.Assignee = "", taskmodel.UserOwner(user.Name), ""
	default:
		t.List, t.Owner = into.Name, into.Owner
		if into.Private() {
			t.Assignee = "" // a private task has no assignee
		}
	}
	return false, nil
}
