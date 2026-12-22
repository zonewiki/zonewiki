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

// A question whose failure is every store's asks no store after the
// first: the context's end, its deadline, the router closed, a grep's
// pattern the store refuses.
func TestRouterStopsWhereEveryStoreWouldFail(t *testing.T) {
	t.Parallel()
	for _, end := range []error{context.Canceled, context.DeadlineExceeded, ErrClosed} {
		opened := 0
		open := func(Key, string, storage.NameRules) (storage.Store, error) {
			opened++
			return nil, end
		}
		if _, err := routerNames(New(routerSpaces, Fixed("dev", "main"), open, routerRules), storage.Whole()); !errors.Is(err, end) || opened != 1 {
			t.Errorf("Names, %v: %v, %d stores opened; want one", end, err, opened)
		}
	}
	asked := 0
	open := func(Key, string, storage.NameRules) (storage.Store, error) { return refusingGrep{asked: &asked}, nil }
	var bad *storage.GrepError
	r := New(routerSpaces, Fixed("dev", "main"), open, routerRules)
	if hits, err := r.Grep(context.Background(), storage.GrepAsk{Pattern: "(", In: storage.Whole()}); hits != nil || !errors.As(err, &bad) || asked != 1 {
		t.Errorf("Grep of a bad pattern: %v, %v, %d stores asked; want one", hits, err, asked)
	}
}

// refusingGrep: a store whose every grep is refused for its pattern, each
// counted.
type refusingGrep struct {
	storage.Store
	asked *int
}

func (s refusingGrep) Grep(context.Context, storage.GrepAsk) ([]storage.GrepHit, error) {
	*s.asked++
	return nil, &storage.GrepError{Pattern: "("}
}
