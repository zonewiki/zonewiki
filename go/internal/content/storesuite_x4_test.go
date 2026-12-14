package content

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// The SQLite store made to fail one read or write at a time: the fail-
// closed tests of a store's failure that git's tests make with a mode, a
// broken .git or a failing git (which only a disk has), here through a
// double around the store, the failure the store itself would answer
// with. The tests themselves are in x4onsqlite_test.go. It fails only
// the files' reads (Files()) and the history's, and the landing: the
// pages' own reads (Pages: Read, Stat, Names, List, Texts, Folders) and
// Taken pass through unfailed, so a page read through them is read even
// where x4Unreadable names it (pageWritesFailing fails a page's Stat).

// x4Fault: the double's answer to op on arg, in place of the store's: an
// error fails it, nil lets the store answer (the fault may act first, as
// a writer landing meanwhile). op: "Files.Stat", "Files.Open" (arg: the
// rel), "Files.List" (arg: the folder), "Files.Entries" (arg: each of
// the scope's prefixes, the walk failing; then each entry's rel, a failed
// one skipped as an entry the store can't read, storage.Skipped.Files),
// "Unversioned" (arg: the ask's Rel), "At" (TextAt, OpenAt, CopyAt,
// SizeAt, SameAt; arg: "version:rel"), "Log" (arg: the ask's Rel),
// "Change" (arg: the version), "Changes", "Head", "Diff" (arg: the ask's
// FromRel), "Land" (arg: the landing's message).
type x4Fault func(op, arg string) error

// x4OnSQLite: store.OpenStore wrapped for the rest of the test
// (x4WrapStores), each store it opens an x4Store asking *fault (nil: none
// fails); skipped on git's store, whose tests are the disk's (of:
// which). inner: the store under the double opened last and still open,
// to land on beside the wiki's own landings.
func x4OnSQLite(t *testing.T, of string) (fault *x4Fault, inner func() storage.Store) {
	t.Helper()
	fault = new(x4Fault)
	inner = x4WrapStores(t, "the SQLite store's case of "+of+", which is git's", func(s storage.Store) storage.Store {
		return x4Store{Store: s, fault: fault}
	})
	return fault, inner
}

// x4WrapStores: store.OpenStore (the SQLite store's opener, set under the
// tag sqlitestore) wrapped for the rest of the test, each store it opens
// handed out as wrap makes it (a test's double around it), closed when
// the test ends; skipped with skip where OpenStore is nil (git's store).
// Not parallel: OpenStore is the process's. The one swap of OpenStore
// for a double in content's tests (x4OnSQLite, writersOnSQLiteAs). inner:
// the store under the double opened last and still open.
func x4WrapStores(t *testing.T, skip string, wrap func(storage.Store) storage.Store) (inner func() storage.Store) {
	t.Helper()
	before := store.OpenStore
	if before == nil {
		t.Skip(skip)
	}
	var mu sync.Mutex
	var open []storage.Store
	closed := func(s storage.Store) {
		mu.Lock()
		defer mu.Unlock()
		open = slices.DeleteFunc(open, func(o storage.Store) bool { return o == s })
	}
	o := *before
	o.Open = func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
		s, err := before.Open(db, rules, sync)
		if err != nil {
			return nil, err
		}
		mu.Lock()
		defer mu.Unlock()
		open = append(open, s)
		return x4Closing{Store: wrap(s), close: func() error {
			closed(s)
			return s.(interface{ Close() error }).Close()
		}}, nil
	}
	store.OpenStore = &o
	t.Cleanup(func() {
		store.OpenStore = before
		mu.Lock()
		left := slices.Clone(open)
		mu.Unlock()
		for _, s := range left {
			_ = s.(interface{ Close() error }).Close()
		}
	})
	return func() storage.Store {
		mu.Lock()
		defer mu.Unlock()
		if len(open) == 0 {
			t.Fatal("no store open")
		}
		return open[len(open)-1]
	}
}

// x4Closing: a wrapped store whose Close closes the store under it, once
// noted as closed (x4WrapStores).
type x4Closing struct {
	storage.Store
	close func() error
}

func (c x4Closing) Close() error { return c.close() }

// x4Store: a store whose answers *fault may fail.
type x4Store struct {
	storage.Store
	fault *x4Fault
}

// x4Ask: the fault's answer to op on arg; nil without a fault.
func x4Ask(fault *x4Fault, op, arg string) error {
	if f := *fault; f != nil {
		return f(op, arg)
	}
	return nil
}

// x4At: arg of an "At" op.
func x4At(v storage.Version, rel string) string { return string(v) + ":" + rel }

func (s x4Store) Files() storage.Files { return x4Files{Files: s.Store.Files(), fault: s.fault} }

func (s x4Store) Unversioned(ctx context.Context, ask storage.UnversionedAsk) ([]storage.Unversioned, error) {
	if err := x4Ask(s.fault, "Unversioned", ask.Rel); err != nil {
		return nil, err
	}
	return s.Store.Unversioned(ctx, ask)
}

func (s x4Store) TextAt(ctx context.Context, v storage.Version, rel string) (string, error) {
	if err := x4Ask(s.fault, "At", x4At(v, rel)); err != nil {
		return "", err
	}
	return s.Store.TextAt(ctx, v, rel)
}

func (s x4Store) OpenAt(ctx context.Context, v storage.Version, rel string) (io.ReadCloser, error) {
	if err := x4Ask(s.fault, "At", x4At(v, rel)); err != nil {
		return nil, err
	}
	return s.Store.OpenAt(ctx, v, rel)
}

func (s x4Store) CopyAt(ctx context.Context, v storage.Version, rel string, w io.Writer) error {
	if err := x4Ask(s.fault, "At", x4At(v, rel)); err != nil {
		return err
	}
	return s.Store.CopyAt(ctx, v, rel, w)
}

func (s x4Store) SizeAt(ctx context.Context, v storage.Version, rel string) (int64, error) {
	if err := x4Ask(s.fault, "At", x4At(v, rel)); err != nil {
		return 0, err
	}
	return s.Store.SizeAt(ctx, v, rel)
}

func (s x4Store) SameAt(ctx context.Context, v storage.Version, rel string) (bool, error) {
	if err := x4Ask(s.fault, "At", x4At(v, rel)); err != nil {
		return false, err
	}
	return s.Store.SameAt(ctx, v, rel)
}

func (s x4Store) Log(ctx context.Context, ask storage.LogAsk, see func(storage.Change) bool) error {
	if err := x4Ask(s.fault, "Log", ask.Rel); err != nil {
		return err
	}
	return s.Store.Log(ctx, ask, see)
}

func (s x4Store) Change(ctx context.Context, v storage.Version) (storage.Change, error) {
	if err := x4Ask(s.fault, "Change", string(v)); err != nil {
		return storage.Change{}, err
	}
	return s.Store.Change(ctx, v)
}

func (s x4Store) Changes(ctx context.Context, ids []storage.Version, ask storage.ChangesAsk, see func(storage.Change) bool) error {
	if err := x4Ask(s.fault, "Changes", ""); err != nil {
		return err
	}
	return s.Store.Changes(ctx, ids, ask, see)
}

func (s x4Store) Head(ctx context.Context) (storage.Version, error) {
	if err := x4Ask(s.fault, "Head", ""); err != nil {
		return "", err
	}
	return s.Store.Head(ctx)
}

func (s x4Store) Diff(ctx context.Context, ask storage.DiffAsk) (string, error) {
	if err := x4Ask(s.fault, "Diff", ask.FromRel); err != nil {
		return "", err
	}
	return s.Store.Diff(ctx, ask)
}

func (s x4Store) Land(ctx context.Context, l storage.Landing) (storage.Landed, error) {
	if err := x4Ask(s.fault, "Land", l.Message); err != nil {
		return storage.Landed{}, err
	}
	return s.Store.Land(ctx, l)
}

// x4Files: a store's files whose answers *fault may fail.
type x4Files struct {
	storage.Files
	fault *x4Fault
}

func (f x4Files) Stat(ctx context.Context, rel string) (storage.FileInfo, error) {
	if err := x4Ask(f.fault, "Files.Stat", rel); err != nil {
		return storage.FileInfo{}, err
	}
	return f.Files.Stat(ctx, rel)
}

func (f x4Files) List(ctx context.Context, folder string) ([]storage.FileInfo, error) {
	if err := x4Ask(f.fault, "Files.List", folder); err != nil {
		return nil, err
	}
	return f.Files.List(ctx, folder)
}

func (f x4Files) Open(ctx context.Context, rel string) (storage.File, error) {
	if err := x4Ask(f.fault, "Files.Open", rel); err != nil {
		return nil, err
	}
	return f.Files.Open(ctx, rel)
}

// Entries: the store's; its error where the fault fails one of the
// scope's prefixes (the walk itself failing), an entry the fault fails
// skipped as the SQLite store skips a row it can't read (Skipped.Files,
// by its rel).
func (f x4Files) Entries(ctx context.Context, in storage.Scope, see func(storage.Entry) bool) error {
	for _, pre := range in.Prefixes() {
		if err := x4Ask(f.fault, "Files.Entries", pre); err != nil {
			return err
		}
	}
	var skipped storage.Skipped
	err := f.Files.Entries(ctx, in, func(e storage.Entry) bool {
		if err := x4Ask(f.fault, "Files.Entries", e.Rel); err != nil {
			skipped.Entries = append(skipped.Entries, fmt.Sprintf("%s: %v", e.Rel, err))
			skipped.Files = append(skipped.Files, e.Rel)
			return true
		}
		return see(e)
	})
	if err == nil && skipped.Entries != nil {
		return &skipped
	}
	return err
}

// x4Unreadable: a fault failing the files' reads (Files.Stat, Open,
// List, Entries) of each of rels and of what lies under it: rows the
// store can't read through Files (its pages' reads still answer).
func x4Unreadable(rels ...string) x4Fault {
	return func(op, arg string) error {
		if !strings.HasPrefix(op, "Files.") {
			return nil
		}
		for _, rel := range rels {
			if arg == rel || strings.HasPrefix(arg, strings.TrimSuffix(rel, "/")+"/") {
				return errX4Unreadable
			}
		}
		return nil
	}
}

// x4Failing: a fault failing each op of ops whatever its arg.
func x4Failing(ops ...string) x4Fault {
	return func(op, _ string) error {
		if slices.Contains(ops, op) {
			return errX4Unreadable
		}
		return nil
	}
}

// x4FailingOn: a fault failing op on arg alone.
func x4FailingOn(op, arg string) x4Fault {
	return func(o, a string) error {
		if o == op && a == arg {
			return errX4Unreadable
		}
		return nil
	}
}

// errX4Unreadable: what the double fails with.
var errX4Unreadable = errors.New("the store can't read it (a test's double)")

// x4ReadDisk: the file at p on disk (a cache of Zonewiki's own, kept
// beside any store), "" where it isn't there.
func x4ReadDisk(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return string(b)
}
