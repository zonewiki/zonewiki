package router

import (
	"context"
	"errors"
	"slices"
	"testing"
	"zonewiki/internal/storage"
)

// A store that can't be opened fails a listing of the whole wiki, and the
// stores after it are listed all the same, so who shows what was handed
// out misses that store's pages alone. The first failure is the error.
func TestRouterListsPastAFailedStore(t *testing.T) {
	t.Parallel()
	gone := errors.New("the disk under dev is gone")
	r, _ := routerRoots(t, map[Key]error{"dev": gone})
	got, err := routerNames(r, storage.Whole())
	if !errors.Is(err, ErrStore) || !errors.Is(err, gone) || storage.OnlySkipped(err) {
		t.Errorf("Names with dev failing: %v; want ErrStore wrapping why, no skip", err)
	}
	if want := []string{"main/recipes/soup", "~/alice/journal/x"}; !slices.Equal(got, want) {
		t.Errorf("Names with dev failing handed out %q, want %q", got, want)
	}
}

// A call whose context ended asks no store after the first; one whose
// store refuses a grep's pattern asks no other for it.
func TestRouterStopsWhereEveryStoreWouldFail(t *testing.T) {
	t.Parallel()
	opened := 0
	open := func(Key, string, storage.NameRules) (storage.Store, error) {
		opened++
		return nil, context.Canceled
	}
	if _, err := routerNames(New(routerSpaces, Fixed("dev", "main"), open, routerRules), storage.Whole()); !errors.Is(err, context.Canceled) || opened != 1 {
		t.Errorf("Names, the context ended: %v, %d stores opened; want one", err, opened)
	}
	r, _ := routerRoots(t, nil)
	var bad *storage.GrepError
	if hits, err := r.Grep(context.Background(), storage.GrepAsk{Pattern: "(", In: storage.Whole()}); hits != nil || !errors.As(err, &bad) || bad.Pattern == "" {
		t.Errorf("Grep of a bad pattern: %v, %v", hits, err)
	}
}
