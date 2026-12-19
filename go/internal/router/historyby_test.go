package router

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// historyByAsked: the keys EachHistory of r asks over in, in order, each
// history's log of in read (its files the wiki's rels, appended to
// files), and its error.
func historyByAsked(r *Router, in storage.Scope, files *[]string) ([]Key, error) {
	var asked []Key
	err := r.EachHistory(in, func(key Key, h storage.History) error {
		asked = append(asked, key)
		return h.Log(context.Background(), storage.LogAsk{In: in, Files: true}, func(c storage.Change) bool {
			for _, f := range c.Files {
				*files = append(*files, f.Rel)
			}
			return true
		})
	})
	return asked, err
}

// EachHistory asks the history of each store a scope reaches, and only
// those, each its part, the rels the wiki's; a store that can't be
// opened fails a scope that reaches it, naming no store, and no other.
func TestRouterEachHistoryAsksTheStoresAScopeReaches(t *testing.T) {
	t.Parallel()
	cause := errors.New("the disk under it is gone")
	broken := map[Key]error{"~/alice/journal": cause}
	r, _ := routerRoots(t, broken)
	var files []string
	if asked, err := historyByAsked(r, storage.Under("dev"), &files); err != nil || !slices.Equal(asked, []Key{"dev"}) {
		t.Errorf("EachHistory of dev: %q, %v; want dev alone", asked, err)
	}
	slices.Sort(files)
	if !slices.Equal(files, []string{"dev/idea.md", "dev/notes/a.md"}) {
		t.Errorf("dev's log: %q; want its files by the wiki's rels", files)
	}
	_, err := historyByAsked(r, storage.Whole(), &files)
	if !errors.Is(err, ErrStore) || !errors.Is(err, cause) {
		t.Errorf("EachHistory of the whole wiki, a store unopened: %v; want ErrStore wrapping why", err)
	} else if leak := routerLeaks(err, "disk"); leak != "" {
		t.Errorf("EachHistory's error %q names %q", err, leak)
	}
	delete(broken, "~/alice/journal")
	if asked, err := historyByAsked(r, storage.Whole(), &files); err != nil || !slices.Equal(asked, routerKeys) {
		t.Errorf("EachHistory of the whole wiki: %q, %v; want every store", asked, err)
	}
}

// HistoryWith finds the one store whose history has a version, whole or
// its start; none has a version unknown to all; a store that can't say
// fails the call, naming no store, never "none".
func TestRouterHistoryWithFindsTheVersionsStore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, data := routerRoots(t, nil)
	for _, key := range []Key{"main", "dev"} {
		head := strings.TrimSpace(routerGitIn(t, filepath.Join(data, string(key)), "rev-parse", "HEAD"))
		for _, v := range []string{head, head[:12]} {
			got, h, err := r.HistoryWith(ctx, storage.Version(v))
			if err != nil || got != key {
				t.Errorf("HistoryWith(%s): %q, %v; want %q", v, got, err, key)
				continue
			}
			if c, err := h.Change(ctx, storage.Version(v)); err != nil || string(c.ID) != head {
				t.Errorf("HistoryWith(%s)'s Change: %+v, %v", v, c, err)
			}
		}
	}
	if _, _, err := r.HistoryWith(ctx, storage.Version(strings.Repeat("0", 40))); !errors.Is(err, storage.ErrNoVersion) {
		t.Errorf("HistoryWith of no store's version: %v; want ErrNoVersion", err)
	}
	r, data = routerRoots(t, map[Key]error{"~/alice/journal": errors.New("the disk under it is gone")})
	head := strings.TrimSpace(routerGitIn(t, filepath.Join(data, "dev"), "rev-parse", "HEAD"))
	if _, _, err := r.HistoryWith(ctx, storage.Version(head)); !errors.Is(err, ErrStore) || routerLeaks(err, "disk") != "" {
		t.Errorf("HistoryWith with a store unopened: %v; want ErrStore, naming none", err)
	}
}

// historyBySame: a store whose history says it has every version.
type historyBySame struct{ storage.Store }

func (historyBySame) VersionForm(string) bool { return true }

func (historyBySame) Change(_ context.Context, v storage.Version) (storage.Change, error) {
	return storage.Change{ID: v}, nil
}

// A version two stores both have (the start of a hash both stores'
// versions share) is none: neither store is guessed.
func TestRouterHistoryWithGuessesNoStoreOfTwo(t *testing.T) {
	t.Parallel()
	r := New(routerSpaces, func() []Key { return []Key{"main", "dev"} }, func(Key, string, storage.NameRules) (storage.Store, error) {
		return historyBySame{}, nil
	}, routerRules)
	if key, h, err := r.HistoryWith(context.Background(), "abc1234"); !errors.Is(err, storage.ErrNoVersion) || h != nil || key != "" {
		t.Errorf("HistoryWith of a version in two stores: %q, %v, %v; want ErrNoVersion", key, h, err)
	}
}
