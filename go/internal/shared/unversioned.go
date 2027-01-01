// What isn't committed (storage.History's Unversioned, B6.4b2c): the
// files a write commits first (keepPending, CommitOthersDrafts), the
// Uncommitted list (UncommittedSeen), a file's uncommitted diff
// (UncommittedDiff) and the page view's "changed" line (PageChange), read
// from the pages' store's history, not from git status run above the
// store.

package shared

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// UnversionedFiles: the files ask picks that aren't as committed, in
// the order the history gives them; none without git (as there is
// nothing to commit). A folder of its own (a repository inside the
// wiki, "sub/") is left out, as the list never had it. An error where the
// history couldn't say: never "none"; with ask.Strict a storage.Skipped
// (OnlySkipped) comes with the files.
func (sh *Shared) UnversionedFiles(ctx context.Context, ask storage.UnversionedAsk) ([]storage.Unversioned, error) {
	if !sh.Cfg.Caps.History {
		return nil, nil
	}
	us, err := sh.unversionedIn(ctx, ask)
	if err != nil && !storage.OnlySkipped(err) {
		return nil, err
	}
	out := us[:0]
	for _, u := range us {
		if !strings.HasSuffix(u.Rel, "/") {
			out = append(out, u)
		}
	}
	return out, err
}

// unversionedIn: the files ask picks that aren't as committed, asked of
// the store its Rel is kept in (none for a rel in no store), or of each
// store its In reaches, in the stores' order, past what one skipped
// (ask.Strict: storage.Skipped, joined).
func (sh *Shared) unversionedIn(ctx context.Context, ask storage.UnversionedAsk) ([]storage.Unversioned, error) {
	if ask.Rel != "" {
		_, h, err := sh.HistoryOfRel(ask.Rel)
		if errors.Is(err, storage.ErrNotExist) {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
		return h.Unversioned(ctx, ask)
	}
	var all []storage.Unversioned
	var skipped error
	err := sh.HistoriesIn(storage.LogAsk{In: ask.In}, func(h storage.History) error {
		us, err := h.Unversioned(ctx, ask)
		all = append(all, us...)
		if storage.OnlySkipped(err) {
			skipped, err = errors.Join(skipped, err), nil
		}
		return err
	})
	return all, errors.Join(err, skipped)
}

// unversionedAmong: UnversionedFiles of ask, for a caller that asks of the
// files rels alone, all in ask: one the history passed over, as in a folder
// it can't open, is asked by itself, and an error where that can't tell
// either; a folder that holds none of them stops nothing. A file the history
// couldn't look at speaks for its whole folder, which it can't go into.
func (sh *Shared) unversionedAmong(rels []string, ask storage.UnversionedAsk) ([]storage.Unversioned, error) {
	ask.Strict = true
	us, err := sh.UnversionedFiles(context.Background(), ask)
	sk, skipped := storage.SkippedOf(err)
	if !skipped {
		return us, err
	}
	shut, unnamed := slices.Clone(sk.Folders), len(sk.Entries) > len(sk.Folders)+len(sk.Files) // unnamed: any may be it
	for _, rel := range sk.Files {
		shut = append(shut, path.Dir(rel))
	}
	told := map[string]bool{}
	for _, u := range us {
		told[u.Rel] = true
	}
	for _, rel := range rels {
		passed := unnamed || slices.ContainsFunc(shut, func(dir string) bool { return strings.HasPrefix(rel, dir+"/") })
		if told[rel] || !passed {
			continue
		}
		more, err := sh.UnversionedFiles(context.Background(), storage.UnversionedAsk{Rel: rel, Ignored: ask.Ignored})
		if err != nil {
			return nil, err
		}
		us = append(us, more...)
	}
	return us, nil
}

// IsUncommitted: the file at path (in the wiki's folder) isn't as
// committed: an auto-save left, an edit on disk, never committed. False
// without git or outside the wiki; an error where the history couldn't
// say (never "committed").
func (sh *Shared) IsUncommitted(path string) (bool, error) {
	rel, ok := sh.WikiRel(path)
	if !ok {
		return false, nil
	}
	us, err := sh.UnversionedFiles(context.Background(), storage.UnversionedAsk{Rel: rel})
	return len(us) > 0, err
}

// GitIgnored: those of the files rels (from the wiki's folder) the
// history takes into no version, as git ignores them (.gitignore), in the
// order given: what is written there is kept nowhere else, and a text
// written over or deleted is gone. Never a file git tracks, in an ignored
// folder too. Of the disk as it is: a file to be deleted is asked before.
// None without git, where nothing is said of versions. An error where the
// history couldn't say: never "none", its caller says or claims nothing of
// versions. One question for one file; for several, one of their folders
// (unversionedAmong).
func (sh *Shared) GitIgnored(rels ...string) ([]string, error) {
	if len(rels) == 0 {
		return nil, nil
	}
	ask := storage.UnversionedAsk{Rel: rels[0], Ignored: true}
	if len(rels) > 1 {
		var folders []string
		for _, rel := range rels {
			folder, _ := path.Split(rel)
			folders = append(folders, strings.TrimSuffix(folder, "/"))
		}
		slices.Sort(folders)
		ask = storage.UnversionedAsk{In: storage.In(slices.Compact(folders)...), Ignored: true}
	}
	us, err := sh.unversionedAmong(rels, ask)
	if err != nil {
		return nil, err
	}
	hidden := map[string]bool{}
	for _, u := range us {
		if u.How == storage.Ignored {
			hidden[u.Rel] = true
		}
	}
	var out []string
	for _, rel := range rels {
		if hidden[rel] {
			out = append(out, rel)
		}
	}
	return out, nil
}

// UncommittedSeen: the files not as committed of the parts of the wiki
// user sees (SeenPartsScope: no other part is asked, so one that can't be
// read stops nobody who doesn't see it), each with when it last changed on
// disk (UncommittedFileOf; no slug or title: UncommittedEntries reads
// those), in the order the history gives them; none without git. Which of
// the files user sees is judged by the caller, each by itself. A file a
// hand "git mv" moved is two: its old name (removed) and its new one. An
// error where the history of one of those parts couldn't say which they
// are, never an empty list in its place; where only a folder in one couldn't
// be opened, or a file looked at, a storage.Skipped (OnlySkipped) with the
// others: a list says so beside them. rel: of the part that file lies in
// alone, so that another of the user's that can't be read doesn't stop what
// is done to it ("": of all).
func (sh *Shared) UncommittedSeen(user access.Asker, rel string) ([]history.UncommittedFile, error) {
	in, err := sh.SeenPartsScope(user, rel)
	if err != nil {
		return nil, err
	}
	us, err := sh.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: in, Strict: true})
	if err != nil && !storage.OnlySkipped(err) {
		return nil, err
	}
	var files []history.UncommittedFile
	for _, u := range us {
		files = append(files, sh.UncommittedFileOf(u))
	}
	return files, err
}

// UncommittedDiff: what is changed in the file at path since its last
// commit, as a patch (a file never committed: all of it added); "" for
// none. An error where the history couldn't say, never "" as if there
// were none.
func (sh *Shared) UncommittedDiff(ctx context.Context, path string) (string, error) {
	rel, ok := sh.WikiRel(path)
	if !ok {
		return "", fmt.Errorf("not a file of the wiki: %s", path)
	}
	_, h, err := sh.HistoryOfRel(rel)
	if err != nil {
		return "", err // storage.ErrNotExist for a file in no store
	}
	return h.Diff(ctx, storage.DiffAsk{FromRel: rel})
}

// PageChange: whether the page's file (rel, as the page's slug names it)
// differs from its last commit, or was never committed (dirty), and else
// when the file at path (where the page's slug leads) was last committed
// under this name (zero where it never was); ok false where the history
// couldn't say (what it gave then is no answer to keep). ignored: git
// ignores the file (GitIgnored), told by the same question, so a page view
// asks git nothing more for it; never dirty then, as nothing commits it.
func (sh *Shared) PageChange(rel, path string) (dirty, ignored bool, at time.Time, ok bool) {
	ctx := context.Background()
	us, err := sh.unversionedIn(ctx, storage.UnversionedAsk{Rel: rel, Ignored: true})
	if err == nil && len(us) > 0 {
		ignored = slices.ContainsFunc(us, func(u storage.Unversioned) bool { return u.How == storage.Ignored })
		return !ignored, ignored, time.Time{}, true
	}
	ok = err == nil
	if name, in := sh.WikiRel(path); in {
		_, h, err := sh.HistoryOfRel(name)
		if errors.Is(err, storage.ErrNotExist) {
			return false, false, time.Time{}, ok // a file in no store: never committed
		} else if err != nil {
			return false, false, time.Time{}, false
		}
		// The history's Log of one name, not followed through moves, which
		// would walk the whole history (0.1 s at 200,000 commits, where the
		// commit-graph's filters answer in 5 ms).
		err = h.Log(ctx, storage.LogAsk{Rel: name, Max: 1}, func(c storage.Change) bool {
			at = c.At
			return false
		})
		ok = ok && err == nil
	}
	return false, false, at, ok
}

// HistoryStampAt: the stamp of the history rel is kept in
// (storage.History's Stamp), for the page view's cache of what the
// history says of a page, which also keys by the page's own file: a
// commit in another store leaves it be. An error where it can't be told
// (rel no store's too).
func (sh *Shared) HistoryStampAt(ctx context.Context, rel string) (storage.Stamp, error) {
	_, h, err := sh.HistoryOfRel(rel)
	if err != nil {
		return storage.Stamp{}, err
	}
	return h.Stamp(ctx)
}

// PendingUnknown: the refusal of a write (a page's, a task write's
// catch-up) where git couldn't say which
// pages hold text not in git yet (err; nil: none), its words in the log
// alone: git status reads the whole wiki, so they may name any file of it.
// Open to pages and tasks, whose writes are refused with it.
//
//zone:door pages tasks
func PendingUnknown(err error) error {
	if err == nil {
		return nil
	}
	oplog.Logf("which pages have text not in git yet: %v", err)
	return pagefiles.NothingWritten("which pages have text not in git yet couldn't be read", errors.New("see Zonewiki's log"))
}
