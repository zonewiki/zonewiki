// What Zonewiki does with tasks beyond keeping them: a series' next occurrence,
// completing and reopening, history and comments, a rename followed in the
// tasks' links, and what pages need from tasks (links to pages, [[task:…]]
// references). A task is a *Task (package taskmodel); its files, their lock
// and their writes are package taskfiles' (TaskFiles, below).

package content

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// catchUpTasks: the task store's CatchUp. Of the task files paths, each
// that a task write left uncommitted, its commit failed (its writer,
// Writers), is committed on its own in its writer's name, Zonewiki's
// for its own (landTaskDrafts). Best effort: where the commit fails
// (logged), the write goes on as it did before there was a catch-up,
// its own commit taking the leftover in; not a way around anything,
// since that is all a write did before, and refusing would leave a file
// whose leftover a hook rejects written by nobody again, not even to
// fix it. Where the writers can't be read, though, the write is refused
// (pendingUnknown): it would land another's leftover in its own
// writer's name.
func (cn *Content) catchUpTasks(paths []string) error {
	byAuthor := map[string][]string{}
	drafts, err := cn.Writers()
	if err != nil {
		return pendingUnknown(err)
	}
	for _, path := range paths {
		rel, ok := cn.WikiRel(path)
		if author, noted := drafts[rel]; ok && noted {
			byAuthor[author] = append(byAuthor[author], path)
		}
	}
	cn.landTaskDrafts(byAuthor) // its errors logged: the write goes on (above)
	return nil
}

// landTaskDrafts: the task files of byAuthor (a writer, "" for Zonewiki
// itself -> their paths), each writer's committed on their own in their
// name, naming the tasks they hold otherwise than HEAD does, as a task
// write's commit would have. A file whose tasks can't be read is
// committed in its writer's name all the same, apart and without Task:
// lines (what changed isn't known, who wrote it is), never left for
// another writer's commit. Committed as they are, through the task
// store's Land (a Landing of Also, under the commit lock, the trailers
// its own). One writer's error stops no other's: each is
// logged and all are returned joined.
func (cn *Content) landTaskDrafts(byAuthor map[string][]string) error {
	var errs []error
	for _, author := range tasksyntax.SortedKeys(byAuthor) {
		var ids []string
		var read, unread []string
		for _, path := range byAuthor[author] {
			changed, err := cn.taskFileChangedIDs(path)
			if err != nil {
				oplog.Logf("the change of %s not in git yet is committed without the tasks it changed: %v", path, err)
				errs = append(errs, err)
				unread = append(unread, path)
				continue
			}
			read = append(read, path)
			ids = append(ids, changed...)
		}
		slices.Sort(ids)
		said := commitwords.TasksUncommittedSaved.Say()
		land := func(ids, paths []string) {
			var rels []string
			for _, path := range paths {
				if rel, ok := cn.WikiRel(path); ok {
					rels = append(rels, rel)
				}
			}
			if len(rels) == 0 {
				return
			}
			if _, err := cn.TaskFiles.Land(author, said, ids, storage.Landing{Also: rels}); err != nil { // logged by LandWrites
				errs = append(errs, err)
			}
		}
		land(slices.Compact(ids), read)
		land(nil, unread)
	}
	return errors.Join(errs...)
}

// taskFileAtHead: the task file rel as the newest version has it, ""
// where that has none (new since); ok false where the history couldn't
// say, or has no version yet (as git could show no HEAD).
func (cn *Content) taskFileAtHead(rel string) (text string, ok bool) {
	h := cn.HistoryStore()
	ctx := context.Background()
	head, err := h.Head(ctx)
	if err != nil || head == "" {
		return "", false
	}
	text, err = h.TextAt(ctx, head, rel)
	if errors.Is(err, storage.ErrNotExist) {
		return "", true
	}
	return text, err == nil
}

// taskFileNow: the task file rel's text as the task store holds it now,
// "" where it isn't there; ok false where the store couldn't say.
func (cn *Content) taskFileNow(rel string) (text string, ok bool) {
	f, err := cn.TaskFiles.Storage().Open(context.Background(), rel)
	if errors.Is(err, storage.ErrNotExist) {
		return "", true
	} else if err != nil {
		return "", false
	}
	defer f.Close()
	raw, err := io.ReadAll(f)
	return string(raw), err == nil
}

// taskFileChangedIDs: the ids of the tasks the task file path holds
// otherwise than HEAD has it, by the tasks' text (a task added, changed,
// moved or gone; all of a file new since HEAD), the file read through the
// task store (taskFileNow). An error where HEAD's text or the file's
// can't be read or parsed: what changed isn't known.
func (cn *Content) taskFileChangedIDs(path string) ([]string, error) {
	parse := func(text string, ok bool) (map[string]*access.Task, bool) {
		tasks := map[string]*access.Task{}
		if !ok || strings.TrimSpace(text) == "" {
			return tasks, ok
		}
		list, ok := taskmodel.Parse([]byte(text))
		for _, t := range list {
			tasks[t.ID] = t
		}
		return tasks, ok
	}
	rel, _ := cn.WikiRel(path)
	before, okBefore := parse(cn.taskFileAtHead(rel))
	after, okAfter := parse(cn.taskFileNow(rel))
	if !okBefore || !okAfter {
		return nil, fmt.Errorf("%s: its tasks in HEAD or in the store couldn't be read", rel)
	}
	var ids []string
	for id, t := range after {
		if b := before[id]; b == nil || !b.Same(t) {
			ids = append(ids, id)
		}
	}
	for id := range before {
		if after[id] == nil {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// ClosedYearsIn: the years with closed tasks in scope (a list, or ""
// for all) that user sees, newest first; this year always.
func (cn *Content) ClosedYearsIn(user access.Asker, scope string) []string {
	lists := cn.TaskLists(user)
	return cn.TaskFiles.ClosedYears(user, cn.ScopeFilter(user, scope, lists))
}

// TasksWord: the word of the tasks user's views of scopes hold
// (TaskFiles.Word): another one after a write to a list one of them shows,
// to the user's Inbox, or to a registry they read; not after a write to a
// list none of them shows, nor to another user's own tasks. A scope that
// is every task ("": All tasks, a tag's view), My tasks or several lists
// takes every list the user sees; no scope at all is every task.
func (cn *Content) TasksWord(user access.Asker, scopes ...string) string {
	every := []taskfiles.Place{}
	for _, o := range cn.TaskFiles.Owners(user) {
		every = append(every, taskfiles.Place{Owner: o, Every: true})
	}
	lists := cn.TaskLists(user)
	var places []taskfiles.Place
	for _, scope := range scopes {
		l, ok := tasksyntax.ResolveList(scope, lists)
		switch {
		case ok:
			places = append(places, taskfiles.Place{Owner: l.Owner, List: l.Name})
		case scope != "" && tasksyntax.IsInbox(scope, lists):
			places = append(places, taskfiles.Place{Owner: cn.InboxOwner(user)})
		default:
			return cn.TaskFiles.Word(user, every)
		}
	}
	if len(places) == 0 {
		return cn.TaskFiles.Word(user, every)
	}
	// The registries the user reads, whatever the lists: a list made, a pin.
	for _, o := range cn.TaskFiles.Owners(user) {
		places = append(places, taskfiles.Place{Owner: o})
	}
	return cn.TaskFiles.Word(user, places)
}

// PlaceSnapshot: where a task from a snapshot (an undo's, an export's)
// goes for user: the list its address names ("list", ListRef; a plain name
// with "space" is that space's, as a snapshot from before addresses wrote
// it, and with "private" the user's own), when user sees that list and it
// is as private as the snapshot says it was. A private task whose list is
// gone (or that was in none) goes to user's Inbox. A shared one whose list
// is gone goes to the list "general" of its place, or to its
// list whose name looks the same (tasksyntax.ListLike; general: it
// has to be there, EnsureGeneralLocked), since a shared task is always in a
// list: the space the snapshot names, else the main space; there the caller
// asks whether user may put it (MayPutAt), and refuses it where not, as for
// a list it names, so it never goes to another place. So a snapshot never makes a shared task private,
// nor a private one shared. A private task has no assignee.
func (cn *Content) PlaceSnapshot(user access.Asker, t *access.Task, snap jsonobj.Obj, lists map[string]tasksyntax.ListInfo) (general bool) {
	private := jsonobj.True(snap["private"]) && cn.PrivateFolder(user) != ""
	ref, _ := jsonobj.As[string](snap["list"])
	space, _ := jsonobj.As[string](snap["space"])
	home, own := taskmodel.SharedOwner, cn.InboxOwner(user)
	switch {
	case private:
		home = own
	case space != "" && space != place.MainSpaceFile:
		home = taskmodel.SpaceOwner(space)
	}
	owner, name, named := tasksyntax.AddressedList(ref, home, own)
	place := home
	if named && !owner.Personal() {
		place = owner
	}
	if place.Personal() {
		place = taskmodel.SharedOwner
	}
	t.List, t.Owner = "", taskmodel.SharedOwner
	l, found := lists[tasksyntax.ListRef(owner, name)]
	found = found && named && l.Owner == owner && l.Private() == private
	switch {
	case found:
		t.List, t.Owner = l.Name, l.Owner
	case private:
		t.Owner = taskmodel.UserOwner(user.Name)
	default:
		t.List, t.Owner, general = tasklogic.GeneralNameIn(place, lists), place, true
	}
	if t.Private() {
		t.Assignee = ""
	}
	return general
}

// NewsFor: what a shared task has for user that they haven't seen (Updates
// in docs/spec/tasks.md): its mark on their cards, and what the Tasks links
// count (TaskCounts.New). From the task and from when user last looked at
// it (taskseen.go). User has to do with a task they are assigned, that they
// made or that they follow (Task.Followers: who follows is told what who
// made it is told); a mention reaches them whatever the task. What counts is someone else's and
// after the last thing user did on the task (anything of theirs in its
// history, or their look at it, "seen", which is noted when they open the
// task: MarkSeen; or a comment of theirs):
//   - it was given to them: the last "assigned" entry, or "created" for a
//     task made with their name on it, while it is open;
//   - a comment;
//   - a mention of them ("mentioned", logged with the comment or the
//     description that names them);
//   - it was closed, or reopened;
//   - its due date was set, moved or taken away ("due"), or its
//     description changed ("described"); not when it came with giving the
//     task to them (one write, one minute): that is the task given, and
//     after it given stays the news (headline);
//   - for its assignee: its start date was set, moved or taken away
//     ("start"), by someone else (their Today moves), folded and kept
//     below "given" as the due date is;
//   - for who made it or follows it: it was given to someone else.
//
// Who follows the task's list (listfollow.go) is told what who follows the
// task is told, and that someone else added it to the list ("added"), of
// what came after they began to follow it (ListSince), unless they
// unfollowed the task.
//
// Not a tag, the title or the order, nor the start date to anyone but the
// assignee. No time takes news away: a
// task given a week ago and not looked at is the one that needs the mark.
// The latest of them is the news. History entries are in order, comments
// are, and between the two the minute decides: within one minute a comment
// of the user's own, or their look at the task ("seen"), counts as the
// later one. A look says which comment was the last one then (its "to": a
// comment's id, tasklogic.NoComment for none; taskseen.go), and every comment after
// that one is news, whatever the minute: one written a moment after the
// look is not lost. A look whose comment is gone goes by the minute. The
// browser has the same rule
// (TasksCore.newsFor; go/testdata/news_cases.json runs through both).
func (cn *Content) NewsFor(t *access.Task, user access.Asker) tasklogic.News {
	all := cn.NewsAll(t, user)
	if len(all) == 0 {
		return tasklogic.News{}
	}
	return tasklogic.Headline(all)
}

// NewsAll: everything a shared task has for user that they haven't seen,
// the oldest first: NewsFor's rule, which keeps the last of them. What
// Updates says on a card and search_tasks of a task: all that happened
// since the user last looked (newsText). The browser has the same
// (TasksCore.newsAll; the shared cases).
func (cn *Content) NewsAll(t *access.Task, user access.Asker) []tasklogic.News {
	if user.Name == "" || t.Private() {
		return nil
	}
	// Who they are to it as TaskAsTold says, asked of them alone (toldRoles);
	// with who looked at it (taskseen.go): a look is the user's, not the
	// task's; and so is following its list (listfollow.go).
	has, made := cn.toldRoles(t, user.Name)
	return tasklogic.NewsAllAs(t, cn.historyWithSeen(t), user, cn.ListSince(t, user.Name), has, made)
}

// UpdatesFor: the tasks with news for user (NewsFor): of the open tasks
// they see, whatever list they are in, and of the closed ones of this month
// and the last (a task they gave away that was done). What the Tasks links
// count, and what Updates shows (/tasks?updates=1).
func (cn *Content) UpdatesFor(user access.Asker, open, recentClosed []*access.Task) []*access.Task {
	if !cn.hasUpdates(user) {
		return nil
	}
	var out []*access.Task
	for _, t := range slices.Concat(open, recentClosed) {
		if cn.NewsFor(t, user).Kind != "" {
			out = append(out, t)
		}
	}
	return out
}

// RecentUpdates: the closed tasks of this month and the last that have news
// for user (TaskFiles.RecentClosed copies those alone).
func (cn *Content) RecentUpdates(user access.Asker) []*access.Task {
	if !cn.hasUpdates(user) {
		return nil
	}
	return cn.TaskFiles.RecentClosed(user, func(t *access.Task) bool { return cn.NewsFor(t, user).Kind != "" })
}

// scopedTasks: those of tasks that a view of any of scopes shows user
// (ScopeFilter); every task when one of them is "" (every task).
func (cn *Content) scopedTasks(user access.Asker, tasks []*access.Task, lists map[string]tasksyntax.ListInfo, scopes ...string) []*access.Task {
	if slices.Contains(scopes, "") {
		return tasks
	}
	in := make([]func(*access.Task) bool, len(scopes))
	for i, s := range scopes {
		in[i] = cn.ScopeFilter(user, s, lists)
	}
	out := []*access.Task{}
	for _, t := range tasks {
		if slices.ContainsFunc(in, func(f func(*access.Task) bool) bool { return f(t) }) {
			out = append(out, t)
		}
	}
	return out
}

// ViewTasks: the tasks the views of scopes hold for user (scopedTasks of
// the open ones), and with Updates among them the closed tasks with news
// (recentClosed: asked for only then).
func (cn *Content) ViewTasks(user access.Asker, open []*access.Task, lists map[string]tasksyntax.ListInfo, recentClosed func() []*access.Task, scopes ...string) []*access.Task {
	tasks := cn.scopedTasks(user, open, lists, scopes...)
	if !slices.Contains(scopes, tasksyntax.UpdatesScope) || !cn.hasUpdates(user) {
		return tasks
	}
	return append(slices.Clone(tasks), recentClosed()...)
}

// mentionsOf: the users a comment or a description names with @name, each
// once, in the text's order: users who can be given tasks, not in code.
func (cn *Content) mentionsOf(text string) []string {
	return MentionedNames(text, cn.Settings().Assignable)
}

// MentionedNames: the users text names with @name, each once, in the text's
// order: those ok says yes to, not in code, not the @ of a mail address
// (tasklogic.MentionRE).
func MentionedNames(text string, ok func(name string) bool) []string {
	if !strings.Contains(text, "@") {
		return nil
	}
	masked, _ := mdtext.MaskCode(text)
	var out []string
	for _, m := range tasklogic.MentionRE.FindAllStringSubmatch(strings.ToLower(masked), -1) {
		if name := m[1]; !slices.Contains(out, name) && ok(name) {
			out = append(out, name)
		}
	}
	return out
}

// logMentions logs "mentioned" for each user text names that before didn't
// (a comment: before is ""; a description: what it was), by user, on a
// shared task: it is news to them (NewsFor), and whoever turned it on is
// mailed (TellMentioned). Not for naming oneself. Returns who was named.
func (cn *Content) logMentions(t *access.Task, user access.Asker, before, text string) []string {
	if t.Owner.Personal() || user.Name == "" {
		return nil
	}
	had := cn.mentionsOf(before)
	var named []string
	for _, name := range cn.mentionsOf(text) {
		// (In a group's list, a name of someone not in the group is text:
		// they don't see the task.)
		if name != user.Name && !slices.Contains(had, name) && cn.Sees(cn.OwnerPlace(t.Owner), access.AsUser(name)) {
			cn.LogEvent(t, user.Name, "mentioned", "", name)
			named = append(named, name)
		}
	}
	return named
}

// Timestamp is the current time as tasks store it (created_at, closed_at).
func (cn *Content) Timestamp() string { return cn.Now().Format("2006-01-02T15:04:05") }

// newTask: a new task, created now, every other field at its default.
func (cn *Content) newTask() *access.Task {
	return &access.Task{ID: tasklogic.UUID4(), CreatedAt: cn.Timestamp(), Tags: []string{}, History: []HistoryEntry{}, Comments: []Comment{}}
}

// ---- recurrence ----

// spawnRecurring: the next instance of a recurring task, or nil (none, or
// the one spawned before is still open in active: reopening kept it).
//
// The series runs on the task's due date, else its start date;
// recurrence.from "completion" steps from today instead. With both dates
// the start keeps its gap to the due date; a start that would be before
// today is today, and the series then remembers the gap (recurrence.lead).
// skip catches up past today: a backlog of missed occurrences collapses
// into the next one after today.
func (cn *Content) spawnRecurring(user access.Asker, task *access.Task, active []*access.Task, skip bool) *access.Task {
	rec := task.Recurrence
	if rec == nil {
		return nil
	}
	for _, t := range active {
		if t.SpawnedFrom != "" && t.SpawnedFrom == task.ID && t.IsOpen() {
			return nil
		}
	}
	day0 := cn.Today()
	due, hasDue := cn.parseTaskDate(task.DueDate)
	start, hasStart := cn.parseTaskDate(task.StartDate)
	primary, hasPrimary := due, hasDue
	if !hasDue {
		primary, hasPrimary = start, hasStart
	}
	anchored := hasPrimary && rec.From != "completion"
	base := day0
	if anchored {
		base = primary
	}
	next, nextRec := taskmodel.NextOccurrence(rec, base, anchored, day0, skip)
	nextRec.Lead = nil
	var newDue, newStart string
	switch {
	case hasDue:
		newDue = tasksyntax.IsoDay(next)
		if hasStart {
			lead := tasklogic.DaysBetween(start, due)
			if rec.Lead != nil {
				lead = *rec.Lead
			}
			ns := next.AddDate(0, 0, -lead)
			if ns.Before(day0) {
				ns = day0
				nextRec.Lead = &lead
			}
			newStart = tasksyntax.IsoDay(ns)
		}
	case hasStart:
		newStart = tasksyntax.IsoDay(next)
	default:
		// No date at all: the series gets a due date (API-created only).
		newDue = tasksyntax.IsoDay(next)
	}
	spawned := cn.newTask()
	spawned.Title, spawned.Description = task.Title, task.Description
	spawned.Tags = append([]string{}, task.Tags...)
	spawned.DueDate, spawned.StartDate = newDue, newStart
	spawned.SortOrder, spawned.Importance = task.SortOrder, task.Importance
	spawned.Recurrence, spawned.SpawnedFrom = nextRec, task.ID
	spawned.Owner, spawned.List = task.Owner, task.List // a series stays in its list (a private one private)
	spawned.Assignee = task.Assignee
	spawned.CreatedBy = task.CreatedBy               // the series' maker
	spawned.Followers = slices.Clone(task.Followers) // who follows the series follows on
	// The next occurrence carries the series' history on (it is capped:
	// tasklogic.CapHistory), so the series reads as one log. Not its comments: they
	// have no cap, and each occurrence would be a copy more of all of them (a
	// daily task with ten comments: ten more a day, for good).
	// They stay on the occurrence they were written on, which this one names
	// (spawned_from; its dialog links to it).
	spawned.History = append([]HistoryEntry{}, task.History...)
	spawned.Comments = nil
	when := newDue
	if when == "" {
		when = newStart
	}
	cn.LogEvent(spawned, user.Name, "repeat", "", when)
	return spawned
}

// parseTaskDate reads a YYYY-MM-DD field.
func (cn *Content) parseTaskDate(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	return cn.parseDay(s)
}

// ---- history ----

// LogEvent adds an event to a task's history, by user ("" no one:
// Zonewiki); from and to are the days a dated event moved between, or the
// users an assignment went from and to ("" none).
func (cn *Content) LogEvent(t *access.Task, user, event, from, to string) {
	entry := HistoryEntry{At: cn.Now().Format("2006-01-02T15:04"), Event: event, By: user}
	if taskmodel.DatedEvents[event] || taskmodel.NamedEvents[event] {
		entry.From, entry.To = from, to
	}
	t.History = tasklogic.CapHistory(append(append([]HistoryEntry{}, t.History...), entry))
}

// ---- comments ----

// KeepDone completes a keep task: never archived, it returns to Open
// without start or due date (it leaves Focus), the day kept in last_done.
func (cn *Content) KeepDone(user access.Asker, t *access.Task) {
	cn.LogEvent(t, user.Name, "done", "", "")
	t.LastDone = tasksyntax.IsoDay(cn.Today())
	t.StartDate, t.DueDate = "", ""
}

// CompleteTask stamps a task done (by user, at at; "" now); returns
// the spawned recurring instance, if any.
func (cn *Content) CompleteTask(user access.Asker, t *access.Task, at string, active []*access.Task) *access.Task {
	if at == "" {
		at = cn.Timestamp()
	}
	t.ClosedAt, t.WontDo = at, false
	cn.LogEvent(t, user.Name, "done", "", "")
	return cn.spawnRecurring(user, t, active, false)
}

// UncompleteTask clears the completion and returns active without the
// open instance spawned when it was closed, unless that was changed
// since (tasklogic.UntouchedSpawn); protect ids are never removed.
func (cn *Content) UncompleteTask(user access.Asker, t *access.Task, active []*access.Task, protect map[string]bool) []*access.Task {
	if t.Recurrence != nil {
		kept := active[:0:0]
		for _, a := range active {
			if a.SpawnedFrom != "" && a.SpawnedFrom == t.ID && a.IsOpen() && tasklogic.UntouchedSpawn(a, t) && !protect[a.ID] {
				continue
			}
			kept = append(kept, a)
		}
		active = kept
	}
	t.ClosedAt, t.WontDo = "", false
	cn.LogEvent(t, user.Name, "reopened", "", "")
	return active
}

// taskFilesRewritten: the task files rewrite changes the text of (given
// the files' owner): every owner's, a removed private space's too
// (closedPrivateOwners), none written: what a move or an append writes of
// the tasks, known before it writes (writtenBy, for othersFirst). One
// that can't be read, or a folder that can't be listed, is left out
// here: the landings that write them tell it (landTheirs, moverTasks),
// never read as no tasks there.
func (cn *Content) taskFilesRewritten(rewrite func(owner access.Owner, text string) string) []string {
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	var changed []string
	all, _ := cn.everyTaskFile()
	for _, f := range all {
		tasks, err := cn.TaskFiles.ReadStrict(f.Path)
		if err != nil {
			continue
		}
		rewrites := func(t *access.Task) bool {
			return slices.ContainsFunc([]string{t.Title, t.Description}, func(s string) bool { return s != "" && rewrite(f.Owner, s) != s })
		}
		if slices.ContainsFunc(tasks, rewrites) {
			changed = append(changed, f.Path)
		}
	}
	return changed
}

// everyTaskFile: the task files of every owner, a removed private
// space's too (closedPrivateOwners), for the links a page's move or a
// note's append re-points in every task (taskFilesRewritten, landTheirs), and an
// error where a folder couldn't be listed (its files left out).
func (cn *Content) everyTaskFile() ([]taskfiles.File, error) {
	every := cn.TaskFiles.EveryOwner()
	return cn.TaskFiles.Files(append(every, cn.closedPrivateOwners(every)...))
}

// closedPrivateOwners: the private spaces of the users whose task folder
// is there though every (EveryOwner) leaves them out, their file gone
// (removed) or unreadable: their lists are closed, kept as they were for
// Only me of the name to bring back (A private space removed in
// docs/spec/spaces.md), as an ended space's are, which every holds. Only
// a folder the store holds a task folder in: one it can't list all of
// (a link on the way) gives none, logged; a user's folder it can't list
// all folders of is looked through for task folders instead
// (taskFolderParents), so one folder that can't be read hides only its own.
func (cn *Content) closedPrivateOwners(every []access.Owner) []access.Owner {
	var out []access.Owner
	ctx, pages := context.Background(), cn.PageStore()
	for _, u := range tasksyntax.SortedKeys(cn.Settings().Users) {
		folders, err := pages.Folders(ctx, place.UserFolder(u))
		if err != nil {
			oplog.Logf("the folders of %s can't all be listed: its closed task lists are looked for one by one: %v", place.UserFolder(u), err)
			folders = cn.taskFolderParents(place.UserFolder(u))
		}
		slices.Sort(folders)
		for _, f := range folders {
			o, ok := place.FolderOwner(f)
			if !ok || slices.Contains(every, o) {
				continue
			}
			held := false
			err := cn.FileStore().Entries(ctx, storage.Under(f+"/"+taskfiles.DirName), func(storage.Entry) bool {
				held = true
				return false
			})
			if err != nil {
				oplog.Logf("the task folder of %s can't all be listed: its closed lists are left out: %v", f, err)
			}
			if held && err == nil {
				out = append(out, o)
			}
		}
	}
	return out
}

// taskFolderParents: the folders directly in the folder under that hold
// a task folder, as the store lists their files: what it skipped (a
// folder it can't read) is logged and left out, the rest kept; any other
// error gives none, logged.
func (cn *Content) taskFolderParents(under string) []string {
	var out []string
	err := cn.FileStore().Entries(context.Background(), storage.Under(under), func(e storage.Entry) bool {
		name, rest, _ := strings.Cut(strings.TrimPrefix(e.Rel, under+"/"), "/")
		if f := under + "/" + name; strings.HasPrefix(rest, taskfiles.DirName+"/") && !slices.Contains(out, f) {
			out = append(out, f)
		}
		return true
	})
	switch {
	case err != nil && storage.OnlySkipped(err):
		oplog.Logf("in %s, folders that can't be read are left out of the closed task lists: %v", under, err)
	case err != nil:
		oplog.Logf("the closed task lists in %s can't be looked for: %v", under, err)
		return nil
	}
	return out
}

// taskRecords: the tasks user sees as their records (TaskRecords: the task
// without its description, comments and history), the open ones and the
// closed ones. Only to read: they are kept and shared. What needs a task
// by its id asks here, so no closed task of the wiki's years is read and
// copied to show a chip.
func (cn *Content) taskRecords(user access.Asker) (open, done []*TaskRecord) {
	return cn.taskRecordsWhere(func(t *access.Task) bool { return cn.CanSeeTask(user, t) })
}

// taskRecordsWhere: taskRecords of the tasks sees takes.
func (cn *Content) taskRecordsWhere(sees func(*access.Task) bool) (open, done []*TaskRecord) {
	for _, d := range cn.TaskRecords() {
		switch {
		case !sees(d.Task):
		case d.Task.IsOpen():
			open = append(open, d)
		default:
			done = append(done, d)
		}
	}
	return open, done
}

// ResolveTaskRefs maps each reference (an id prefix, lowercased) to its
// task among those user sees, nil when none has it (another user's private
// task is as none). An open task wins over a closed one; a closed
// recurring task stands for its series: the reference follows
// spawned_from to the occurrence current now. The tasks are records
// (taskRecords): what a chip, a link or a line of facts shows, to read only.
func (cn *Content) ResolveTaskRefs(user access.Asker, refs []string) map[string]*access.Task {
	return cn.resolveTaskRefsWhere(func(t *access.Task) bool { return cn.CanSeeTask(user, t) }, refs)
}

// TasksEveryReaderSees: the tasks refs name (ResolveTaskRefs: an id or its
// start, a done task by the one it spawned) that every reader of what is
// kept at p sees, asked as EveryReaderAsk says: a personal place's as its
// user given no space but that one; the main space's and the guide's the
// main space's tasks, where every reader of p is in it; anywhere else none.
func (cn *Content) TasksEveryReaderSees(p place.Place, refs []string) map[string]*access.Task {
	as, main := cn.EveryReaderAsk(p)
	if as.Name != "" {
		return cn.ResolveTaskRefs(as, refs)
	}
	everyone := place.Everyone()
	return cn.resolveTaskRefsWhere(func(t *access.Task) bool { return main && cn.OwnerPlace(t.Owner) == everyone }, refs)
}

// resolveTaskRefsWhere: ResolveTaskRefs among the tasks sees takes.
func (cn *Content) resolveTaskRefsWhere(sees func(*access.Task) bool, refs []string) map[string]*access.Task {
	out := map[string]*access.Task{}
	if len(refs) == 0 {
		return out
	}
	active, done := cn.taskRecordsWhere(sees)
	successor := map[string]*access.Task{}
	for _, d := range slices.Concat(active, done) {
		if d.Task.SpawnedFrom != "" {
			successor[d.Task.SpawnedFrom] = d.Task
		}
	}
	for _, ref := range refs {
		ref = strings.ToLower(ref)
		var task *access.Task
		for _, list := range [][]*TaskRecord{active, done} {
			for _, d := range list {
				if strings.HasPrefix(strings.ToLower(d.Task.ID), ref) {
					task = d.Task
					break
				}
			}
			if task != nil {
				break
			}
		}
		seen := map[string]bool{}
		for task != nil && !task.IsOpen() && successor[task.ID] != nil && !seen[task.ID] {
			seen[task.ID] = true
			task = successor[task.ID]
		}
		out[ref] = task
	}
	return out
}

// tasksOfIDs: of the tasks ids, those user sees, by id, as their records
// keep them (TaskRecords: to read only, without a task file read
// for them), and the ids no task has any more (deleted for good). A task
// someone else sees is in neither: it is not to be named, nor counted.
func (cn *Content) tasksOfIDs(user access.Asker, ids map[string]bool) (seen map[string]*access.Task, gone map[string]bool) {
	seen, gone = map[string]*access.Task{}, map[string]bool{}
	if len(ids) == 0 {
		return seen, gone
	}
	found := map[string]bool{}
	for _, d := range cn.TaskRecords() {
		id := d.Task.ID
		if !ids[id] {
			continue
		}
		found[id] = true
		if cn.CanSeeTask(user, d.Task) && (seen[id] == nil || d.Task.IsOpen()) {
			seen[id] = d.Task
		}
	}
	for id := range ids {
		if !found[id] {
			gone[id] = true
		}
	}
	return seen, gone
}

// FindTasks: every task user sees whose id starts with prefix (lowercase);
// only the one with exactly that id when there is one. Each whole, read
// from its file.
func (cn *Content) FindTasks(user access.Asker, prefix string) []*access.Task {
	var found, exact []*access.Task
	open, done := cn.taskRecords(user)
	for _, d := range slices.Concat(open, done) {
		id := strings.ToLower(d.Task.ID)
		if strings.HasPrefix(id, prefix) {
			t := d.WholeTask()
			found = append(found, t)
			if id == prefix {
				exact = append(exact, t)
			}
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return found
}

// LastActivity: the day a task last changed as far as it records.
func LastActivity(t *access.Task) string {
	stamps := []string{t.ClosedAt, t.CreatedAt}
	for _, e := range t.History {
		stamps = append(stamps, e.At)
	}
	for _, c := range t.Comments {
		stamps = append(stamps, c.At)
	}
	best := ""
	for _, s := range stamps {
		if ymdPrefixRE.MatchString(s) {
			if d := mdtext.RunePrefix(s, 10); d > best {
				best = d
			}
		}
	}
	return best
}

var ymdPrefixRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)

// SanitizeSnapshot rebuilds a task from an untrusted snapshot (undo after
// delete), known fields only; nil without a usable title. A bad optional
// value falls back to its default.
func (cn *Content) SanitizeSnapshot(snap jsonobj.Obj) *access.Task {
	title, _ := jsonobj.As[string](snap["title"])
	if title = strings.TrimSpace(title); title == "" {
		return nil
	}
	t := cn.newTask()
	t.Title = title
	t.Description, _ = jsonobj.As[string](snap["description"])
	t.Tags = taskmodel.CleanTags(jsonobj.TextList(snap["tags"]))
	// An assignee only as a write would take it: a snapshot is whatever
	// its sender made it, and an export may come from another wiki.
	if s, ok := jsonobj.As[string](snap["assignee"]); ok && cn.Settings().Assignable(taskmodel.CleanAssignee(s)) {
		t.Assignee = taskmodel.CleanAssignee(s)
	}
	// Dates as a write keeps them (tasklogic.CleanDay): one of one digit, as the API
	// kept them before 2026-11-20, comes in padded.
	for f, field := range map[string]*string{"due_date": &t.DueDate, "start_date": &t.StartDate, "last_done": &t.LastDone} {
		if s, ok := jsonobj.As[string](snap[f]); ok {
			if day, ok := tasklogic.CleanDay(s); ok {
				*field = day
			}
		}
	}
	// Ids and times only as Zonewiki writes them: the browser builds the cards
	// from them, and a snapshot is whatever its sender made it. An id of
	// another shape gets a new one (newTask's), a time that is none is now.
	for f, field := range map[string]*string{"id": &t.ID, "spawned_from": &t.SpawnedFrom} {
		if s, ok := jsonobj.As[string](snap[f]); ok && tasklogic.SnapshotIDRE.MatchString(s) {
			*field = s
		}
	}
	if s, ok := jsonobj.As[string](snap["created_at"]); ok && tasklogic.SnapshotTimeRE.MatchString(s) {
		t.CreatedAt = s
	}
	// Who made it as the snapshot says, believed only where it comes back
	// as Zonewiki had it, else the sender's (CheckArrived); an admin's
	// import keeps it.
	if s, ok := jsonobj.As[string](snap["created_by"]); ok {
		t.CreatedBy = taskmodel.CleanAssignee(s)
	}
	if s, ok := jsonobj.As[string](snap["closed_at"]); ok && s != "" {
		if t.ClosedAt = s; !tasklogic.SnapshotTimeRE.MatchString(s) {
			t.ClosedAt = cn.Timestamp()
		}
	}
	if f, ok := jsonobj.As[float64](snap["sort_order"]); ok {
		t.SortOrder = &f
	}
	t.WontDo, t.Keep = jsonobj.True(snap["wont_do"]), jsonobj.True(snap["keep"])
	importance, _ := jsonobj.As[string](snap["importance"])
	t.Importance = taskmodel.CleanImportance(importance)
	t.History = sentHistory(tasklogic.CleanHistory(snap["history"]), nil)
	t.Comments = tasklogic.CleanComments(snap["comments"])
	if !t.Keep {
		t.Recurrence = taskmodel.CleanRecurrence(snap["recurrence"])
	}
	return t
}
