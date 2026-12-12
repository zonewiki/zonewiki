// Land in the git store (storage.Lander), in the steps of the B6.1 design
// (docs/spec/rendering.md, How a page write is made): the names checked;
// each text staged beside its place, holding no lock; under the commit
// lock each Expect looked at, what each rel held read, the writes placed
// in order and all of them taken back on a failure; then the folders
// synced, git's commit (commit.go), the drafts and the hook.

package gitstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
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
	// Author: git's --author for a user ("": none, the committer's).
	Author func(user string) string
}

// Drafts: who wrote a rel's uncommitted text (internal/store's drafts,
// by rel).
type Drafts interface {
	DraftAuthor(rel string) string
	NoteDraft(rel, user string)
	ForgetDrafts(rels ...string)
}

// lock: the commit lock.
func (o *Options) lock() *sync.Mutex {
	if o.CommitLock == nil {
		o.CommitLock = &sync.Mutex{}
	}
	return o.CommitLock
}

// landable: nil where a Land may begin: ctx not ended, and git handed in
// or no history kept (NoHistory).
func (o *Options) landable(ctx context.Context) error {
	if o.Git == nil && !o.NoHistory {
		return errors.New("gitstore: opened without git, and not as keeping no history: nothing is landed")
	}
	return ctx.Err()
}

// keepDrafts: a Land by user of rels failed with them on disk: the ones
// whose writer isn't known yet are user's drafts, so a later commit names
// user.
func (o *Options) keepDrafts(user string, rels []string) {
	if o.Drafts == nil || user == "" {
		return
	}
	for _, rel := range rels {
		if o.Drafts.DraftAuthor(rel) == "" {
			o.Drafts.NoteDraft(rel, user)
		}
	}
}

// draftPlaced: a draft's writes, rels, in place: the hook's step sync and
// their folders synced (as a version's are), then each rel l.User's
// draft (with git; a draft's writer wins over one noted before). A sync
// that fails is ErrNotCommitted: the text is in place all the same, the
// writer's.
func (o *Options) draftPlaced(root string, l storage.Landing, rels []string) error {
	err := o.step(storage.StepSync, l)
	if err == nil && o.Sync {
		paths := make([]string, len(rels))
		for i, rel := range rels {
			paths[i] = filepath.Join(root, filepath.FromSlash(rel))
		}
		err = atomicfile.SyncDirs(root, paths...)
	}
	if o.Drafts != nil && o.Git != nil {
		for _, rel := range rels {
			o.Drafts.NoteDraft(rel, l.User)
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
	placed := sync.OnceFunc(func() {
		if l.Placed != nil {
			l.Placed()
		}
	})
	defer placed()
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
	defer placed()
	defer p.drop()
	if err == nil {
		err = s.expect(l.Expect)
	}
	if err == nil {
		err = p.overFolders()
	}
	if err == nil {
		err = p.readBefore()
	}
	if err != nil {
		return storage.Landed{}, err
	}
	d, err := p.place()
	placed()
	if err != nil {
		if errors.Is(err, storage.ErrNotCommitted) { // the take-back left some: Also's stand with them
			s.opts.keepDrafts(l.User, l.Also)
		}
		s.opts.keepDrafts(l.User, d.Written)
		return d, err
	}
	p.kept = true
	if l.Draft {
		return d, s.opts.draftPlaced(s.root, l, d.Written)
	}
	c, err := landPlaced(&s.opts, s.root, l, append(p.touched(), l.Also...))
	d.Version, d.Parent, d.Changed, d.Tells = c.Version, c.Parent, c.Changed, c.Tells
	return d, notCommitted(err)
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
	to     []string             // each write's path
	from   []string             // each write's From's path, "" for none
	staged []*atomicfile.Staged // each text's temp, nil once placed or for none
	made   []string             // the folders made for the writes, the deepest first
	before map[string][]byte    // what each path written or removed held; absent: not there
	back   []func() error       // the take-back of each write placed, in their order
	failed map[int]error        // the MayFail writes failed with nothing of them placed (their Body, a folder at their place, their placing), and why
	unmade map[string]bool      // the folders made for a failed MayFail Body: dropped even where the writes stand
	kept   bool                 // the writes stand: the folders made stay
}

// plan: l's writes judged by the name rules (ErrBadName for any they
// refuse, or that leads through a link or a file, there or written with
// it: storage.LeadsThroughAWrite, and for a path named twice:
// storage.NamedTwice), before anything is staged.
func (s *Store) plan(l storage.Landing) (*landPlan, error) {
	p := &landPlan{s: s, l: l, before: map[string][]byte{}, failed: map[int]error{}, unmade: map[string]bool{}}
	if err := storage.NamedTwice(l.Writes); err != nil {
		return nil, err
	}
	if err := storage.LeadsThroughAWrite(l.Writes); err != nil {
		return nil, err
	}
	if l.Draft && len(l.Also) > 0 {
		return nil, errors.New("gitstore: a draft with rels already in place (Also): refused, nothing written")
	}
	for _, w := range l.Writes {
		to, err := s.writable(w.Rel)
		from := ""
		if err == nil && w.From != "" {
			from, err = s.writable(w.From)
		}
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
	}
	for _, e := range l.Expect {
		if _, err := s.writable(e.Rel); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// writable: rel's path, where rel is a name a Landing may write: clean, a
// page's or a file's the rules take, nothing on the way to it a link, and
// no link at its place. ErrBadName where it isn't; another error where
// that can't be told.
func (s *Store) writable(rel string) (string, error) {
	slug, page := strings.CutSuffix(rel, ".md")
	if !storage.CleanRel(rel) || !(page && s.rules.PageOK(slug) || s.rules.File != nil && s.rules.File(rel)) {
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
// Size); the first error, but a MayFail Body's, which fails alone
// (p.failed), the folders made for it left to drop, under the commit
// lock (p.unmade). A move's folders are made as it is placed (placeOne),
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
		st, err := atomicfile.StageWritten(p.to[i], func(f io.Writer) error { return storage.WriteBody(w, f) }, synced)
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

// stageTexts: stage's texts.
func (p *landPlan) stageTexts(synced bool) error {
	var at []int
	var paths, texts []string
	for i, w := range p.l.Writes {
		if w.Text == nil {
			continue
		}
		if err := p.makeFolders(i); err != nil {
			return err
		}
		at, paths, texts = append(at, i), append(paths, p.to[i]), append(texts, *w.Text)
	}
	staged, errs := atomicfile.StageTexts(paths, texts, synced)
	p.staged = make([]*atomicfile.Staged, len(p.l.Writes))
	for j, i := range at {
		p.staged[i] = staged[j]
	}
	return errors.Join(errs...)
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
// failed MayFail Body's folders (p.unmade) even where they stand.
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
}

// expect: nil where each Expect holds; ErrChanged where one doesn't; the
// stat's error where it can't be told (a stat the disk refuses is never
// "not there").
func (s *Store) expect(es []storage.Expect) error {
	for _, e := range es {
		st, err := os.Lstat(filepath.Join(s.root, filepath.FromSlash(e.Rel)))
		switch {
		case err != nil && !notThere(err):
			return fmt.Errorf("%q: its stamp can't be told: %w", e.Rel, err)
		case err != nil && e.At.IsZero():
		case err != nil:
			return fmt.Errorf("%q is gone: %w", e.Rel, storage.ErrChanged)
		case e.At.IsZero():
			return fmt.Errorf("%q is there: %w", e.Rel, storage.ErrChanged)
		case stampOf(st) != e.At:
			return fmt.Errorf("%q: %w", e.Rel, storage.ErrChanged)
		}
	}
	return nil
}

// notThere: err says nothing is at a path (nothing, or a file on the way).
func notThere(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// overFolders: an error where a write puts a file (a text, a body, a
// move's place) where a folder is (fs.ErrExist: a file never takes a
// folder's place), before readBefore reads it; a MayFail one fails alone
// (p.failed). A stat that can't be told is left to readBefore's read.
func (p *landPlan) overFolders() error {
	for i, w := range p.l.Writes {
		if p.failed[i] != nil || !w.Puts() && w.From == "" {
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

// readBefore: what each rel written or removed holds, and each move's
// source, for the take-back: an error where one can't be read (never taken
// as "nothing to take back"). A write that would fail for what is there
// fails here, before anything is placed (but a MayFail one, which is
// tried): a removal of what isn't there, a move from what isn't there or
// onto what is.
func (p *landPlan) readBefore() error {
	for i, w := range p.l.Writes {
		if p.failed[i] != nil {
			continue
		}
		for _, path := range []string{p.from[i], p.to[i]} {
			if path == "" {
				continue
			}
			b, err := os.ReadFile(path)
			switch {
			case err == nil:
				p.before[path] = b
			case !notThere(err):
				return fmt.Errorf("%q: what it holds can't be read to take it back: %w", w.Rel, err)
			}
		}
		if err := p.wouldFail(i); err != nil && !w.MayFail {
			return fmt.Errorf("gitstore: write %d, %q: %w", i, w.Rel, err)
		}
	}
	return nil
}

// wouldFail: why write i can't be placed, as readBefore found its rels
// (each write's as the Landing found it: a write before it in the Landing
// isn't counted).
func (p *landPlan) wouldFail(i int) error {
	w := p.l.Writes[i]
	_, toThere := p.before[p.to[i]]
	switch {
	case w.From != "" && !p.there(p.from[i]):
		return fmt.Errorf("a move from what isn't there: %w", fs.ErrNotExist)
	case w.From != "" && toThere:
		return fmt.Errorf("a move onto what is there: %w", fs.ErrExist)
	case w.From == "" && !w.Puts() && !toThere:
		return fmt.Errorf("a removal of what isn't there: %w", fs.ErrNotExist)
	}
	return nil
}

// there: readBefore found path.
func (p *landPlan) there(path string) bool {
	_, ok := p.before[path]
	return ok
}

// place: the moves, then the texts and removals, in the order of the
// writes; a MayFail one that fails reported, the first other failure
// taking back all placed before it.
func (p *landPlan) place() (storage.Landed, error) {
	d := storage.Landed{Tells: !p.l.Quiet, At: map[string]storage.Stamp{}}
	failed := map[int]bool{}
	for pass := range 2 {
		for i, w := range p.l.Writes {
			if (w.From != "") != (pass == 0) {
				continue
			}
			err, placed := p.failed[i], len(p.back)
			if err == nil {
				err = p.placeOne(i)
			}
			if err != nil && w.MayFail && len(p.back) == placed {
				p.failed[i] = err // nothing of it placed: not touched
			}
			if err == nil {
				continue
			}
			if w.MayFail {
				failed[i] = true
				d.Failed = append(d.Failed, storage.WriteErr{Rel: w.Rel, Err: err})
				continue
			}
			err = fmt.Errorf("gitstore: write %d, %q: %w", i, w.Rel, err)
			switch left, berr := p.takeBack(); {
			case len(left) > 0:
				return storage.Landed{Written: left}, notCommitted(fmt.Errorf("%w: %w; taking back: %w", storage.ErrTakeBack, err, berr))
			case berr != nil: // each rel holds what it held: nothing written
				return storage.Landed{}, fmt.Errorf("%w; taking back, though nothing is left changed: %v", err, berr)
			}
			return storage.Landed{}, err
		}
	}
	for i, w := range p.l.Writes {
		if failed[i] {
			continue
		}
		d.Written = append(d.Written, w.Rel)
		if st, err := os.Lstat(p.to[i]); err == nil {
			d.At[w.Rel] = stampOf(st)
		}
	}
	return d, nil
}

// placeOne: write i in place, its take-back noted.
func (p *landPlan) placeOne(i int) error {
	w, to, from := p.l.Writes[i], p.to[i], p.from[i]
	if err := p.s.fault(to); err != nil {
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
		p.back = append(p.back, func() error { return p.s.backFault(to, func() error { return atomicfile.Rename(to, from) }) })
		if w.Text == nil {
			return nil
		}
	}
	old, was := p.before[to]
	if from != "" {
		old, was = p.before[from], true // what the move brought, put back before the move back
	}
	if !w.Puts() {
		if err := atomicfile.Remove(to); err != nil {
			return err
		}
	} else {
		st := p.staged[i]
		p.staged[i] = nil
		if err := st.Place(); err != nil {
			return err
		}
	}
	p.back = append(p.back, func() error { return p.s.backFault(to, func() error { return p.restore(to, old, was) }) })
	return nil
}

// restore: path back to old, or taken away where it wasn't there.
func (p *landPlan) restore(path string, old []byte, was bool) error {
	if !was {
		return atomicfile.Remove(path)
	}
	staged, errs := atomicfile.StageTexts([]string{path}, []string{string(old)}, p.s.opts.Sync)
	if errs[0] != nil {
		return errs[0]
	}
	return staged[0].Place()
}

// takeBack: each write placed taken back, the last first, then the
// folders made; the rels a take-back that failed left changed (none
// where each holds what it held: a write of its own bytes), and why.
func (p *landPlan) takeBack() (left []string, err error) {
	var errs []error
	for j := len(p.back) - 1; j >= 0; j-- {
		if berr := p.back[j](); berr != nil {
			errs = append(errs, berr)
		}
	}
	if len(errs) == 0 {
		return nil, nil
	}
	for i := range p.l.Writes {
		for _, path := range []string{p.to[i], p.from[i]} {
			if path != "" && p.differs(path) {
				left = append(left, p.rel(path))
			}
		}
	}
	p.kept = len(left) > 0 // what is left needs its folders
	return left, errors.Join(errs...)
}

// differs: path holds other than it did before the Landing, or can't be
// read: taken as changed.
func (p *landPlan) differs(path string) bool {
	old, was := p.before[path]
	b, err := os.ReadFile(path)
	if err != nil {
		return !(notThere(err) && !was)
	}
	return !was || string(b) != string(old)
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
	for i, w := range p.l.Writes {
		if p.failed[i] != nil {
			continue
		}
		rels = append(rels, w.Rel)
		if p.from[i] != "" {
			rels = append(rels, w.From)
		}
	}
	return rels
}

// fault: the test's failure of the write at path (failAt), nil without.
func (s *Store) fault(path string) error {
	if s.failAt == nil {
		return nil
	}
	return s.failAt("write", path)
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
