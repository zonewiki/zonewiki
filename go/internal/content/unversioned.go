// What isn't committed (storage.History's Unversioned, B6.4b2c): the
// files a write commits first (keepPending, commitOthersDraft), the
// Uncommitted list (UncommittedFiles), a file's uncommitted diff
// (UncommittedDiff) and the page view's "changed" line (PageChange), read
// from the pages' store's history, not from git status run above the
// store.

package content

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// unversionedFiles: the files ask picks that aren't as committed, in
// the order the history gives them; none without git (as there is
// nothing to commit). A folder of its own (a repository inside the
// wiki, "sub/") is left out, as the list never had it. An error where the
// history couldn't say, or the pages' store keeps none: never "none".
func (cn *Content) unversionedFiles(ctx context.Context, ask storage.UnversionedAsk) ([]storage.Unversioned, error) {
	if !cn.Cfg.GitEnabled {
		return nil, nil
	}
	h, ok := storage.HistoryOf(cn.PageStore())
	if !ok {
		return nil, errors.New("the wiki's store keeps no history")
	}
	us, err := h.Unversioned(ctx, ask)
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

// IsUncommitted: the file at path (in the wiki's folder) isn't as
// committed: an auto-save left, an edit on disk, never committed. False
// without git or outside the wiki; an error where the history couldn't
// say (never "committed").
func (cn *Content) IsUncommitted(path string) (bool, error) {
	rel, ok := cn.WikiRel(path)
	if !ok {
		return false, nil
	}
	us, err := cn.unversionedFiles(context.Background(), storage.UnversionedAsk{Rel: rel})
	return len(us) > 0, err
}

// UncommittedFiles: the files not as committed, under the folders (none,
// or "": the whole wiki), each with when it last changed on disk
// (UncommittedFileOf; no slug or title: UncommittedEntries reads those),
// in the order the history gives them; none without git. A file a hand
// "git mv" moved is two: its old name (removed) and its new one. An
// error where the history couldn't say which they are, never an empty
// list in its place.
func (cn *Content) UncommittedFiles(under ...string) ([]history.UncommittedFile, error) {
	in := storage.Whole()
	if len(under) > 0 && !slices.Contains(under, "") {
		in = storage.Under(under...)
	}
	us, err := cn.unversionedFiles(context.Background(), storage.UnversionedAsk{In: in})
	if err != nil {
		return nil, err
	}
	var files []history.UncommittedFile
	for _, u := range us {
		files = append(files, cn.UncommittedFileOf(u.Rel))
	}
	return files, nil
}

// UncommittedDiff: what is changed in the file at path since its last
// commit, as a patch (a file never committed: all of it added); "" for
// none. An error where the history couldn't say, never "" as if there
// were none.
func (cn *Content) UncommittedDiff(ctx context.Context, path string) (string, error) {
	rel, ok := cn.WikiRel(path)
	if !ok {
		return "", fmt.Errorf("not a file of the wiki: %s", path)
	}
	h, err := cn.wikiHistory()
	if err != nil {
		return "", err
	}
	return h.Diff(ctx, storage.DiffAsk{FromRel: rel})
}

// PageChange: whether the page's file (rel, as the page's slug names it)
// differs from its last commit, or was never committed (dirty), and else
// when the file at path (where the page's slug leads) was last committed
// under this name (zero where it never was); ok false where the history
// couldn't say (what it gave then is no answer to keep).
func (cn *Content) PageChange(rel, path string) (dirty bool, at time.Time, ok bool) {
	h, err := cn.wikiHistory()
	if err != nil {
		return false, time.Time{}, false
	}
	ctx := context.Background()
	us, err := h.Unversioned(ctx, storage.UnversionedAsk{Rel: rel})
	if err == nil && len(us) > 0 {
		return true, time.Time{}, true
	}
	ok = err == nil
	if name, in := cn.WikiRel(path); in {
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

// HistoryStamp: the history's stamp (storage.History's Stamp), for the
// page view's cache of what the history says of a page, which also keys
// by the page's own file; an error where it can't be told.
func (cn *Content) HistoryStamp(ctx context.Context) (storage.Stamp, error) {
	h, err := cn.wikiHistory()
	if err != nil {
		return storage.Stamp{}, err
	}
	return h.Stamp(ctx)
}

// wikiHistory: the pages' store's history; an error for a store that
// keeps none.
func (cn *Content) wikiHistory() (storage.History, error) {
	if h, ok := storage.HistoryOf(cn.PageStore()); ok {
		return h, nil
	}
	return nil, errors.New("the wiki's store keeps no history")
}
