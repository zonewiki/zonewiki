// Package taskfiles is the tasks on disk: the files of a wiki's task lists,
// read and written under one lock.
//
// The shared tasks are in _tasks/ (tasks.json: the open ones;
// closed.json: this month's closed; closed-YYYY-MM.json: an earlier
// month's), a user's private ones in the same files under
// ~/<user>/home/_tasks/: private because they lie in their folder, like
// their pages. A task's file says whose it is (Task.Owner: the shared
// owner, a user's, a group's), and a write files it there.
//
// Each list has its files in a folder of its own, lists/<name>/ in its
// owner's _tasks/ (the same three kinds of file); the tasks in no list (an
// Inbox's) are in _tasks/ itself. So a write costs what its list weighs,
// not what the wiki weighs: a file is written whole and kept whole in git
// at every change. Which list a task is in is the task's to say (its
// `list`), as ever: the folder is where a write files it (dirOf), a read
// takes every folder, and a task found in another list's folder (a file
// moved by hand, a list renamed) is filed where it belongs by the next
// write of its owner's tasks, or at start (ArchiveOldClosed).
//
// A Store knows nothing of Zonewiki's process: the wiki's folder, its users,
// the clock, who may write and how a write is committed are handed to it.
//
// This file: the Store, its lock and what a write touched, and the owners
// a user's tasks are read from. Where the files are: paths.go; one file
// read or written: fileio.go; reads: reads.go; writes: writes.go; closed
// tasks and archives: closed.go.
package taskfiles

import (
	"errors"
	"maps"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

type Task = taskmodel.Task

// Owner: whose tasks and lists are (package taskmodel's), which says
// which folder holds their files (Dir).
type Owner = taskmodel.Owner

// DirName is the tasks' folder, in the wiki and in a user's private folder.
const DirName = "_tasks"

// ErrCorrupt: a task list file is there but unreadable; a write refuses
// rather than overwriting it with a partial list.
var ErrCorrupt = errors.New("task storage temporarily unavailable, please retry")

// ErrNoRegistry: why a registry's file that is no registry is ErrCorrupt.
var ErrNoRegistry = errors.New("the file isn't a list registry")

// corrupt: ErrCorrupt, in its words alone, as whoever asked is told no
// more; why, which may name a path, is the log's (WhyCorrupt).
type corrupt struct{ why error }

func (corrupt) Error() string { return ErrCorrupt.Error() }

func (corrupt) Unwrap() error { return ErrCorrupt }

// WhyCorrupt: why the read that gave err was refused, where err says so
// (ReadListsStrict's), else err: for the log, never for who asked.
func WhyCorrupt(err error) error {
	if c, ok := errors.AsType[corrupt](err); ok {
		return c.why
	}
	return err
}

// PartWords: what each store's part of a write landed across stores
// says, by the part's store (Land's in): the words that store's readers
// may read; nil: the write's message in every part.
type PartWords func(storage.StoreKey) commitwords.Subject

// Store is a wiki's task files. Its fields are set once, before use.
type Store struct {
	// Root: the wiki's folder, where the store writes (until its writes
	// land through the store: the storage plan's B6.3b2a).
	Root func() string
	// Storage: the wiki's files as its store keeps them (storage.Files),
	// by their rels in Root: what every task file and registry is read
	// through, looked at and listed by, under the store's name rules (a
	// link on the way is an error there, never "not there").
	Storage func() storage.Files
	// Folder: the folder owner's task files are kept in (slash-separated,
	// relative to Root; Dir is its DirName): the main space's for the
	// shared ones (taskmodel.SharedOwner(); "" in today's one store), a
	// user's own folder, a group's (taskmodel.SpaceOwner), as the wiki's
	// layout puts them.
	// Where a task is kept is who sees it, as for a page, so where that is
	// is the wiki's to say, not the store's.
	Folder func(owner Owner) string
	// FolderOwner: whose files a folder (slash-separated, as
	// Folder gives them; "" the top) holds, Folder read back; false for
	// any other. The store reads no folder itself, the top's _tasks/ too.
	FolderOwner func(folder string) (owner Owner, ok bool)
	// Users: the users who may have task files of their own, sorted.
	Users func() []string
	// Private: user has task files of their own (a user).
	Private func(user asker.Asker) bool
	// NoTasks: user sees no task at all (a public wiki's visitor); nil: no
	// such user. Every read asks (Owners), so nothing above it can forget to.
	NoTasks func(user asker.Asker) bool
	// MayWrite: nil when user may write the task files of each of owners
	// (none: any task file at all), else why not (a viewer; one who only
	// reads in an owner's space). Every write asks, so nothing above it can
	// forget to: of the owners whose files it changes once it has planned
	// them, before it writes any (mayWritePlanned). nil: nobody writes.
	MayWrite func(user asker.Asker, owners ...Owner) error
	// Shared: user reads and writes the shared lists and tasks (they are
	// in the main space); nil: everyone does. Never asked for
	// Everyone, which reads every owner's.
	Shared func(user asker.Asker) bool
	// Groups: the groups whose lists and tasks user reads and writes (they
	// are in them: the group's place is theirs); for Everyone every group.
	// nil: no groups. Every read and write of a user's asks, through Owners.
	Groups func(user asker.Asker) []string
	// Spaces: the private spaces of user's whose lists and tasks they read
	// and write (taskmodel.PrivateSpaceOwner); nil: none. Never asked for
	// Everyone, whose are EverySpace's.
	Spaces func(user asker.Asker) []string
	// EverySpace: every private space of the user name's, for EveryOwner;
	// nil: none.
	EverySpace func(name string) []string
	// ClosedSpaces: the owners every (EveryOwner's answer) leaves out whose task files are
	// kept all the same (closed private spaces, and those whose file
	// can't be read), for which ids are taken alone (IDsLocked,
	// TakenLocked): their tasks come back with
	// their ids. An error where they can't be told; nil: none.
	ClosedSpaces func(every []Owner) ([]Owner, error)
	// Land lands a write's files (l: its writes, the stamps they rest on,
	// what is committed with them as it is, Placing), by user ("": Zonewiki
	// itself), as one version naming tasks, the ids of the tasks the write
	// changed (Touched), in its trailers, each with the rels of its files
	// (Touches: a landing across stores names in each store's commit only
	// its own): storage.Lander's Land, whose errors it answers with.
	// Across stores each store's part says in(its store), the words its
	// readers may read; nil: message in every part.
	Land func(user string, message commitwords.Subject, in PartWords, tasks Touches, l storage.Landing) (storage.Landed, error)
	// CatchUp commits on its own what of the files paths an earlier write
	// left uncommitted (its commit failed), before a write that changes
	// them writes them, as well as it can: the write goes on where that
	// commit fails, and is refused with CatchUp's error, where it can't
	// be told whose a leftover is, or where a file holds an old copy an open
	// move hides that no version has, committed too, and still none has it
	// (keepOldCopies). nil: none.
	CatchUp func(paths []string) error
	// KeepText: each of the task files held (by path) is committed as it lies
	// where the newest version lacks one of the tasks given with it, before a
	// write that drops them (keepDropped). kept: the history has them all;
	// false without an error where the wiki keeps none. An error refuses the
	// write. nil: no history.
	KeepText func(held map[string][]*Task) (kept bool, err error)
	// Carry: what goes along with the tasks the write in progress filed
	// under another owner, or first filed at all (Moved): a task's files,
	// kept in its owner's folder too, as moves (Write.From) the write's
	// landing places after the task files; into another store, or onto a
	// file's name, a copy of its bytes (Body), placed with the task
	// files' gains, and its removal, after them; with the Expects they
	// rest on (taskLanding.with), none MayFail (one that fails
	// refuses the write; a removal that fails is the start's). An error (what goes along can't be told)
	// refuses the write before anything moves; nil: nothing goes along.
	Carry func(moved []Moved) ([]storage.Write, []storage.Expect, error)
	// Filed: the tasks ids (in lower case) lie in files a landing placed,
	// told once it has (settle), whatever wrote them: a task made, brought
	// back, imported or moved, and every other of those files. nil: no one
	// is told.
	Filed func(ids map[string]bool)
	// OpenMoves: the open moves of tasks between stores (OpenMove), the
	// oldest first; an error where they can't be told. nil: none (one
	// store).
	OpenMoves func() ([]OpenMove, error)
	// StoreOf: the store owner's task folder lies in (its key), where a
	// landing of owner's files goes; an error where that can't be told
	// (owner's place is no store's, or its store can't be opened). nil:
	// one store, every owner's.
	StoreOf func(owner Owner) (storage.StoreKey, error)
	// GiveBack: the tasks ids noted in the open move id's intent as put
	// back into the file it was to take them from (given), or no longer;
	// an error where it can't be. nil: none (one store).
	GiveBack func(id string, ids []string, given bool) error
	// CloseMove: the open move id closed, its files taken over by a move
	// back and none of its parts the start's to land (closeGivenBack); an
	// error where it can't be. nil: none (one store).
	CloseMove func(id string) error
	// Now: the clock (which year closed tasks belong to the archives).
	Now func() time.Time
	// Synced: a written file's bytes go to disk before its rename
	// (atomicfile.WriteSynced; ZONE_SYNC); nil: not.
	Synced func() bool

	// mu: one write at a time, from its read to its commit (Lock).
	mu sync.Mutex
	// view: what readers see. A reader holds it shared for as long as it
	// reads (Open, All, Snapshot …); a write holds it alone from its first
	// file to its last (hold, release), so no reader sees a task between two
	// files, and lets it go before it commits: a reader waits for the files
	// of a write, never for git.
	view sync.RWMutex
	// locked: mu is held (a write is in progress); held: it holds view.
	locked, held bool
	// read: what the write in progress read, all it may change (writeRead);
	// nil: it read nothing. Lives as long as the lock is held.
	read *writeRead
	// touched: the tasks the write in progress changed (note, Touched).
	// Lives as long as the lock is held, or until the write's commit.
	touched touchedTasks
	// pending: the registries the write in progress wrote, not landed
	// (WriteListsOf). Lives as long as the lock is held.
	pending pendingRegistries
	// basis: the stamp of the first read of each rel by the write in
	// progress, what it rests on (based): its Expects.
	basis map[string]storage.Stamp
	// stops: nil, or what a test makes of a write's task file at path
	// before it is landed or written (landTasks, writeFile): an error
	// fails it, the landing whole.
	stops func(path string) error
	// moves: OpenMoves' answer, until the write in progress ends.
	moves openMoves
	// looked: how many times a task file was looked at (peekFile), parsed
	// or not: Looked.
	looked atomic.Int64
	// parsed: the task files kept parsed, by rel (peekFile).
	parsed parsedFiles
	// unlistedSaid: by owner, why their folders can't be listed, as last
	// said in the log (saidUnlisted); its own lock.
	unlistedSaid struct {
		sync.Mutex
		last map[Owner]string
	}
	// unsaid: how many words Unsaid handed out: none is said twice.
	unsaid atomic.Int64
}

// touchedTasks: of each task a write's files held or hold, by id, what the
// first file of each owner's that held it had (was) and what the one that
// holds it has now (now; FileOwner: two owners' tasks can have one id), the
// rels of every file of the write's that held or holds it (rels), and the
// ids in the order they came.
type touchedTasks struct {
	was, now map[string]map[Owner]*Task
	owners   []Owner // of those files, in the order they came
	rels     map[string][]string
	order    []string
}

// sides: of the id, the owners it left (lost) and those it came to
// (gained): those whose files didn't hold it or, where there is none and
// one lost it, held another state of it (a stopped move's old copy the
// moved one replaces; beside one who didn't hold it, a third owner's task
// of the id, which came from nowhere).
func (t *touchedTasks) sides(id string) (lost, gained []Owner) {
	was, now := t.was[id], t.now[id]
	for _, o := range t.owners {
		if was[o] != nil && now[o] == nil {
			lost = append(lost, o)
		}
	}
	for _, o := range t.owners {
		if now[o] != nil && was[o] == nil {
			gained = append(gained, o)
		}
	}
	if len(gained) > 0 || len(lost) == 0 {
		return lost, gained
	}
	for _, o := range t.owners {
		if now[o] != nil && !now[o].Same(was[o]) {
			gained = append(gained, o)
		}
	}
	return lost, gained
}

// changed: some owner's task of the id isn't as it was, or where it was.
func (t *touchedTasks) changed(id string) bool {
	return !maps.EqualFunc(t.was[id], t.now[id], (*Task).Same)
}

// Touch: a task a write changed (Touched) and the rels of the write's
// files that held or hold it, its old copy's and its new one's.
type Touch struct {
	ID   string
	Rels []string
}

// Touches: the tasks a write changed, in the order it came to them.
type Touches []Touch

// IDs: the tasks' ids, in their order.
func (ts Touches) IDs() []string {
	var out []string
	for _, t := range ts {
		out = append(out, t.ID)
	}
	return out
}

// In: the ids of the tasks a file among rels held or holds, in their
// order: what the part of a landing that writes rels names (design
// 13.11, task trailers per part).
func (ts Touches) In(rels []string) []string {
	var out []string
	for _, t := range ts {
		if slices.ContainsFunc(t.Rels, func(rel string) bool { return slices.Contains(rels, rel) }) {
			out = append(out, t.ID)
		}
	}
	return out
}

// Moved: a task the write in progress filed under another owner than the
// file that held it before (From, To), or filed where no file held it
// before (New: a task made, imported or put back; From is then nobody's).
type Moved struct {
	ID       string
	From, To Owner
	New      bool
}

// Lock serializes every read-modify-write of the task files: two concurrent
// task changes would otherwise lose each other's writes. A write holds it
// from its read to its commit; the methods named …Locked expect it held
// (Go's mutex isn't reentrant), the others take it themselves or only read.
// Readers don't take it: they wait only while a write replaces its files
// (view), not while it reads, decides or commits. So a section under Lock
// calls none of the reading methods that aren't named …Locked.
func (s *Store) Lock() {
	s.mu.Lock()
	s.read, s.locked = nil, true // a read before the lock is none for its write (errUnread)
	s.keepMoves()
}
func (s *Store) Unlock() {
	s.Release()
	s.dropPending()
	s.read, s.locked, s.touched, s.basis = nil, false, touchedTasks{}, nil
	s.forgetMoves(true)
	s.mu.Unlock()
}

// note: the write in progress wrote tasks into the file at path, or
// removed it (tasks nil), where it held old before (peekFile's, taken
// before the write: no copy, nothing of it changed): what the file held
// and what it holds now are kept for Touched and moved. Only once the file
// is written, so a task whose new file failed is not taken for moved
// (its files are carried only where it is).
func (s *Store) note(path string, old, tasks []*Task) {
	t := &s.touched
	if t.was == nil {
		t.was, t.now, t.rels = map[string]map[Owner]*Task{}, map[string]map[Owner]*Task{}, map[string][]string{}
	}
	rel, _ := s.relOf(path)
	owner, _ := s.FileOwner(rel)
	if !slices.Contains(t.owners, owner) {
		t.owners = append(t.owners, owner)
	}
	add := func(id string) {
		if t.was[id] == nil {
			t.was[id], t.now[id] = map[Owner]*Task{}, map[Owner]*Task{}
			t.order = append(t.order, id)
		}
		if !slices.Contains(t.rels[id], rel) {
			t.rels[id] = append(t.rels[id], rel)
		}
	}
	for _, x := range old {
		add(x.ID)
		if t.was[x.ID][owner] == nil {
			t.was[x.ID][owner] = x
		}
	}
	for _, x := range tasks {
		add(x.ID)
		t.now[x.ID][owner] = x
	}
}

// moved: the tasks the write in progress filed under another owner, or
// first filed at all, in the order it came to them (Moved); it forgets
// nothing (Touched does).
func (s *Store) moved() []Moved {
	var out []Moved
	for _, id := range s.touched.order {
		switch lost, gained := s.touched.sides(id); {
		case len(gained) == 0:
		case len(lost) == 0:
			out = append(out, Moved{ID: id, To: gained[0], New: true})
		default:
			out = append(out, Moved{ID: id, From: lost[0], To: gained[0]})
		}
	}
	return out
}

// Touched: the ids of the tasks the write in progress changed so far, in
// the order it came to them, and forgets them (for its commit): a task it
// made, deleted, changed (Same) or filed under another owner (its files'
// owners: the owner is in no file, so Same can't tell),
// wherever it is kept now; not one that only moved between one owner's
// files (a month's archive) or whose file was written for another's sake.
func (s *Store) Touched() []string { return s.touches().IDs() }

// touches: Touched, each task with the rels of its files (Touches).
func (s *Store) touches() Touches {
	t := s.touched
	s.touched = touchedTasks{}
	var out Touches
	for _, id := range t.order {
		if t.changed(id) {
			out = append(out, Touch{ID: id, Rels: t.rels[id]})
		}
	}
	return out
}

// Hold: the write in progress (under Lock) is about to change task files or
// registries: readers wait from here until Release, so that they see every
// file of the write or none. Every write of the store's takes it itself;
// code that writes a task file on its own (taskfiles.Write) calls it first.
// Without Lock (a command without a running Zonewiki, a test) there is no write
// in progress to hold it for.
func (s *Store) Hold() {
	if s.locked && !s.held {
		s.view.Lock()
		s.held = true
	}
}

// Release: the files of the write in progress (under Lock) are written:
// readers go on. Before a commit, which no reader has to wait for; Unlock
// does it at the latest.
func (s *Store) Release() {
	if s.held {
		s.held = false
		s.view.Unlock()
	}
}

// ---- whose files ----

// Owners: whose task files user reads and writes: the shared ones where
// they read them (Shared) and their own and those of the groups they are
// in.
func (s *Store) Owners(user asker.Asker) []Owner {
	if s.NoTasks != nil && s.NoTasks(user) {
		return nil
	}
	var out []Owner
	if s.Shared == nil || user.Name == Everyone.Name || s.Shared(user) {
		out = append(out, taskmodel.SharedOwner())
	}
	if s.Private(user) {
		out = append(out, taskmodel.UserOwner(user.Name))
	}
	if s.Spaces != nil && user.Name != Everyone.Name {
		out = append(out, spaceOwners(user.Name, s.Spaces(user))...)
	}
	return append(out, s.groupOwners(user)...)
}

// spaceOwners: the owners of the user name's private spaces spaces.
func spaceOwners(name string, spaces []string) []Owner {
	var out []Owner
	for _, sp := range spaces {
		out = append(out, taskmodel.PrivateSpaceOwner(name, sp))
	}
	return out
}

// groupOwners: the owners of the groups user reads and writes.
func (s *Store) groupOwners(user asker.Asker) []Owner {
	if s.Groups == nil {
		return nil
	}
	var out []Owner
	for _, g := range s.Groups(user) {
		out = append(out, taskmodel.SpaceOwner(g))
	}
	return out
}

// EveryOwner: the owners of every task list, for what is done over all of
// them (the yearly archive, a rename's links, the search index).
func (s *Store) EveryOwner() []Owner {
	out := []Owner{taskmodel.SharedOwner()}
	for _, u := range s.Users() {
		out = append(out, taskmodel.UserOwner(u))
		if s.EverySpace != nil {
			out = append(out, spaceOwners(u, s.EverySpace(u))...)
		}
	}
	return append(out, s.groupOwners(Everyone)...)
}

// eachOwner: the tasks list gives for each of owners, marked as theirs
// (Task.Owner), in that order.
func eachOwner(owners []Owner, list func(owner Owner) []*Task) []*Task {
	out := []*Task{}
	for _, o := range owners {
		for _, t := range list(o) {
			t.Owner = o
			out = append(out, t)
		}
	}
	return out
}
