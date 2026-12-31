// Land in the git store (storage.Lander), in the steps of the B6.1 design
// (docs/spec/rendering.md, How a page write is made): the names checked;
// each text staged beside its place, holding no lock; under the commit
// lock the sync that is due (syncDue) made, which removals git tracks
// asked, each Expect looked at, each old file set aside (aside.go), the
// writes placed in order and all of them taken back on a failure, the
// folders the removals emptied taken away; then the folders synced, git's
// commit (commit.go), the drafts and the hook, and the aside folder taken
// away.

package gitstore

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// Options: what the git store is handed beside its folder and rules for
// its Land.
type Options struct {
	Hooks storage.Hooks
	// Git: git run in the wiki's repository (the wiki's store); nil with
	// NoHistory: no history is kept, nothing is committed. Nil without it:
	// Land refuses (a store opened only to be read).
	Git       Git
	NoHistory bool
	// CommitLock: one Land's version at a time, the lock shared with what
	// else commits (the wiki's store's CommitMu); nil: the store's own.
	CommitLock *sync.Mutex
	// Drafts: who wrote what is uncommitted; nil: nobody is noted.
	Drafts Drafts
	// Sync: each text synced before it is placed, the folders after
	// (ZONE_SYNC).
	Sync bool
	// SyncWhole: all of the repository on disk, for a landing that Keeps a
	// text, before a write where KeptUnsynced says so (syncKept), and before
	// a landing's line where the saved note's last one is open (noteSaved);
	// nil: such a landing fails where Sync is.
	SyncWhole func() error
	// KeptUnsynced: a commit that took in a text which lay there already (of
	// a landing with Also, or that Keeps, or whose files were changed by
	// hand before git read them), or a person's that took a landing's files
	// in before its own commit (syncNext), isn't known to be on disk, so the next Land
	// with writes asks SyncWhole before it places any, and is refused where
	// that fails: one for all of the repository's landings, under the commit
	// lock; nil: not remembered.
	KeptUnsynced *bool
	// NoteClosed: called under the commit lock once a landing's line in the
	// saved note was closed (a refused one's too: errMadeWithout), which isn't synced: it only marks that the
	// note is to be (SyncSaved), as nothing here waits for it; nil: the line
	// is synced with the next landing's.
	NoteClosed func()
	// NoteUnsure: a sync of the saved note failed, a landing's or the
	// background's (SyncSaved), so lines before its end may be on no disk
	// though a later sync succeeds: the next landing writes the note anew
	// first (mendNote), and is refused where that fails; one for all of the
	// repository's landings; nil: not remembered.
	NoteUnsure *atomic.Bool
	// Author: git's --author for a user or, for "", Zonewiki itself (nil,
	// or an answer "": git's own choice, by its environment and config).
	Author func(user string) string
	// Aside: the folder a Landing's set-aside files go in (each Landing a
	// folder of its own there); "": the store's own .zone/aside. The
	// wiki's store hands every repository the wiki's .zone/aside, on the
	// same file system as the files it sets aside, which the start's
	// sweep clears.
	Aside string
	// NoRepository: whether the wiki's folder has no repository and none
	// was set up there (internal/store's NoRepository): its history has
	// no version, so Log answers none, no error; an error where it can't
	// be told. Nil: a .git that isn't there is an error of every read.
	NoRepository func() (bool, error)
	// Space: what the log calls the repository (commitWaiting).
	Space string
	// now, pause: a test's clock for commitWaiting; nil: the system's.
	now   func() time.Time
	pause func(time.Duration)
}

// Drafts: who wrote a rel's uncommitted text (internal/store's drafts,
// by rel).
type Drafts interface {
	DraftOf(root, rel string) ([]string, time.Time, error) // writers and since, where the file still bears the note out; an error where a noted file can't be read
	WritersBefore(root, rel string) ([]string, bool)       // the writers a write onto rel joins, and whether a note is borne out: see DraftMap's
	KeepDraft(root, rel, user string)                      // a failed Land's, of a rel it didn't write: see DraftMap's
	NoteDraft(root, rel, user string, before []string)
	ForgetDrafts(rels ...string)
}

// lock: the commit lock.
func (o *Options) lock() *sync.Mutex {
	if o.CommitLock == nil {
		o.CommitLock = &sync.Mutex{}
	}
	return o.CommitLock
}

// noRepository: NoRepository's answer; false without one.
func (o *Options) noRepository() (bool, error) {
	if o.NoRepository == nil {
		return false, nil
	}
	return o.NoRepository()
}

// landable: nil where a Land may begin: ctx not ended, and git handed in
// or no history kept (NoHistory).
func (o *Options) landable(ctx context.Context) error {
	if o.Git == nil && !o.NoHistory {
		return errors.New("gitstore: opened without git, and not as keeping no history: nothing is landed")
	}
	return ctx.Err()
}

// keepDrafts: a Land l failed with rels on disk. A rel l wrote is noted
// as a draft's write is (NoteDraft): l.User joins the writers before[rel]
// names, read before l placed it (draftsBefore), so a note a hand edit
// had made stale is replaced; Zonewiki's own draft (borne out, no names)
// stays its own, so the exit's CommitDrafts doesn't commit Zonewiki's
// change under the user's name. A rel l only meant to commit (one of
// l.Also), or one before doesn't name, keeps its note and time, l.User
// noted where nobody is (DraftMap.KeepDraft); Zonewiki's own ("") are
// noted too, of no known writer to DraftOf, so the exit's CommitDrafts
// commits them as Zonewiki's rather than leaving them to whoever
// commits next.
func (o *Options) keepDrafts(root string, l storage.Landing, rels []string, before map[string]draftBefore) {
	if o.Drafts == nil {
		return
	}
	for _, rel := range rels {
		b, read := before[rel]
		switch {
		case !read || slices.Contains(l.Also, rel):
			o.Drafts.KeepDraft(root, rel, l.User)
		case b.borne && len(b.writers) == 0:
			o.Drafts.NoteDraft(root, rel, "", nil)
		default:
			o.Drafts.NoteDraft(root, rel, l.User, b.writers)
		}
	}
}

// draftBefore: a rel's note as a write about to be placed finds it
// (Drafts.WritersBefore): its writers, and whether the file bore it out
// (or couldn't be read).
type draftBefore struct {
	writers []string
	borne   bool
}

// draftsBefore: the note each of l's writes finds (rel -> draftBefore,
// its From's too), read under the commit lock before any is placed:
// once placed, the file no longer bears the note out. Nil without
// drafts or git (nothing is noted then).
func (o *Options) draftsBefore(root string, l storage.Landing) map[string]draftBefore {
	if o.Drafts == nil || o.Git == nil {
		return nil
	}
	before := make(map[string]draftBefore, len(l.Writes))
	for _, w := range l.Writes {
		for _, rel := range []string{w.Rel, w.From} {
			if rel != "" {
				writers, borne := o.Drafts.WritersBefore(root, rel)
				before[rel] = draftBefore{writers, borne}
			}
		}
	}
	return before
}

// draftPlaced: a draft's writes, rels, in place: the hook's step sync and
// their folders synced (as a version's are), then each rel l.User's
// draft since now, l.User joining the writers before[rel] names (with
// git; draftsBefore). A sync that fails is ErrNotCommitted: the text is
// in place all the same, the writers'.
func (o *Options) draftPlaced(root string, l storage.Landing, rels []string, before map[string]draftBefore) error {
	err := o.step(storage.StepSync, l)
	if err == nil && o.Sync {
		err = atomicfile.SyncDirs(root, pathsOf(root, rels)...)
	}
	if o.Drafts != nil && o.Git != nil {
		for _, rel := range rels {
			o.Drafts.NoteDraft(root, rel, l.User, before[rel].writers)
		}
	}
	return notCommitted(err)
}

// step: the hook's stop at step, nil without one.
func (o *Options) step(step storage.Step, l storage.Landing) error {
	if o.Hooks.Step == nil {
		return nil
	}
	return o.Hooks.Step(step, l)
}

// With: the store, its Land as opts say (a Land's own hooks, the
// settings as they are now).
func (s *Store) With(opts Options) *Store {
	opts.lock()
	c := *s
	c.opts = opts
	return &c
}

// Land: l, all or none but for its MayFail writes (storage.Lander).
// Folders are removed (drop) only under the commit lock, where a move's
// are made (placeOne), so neither undoes the other's.
func (s *Store) Land(ctx context.Context, l storage.Landing) (storage.Landed, error) {
	if err := s.opts.landable(ctx); err != nil {
		return storage.Landed{}, err
	}
	p, err := s.plan(l)
	if err != nil {
		return storage.Landed{}, err
	}
	err = p.stage(s.opts.Sync)
	lock := s.opts.lock()
	lock.Lock()
	defer lock.Unlock()
	defer p.drop()
	if err == nil {
		err = s.opts.keptSynced(l)
	}
	if err == nil {
		err = p.marksKept()
	}
	if err == nil { // after what may take long: an edit by hand made meanwhile refuses l
		err = s.expect(l.Expect)
	}
	if err == nil {
		err = p.overFolders()
	}
	if err == nil {
		err = p.lookBefore()
	}
	if err != nil {
		return storage.Landed{}, err
	}
	before := s.opts.draftsBefore(s.root, l)
	placed := placing(l)
	defer placed()        // once, also where placing panics
	if l.Placing != nil { // it may have waited for the view's readers
		if err := s.expect(l.Expect); err != nil {
			return storage.Landed{}, err
		}
	}
	d, err := p.place()
	placed()
	if err != nil {
		if errors.Is(err, storage.ErrNotCommitted) { // the take-back left some: Also's stand with them
			s.opts.keepDrafts(s.root, l, l.Also, before)
		}
		s.opts.keepDrafts(s.root, l, d.Written, before)
		return d, err
	}
	p.kept = true
	p.dropEmptied()
	if l.Draft {
		return d, s.opts.draftPlaced(s.root, l, d.Written, before)
	}
	c, err := landPlaced(&s.opts, s.rules, s.root, l, append(p.touched(), l.Also...), before,
		func() ([]string, []unseenFile) { return p.disturbed(d.At) })
	if errors.Is(err, storage.ErrPutBack) {
		left := p.stillPut()
		s.opts.keepDrafts(s.root, l, left, before)
		return putBack(err, left, p.touched())
	}
	d.Version, d.Parent, d.Changed, d.Tells = c.Version, c.Parent, c.Changed, c.Tells
	return d, notCommitted(err)
}

// putBack: Land's answer where its files no longer lay as it put them
// (err, a storage.ErrPutBack), left those that do or can't be looked at:
// none, an ErrChanged, nothing of it written; else in place in part, as
// one taken back in part. So is one of which a commit was made
// (errMadeWithout), all it touched named where left is none: a hand's edit
// there may hold its text, which a second try would write twice.
func putBack(err error, left, touched []string) (storage.Landed, error) {
	if len(left) == 0 && errors.Is(err, errMadeWithout) {
		left = touched
	}
	if len(left) == 0 {
		return storage.Landed{}, fmt.Errorf("%w: %w", storage.ErrChanged, err)
	}
	if !errors.Is(err, errMadeWithout) {
		err = fmt.Errorf("%w: %w", storage.ErrNotCommitted, err)
	}
	return storage.Landed{Written: left}, pagefiles.NotCommitted(putBackInPart{err})
}

// putBackInPart: a storage.ErrPutBack in place in part: an ErrTakeBack and
// an ErrNotCommitted that doesn't say their words, as no write failed and a
// commit may have been made; what it holds says which.
type putBackInPart struct{ error }

func (e putBackInPart) Unwrap() []error {
	return []error{storage.ErrTakeBack, storage.ErrNotCommitted, e.error}
}

// stillPut: the rels the writes placed or took away that lie as they left
// them (asPut), or can't be looked at, sorted.
func (p *landPlan) stillPut() []string {
	var left []string
	for path := range p.put {
		if _, same, err := p.asPut(path); err != nil || same {
			left = append(left, p.rel(path))
		}
	}
	slices.Sort(left)
	return left
}

// placing: l's Placing called (its view taken), and what it returned, to
// be called once (sync.OnceFunc); a func doing nothing where it has none.
func placing(l storage.Landing) func() {
	if l.Placing == nil {
		return func() {}
	}
	if placed := l.Placing(); placed != nil {
		return sync.OnceFunc(placed)
	}
	return func() {}
}

// notCommitted: err, from a Land whose writes are placed, as saying so
// (storage.ErrNotCommitted, pagefiles' WrittenAnyway); nil for nil.
func notCommitted(err error) error {
	if err == nil {
		return nil
	}
	return pagefiles.NotCommitted(fmt.Errorf("%w: %w", storage.ErrNotCommitted, err))
}

// landPlan: a Landing's writes, by their paths, and what Land keeps while
// it places them.
type landPlan struct {
	s      *Store
	l      storage.Landing
	to     []string               // each write's path
	from   []string               // each write's From's path, "" for none
	staged []*atomicfile.Staged   // each text's temp, nil once placed or for none
	made   []string               // the folders made for the writes, the deepest first
	was    map[string]fs.FileInfo // each path written, removed or moved from, as it was before (Lstat); absent: not there
	put    map[string]fs.FileInfo // each path as placeOne left it: the file it put there (its ctime aside), nil: taken away
	aside  *asides                // the old files set aside, for the take-back
	left   bool                   // a take-back left rels changed: their asides are kept
	back   []backStep             // the take-back of each write placed, in their order
	seg    []int                  // each write's segment (the Durable writes end one each: barrier.go)
	again  []bool                 // each write's Rel named by a write before it (in an earlier segment)
	last   int                    // the last Durable write, -1 for none: the writes up to it are staged synced
	failed map[int]error          // the MayFail writes failed with nothing of them placed (their Body, a folder at their place, their placing), and why
	unmade map[string]bool        // the folders made for a failed MayFail Body: dropped even where the writes stand
	kept   bool                   // the writes stand: the folders made stay

	expect map[string]storage.Expect // each Expect, by its path: held to again as its write comes (look)
}

// plan: l's writes judged by the name rules (ErrBadName for any they
// refuse, or that leads through a link or a file, there or written with
// it: storage.LeadsThroughAWrite, and for a path named twice:
// storage.NamedTwice), before anything is staged.
func (s *Store) plan(l storage.Landing) (*landPlan, error) {
	p := &landPlan{s: s, l: l, was: map[string]fs.FileInfo{}, put: map[string]fs.FileInfo{}, aside: &asides{root: s.root, top: s.opts.Aside, at: map[string]string{}},
		expect: map[string]storage.Expect{}, failed: map[int]error{}, unmade: map[string]bool{}}
	if err := storage.NamedTwice(l.Writes); err != nil {
		return nil, err
	}
	p.segments()
	if err := storage.LeadsThroughAWrite(l.Writes); err != nil {
		return nil, err
	}
	if l.Draft && len(l.Also) > 0 {
		return nil, errors.New("gitstore: a draft with rels already in place (Also): refused, nothing written")
	}
	removed := map[string]bool{}
	for _, w := range l.Writes {
		to, from, err := s.paths(w)
		if err != nil {
			return nil, err
		}
		if l.Draft && (w.Text == nil || w.From != "") {
			return nil, fmt.Errorf("gitstore: a draft puts texts only, not the removal, move or body of %q", w.Rel)
		}
		if err := storage.BodyRule(w, l.Draft); err != nil {
			return nil, fmt.Errorf("gitstore: %w", err)
		}
		p.to, p.from = append(p.to, to), append(p.from, from)
		removed[w.Rel] = w.Removes()
	}
	for _, e := range l.Expect {
		p.expect[filepath.Join(s.root, filepath.FromSlash(e.Rel))] = e
		if removed[e.Rel] { // judged as its removal's
			continue
		}
		if _, err := s.writable(e.Rel); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// paths: w's Rel's path (removable for a removal, else writable) and its
// From's ("" for none), as plan judges them.
func (s *Store) paths(w storage.Write) (to, from string, err error) {
	if w.Removes() {
		to, err = s.removable(w.Rel)
		return to, "", err
	}
	if to, err = s.writable(w.Rel); err == nil && w.From != "" {
		from, err = s.writable(w.From)
	}
	return to, from, err
}

// removable: rel's path, where rel is a name a removal may take away
// (storage.Write.Removes): clean, nothing on the way to it a link or a
// file; the rules aside, and a link at its place taken away itself.
// ErrBadName where it isn't; another error where that can't be told.
func (s *Store) removable(rel string) (string, error) {
	if !s.rules.CleanRel(rel) {
		return "", fmt.Errorf("%q: %w", rel, storage.ErrBadName)
	}
	target := filepath.Join(s.root, filepath.FromSlash(rel))
	dir := filepath.Dir(target)
	resolved, err := resolveStrictly(dir)
	switch {
	case errors.Is(err, syscall.ENOTDIR):
		return "", fmt.Errorf("%q leads through a file: %w", rel, storage.ErrBadName)
	case err != nil:
		return "", err
	case resolved != dir:
		return "", fmt.Errorf("%q leads through a link: %w", rel, storage.ErrBadName)
	}
	return target, nil
}

// writable: rel's path, where rel is a name a Landing may write: clean, a
// page's or a file's the rules take, nothing on the way to it a link, and
// no link at its place. ErrBadName where it isn't; another error where
// that can't be told.
func (s *Store) writable(rel string) (string, error) {
	slug, page := strings.CutSuffix(rel, ".md")
	if !s.rules.CleanRel(rel) || !(page && s.rules.PageOK(slug) || s.rules.File != nil && s.rules.File(rel)) {
		return "", fmt.Errorf("%q: %w", rel, storage.ErrBadName)
	}
	target := filepath.Join(s.root, filepath.FromSlash(rel))
	resolved, err := resolveStrictly(target)
	if err != nil && !errors.Is(err, syscall.ENOTDIR) {
		return "", err
	}
	if err != nil {
		return "", fmt.Errorf("%q leads through a file: %w", rel, storage.ErrBadName)
	}
	if resolved != target {
		return "", fmt.Errorf("%q leads through a link: %w", rel, storage.ErrBadName)
	}
	if st, err := os.Lstat(target); err == nil && st.Mode()&fs.ModeSymlink != 0 {
		return "", fmt.Errorf("%q is a link: %w", rel, storage.ErrBadName)
	}
	return target, nil
}

// stage: the folders each text and body needs made, and each in a temp
// file beside its place (synced when synced): the texts at once, then
// each Body called in turn, writing its temp (storage.WriteBody: its
// Size); the first error, but a MayFail text's or Body's, which fails
// alone (p.failed), the folders made for a Body left to drop, under the
// commit lock (p.unmade). A move's folders are made as it is placed (placeOne),
// under the commit lock too.
func (p *landPlan) stage(synced bool) error {
	if err := p.stageTexts(synced); err != nil {
		return err
	}
	for i, w := range p.l.Writes {
		if w.Body == nil {
			continue
		}
		had := len(p.made)
		if err := p.makeFolders(i); err != nil {
			return err
		}
		st, err := atomicfile.StageWritten(p.to[i], func(f io.Writer) error { return storage.WriteBody(w, f) }, synced || i <= p.last)
		switch {
		case err != nil && w.MayFail:
			for _, d := range p.made[:len(p.made)-had] { // makeFolders puts them first
				p.unmade[d] = true
			}
			p.failed[i] = err
		case err != nil:
			return fmt.Errorf("gitstore: write %d, %q: %w", i, w.Rel, err)
		}
		p.staged[i] = st
	}
	return nil
}

// stageTexts: stage's texts, synced where synced or up to the last
// barrier (its own staging: those after it aren't).
func (p *landPlan) stageTexts(synced bool) error {
	p.staged = make([]*atomicfile.Staged, len(p.l.Writes))
	var all []error
	for _, durable := range []bool{true, false} {
		var at []int
		var paths, texts []string
		for i, w := range p.l.Writes {
			if w.Text == nil || (synced || i <= p.last) != durable {
				continue
			}
			if err := p.makeFolders(i); err != nil {
				return err
			}
			at, paths, texts = append(at, i), append(paths, p.to[i]), append(texts, *w.Text)
		}
		if len(at) == 0 {
			continue
		}
		staged, errs := atomicfile.StageTexts(paths, texts, durable)
		for j, i := range at {
			p.staged[i] = staged[j]
			if errs[j] != nil && p.l.Writes[i].MayFail {
				p.failed[i], errs[j] = errs[j], nil
			}
		}
		all = append(all, errs...)
	}
	return errors.Join(all...)
}

// makeFolders: the folders write i's place needs made, noted to be
// dropped.
func (p *landPlan) makeFolders(i int) error {
	made, err := makeFolders(filepath.Dir(p.to[i]))
	p.made = append(made, p.made...)
	return err
}

// makeFolders: dir and the folders above it that aren't there, made; the
// ones it made, the deepest first.
func makeFolders(dir string) ([]string, error) {
	var missing []string
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Lstat(d); err == nil || !errors.Is(err, fs.ErrNotExist) || filepath.Dir(d) == d {
			break
		}
		missing = append(missing, d)
	}
	var made []string
	for i := len(missing) - 1; i >= 0; i-- {
		if err := os.Mkdir(missing[i], 0o777); err != nil { // less the umask, as the wiki's other writes
			return made, err
		}
		made = append([]string{missing[i]}, made...)
	}
	return made, nil
}

// drop: the temps never placed taken away, and, unless the writes stand,
// the folders made for them (each only where nothing else is in it); a
// failed MayFail Body's folders (p.unmade) even where they stand; then
// the aside folder (step 8), under the commit lock, but where a take-back
// left rels changed.
func (p *landPlan) drop() {
	for _, st := range p.staged {
		if st != nil {
			st.Drop()
		}
	}
	for _, d := range p.made {
		if !p.kept || p.unmade[d] {
			_ = os.Remove(d)
		}
	}
	p.aside.drop(p.left)
}

// expect: nil where each Expect holds; ErrChanged where one doesn't; the
// stat's error where it can't be told (a stat the disk refuses is never
// "not there").
func (s *Store) expect(es []storage.Expect) error {
	for _, e := range es {
		if _, err := s.expectOne(e); err != nil {
			return err
		}
	}
	return nil
}

// expectOne: expect of e alone, and what is at its path now (nil: nothing).
func (s *Store) expectOne(e storage.Expect) (now fs.FileInfo, err error) {
	now, err = os.Lstat(filepath.Join(s.root, filepath.FromSlash(e.Rel)))
	switch {
	case err != nil && !notThere(err):
		return nil, fmt.Errorf("%q: its stamp can't be told: %w", e.Rel, err)
	case err != nil && e.At.IsZero():
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("%q is gone: %w", e.Rel, storage.ErrChanged)
	case e.At.IsZero():
		return now, fmt.Errorf("%q is there: %w", e.Rel, storage.ErrChanged)
	case storage.FileStamp(now) != e.At:
		return now, fmt.Errorf("%q: %w", e.Rel, storage.ErrChanged)
	}
	return now, nil
}

// notThere: err says nothing is at a path (nothing, or a file on the way).
func notThere(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// overFolders: an error where a write puts a file (a text, a body, a
// move's place) where a folder is (fs.ErrExist: a file never takes a
// folder's place), or removes a folder (a removal takes a file or a link:
// its set-aside would move the whole folder aside, and drop take it
// away), before lookBefore looks at it; a MayFail one fails alone
// (p.failed). A stat that can't be told is left to lookBefore.
func (p *landPlan) overFolders() error {
	for i := range p.l.Writes {
		w := p.l.Writes[i]
		if p.failed[i] != nil {
			continue
		}
		if st, err := os.Lstat(p.to[i]); err != nil || !st.IsDir() {
			continue
		}
		err := fmt.Errorf("%q is a folder: %w", w.Rel, fs.ErrExist)
		if !w.MayFail {
			return fmt.Errorf("gitstore: write %d, %q: %w", i, w.Rel, err)
		}
		p.failed[i] = err
	}
	return nil
}

// marksKept: nil where p neither takes a marked file away (removalsTracked)
// nor goes unseen over a file git takes nothing of (restoresOver); one not as
// p expects it is told as changed: made by hand meanwhile, git has it not yet.
func (p *landPlan) marksKept() error {
	if err := p.removalsTracked(); err != nil {
		return err
	}
	if err := p.restoresOver(); err != nil {
		if changed := p.s.expect(p.l.Expect); changed != nil {
			return changed
		}
		return err
	}
	return nil
}

// removalsTracked: nil where git can say which of the files taken away
// (removed or moved) it tracks, and none is marked (Marked), as what was
// saved there since the mark is in no version; its error
// where it can't, before anything is placed (never read as "none tracked").
// A marked one stays (storage.MarkedError); a MayFail one fails alone
// (p.failed). commitCandidates leaves the untracked ones (a hand file, a
// person's own repository's) out of git add.
func (p *landPlan) removalsTracked() error {
	if p.s.opts.Git == nil {
		return nil
	}
	gone := map[string]int{} // each write by the file it takes away
	for i, w := range p.l.Writes {
		if w.From != "" {
			gone[w.From] = i
		} else if w.Removes() {
			gone[w.Rel] = i
		}
	}
	marked, err := Marked(p.s.opts.Git, p.l.Message, slices.Sorted(maps.Keys(gone)))
	if err != nil {
		return err
	}
	for _, rel := range marked {
		i, err := gone[rel], &storage.MarkedError{Rel: rel}
		if !p.l.Writes[i].MayFail {
			return err
		}
		p.failed[i] = cmp.Or(p.failed[i], error(err))
	}
	return nil
}

// restoresOver: nil where p restores nothing (Landing.Restores), or git takes
// every file its writes go over, or it isn't there; else a
// storage.MarkedError of one that git holds nothing of (ignored, or in a git
// repository of its own) or is marked (listed), or git's or the disk's error
// where that can't be told, before anything is placed: what the file holds
// may be in no version, and no commit would take it or what goes over it. A
// caller commits first what a page or an upload holds uncommitted, so one git
// doesn't have by now is one it takes nothing of. Nobody does so for a task file,
// which may be untracked alone; its text is made from the one there
// (storage.Write.Seen), so only a mark refuses it.
func (p *landPlan) restoresOver() error {
	git := p.s.opts.Git
	if git == nil || !p.l.Restores {
		return nil
	}
	var there []string
	seen := map[string]bool{}
	for _, w := range p.l.Writes {
		if w.Removes() { // removalsTracked's
			continue
		}
		seen[w.Rel] = w.Seen
		if _, err := os.Lstat(filepath.Join(p.s.root, filepath.FromSlash(w.Rel))); err == nil {
			there = append(there, w.Rel)
		} else if !notThere(err) {
			return err
		}
	}
	ids, marked, err := listed(git, p.l.Message, there)
	if err != nil {
		return err
	}
	for _, rel := range there {
		if untracked := ids[rel] == "" && !seen[rel]; untracked || slices.Contains(marked, rel) {
			return &storage.MarkedError{Rel: rel, Untracked: untracked}
		}
	}
	return nil
}

// lookBefore: each rel written, removed or moved from looked at (Lstat,
// never read: placeOne sets each old file aside as it places its write,
// aside.go): an error where one can't be looked at (never taken as
// "nothing to take back"). A write that would fail for what is there
// fails here, before anything is placed: a removal of what isn't there,
// a move from what isn't there or onto what is; a MayFail one is tried.
// Nothing is linked here, so a Landing refused here leaves every stamp
// as it was.
func (p *landPlan) lookBefore() error {
	for i, w := range p.l.Writes {
		if p.failed[i] != nil {
			continue
		}
		for _, path := range []string{p.from[i], p.to[i]} {
			if path == "" {
				continue
			}
			st, err := os.Lstat(path)
			switch {
			case err == nil:
				p.was[path] = st
			case !notThere(err):
				return fmt.Errorf("%q: what it holds can't be looked at to take it back: %w", w.Rel, err)
			}
		}
		if err := p.wouldFail(i); err != nil && !w.MayFail {
			return fmt.Errorf("gitstore: write %d, %q: %w", i, w.Rel, err)
		}
	}
	return nil
}

// wouldFail: why write i can't be placed, as lookBefore found its rels
// (each write's as the Landing found it, but a rel a write of an earlier
// segment named: as that write leaves it, thereAt).
func (p *landPlan) wouldFail(i int) error {
	w := p.l.Writes[i]
	toThere := p.thereAt(i, p.to[i])
	switch {
	case w.From != "" && !p.thereAt(i, p.from[i]):
		return fmt.Errorf("a move from what isn't there: %w", fs.ErrNotExist)
	case w.From != "" && toThere:
		return fmt.Errorf("a move onto what is there: %w", fs.ErrExist)
	case w.Removes() && !toThere:
		return fmt.Errorf("a removal of what isn't there: %w", fs.ErrNotExist)
	}
	return nil
}

// there: lookBefore found path.
func (p *landPlan) there(path string) bool {
	_, ok := p.was[path]
	return ok
}

// place: per segment, the moves, then the texts and removals, in the
// order of the writes, then the barrier's sync (barrier.go); a MayFail
// one that fails reported, the first other failure taking back all
// placed before it.
func (p *landPlan) place() (storage.Landed, error) {
	d := storage.Landed{Tells: !p.l.Quiet, At: map[string]storage.Stamp{}}
	failed := map[int]bool{}
	for seg := range p.segs() {
		for pass := range 2 {
			for i, w := range p.l.Writes {
				if p.seg[i] != seg || (w.From != "") != (pass == 0) {
					continue
				}
				if err := p.placeWrite(i, &d, failed); err != nil {
					return p.takenBack(err)
				}
			}
		}
		if err := p.barrier(seg); err != nil {
			return p.takenBack(err)
		}
	}
	written := map[string]bool{}
	for i, w := range p.l.Writes {
		if failed[i] {
			continue
		}
		if !written[w.Rel] {
			written[w.Rel] = true
			d.Written = append(d.Written, w.Rel)
		}
		if st, err := os.Lstat(p.to[i]); err == nil {
			d.At[w.Rel] = storage.FileStamp(st)
		}
	}
	return d, nil
}

// placeWrite: write i placed (placeOne), its files looked at first (look,
// whose error refuses the Landing, a MayFail write's too, as any Expect's);
// a MayFail one that fails reported in d and failed, nil; another's
// failure, said.
func (p *landPlan) placeWrite(i int, d *storage.Landed, failed map[int]bool) error {
	w := p.l.Writes[i]
	err, placed := p.failed[i], len(p.back)
	if err == nil {
		if err := p.look(i); err != nil {
			return fmt.Errorf("gitstore: write %d, %q: %w", i, w.Rel, err)
		}
		err = p.placeOne(i)
	}
	if err != nil && w.MayFail && len(p.back) == placed {
		p.failed[i] = err // nothing of it placed: not touched
	}
	switch {
	case err == nil:
		return nil
	case w.MayFail:
		failed[i] = true
		d.Failed = append(d.Failed, storage.WriteErr{Rel: w.Rel, Err: err})
		return nil
	}
	return fmt.Errorf("gitstore: write %d, %q: %w", i, w.Rel, err)
}

// look: write i's place and source looked at again just before it is placed,
// so an edit by hand made while the writes before it were isn't written
// over: a path the landing itself wrote or took away is as it left it
// (asPut), another as its Expect says (nothing where it has none).
// ErrChanged where not; one that can't be looked at is its own error.
func (p *landPlan) look(i int) error {
	for _, path := range []string{p.from[i], p.to[i]} {
		if _, ours := p.put[path]; ours {
			switch _, same, err := p.asPut(path); {
			case err != nil:
				return fmt.Errorf("%q: what the landing put there can't be looked at: %w", p.rel(path), err)
			case !same:
				return fmt.Errorf("%q was changed since the landing wrote it: %w", p.rel(path), storage.ErrChanged)
			}
			continue
		}
		e, ok := p.expect[path]
		if !ok {
			continue
		}
		if now, err := p.s.expectOne(e); err != nil && !p.ownCtime(path, now, e.At) {
			return err
		}
	}
	return nil
}

// ownCtime: now, the file at path, differs from the stamp at only by a
// change time the landing itself gave it: lookBefore found it as at says,
// it is a file the landing set aside or moved (a hard link of it, or this
// very path by a MayFail write that then failed), its mtime and size as
// they were.
func (p *landPlan) ownCtime(path string, now fs.FileInfo, at storage.Stamp) bool {
	was := p.was[path]
	if now == nil || was == nil || storage.FileStamp(was) != at ||
		!os.SameFile(was, now) || !was.ModTime().Equal(now.ModTime()) || was.Size() != now.Size() {
		return false
	}
	for touched := range p.aside.at {
		if os.SameFile(was, p.was[touched]) {
			return true
		}
	}
	for touched := range p.put {
		if os.SameFile(was, p.was[touched]) {
			return true
		}
	}
	return false
}

// takenBack: what place answers for err, a failure that takes back all
// placed before it (takeBack): ErrTakeBack where that left rels
// changed, else err, nothing written. An ErrTakeBack says an ErrChanged as
// text only, as that one promises that nothing was written.
func (p *landPlan) takenBack(err error) (storage.Landed, error) {
	switch left, berr := p.takeBack(); {
	case len(left) > 0:
		if errors.Is(err, storage.ErrChanged) {
			err = errors.New(err.Error())
		}
		return storage.Landed{Written: left}, notCommitted(fmt.Errorf("%w: %w; taking back: %w%s", storage.ErrTakeBack, err, berr, p.aside.keptFolder(p.backSynced())))
	case berr != nil: // each rel holds what it held: nothing written
		return storage.Landed{}, fmt.Errorf("%w; taking back, though nothing is left changed: %v", err, berr)
	}
	return storage.Landed{}, err
}

// placeOne: write i in place, its take-back noted: the file it removes
// or puts over (or a move's, under its new text) set aside first
// (aside.go), so a take-back puts back that file itself; a rel's second
// write (in a later segment) sets aside what its first put there.
func (p *landPlan) placeOne(i int) error {
	w, to, from := p.l.Writes[i], p.to[i], p.from[i]
	if err := p.s.fault("write", to); err != nil {
		return err
	}
	if from != "" {
		if _, err := os.Lstat(to); !notThere(err) {
			return fmt.Errorf("a move onto what is there: %w", fs.ErrExist)
		}
		if err := p.makeFolders(i); err != nil {
			return err
		}
		if err := atomicfile.Rename(from, to); err != nil {
			return err
		}
		p.noteBack(i, func() error { return p.moveBack(to, from) }, to, from)
		moved, ok := p.put[from]
		if !ok {
			moved = p.was[from]
		}
		p.put[to], p.put[from] = moved, nil
		if w.Text == nil {
			return nil
		}
	}
	aside, err, before := "", error(nil), p.put[to]
	switch {
	case w.Removes(): // the removal is its file's move aside
		if aside, err = p.setAside(i, true); err != nil {
			return err
		}
		p.put[to] = nil
	case from != "" || p.thereNow(i): // what the move brought, or the old file: set aside, put back by the take-back (a move's before its move back)
		if aside, err = p.setAside(i, false); err != nil {
			return err
		}
		fallthrough
	default:
		st := p.staged[i]
		p.staged[i] = nil
		if err := st.Place(); err != nil {
			return err
		}
		p.put[to] = st.Info
	}
	p.noteBack(i, func() error { return p.undoPut(to, aside, before) }, to)
	return nil
}

// asPut: what is at path now (nil: nothing), and whether that is as the
// landing left it (p.put): nothing where it took the file away, else the
// same file, its mtime and size (its ctime aside, which a link changes). An
// error where it can't be looked at, never "as it was" nor "gone".
func (p *landPlan) asPut(path string) (now fs.FileInfo, same bool, err error) {
	put := p.put[path]
	now, err = os.Lstat(path)
	switch {
	case err != nil && notThere(err):
		return nil, put == nil, nil
	case err != nil:
		return nil, false, err
	}
	return now, put != nil && os.SameFile(put, now) && put.ModTime().Equal(now.ModTime()) && put.Size() == now.Size(), nil
}

// disturbed: the rels, those changed sorted, of the paths the writes placed or took
// away that aren't as they left them (changed: someone else's hand was there
// since) and of those that can't be looked at (unseen), by asPut and the
// stamp at, taken once all were placed. asPut tells an edit made before
// the stamp was taken, the stamp one that kept the file's times; a text
// whose stamp alone differs (a chmod, a backup's hard link) or couldn't be
// taken is read, and is undisturbed where it is the one put there.
func (p *landPlan) disturbed(at map[string]storage.Stamp) (changed []string, unseen []unseenFile) {
	for path := range p.put {
		rel := p.rel(path)
		now, same, err := p.asPut(path)
		if err == nil {
			err = p.s.fault("look", path)
		}
		if err == nil && same && now != nil && storage.FileStamp(now) != at[rel] {
			_, stamped := at[rel]
			same, err = p.holdsText(path)
			if stamped && errors.Is(err, errNoText) {
				err = nil // the stamp tells
			}
		}
		switch {
		case err != nil:
			unseen = append(unseen, unseenFile{rel, err})
		case !same:
			changed = append(changed, rel)
		}
	}
	slices.Sort(changed)
	return changed, unseen
}

// unseenFile: a rel that can't be looked at, and why (the log's to say).
type unseenFile struct {
	rel string
	why error
}

// errNoText: holdsText's where the write put no text of its own to compare.
var errNoText = errors.New("no text of the landing's")

// holdsText: the file at path reads as the text the last write there puts;
// an error where that can't be told: errNoText where it puts none (a move, a
// Body), or the file can't be read (one gone holds it no more).
func (p *landPlan) holdsText(path string) (bool, error) {
	for i, w := range slices.Backward(p.l.Writes) {
		if p.to[i] != path {
			continue
		}
		if w.Text == nil {
			break
		}
		b, err := os.ReadFile(path)
		if err != nil && !notThere(err) {
			return false, err
		}
		return err == nil && string(b) == *w.Text, nil
	}
	return false, errNoText
}

// takeBack: each write placed taken back, the last first, then the
// folders made; the rels a take-back that failed left changed (none
// where each holds what it held: a write of its own bytes; not one the
// landing never came to, which another changed), and why. A
// Landing with a barrier stops at its first put-back that fails (what is
// left stays: a task in two files at worst, never in none), and makes
// the put-backs durable before it crosses a barrier backwards
// (barrier.go); one without runs every put-back.
func (p *landPlan) takeBack() (left []string, err error) {
	errs := p.putBacks()
	if len(errs) == 0 {
		return nil, nil
	}
	seen := map[string]bool{}
	for i := range p.l.Writes {
		for _, path := range []string{p.to[i], p.from[i]} {
			if _, ours := p.put[path]; ours && !seen[path] && p.differs(path) {
				seen[path] = true
				left = append(left, p.rel(path))
			}
		}
	}
	p.kept = len(left) > 0 // what is left needs its folders
	p.left = p.kept        // and their asides, which may be an old file's only copy (keptFolder)
	return left, errors.Join(errs...)
}

// differs: path holds other than it did before the Landing, or can't be
// told: taken as changed. The same file (renamed back) holds what it
// did; another is compared with its aside as a stream (a write of its own
// bytes is no change).
func (p *landPlan) differs(path string) bool {
	old, was := p.was[path]
	now, err := os.Lstat(path)
	switch {
	case err != nil:
		return !(notThere(err) && !was)
	case !was:
		return true
	case os.SameFile(old, now):
		return false
	}
	aside, ok := p.aside.at[path]
	return !ok || !asideSame(aside, path)
}

// dropEmptied: the folders the removals and the moves emptied taken away
// (step 5c), each removal's from its own folder up, each move's from its
// From's, while one is empty: up to the deepest in which a write of the
// Landing (or anything else) still has something, never the wiki's
// folder. Once the writes stand, so no take-back needs them; one left (a
// kill) is an empty folder git doesn't see.
func (p *landPlan) dropEmptied() {
	for i, w := range p.l.Writes {
		emptied := p.from[i]
		if w.Removes() {
			emptied = p.to[i]
		}
		if emptied == "" || p.failed[i] != nil {
			continue
		}
		for dir := filepath.Dir(emptied); dir != p.s.root && strings.HasPrefix(dir, p.s.root+string(filepath.Separator)); dir = filepath.Dir(dir) {
			if os.Remove(dir) != nil {
				break
			}
		}
	}
}

// rel: path's name in the wiki.
func (p *landPlan) rel(path string) string {
	r, _ := filepath.Rel(p.s.root, path)
	return filepath.ToSlash(r)
}

// touched: the rels the writes changed: each write's and each move's
// source, but a failed MayFail write's with nothing of it placed
// (p.failed), whose rel may hold what someone else left there.
func (p *landPlan) touched() []string {
	var rels []string
	seen := map[string]bool{}
	for i, w := range p.l.Writes {
		if p.failed[i] != nil {
			continue
		}
		for _, rel := range []string{w.Rel, w.From} {
			if rel != "" && !seen[rel] {
				seen[rel] = true
				rels = append(rels, rel)
			}
		}
	}
	return rels
}

// fault: the test's failure of what ("write", "look") at path (failAt), nil
// without.
func (s *Store) fault(what, path string) error {
	if s.failAt == nil {
		return nil
	}
	return s.failAt(what, path)
}

// backFault: the take-back undo of path, unless the test's failure
// (failAt) refuses it.
func (s *Store) backFault(path string, undo func() error) error {
	if s.failAt != nil {
		if err := s.failAt("back", path); err != nil {
			return err
		}
	}
	return undo()
}
