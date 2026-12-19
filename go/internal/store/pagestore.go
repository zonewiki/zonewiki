// The wiki's pages as its storage backend keeps them (storage.Pages): the
// git store of the wiki's folder (or the store openStore names), opened on the name rules the access
// layer hands it, and opened again where a test points the wiki at
// another folder (OpenPages).

package store

import (
	"context"
	"fmt"
	"io"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/storage"
)

// Pages: the wiki's pages as its store keeps them (storage.Pages), with
// what the access layer asks of the store beside them: whether a name is
// taken in any case (storage.Store's Taken), the file a page's slug
// names for the writes that go by paths until Land takes them (PagePath:
// the git store's, until the storage design's B6.1), and its files
// (storage.Store's Files: the uploads and the task files read through it),
// and its history (storage.Store's History).
type Pages interface {
	storage.Pages
	storage.History
	Taken(ctx context.Context, rel string) (bool, error)
	PagePath(ctx context.Context, slug string) (string, error)
	Files() storage.Files
}

// OpenPages: the wiki's pages (Pages) in its folder cfg.Data, in the git
// store or the one openStore names,
// holding to rules on every method: the access layer's, which its one
// caller (access's wikiPages, behind Access.PageStore) hands on every call, the same each time (its
// package's pageRules): the store keeps those it was first opened on (a
// caller with other rules would be held to those: functions can't be
// compared, so none is looked for; so a second caller fails
// TestThePageStoreIsOpenedByAccessAlone). Opened once a folder
// (a test may set another) and kept; one that couldn't be opened (a folder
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
	// Its Land refuses (no git handed in): a write lands through the
	// store's Land, which hands it the options of now (lander). The
	// drafts are handed in for its history's Unversioned, whose Writers
	// they name.
	// A store openStore names: its pages have no files, and its landings
	// do what the git store's hooks do (diskless).
	var pages Pages
	var err error
	if openStore == nil {
		r := st.repoOf("")
		pages, err = gitstore.Open(st.Cfg.Data, rules, gitstore.Options{Drafts: &r.drafts, NoRepository: r.noRepositoryOf(st.Cfg.Data)})
	} else {
		pages, err = st.openPages(st.Cfg.Data, rules)
	}
	if err != nil {
		// Not wrapped: a folder not there would read as "no page" (ErrNotExist).
		return unopened{fmt.Errorf("the pages' store couldn't be opened: %v", err)}
	}
	if old, ok := ps.pages.(diskless); ok {
		closeStore(old.Store) // the folder's before: its handle not left open
	}
	ps.data, ps.pages = st.Cfg.Data, pages
	return pages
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

// unopened's history: every read fails with why the store couldn't be
// opened, rather than the store reading as one that keeps no history.

// Head: the store's error, no version.
func (u unopened) Head(context.Context) (storage.Version, error) { return "", u.err }

// Stamp: the store's error, no stamp.
func (u unopened) Stamp(context.Context) (storage.Stamp, error) { return storage.Stamp{}, u.err }

// Log: the store's error, no version handed out.
func (u unopened) Log(context.Context, storage.LogAsk, func(storage.Change) bool) error {
	return u.err
}

// Change: the store's error, no version.
func (u unopened) Change(context.Context, storage.Version) (storage.Change, error) {
	return storage.Change{}, u.err
}

// Changes: the store's error, no version handed out.
func (u unopened) Changes(context.Context, []storage.Version, storage.ChangesAsk, func(storage.Change) bool) error {
	return u.err
}

// TextAt: the store's error, no text.
func (u unopened) TextAt(context.Context, storage.Version, string) (string, error) {
	return "", u.err
}

// OpenAt: the store's error, no file.
func (u unopened) OpenAt(context.Context, storage.Version, string) (io.ReadCloser, error) {
	return nil, u.err
}

// CopyAt: the store's error, nothing written.
func (u unopened) CopyAt(context.Context, storage.Version, string, io.Writer) error { return u.err }

// SizeAt: the store's error, no size.
func (u unopened) SizeAt(context.Context, storage.Version, string) (int64, error) { return 0, u.err }

// SameAt: the store's error, neither "the same" nor "not".
func (u unopened) SameAt(context.Context, storage.Version, string) (bool, error) {
	return false, u.err
}

// Diff: the store's error, no diff.
func (u unopened) Diff(context.Context, storage.DiffAsk) (string, error) { return "", u.err }

// Deleted: the store's error, no removal handed out.
func (u unopened) Deleted(context.Context, storage.DeletedAsk, func(storage.Removal) bool) error {
	return u.err
}

// Unversioned: the store's error, never "none".
func (u unopened) Unversioned(context.Context, storage.UnversionedAsk) ([]storage.Unversioned, error) {
	return nil, u.err
}

// VersionForm: none: a store that couldn't be opened names no version,
// so no version handed in reaches it.
func (unopened) VersionForm(string) bool { return false }
