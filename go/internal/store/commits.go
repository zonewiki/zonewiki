// The wiki's history as the layers of the store read it: the git store's
// History (storage.History), each read within GitTimeout. What a version
// holds and did is asked of it directly (Access.HistoryIn, the history of
// the version's store; versionreads.go lists a version's files).

package store

import (
	"context"
	"errors"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// historyNames: the name rules of the git store the history is read
// through (storeHistory): no page's, as it reads no page, only versions.
var historyNames = storage.NameRules{Page: func(string) bool { return false }}

// storeHistory: the history of the wiki in the folder dir (the git
// store's), its Unversioned naming each draft's writer from drafts (the
// wiki's, the repository ""'s drafts); an error where the folder can't be opened, and
// without drafts: a history read without them would name every draft's
// writer nobody.
func storeHistory(dir string, drafts *gitstore.DraftMap) (storage.History, error) {
	if drafts == nil {
		return nil, errors.New("history: opened without the wiki's drafts")
	}
	gs, err := gitstore.Open(dir, historyNames, gitstore.Options{Drafts: drafts})
	if err != nil {
		return nil, err
	}
	return gs, nil
}

// history: the wiki's history as its folder is now: its store ""'s,
// the one OpenPages opened (keptHistory), or before it is, the git
// store's opened for it (storeHistory; the store openStore names: an
// error), and a context within GitTimeout to ask it in; cancel ends it.
// errSeveralStores where the wiki is kept in several: none is the whole's.
func (st *Store) history() (h storage.History, ctx context.Context, cancel context.CancelFunc, err error) {
	ctx, cancel = context.WithTimeout(context.Background(), history.GitTimeout)
	if h, ok := st.keptHistory(); ok {
		return h, ctx, cancel, nil
	}
	if keys, err := st.storeKeys(); err != nil {
		cancel()
		return nil, ctx, cancel, err
	} else if len(keys) != 1 || keys[0] != "" {
		cancel()
		return nil, ctx, cancel, errSeveralStores // not the folder above the stores' as a history
	}
	if openStore != nil {
		s, ok := st.pagesOpened()
		if !ok {
			cancel()
			return nil, ctx, cancel, errors.New("the wiki's store isn't open: no history to read")
		}
		return s, ctx, cancel, nil
	}
	if h, err = storeHistory(st.Cfg.Data, &st.repoOf("").drafts); err != nil {
		cancel()
	}
	return h, ctx, cancel, err
}

// LogAtRoot: ask asked of the git history of the repository at dir, within
// history.ScanTimeout, see called as its Log calls it; an error where dir
// has none, never no versions. The folder of a wiki in the old layout,
// whose one repository is at its top: the format's one pass over it for the
// last-change table (design-6c 8, D6). No Store's table is asked: it serves
// no such wiki.
func LogAtRoot(dir string, ask storage.LogAsk, see func(storage.Change) bool) error {
	h, err := storeHistory(dir, new(gitstore.DraftMap)) // versions alone are read: no drafts
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), history.ScanTimeout)
	defer cancel()
	return h.Log(ctx, ask, see)
}
