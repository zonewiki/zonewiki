package storetest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// Fault: the double's answer to op on arg, in place of the store's: an
// error fails it, nil lets the store answer (the fault may act first, as
// a writer landing meanwhile). op: "Files.Stat", "Files.Open" (arg: the
// rel), "Files.List" (arg: the folder), "Files.Entries" (arg: each of
// the scope's prefixes, the walk failing; then each entry's rel, a failed
// one skipped as an entry the store can't read, storage.Skipped.Files),
// "Unversioned" (arg: the ask's Rel), "At" (TextAt, TextsAt, OpenAt,
// CopyAt, SizeAt, SameAt; arg: "version:rel"), "Log" (arg: the ask's Rel),
// "Change" (arg: the version), "Changes", "Head", "Diff" (arg: the ask's
// FromRel), "Land" (arg: the landing's message).
type Fault func(op, arg string) error

// FaultStore: a store whose answers *fault may fail: for a test that picks
// among the store's asks or acts in between; one that fails a single read
// all through takes FailingStore, whose words are checked.
type FaultStore struct {
	storage.Store
	Fault *Fault
}

func (s FaultStore) Files() storage.Files { return FaultFiles{Files: s.Store.Files(), Fault: s.Fault} }

func (s FaultStore) Unversioned(ctx context.Context, ask storage.UnversionedAsk) ([]storage.Unversioned, error) {
	if err := FaultAsk(s.Fault, "Unversioned", ask.Rel); err != nil {
		return nil, err
	}
	return s.Store.Unversioned(ctx, ask)
}

func (s FaultStore) TextAt(ctx context.Context, v storage.Version, rel string) (string, error) {
	if err := FaultAsk(s.Fault, "At", FaultAt(v, rel)); err != nil {
		return "", err
	}
	return s.Store.TextAt(ctx, v, rel)
}

// TextsAt: each file's fault asked as TextAt's is, before any is read.
func (s FaultStore) TextsAt(ctx context.Context, ask []storage.At, see func(i int, text string, err error) bool) error {
	faults := make([]error, len(ask))
	for i, a := range ask {
		faults[i] = FaultAsk(s.Fault, "At", FaultAt(a.Version, a.Rel))
	}
	return s.Store.TextsAt(ctx, ask, func(i int, text string, err error) bool {
		if faults[i] != nil {
			return see(i, "", faults[i])
		}
		return see(i, text, err)
	})
}

func (s FaultStore) OpenAt(ctx context.Context, v storage.Version, rel string) (io.ReadCloser, error) {
	if err := FaultAsk(s.Fault, "At", FaultAt(v, rel)); err != nil {
		return nil, err
	}
	return s.Store.OpenAt(ctx, v, rel)
}

func (s FaultStore) CopyAt(ctx context.Context, v storage.Version, rel string, w io.Writer) error {
	if err := FaultAsk(s.Fault, "At", FaultAt(v, rel)); err != nil {
		return err
	}
	return s.Store.CopyAt(ctx, v, rel, w)
}

func (s FaultStore) SizeAt(ctx context.Context, v storage.Version, rel string) (int64, error) {
	if err := FaultAsk(s.Fault, "At", FaultAt(v, rel)); err != nil {
		return 0, err
	}
	return s.Store.SizeAt(ctx, v, rel)
}

func (s FaultStore) SameAt(ctx context.Context, v storage.Version, rel string) (bool, error) {
	if err := FaultAsk(s.Fault, "At", FaultAt(v, rel)); err != nil {
		return false, err
	}
	return s.Store.SameAt(ctx, v, rel)
}

func (s FaultStore) Log(ctx context.Context, ask storage.LogAsk, see func(storage.Change) bool) error {
	if err := FaultAsk(s.Fault, "Log", ask.Rel); err != nil {
		return err
	}
	return s.Store.Log(ctx, ask, see)
}

func (s FaultStore) Change(ctx context.Context, v storage.Version) (storage.Change, error) {
	if err := FaultAsk(s.Fault, "Change", string(v)); err != nil {
		return storage.Change{}, err
	}
	return s.Store.Change(ctx, v)
}

func (s FaultStore) Changes(ctx context.Context, ids []storage.Version, ask storage.ChangesAsk, see func(storage.Change) bool) error {
	if err := FaultAsk(s.Fault, "Changes", ""); err != nil {
		return err
	}
	return s.Store.Changes(ctx, ids, ask, see)
}

func (s FaultStore) Head(ctx context.Context) (storage.Version, error) {
	if err := FaultAsk(s.Fault, "Head", ""); err != nil {
		return "", err
	}
	return s.Store.Head(ctx)
}

func (s FaultStore) Diff(ctx context.Context, ask storage.DiffAsk) (string, error) {
	if err := FaultAsk(s.Fault, "Diff", ask.FromRel); err != nil {
		return "", err
	}
	return s.Store.Diff(ctx, ask)
}

func (s FaultStore) Land(ctx context.Context, l storage.Landing) (storage.Landed, error) {
	if err := FaultAsk(s.Fault, "Land", l.Message); err != nil {
		return storage.Landed{}, err
	}
	return s.Store.Land(ctx, l)
}

// FaultFiles: a store's files whose answers *fault may fail.
type FaultFiles struct {
	storage.Files
	Fault *Fault
}

func (f FaultFiles) Stat(ctx context.Context, rel string) (storage.FileInfo, error) {
	if err := FaultAsk(f.Fault, "Files.Stat", rel); err != nil {
		return storage.FileInfo{}, err
	}
	return f.Files.Stat(ctx, rel)
}

func (f FaultFiles) List(ctx context.Context, folder string) ([]storage.FileInfo, error) {
	if err := FaultAsk(f.Fault, "Files.List", folder); err != nil {
		return nil, err
	}
	return f.Files.List(ctx, folder)
}

func (f FaultFiles) Open(ctx context.Context, rel string) (storage.File, error) {
	if err := FaultAsk(f.Fault, "Files.Open", rel); err != nil {
		return nil, err
	}
	return f.Files.Open(ctx, rel)
}

// Entries: the store's; its error where the fault fails one of the
// scope's prefixes (the walk itself failing), an entry the fault fails
// skipped as the SQLite store skips a row it can't read (Skipped.Files,
// by its rel).
func (f FaultFiles) Entries(ctx context.Context, in storage.Scope, see func(storage.Entry) bool) error {
	for _, pre := range in.Prefixes() {
		if err := FaultAsk(f.Fault, "Files.Entries", pre); err != nil {
			return err
		}
	}
	var skipped storage.Skipped
	err := f.Files.Entries(ctx, in, func(e storage.Entry) bool {
		if err := FaultAsk(f.Fault, "Files.Entries", e.Rel); err != nil {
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

// FaultAsk: the fault's answer to op on arg; nil without a fault.
func FaultAsk(fault *Fault, op, arg string) error {
	if f := *fault; f != nil {
		return f(op, arg)
	}
	return nil
}

// FaultAt: arg of an "At" op.
func FaultAt(v storage.Version, rel string) string { return string(v) + ":" + rel }

// ClosingStore: a wrapped store whose Close closes the store under it, once
// noted as closed (WrapStores).
type ClosingStore struct {
	storage.Store
	Closer func() error
}

func (c ClosingStore) Close() error { return c.Closer() }

// FailOps: a fault failing each op of ops whatever its arg.
func FailOps(ops ...string) Fault {
	return func(op, _ string) error {
		if slices.Contains(ops, op) {
			return ErrFault
		}
		return nil
	}
}

// FailAtRel: a fault failing the "At" reads of rel, any version's.
func FailAtRel(rel string) Fault {
	return func(op, arg string) error {
		if op == "At" && strings.HasSuffix(arg, ":"+rel) {
			return ErrFault
		}
		return nil
	}
}

// FailUnreadable: a fault failing the files' reads (Files.Stat, Open,
// List, Entries) of each of rels and of what lies under it: rows the
// store can't read through Files (its pages' reads still answer).
func FailUnreadable(rels ...string) Fault {
	return func(op, arg string) error {
		if !strings.HasPrefix(op, "Files.") {
			return nil
		}
		for _, rel := range rels {
			if arg == rel || strings.HasPrefix(arg, strings.TrimSuffix(rel, "/")+"/") {
				return ErrFault
			}
		}
		return nil
	}
}

// ErrFault: what the double fails with.
var ErrFault = errors.New("the store can't read it (a test's double)")

// WrapStores: writersSQLiteOpen (the SQLite store's opener, which the
// caller's package sets under the tag sqlitestore) in OpenerInUse() for the
// rest of the test, each store it opens handed out as wrap makes it (a
// test's double around it), closed by the wiki or, when the test ends, by
// the opener; skipped with skip where writersSQLiteOpen is nil (a build
// without the tag). Not parallel: OpenerInUse() is the process's, put back
// after. inner: the store under the double opened last and still open.
func WrapStores(t *testing.T, writersSQLiteOpen func(testing.TB) func(db string, rules storage.NameRules, sync bool) (storage.Store, error), skip string, wrap func(storage.Store) storage.Store) (inner func() storage.Store) {
	t.Helper()
	if writersSQLiteOpen == nil {
		t.Skip(skip)
	}
	before, sqliteOpen := OpenerInUse(), writersSQLiteOpen(t)
	var mu sync.Mutex
	var open []storage.Store
	closed := func(s storage.Store) {
		mu.Lock()
		defer mu.Unlock()
		open = slices.DeleteFunc(open, func(o storage.Store) bool { return o == s })
	}
	o := store.Opener{Caps: storage.Caps{History: true}}
	o.Open = func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
		s, err := sqliteOpen(db, rules, sync)
		if err != nil {
			return nil, err
		}
		mu.Lock()
		defer mu.Unlock()
		open = append(open, s)
		return ClosingStore{Store: wrap(s), Closer: func() error {
			closed(s)
			return s.(interface{ Close() error }).Close()
		}}, nil
	}
	UseStore(&o)
	t.Cleanup(func() { UseStore(before) })
	return func() storage.Store {
		mu.Lock()
		defer mu.Unlock()
		if len(open) == 0 {
			t.Fatal("no store open")
		}
		return open[len(open)-1]
	}
}

// OnSQLite: the SQLite store's opener swapped in for the rest of the test
// (WrapStores, which writersSQLiteOpen is handed to), each store it opens a
// FaultStore asking *fault (nil: none fails); skipped in a build without the
// tag sqlitestore, git's store's case being the disk's tests (of: which).
// inner: the store under the double opened last and still open, to land on
// beside the wiki's own landings.
func OnSQLite(t *testing.T, writersSQLiteOpen func(testing.TB) func(db string, rules storage.NameRules, sync bool) (storage.Store, error), of string) (fault *Fault, inner func() storage.Store) {
	t.Helper()
	fault = new(Fault)
	inner = WrapStores(t, writersSQLiteOpen, "the SQLite store's case of "+of+", which is git's", func(s storage.Store) storage.Store {
		return FaultStore{Store: s, Fault: fault}
	})
	return fault, inner
}
