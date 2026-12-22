package content

import (
	"context"
	"errors"
	"testing"
	"zonewiki/internal/storage"
)

// The helpers of the history, changes, grep, guides and lookup tests (piece
// x3) that run on either store; storesuite_test.go holds the shared set.

// x3Version: the version v of the wiki's history, read through its store.
func x3Version(t testing.TB, cn *Content, v string) storage.Change {
	t.Helper()
	c, err := cn.r5History().Change(context.Background(), storage.Version(v))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// x3Files: the rels the version v changed.
func x3Files(t testing.TB, cn *Content, v string) []string {
	t.Helper()
	var rels []string
	for _, f := range x3Version(t, cn, v).Files {
		rels = append(rels, f.Rel)
	}
	return rels
}

// errX3Failing: what x3Failing fails with.
var errX3Failing = errors.New("the store can't be read (x3)")

// x3Failing: a store whose Folders, Names and TextAt of a rel fail while
// set: fail names the method ("Folders", "Names", "TextAt <rel>"; "TextAt" every rel, "Read <slug>" a page's read, "Stat <slug>" a page's stat, "Open <rel>" a file's open, "Deleted texts" a walk of the deleted with their texts).
type x3Failing struct {
	storage.Store
	fail *string
}

func (f x3Failing) Folders(ctx context.Context, under string) ([]string, error) {
	if *f.fail == "Folders" {
		return nil, errX3Failing
	}
	return f.Store.Folders(ctx, under)
}

func (f x3Failing) Names(ctx context.Context, in storage.Scope, see func(string) bool) error {
	if *f.fail == "Names" {
		return errX3Failing
	}
	return f.Store.Names(ctx, in, see)
}

func (f x3Failing) Read(ctx context.Context, slug string) (string, storage.Stamp, error) {
	if *f.fail == "Read "+slug {
		return "", storage.Stamp{}, errX3Failing
	}
	return f.Store.Read(ctx, slug)
}

func (f x3Failing) Stat(ctx context.Context, slug string) (storage.PageInfo, error) {
	if *f.fail == "Stat "+slug {
		return storage.PageInfo{}, errX3Failing
	}
	return f.Store.Stat(ctx, slug)
}

func (f x3Failing) TextAt(ctx context.Context, v storage.Version, rel string) (string, error) {
	if *f.fail == "TextAt" || *f.fail == "TextAt "+rel {
		return "", errX3Failing
	}
	return f.Store.TextAt(ctx, v, rel)
}

func (f x3Failing) Deleted(ctx context.Context, ask storage.DeletedAsk, see func(storage.Removal) bool) error {
	if *f.fail == "Deleted texts" && ask.Texts {
		return errX3Failing
	}
	return f.Store.Deleted(ctx, ask, see)
}

// Files: the store's files, whose Open of a rel fails while *fail names
// it ("Open <rel>").
func (f x3Failing) Files() storage.Files { return x3FailingFiles{Files: f.Store.Files(), fail: f.fail} }

// x3FailingFiles: x3Failing's files.
type x3FailingFiles struct {
	storage.Files
	fail *string
}

func (f x3FailingFiles) Open(ctx context.Context, rel string) (storage.File, error) {
	if *f.fail == "Open "+rel {
		return nil, errX3Failing
	}
	return f.Files.Open(ctx, rel)
}

func (f x3Failing) Close() error { return f.Store.(interface{ Close() error }).Close() }

// x3FailingWiki: a wiki on the SQLite store (skipped without it) whose
// store fails as *fail names (x3Failing), users and spaces as config and
// spaces give them (name to its members line).
func x3FailingWiki(t *testing.T, config string, spaces map[string]string) (*Content, *string) {
	t.Helper()
	fail := new(string)
	cn := writersOnSQLiteAs(t, func(s storage.Store) storage.Store { return x3Failing{Store: s, fail: fail} })
	configTake(t, cn, config)
	for name, members := range spaces {
		writeSpace(t, cn, name, members)
	}
	return cn, fail
}
