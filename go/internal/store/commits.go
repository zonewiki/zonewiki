// What the history says about its commits: where HEAD is, which commit
// comes after which, what a commit has of a file, and whether a commit
// touched a folder or names an author. Facts only: who reads what of them
// is access's (listChangeHidden) and a name's owner's
// (FolderHasHistory, a sign-up's name). Each answers ok false (or an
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
// store's); an error where the folder can't be opened.
func storeHistory(dir string) (storage.History, error) {
	gs, err := gitstore.Open(dir, historyNames, gitstore.Options{})
	if err != nil {
		return nil, err
	}
	return gs, nil
}

// history: the wiki's history as its folder is now (storeHistory), and a
// context within GitTimeout to ask it in; cancel ends it.
func (st *Store) history() (h storage.History, ctx context.Context, cancel context.CancelFunc, err error) {
	ctx, cancel = context.WithTimeout(context.Background(), history.GitTimeout)
	if h, err = storeHistory(st.Cfg.Data); err != nil {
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

// Parents: the commit sha's parents, first first (none for a root
// commit); ok false where the history couldn't say.
func (st *Store) Parents(sha string) (parents []string, ok bool) {
	if !commitRev(sha) {
		return nil, false
	}
	h, ctx, cancel, err := st.history()
	if err != nil {
		return nil, false
	}
	defer cancel()
	v, ok := versionOf(ctx, h, sha)
	if !ok {
		return nil, false
	}
	c, err := h.Change(ctx, v)
	if err != nil {
		return nil, false
	}
	parents = []string{}
	for _, p := range c.Parents {
		parents = append(parents, string(p))
	}
	return parents, true
}

// HasFile: whether the commit at has the file rel (relative to the wiki);
// ok false where the history couldn't say, never read as "not there"
// (only the History's ErrNotExist is that).
func (st *Store) HasFile(at, rel string) (has, ok bool) {
	if !commitRev(at) {
		return false, false
	}
	h, ctx, cancel, err := st.history()
	if err != nil {
		return false, false
	}
	defer cancel()
	v, ok := versionOf(ctx, h, at)
	if !ok {
		return false, false
	}
	f, err := h.OpenAt(ctx, v, rel)
	switch {
	case err == nil:
		f.Close()
		return true, true
	case errors.Is(err, storage.ErrNotExist):
		return false, true
	}
	return false, false
}

// HasCommit: whether the history has a commit by the user named (its
// author <user@zone>, or <user@leaf> as Zonewiki wrote it from 2026-10-27
// to 10-31 (history.AuthorEmail), as written: no mailmap; "": anyone)
// that touched something in one of folders (in any case, each a folder's
// name, not a pattern; none: anything). false with no error where there
// is no repository, or no commit at all; an error where the history
// couldn't say, or .git can't be looked at (history.HasGitDir): what that
// counts as is the caller's.
func (st *Store) HasCommit(user string, folders ...string) (bool, error) {
	if there, err := history.HasGitDir(st.Cfg.Data); !there || err != nil {
		return false, err
	}
	h, ctx, cancel, err := st.history()
	if err != nil {
		return false, err
	}
	defer cancel()
	found := false
	err = h.Log(ctx, storage.LogAsk{In: scopeOf(folders), Fold: len(folders) > 0, Author: user, Max: 1}, func(storage.Change) bool {
		found = true
		return false
	})
	if err != nil {
		return false, err
	}
	return found, nil
}
