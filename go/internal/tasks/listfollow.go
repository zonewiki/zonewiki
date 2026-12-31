// Following a task list (Following a list in docs/spec/tasks.md): a user
// follows a shared or group's list, and from then on is told of every task
// in it what who follows the task is told, and of a task someone else adds
// to it. Opt-in, theirs alone: kept in their watch file (watchfile.go), beside
// the pages they watch, not in the list's registry; following makes no
// commit. A task of a followed list can be unfollowed on its own.

package tasks

import (
	"errors"
	"slices"
	"sort"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"
)

// ListSince: the minute user began to follow the list task t is in, ""
// when they don't, or unfollowed t: what the news rule reads (NewsFor). Not
// for a private task.
func (tk *Tasks) ListSince(t *access.Task, user string) string {
	if user == "" || t.List == "" || t.Private() {
		return ""
	}
	tk.WatchStore.Lock()
	defer tk.WatchStore.Unlock()
	ix := tk.ListFollowsLocked()
	since := ix.ByList[shared.ListFollowKey(t.Owner, t.List)][user]
	if since == "" || slices.Contains(ix.Unfollowed[t.ID], user) {
		return ""
	}
	return since
}

// followsListOf: user follows the list task t is in, whether or not they
// unfollowed t.
func (tk *Tasks) followsListOf(t *access.Task, user string) bool {
	if user == "" || t.List == "" || t.Private() {
		return false
	}
	return tk.WatchesOf(user).Lists[shared.ListFollowKey(t.Owner, t.List)] != ""
}

// ListFollowers: who follows the list task t is in and didn't unfollow t,
// A–Z: whom a comment's mail tells beside who has, made or follows it.
func (tk *Tasks) ListFollowers(t *access.Task) []string {
	if t.List == "" || t.Private() {
		return nil
	}
	tk.WatchStore.Lock()
	defer tk.WatchStore.Unlock()
	ix := tk.ListFollowsLocked()
	var out []string
	for user := range ix.ByList[shared.ListFollowKey(t.Owner, t.List)] {
		if !slices.Contains(ix.Unfollowed[t.ID], user) {
			out = append(out, user)
		}
	}
	sort.Strings(out)
	return out
}

// FollowsList: the lists user follows, by how they name them (ListInfo.Ref),
// with since when: what the browser goes by for is:following (data-lists),
// of the lists they see.
func (tk *Tasks) FollowsList(user access.Asker, lists map[string]tasksyntax.ListInfo) map[string]string {
	w := tk.WatchesOf(user.Name)
	if len(w.Lists) == 0 {
		return nil
	}
	out := map[string]string{}
	for ref, l := range lists {
		if since := w.Lists[shared.ListFollowKey(l.Owner, l.Name)]; since != "" && !l.Private() {
			out[ref] = since
		}
	}
	return out
}

// FollowListOp: user follows the list ref, or with on false no longer.
// Only a shared or group's list: a private one has nobody
// else's news. Following again keeps when it began; it clears what of the
// list's tasks they had unfollowed. An error where it couldn't be kept
// (KeepWatches).
func (tk *Tasks) FollowListOp(user access.Asker, ref string, on bool) (tasksyntax.ListInfo, error) {
	if user.Name == "" || user.Name == store.Visitor {
		return tasksyntax.ListInfo{}, refusal.Refuse(msgListFollowNameless)
	}
	// As a task is followed: by who may change tasks (a viewer is given none).
	if err := tk.TaskFiles.MayWrite(user); err != nil {
		return tasksyntax.ListInfo{}, err
	}
	l, ok := tasksyntax.ResolveList(ref, tk.TaskLists(user))
	if !ok {
		return tasksyntax.ListInfo{}, tk.noList(user, ref)
	}
	if l.Private() {
		return l, refusal.Refuse(msgListFollowPrivate, l.Name)
	}
	key := shared.ListFollowKey(l.Owner, l.Name)
	// What of the list was unfollowed is said again by following it, or
	// says nothing once it isn't; so is what is gone. Looked up before the
	// store's lock: a task may be in the archives; the task files read once
	// for all of them. None is dropped while one can't be told (a task file
	// that can't be read).
	var drop []string
	unfollowed := tk.WatchesOf(user.Name).Unfollowed
	if found, err := tk.TaskFiles.FindEachStrict(unfollowed); err == nil {
		for _, id := range unfollowed {
			if t := found[id]; t == nil || t.Owner == l.Owner && t.List == l.Name {
				drop = append(drop, id)
			}
		}
	}
	return l, tk.KeepWatches(user.Name, tk.listFollowed(key, on, drop))
}

// listFollowed: the change of a user's watches that follows the list key
// from now on, or no longer (on false), and forgets that they unfollowed
// the tasks drop; none where it is so already.
func (tk *Tasks) listFollowed(key string, on bool, drop []string) func(w *shared.Watched) bool {
	return func(w *shared.Watched) bool {
		_, has := w.Lists[key]
		switch {
		case on && !has:
			if w.Lists == nil {
				w.Lists = map[string]string{}
			}
			w.Lists[key] = tk.Now().Format("2006-01-02T15:04")
		case !on && has:
			delete(w.Lists, key)
		default:
			return false
		}
		w.Unfollowed = slices.DeleteFunc(w.Unfollowed, func(id string) bool { return slices.Contains(drop, id) })
		if len(w.Unfollowed) == 0 {
			w.Unfollowed = nil
		}
		return true
	}
}

// setTaskUnfollowed: user, who follows t's list, no longer follows t
// (unfollow true), or does again. Nothing for a task whose list they don't
// follow. errFollowNotKept where it couldn't be kept.
func (tk *Tasks) setTaskUnfollowed(user string, t *access.Task, unfollow bool) error {
	if !tk.ChangeWatches(user, func(w *shared.Watched) bool {
		has := slices.Contains(w.Unfollowed, t.ID)
		switch {
		case unfollow && !has && w.Lists[shared.ListFollowKey(t.Owner, t.List)] != "":
			w.Unfollowed = append(w.Unfollowed, t.ID)
		case !unfollow && has:
			w.Unfollowed = slices.DeleteFunc(w.Unfollowed, func(id string) bool { return id == t.ID })
			if len(w.Unfollowed) == 0 {
				w.Unfollowed = nil
			}
		default:
			return false
		}
		return true
	}) {
		return errFollowNotKept
	}
	return nil
}

// listStands: owner's list name is still there by that name after a landing
// that was to rename, move or delete it answered err: taken back or put back
// in part (storage.ErrTakeBack), and its place's registry not placed (still
// pending), naming the list, or not to be read. Who follows it then stays
// with it. False of any other err. Under the task files' lock.
func (tk *Tasks) listStands(owner access.Owner, name string, err error) bool {
	if !errors.Is(err, storage.ErrTakeBack) {
		return false
	}
	reg, unread := tk.TaskFiles.ReadListsStrict(owner)
	return tk.TaskFiles.RegistryPending(owner) || unread != nil || reg.Find(name) != nil
}

// listFollowsMoved: the list owner's name is now newOwner's newName (a
// rename, moved to another group or everyone), or with newName "" gone (deleted):
// who followed it follows it there, or nothing. Moved to another place, it
// is followed there only by who sees it there; anyone else lets go of it,
// as of a page moved where they don't see it: under the old key it would
// be a list made there later, under the new one of a place they aren't in.
// Who still follows an earlier list of the new name lets go of it. Of a list
// that has a new name the log says, once a move, whose follow couldn't be
// taken along (their file unread or not written).
func (tk *Tasks) listFollowsMoved(owner access.Owner, name string, newOwner access.Owner, newName string) {
	from, to := shared.ListFollowKey(owner, name), shared.ListFollowKey(newOwner, newName)
	if from == to {
		return
	}
	if newName == "" {
		to = ""
	}
	seers := tk.PlaceSeers(tk.OwnerPlace(newOwner))
	users, listed := tk.Watchers()
	var left []string
	if !listed {
		left = []string{"anyone whose file can't be listed"}
	}
	for _, user := range users {
		if !tk.ChangeWatches(user, listFollowMoved(from, to, newOwner == owner || slices.Contains(seers, user))) {
			left = append(left, user)
		}
	}
	if len(left) > 0 && to != "" && !owner.Personal() { // a private list has no followers
		oplog.Logf("who follows the list %s goes along to %s, but for %s: what they watch can't be read or written; if they followed it, they have to follow it again", from, to, strings.Join(left, ", "))
	}
}

// listFollowMoved: the change of a user's watches where the list from is now
// to ("": gone), for one who sees it there or not: listFollowsMoved's.
func listFollowMoved(from, to string, sees bool) func(w *shared.Watched) bool {
	return func(w *shared.Watched) bool {
		since, ok := w.Lists[from]
		_, stale := w.Lists[to]
		if !ok && !stale {
			return false
		}
		delete(w.Lists, from)
		delete(w.Lists, to) // of an earlier list of that name
		if ok && to != "" && sees {
			w.Lists[to] = since
		}
		return true
	}
}
