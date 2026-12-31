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
	"zonewiki/internal/commitwords"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/router"
	"zonewiki/internal/storage"
)

// Landing: what a content write hands over: its files on disk (Paths),
// or the write itself (Writes, Expect, Draft: storage.Landing's), or
// both: files written above the store (the import's uploads, until
// B6.2b) committed with the writes, never taken back (gitstore's
// Options.Also); never with Draft.
// Open to tests and their helpers alone, which land a test's pages or stop
// a landing.
//
//zone:door main_test wikitest storetest accesstest
type Landing struct {
	User    string              // whom the commit names ("": Zonewiki itself)
	Message commitwords.Subject // the commit's message, said with commitwords' words
	Paths   []string            // every path the write touched: written, both ends of a move, removed
	Quiet   bool                // tells nobody of the names its pages hold (an import brings text written elsewhere)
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
	Restores   bool // its texts are older ones brought back, or go over one its user may not have seen (storage.Landing's Restores)
	// Also: files in place already, uncommitted (a draft's text, one
	// written by hand), committed as they are with the Writes, or alone,
	// under CommitMu (storage.Landing's Also), as paths; never with Draft.
	Also []string
	Keep bool     // a text kept for the write after it: on disk before Land answers (storage.Landing's Keep)
	also []string // Paths' and Also's rels, as the git store is handed them
}

// Step: a named point of a write, where a test (Steps) may stop it.
//
//zone:door main_test wikitest accesstest
type Step = storage.Step

// The steps, as storage names them.
const (
	StepWrite = storage.StepWrite
	StepSync  = storage.StepSync
	// StepCommit: the write placed and synced, its commit not yet made. Open
	// to the test helpers alone, which stop a landing there or refuse its
	// commit.
	//
	//zone:door wikitest accesstest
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
// disk, and the rest is the same; Paths beside Writes go into the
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
// Open to the test helpers alone, which put a test's files in its wiki.
//
//zone:door wikitest storetest accesstest
func (st *Store) Land(l Landing) (sha string, err error) {
	d, err := st.LandWrites(context.Background(), l)
	return string(d.Version), err
}

// LandWrites: Land, with what the git store says it did (storage.Landed).
// A Landing the store refuses for now (ErrBusy) is handed in again, up to
// landBusyTries times, unless anything of it was placed (ErrNotCommitted,
// which wins over an ErrBusy it wraps: never handed in again); one whose
// adds (a write expected not to be there) the wiki has no room for
// (CheckRoom) is refused before the store is asked, unless it AsksNoRoom;
// one whose files lie in two of the wiki's stores before that
// (storeFor: storage.ErrAcrossStores, nothing written, no draft noted,
// no hook told), and so one in a store that isn't there: closed, not
// made yet (absentErr), or none of the wiki's. No landing makes a store.
// l.Placing is called by the store, as storage.Landing's: at most once in
// all (an ErrBusy try never called it), its func once after it. A
// version names the co-writers of the drafts it takes in (coWriterLines);
// where they can't be read nothing is written.
//
// A landing in a store an open space's deletion holds back is refused first
// (spaceWaits); a sequence asks that once, its parts land by landWrites.
// Open to the test helpers alone, which put a test's files in its wiki.
//
//zone:door accesstest
func (st *Store) LandWrites(ctx context.Context, l Landing) (storage.Landed, error) {
	if err := st.spaceWaits(l); err != nil {
		oplog.Logf("commit %q: %v", l.Message, err)
		return storage.Landed{}, err
	}
	d, err := st.landWrites(ctx, l)
	return d, untouched(err)
}

// landWrites: LandWrites, but for spaceWaits; one in a store that isn't there
// to write to now fails with the store's own error (storage.ErrStoreAway),
// no refusal, and so one refused for a marked file (storage.MarkedError): a
// sequence's later part mustn't say that nothing was written.
func (st *Store) landWrites(ctx context.Context, l Landing) (d storage.Landed, err error) {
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
	l.also = also
	key, err := st.landingStore(&l, l.storage())
	if err != nil {
		return storage.Landed{}, err
	}
	if !l.AsksNoRoom {
		if err := st.CheckRoom(addedBytes(l)); err != nil {
			return storage.Landed{}, err
		}
	}
	ld, err := st.lander(&l, key)
	if err != nil {
		return storage.Landed{}, err
	}
	sl := l.storage()
	return landTried(func() (storage.Landed, error) { return ld.Land(ctx, sl) })
}

// landTried: land, run again while the store answers ErrBusy, at most
// landBusyTries times, unless anything of it was placed (ErrNotCommitted).
func landTried(land func() (storage.Landed, error)) (d storage.Landed, err error) {
	for try := 1; ; try++ {
		d, err = land()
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
	if strings.TrimSpace(string(l.Message)) == "" {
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
func coWritersAdded(message commitwords.Subject, rel, author string, writers, names, lines []string) ([]string, []string) {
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
	return storage.Landing{User: l.User, Email: email, Message: string(l.Message), Quiet: l.Quiet, Writes: l.Writes, Expect: l.Expect, Draft: l.Draft, Also: l.also, Keep: l.Keep, Restores: l.Restores, Placing: l.Placing}
}

// lander: the store key of the wiki's pages (OpenPages' router),
// landing as l: the git store of its repository with l.also (l.Paths'
// and l.Also's rels) committed along, seen with the wiki's names
// (router.Rels); a store openStore names lands no files written on disk
// (Paths, or an Also rel that is a file in the wiki's folder: refused,
// nothing written), and takes in its own drafts' rels (Also: what it
// holds uncommitted). An error where OpenPages hasn't opened it (no name
// rules to hold the writes to), and router.ErrGone where key left the
// table since the landing was told its store (storeFor): never "not
// there".
func (st *Store) lander(l *Landing, key router.Key) (storage.Lander, error) {
	st.pageStore.Lock()
	r, open := st.pageStore.router, st.pageStore.data == st.Cfg.Data
	st.pageStore.Unlock()
	if r == nil || !open {
		return nil, fmt.Errorf("the pages' store isn't open for %s: nothing written", st.Cfg.Data)
	}
	e, err := r.Store(key)
	switch {
	case errors.Is(err, storage.ErrNotExist): // Store's word for a key not listed, for no other
		oplog.Logf("the store %q left the wiki before a landing in it", key)
		return nil, fmt.Errorf("%w: nothing written", router.ErrGone)
	case err != nil:
		return nil, err
	}
	switch s := e.Raw.(type) {
	case *gitstore.Store:
		return e.Rels.Store(s.With(st.gitOptions(l, key))), nil
	case diskless:
		if err := st.noneOnDisk(l, l.also); err != nil {
			return nil, err
		}
		return s, nil
	}
	return nil, fmt.Errorf("the pages' store of %s lands nothing: nothing written", st.Cfg.Data)
}

// storeFor: the one of the wiki's stores every rel of l lies in
// (router.For, over the layout and the stores the repositories are told
// of: no store opened, none asked); where they lie in two, refused as
// the wiki says it (pagefiles.AcrossStores: storage.ErrAcrossStores to
// errors.Is, nothing written); storage.ErrBadName for a rel in none, but
// why where its store is closed or not made yet (absentErr).
func (st *Store) storeFor(l storage.Landing) (router.Key, error) {
	key, err := router.New(st.StoreOf, st.routerKeys(), nil, storage.NameRules{}).WithAbsent(st.absentErr).For(l)
	return key, pagefiles.AcrossStores(err)
}

// awayNow: err, storeFor's, as storage.ErrStoreAway where the store isn't
// made yet, is closed, or can't be told; a change across stores, and a rel
// in none, as they are.
func awayNow(err error) error {
	if errors.Is(err, storage.ErrAcrossStores) || errors.Is(err, storage.ErrBadName) {
		return err
	}
	return away(err)
}

// awayRefused: err as its writer is told it where it is
// storage.ErrStoreAway (pagefiles.StoreAway: neither the store nor why);
// the log says both. Any other as it is. Only where nothing was written.
func awayRefused(err error) error {
	if errors.Is(err, storage.ErrStoreAway) {
		oplog.Logf("a write refused: %v", err)
	}
	return pagefiles.StoreAway(err)
}

// MarkedError: a write refused, nothing written, as git takes nothing of Rel (a
// wiki rel), a file it takes away or goes over unseen (storage.MarkedError). Its words name none, as its user may not see where it
// lies (access's IgnoredSaid names it).
type MarkedError struct {
	Rel       string
	Untracked bool // no mark: git holds nothing of it (storage.MarkedError)
}

// Error: the refusal's words.
func (e *MarkedError) Error() string { return e.Unwrap().Error() }

// Unwrap: the refusal, for refusal.RefusalOf.
func (e *MarkedError) Unwrap() error {
	if e.Untracked {
		return refusal.RefuseAs(refusal.RefusedConflict, msgUntracked)
	}
	return refusal.RefuseAs(refusal.RefusedConflict, msgMarked)
}

// untouched: err, a landing's that wrote nothing where it is one of these, as
// its writer is told it: a MarkedError of a storage.MarkedError, and
// pagefiles.StoreAway's. Any other as it is.
func untouched(err error) error {
	if marked := (*storage.MarkedError)(nil); errors.As(err, &marked) {
		return &MarkedError{Rel: marked.Rel, Untracked: marked.Untracked}
	}
	return pagefiles.StoreAway(err)
}

// landingStore: the store a lands in (storeFor), l's message set as it
// lands there (otherStoresNamed); l is a's Landing, a its files told.
func (st *Store) landingStore(l *Landing, a storage.Landing) (router.Key, error) {
	key, err := st.storeFor(a)
	if err != nil {
		return "", awayNow(err)
	}
	message, err := st.otherStoresNamed(l.Message, key, landedRels(a))
	if err != nil {
		return "", err
	}
	l.Message = message
	return key, nil
}

// landedRels: the rels a writes, moves from or commits: the files its
// message may name as its own (place.OwnWords).
func landedRels(a storage.Landing) []string {
	rels := slices.Clone(a.Also)
	for _, w := range a.Writes {
		rels = append(rels, w.Rel)
		if w.From != "" {
			rels = append(rels, w.From)
		}
	}
	return rels
}

// otherStoresNamed: the write rule (design-4 4.1, design-9 open point
// 3c): message, landing in the store key, as it lands. Where it names a
// rel of another store on a wiki a test split (otherStoresRefused), an
// error, before anything is written: Zonewiki's own words never do.
// Else each path in it of a place the settings name other than key's
// store (people's Settings.Names: a space made or not yet written, a
// user's private space or folder), trailers too (the Source trailer
// among them), and each URL holding an address of one, replaced as the
// read side shows it to who sees key's store alone
// (place.HideOtherStores), the log naming the places, not
// the words; so a summary that names another space's page lands as "a
// private page", with nothing after it on its line (a page's name may
// hold anything; but for a word inside the name of one of files, the
// commit's own), and the history of key, a clone of it too, names none.
// A word of no place the settings name ("client/server", a trailer's
// "claude/web") lands as written. Where the settings can't tell the
// places (registryError) and a word needs judging, an error: nothing
// lands raw. On a store that keeps every space (StoreOf's
// place.KeptWholeOf: SQLite), message
// as it is: there is no other store, and the doors hide per reader what
// it names (pages.CommitSaid).
func (st *Store) otherStoresNamed(message commitwords.Subject, key router.Key, files []string) (commitwords.Subject, error) {
	if err := st.otherStoresRefused(message, key); err != nil {
		return "", err
	}
	if openStore != nil {
		return message, nil
	}
	s := st.Settings()
	unjudged := registryError(s)
	names := func(k string) bool { return unjudged != nil || s.Names(k) }
	landed, hidden := place.HideOtherStores(string(message), string(key), files, names)
	if len(hidden) > 0 && unjudged != nil {
		// Not the message: it may name the very paths it can't judge.
		return "", fmt.Errorf("a commit in the store %q: %w, so whether its message names another's path can't be told: nothing written", key, unjudged)
	}
	for _, at := range hidden {
		oplog.Logf("commit in the store %q: a path of %q replaced", key, at)
	}
	return commitwords.Subject(landed), nil
}

// otherStoresRefused: the error where the wiki refuses message, landing
// in the store key, for naming a rel of another store
// (place.OtherStoresWords): a wiki a test split
// (namesRefused) into more than one store; nil anywhere else.
func (st *Store) otherStoresRefused(message commitwords.Subject, key router.Key) error {
	st.repos.Lock()
	several, refused := len(st.repos.keys) > 1, st.repos.namesRefused
	st.repos.Unlock()
	if !several || !refused {
		return nil
	}
	words := place.OtherStoresWords(string(message), string(key))
	if len(words) == 0 {
		return nil
	}
	return fmt.Errorf("commit %q in the store %q names %q, a rel of the store %q: another store's name, nothing written",
		message, key, words[0].Word, words[0].Store)
}

// landPaths: Land of files on disk (l.Paths), as the git store of
// their repository lands them (gitstore.LandPaths), in the rels inside
// it, what it landed said in the wiki's (router.Rels); paths in two
// repositories are refused (storeFor), nothing synced, and so is a
// store the way to whose folder is refused (storeWay: a link on it, as
// Router.Store refuses every other landing); a store
// openStore names keeps no files on disk: refused, not written. A path
// outside the wiki is an error, before anything is synced.
func (st *Store) landPaths(l Landing) (storage.Landed, error) {
	if openStore != nil {
		return storage.Landed{}, fmt.Errorf("commit %q: files on disk don't land in this wiki's store: not written", l.Message)
	}
	rels, err := st.pathRels(l.Message, l.Paths)
	if err != nil {
		return storage.Landed{}, err
	}
	key := router.Key("")
	if len(rels) > 0 {
		if key, err = st.landingStore(&l, storage.Landing{Message: string(l.Message), Also: rels}); err != nil {
			return storage.Landed{}, err
		}
	}
	if err := st.storeWay(key); err != nil {
		return storage.Landed{}, fmt.Errorf("commit %q: %w", l.Message, err)
	}
	rs := router.RelsOf(key)
	inner := make([]string, len(rels))
	for i, rel := range rels {
		inner[i], _ = rs.Inner(rel) // storeFor: each is key's
	}
	o := st.gitOptions(&l, key)
	d, err := gitstore.LandPaths(&o, st.repoOf(key).dir(), l.storage(), inner)
	return rs.Out(d), err
}

// pathRels: paths, of a Landing with message, as rels of the wiki; an
// error for one outside it.
func (st *Store) pathRels(message commitwords.Subject, paths []string) ([]string, error) {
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

// gitOptions: what the git store of the repository of key, r, lands
// with: r's git (none where the wiki keeps no history), the wiki's one
// CommitMu (a landing in any repository waits for a commit or a pack's
// removal in any other: repos.go), r's drafts and its answer to
// NoRepository, the wiki's aside folder (asideDir), the sync setting,
// the commit's author, and the hooks, told of each landing in the
// wiki's rels (router.RelsOf): the steps (landStep) and what a version
// does (landed, of r), each told of l as Steps hears it (nil: the
// Landing the store hands on).
func (st *Store) gitOptions(l *Landing, key router.Key) gitstore.Options {
	r := st.repoOf(key)
	o := gitstore.Options{CommitLock: &st.CommitMu, Drafts: &r.drafts, Sync: st.Cfg.Sync, Author: commitAuthor,
		NoRepository: r.noRepositoryOf(r.dir()), Aside: st.asideDir(), Space: string(key),
		SyncWhole: func() error { return r.gitRepo().SyncWhole() }, KeptUnsynced: &r.keptUnsynced, NoteClosed: r.syncNoteSoon, NoteUnsure: &r.noteUnsure,
		Hooks: router.RelsOf(key).Hooks(storage.Hooks{
			Landed: func(sl storage.Landing, d storage.Landed) { st.landed(r, asStore(l, sl), d) },
			Step:   func(step storage.Step, sl storage.Landing) error { return st.landStep(step, asStore(l, sl)) },
		})}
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
	return Landing{User: sl.User, Message: commitwords.Subject(sl.Message), Quiet: sl.Quiet, Writes: sl.Writes, Expect: sl.Expect, Draft: sl.Draft}
}

// commitAuthor: git's --author for user (versionAuthor). For Zonewiki
// itself ("") it is named too, never left to git, which takes the name
// from the environment or a config: under another name the commit would
// pass as made by hand (pages.AsWritten).
func commitAuthor(user string) string {
	name, email := versionAuthor(user)
	if name == "" {
		name, email = AppName, history.OwnEmail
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
	key := storage.StoreKey("")
	if r != nil {
		key = r.key
	}
	c := Commit{User: l.User, Sha: storage.VersionAt{Store: key, ID: d.Version}, Parent: storage.VersionAt{Store: key}, Changed: d.Changed, Tells: d.Tells}
	if d.Tells {
		c.Parent.ID = d.Parent
	}
	st.Committed(c)
}

// landStep: what the fault point of a build for the fault matrix
// (atomicfile.Fault), then the test's stop (Steps), says of l at step; nil
// without either.
func (st *Store) landStep(step Step, l Landing) error {
	if err := atomicfile.Fault(string(step), string(l.Message)); err != nil {
		return err
	}
	if st.Steps == nil {
		return nil
	}
	return st.Steps(step, l)
}
