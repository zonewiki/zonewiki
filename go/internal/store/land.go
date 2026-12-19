// A content write's way into the wiki (Land): its files handed to the git
// store (or the store openStore names, which lands no files on disk),
// which places them, syncs their folders, commits them and tells the
// commit's hook, with a test's stop between the steps (Steps); or,
// for a write whose files are on disk already (Paths), the same from the
// folders' sync on.

package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// Landing: what a content write hands over: its files on disk (Paths),
// or the write itself (Writes, Expect, Draft: storage.Landing's), or
// both: files written above the store (the import's uploads, until
// B6.2b) committed with the writes, never taken back (gitstore's
// Options.Also); never with Draft.
type Landing struct {
	User    string   // whom the commit names ("": Zonewiki itself)
	Message string   // the commit's message, said with commitwords' words
	Paths   []string // every path the write touched: written, both ends of a move, removed
	Quiet   bool     // tells nobody of the names its pages hold (an import brings text written elsewhere)
	// Writes, Expect, Draft, Placing: as storage.Landing's, placed by the
	// git store (gitstore.Land); Placing only by a Landing it places
	// (Writes, Expect, Draft or Also), never by one of Paths alone.
	Writes  []storage.Write
	Expect  []storage.Expect
	Draft   bool
	Placing func() (placed func())
	// AsksNoRoom: no room asked for its adds (CheckRoom): a write that
	// brings back what history held (an undo, a restore of a version or
	// of a deleted page), as a restore is never refused for room, and a
	// task write (an edit: a close or a move makes a file, never refused).
	AsksNoRoom bool
	// Also: files in place already, uncommitted (a draft's text, one
	// written by hand), committed as they are with the Writes, or alone,
	// under CommitMu (storage.Landing's Also), as paths; never with Draft.
	Also []string
	also []string // Paths' and Also's rels, as the git store is handed them
}

// Step: a named point of a write, where a test (Steps) may stop it.
type Step = storage.Step

// The steps, as storage names them.
const (
	StepWrite  = storage.StepWrite
	StepSync   = storage.StepSync
	StepCommit = storage.StepCommit
	StepTell   = storage.StepTell
)

// landBusyTries: how many times Land hands a Landing in that the store
// answered ErrBusy (nothing written) before it says so.
const landBusyTries = 3

// Land makes the write durable and committed, and tells who is to be told.
// Its folders are synced (where ZONE_SYNC is on: Config.Sync) before git is
// asked, also in a wiki without git, where the write then counts as one
// (usage.go) and nothing is committed. Then the paths, and only they, are
// staged and committed together as l.User's, the committer always
// Zonewiki, one commit at a time (CommitMu, the git store's commit lock):
// another's add between this add and its commit would go into this commit,
// in this user's name. Whatever else is staged (a git add by hand on the
// host) stays staged, out of this commit. A path neither on disk nor in git
// (the old name of a page never committed) has nothing to commit; nothing
// to commit at all is no error. Under the same CommitMu the commit's hook
// runs (Committed), which tells who the commit's pages name anew unless l
// is Quiet.
//
// With Writes the git store places them first (gitstore.Land: all or
// none, an Expect that doesn't hold refusing them), and the sync, the
// commit and the hook run under CommitMu; with Paths the files are on
// disk, and the sync and the steps sync and commit run before it, as they
// did before Land took the writes; Paths beside Writes go into the
// writes' commit, under CommitMu, and are never taken back. A Writes failure after they are placed
// is storage.ErrNotCommitted (pagefiles.WrittenAnyway); one before says
// nothing was written (storage's Lander).
//
// sha is the commit, "" when no commit was made or git didn't name it;
// only err says whether Land failed. A failure (a sync the disk refused,
// a stale index.lock, a hook that refuses) is logged and returned: what
// was written stays, in the Uncommitted list, l.User's drafts, so a later
// commit still names them.
//
// A test's stop (Steps) at sync or commit is such a failure; at tell git
// has committed: the drafts are forgotten and the commit counted, only
// the hook is skipped, the stop logged and nil returned.
func (st *Store) Land(l Landing) (sha string, err error) {
	d, err := st.LandWrites(context.Background(), l)
	return string(d.Version), err
}

// LandWrites: Land, with what the git store says it did (storage.Landed).
// A Landing the store refuses for now (ErrBusy) is handed in again, up to
// landBusyTries times, unless anything of it was placed (ErrNotCommitted,
// which wins over an ErrBusy it wraps: never handed in again); one whose
// adds (a write expected not to be there) the wiki has no room for
// (CheckRoom) is refused before the store is asked, unless it AsksNoRoom.
// l.Placing is called by the store, as storage.Landing's: at most once in
// all (an ErrBusy try never called it), its func once after it. A
// version names the co-writers of the drafts it takes in (coWriterLines);
// where they can't be read nothing is written.
func (st *Store) LandWrites(ctx context.Context, l Landing) (d storage.Landed, err error) {
	message := l.Message
	defer func() {
		if err != nil {
			oplog.Logf("commit %q: %v", message, err)
		}
	}()
	lines, err := st.coWriterLines(l)
	if err != nil {
		return storage.Landed{}, err
	}
	l.Message = history.WithTrailers(l.Message, lines)
	if !l.places() {
		return st.landPaths(l)
	}
	if l.Draft && len(l.Paths)+len(l.Also) > 0 {
		return storage.Landed{}, errors.New("a draft with files written (Paths, Also): refused, nothing written")
	}
	also, err := st.pathRels(l.Message, append(slices.Clip(l.Paths), l.Also...))
	if err != nil {
		return storage.Landed{}, err
	}
	if !l.AsksNoRoom {
		if err := st.CheckRoom(addedBytes(l)); err != nil {
			return storage.Landed{}, err
		}
	}
	ld, err := st.lander(&l, also)
	if err != nil {
		return storage.Landed{}, err
	}
	sl := l.storage()
	for try := 1; ; try++ {
		d, err = ld.Land(ctx, sl)
		if !errors.Is(err, storage.ErrBusy) || errors.Is(err, storage.ErrNotCommitted) || try == landBusyTries {
			return d, err
		}
	}
}

// coWriterLines: the Co-authored-by trailer lines for l's message
// (history.WithTrailers), one for every writer of the drafts of the rels
// it writes or commits (Writes, Paths, Also) other than its author
// (versionAuthor, so a visitor is named as the history names them), each
// once, in the order the drafts name them; none for a draft (no version)
// or where no other wrote. The one place a co-writer is named. An error
// where a draft can't be read, a path is outside the wiki, or the message
// is empty (git would take the first trailer for its subject; refused
// without a history too): the landing is refused, nothing written, never
// a version without its co-writers.
//
// Read before the store's commit lock, as the store's join of a draft's
// writers is decided under it: sound because every page write holds the
// pages lock (pages' LandFiles and CommitThere check it held), and a task
// commit takes it before the task files' lock, so no write joins a draft
// between this read and the commit. A Write's From (where a move takes
// it from) is not read: a moved page's draft is committed before the
// move (Paths name both ends of a move, and both are read).
func (st *Store) coWriterLines(l Landing) ([]string, error) {
	if l.Draft {
		return nil, nil
	}
	if strings.TrimSpace(l.Message) == "" {
		return nil, errors.New("a version without a message: refused, nothing written")
	}
	rels, err := st.pathRels(l.Message, append(slices.Clip(l.Paths), l.Also...))
	if err != nil {
		return nil, err
	}
	for _, w := range l.Writes {
		rels = append(rels, w.Rel)
	}
	author, _ := versionAuthor(l.User)
	var names, lines []string
	for _, rel := range rels {
		draft, err := st.Draft(rel)
		if err != nil {
			return nil, fmt.Errorf("commit %q: who wrote %s's draft can't be read, so its co-writers can't be named: nothing written: %w", l.Message, rel, err)
		}
		names, lines = coWritersAdded(l.Message, rel, author, draft.Writers, names, lines)
	}
	return lines, nil
}

// coWritersAdded: names and their trailer lines with each of writers
// added (versionAuthor's name) that is not author, not named yet, and a
// name coWriterNamed takes; one it doesn't take is logged, never named.
func coWritersAdded(message, rel, author string, writers, names, lines []string) ([]string, []string) {
	for _, w := range writers {
		name, _ := versionAuthor(w)
		switch {
		case name == "" || name == author || slices.Contains(names, name):
		case !coWriterNamed(name):
			oplog.Logf("commit %q: %s's draft names a writer no user could be called, not named a co-writer: %q", message, rel, name)
		default:
			names, lines = append(names, name), append(lines, storage.CoWriterTrailer(name))
		}
	}
	return names, lines
}

// coWriterNamed: whether name is one a user may be called
// (place.UserNameRE) whose trailer the history reads back as that one
// co-writer: a name that would forge a trailer of another (a newline
// in it) is never written.
func coWriterNamed(name string) bool {
	return place.UserNameRE.MatchString(name) &&
		slices.Equal(history.CommitMarkOfMessage("x\n\n"+storage.CoWriterTrailer(name)).With, []string{name})
}

// places: l is the git store's to place or commit under its lock
// (gitstore.Land): it writes, expects, is a draft or commits Also; else
// it lands files on disk (Paths) as they did before.
func (l Landing) places() bool {
	return len(l.Writes) > 0 || len(l.Expect) > 0 || l.Draft || len(l.Also) > 0
}

// addedBytes: the bytes of l's texts and bodies (their Size) written
// where nothing is to be (an Expect of the zero stamp).
func addedBytes(l Landing) int64 {
	var n int64
	for _, w := range l.Writes {
		for _, e := range l.Expect {
			switch {
			case e.Rel != w.Rel || !e.At.IsZero():
			case w.Text != nil:
				n += int64(len(*w.Text))
			case w.Body != nil:
				n += w.Size
			}
		}
	}
	return n
}

// storage: l as the store is handed it, with its author's address
// (versionAuthor).
func (l Landing) storage() storage.Landing {
	_, email := versionAuthor(l.User)
	return storage.Landing{User: l.User, Email: email, Message: l.Message, Quiet: l.Quiet, Writes: l.Writes, Expect: l.Expect, Draft: l.Draft, Also: l.also, Placing: l.Placing}
}

// lander: the store of the wiki's pages (OpenPages'), landing as l: the
// git store with also (l.Paths' and l.Also's rels) committed along; a
// store openStore names lands no files written on disk (Paths, or an Also
// rel that is a file in the wiki's folder: refused, nothing written), and
// takes in its own drafts' rels (Also: what it holds uncommitted).
// An error where OpenPages hasn't opened it (no name rules to hold the
// writes to).
func (st *Store) lander(l *Landing, also []string) (storage.Lander, error) {
	st.pageStore.Lock()
	pages, open := st.pageStore.pages, st.pageStore.data == st.Cfg.Data
	st.pageStore.Unlock()
	switch s := pages.(type) {
	case *gitstore.Store:
		if open {
			l.also = also
			return s.With(st.gitOptions(l, st.repoOf(""))), nil
		}
	case diskless:
		if !open {
			break
		}
		if err := st.noneOnDisk(l, also); err != nil {
			return nil, err
		}
		l.also = also
		return s, nil
	}
	return nil, fmt.Errorf("the pages' store isn't open for %s: nothing written", st.Cfg.Data)
}

// landPaths: Land of files on disk (l.Paths), as the git store lands
// them (gitstore.LandPaths); a store openStore names keeps no files on
// disk: refused, not written. A path outside the wiki is an error, before
// anything is synced.
func (st *Store) landPaths(l Landing) (storage.Landed, error) {
	if openStore != nil {
		return storage.Landed{}, fmt.Errorf("commit %q: files on disk don't land in this wiki's store: not written", l.Message)
	}
	rels, err := st.pathRels(l.Message, l.Paths)
	if err != nil {
		return storage.Landed{}, err
	}
	o := st.gitOptions(&l, st.repoOf(""))
	return gitstore.LandPaths(&o, st.Cfg.Data, l.storage(), rels)
}

// pathRels: paths, of a Landing with message, as rels of the wiki; an
// error for one outside it.
func (st *Store) pathRels(message string, paths []string) ([]string, error) {
	rels := make([]string, 0, len(paths))
	for _, p := range paths {
		rel, ok := st.WikiRel(p)
		if !ok || rel == ".." || strings.HasPrefix(rel, "../") {
			return nil, fmt.Errorf("commit %q: %s is outside the wiki", message, p)
		}
		rels = append(rels, rel)
	}
	return rels, nil
}

// gitOptions: what the git store of the repository r lands with: r's
// git (none where the wiki keeps no history), the wiki's one CommitMu (a
// landing in any repository waits for a commit or a pack's removal in
// any other: repos.go), r's drafts and its answer to NoRepository, the
// wiki's aside folder (asideDir), the sync setting, the commit's author,
// and the hooks: the steps (landStep) and what a version does (landed),
// each told of l as Steps hears it (nil: the Landing the store hands on).
func (st *Store) gitOptions(l *Landing, r *repo) gitstore.Options {
	o := gitstore.Options{CommitLock: &st.CommitMu, Drafts: &r.drafts, Sync: st.Cfg.Sync, Author: commitAuthor,
		NoRepository: r.noRepositoryOf(r.dir()), Aside: st.asideDir(),
		Hooks: storage.Hooks{
			Landed: func(sl storage.Landing, d storage.Landed) { st.landed(r, asStore(l, sl), d) },
			Step:   func(step storage.Step, sl storage.Landing) error { return st.landStep(step, asStore(l, sl)) },
		}}
	if st.Cfg.Caps.History {
		o.Git = r
	} else {
		o.NoHistory = true
	}
	return o
}

// asStore: the Landing Steps hears: l, or sl's where there is none.
func asStore(l *Landing, sl storage.Landing) Landing {
	if l != nil {
		return *l
	}
	return Landing{User: sl.User, Message: sl.Message, Quiet: sl.Quiet, Writes: sl.Writes, Expect: sl.Expect, Draft: sl.Draft}
}

// commitAuthor: git's --author for user (versionAuthor); "" for
// Zonewiki itself.
func commitAuthor(user string) string {
	name, email := versionAuthor(user)
	if name == "" {
		return ""
	}
	return name + " <" + email + ">"
}

// versionAuthor: the author of user's version, its name and address
// (history.AuthorEmail): a public wiki's visitor has no name
// (people.VisitorAuthor); none for Zonewiki itself.
func versionAuthor(user string) (name, email string) {
	if user == Visitor {
		user = people.VisitorAuthor
	}
	if user == "" {
		return "", ""
	}
	return user, history.AuthorEmail(user)
}

// landed: what a Land the store made does (the git store's under
// CommitMu): counted (usageCommit); where it keeps a history, the git
// store's pack of r, the repository landed in, started when it is time
// (packSoon; r nil: another store's landing) and, on any store, the
// hook Committed told (telling, unless l is Quiet, with HEAD before
// it as its parent) unless the step tell stops it (landStep: logged, the
// commit stands).
func (st *Store) landed(r *repo, l Landing, d storage.Landed) {
	st.usageCommit(l.Message, d.Changed)
	if !st.Cfg.Caps.History {
		return
	}
	if openStore == nil && r != nil {
		r.packSoon() // the git store's own; another store keeps its file itself
	}
	if err := st.landStep(StepTell, l); err != nil {
		oplog.Logf("commit %q: %s stopped before its hook: %v", l.Message, d.Version, err)
		return
	}
	parent := ""
	if d.Tells {
		parent = string(d.Parent)
	}
	st.Committed(Commit{User: l.User, Sha: string(d.Version), Parent: parent, Changed: d.Changed, Tells: d.Tells})
}

// landStep: what the fault point of a build for the fault matrix
// (atomicfile.Fault), then the test's stop (Steps), says of l at step; nil
// without either.
func (st *Store) landStep(step Step, l Landing) error {
	if err := atomicfile.Fault(string(step), l.Message); err != nil {
		return err
	}
	if st.Steps == nil {
		return nil
	}
	return st.Steps(step, l)
}
