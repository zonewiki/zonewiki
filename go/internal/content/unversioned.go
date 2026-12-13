// What isn't committed (storage.History's Unversioned, B6.4b2c): the
// files a write commits first (keepPending, commitOthersDraft) and the
// History page's list read from the pages' store's history, not from git
// status run above the store.

package content

import (
	"context"
	"errors"
	"strings"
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

// isUnversioned: the file at path (in the wiki's folder) isn't as
// committed: an auto-save left, an edit on disk, never committed. False
// without git or outside the wiki; an error where the history couldn't
// say (never "committed").
func (cn *Content) isUnversioned(path string) (bool, error) {
	rel, ok := cn.WikiRel(path)
	if !ok {
		return false, nil
	}
	us, err := cn.unversionedFiles(context.Background(), storage.UnversionedAsk{Rel: rel})
	return len(us) > 0, err
}
