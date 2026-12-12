// The wiki's pages as its storage backend keeps them (storage.Pages): the
// git store of the wiki's folder, opened on the name rules the access
// layer hands it, and opened again where a test points the wiki at
// another folder (OpenPages).

package store

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/storage"
)

// Pages: the wiki's pages as its store keeps them (storage.Pages), with
// what the access layer asks of the store beside them: whether a name is
// taken in any case (storage.Store's Taken), and the file a page's slug
// names for the writes that go by paths until Land takes them (PagePath:
// the git store's, until the storage design's B6.1).
type Pages interface {
	storage.Pages
	Taken(ctx context.Context, rel string) (bool, error)
	PagePath(ctx context.Context, slug string) (string, error)
}

// OpenPages: the wiki's pages (Pages) in its folder cfg.Data,
// holding to rules on every method: the access layer's, the one caller
// (Access.PageStore). Opened once a folder (a test may set another) and
// kept; one that couldn't be opened (a folder whose links can't be
// followed, a mount not there yet) is tried again on the next call. Where
// it can't be opened, or rules are others than the store was opened on (a
// second caller's: its functions not the same), a store that answers
// every call with why: never one that reads as "no page there".
func (st *Store) OpenPages(rules storage.NameRules) Pages {
	st.pageStore.Lock()
	defer st.pageStore.Unlock()
	ps := &st.pageStore
	if ps.pages != nil && ps.data == st.Cfg.Data {
		if !sameRules(ps.rules, rules) {
			return unopened{errors.New("the pages' store was opened on other name rules")}
		}
		return ps.pages
	}
	gs, err := gitstore.Open(st.Cfg.Data, rules)
	if err != nil {
		// Not wrapped: a folder not there would read as "no page" (ErrNotExist).
		return unopened{fmt.Errorf("the pages' store couldn't be opened: %v", err)}
	}
	ps.data, ps.rules, ps.pages = st.Cfg.Data, rules, gs
	return gs
}

// sameRules: a and b are the same functions, by their code (two closures
// of one function pass as the same: the one caller hands package
// functions).
func sameRules(a, b storage.NameRules) bool {
	return reflect.ValueOf(a.Page).Pointer() == reflect.ValueOf(b.Page).Pointer() &&
		reflect.ValueOf(a.File).Pointer() == reflect.ValueOf(b.File).Pointer()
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
