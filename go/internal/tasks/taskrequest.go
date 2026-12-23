// What a request (Req) looks up once of the tasks for its user: the task
// lists and the pinned ones, the open and the recently closed tasks, the
// counts kept, whether it has Updates and an Inbox, where a list's view
// is. Each keeps its answer in the request's fields (Lists, Pinned, Open,
// Recent, Stamp).

package tasks

import (
	"maps"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"
)

// RecentClosedFor: the closed tasks of this month and the last that have news
// for the request's user (RecentUpdates), read once a request.
func (tk *Tasks) RecentClosedFor(rq *shared.Req) []*access.Task {
	if rq == nil {
		return nil
	}
	if !rq.RecentRead {
		rq.Recent, rq.RecentRead = tk.RecentUpdates(rq.User), true
	}
	return rq.Recent
}

// OpenTasksFor: the open tasks the request's user sees, read once per request
// (rq nil: read now, shared ones only): the Tasks links' counts, the task
// places and a page's linked tasks all go by them, and reading them is
// reading and parsing the task files whole.
func (tk *Tasks) OpenTasksFor(rq *shared.Req) []*access.Task {
	if rq == nil {
		return tk.TaskFiles.Open(access.Asker{})
	}
	if !rq.OpenRead {
		rq.Open, rq.OpenRead = tk.TaskFiles.Open(rq.User), true
	}
	return rq.Open
}

// TaskListsFor: TaskLists for the user asking, once per request.
func (tk *Tasks) TaskListsFor(rq *shared.Req) map[string]tasksyntax.ListInfo {
	if rq == nil {
		return tk.TaskLists(access.Asker{})
	}
	if rq.Lists == nil {
		rq.Lists = tk.TaskLists(rq.User)
	}
	return rq.Lists
}

// NamedListsFor: TaskListsFor without those sharing mode hides
// (Req.ListHidden): the lists that may be named beside their tasks, a
// task's list among which (tasksyntax.TaskListRef) is "" for a hidden one.
func (tk *Tasks) NamedListsFor(rq *shared.Req) map[string]tasksyntax.ListInfo {
	lists := maps.Clone(tk.TaskListsFor(rq))
	maps.DeleteFunc(lists, func(_ string, l tasksyntax.ListInfo) bool { return rq.ListHidden(l) })
	return lists
}

// PinnedListsFor: the user's pinned lists (PinnedLists), once per request.
func (tk *Tasks) PinnedListsFor(rq *shared.Req) []tasksyntax.ListInfo {
	if rq == nil {
		return tk.PinnedLists(access.Asker{}, tk.TaskLists(access.Asker{}))
	}
	if !rq.PinnedDone {
		rq.Pinned, rq.PinnedDone = tk.PinnedLists(rq.User, tk.TaskListsFor(rq)), true
	}
	return rq.Pinned
}

// KeptCountsFor: the counts of the place key for the request's user, counted
// by count when what was kept is no longer true. Kept only for a request let
// in under the settings in effect: what one running across a change read
// before it (OpenTasksFor, TaskListsFor) would be kept as true under the
// new ones, for the user's next requests.
func (tk *Tasks) KeptCountsFor(rq *shared.Req, key string, count func() tasklogic.TaskCounts) tasklogic.TaskCounts {
	user, set := rq.Who(), tk.Settings()
	if user.Since != nil && user.Since != any(set) {
		return count()
	}
	// The stamp before the count: a write between the two gives counts kept
	// under a stamp that is no longer the files', which are then counted anew.
	stamp, day := tk.tasksStampFor(rq)+store.Itoa(int(tk.seenVersion(user.Name))), tasksyntax.IsoDay(tk.Today())
	tk.CountsKept.Lock()
	kept := tk.CountsKept.Of[user.Name]
	if kept == nil || kept.Stamp != stamp || kept.Day != day || kept.Set != set {
		kept = &tasklogic.UserCounts{Stamp: stamp, Day: day, Set: set, Counts: map[string]tasklogic.TaskCounts{}}
		tk.CountsKept.Of[user.Name] = kept
	}
	c, ok := kept.Counts[key]
	tk.CountsKept.Unlock()
	if ok {
		return c
	}
	c = count()
	tk.CountsKept.Lock()
	kept.Counts[key] = c
	tk.CountsKept.Unlock()
	return c
}

// tasksStampFor: TaskFiles.Stamp of the request's user, looked up once a
// request.
func (tk *Tasks) tasksStampFor(rq *shared.Req) string {
	if rq == nil {
		return tk.TaskFiles.Stamp(access.Asker{})
	}
	if rq.Stamp == "" {
		rq.Stamp = tk.TaskFiles.Stamp(rq.User) + "."
	}
	return rq.Stamp
}

// HasUpdatesFor: the request's user has Updates to show (hasUpdates): not in
// sharing mode, where what others wrote to them isn't shown.
func (tk *Tasks) HasUpdatesFor(rq *shared.Req) bool {
	return tk.hasUpdates(rq.Who()) && !(rq != nil && rq.Sharing)
}

// HasInboxFor: the user has an Inbox to show: who may write tasks (a viewer
// makes none), and not in sharing mode, where what is private isn't shown;
// a visitor none, an asker of no name the shared one.
func (tk *Tasks) HasInboxFor(rq *shared.Req) bool {
	user := rq.Who()
	if user.Name == store.Visitor {
		return false
	}
	if tk.InboxOwner(user).Shared() {
		return true
	}
	return tk.MayWriteTasksAt(user, tk.OwnerPlace(tk.InboxOwner(user))) == nil && !(rq != nil && rq.Sharing)
}

// PlaceHrefFor: where a view of the list switcher is, if the user sees it now
// ("" if not: a list deleted or no longer theirs to see, one left out in
// sharing mode, the Inbox where they have none, My tasks where they have
// none: HasMine).
func (tk *Tasks) PlaceHrefFor(rq *shared.Req, place string) string {
	switch place {
	case "mine":
		if tk.HasMine(rq.Who()) {
			return tasklogic.MineHref
		}
		return ""
	case "all":
		return "/tasks"
	case tasksyntax.InboxRef:
		if tk.HasInboxFor(rq) {
			return tasksyntax.ListHref(tasksyntax.InboxRef)
		}
		return ""
	}
	if ref, ok := strings.CutPrefix(place, "list:"); ok {
		if l, ok := tasksyntax.ResolveList(ref, tk.TaskListsFor(rq)); ok && l.Ref == ref && !rq.ListHidden(l) {
			return tasksyntax.ListHref(l.Ref)
		}
	}
	return ""
}
