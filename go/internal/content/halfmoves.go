// The moves between spaces that a crash cut off, half done: what the notes
// left of them (store.OpenMoves) name, looked for in both places at each
// asking. Nothing of the answer is kept, and nothing is finished, taken back
// or deleted by it: it ends when one of the two copies is gone, by any way.
// Here, as it is the lowest layer that has both the pages and the tasks.

package content

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/tasks"
	"zonewiki/internal/tasksyntax"
)

// HalfMove: a move that was cut off, by its note: its id, when it began
// (RFC 3339), by whom and its kind (store.SequenceMove, store.SequenceTasks);
// what of it is in both places now, the pages and tasks of which that can't be
// told, and the spaces of them all. Unreadable: its note can't be read, and
// nothing is known but the id. It names what no one was asked about: a door is
// given HalfMovesSeen's or HalfMovesOf's.
type HalfMove struct {
	ID, At, User, Kind string
	Unreadable         bool
	Pages              [][2]string           // the old rel and the new, both there
	Tasks              [][]*tasks.TaskRecord // a task's copies, two or more
	UntoldPages        [][2]string           // as Pages
	UntoldTasks        [][]storage.StoreKey  // the stores of each
	Spaces             []storage.StoreKey    // A–Z
}

// Untold: of how many pages and tasks of m it can't be told.
func (m HalfMove) Untold() int { return len(m.UntoldPages) + len(m.UntoldTasks) }

// HalfMoves: every move cut off of which something is in both places, or of
// which that can't be told, in the order of their ids, those with an unreadable
// note last. An error where the notes can't be listed: never read as "none".
// For Zonewiki itself, which names none of it but by number and SpacesSaid
// (the start's log); one user's own are HalfMovesOf's.
func (cn *Content) HalfMoves() ([]HalfMove, error) {
	open, unread, err := cn.OpenMoves()
	if err != nil {
		return nil, err
	}
	half := cn.halfOf(open)
	for _, id := range unread {
		half = append(half, HalfMove{ID: id, Unreadable: true})
	}
	return half, nil
}

// halfOf: of the notes open the moves of which something is in both places, or
// can't be told.
func (cn *Content) halfOf(open []store.OpenMove) (half []HalfMove) {
	copies := cn.movedCopies(open)
	for _, o := range open {
		if m := cn.halfMove(o, copies); len(m.Pages)+len(m.Tasks)+m.Untold() > 0 {
			half = append(half, m)
		}
	}
	return half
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
	for _, pair := range o.Pairs {
		keys, is := cn.pageInBoth(pair)
		switch is {
		case inOne:
			continue
		case inTwo:
			m.Pages = append(m.Pages, pair)
		case untold:
			m.UntoldPages = append(m.UntoldPages, pair)
		}
		m.Spaces = append(m.Spaces, keys...)
	}
	for _, t := range o.Tasks {
		found, is := cn.taskInBoth(t, copies)
		switch is {
		case inOne:
			continue
		case inTwo:
			m.Tasks = append(m.Tasks, found)
		case untold:
			m.UntoldTasks = append(m.UntoldTasks, t.Stores)
		}
		m.Spaces = append(m.Spaces, t.Stores...)
	}
	slices.Sort(m.Spaces)
	m.Spaces = slices.Compact(m.Spaces)
	return m
}

// pageInBoth: whether the page of pair, its old rel and its new, is at both,
// and their stores. One known to be gone settles it, whatever the other is.
func (cn *Content) pageInBoth(pair [2]string) (keys []storage.StoreKey, is inBoth) {
	is = inTwo
	for _, rel := range pair {
		key, _, _ := cn.StoreOf(rel) // a note's pages are each in one (store.OpenMoves)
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

// closedStore: the space kept in the store key, a made or a private one, is
// closed (ended): no one reads its copy until it is reopened. Not one whose
// file can't be read, of which that can't be told.
func (cn *Content) closedStore(key storage.StoreKey) bool {
	owner, _ := place.FolderOwner(string(key))
	user, _ := owner.User()
	if name, private := owner.Space(); private {
		kept := cn.Settings().Spaces().PrivateKept(user, name)
		return kept != nil && kept.Broken == "" && kept.Ended
	}
	return cn.Settings().ClosedIn(cn.PlaceIn(string(key)))
}

// SpacesSaid: the spaces keys, two or more, as where a move's pages and tasks
// are, after "in": "both dev and ops", "two of these spaces: dev, main, ops".
// One that named doesn't take is "a private space", its key said nowhere.
func (cn *Content) SpacesSaid(keys []storage.StoreKey, named func(place.Place) bool) string {
	var said []string
	for _, key := range keys {
		if named(cn.PlaceIn(string(key))) {
			said = append(said, string(key))
		}
	}
	switch private := len(keys) - len(said); {
	case len(keys) == 2 && private == 0:
		return "both " + said[0] + " and " + said[1]
	case len(keys) == 2 && private == 1:
		return "both " + said[0] + " and a private space"
	case len(keys) == 2:
		return "two private spaces"
	case private > 0:
		said = append(said, history.Counted(private, "private space", "private spaces"))
	}
	return "two of these spaces: " + strings.Join(said, ", ")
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
	records, _, _, whole := cn.TaskRecords()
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
	unsure := 0 // the stores that may hold a copy
	for _, key := range t.Stores {
		if cn.closedStore(key) {
			continue
		}
		i := slices.IndexFunc(copies.by[t.ID], func(r *tasks.TaskRecord) bool { return cn.recordIn(r, key) })
		if i >= 0 {
			found = append(found, copies.by[t.ID][i])
		} else if !copies.whole || copies.unread[key] {
			unsure++
		}
	}
	switch {
	case len(found) > 1:
		return found, inTwo
	case len(found)+unsure > 1:
		return nil, untold
	}
	return nil, inOne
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

// HalfMoveSeen: a HalfMove as one admin, or its mover (HalfMovesOf), is shown
// it: how many pages and tasks are in both places, In which spaces
// (SpacesSaid), who moved them, and by name only what they may see. Ask: the
// mover where the admin can ask them, "" where that is the admin or no user
// any more.
// Open to the doors as a type they are handed.
//
//zone:door
type HalfMoveSeen struct {
	ID, At, User string
	Ask          string
	Unreadable   bool
	Pages, Tasks int
	Untold       int
	In           string
	Copies       [][]HalfCopy // of each page and task with a copy they see, those copies; none of those NotShared
	Unseen       int          // of Pages and Tasks, those with a copy they don't see
	NotShared    int          // of Pages, those sharing mode hides a copy of
}

// HalfCopy: a copy of a page, by its name, or of a task, by its id and space
// (place.TaskRefText), with its address on the Tasks page.
// Open to the doors as a type they are handed.
//
//zone:door
type HalfCopy struct{ Name, Task, Href string }

// HalfMovesSeen: HalfMoves for the admin user: every move, the names narrowed
// to the pages and tasks they see, in sharing mode without the pages not for
// sharing. An error where user isn't an admin (AdminWrites) or the notes can't
// be listed: never "none".
// What a door calls: it asks for an admin itself.
func (cn *Content) HalfMovesSeen(user access.Asker, sharing bool) ([]HalfMoveSeen, error) {
	if !cn.AdminWrites(user) {
		return nil, errors.New("the moves cut off are an admin's to see")
	}
	half, err := cn.HalfMoves()
	if err != nil {
		return nil, err
	}
	seen := make([]HalfMoveSeen, len(half))
	for i, m := range half {
		seen[i] = cn.halfMoveSeen(user, sharing, m)
	}
	return seen, nil
}

// halfMoveSeen: m as user sees it, each copy asked for itself; a space by its
// key where they are in it or manage it (AdminAt: no one's private space).
func (cn *Content) halfMoveSeen(user access.Asker, sharing bool, m HalfMove) HalfMoveSeen {
	s := HalfMoveSeen{ID: m.ID, At: m.At, User: m.User, Unreadable: m.Unreadable, Pages: len(m.Pages), Tasks: len(m.Tasks), Untold: m.Untold(),
		In: cn.SpacesSaid(m.Spaces, func(p place.Place) bool { return cn.Sees(p, user) || cn.AdminAt(user, p) })}
	if m.User != user.Name && cn.Settings().Users[m.User] != nil {
		s.Ask = m.User
	}
	add := func(copies []HalfCopy, of int, notShared bool) {
		if len(copies) < of {
			s.Unseen++
		}
		if notShared {
			s.NotShared++
		} else if len(copies) > 0 {
			s.Copies = append(s.Copies, copies)
		}
	}
	for _, pair := range m.Pages {
		copies, notShared := cn.pageCopies(user, sharing, pair)
		add(copies, len(pair), notShared)
	}
	for _, records := range m.Tasks {
		add(cn.taskCopies(user, records), len(records), false)
	}
	return s
}

// HalfMovesOf: the moves user made that were cut off, each narrowed to the pages
// and tasks they see both copies of now, the rest nowhere counted; one left with
// none isn't there. In sharing mode a page not for sharing is counted alone.
// What can't be told is where they see both of its places, a task's only where
// what they see has an unreadable file. None for a visitor or Zonewiki itself.
// No task file is looked at but for a note of theirs that names a task.
// What a door calls.
func (cn *Content) HalfMovesOf(user access.Asker, sharing bool) (seen []HalfMoveSeen, err error) {
	if user.Name == "" || user.Name == store.Visitor {
		return nil, nil
	}
	open, _, err := cn.OpenMoves() // whose an unreadable note is no one knows: the admins' to see
	if err != nil {
		return nil, err
	}
	open = slices.DeleteFunc(open, func(o store.OpenMove) bool { return o.User != user.Name })
	for _, m := range cn.halfOf(open) {
		if s := cn.ownHalfMove(user, sharing, m); s.Pages+s.Tasks+s.Untold > 0 {
			seen = append(seen, s)
		}
	}
	return seen, nil
}

// ownHalfMove: m, a move of user's, as HalfMovesOf tells it.
func (cn *Content) ownHalfMove(user access.Asker, sharing bool, m HalfMove) HalfMoveSeen {
	s := HalfMoveSeen{ID: m.ID, At: m.At, User: m.User}
	for _, pair := range m.Pages {
		switch copies, notShared := cn.pageCopies(user, sharing, pair); {
		case len(copies) < len(pair):
			continue
		case notShared:
			s.NotShared++
		default:
			s.Copies = append(s.Copies, copies)
		}
		s.Pages++
	}
	for _, records := range m.Tasks {
		if copies := cn.taskCopies(user, records); len(copies) == len(records) {
			s.Tasks++
			s.Copies = append(s.Copies, copies)
		}
	}
	for _, pair := range m.UntoldPages {
		if copies, _ := cn.pageCopies(user, false, pair); len(copies) == len(pair) {
			s.Untold++
		}
	}
	for _, stores := range m.UntoldTasks {
		hidden := func(key storage.StoreKey) bool {
			return !cn.closedStore(key) && !cn.SeesTasksAt(user, cn.PlaceIn(string(key)))
		}
		if cn.SeesUnreadTasks(user) && !slices.ContainsFunc(stores, hidden) {
			s.Untold++
		}
	}
	return s
}

// pageCopies: of the page at both names of pair, the copies user sees;
// notShared: sharing mode hides one of them.
func (cn *Content) pageCopies(user access.Asker, sharing bool, pair [2]string) (copies []HalfCopy, notShared bool) {
	for _, rel := range pair {
		slug := strings.TrimSuffix(rel, ".md")
		seen, hidden := cn.ShownTo(user, sharing, slug, func() bool { return cn.CanSee(user, slug) })
		if seen {
			copies = append(copies, HalfCopy{Name: slug})
		}
		notShared = notShared || hidden
	}
	return copies, notShared
}

// taskCopies: of a task's copies records, those user sees.
func (cn *Content) taskCopies(user access.Asker, records []*tasks.TaskRecord) (copies []HalfCopy) {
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
	return copies
}
