// Writing tasks: the plan of which files a write touches, who may write
// them, the writes and the commit.

package taskfiles

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// ---- writing ----

// byOwner: tasks split by their owner, each of owners present (one
// whose last task left still gets its file written); a task of someone
// else's is refused: it can't have been read for user, or not yet
// (ErrChanged: a space they joined since the read).
func (s *Store) byOwner(user asker.Asker, owners []Owner, tasks []*Task) (map[Owner][]*Task, error) {
	out := map[Owner][]*Task{}
	for _, o := range owners {
		out[o] = []*Task{}
	}
	for _, t := range tasks {
		if _, ok := out[t.Owner]; !ok {
			if slices.Contains(s.Owners(user), t.Owner) {
				return nil, ErrChanged
			}
			return nil, errors.New("tasks: a task of " + t.Owner.String() + "'s in a write by " + user.Name)
		}
		out[t.Owner] = append(out[t.Owner], t)
	}
	return out, nil
}

// planned: a file a write writes, of owner's, and the tasks it is to
// hold. stays: it
// is kept when it holds none (an owner's own tasks.json and closed.json),
// where another file is removed, its folder too when nothing else is in
// it; create: it is written so even where it isn't there (the shared
// tasks.json of no list, when the shared tasks are some: a write of
// another place's tasks alone holds no file of the shared ones, which
// their readers would be told of); closed: one in another format that
// holds the same tasks is left as it is;
// replaced: the ids of the tasks it holds, in an archive the write didn't
// read, whose place one of tasks takes (joined, oneOfEachID); lies: it is
// left as it lies, not written, for an old copy in it (keepOldCopies).
type planned struct {
	path                  string
	owner                 Owner
	tasks                 []*Task
	stays, create, closed bool
	lies                  bool
	replaced              []string
}

// plan: the files of the owners a write of user's read (r), and what each is
// to hold of active and, withClosed, of closed (planOpen, planClosed); the
// files of user's other owners are left as they are.
func (s *Store) plan(user asker.Asker, r *writeRead, active, closed []*Task, withClosed bool) ([]planned, error) {
	open, err := s.byOwner(user, r.owners, active)
	if err != nil {
		return nil, err
	}
	shut, err := s.byOwner(user, r.owners, closed)
	if err != nil {
		return nil, err
	}
	var files []planned
	for _, o := range r.owners {
		mine, err := s.planOwner(r, o, open[o], shut[o], withClosed, len(open[o]) > 0)
		if err != nil {
			return nil, err
		}
		files = append(files, mine...)
	}
	return files, nil
}

// planOwner: plan of the one owner's files; create: planOpen's.
func (s *Store) planOwner(r *writeRead, owner Owner, open, closed []*Task, withClosed, create bool) ([]planned, error) {
	files, err := s.planOpen(r, owner, open, create)
	if err != nil || !withClosed {
		return files, err
	}
	more, err := s.planClosed(r, owner, closed)
	return append(files, more...), err
}

// planOpen: the files of owner's open tasks, one in each folder a task
// goes to (dirOf), the new ones first (notRead), and in each of theirs the
// write read, those left without a task last (emptiesLast); create: planned's.
func (s *Store) planOpen(r *writeRead, owner Owner, tasks []*Task, create bool) ([]planned, error) {
	var order []string
	have := r.folders[owner].dirs
	in := map[string][]*Task{}
	for _, d := range have {
		in[d] = []*Task{}
	}
	for _, t := range tasks {
		d := s.dirOf(owner, t.List)
		if _, ok := in[d]; !ok {
			if err := s.notRead(openIn(d)); err != nil {
				return nil, err
			}
			order = append(order, d)
		}
		in[d] = append(in[d], t)
	}
	order = append(order, have...)
	out := make([]planned, len(order))
	for i, d := range order {
		own := d == s.Dir(owner)
		out[i] = planned{path: openIn(d), owner: owner, tasks: in[d], stays: own, create: own && create && owner.Shared()}
	}
	return emptiesLast(out), nil
}

// notRead: the write in progress puts tasks into the file at path, which its
// read didn't show: it rests on its not being there (the zero stamp), so one
// made since refuses the write (ErrChanged), never replaced.
func (s *Store) notRead(path string) error {
	rel, err := s.fileRel(path)
	if err != nil {
		return err
	}
	return s.based(rel, storage.Stamp{})
}

// planClosed: the files of owner's closed tasks, each list's in its
// folder, by month (this month's, and those without a usable date, in
// closed.json, an earlier one's in closed-YYYY-MM.json): a new one first
// (notRead), then those the write read, every one or, where it read some
// (ReadTasksForWriteLocked, or none: ReadOpenStrict), those alone, whole, and
// one it didn't read that takes a task (one just closed, one filed under its
// month) with what it holds, read now, so it is never written without it;
// those left without a task last (emptiesLast).
func (s *Store) planClosed(r *writeRead, owner Owner, closed []*Task) ([]planned, error) {
	read := r.closed
	if r.every {
		var err error
		if read, err = r.everyClosed(owner); err != nil {
			return nil, err
		}
	}
	var order []string
	for _, f := range read {
		if f.owner == owner {
			order = append(order, f.path)
		}
	}
	slices.Sort(order)
	in := map[string][]*Task{}
	for _, p := range order {
		in[p] = []*Task{}
	}
	var fresh []string
	unread := map[string][]*Task{} // what the archives the write didn't read hold
	current := s.currentMonth()
	for _, t := range closed {
		p := closedIn(s.dirOf(owner, t.List))
		if m := pastMonthOf(t, current); m != "" {
			p = archiveIn(s.dirOf(owner, t.List), m)
		}
		if _, ok := in[p]; !ok {
			in[p] = []*Task{}
			there, err := s.closedUnread(p, r.every)
			if err != nil {
				return nil, err
			}
			if len(there) == 0 {
				fresh = append(fresh, p)
			} else {
				order, unread[p] = append(order, p), there
			}
		}
		in[p] = append(in[p], t)
	}
	order = append(fresh, order...)
	out := make([]planned, len(order))
	for i, p := range order {
		tasks, replaced := joined(unread[p], in[p])
		out[i] = planned{path: p, owner: owner, tasks: tasks, stays: p == closedIn(s.Dir(owner)), closed: true, replaced: replaced}
	}
	return emptiesLast(out), nil
}

// closedUnread: what the closed file at path holds, which the write in
// progress didn't read and puts a task into: nothing where it read every
// one (notRead), else read now, looked at before (basisPeek).
func (s *Store) closedUnread(path string, every bool) ([]*Task, error) {
	if every {
		return nil, s.notRead(path)
	}
	if _, err := s.basisPeek(path); err != nil {
		return nil, err
	}
	return s.ReadStrict(path)
}

// joined: a closed file's tasks there with those a write puts into it, each
// in the place of the one there of its id, whose ids are replaced: the
// owner's own older copy, or another task, which oneOfEachID refuses. One
// without an id takes no other's place (unique).
func joined(there, put []*Task) (tasks []*Task, replaced []string) {
	if len(there) == 0 {
		return put, nil
	}
	ids := plannedIDs(put)
	for _, t := range there {
		if ids[t.ID] && t.ID != "" {
			replaced = append(replaced, t.ID)
		} else {
			tasks = append(tasks, t)
		}
	}
	return append(tasks, put...), replaced
}

// emptiesLast: files, those that keep a task before those left without
// one, in their order otherwise: a file whose tasks were deleted goes
// once every file that gains one is written.
func emptiesLast(files []planned) []planned {
	empty := func(f planned) int { return 1 - min(len(f.tasks), 1) }
	slices.SortStableFunc(files, func(a, b planned) int { return cmp.Compare(empty(a), empty(b)) })
	return files
}

// writeLocked plans the write of the open tasks and, withClosed, of
// every closed task, each into its owner's files (plan), as one landing
// (taskLanding), by what it read: it empties, removes or replaces nothing
// else (writeRead). It is refused whole, before anything of it is written,
// where user doesn't write in a space whose files it changes
// (mayWritePlanned). The rule of every task write: **all or none, and
// one that a kill stops part way leaves a task in two files at worst,
// never in none** (writePlanned's barrier); a task's files go only where
// its file was written (moved, Carry, landTasks); and only files whose
// tasks change are written, closed ones only of those the write read
// (writeRead), so an ordinary edit reads and writes its own file alone.
func (s *Store) writeLocked(user asker.Asker, active, closed []*Task, withClosed bool) (*taskLanding, error) {
	r, err := s.readToPlan()
	if err != nil {
		return nil, err
	}
	files, err := s.plan(user, r, active, closed, withClosed)
	var owners []Owner
	var writes []string
	if err == nil {
		files, owners, writes, err = s.mayWritePlanned(user, r, files, withClosed)
	}
	if err != nil {
		return nil, err
	}
	if err := s.oneOfEachID(files); err != nil {
		return nil, err
	}
	// A file left as it lies, for an old copy in it, is caught up neither.
	if files, err = s.keepOldCopies(files); err != nil {
		return nil, err
	}
	writes = slices.DeleteFunc(writes, func(p string) bool {
		return !slices.ContainsFunc(files, func(f planned) bool { return f.path == p && !f.lies })
	})
	// The leftovers of the files it writes caught up first (CatchUp). Not
	// when the write in progress holds view already (an operation that
	// wrote a registry or re-pointed links first): readers would wait for
	// git, and a file it rewrote already would be committed in another's
	// name; such a write commits what a file held before with its own change.
	if s.CatchUp != nil && !s.held {
		if err := s.CatchUp(writes); err != nil {
			return nil, err
		}
	}
	return s.writePlanned(files, slices.Concat(active, closed), len(owners) > 1)
}

// taskLanding: a write's files as the store is to land them: the
// writes in their order, the stamps they rest on (one Expect a rel,
// the zero stamp for a file made new), and each rel's path and the
// tasks of its last text (nil: removed), which the store's parse cache
// keeps once it landed (settle).
type taskLanding struct {
	writes []storage.Write
	expect []storage.Expect
	paths  map[string]string
	last   map[string][]*Task
	at     map[string]int      // each rel's write in writes, its last
	gains  int                 // how many of writes gain (writePlanned): those before the first loss
	back   map[string][]string // the tasks it puts back where an open move took them from (givenBack)
	// in: what each store's part says where its files lie in several
	// stores (Land's in); nil: the message in every part.
	in PartWords
	// leaves: by rel, the ids of the tasks it held that go to another file
	// (seeLive).
	leaves map[string][]string
	// takes: the registries landing with it that take a list away
	// (takesLists), as they were pending before it landed.
	takes []string
	// dropped: what the log says of the tasks it drops for another of their
	// id, once it is placed (keepDropped).
	dropped []string
}

// into: the rel whose last text holds the task id, where exactly one does.
func (tl *taskLanding) into(id string) (string, bool) {
	var into []string
	for rel, tasks := range tl.last {
		if slices.ContainsFunc(tasks, func(t *Task) bool { return t.ID == id }) {
			into = append(into, rel)
		}
	}
	if len(into) != 1 {
		return "", false
	}
	return into[0], true
}

// with: tl's writes and expects with what goes along with its tasks
// (carried, resting on expect: Carry): a copy's bytes (a Body: into
// another store) with the gains, before their barrier, so it lands in
// the gaining store's part, which a sequence lands first; the rest (a
// move within a store, a copy's old file removed) after every task file.
func (tl *taskLanding) with(carried []storage.Write, expect []storage.Expect) ([]storage.Write, []storage.Expect) {
	bodies := slices.DeleteFunc(slices.Clone(carried), func(w storage.Write) bool { return w.Body == nil })
	rest := slices.DeleteFunc(slices.Clone(carried), func(w storage.Write) bool { return w.Body != nil })
	at := min(tl.gains, len(tl.writes))
	if at > 0 && tl.writes[at-1].Durable {
		at-- // before the gains' barrier, which stays their last
	}
	return slices.Concat(tl.writes[:at], bodies, tl.writes[at:], rest), slices.Concat(tl.expect, expect)
}

// rels: the landing's rels, in the order of their first write.
func (tl *taskLanding) rels() []string {
	var out []string
	for _, w := range tl.writes {
		if !slices.Contains(out, w.Rel) {
			out = append(out, w.Rel)
		}
	}
	return out
}

// writePlanned plans files as the write's landing, those whose tasks
// change; tasks: every task the
// write files. First each file with what it gains and still with what it
// holds that goes to another file, then those to their plan alone: so a
// task is in its new file before it leaves its old one, between two
// spaces, a list's open file and its closed one, two months, even where
// two files swap tasks. A file that can't be read refuses the write: what
// it holds is not known.
//
// Durable where the write changes the files of more than one owner (a
// task made private, moved to another list or space), or where a file
// gains and loses tasks (a close beside an edit in its open file, a
// recurring task's close, two tasks swapping lists): the last write
// before the first loss is a barrier (storage.Write.Durable), so that a
// kill or a crash of the host never keeps a task in no file, nor only in
// the file of those who are no longer to see it once its new file is
// lost; a file that gains and loses tasks is then named once before the
// barrier and once after it (one write of its last text would place it
// before the file that gains what it loses). Between owners the last
// loss is a barrier too, so that every loss, a removal's folder among
// them, is on disk before the write is said done, and a sync that fails
// there fails the write, taken back whole. Without a barrier (every
// file only gains or only loses) each rel is named once, with its last
// text, the losses after the gains. A file made new
// where the store doesn't sync (ZONE_SYNC) is a barrier of its own: one a
// crash left empty is refused by every write after (peekFile).
// Where a task goes into a file where an open move superseded it, it
// is given back as the landing lands, or refused (givenBack). The old copies
// its files hold are the caller's to settle first (keepOldCopies, mayDrop).
func (s *Store) writePlanned(files []planned, tasks []*Task, durable bool) (*taskLanding, error) {
	back, err := s.givenBack(slices.DeleteFunc(slices.Clone(files), func(f planned) bool { return f.lies }))
	if err != nil {
		return nil, err
	}
	tl, err := s.landingOf(files, tasks, durable)
	if err != nil {
		return nil, err
	}
	tl.back = back
	return tl, nil
}

// landingOf: writePlanned's landing of files, refused where a task it drops
// can't be kept in the history first (keepDropped).
func (s *Store) landingOf(files []planned, tasks []*Task, durable bool) (*taskLanding, error) {
	tl := &taskLanding{paths: map[string]string{}, last: map[string][]*Task{}, at: map[string]int{}}
	goes := plannedIDs(tasks)
	var later []planned
	olds := map[string][]*Task{}
	twice := false // a file that gains and loses tasks: written in both rounds
	for _, f := range files {
		if s.staysAsIs(f) {
			continue
		}
		old, err := s.basisPeek(f.path)
		if err != nil {
			return nil, err
		}
		olds[f.path] = old
		kept, rest := leaving(old, f.tasks, goes)
		tl.leaving(s, f.path, kept)
		write := f.tasks
		if len(kept) > 0 {
			later = append(later, f)
			if slices.EqualFunc(rest, f.tasks, (*Task).Same) {
				continue // it only loses tasks
			}
			write, twice = append(slices.Clip(f.tasks), kept...), true
		}
		if err := s.planFile(tl, f, old, write, false); err != nil {
			return nil, err
		}
	}
	gains := len(tl.writes)
	tl.gains = gains
	barrier := (durable || twice) && gains > 0 && len(later) > 0
	if barrier {
		tl.writes[gains-1].Durable = true
	}
	for _, f := range later {
		if err := s.planFile(tl, f, olds[f.path], f.tasks, barrier); err != nil {
			return nil, err
		}
	}
	if durable {
		tl.endBarrier(gains)
	}
	return tl, s.keepDropped(tl, files, olds)
}

// staysAsIs: the write leaves f's file: it is left as it lies, or holds its
// tasks already.
func (s *Store) staysAsIs(f planned) bool {
	return f.lies || s.holds(f.path, f.tasks)
}

// leaving: the ids of kept, the tasks the file at path holds that go
// to another file, noted (leaves).
func (tl *taskLanding) leaving(s *Store, path string, kept []*Task) {
	rel, err := s.fileRel(path)
	if err != nil || len(kept) == 0 {
		return
	}
	if tl.leaves == nil {
		tl.leaves = map[string][]string{}
	}
	for _, t := range kept {
		tl.leaves[rel] = append(tl.leaves[rel], t.ID)
	}
}

// endBarrier: the last of tl's writes after its first gains a barrier,
// where there is one (writePlanned: a write between owners).
func (tl *taskLanding) endBarrier(gains int) {
	if len(tl.writes) > gains {
		tl.writes[len(tl.writes)-1].Durable = true
	}
}

// leaving: of old, what a file held, the tasks that go to another file
// (kept: in goes, not in tasks, what it is to hold), and the rest. One
// without an id is told by all it says.
func leaving(old, tasks []*Task, goes map[string]bool) (kept, rest []*Task) {
	ids := plannedIDs(tasks)
	for _, t := range old {
		here := ids[t.ID] && (t.ID != "" || slices.ContainsFunc(tasks, t.Same))
		if !here && goes[t.ID] {
			kept = append(kept, t)
		} else {
			rest = append(rest, t)
		}
	}
	return kept, rest
}

// planFile: the write of the file f with tasks, where it held old
// (basisPeek's), added to tl unless it holds them already: its text, or
// its removal where it is to hold none (planned). A rel tl names already
// is named again where again (after the barrier: its text then judged
// against what the first write puts there), else its first write takes
// the new text.
func (s *Store) planFile(tl *taskLanding, f planned, old, tasks []*Task, again bool) error {
	rel, err := s.fileRel(f.path)
	if err != nil {
		return err
	}
	i, named := tl.at[rel]
	raw, rerr, err := s.plannedRaw(tl, f.path, i, named && again)
	if err != nil {
		return err
	}
	text, write, err := due(f, raw, rerr, tasks)
	switch {
	case err != nil:
		return err
	case !write && !named: // a file named before always changes: it loses what it held for another
		return nil
	}
	w, last := s.plannedWrite(rel, text, tasks, f, errors.Is(rerr, os.ErrNotExist) && !named)
	tl.last[rel] = last
	switch {
	case named && !again:
		tl.writes[i].Text, tl.writes[i].Durable = w.Text, tl.writes[i].Durable || w.Durable
		return nil
	case !named:
		s.note(f.path, old, f.tasks)
		tl.paths[rel] = f.path
		tl.expect = append(tl.expect, storage.Expect{Rel: rel, At: s.basis[rel]})
	}
	tl.at[rel] = len(tl.writes)
	tl.writes = append(tl.writes, w)
	return nil
}

// plannedWrite: the write of text (tasks) at rel for the file f, its
// removal where it is to hold none (planned), and the tasks it then
// holds (nil: none); fresh: the file isn't there, so its text is a
// barrier where the store doesn't sync (writePlanned).
func (s *Store) plannedWrite(rel, text string, tasks []*Task, f planned, fresh bool) (storage.Write, []*Task) {
	if len(tasks) == 0 && !f.stays {
		return storage.Write{Rel: rel}, nil
	}
	return storage.Write{Rel: rel, Text: &text, Durable: fresh && !s.synced()}, tasks
}

// plannedRaw: what planFile judges a write of the file at path against:
// what tl's write i puts there where again (named after the barrier),
// else the file as it is (basisRead).
func (s *Store) plannedRaw(tl *taskLanding, path string, i int, again bool) (raw []byte, rerr, err error) {
	if !again {
		return s.basisRead(path)
	}
	if t := tl.writes[i].Text; t != nil {
		return []byte(*t), nil, nil
	}
	return nil, os.ErrNotExist, nil
}

// ErrChanged: a file a write rests on changed between two of its reads
// (a hand edit), or before the store lands it (an Expect,
// storage.ErrChanged): refused in ErrCorrupt's words, nothing written;
// or, a landing across stores made in part (a task moved between owners
// whose later store's part was refused, as changed or for another
// reason, or is left for the start), not saved as a whole: a moved task
// in its new file and its
// old one both (design 10.3), which copy a later write keeps not the
// move's to say, so the move is to be made again (the next write files
// it once, where it says).
var ErrChanged = fmt.Errorf("%w (%w)", ErrCorrupt, storage.ErrChanged)

// basisRead: the bytes of the task file at path for a write's plan, and
// os.ErrNotExist (rerr) where it isn't there; the stamp of the read kept
// as what the write rests on (based). err: a read that fails other than
// "not there" (ErrCorrupt, logged), never "not there" nor "the same";
// ErrChanged where it changed since the write read it first.
func (s *Store) basisRead(path string) (raw []byte, rerr, err error) {
	rel, err := s.fileRel(path)
	if err != nil {
		return nil, nil, err
	}
	raw, at, err := s.readAll(context.Background(), rel)
	switch {
	case errors.Is(err, storage.ErrNotExist):
		raw, rerr, at = nil, os.ErrNotExist, storage.Stamp{}
	case err != nil:
		oplog.Logf("task files: %v", err)
		return nil, nil, ErrCorrupt
	}
	return raw, rerr, s.based(rel, at)
}

// basisPeek: peekFile's tasks of path for a write's plan, its stamp kept
// as what the write rests on (based); ErrCorrupt where it is there and
// can't be read.
func (s *Store) basisPeek(path string) ([]*Task, error) {
	rel, err := s.fileRel(path)
	if err != nil {
		return nil, err
	}
	old, at, exists, ok := s.peekFileAt(path)
	if exists && !ok {
		return nil, ErrCorrupt
	}
	return old, s.based(rel, at)
}

// based: rel read at the stamp at by the write in progress, which rests
// on its first read of each rel (basis), from the caller's read for it
// (baseOwner, closedLook) to the plan's; ErrChanged where a later read
// finds another.
func (s *Store) based(rel string, at storage.Stamp) error {
	if s.basis == nil {
		s.basis = map[string]storage.Stamp{}
	}
	if was, ok := s.basis[rel]; ok && was != at {
		return ErrChanged
	}
	s.basis[rel] = at
	return nil
}

// rebased: rel, read by the write in progress, written by it since (a
// landing, a file written on its own under Lock) at the stamp at (the
// zero stamp: removed): what a write after it under the same Lock rests on.
func (s *Store) rebased(rel string, at storage.Stamp) {
	if _, ok := s.basis[rel]; ok {
		s.basis[rel] = at
	}
}

// plannedIDs: the IDs of tasks, as a set.
func plannedIDs(tasks []*Task) map[string]bool {
	ids := map[string]bool{}
	for _, t := range tasks {
		ids[t.ID] = true
	}
	return ids
}

// mayWritePlanned: user may write the files of each owner whose files
// (planned) the write changes (MayWrite; due says which do), asked before
// any of them is written: a write that would change one of a space user
// doesn't write in is refused whole, and one that leaves it as it is (a
// change of their own tasks, where they also read another's) is not. The
// files of such a space that the write would only refile or put
// in the order its tasks were made, or in which it would keep one of two tasks
// of an id (refiledOnly: a closed task of a month that ended, a file edited by
// hand, a task moved into it) are left as they are, out of the files returned
// to be written; a task put back where an open move hides its old copy (putsBack) is a
// change, though the file has that very text;
// the owners whose files are, those asked; writes: the paths of their
// files the write changes, which it is to write.
func (s *Store) mayWritePlanned(user asker.Asker, r *writeRead, files []planned, withClosed bool) ([]planned, []Owner, []string, error) {
	var owners []Owner
	var written []planned
	for _, f := range files {
		back, err := s.putsBack(f)
		if err != nil {
			return nil, nil, nil, err
		}
		if !back && s.holds(f.path, f.tasks) {
			continue
		}
		raw, rerr, err := s.basisRead(f.path)
		if err != nil {
			return nil, nil, nil, err
		}
		if _, write, err := due(f, raw, rerr, f.tasks); err != nil {
			return nil, nil, nil, err
		} else if write || back {
			written = append(written, f)
			if !slices.Contains(owners, f.owner) {
				owners = append(owners, f.owner)
			}
		}
	}
	asked := owners[:0]
	for _, o := range owners {
		if s.mayWrite(user, o) != nil && s.refiledOnly(user, r, o, files, withClosed) {
			files = slices.DeleteFunc(files, func(f planned) bool { return f.owner == o })
		} else {
			asked = append(asked, o)
		}
	}
	var writes []string
	for _, f := range written {
		if slices.Contains(asked, f.owner) {
			writes = append(writes, f.path)
		}
	}
	return files, asked, writes, s.mayWriteRead(user, r, asked)
}

// mayWriteRead: mayWrite of owners, whose files the write changes; ErrChanged
// where user writes in one of them only since the read (based): a hand edit
// after it couldn't be told.
func (s *Store) mayWriteRead(user asker.Asker, r *writeRead, owners []Owner) error {
	if err := s.mayWrite(user, owners...); err != nil {
		return err
	}
	if slices.ContainsFunc(owners, func(o Owner) bool { return !r.based[o] }) {
		return ErrChanged
	}
	return nil
}

// refiledOnly: a write that changes no task plans owner's files just as
// files (planned, with the closed ones where withClosed) has them: the same
// files, each to hold the same tasks in the same order. So what differs from
// the files as they lie is not the asker's doing but any write's: a task filed
// where it belongs, the order made, one kept of two of an id, a hidden old
// copy left out. False where owner's files can't be read or planned now, or
// the open moves can't be told.
func (s *Store) refiledOnly(user asker.Asker, r *writeRead, owner Owner, files []planned, withClosed bool) bool {
	open, closed, err := s.readAgain(r, owner, withClosed)
	if err != nil {
		return false
	}
	alone := *r
	alone.owners = []Owner{owner}
	unchanged, err := s.plan(user, &alone, open, closed, withClosed)
	if err != nil {
		return false
	}
	theirs := slices.DeleteFunc(slices.Clone(files), func(f planned) bool { return f.owner != owner })
	return slices.EqualFunc(theirs, unchanged, func(a, b planned) bool {
		return a.path == b.path && slices.Equal(a.replaced, b.replaced) && slices.EqualFunc(a.tasks, b.tasks, (*Task).Same)
	})
}

// mayWrite: MayWrite, refused where it isn't set, and for the zero Owner
// (checkOwners).
func (s *Store) mayWrite(user asker.Asker, owners ...Owner) error {
	if err := checkOwners(owners); err != nil {
		return err
	}
	if s.MayWrite == nil {
		return errors.New("tasks: nobody may write the task files")
	}
	return s.MayWrite(user, owners...)
}

// checkOwners: the first owner of owners that is the zero Owner, refused
// (taskmodel.ErrNoOwner): whose files it would be is no one's, and the
// store's Folder may well file it with the shared ones.
func checkOwners(owners []Owner) error {
	for _, o := range owners {
		if err := o.Check(); err != nil {
			return err
		}
	}
	return nil
}

// due: what writing the file f with tasks does, where it holds raw (rerr:
// why it couldn't be read): write is false where it does nothing, and
// text "" where it removes the file (planned: it is to hold none).
func due(f planned, raw []byte, rerr error, tasks []*Task) (text string, write bool, err error) {
	switch {
	case len(tasks) == 0 && !f.stays:
		return "", rerr == nil, nil
	case errors.Is(rerr, os.ErrNotExist) && len(tasks) == 0 && !f.create:
		return "", false, nil // no file for no tasks
	}
	if text, err = taskmodel.Encode(tasks); err != nil {
		return "", false, err
	}
	same := rerr == nil && (string(raw) == text || f.closed && sameTasks(raw, text))
	return text, !same, nil
}

// sameTasks: a file holds the tasks text has, whatever its format.
func sameTasks(raw []byte, text string) bool {
	tasks, ok := taskmodel.Parse(raw)
	if !ok {
		return false
	}
	have, err := taskmodel.Encode(tasks)
	return err == nil && have == text
}

// landTasks lands tl, the write's files, with also (files written with
// them above the store: a list's registry, a page's text), by user,
// naming the tasks it changed (Touched): all or none (decision 9 of the
// storage design), but for ErrNotCommitted (in place, not committed) and
// ErrTakeBack (in place in part: a task in two files at worst). A view the
// write in progress holds (a registry written first: WriteListsOf) is
// given back before the store's lock is asked, and
// taken again while the files are placed (Placing): a reader may see what
// the holder wrote before the landing's files, never a task between two
// of them. What goes along with the tasks filed under another owner
// (Carry) goes in the same landing, all or none with them; what goes
// along that can't be told refuses the write before anything moves. A landing refused before it placed
// anything (an Expect, room, busy, a stage that failed) or taken back
// whole after placing began (a full disk) still commits also alone, as
// landOrAlso does where the plan was refused: what was written above the
// store is never left there uncommitted; a registry still pending was
// not written, and is made by no refused write (written). A landing across stores made in
// part (madeInPart) answers saved where every gain is in place, else
// ErrChanged, ErrListStays, ErrListPartly or ErrListGone (madeInPartAnswer).
// sha: the commit (Landed.Version), "" for none.
func (s *Store) landTasks(user asker.Asker, message commitwords.Subject, tl *taskLanding, also []string) (sha string, err error) {
	moved, touched := s.moved(), s.touches()
	s.Release()
	if err := s.stopped(tl); err != nil {
		return "", err // as a store's take-back leaves it: nothing
	}
	carried, carriedExpect, err := s.carry(tl, moved)
	if err != nil {
		s.landAlso(user, message, tl.in, s.written(also)) // refused before anything moved: also alone, as landOrAlso
		return "", err
	}
	regWrites, regExpect, rels, regs, err := s.alsoLanding(also)
	if err != nil {
		return "", err
	}
	if len(tl.writes) == 0 && len(rels)+len(regWrites) == 0 {
		return "", nil
	}
	tl.takes = s.takingLists(regs)
	writes, expect := tl.with(carried, carriedExpect)
	d, err := s.landBack(tl, user.Name, message, touched, storage.Landing{User: user.Name, Message: string(message),
		Writes: s.withRegistries(regWrites, writes), Expect: slices.Concat(regExpect, expect), Also: rels, Placing: s.placing(tl)})
	s.settle(tl, d, err)
	s.landedRegistries(regs, d, err)
	switch {
	case madeInPart(err) && (!errors.Is(err, storage.ErrNotCommitted) || errors.Is(err, storage.ErrChanged) || s.sequenceLeft(tl, regs, d, err)): // only not committed: in place, answered so
		return s.madeInPartAnswer(user, message, tl, regs, d, err)
	case err != nil && !errors.Is(err, storage.ErrNotCommitted) && len(tl.writes) > 0:
		s.landAlso(user, message, tl.in, s.written(also)) // refused, or taken back whole: also alone, as landOrAlso
	}
	if errors.Is(err, storage.ErrChanged) {
		return "", ErrChanged
	}
	return string(d.Version), err
}

// withRegistries: writes, a landing's task files, with its registries regs:
// first, on disk before the task files that name their lists are placed
// (Durable); but one that takes lists away (lands: a list deleted) after
// the files its tasks go to and before the first one taken away, so that a
// landing refused or stopped before the tasks are in their new files
// leaves the list there with them. One that adds lists too (general, made
// for a deleted list's tasks) lands twice, as a task file that gains and
// loses does: first with what it adds and still with what it takes away. A
// list's rename or move lands otherwise (WithPendingLocked).
func (s *Store) withRegistries(regs, writes []storage.Write) []storage.Write {
	var first, late []storage.Write
	for _, w := range regs {
		before, after := s.registryLands(w.Rel)
		if before != nil {
			w.Text = before
			first = append(first, w)
		}
		if after != nil {
			w.Text = after
			late = append(late, w)
		}
	}
	at := slices.IndexFunc(writes, storage.Write.Removes)
	if at < 0 {
		at = len(writes)
	}
	return slices.Concat(first, writes[:at], late, writes[at:])
}

// landBack: l landed (Land) with the tasks tl puts back where an open
// move took them from given back first (giveBack), a move whose files
// it took over closed after (closeGivenBack): refused, nothing
// landed, where that can't be noted; and noted no longer where the
// landing was refused whole (the tasks where they were, the old copies
// hidden again), logged where that fails.
func (s *Store) landBack(tl *taskLanding, user string, message commitwords.Subject, touched Touches, l storage.Landing) (storage.Landed, error) {
	if err := s.giveBack(tl.back, true); err != nil {
		return storage.Landed{}, err
	}
	d, err := s.Land(user, message, tl.in, touched, l)
	s.backRefused(tl, string(message), d, err)
	if placedSome(err) {
		s.closeGivenBack(l)
	}
	return d, err
}

// backRefused: where tl's landing (what, to the log) was refused whole
// (err, nothing placed), the tasks it was to put back (giveBack) noted
// no longer given back: they are where they were, the old copies hidden
// again; logged where that fails. Of one taken back in part
// (storage.ErrTakeBack) those whose files aren't left changed (d's Written).
func (s *Store) backRefused(tl *taskLanding, what string, d storage.Landed, err error) {
	back := tl.back
	switch {
	case errors.Is(err, storage.ErrTakeBack) && len(d.Written) > 0:
		back = tl.backNotIn(d.Written)
	case placedSome(err):
		return
	}
	if err := s.giveBack(back, false); err != nil {
		oplog.Logf("%s: refused, %v", what, err)
	}
}

// backNotIn: of the tasks tl puts back (back), those it puts in none of rels.
func (tl *taskLanding) backNotIn(rels []string) map[string][]string {
	in := map[string]bool{}
	for _, rel := range rels {
		for _, t := range tl.last[rel] {
			in[t.ID] = true
		}
	}
	back := map[string][]string{}
	for move, ids := range tl.back {
		if out := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return in[id] }); len(out) > 0 {
			back[move] = out
		}
	}
	return back
}

// madeInPartAnswer: landTasks' answer to a landing across stores made
// in part (d, err). Saved (d's version) where every file that gains a
// task is in place and none of them also loses one (movedWhole): the
// old copies, in files whose part is left or pending, are no one's
// while its intent is open (superseded), and the next write of their
// file drops them. Else ErrChanged, not saved: a gain is to land at the
// start, or a file holds both copies of a task (it gained and loses),
// and which a write keeps isn't the move's to say. A part refused as
// changed (storage.ErrChanged: left, never landed again) has its
// registries landed alone, as landOrAlso, but none that takes a list away
// (takesLists): its tasks may be on it still; the delete is ErrListPartly
// then, while its sequence is open, as trying again is refused. A part pending, for the start,
// keeps them in the intent, landed with its task files there (a registry
// landed alone now would fail that part's Expect: the loss left). Where
// one is pending still, whatever its error, the lists aren't as they were
// to be, so it isn't saved either: a whole move, or one whole as far as
// the lists taken away go (inListsOf; a closed task's refile elsewhere
// isn't done), is then ErrListStays (a list to be deleted is still there,
// its tasks gone from it), but ErrChanged where the sequence closed
// itself (closeGivenBack: an empty list's, its registry changed by hand):
// the start has nothing to do, and trying again works. Where the list is
// gone already and the rest isn't whole, it is ErrListGone. err is never a
// storage.ErrTakeBack: of a sequence only its first part's is, which ends it
// and isn't answered here (landTasks); a later part's is an ErrChanged. A
// later part whose files aren't known to be there for good
// (storage.ErrUnsure) isn't in place where it gains (surePlaced), so the move
// isn't whole; a whole one is saved and not committed.
func (s *Store) madeInPartAnswer(user asker.Asker, message commitwords.Subject, tl *taskLanding, regs []string, d storage.Landed, err error) (string, error) {
	taking := s.takingLists(regs)
	adding := slices.DeleteFunc(slices.Clone(regs), s.takesLists)
	if left := s.pendingPaths(adding); len(left) > 0 && errors.Is(err, storage.ErrChanged) {
		s.landAlso(user, message, tl.in, left)
	}
	if errors.Is(err, storage.ErrUnsure) {
		d.Written = s.surePlaced(d.Written)
	}
	whole := s.movedWhole(tl, d, nil)
	if len(s.pendingPaths(regs)) > 0 && (whole || len(taking) > 0 && s.movedWhole(tl, d, s.inListsOf(taking))) {
		if s.nothingOpen(tl, regs) {
			oplog.Logf("%s: not made, its lists changed meanwhile: %v", message, err)
			return "", ErrChanged
		}
		oplog.Logf("%s: made but for its lists, answered not saved: %v", message, err)
		return "", ErrListStays
	}
	if whole {
		oplog.Logf("%s: made, its old copies left or pending: %v", message, err)
		return string(d.Version), uncommittedPart(err)
	}
	oplog.Logf("%s: made in part, answered not saved: %v", message, err)
	if len(tl.takes) > 0 && len(taking) == 0 {
		return "", ErrListGone
	}
	if len(taking) > 0 && !s.nothingOpen(tl, regs) {
		return "", ErrListPartly
	}
	return "", ErrChanged
}

// uncommittedPart: what a whole move made in part (err) says of a part without a
// version: a storage.ErrNotCommitted, not "in part", where one is in place so or
// isn't known to be there for good (storage.ErrUnsure); else nil, saved.
func uncommittedPart(err error) error {
	if errors.Is(err, storage.ErrNotCommitted) || errors.Is(err, storage.ErrUnsure) {
		return madeUncommitted{err}
	}
	return nil
}

// madeUncommitted: a change that is made and whole, not committed, in err's
// words: made (Written: pagefiles.WrittenAnyway), so what goes with it isn't
// undone, and a storage.ErrNotCommitted alone, as err may say "in part".
type madeUncommitted struct{ error }

func (madeUncommitted) Written() bool { return true }
func (madeUncommitted) Unwrap() error { return storage.ErrNotCommitted }

// surePlaced: those of rels, a landing's Written, no open move has out of place
// (openLosses): a part left as unsure (storage.ErrUnsure) names all its files.
// rels as they are where the open moves can't be told (movedWhole says so).
func (s *Store) surePlaced(rels []string) []string {
	open, _ := s.openLosses()
	return slices.DeleteFunc(slices.Clone(rels), func(rel string) bool { return open[rel] })
}

// sequenceLeft: a landing that answered d and err also left a task file of
// tl's, or one of regs still pending, out of place: a part left or pending
// beside one not committed. Both are asked: the open moves (openLosses), as a
// failed part's d may name files it didn't place, and d itself (unplaced), as the open
// moves can't be told, or don't name a move whose record is gone. Not where a
// write could not be taken back (storage.ErrTakeBack: one store's landing or
// a sequence's first part, nothing after it landed).
func (s *Store) sequenceLeft(tl *taskLanding, regs []string, d storage.Landed, err error) bool {
	if errors.Is(err, storage.ErrTakeBack) {
		return false
	}
	regs = slices.DeleteFunc(slices.Clone(regs), func(rel string) bool {
		_, _, pending := s.pendingText(rel)
		return !pending
	})
	open, _ := s.leftOpen(tl, regs) // not to be told: false, and unplaced says
	return open || len(regs) > 0 || s.unplaced(tl, d, errors.Is(err, storage.ErrUnsure))
}

// unplaced: a task file of tl's isn't in place as its last write has it: not
// among those d says are (d.Written), or, of one written twice (a file that
// gains and loses), not with its last text there, or not to be read, but
// where the store is unsure itself (storage.ErrUnsure: nothing of it was seen changed).
func (s *Store) unplaced(tl *taskLanding, d storage.Landed, unsure bool) bool {
	first := map[string]bool{}
	for _, w := range tl.writes {
		if !slices.Contains(d.Written, w.Rel) {
			return true
		}
		if first[w.Rel] {
			raw, _, err := s.readAll(context.Background(), w.Rel)
			unread := err != nil && (!unsure || errors.Is(err, storage.ErrNotExist))
			if w.Text == nil || unread || err == nil && string(raw) != *w.Text {
				return true
			}
		}
		first[w.Rel] = true
	}
	return false
}

// leftOpen: an open move has a task file of tl's, or one of regs, out of
// place (openLosses); err where the open moves can't be told.
func (s *Store) leftOpen(tl *taskLanding, regs []string) (bool, error) {
	open, err := s.openLosses()
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(tl.writes, func(w storage.Write) bool { return open[w.Rel] }) ||
		slices.ContainsFunc(regs, func(rel string) bool { return open[rel] }), nil
}

// nothingOpen: no open move has a file of the write's out of place
// (leftOpen): the start has nothing to finish, the sequence closed or its
// record gone. False where the open moves can't be told.
func (s *Store) nothingOpen(tl *taskLanding, regs []string) bool {
	open, unread := s.leftOpen(tl, regs)
	return unread == nil && !open
}

// openLosses: the rels of the files of the open moves' parts not in
// place (OpenMove.Open, but those in place in the same move), asked
// again (forgetMoves): what a sequence just landed left or keeps pending
// as its intent says (a failed part's Landed may name rels it didn't
// place).
func (s *Store) openLosses() (map[string]bool, error) {
	s.forgetMoves(false)
	moves, err := s.moving()
	if err != nil {
		return nil, err
	}
	open := map[string]bool{}
	for _, m := range moves {
		for _, rel := range m.Open {
			open[rel] = open[rel] || !slices.Contains(m.Placed, rel)
		}
	}
	return open, nil
}

// movedWhole: tl's move is made for every reader and writer though a
// loss isn't in place: every task file of tl that gains (its writes
// before its first loss) is in place (d.Written), holds the tasks it was
// given (tl.last: one put back since doesn't; one that can't be read is
// taken to) and isn't written again after (a file that gains and loses), and in each file whose loss isn't
// in place (openLosses, or not in d.Written: no open move names it where the
// record is gone) every task a gaining file holds too is
// superseded, as the sequence's intent now says. Every task file in
// place, what is left (an old upload's removal) is the start's: whole.
// from: the losses asked for, by their rels; nil: all.
func (s *Store) movedWhole(tl *taskLanding, d storage.Landed, from func(rel string) bool) bool {
	gains := min(tl.gains, len(tl.writes))
	gained := map[string]bool{}
	for _, w := range tl.writes[:gains] {
		if !slices.Contains(d.Written, w.Rel) || s.lacks(w.Rel, tl.last[w.Rel]) {
			return false
		}
		gained[w.Rel] = true
	}
	losses, err := s.openLosses()
	if err != nil {
		return false
	}
	moved := s.idsIn(slices.Collect(maps.Keys(gained)))
	for _, w := range tl.writes[gains:] {
		if from != nil && !from(w.Rel) {
			continue
		}
		if gained[w.Rel] {
			return false
		}
		if !losses[w.Rel] && slices.Contains(d.Written, w.Rel) {
			continue
		}
		gone, err := s.superseded(w.Rel)
		if err != nil {
			return false
		}
		for id := range s.idsIn([]string{w.Rel}) {
			if moved[id] && !gone[id] {
				return false
			}
		}
	}
	return true
}

// lacks: the file at rel can be read, or is gone, and doesn't hold all of
// tasks (by their ids).
func (s *Store) lacks(rel string, tasks []*Task) bool {
	have, exists, ok := s.peekFile(filepath.Join(s.Root(), filepath.FromSlash(rel)))
	if exists && !ok {
		return false
	}
	return slices.ContainsFunc(tasks, func(t *Task) bool {
		return !slices.ContainsFunc(have, func(h *Task) bool { return h.ID == t.ID })
	})
}

// carry: what goes along with the tasks moved (Carry) in tl's landing,
// none where it lands no task file. An error refuses the write before
// anything moved (landTasks lands also alone, as landOrAlso).
func (s *Store) carry(tl *taskLanding, moved []Moved) ([]storage.Write, []storage.Expect, error) {
	if len(moved) == 0 || s.Carry == nil || len(tl.writes) == 0 {
		return nil, nil, nil
	}
	return s.Carry(moved)
}

// stopped: what StopEach's stop says before each of tl's task files
// (nil where none is set): a write stopped there lands nothing, as a
// store's take-back leaves it (landTasks, plannedLanding).
func (s *Store) stopped(tl *taskLanding) error {
	for _, w := range tl.writes {
		if s.stops != nil {
			if err := s.stops(tl.paths[w.Rel]); err != nil {
				return err
			}
		}
	}
	return nil
}

// placing: tl's Placing: the view held while the store places its files,
// and given back after, each rel's change counted (Word). A landing
// across stores calls it once per part (store.LandSequence: each part
// places under storage's contract), and each part counts every rel of
// tl, its own and the other parts': a word may change before a later
// part's file is placed, and changes again once it is, so a reader
// loads once more than needed, never keeps what a part replaced.
// Counting a part's own rels alone would need Placing told them.
func (s *Store) placing(tl *taskLanding) func() func() {
	return func() func() {
		s.Hold()
		return func() {
			for _, rel := range tl.rels() {
				changed(tl.paths[rel])
			}
			s.seeLive(tl)
			s.Release()
		}
	}
}

// settle: the parse cache after tl landed (d, err): each rel forgotten,
// and, where it landed, kept with the tasks of its last text by the stamp
// the store gave it (Landed.At), so the next read doesn't parse what was
// just written; none on an error (parsed again on the next read). The
// read basis takes the stamps it landed (rebased). Every landing of task
// files comes by here, landed by the store or by who planned it
// (TaskLanding.Settle), so here is told which tasks they hold (Filed), and
// that what the write read is spent, landed or refused.
func (s *Store) settle(tl *taskLanding, d storage.Landed, err error) {
	if len(tl.last) > 0 {
		s.spendRead()
	}
	s.settleParsed(tl, d, err)
	s.forgetLive() // never under parsed: moves.mu is taken outside it
	s.filed(tl, d, err)
	if placedSome(err) {
		tl.sayDropped()
	}
}

// filed: Filed told the tasks of tl's files that the landing that
// answered d and err saved: all where it was made without an error; of one
// not committed (storage.ErrNotCommitted, which one made in part may be
// too), taken back or put back in part (storage.ErrTakeBack) or made in
// part, those the files in place (Landed.Written) hold now. A new task in another isn't there, nor may it
// ever be (a gain left for good), so its claim stays, and with it its
// uploader's files; one landed at the start ends it there (KeepUnsaved).
func (s *Store) filed(tl *taskLanding, d storage.Landed, err error) {
	if s.Filed == nil || !placedSome(err) {
		return
	}
	whole := err == nil
	ids := map[string]bool{}
	for rel, tasks := range tl.last {
		var there map[string]bool
		if !whole && slices.Contains(d.Written, rel) {
			there = s.idsIn([]string{rel})
		}
		for _, t := range tasks {
			if whole || there[t.ID] {
				ids[strings.ToLower(t.ID)] = true
			}
		}
	}
	if len(ids) > 0 {
		s.Filed(ids)
	}
}

// settleParsed: settle's parse cache and read basis.
func (s *Store) settleParsed(tl *taskLanding, d storage.Landed, err error) {
	s.parsed.Lock()
	defer s.parsed.Unlock()
	for rel, tasks := range tl.last {
		delete(s.parsed.files, rel)
		at, ok := d.At[rel]
		switch {
		case ok:
			s.rebased(rel, at)
		case err == nil && tasks == nil:
			s.rebased(rel, storage.Stamp{})
		default:
			delete(s.basis, rel) // not known: read again
		}
		if err != nil || tasks == nil || !ok {
			continue
		}
		// As a parse of the file would give them: whose they are is not in it
		// (a reader says: eachOwner, readOwnerStrict).
		kept := make([]*Task, len(tasks))
		for i, t := range tasks {
			kept[i] = t.Clone()
			kept[i].Owner = taskmodel.SharedOwner()
		}
		s.keep(rel, parsedFile{at: at, tasks: kept, ok: true, used: time.Now()})
	}
}

// WriteOpenLocked writes the open tasks (each into its owner's file),
// committed by user; also: files written with them (a list's registry)
// that belong in that commit.
func (s *Store) WriteOpenLocked(user asker.Asker, tasks []*Task, message commitwords.Subject, also ...string) error {
	if err := s.mayWrite(user); err != nil {
		return err
	}
	tl, err := s.writeLocked(user, tasks, nil, false)
	_, err = s.landOrAlso(user, message, nil, tl, err, also)
	return err
}

// WriteBothLocked writes the open tasks and every closed task (filed by
// owner and month) in one commit, by user; also: files written with them
// (the lists' registries) that belong in that commit.
func (s *Store) WriteBothLocked(user asker.Asker, active, closed []*Task, message commitwords.Subject, also ...string) error {
	return s.WriteBothSaidLocked(user, active, closed, message, nil, also...)
}

// WriteBothSaidLocked: WriteBothLocked, where its files lie in several
// stores each store's part said in in's words for its store (Land's
// in), also the registries committed alone where the tasks' write is
// refused; nil: message in every part.
func (s *Store) WriteBothSaidLocked(user asker.Asker, active, closed []*Task, message commitwords.Subject, in PartWords, also ...string) error {
	if err := s.mayWrite(user); err != nil {
		return err
	}
	tl, err := s.writeLocked(user, active, closed, true)
	_, err = s.landOrAlso(user, message, in, tl, err, also)
	return err
}

// landOrAlso: landTasks of tl, or where its plan failed (err), also
// alone, committed as they are (written before the plan was refused;
// a registry still pending isn't: written), and err; each store's part said in in's words (Land's
// in; nil: message).
func (s *Store) landOrAlso(user asker.Asker, message commitwords.Subject, in PartWords, tl *taskLanding, err error, also []string) (string, error) {
	if err == nil {
		tl.in = in
		return s.landTasks(user, message, tl, also)
	}
	s.Touched()
	s.landAlso(user, message, in, s.written(also))
	return "", err
}

// landAlso: also, files written above the store before a task write
// that was refused, committed alone as they are (none: nothing), what
// fails logged; each store's part said in in's words (nil: message).
func (s *Store) landAlso(user asker.Asker, message commitwords.Subject, in PartWords, also []string) {
	if _, err := s.landTasks(user, message, &taskLanding{in: in}, also); err != nil {
		oplog.Logf("%s: the files written before it not committed: %v", message, err)
	}
}
