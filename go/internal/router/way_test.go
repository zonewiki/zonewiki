package router

import (
	"context"
	"errors"
	"slices"
	"testing"
	"zonewiki/internal/storage"
)

// routerWayRefuses: a Way refusing the keys in refused with their error
// (read at each call), and the keys it was asked, in order.
func routerWayRefuses(refused map[Key]error, asked *[]Key) Way {
	return func(key Key) error {
		*asked = append(*asked, key)
		return refused[key]
	}
}

// The way to a store's folder is asked before every call handed to it,
// a store opened earlier too, and its refusal is never "not there", not
// even where it says storage.ErrNotExist; the store stays opened, and
// answers again once the way is right.
func TestRouterWayIsAskedOnACachedStore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	refused := map[Key]error{}
	var asked []Key
	r, _ := routerRoots(t, nil)
	r.WithWay(routerWayRefuses(refused, &asked))
	if text, _, err := r.Read(ctx, "dev/idea"); err != nil || text != "# Idea\n" {
		t.Fatalf("Read before the link: %q, %v", text, err)
	}
	opened, _ := r.Store("dev")
	for _, cause := range []error{errors.New("dev is a link"), storage.ErrNotExist} {
		refused["dev"] = cause
		asked = nil
		if _, _, err := r.Read(ctx, "dev/idea"); err == nil || errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Read through a refused way (%v): %v; want refused, not not there", cause, err)
		}
		if _, err := r.Store("dev"); err == nil || errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Store through a refused way (%v): %v", cause, err)
		}
		if !slices.Contains(asked, "dev") {
			t.Errorf("the way of the opened store dev not asked: %q", asked)
		}
	}
	if text, _, err := r.Read(ctx, "main/recipes/soup"); err != nil || text != "# Soup\n" {
		t.Errorf("Read in another store: %q, %v", text, err)
	}
	delete(refused, "dev")
	again, err := r.Store("dev")
	if err != nil || again.Raw != opened.Raw {
		t.Errorf("dev once its way is right: %v, the same store %v", err, again.Raw == opened.Raw)
	}
}

// A listing over several stores, one of whose ways is refused, fails
// whole (ErrStore, never a part of the list, never "not there").
func TestRouterWayRefusedFailsAListingWhole(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var asked []Key
	r, _ := routerRoots(t, nil)
	if _, err := routerNames(r, storage.Whole()); err != nil {
		t.Fatal(err)
	}
	r.WithWay(routerWayRefuses(map[Key]error{"~/alice/journal": storage.ErrNotExist}, &asked))
	lists := map[string]func() error{
		"Names":   func() error { _, err := routerNames(r, storage.Whole()); return err },
		"List ~":  func() error { return r.List(ctx, storage.Under("~"), func(storage.PageInfo) bool { return true }) },
		"Folders": func() error { _, err := r.Folders(ctx, "~/alice"); return err },
		"Entries": func() error {
			return r.Files().Entries(ctx, storage.Whole(), func(storage.Entry) bool { return true })
		},
	}
	for name, list := range lists {
		err := list()
		if !errors.Is(err, ErrStore) || errors.Is(err, storage.ErrNotExist) || storage.OnlySkipped(err) {
			t.Errorf("%s: %v; want the whole refused", name, err)
		}
	}
	if got, err := routerNames(r, storage.Under("dev")); err != nil || len(got) != 2 {
		t.Errorf("Names of a scope not reaching it: %q, %v", got, err)
	}
}

// A store whose way is refused before its listing is over (its folder went
// under the walk, which ends as if there were no more) fails the listing,
// its own and the whole's; not one its caller ended.
func TestRouterWayRefusedDuringAListing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	refused := map[Key]error{}
	var asked []Key
	r, _ := routerRoots(t, nil)
	r.WithWay(routerWayRefuses(refused, &asked))
	goes := func(more bool) bool { refused["dev"] = storage.ErrNotExist; return more }
	for name, list := range map[string]func(more bool) error{
		"Names": func(more bool) error {
			return r.Names(ctx, storage.Under("dev"), func(string) bool { return goes(more) })
		},
		"List": func(more bool) error {
			return r.List(ctx, storage.Under("dev"), func(storage.PageInfo) bool { return goes(more) })
		},
		"Entries": func(more bool) error {
			return r.Files().Entries(ctx, storage.Under("dev"), func(storage.Entry) bool { return goes(more) })
		},
	} {
		delete(refused, "dev")
		if err := list(true); !errors.Is(err, ErrStore) || errors.Is(err, storage.ErrNotExist) || storage.OnlySkipped(err) {
			t.Errorf("%s: %v; want the whole refused", name, err)
		}
		delete(refused, "dev")
		if err := list(false); err != nil {
			t.Errorf("%s, ended by its caller: %v", name, err)
		}
	}
}

// A page or a file "not there" is said only while the way to its store is
// right still: one refused since the call began (the store's folder went)
// is the call's error.
func TestRouterWayRefusedDuringARead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, _ := routerRoots(t, nil)
	asked, goesAfter := 0, 1
	r.WithWay(func(Key) error {
		if asked++; asked > goesAfter {
			return errors.New("its folder went")
		}
		return nil
	})
	for name, ask := range map[string]func() error{
		"Read":       func() error { _, _, err := r.Read(ctx, "dev/none"); return err },
		"Stat":       func() error { _, err := r.Stat(ctx, "dev/none"); return err },
		"Files.Open": func() error { _, err := r.Files().Open(ctx, "dev/_assets/none.png"); return err },
		"Files.Stat": func() error { _, err := r.Files().Stat(ctx, "dev/_assets/none.png"); return err },
	} {
		asked, goesAfter = 0, 1
		if err := ask(); err == nil || errors.Is(err, storage.ErrNotExist) {
			t.Errorf("%s as its store went: %v; want refused, not not there", name, err)
		}
		asked, goesAfter = 0, 10
		if err := ask(); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("%s of what isn't there: %v", name, err)
		}
	}
}
