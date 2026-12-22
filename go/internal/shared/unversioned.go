// What isn't committed (storage.History's Unversioned, B6.4b2c): the
// files a write commits first (keepPending, CommitOthersDrafts), the
// Uncommitted list (UncommittedFiles), a file's uncommitted diff
// (UncommittedDiff) and the page view's "changed" line (PageChange), read
// from the pages' store's history, not from git status run above the
// store.

package shared

import (
	"context"
	"errors"
	"fmt"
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
// history couldn't say: never "none".
func (sh *Shared) UnversionedFiles(ctx context.Context, ask storage.UnversionedAsk) ([]storage.Unversioned, error) {
	if !sh.Cfg.Caps.History {
		return nil, nil
	}
	us, err := sh.unversionedIn(ctx, ask)
	if err != nil {
		return nil, err
	}
	out := us[:0]
	for _, u := range us {
		if !strings.HasSuffix(u.Rel, "/") {
			out = append(out, u)
		}
	}
	return out, nil
}

// unversionedIn: the files ask picks that aren't as committed, asked of
// the store its Rel is kept in (none for a rel in no store), or of each
// store its In reaches, in the stores' order.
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
	err := sh.HistoriesIn(storage.LogAsk{In: ask.In}, func(h storage.History) error {
		us, err := h.Unversioned(ctx, ask)
		all = append(all, us...)
		return err
	})
	return all, err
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

// UncommittedFiles: the files in in, the parts of the wiki the list is
// for (SeenPartsScope of its reader; no other part is asked, so one that
// can't be read stops nobody who doesn't see it), not as committed, each with when it
// last changed on disk (UncommittedFileOf; no slug or title:
// UncommittedEntries reads those), in the order the history gives them;
// none without git. A file a hand
// "git mv" moved is two: its old name (removed) and its new one. An
// error where the history couldn't say which they are, never an empty
// list in its place.
func (sh *Shared) UncommittedFiles(in storage.Scope) ([]history.UncommittedFile, error) {
	us, err := sh.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: in})
	if err != nil {
		return nil, err
	}
	var files []history.UncommittedFile
	for _, u := range us {
		files = append(files, sh.UncommittedFileOf(u.Rel))
	}
	return files, nil
}

// UncommittedSeen: UncommittedFiles of the parts of the wiki user sees
// (SeenPartsScope): which of the files they see is judged by the caller,
// each by itself. The error where one of those parts couldn't say.
func (sh *Shared) UncommittedSeen(user access.Asker) ([]history.UncommittedFile, error) {
	in, err := sh.SeenPartsScope(user)
	if err != nil {
		return nil, err
	}
	return sh.UncommittedFiles(in)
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
// couldn't say (what it gave then is no answer to keep).
func (sh *Shared) PageChange(rel, path string) (dirty bool, at time.Time, ok bool) {
	ctx := context.Background()
	us, err := sh.unversionedIn(ctx, storage.UnversionedAsk{Rel: rel})
	if err == nil && len(us) > 0 {
		return true, time.Time{}, true
	}
	ok = err == nil
	if name, in := sh.WikiRel(path); in {
		_, h, err := sh.HistoryOfRel(name)
		if errors.Is(err, storage.ErrNotExist) {
			return false, time.Time{}, ok // a file in no store: never committed
		} else if err != nil {
			return false, time.Time{}, false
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
	return false, at, ok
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
func PendingUnknown(err error) error {
	if err == nil {
		return nil
	}
	oplog.Logf("which pages have text not in git yet: %v", err)
	return pagefiles.WriteFailed("nothing was changed: which pages have text not in git yet couldn't be read", errors.New("see Zonewiki's log"))
}
