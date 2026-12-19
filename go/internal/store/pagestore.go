// The wiki's pages as its storage backend keeps them (storage.Pages): the
// router over the git store of each of the wiki's repositories (or the
// store openStore names), opened on the name rules the access layer
// hands it, and opened again where a test points the wiki at another
// folder (OpenPages).

package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/oplog"
	"zonewiki/internal/router"
	"zonewiki/internal/storage"
)

// Pages: the wiki's pages as its store keeps them (storage.Pages), with
// what the access layer asks of the store beside them: whether a name is
// taken in any case (storage.Store's Taken), the file a page's slug
// names for the writes that go by paths until Land takes them (PagePath:
// the git store's, until the storage design's B6.1), and its files
// (storage.Store's Files: the uploads and the task files read through it),
// and the history of each of its stores (Keys, HistoryOf, HistoryAt,
// HistoryWith, EachHistory:
// never one of the whole wiki, which is kept in several stores; the
// router's): no history of its own.
type Pages interface {
	storage.Pages
	Taken(ctx context.Context, rel string) (bool, error)
	PagePath(ctx context.Context, slug string) (string, error)
	Files() storage.Files
	Keys() []router.Key
	HistoryOf(key router.Key) (storage.History, error)
	HistoryAt(rel string) (router.Key, storage.History, error)
	HistoryWith(ctx context.Context, v storage.Version) (router.Key, storage.History, error)
	EachHistory(in storage.Scope, folded bool, ask func(key router.Key, h storage.History) error) error
}

// OpenPages: the wiki's pages (Pages) in its folder cfg.Data, in the git
// store or the one openStore names, through the router of the wiki's
// stores (newRouter: one, "", but where a test splits the wiki among
// several; routedPages), holding to rules on every method: the access layer's, which its one
// caller (access's wikiPages, behind Access.PageStore) hands on every call, the same each time (its
// package's pageRules): the store keeps those it was first opened on (a
// caller with other rules would be held to those: functions can't be
// compared, so none is looked for; so a second caller fails
// TestThePageStoreIsOpenedByAccessAlone). Opened once a folder
// (a test may set another) and kept; one whose store "" couldn't be opened (a folder
// whose links can't be followed, a mount not there yet) is tried again on
// the next call, and meanwhile answers every call with why: never "no
// page there".
func (st *Store) OpenPages(rules storage.NameRules) Pages {
	st.pageStore.Lock()
	defer st.pageStore.Unlock()
	ps := &st.pageStore
	if ps.pages != nil && ps.data == st.Cfg.Data {
		return ps.pages
	}
	r := st.newRouter(rules)
	pages, err := routedPages(r)
	if err != nil {
		closeRouter(r)
		// Not wrapped but by the router: a folder not there would read as "no page" (ErrNotExist).
		return unopened{err}
	}
	if ps.router != nil {
		closeRouter(ps.router) // the folder's before: its handles not left open
	}
	ps.data, ps.pages, ps.router = st.Cfg.Data, pages, r
	return pages
}

// newRouter: the router of the wiki's stores on rules: where a rel is
// kept (layoutOf) and which stores there are (storeKeys), as the
// repositories are told it (repoAt: one source), each opened by
// openKept. A store's Land refuses (no git handed in): a write lands
// through the store's Land, which hands it the options of now (lander).
func (st *Store) newRouter(rules storage.NameRules) *router.Router {
	return router.New(st.layoutOf, st.storeKeys, st.openKept, rules)
}

// openKept: the store of key opened on rules: the git store of its
// repository's folder, handed its drafts (for its history's
// Unversioned, whose Writers they name) and its answer to NoRepository;
// or the store openStore names, whose pages have no files and whose
// landings do what the git store's hooks do (diskless): the one store
// "" alone (D5: SQLite keeps a wiki whole).
func (st *Store) openKept(key router.Key, prefix string, rules storage.NameRules) (storage.Store, error) {
	if openStore != nil {
		return st.openBare(key, prefix, rules)
	}
	r := st.repoOf(key)
	return gitstore.Open(r.dir(), rules, gitstore.Options{Drafts: &r.drafts, NoRepository: r.noRepositoryOf(r.dir())})
}

// openBare: the store of key opened on rules with nothing of the
// process's handed in (no drafts, no answer to NoRepository), for a
// question of what it holds alone (contentSize): the git store of its
// repository's folder, or the store openStore names (diskless), which
// keeps a wiki whole: the store "" alone.
func (st *Store) openBare(key router.Key, _ string, rules storage.NameRules) (storage.Store, error) {
	switch {
	case openStore == nil:
		return gitstore.Open(st.repoOf(key).dir(), rules, gitstore.Options{})
	case key != "":
		return nil, fmt.Errorf("the store %q: this wiki's store keeps it whole, in one store", key)
	}
	return st.openPages(st.Cfg.Data, rules)
}

// routedPages: the router r as Pages, its store "" opened now where it
// is one (its error where it can't be: the wiki's folder as before the
// router). Where the store "" is the only one, its grep is handed on
// (grepPagesOf): the git store's git grep, as before the router.
func routedPages(r *router.Router) (Pages, error) {
	keys := r.Keys()
	if !slices.Contains(keys, "") {
		return r, nil
	}
	e, err := r.Store("")
	if err != nil {
		return nil, err
	}
	if g, ok := storage.GrepperOf(e.Raw); ok && len(keys) == 1 {
		return grepPagesOf{r, g}, nil
	}
	return r, nil
}

// keptHistory: the history of the store "" of the router OpenPages
// opened for the folder now, the git store as opened (its rels the
// wiki's); false where none is, the wiki isn't kept whole in it
// (WholeHistory), or it is the store openStore names (pagesOpened).
func (st *Store) keptHistory() (storage.History, bool) {
	if openStore != nil {
		return nil, false
	}
	st.pageStore.Lock()
	r, open := st.pageStore.router, st.pageStore.data == st.Cfg.Data
	st.pageStore.Unlock()
	if r == nil || !open {
		return nil, false
	}
	if keys := r.Keys(); len(keys) != 1 || keys[0] != "" {
		return nil, false
	}
	e, err := r.Store("") // opened by OpenPages already
	if err != nil {
		return nil, false
	}
	return e.Raw, true
}

// grepPagesOf: the router with its one store's grep (storage.Grepper).
type grepPagesOf struct {
	*router.Router
	storage.Grepper
}

// errSeveralStores: the history of the whole wiki asked where it is kept
// in several stores (WholeHistory, history): each store has its own.
var errSeveralStores = errors.New("the wiki is kept in several stores: a history is a store's")

// WholeHistory: the history of the wiki kept whole, its one store ""'s
// (p.HistoryOf("")), for the callers that read the whole wiki's history
// until it is asked per store and merged (the router design's R5); where
// the wiki is kept in several stores, or its store can't be opened, a
// history whose every read fails saying so (unopenedHistory): never one
// store's answer for the wiki's.
func WholeHistory(p Pages) storage.History {
	if keys := p.Keys(); len(keys) != 1 || keys[0] != "" {
		return unopenedHistory{errSeveralStores}
	}
	h, err := p.HistoryOf("")
	if err != nil {
		return unopenedHistory{err}
	}
	return h
}

// closeRouter: r's stores closed (router.Close), its error only logged,
// as nothing waits on it.
func closeRouter(r *router.Router) {
	if err := r.Close(); err != nil {
		oplog.Logf("the pages' stores couldn't be closed: %v", err)
	}
}

// unopened: the pages of a store that couldn't be opened: every call fails
// with why (OpenPages).
type unopened struct{ err error }

// Read: the store's error, no text.
func (u unopened) Read(context.Context, string) (string, storage.Stamp, error) {
	return "", storage.Stamp{}, u.err
}

// Stat: the store's error, no page.
func (u unopened) Stat(context.Context, string) (storage.PageInfo, error) {
	return storage.PageInfo{}, u.err
}

// Names: the store's error, no name handed out.
func (u unopened) Names(context.Context, storage.Scope, func(string) bool) error { return u.err }

// List: the store's error, no page handed out.
func (u unopened) List(context.Context, storage.Scope, func(storage.PageInfo) bool) error {
	return u.err
}

// Texts: the store's error, no page handed out.
func (u unopened) Texts(context.Context, storage.Scope, func(storage.PageInfo, string) bool) error {
	return u.err
}

// Folders: the store's error, no folder.
func (u unopened) Folders(context.Context, string) ([]string, error) { return nil, u.err }

// Taken: the store's error, never "not taken".
func (u unopened) Taken(context.Context, string) (bool, error) { return false, u.err }

// PagePath: the store's error, no file.
func (u unopened) PagePath(context.Context, string) (string, error) { return "", u.err }

// Files: the files of a store that couldn't be opened: every call fails
// with why, never "not there".
func (u unopened) Files() storage.Files { return unopenedFiles(u) }

// unopenedFiles: unopened's files (Files).
type unopenedFiles struct{ err error }

// Open: the store's error, no file.
func (u unopenedFiles) Open(context.Context, string) (storage.File, error) { return nil, u.err }

// Stat: the store's error, no file.
func (u unopenedFiles) Stat(context.Context, string) (storage.FileInfo, error) {
	return storage.FileInfo{}, u.err
}

// List: the store's error, no file.
func (u unopenedFiles) List(context.Context, string) ([]storage.FileInfo, error) { return nil, u.err }

// Entries: the store's error, no entry handed out.
func (u unopenedFiles) Entries(context.Context, storage.Scope, func(storage.Entry) bool) error {
	return u.err
}

// Keys: the one store "" of the folder whose store couldn't be opened.
func (unopened) Keys() []router.Key { return []router.Key{""} }

// HistoryOf: the store's error, no history.
func (u unopened) HistoryOf(router.Key) (storage.History, error) { return nil, u.err }

// HistoryAt: the store's error, no history.
func (u unopened) HistoryAt(string) (router.Key, storage.History, error) { return "", nil, u.err }

// HistoryWith: the store's error, no history.
func (u unopened) HistoryWith(context.Context, storage.Version) (router.Key, storage.History, error) {
	return "", nil, u.err
}

// EachHistory: the store's error, nothing asked.
func (u unopened) EachHistory(storage.Scope, bool, func(router.Key, storage.History) error) error {
	return u.err
}

// unopenedHistory: the history of a store that couldn't be opened, or
// of a wiki not kept whole (WholeHistory): every read fails with why,
// rather than the store reading as one that keeps no history.
type unopenedHistory struct{ err error }

// Head: the store's error, no version.
func (u unopenedHistory) Head(context.Context) (storage.Version, error) { return "", u.err }

// Stamp: the store's error, no stamp.
func (u unopenedHistory) Stamp(context.Context) (storage.Stamp, error) { return storage.Stamp{}, u.err }

// Log: the store's error, no version handed out.
func (u unopenedHistory) Log(context.Context, storage.LogAsk, func(storage.Change) bool) error {
	return u.err
}

// Change: the store's error, no version.
func (u unopenedHistory) Change(context.Context, storage.Version) (storage.Change, error) {
	return storage.Change{}, u.err
}

// Changes: the store's error, no version handed out.
func (u unopenedHistory) Changes(context.Context, []storage.Version, storage.ChangesAsk, func(storage.Change) bool) error {
	return u.err
}

// TextAt: the store's error, no text.
func (u unopenedHistory) TextAt(context.Context, storage.Version, string) (string, error) {
	return "", u.err
}

// OpenAt: the store's error, no file.
func (u unopenedHistory) OpenAt(context.Context, storage.Version, string) (io.ReadCloser, error) {
	return nil, u.err
}

// CopyAt: the store's error, nothing written.
func (u unopenedHistory) CopyAt(context.Context, storage.Version, string, io.Writer) error {
	return u.err
}

// SizeAt: the store's error, no size.
func (u unopenedHistory) SizeAt(context.Context, storage.Version, string) (int64, error) {
	return 0, u.err
}

// SameAt: the store's error, neither "the same" nor "not".
func (u unopenedHistory) SameAt(context.Context, storage.Version, string) (bool, error) {
	return false, u.err
}

// Diff: the store's error, no diff.
func (u unopenedHistory) Diff(context.Context, storage.DiffAsk) (string, error) { return "", u.err }

// Deleted: the store's error, no removal handed out.
func (u unopenedHistory) Deleted(context.Context, storage.DeletedAsk, func(storage.Removal) bool) error {
	return u.err
}

// Unversioned: the store's error, never "none".
func (u unopenedHistory) Unversioned(context.Context, storage.UnversionedAsk) ([]storage.Unversioned, error) {
	return nil, u.err
}

// VersionForm: none: a store that couldn't be opened names no version,
// so no version handed in reaches it.
func (unopenedHistory) VersionForm(string) bool { return false }
