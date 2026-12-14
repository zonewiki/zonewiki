// What a request (Req) looks up once of the tasks for its user: the task
// lists and the pinned ones, the open and the recently closed tasks, the
// counts kept, whether it has Updates and an Inbox, where a list's view
// is. Each keeps its answer in the request's fields (Lists, Pinned, Open,
// Recent, Stamp).

package content

import (
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/store"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"
)

// RecentClosedFor: the closed tasks of this month and the last that have news
// for the request's user (RecentUpdates), read once a request.
func (cn *Content) RecentClosedFor(rq *Req) []*access.Task {
	if rq == nil {
		return nil
	}
	if !rq.recentRead {
		rq.Recent, rq.recentRead = cn.RecentUpdates(rq.User), true
	}
	return rq.Recent
}

// OpenTasksFor: the open tasks the request's user sees, read once per request
// (rq nil: read now, shared ones only): the Tasks links' counts, the task
// places and a page's linked tasks all go by them, and reading them is
// reading and parsing the task files whole.
func (cn *Content) OpenTasksFor(rq *Req) []*access.Task {
	if rq == nil {
		return cn.TaskFiles.Open(access.Asker{})
	}
	if !rq.openRead {
		rq.Open, rq.openRead = cn.TaskFiles.Open(rq.User), true
	}
	return rq.Open
}

// TaskListsFor: TaskLists for the user asking, once per request.
func (cn *Content) TaskListsFor(rq *Req) map[string]tasksyntax.ListInfo {
	if rq == nil {
		return cn.TaskLists(access.Asker{})
	}
	if rq.Lists == nil {
		rq.Lists = cn.TaskLists(rq.User)
	}
	return rq.Lists
}

// PinnedListsFor: the user's pinned lists (PinnedLists), once per request.
func (cn *Content) PinnedListsFor(rq *Req) []tasksyntax.ListInfo {
	if rq == nil {
		return cn.PinnedLists(access.Asker{}, cn.TaskLists(access.Asker{}))
	}
	if !rq.pinnedDone {
		rq.Pinned, rq.pinnedDone = cn.PinnedLists(rq.User, cn.TaskListsFor(rq)), true
	}
	return rq.Pinned
}

// KeptCountsFor: the counts of the place key for the request's user, counted
// by count when what was kept is no longer true.
func (cn *Content) KeptCountsFor(rq *Req, key string, count func() tasklogic.TaskCounts) tasklogic.TaskCounts {
	user := rq.Who()
	// The stamp before the count: a write between the two gives counts kept
	// under a stamp that is no longer the files', which are then counted anew.
	stamp, day, set := cn.tasksStampFor(rq)+store.Itoa(int(cn.seenVersion(user.Name))), tasksyntax.IsoDay(cn.Today()), cn.Settings()
	cn.CountsKept.Lock()
	kept := cn.CountsKept.Of[user.Name]
	if kept == nil || kept.Stamp != stamp || kept.Day != day || kept.Set != set {
		kept = &tasklogic.UserCounts{Stamp: stamp, Day: day, Set: set, Counts: map[string]tasklogic.TaskCounts{}}
		cn.CountsKept.Of[user.Name] = kept
	}
	c, ok := kept.Counts[key]
	cn.CountsKept.Unlock()
	if ok {
		return c
	}
	c = count()
	cn.CountsKept.Lock()
	kept.Counts[key] = c
	cn.CountsKept.Unlock()
	return c
}

// tasksStampFor: TaskFiles.Stamp of the request's user, looked up once a
// request.
func (cn *Content) tasksStampFor(rq *Req) string {
	if rq == nil {
		return cn.TaskFiles.Stamp(access.Asker{})
	}
	if rq.Stamp == "" {
		rq.Stamp = cn.TaskFiles.Stamp(rq.User) + "."
	}
	return rq.Stamp
}

// HasUpdatesFor: the request's user has Updates to show (hasUpdates): not in
// sharing mode, where what others wrote to them isn't shown.
func (cn *Content) HasUpdatesFor(rq *Req) bool {
	return cn.hasUpdates(rq.Who()) && !(rq != nil && rq.Sharing)
}

// HasInboxFor: the user has an Inbox to show: who may write tasks (a viewer
// makes none), and not in sharing mode, where what is private isn't shown;
// a visitor none, an asker of no name the shared one.
func (cn *Content) HasInboxFor(rq *Req) bool {
	user := rq.Who()
	if user.Name == store.Visitor {
		return false
	}
	if cn.InboxOwner(user).Shared() {
		return true
	}
	return cn.MayWriteTasksAt(user, cn.OwnerPlace(cn.InboxOwner(user))) == nil && !(rq != nil && rq.Sharing)
}

// PlaceHrefFor: where a view of the list switcher is, if the user sees it now
// ("" if not: a list deleted or no longer theirs to see, one left out in
// sharing mode, the Inbox where they have none).
func (cn *Content) PlaceHrefFor(rq *Req, place string) string {
	switch place {
	case "mine":
		return tasklogic.MineHref
	case "all":
		return "/tasks"
	case tasksyntax.InboxRef:
		if cn.HasInboxFor(rq) {
			return tasksyntax.ListHref(tasksyntax.InboxRef)
		}
		return ""
	}
	if ref, ok := strings.CutPrefix(place, "list:"); ok {
		if l, ok := tasksyntax.ResolveList(ref, cn.TaskListsFor(rq)); ok && l.Ref == ref && !rq.ListHidden(l) {
			return tasksyntax.ListHref(l.Ref)
		}
	}
	return ""
}
