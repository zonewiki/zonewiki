// What a change across stores (LandSequence) is asked before its first part
// lands: that each file is as it was read, each store keeps a history, git
// ignores none of the files put and looks at each one put or taken away, and
// each of their folders can be written in.

package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/oplog"
	"zonewiki/internal/refusal"
	"zonewiki/internal/router"
	"zonewiki/internal/storage"

	"golang.org/x/sys/unix"
)

// The steps of a sequence, where a test (Steps) or the fault matrix may
// stop it as a kill would: what is on disk then is what stays.
const (
	// StepIntent: every part checked, part 1 not yet landed. Open to wikitest,
	// whose tests stop a sequence there.
	//
	//zone:door wikitest
	StepIntent Step = "intent"
	// StepPart: a part landed, the next not yet. Open to wikitest,
	// whose tests stop a sequence there.
	//
	//zone:door wikitest
	StepPart Step = "part"
	// StepLand: a later part about to land: a stop there fails it as its
	// landing would, nothing placed. Open to wikitest, whose tests stop a
	// sequence there.
	//
	//zone:door wikitest
	StepLand Step = "land"
)

// SequenceHistoryRefused: a refusal (RefusedConflict, nothing
// written) where the store key keeps no history: the wiki keeps none,
// or the start set up no repository for it (GitSetup never ran), as the store holds it, no disk read; one
// (RefusedInvalid) in its own words where key is none of the wiki's
// stores, and the plain refusal where it is closed or not made yet, both as
// a landing there is told (keyOf).
// A sequence needs it: a part after the first lands only where those before
// it are committed. Nil where it keeps one. Asked again by the checks of a
// move across stores (pages' historyAcrossRefused), so its dialog says it.
// Open to storetest, which asks it for the stores not made yet.
//
//zone:door storetest
func (st *Store) SequenceHistoryRefused(key storage.StoreKey) error {
	switch at, err := st.keyOf(path.Join(string(key), "index.md")); {
	case err != nil && !errors.Is(err, storage.ErrBadName):
		return err
	case err != nil || at != key:
		oplog.Logf("a sequence refused: %q is none of the wiki's stores", key)
		return refusal.Refuse(MsgSequenceNoStore)
	}
	if r := st.repoOf(key); st.Cfg.Caps.History && r.isSetUp(r.dir()) {
		return nil
	}
	oplog.Logf("a sequence refused: the store %q keeps no history", key)
	return refusal.RefuseAs(refusal.RefusedConflict, msgSequenceNoHistory)
}

// IgnoredError: a change across stores refused, nothing written, as git
// ignores Rels (wiki rels), files it puts. Its words name none of them, as
// its user may not see where they lie (access's IgnoredSaid names one).
type IgnoredError struct{ Rels []string }

// Error: the refusal's words.
func (e *IgnoredError) Error() string { return e.Unwrap().Error() }

// Unwrap: the refusal, for refusal.RefusalOf.
func (e *IgnoredError) Unwrap() error {
	return refusal.RefuseAs(refusal.RefusedConflict, msgSequenceIgnored)
}

// ignoredRefused: a refusal (IgnoredError, nothing written) where git
// ignores a file p puts: its commit would leave it out without an error, and
// what p's sequence takes away then would be in no version of its new place.
// An error too where git can't say.
func (st *Store) ignoredRefused(p *seqPart) error {
	ignored, err := st.ignoredOf(p.Key, putRels(p.l.Writes))
	switch {
	case err != nil:
		return fmt.Errorf("a sequence's store %q, what git ignores there: %w: refused, nothing written", p.Key, err)
	case len(ignored) == 0:
		return nil
	}
	oplog.Logf("a sequence refused: git ignores %q", ignored)
	return &IgnoredError{Rels: ignored}
}

// markedRefused: a MarkedError, nothing written, where p writes or takes away
// a file git was told not to look at (gitstore.Marked): p's store would refuse
// to take it away, and would write it and not commit it, so the sequence would
// stop there, what it moves in both places. An error too where git can't say.
func (st *Store) markedRefused(p *seqPart) error {
	rels := partRels(p.l.Writes)
	for _, w := range p.l.Writes {
		if w.From != "" {
			rels = append(rels, w.From)
		}
	}
	marked, err := st.askedOf(p.Key, rels, gitstore.Marked)
	switch {
	case err != nil:
		return fmt.Errorf("a sequence's store %q, what git was told not to look at there: %w: refused, nothing written", p.Key, err)
	case len(marked) == 0:
		return nil
	}
	oplog.Logf("a sequence refused: %v", &storage.MarkedError{Rel: marked[0]})
	return &MarkedError{Rel: marked[0]}
}

// innerOf: the store key's name for the wiki's rel; an error where rel isn't
// of that store.
func innerOf(key storage.StoreKey, rel string) (string, error) {
	in, ok := router.RelsOf(key).Inner(rel)
	if !ok {
		return "", fmt.Errorf("%q isn't of the store %q", rel, key)
	}
	return in, nil
}

// ignoredOf: those of rels, files of the store key there or not, that its
// git takes into no version (gitstore.Ignored); an error where git
// can't say.
func (st *Store) ignoredOf(key storage.StoreKey, rels []string) ([]string, error) {
	return st.askedOf(key, rels, gitstore.Ignored)
}

// askedOf: those of rels, files of the store key, that ask (gitstore.Ignored,
// Marked) names of its git; an error where git can't say.
func (st *Store) askedOf(key storage.StoreKey, rels []string, ask func(git gitstore.Git, what string, rels []string) ([]string, error)) ([]string, error) {
	inner := make([]string, len(rels))
	for i, rel := range rels {
		in, err := innerOf(key, rel)
		if err != nil {
			return nil, err
		}
		inner[i] = in
	}
	named, err := ask(st.repoOf(key), "a change across stores", inner)
	return slices.DeleteFunc(slices.Clone(rels), func(rel string) bool {
		in, _ := router.RelsOf(key).Inner(rel)
		return !slices.Contains(named, in)
	}), err
}

// FolderError: a change across stores refused, nothing written, as one of its
// folders can't be written in (foldersRefused); for errors.Is. Its words name
// no folder, which its user may not see; the log does. Open to the doors: a
// dialog can't tell it from the names typed, so the web answers it itself.
//
//zone:door
type FolderError struct{}

// Error: the refusal's words.
func (e FolderError) Error() string { return e.Unwrap().Error() }

// Unwrap: the refusal, for refusal.RefusalOf.
func (FolderError) Unwrap() error {
	return refusal.RefuseAs(refusal.RefusedConflict, msgSequenceFolder)
}

// foldersRefused: a FolderError where a file p puts, or one it takes
// away, is in a folder Zonewiki can't write in: found out as p lands, after
// the parts before it, what moves would stay in its old place too, for all
// who read there. A write that may fail alone (MayFail) isn't asked in the
// last part, where it stops nothing; in one before it does (committed). A
// folder locked after this still stops the sequence between its parts.
func (st *Store) foldersRefused(p *seqPart, last bool) error {
	root := st.repoOf(p.Key).dir()
	for _, w := range p.l.Writes {
		for _, rel := range []string{w.Rel, w.From} {
			if w.MayFail && last || rel == "" {
				continue
			}
			inner, ok := router.RelsOf(p.Key).Inner(rel)
			if !ok {
				return fmt.Errorf("%q isn't of the store %q: refused, nothing written", rel, p.Key)
			}
			if err := folderWritable(root, filepath.Join(root, filepath.FromSlash(inner)), rel == w.From || w.Removes()); err != nil {
				oplog.Logf("a sequence refused: the folder of %q can't be written in: %v", rel, err)
				return FolderError{}
			}
		}
	}
	return nil
}

// folderWritable: nil where the file at path, in root, can be put, or taken
// away (takes), as far as its folder says: the nearest one there, up to
// root, may be written in. One to take away that isn't there needs none. The
// kernel is asked (access(2), which knows root, access lists and a
// read-only mount), not a file made: a start sweeps no _tasks/, so a kill
// would leave one there.
func folderWritable(root, path string, takes bool) error {
	if takes {
		if _, err := os.Lstat(path); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
	}
	for dir := filepath.Dir(path); ; dir = filepath.Dir(dir) {
		if err := unix.Access(dir, unix.W_OK|unix.X_OK); !errors.Is(err, fs.ErrNotExist) || dir == root {
			return err
		}
	}
}

// openPagesNow: the wiki's pages as OpenPages opened them for its
// folder; an error where it hasn't (nothing to read a sequence's files from).
func (st *Store) openPagesNow() (Pages, error) {
	st.pageStore.Lock()
	defer st.pageStore.Unlock()
	if st.pageStore.pages == nil || st.pageStore.data != st.Cfg.Data {
		return nil, fmt.Errorf("the pages' store isn't open for %s: a sequence refused, nothing written", st.Cfg.Data)
	}
	return st.pageStore.pages, nil
}

// partChecked: nil where p, the last part or not, can land as far as can be told now: each of its
// Expects holds (sequenceStamp), each upload's bytes can be read, its store
// keeps a history (SequenceHistoryRefused) whose head can be read, git ignores no file it puts
// (ignoredRefused) and looks at each it writes or takes away (markedRefused), and its
// folders can be written in (foldersRefused). Else a refusal or an error, nothing written.
func (st *Store) partChecked(ctx context.Context, pages Pages, p *seqPart, last bool) error {
	for _, e := range p.l.Expect {
		switch at, err := sequenceStamp(ctx, pages, e.Rel); {
		case err != nil:
			return fmt.Errorf("a sequence's %q can't be read: %w: refused, nothing written", e.Rel, err)
		case at != e.At:
			return fmt.Errorf("a sequence's %q: %w: refused, nothing written", e.Rel, storage.ErrChanged)
		}
	}
	for _, w := range p.l.Writes {
		if w.Body == nil {
			continue
		}
		if err := w.Body(io.Discard); err != nil {
			return fmt.Errorf("a sequence's upload %q can't be read: %w: refused, nothing written", w.Rel, err)
		}
	}
	if err := st.SequenceHistoryRefused(p.Key); err != nil {
		return err
	}
	h, err := pages.HistoryOf(p.Key)
	if err == nil {
		_, err = h.Head(ctx)
	}
	if err != nil {
		return fmt.Errorf("a sequence's store %q, its head: %w: refused, nothing written", p.Key, err)
	}
	if err := st.ignoredRefused(p); err != nil {
		return err
	}
	if err := st.markedRefused(p); err != nil {
		return err
	}
	return st.foldersRefused(p, last)
}

// sequenceStamp: the stamp of the wiki's rel as pages hold it now: a page's
// (Read, its slug rel without ".md"), else a file's (Files' Open); the zero
// one where neither is there. Any other error is returned, never "not there".
func sequenceStamp(ctx context.Context, pages Pages, rel string) (storage.Stamp, error) {
	if slug, ok := strings.CutSuffix(rel, ".md"); ok {
		_, at, err := pages.Read(ctx, slug)
		if err == nil || !errors.Is(err, storage.ErrNotExist) {
			return at, err
		}
	}
	f, err := pages.Files().Open(ctx, rel)
	switch {
	case errors.Is(err, storage.ErrNotExist):
		return storage.Stamp{}, nil
	case err != nil:
		return storage.Stamp{}, err
	}
	defer f.Close()
	return f.Info().At, nil
}
