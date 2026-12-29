// The moves between spaces that a crash cut off, half done: what the notes
// left of them (store.OpenMoves) name, looked for in both places at each
// asking. Nothing of the answer is kept, and nothing is finished, taken back
// or deleted by it: it ends when one of the two copies is gone, by any way.
// Here, as it is the lowest layer that has both the pages and the tasks.

package content

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/tasks"
	"zonewiki/internal/tasksyntax"
)

// HalfMove: a move that was cut off, by its note: its id, when it began
// (RFC 3339), by whom and its kind (store.SequenceMove, store.SequenceTasks);
// what of it is in both places now, and in which spaces; and of how many pages
// and tasks that can't be told, of which spaces. Unreadable: its note can't be
// read, and nothing is known but the id. It names what no one was asked
// about: a door is given HalfMovesSeen's.
type HalfMove struct {
	ID, At, User, Kind string
	Unreadable         bool
	Pages              [][2]string           // the old rel and the new, both there
	Tasks              [][]*tasks.TaskRecord // a task's copies, two or more
	Spaces             []string              // the keys of those Pages and Tasks are in, A–Z
	Untold             int
	UntoldSpaces       []string
}

// HalfMoves: every move cut off of which something is in both places, or of
// which that can't be told, in the order of their ids, those with an unreadable
// note last. An error where the notes can't be listed: never read as "none".
// For Zonewiki itself, which names none of it but by number and space (the
// start's log); one user's own are those with their name as User.
func (cn *Content) HalfMoves() ([]HalfMove, error) {
	open, unread, err := cn.OpenMoves()
	if err != nil {
		return nil, err
	}
	var half []HalfMove
	copies := cn.movedCopies(open)
	for _, o := range open {
		if m := cn.halfMove(o, copies); len(m.Pages)+len(m.Tasks)+m.Untold > 0 {
			half = append(half, m)
		}
	}
	for _, id := range unread {
		half = append(half, HalfMove{ID: id, Unreadable: true})
	}
	return half, nil
}

// inBoth: whether what a move took is in both places.
type inBoth int

const (
	inOne  inBoth = iota // a copy is gone, or in a closed space, which no one reads
	inTwo                // both are there
	untold               // it can't be told
)

// halfMove: what of the note o is in both places now, its tasks by copies.
func (cn *Content) halfMove(o store.OpenMove, copies movedCopies) HalfMove {
	m := HalfMove{ID: o.ID, At: o.At, User: o.User, Kind: o.Kind}
	spaces := map[inBoth]map[string]bool{inTwo: {}, untold: {}}
	noted := func(is inBoth, keys []storage.StoreKey) {
		for _, key := range keys {
			spaces[is][string(key)] = true
		}
		if is == untold {
			m.Untold++
		}
	}
	for _, pair := range o.Pairs {
		if keys, is := cn.pageInBoth(pair); is != inOne {
			noted(is, keys)
			if is == inTwo {
				m.Pages = append(m.Pages, pair)
			}
		}
	}
	for _, t := range o.Tasks {
		if found, is := cn.taskInBoth(t, copies); is != inOne {
			noted(is, t.Stores)
			if is == inTwo {
				m.Tasks = append(m.Tasks, found)
			}
		}
	}
	m.Spaces, m.UntoldSpaces = slices.Sorted(maps.Keys(spaces[inTwo])), slices.Sorted(maps.Keys(spaces[untold]))
	return m
}

// pageInBoth: whether the page of pair, its old rel and its new, is at both,
// and their stores. One known to be gone settles it, whatever the other is.
func (cn *Content) pageInBoth(pair [2]string) (keys []storage.StoreKey, is inBoth) {
	is = inTwo
	for _, rel := range pair {
		key, _, ok := cn.StoreOf(rel)
		if !ok {
			is = untold
			continue
		}
		keys = append(keys, key)
		if cn.closedStore(key) {
			return keys, inOne
		}
		switch _, err := cn.FileStore().Stat(context.Background(), rel); {
		case errors.Is(err, storage.ErrNotExist):
			return keys, inOne
		case err != nil:
			is = untold
		}
	}
	return keys, is
}

// closedStore: the space kept in the store key is closed (ended): no one reads
// its copy until it is reopened.
func (cn *Content) closedStore(key storage.StoreKey) bool {
	return cn.Settings().ClosedIn(cn.PlaceIn(string(key)))
}

// movedCopies: the records of the tasks that notes name, by id, open, closed
// and archived; whole: no task file is unread, so that one not among them isn't
// there, but in the spaces unread, whose tasks no walk reads though they are
// kept.
type movedCopies struct {
	by     map[string][]*tasks.TaskRecord
	whole  bool
	unread map[storage.StoreKey]bool
}

// movedCopies: those of the tasks open names; no task file is looked at where
// it names none.
func (cn *Content) movedCopies(open []store.OpenMove) movedCopies {
	c := movedCopies{by: map[string][]*tasks.TaskRecord{}, unread: map[storage.StoreKey]bool{}}
	for _, o := range open {
		for _, t := range o.Tasks {
			c.by[t.ID] = nil
		}
	}
	if len(c.by) == 0 {
		return c
	}
	records, _, whole := cn.TaskRecords()
	for _, r := range records {
		id := r.Task().ID
		if _, named := c.by[id]; named {
			c.by[id] = append(c.by[id], r)
		}
	}
	left, err := cn.TaskFiles.ClosedSpaces(cn.TaskFiles.EveryOwner())
	c.whole = whole && err == nil
	for _, owner := range left {
		if key, ok := place.OwnerSpace(owner); ok {
			c.unread[storage.StoreKey(key)] = true
		}
	}
	return c
}

// taskInBoth: whether the task t is in two of its stores, and its copies in
// them, those in a closed space left out.
func (cn *Content) taskInBoth(t store.MovedTask, copies movedCopies) (found []*tasks.TaskRecord, is inBoth) {
	is = inOne
	for _, key := range t.Stores {
		if cn.closedStore(key) {
			continue
		}
		i := slices.IndexFunc(copies.by[t.ID], func(r *tasks.TaskRecord) bool { return cn.recordIn(r, key) })
		if i >= 0 {
			found = append(found, copies.by[t.ID][i])
		} else if !copies.whole || copies.unread[key] {
			is = untold
		}
	}
	if len(found) > 1 {
		return found, inTwo
	}
	return nil, is
}

// recordIn: the file of the record r is in the store key.
func (cn *Content) recordIn(r *tasks.TaskRecord, key storage.StoreKey) bool {
	rel, ok := cn.WikiRel(r.Path())
	if !ok {
		return false
	}
	in, _, ok := cn.StoreOf(filepath.ToSlash(rel))
	return ok && in == key
}

// HalfMoveSeen: a HalfMove as one admin is shown it: how many pages and tasks
// are in both places, in which spaces, who moved them, and by name only what
// they may see.
// Open to the doors as a type they are handed.
//
//zone:door
type HalfMoveSeen struct {
	ID, At, User  string
	Unreadable    bool
	Pages, Tasks  int
	Spaces        []string
	Untold        int
	UntoldSpaces  []string
	Copies        [][]HalfCopy // of each page and task with a copy they see, those copies
	HiddenOfThese int          // of Pages and Tasks, those without
}

// HalfCopy: a copy of a page, by its name, or of a task, by its id and space
// (place.TaskRefText), with its address on the Tasks page.
// Open to the doors as a type they are handed.
//
//zone:door
type HalfCopy struct{ Name, Task, Href string }

// HalfMovesSeen: HalfMoves for the admin user: every move, the names narrowed
// to the pages and tasks they see. An error where user isn't an admin
// (AdminWrites) or the notes can't be listed: never "none".
// What a door calls: it asks for an admin itself.
func (cn *Content) HalfMovesSeen(user access.Asker) ([]HalfMoveSeen, error) {
	if !cn.AdminWrites(user) {
		return nil, errors.New("the moves cut off are an admin's to see")
	}
	half, err := cn.HalfMoves()
	if err != nil {
		return nil, err
	}
	seen := make([]HalfMoveSeen, len(half))
	for i, m := range half {
		seen[i] = cn.halfMoveSeen(user, m)
	}
	return seen, nil
}

// halfMoveSeen: m with the copies user sees, each side asked for itself.
func (cn *Content) halfMoveSeen(user access.Asker, m HalfMove) HalfMoveSeen {
	s := HalfMoveSeen{ID: m.ID, At: m.At, User: m.User, Unreadable: m.Unreadable, Pages: len(m.Pages), Tasks: len(m.Tasks),
		Spaces: m.Spaces, Untold: m.Untold, UntoldSpaces: m.UntoldSpaces}
	add := func(copies []HalfCopy) {
		if len(copies) == 0 {
			s.HiddenOfThese++
			return
		}
		s.Copies = append(s.Copies, copies)
	}
	for _, pair := range m.Pages {
		var copies []HalfCopy
		for _, rel := range pair {
			key, _, ok := cn.StoreOf(rel)
			if ok && cn.Sees(cn.PlaceIn(string(key)), user) && cn.Sees(cn.PlaceOf(rel), user) {
				copies = append(copies, HalfCopy{Name: strings.TrimSuffix(rel, ".md")})
			}
		}
		add(copies)
	}
	for _, records := range m.Tasks {
		var copies []HalfCopy
		for _, r := range records {
			if t := r.Task(); cn.CanSeeTask(user, &t) {
				ref := place.TaskRefText(t.ID, t.Owner)
				tab, year := "open", ""
				if !t.IsOpen() {
					tab, year = "closed", cn.TaskFiles.PastYear(&t)
				}
				copies = append(copies, HalfCopy{Task: ref, Href: tasksyntax.TaskHref(ref, tab, "", year)})
			}
		}
		add(copies)
	}
	return s
}
