// The wiki's newest versions, as the history (storage.History) keeps
// them: what the undo offers (UndoOffers' latest) and the task undo's
// order read of the latest ones (B6.4b1 and b2 move them onto it).

package content

import (
	"context"
	"errors"
	"zonewiki/internal/storage"
)

// latestVersions: the wiki's n newest versions, newest first (a version
// never before its children), each with its files (none for a version
// that changed no file, as git lists one); none for n < 1. An
// error where the history couldn't give them, or the wiki's store keeps
// none: never an empty list for a failure.
func (cn *Content) latestVersions(ctx context.Context, n int) ([]storage.Change, error) {
	if n < 1 {
		return nil, nil
	}
	h, ok := storage.HistoryOf(cn.PageStore())
	if !ok {
		return nil, errors.New("the wiki's store keeps no history")
	}
	var out []storage.Change
	if err := h.Log(ctx, storage.LogAsk{In: storage.Whole(), Max: n, Files: true}, func(c storage.Change) bool {
		out = append(out, c)
		return true
	}); err != nil {
		return nil, err
	}
	return out, nil
}
