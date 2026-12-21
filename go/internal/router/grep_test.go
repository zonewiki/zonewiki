package router

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// routerGrepSlugs: the slugs of hits, in their order.
func routerGrepSlugs(hits []storage.GrepHit) string {
	var slugs []string
	for _, h := range hits {
		slugs = append(slugs, h.Slug)
	}
	return strings.Join(slugs, " ")
}

// The router's grep is each store's own, its hits under the wiki's
// names, by slug (not in the keys' order); a file in no store is never read.
func TestRouterGrepJoinsEachStoresHits(t *testing.T) {
	t.Parallel()
	r, _ := routerRoots(t, nil)
	hits, err := r.Grep(context.Background(), storage.GrepAsk{Pattern: "^# ", In: storage.Whole()})
	if want := "dev/idea dev/notes/a main/recipes/soup ~/alice/journal/x"; err != nil || routerGrepSlugs(hits) != want {
		t.Fatalf("Grep: %v, %v; want %s", hits, err, want)
	}
	if h := hits[2]; h.Number != 1 || h.Line != "# Soup" {
		t.Errorf("the first hit: %+v", h)
	}
	hits, err = r.Grep(context.Background(), storage.GrepAsk{Pattern: "idea", IgnoreCase: true, In: storage.Under("~")})
	if err != nil || hits != nil {
		t.Errorf("Grep under ~: %v, %v; want none", hits, err)
	}
}

// A scope in one store asks only that store: the others, which can't
// be opened, are never opened.
func TestRouterGrepAsksOnlyTheStoresTheScopeReaches(t *testing.T) {
	t.Parallel()
	gone := errors.New("the disk under it is gone")
	r, _ := routerRoots(t, map[Key]error{"main": gone, "~/alice/journal": gone, "blank": gone})
	hits, err := r.Grep(context.Background(), storage.GrepAsk{Pattern: "#", In: storage.Under("dev/notes")})
	if err != nil || routerGrepSlugs(hits) != "dev/notes/a" {
		t.Errorf("Grep in dev/notes: %v, %v", hits, err)
	}
	hits, err = r.Grep(context.Background(), storage.GrepAsk{Pattern: "#", In: storage.In("").But("recipes")})
	if err != nil || hits != nil {
		t.Errorf("Grep of the top, in no store: %v, %v", hits, err)
	}
}

// routerGrepFailing: a store whose grep fails with err.
type routerGrepFailing struct {
	storage.Store
	err error
}

func (s routerGrepFailing) Grep(context.Context, storage.GrepAsk) ([]storage.GrepHit, error) {
	return nil, s.err
}

// One store failing fails the whole grep, no hits: a store not opened, a
// store whose grep fails, a store with no grep of its own (never Go's
// regexp beside another store's grep).
func TestRouterGrepFailsWhereOneStoreFails(t *testing.T) {
	t.Parallel()
	fire := errors.New("alice's journal is on fire")
	for name, wrap := range map[string]func(storage.Store) storage.Store{
		"failing grep": func(st storage.Store) storage.Store { return routerGrepFailing{st, fire} },
		"no grep":      func(st storage.Store) storage.Store { return struct{ storage.Store }{st} },
	} {
		r, _ := routerRoots(t, nil)
		e, err := r.Store("~/alice/journal")
		if err != nil {
			t.Fatal(err)
		}
		e.Raw = wrap(e.Raw)
		e.Store = under(e.Prefix, e.Raw)
		r.opened[e.Key] = e
		hits, err := r.Grep(context.Background(), storage.GrepAsk{Pattern: "#", In: storage.Whole()})
		if hits != nil || !errors.Is(err, ErrStore) || storage.OnlySkipped(err) || routerLeaks(err, "fire") != "" {
			t.Errorf("%s: %v, %v; want ErrStore and no hits", name, hits, err)
		}
	}
	r, _ := routerRoots(t, map[Key]error{"blank": fire})
	if hits, err := r.Grep(context.Background(), storage.GrepAsk{Pattern: "#", In: storage.Whole()}); hits != nil || !errors.Is(err, ErrStore) {
		t.Errorf("a store not opened: %v, %v", hits, err)
	}
	r, _ = routerRoots(t, nil)
	_, err := r.Grep(context.Background(), storage.GrepAsk{Pattern: "(", In: storage.Whole()})
	if e := (*storage.GrepError)(nil); !errors.As(err, &e) || e.Pattern == "" {
		t.Errorf("a pattern git refuses: %v; want its GrepError", fmt.Sprint(err))
	}
}

// A space listed but not made yet (no repository: none of keys, Unmade
// names its folder) holds nothing: the grep asks neither it nor Unmade,
// as the other listings don't.
func TestRouterGrepSkipsAStoreNotMadeYet(t *testing.T) {
	t.Parallel()
	r, _ := routerRoots(t, nil)
	var asked []Key
	r = r.WithUnmade(func(key Key) (string, error) { asked = append(asked, key); return t.TempDir(), nil })
	for in, want := range map[string]string{"": "dev/idea dev/notes/a main/recipes/soup ~/alice/journal/x", "ops": "", "~/bob": ""} {
		scope := storage.Whole()
		if in != "" {
			scope = storage.Under(in)
		}
		hits, err := r.Grep(context.Background(), storage.GrepAsk{Pattern: "#", In: scope})
		if err != nil || routerGrepSlugs(hits) != want {
			t.Errorf("Grep in %q: %v, %v; want %q", in, hits, err, want)
		}
	}
	if asked != nil {
		t.Errorf("Unmade asked of %q", asked)
	}
}
