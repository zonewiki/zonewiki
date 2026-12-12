// Following a task list (Following a list in docs/spec/tasks.md): a user
// follows a shared or group's list, and from then on is told of every task
// in it what who follows the task is told, and of a task someone else adds
// to it. Opt-in, theirs alone: kept in their watch file (watchfile.go), beside
// the pages they watch, not in the list's registry; following makes no
// commit. A task of a followed list can be unfollowed on its own.

package content

import (
	"slices"
	"sort"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"
)

// ListFollowKey: a list as a watch file names it: its owner as text
// (Owner.String: "" everyone's, "@<group>" a group's) and its name,
// "#team", "@sales#leads".
func ListFollowKey(owner access.Owner, name string) string { return owner.String() + "#" + name }

// listFollowIndex: who follows which list, since when, and which tasks each
// unfollowed: the watch files turned around, for the rule's lookups per task.
type listFollowIndex struct {
	byList     map[string]map[string]string // ListFollowKey → user → since
	unfollowed map[string][]string          // task id → users
}

// listFollowsLocked: the index, built from the watch files when one changed
// since (watchStore locked).
func (cn *Content) listFollowsLocked() *listFollowIndex {
	cn.loadWatches()
	if cn.WatchStore.follows != nil {
		return cn.WatchStore.follows
	}
	ix := &listFollowIndex{byList: map[string]map[string]string{}, unfollowed: map[string][]string{}}
	for user, w := range cn.WatchStore.By {
		for key, since := range w.Lists {
			if ix.byList[key] == nil {
				ix.byList[key] = map[string]string{}
			}
			ix.byList[key][user] = since
		}
		for _, id := range w.Unfollowed {
			ix.unfollowed[id] = append(ix.unfollowed[id], user)
		}
	}
	cn.WatchStore.follows = ix
	return ix
}

// ListSince: the minute user began to follow the list task t is in, ""
// when they don't, or unfollowed t: what the news rule reads (NewsFor). Not
// for a private task.
func (cn *Content) ListSince(t *access.Task, user string) string {
	if user == "" || t.List == "" || t.Private() {
		return ""
	}
	cn.WatchStore.Lock()
	defer cn.WatchStore.Unlock()
	ix := cn.listFollowsLocked()
	since := ix.byList[ListFollowKey(t.Owner, t.List)][user]
	if since == "" || slices.Contains(ix.unfollowed[t.ID], user) {
		return ""
	}
	return since
}

// followsListOf: user follows the list task t is in, whether or not they
// unfollowed t.
func (cn *Content) followsListOf(t *access.Task, user string) bool {
	if user == "" || t.List == "" || t.Private() {
		return false
	}
	return cn.WatchesOf(user).Lists[ListFollowKey(t.Owner, t.List)] != ""
}

// ListFollowers: who follows the list task t is in and didn't unfollow t,
// A–Z: whom a comment's mail tells beside who has, made or follows it.
func (cn *Content) ListFollowers(t *access.Task) []string {
	if t.List == "" || t.Private() {
		return nil
	}
	cn.WatchStore.Lock()
	defer cn.WatchStore.Unlock()
	ix := cn.listFollowsLocked()
	var out []string
	for user := range ix.byList[ListFollowKey(t.Owner, t.List)] {
		if !slices.Contains(ix.unfollowed[t.ID], user) {
			out = append(out, user)
		}
	}
	sort.Strings(out)
	return out
}

// FollowsList: the lists user follows, by how they name them (ListInfo.Ref),
// with since when: what the browser's news rule is given (data-list-follows),
// of the lists they see.
func (cn *Content) FollowsList(user access.Asker, lists map[string]tasksyntax.ListInfo) map[string]string {
	w := cn.WatchesOf(user.Name)
	if len(w.Lists) == 0 {
		return nil
	}
	out := map[string]string{}
	for ref, l := range lists {
		if since := w.Lists[ListFollowKey(l.Owner, l.Name)]; since != "" && !l.Private() {
			out[ref] = since
		}
	}
	return out
}

// FollowListOp: user follows the list ref, or with on false no longer.
// Only a shared or group's list: a private one has nobody
// else's news. Following again keeps when it began; it clears what of the
// list's tasks they had unfollowed.
func (cn *Content) FollowListOp(user access.Asker, ref string, on bool) (tasksyntax.ListInfo, error) {
	if user.Name == "" || user.Name == store.Visitor {
		return tasksyntax.ListInfo{}, refusal.Refuse(msgListFollowNameless)
	}
	// As a task is followed: by who may change tasks (a viewer is given none).
	if err := cn.TaskFiles.MayWrite(user); err != nil {
		return tasksyntax.ListInfo{}, err
	}
	l, ok := tasksyntax.ResolveList(ref, cn.TaskLists(user))
	if !ok {
		return tasksyntax.ListInfo{}, refusal.RefuseAs(refusal.RefusedNotFound, MsgNoList, strings.TrimPrefix(ref, "#"))
	}
	if l.Private() {
		return l, refusal.Refuse(msgListFollowPrivate, l.Name)
	}
	key := ListFollowKey(l.Owner, l.Name)
	// What of the list was unfollowed is said again by following it, or
	// says nothing once it isn't; so is what is gone. Looked up before the
	// store's lock: a task may be in the archives; the task files read once
	// for all of them. None is dropped while one can't be told (a task file
	// that can't be read).
	var drop []string
	unfollowed := cn.WatchesOf(user.Name).Unfollowed
	if found, err := cn.TaskFiles.FindEachStrict(unfollowed); err == nil {
		for _, id := range unfollowed {
			if t := found[id]; t == nil || t.Owner == l.Owner && t.List == l.Name {
				drop = append(drop, id)
			}
		}
	}
	cn.ChangeWatches(user.Name, func(w *Watched) bool {
		_, has := w.Lists[key]
		switch {
		case on && !has:
			if w.Lists == nil {
				w.Lists = map[string]string{}
			}
			w.Lists[key] = cn.Now().Format("2006-01-02T15:04")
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
	})
	return l, nil
}

// setTaskUnfollowed: user, who follows t's list, no longer follows t
// (unfollow true), or does again. Nothing for a task whose list they don't
// follow.
func (cn *Content) setTaskUnfollowed(user string, t *access.Task, unfollow bool) {
	cn.ChangeWatches(user, func(w *Watched) bool {
		has := slices.Contains(w.Unfollowed, t.ID)
		switch {
		case unfollow && !has && w.Lists[ListFollowKey(t.Owner, t.List)] != "":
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
	})
}

// listFollowsMoved: the list owner's name is now newOwner's newName (a
// rename, moved to another group or everyone), or with newName "" gone (deleted):
// who followed it follows it there, or nothing. Moved to another place, it
// is followed there only by who sees it there; anyone else lets go of it,
// as of a page moved where they don't see it: under the old key it would
// be a list made there later, under the new one of a place they aren't in.
func (cn *Content) listFollowsMoved(owner access.Owner, name string, newOwner access.Owner, newName string) {
	from, to := ListFollowKey(owner, name), ListFollowKey(newOwner, newName)
	seers := cn.PlaceSeers(cn.OwnerPlace(newOwner))
	for _, user := range cn.watchers() {
		cn.ChangeWatches(user, func(w *Watched) bool {
			since, ok := w.Lists[from]
			if !ok || from == to {
				return false
			}
			delete(w.Lists, from)
			if newName != "" && (newOwner == owner || slices.Contains(seers, user)) {
				w.Lists[to] = since
			}
			return true
		})
	}
}
