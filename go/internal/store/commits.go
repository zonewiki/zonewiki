// What the history says about its commits: where HEAD is, and which
// commit comes after which (what a version has of a file, and whether one
// touched a folder or names an author, access asks the History itself:
// listChangeHidden, HistoryHas). Each answers ok false (or an
// error) where the history couldn't say, never "none". Each asks the git
// store's History (storage.History), each within GitTimeout.

package store

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// commitRevRE: what commitRev lets through.
var commitRevRE = regexp.MustCompile(`^(?:[0-9a-f]{7,64}\^?|HEAD)$`)

// commitRev: rev names a commit as the operations here take one: its id
// (SHA-1 or SHA-256, whole or its start), the same followed by "^" (its
// first parent), or HEAD; anything else (an option, a range) isn't handed
// to the history.
func commitRev(rev string) bool { return commitRevRE.MatchString(rev) }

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
	if keys := st.storeKeys(); len(keys) != 1 || keys[0] != "" {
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

// versionOf: the version rev (commitRev's) names as h takes it: HEAD its
// Head, an id followed by "^" its first parent; ok false where it names
// none or h couldn't say. An id alone is handed on as it is.
func versionOf(ctx context.Context, h storage.History, rev string) (storage.Version, bool) {
	switch id, parent := strings.CutSuffix(rev, "^"); {
	case rev == "HEAD":
		v, err := h.Head(ctx)
		return v, err == nil && v != ""
	case parent:
		c, err := h.Change(ctx, storage.Version(id))
		if err != nil || len(c.Parents) == 0 {
			return "", false
		}
		return c.Parents[0], true
	}
	return storage.Version(rev), true
}

// scopeOf: the folders (relative to the wiki) as a scope of the history:
// each with what lies below it; none, or one that is the top (""), the
// whole wiki.
func scopeOf(folders []string) storage.Scope {
	if len(folders) == 0 || slices.Contains(folders, "") {
		return storage.Whole()
	}
	return storage.Under(folders...)
}

// Head: the commit HEAD is at, and ok false where the history couldn't
// say; "" with ok true: the repository has no commit at all (HEAD names a
// branch not made yet, and no ref is there). HEAD naming no commit while
// refs are there, or detached at one git can't find: ok false.
func (st *Store) Head() (sha string, ok bool) {
	h, ctx, cancel, err := st.history()
	if err != nil {
		return "", false
	}
	defer cancel()
	v, err := h.Head(ctx)
	return string(v), err == nil
}

// IsAncestor: whether the commit a is b or in b's history; ok false where
// the history couldn't say (either isn't a commit, or a read failed).
// Tests' alone: no code of Zonewiki calls it, and it takes git's ids
// (history.ShaRE), no other store's.
func (st *Store) IsAncestor(a, b string) (is, ok bool) {
	if !commitRev(a) || !commitRev(b) {
		return false, false
	}
	h, ctx, cancel, err := st.history()
	if err != nil {
		return false, false
	}
	defer cancel()
	va, okA := versionOf(ctx, h, a)
	vb, okB := versionOf(ctx, h, b)
	if !okA || !okB {
		return false, false
	}
	err = h.Log(ctx, storage.LogAsk{In: storage.Whole(), After: va, Upto: vb, Max: 1}, func(storage.Change) bool { return false })
	if !errors.Is(err, storage.ErrNoVersion) {
		return err == nil, err == nil
	}
	// Not in b's line, or either no commit at all: asked of each.
	for _, v := range []storage.Version{va, vb} {
		if _, err := h.Change(ctx, v); err != nil {
			return false, false
		}
	}
	return false, true
}

// CommittedSince: whether a commit after the commit sha, up to HEAD,
// touched something under one of the folders (relative to the wiki;
// none: anything); ok false where the history couldn't say, and where sha
// is no longer in HEAD's line (a history rewritten: the caller looks
// again).
func (st *Store) CommittedSince(sha string, folders ...string) (committed, ok bool) {
	if !commitRev(sha) {
		return false, false
	}
	h, ctx, cancel, err := st.history()
	if err != nil {
		return false, false
	}
	defer cancel()
	v, ok := versionOf(ctx, h, sha)
	if !ok {
		return false, false
	}
	err = h.Log(ctx, storage.LogAsk{In: scopeOf(folders), After: v, Max: 1}, func(storage.Change) bool {
		committed = true
		return false
	})
	return committed, err == nil
}
