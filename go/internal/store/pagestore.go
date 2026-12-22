// The wiki's pages as its storage backend keeps them (storage.Pages): the
// router over the git store of each of the wiki's repositories (or the
// store openStore names), opened on the name rules the access layer
// hands it, and opened again where the wiki's folder or its layout is
// another (OpenPages); its list of stores is the table's as it is in
// each call (listedStores).

package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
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
// Version, EachHistory:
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
	Version(text string) (storage.VersionAt, storage.History, bool)
	EachHistory(ask storage.LogAsk, each func(key router.Key, h storage.History) error) error
	LogAll(ctx context.Context, ask storage.LogAll, see func(storage.VersionAt, storage.Change) bool) error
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
	if err := st.tableErr(); err != nil {
		return unopened{err} // the stores not told yet: never "no page there"
	}
	ps := &st.pageStore
	if ps.pages != nil && ps.data == st.Cfg.Data {
		return ps.pages
	}
	pages, err := st.openPagesLocked(rules)
	if err != nil {
		// Not wrapped but by the router: a folder not there would read as "no page" (ErrNotExist).
		return unopened{err}
	}
	return pages
}

// openPagesLocked: the pages of the wiki's stores on rules opened (a
// router of newRouter) and kept, the router before, another folder's,
// closed; pageStore's lock held.
func (st *Store) openPagesLocked(rules storage.NameRules) (Pages, error) {
	r := st.newRouter(rules)
	pages, err := routedPages(r)
	if err != nil {
		closeRouter(r)
		return nil, err
	}
	ps := &st.pageStore
	if ps.router != nil {
		closeRouter(ps.router) // the folder's before: its handles not left open
	}
	ps.data, ps.pages, ps.router = st.Cfg.Data, pages, r
	return pages, nil
}

// newRouter: the router of the wiki's stores on rules: where a rel is
// kept (StoreOf) and which stores there are (listedStores, asked in
// every call: the router outlives each change of the table), as the
// repositories are told it (repoAt: one source), each opened by
// openKept, a page's name in a listed store not made yet given by
// unmadePath, a store that can't be opened and the way to its folder
// judged on every call (servedWay), a store's own .gitignore holding nothing of its space
// (place.StoreKeeps). A store's Land refuses
// (no git handed in): a write lands through the store's Land, which
// hands it the options of now (lander).
func (st *Store) newRouter(rules storage.NameRules) *router.Router {
	return router.New(st.StoreOf, st.listedStores, st.openKept, rules).WithUnmade(st.unmadePath).WithWay(st.servedWay).
		WithKeeps(func(rel string) bool { return place.StoreKeeps(st.Layout(), rel) })
}

// servedWay: nil where the store key may answer a call now: it can be
// opened (unopenableErr: listed, its folder without a repository), its
// folder didn't go since (goneErr) and the way to it may be taken
// (storeWay); asked before every call, so a store found without its
// repository answers no more, though it was opened before.
func (st *Store) servedWay(key router.Key) error {
	if why := st.unopenableErr(key); why != nil && !st.repoBack(key) {
		return why
	}
	if err := st.storeWay(key); err != nil {
		return err
	}
	return st.repoOf(key).goneErr()
}

// repoBack: the store key, which can't be opened, has its repository in
// its folder again, on the way storeWay allows and on the list of those
// Zonewiki made, and the stores read again for it (scanStores) open it.
// Only such a store is looked at so; a scan that fails leaves it as it
// was, the call answered with its why.
func (st *Store) repoBack(key storage.StoreKey) bool {
	if there, err := history.HasGitDir(st.repoOf(key).dir()); err != nil || !there || st.storeWay(key) != nil {
		return false
	}
	if _, listed, err := st.RepoFirstCommit(key); err != nil || !listed {
		return false
	}
	_, err := st.scanStores()
	return err == nil && st.unopenableErr(key) == nil
}

// goneErr: why the store can't answer though its repository was set up in
// this process (setUp): its folder is empty now, or not there, as where the
// volume mounted there went. It would read as a space without a page or a
// task, whose names and task ids are free. It answers again once the
// folder is back. nil with a .git there, which is all a healthy store is
// asked, and with other files beside none (its history's reads fail then:
// noRepositoryIn), for the store "" and where no git keeps a history,
// whose folder nothing tells from one never written in.
func (r *repo) goneErr() error {
	if r.key == "" || !r.isSetUp(r.dir()) {
		return nil
	}
	if there, err := history.HasGitDir(r.dir()); there || err != nil {
		return nil // one that can't be looked at: the call's own reads say it
	}
	switch es, err := os.ReadDir(r.dir()); {
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("the store %q can't be looked at: %v", r.key, err)
	case len(es) > 0:
		return nil
	}
	return goneRepoErr(r.key, r.dir())
}

// openKept: the store of key opened on rules: the git store of its
// repository's folder, handed its drafts (for its history's
// Unversioned, whose Writers they name) and its answer to NoRepository;
// or the store openStore names, whose pages have no files and whose
// landings do what the git store's hooks do (diskless): the one store
// "" alone (D5: SQLite keeps a wiki whole, on a space's paths: StoreOf
// puts every rel there). One that can't be opened never gets here
// (servedWay).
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
// router). Its grep (Router.Grep: each store's own) is handed on where
// its stores are git's; the store openStore names has none of its own
// (diskless), so a router of it is handed out without (grepless): Go's
// regexp over every store, never two engines in one answer.
func routedPages(r *router.Router) (Pages, error) {
	if slices.Contains(r.Keys(), "") {
		if _, err := r.Store(""); err != nil {
			return nil, err
		}
	}
	if openStore != nil {
		return grepless{r}, nil
	}
	return r, nil
}

// keptHistory: the history of the store "" of the router OpenPages
// opened for the folder now, the git store as opened (its rels the
// wiki's); false where none is, the wiki isn't kept whole in it
// (one store "" alone), or it is the store openStore names (pagesOpened).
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

// grepless: the router's Pages without its grep (storage.Grepper).
type grepless struct{ Pages }

// errSeveralStores: the history of the whole wiki asked where it is kept
// in several stores (history): each store has its own.
var errSeveralStores = errors.New("the wiki is kept in several stores: a history is a store's")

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

// Version: none, as of a store that can't be opened.
func (unopened) Version(string) (storage.VersionAt, storage.History, bool) {
	return storage.VersionAt{}, nil, false
}

// EachHistory: the store's error, nothing asked.
func (u unopened) EachHistory(storage.LogAsk, func(router.Key, storage.History) error) error {
	return u.err
}

// LogAll: the store's error, nothing handed out.
func (u unopened) LogAll(context.Context, storage.LogAll, func(storage.VersionAt, storage.Change) bool) error {
	return u.err
}
