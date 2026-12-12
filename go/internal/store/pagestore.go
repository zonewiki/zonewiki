// The wiki's pages as its storage backend keeps them (storage.Pages): the
// git store of the wiki's folder, opened on the name rules the access
// layer hands it, and opened again where a test points the wiki at
// another folder (OpenPages).

package store

import (
	"context"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/storage"
)

// OpenPages: the wiki's pages (storage.Pages) in its folder cfg.Data,
// holding to rules on every method: the access layer's, the one caller
// (Access.PageStore), whose rules are the same every time. Opened once a
// folder (a test may set another). Where it can't be opened (a folder
// whose links can't be followed), a store that answers every call with
// that error: never one that reads as "no page there".
func (st *Store) OpenPages(rules storage.NameRules) storage.Pages {
	st.pageStore.Lock()
	defer st.pageStore.Unlock()
	if st.pageStore.pages == nil || st.pageStore.data != st.Cfg.Data {
		st.pageStore.data = st.Cfg.Data
		if gs, err := gitstore.Open(st.Cfg.Data, rules); err != nil {
			st.pageStore.pages = unopened{err}
		} else {
			st.pageStore.pages = gs
		}
	}
	return st.pageStore.pages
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
