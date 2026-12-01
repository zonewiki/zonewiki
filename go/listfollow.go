// Following a task list (Following a list in docs/spec/tasks.md): a user
// follows a shared or group's list, and from then on is told of every task
// in it what who follows the task is told, and of a task someone else adds
// to it. Opt-in, theirs alone: kept in their watch file (watch.go), beside
// the pages they watch, not in the list's registry; following makes no
// commit. A task of a followed list can be unfollowed on its own.
package main

import (
	"slices"
	"sort"
	"strings"
)

// listFollowKey: a list as a watch file names it: its owner as text
// (Owner.String: "" everyone's, "@<group>" a group's) and its name,
// "#team", "@sales#leads".
func listFollowKey(owner Owner, name string) string { return owner.String() + "#" + name }

// listFollowIndex: who follows which list, since when, and which tasks each
// unfollowed: the watch files turned around, for the rule's lookups per task.
type listFollowIndex struct {
	byList     map[string]map[string]string // listFollowKey → user → since
	unfollowed map[string][]string          // task id → users
}

// listFollowsLocked: the index, built from the watch files when one changed
// since (watchStore locked).
func (wk *Wiki) listFollowsLocked() *listFollowIndex {
	wk.loadWatches()
	if wk.watchStore.follows != nil {
		return wk.watchStore.follows
	}
	ix := &listFollowIndex{byList: map[string]map[string]string{}, unfollowed: map[string][]string{}}
	for user, w := range wk.watchStore.by {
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
	wk.watchStore.follows = ix
	return ix
}

// listSince: the minute user began to follow the list task t is in, ""
// when they don't, or unfollowed t: what the news rule reads (newsFor). Not
// for a private task, nor without users.
func (wk *Wiki) listSince(t *Task, user string) string {
	if user == "" || t.List == "" || t.Private() || wk.current.Load().Users == nil {
		return ""
	}
	wk.watchStore.Lock()
	defer wk.watchStore.Unlock()
	ix := wk.listFollowsLocked()
	since := ix.byList[listFollowKey(t.Owner, t.List)][user]
	if since == "" || slices.Contains(ix.unfollowed[t.ID], user) {
		return ""
	}
	return since
}

// followsListOf: user follows the list task t is in, whether or not they
// unfollowed t.
func (wk *Wiki) followsListOf(t *Task, user string) bool {
	if user == "" || t.List == "" || t.Private() {
		return false
	}
	return wk.watchesOf(user).Lists[listFollowKey(t.Owner, t.List)] != ""
}

// listFollowers: who follows the list task t is in and didn't unfollow t,
// A–Z: whom a comment's mail tells beside who has, made or follows it.
func (wk *Wiki) listFollowers(t *Task) []string {
	if t.List == "" || t.Private() || wk.settings().Users == nil {
		return nil
	}
	wk.watchStore.Lock()
	defer wk.watchStore.Unlock()
	ix := wk.listFollowsLocked()
	var out []string
	for user := range ix.byList[listFollowKey(t.Owner, t.List)] {
		if !slices.Contains(ix.unfollowed[t.ID], user) {
			out = append(out, user)
		}
	}
	sort.Strings(out)
	return out
}

// followsList: the lists user follows, by how they name them (ListInfo.Ref),
// with since when: what the browser's news rule is given (data-list-follows),
// of the lists they see.
func (wk *Wiki) followsList(user asker, lists map[string]ListInfo) map[string]string {
	w := wk.watchesOf(user.Name)
	if len(w.Lists) == 0 {
		return nil
	}
	out := map[string]string{}
	for ref, l := range lists {
		if since := w.Lists[listFollowKey(l.Owner, l.Name)]; since != "" && !l.Private() {
			out[ref] = since
		}
	}
	return out
}

// followListOp: user follows the list ref, or with on false no longer.
// Only a shared or group's list, with users: a private one has nobody
// else's news. Following again keeps when it began; it clears what of the
// list's tasks they had unfollowed.
func (wk *Wiki) followListOp(user asker, ref string, on bool) (ListInfo, error) {
	if wk.settings().Users == nil || user.Name == "" || user.Name == visitor {
		return ListInfo{}, refuseText("This wiki has no users, so nobody follows a list")
	}
	// As a task is followed: by who may change tasks (a viewer is given none).
	if err := wk.taskFiles.MayWrite(user); err != nil {
		return ListInfo{}, err
	}
	l, ok := resolveList(ref, wk.taskLists(user))
	if !ok {
		return ListInfo{}, refuseTextAs(refusedNotFound, "No list #"+strings.TrimPrefix(ref, "#"))
	}
	if l.Private() {
		return l, refuseText("#" + l.Name + " is a private list, yours alone: there is no one else's news to follow")
	}
	key := listFollowKey(l.Owner, l.Name)
	// What of the list was unfollowed is said again by following it, or
	// says nothing once it isn't; so is what is gone. Looked up before the
	// store's lock: a task may be in the archives.
	var drop []string
	for _, id := range wk.watchesOf(user.Name).Unfollowed {
		if t := wk.taskFiles.Find(id); t == nil || t.Owner == l.Owner && t.List == l.Name {
			drop = append(drop, id)
		}
	}
	wk.changeWatches(user.Name, func(w *watched) bool {
		_, has := w.Lists[key]
		switch {
		case on && !has:
			if w.Lists == nil {
				w.Lists = map[string]string{}
			}
			w.Lists[key] = wk.now().Format("2006-01-02T15:04")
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
func (wk *Wiki) setTaskUnfollowed(user string, t *Task, unfollow bool) {
	wk.changeWatches(user, func(w *watched) bool {
		has := slices.Contains(w.Unfollowed, t.ID)
		switch {
		case unfollow && !has && w.Lists[listFollowKey(t.Owner, t.List)] != "":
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
// who followed it follows it there, or nothing.
func (wk *Wiki) listFollowsMoved(owner Owner, name string, newOwner Owner, newName string) {
	from, to := listFollowKey(owner, name), listFollowKey(newOwner, newName)
	for _, user := range wk.watchers() {
		wk.changeWatches(user, func(w *watched) bool {
			since, ok := w.Lists[from]
			if !ok || from == to {
				return false
			}
			delete(w.Lists, from)
			if newName != "" {
				w.Lists[to] = since
			}
			return true
		})
	}
}
