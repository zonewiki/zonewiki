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

// historyByAsked: the keys EachHistory of r asks over in (in any case
// where folded), in order, each history's log of in read (its files the
// wiki's rels, appended to files), and its error.
func historyByAsked(r *Router, in storage.Scope, folded bool, files *[]string) ([]Key, error) {
	var asked []Key
	ask := storage.LogAsk{In: in, Fold: folded, Files: true}
	err := r.EachHistory(ask, func(key Key, h storage.History) error {
		asked = append(asked, key)
		return h.Log(context.Background(), ask, func(c storage.Change) bool {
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
	if asked, err := historyByAsked(r, storage.Under("dev"), false, &files); err != nil || !slices.Equal(asked, []Key{"dev"}) {
		t.Errorf("EachHistory of dev: %q, %v; want dev alone", asked, err)
	}
	slices.Sort(files)
	if !slices.Equal(files, []string{"dev/idea.md", "dev/notes/a.md"}) {
		t.Errorf("dev's log: %q; want its files by the wiki's rels", files)
	}
	files = nil
	if asked, err := historyByAsked(r, storage.Under("Dev"), true, &files); err != nil || !slices.Equal(asked, []Key{"dev"}) || len(files) != 2 {
		t.Errorf("EachHistory of Dev in any case: %q, %q, %v; want dev and its files", asked, files, err)
	}
	if asked, err := historyByAsked(r, storage.Under("Dev"), false, &files); err != nil || len(asked) != 0 {
		t.Errorf("EachHistory of Dev, the case kept: %q, %v; want none asked", asked, err)
	}
	_, err := historyByAsked(r, storage.Whole(), false, &files)
	if !errors.Is(err, ErrStore) || !errors.Is(err, cause) {
		t.Errorf("EachHistory of the whole wiki, a store unopened: %v; want ErrStore wrapping why", err)
	} else if leak := routerLeaks(err, "disk"); leak != "" {
		t.Errorf("EachHistory's error %q names %q", err, leak)
	}
	delete(broken, "~/alice/journal")
	if asked, err := historyByAsked(r, storage.Whole(), false, &files); err != nil || !slices.Equal(asked, routerKeys) {
		t.Errorf("EachHistory of the whole wiki: %q, %v; want every store", asked, err)
	}
}

// Version reads a token of each store's version, whole or its start,
// and hands back that store's history and no other; a bare id, a store
// none of the wiki's, a store unopened and an id not in the store's form
// are all alike refused, with nothing else asked.
func TestRouterVersionNamesItsStore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, data := routerRoots(t, nil)
	for _, key := range []Key{"main", "dev"} {
		head := strings.TrimSpace(routerGitIn(t, filepath.Join(data, string(key)), "rev-parse", "HEAD"))
		for _, text := range []string{head + "@" + string(key), head[:7] + "@" + string(key)} {
			v, h, ok := r.Version(text)
			if !ok || v.Store != key || v.String() != text {
				t.Errorf("Version(%s): %+v, %v; want store %q", text, v, ok, key)
				continue
			}
			if c, err := h.Change(ctx, v.ID); err != nil || string(c.ID) != head {
				t.Errorf("Version(%s)'s history: %+v, %v; want its store's change", text, c, err)
			}
		}
		if v, h, ok := r.Version(head); ok || h != nil || !v.IsZero() {
			t.Errorf("Version of a bare id on several stores: %+v, %v; want refused", v, ok)
		}
	}
	r, data = routerRoots(t, map[Key]error{"~/alice/journal": errors.New("the disk under it is gone")})
	head := strings.TrimSpace(routerGitIn(t, filepath.Join(data, "dev"), "rev-parse", "HEAD"))
	for _, text := range []string{head + "@~/alice/journal", head + "@nowhere", "zz" + head[2:] + "@dev", head + "@dev@main"} {
		if v, h, ok := r.Version(text); ok || h != nil || !v.IsZero() {
			t.Errorf("Version(%s): %+v, %v; want refused like an unknown version", text, v, ok)
		}
	}
}

// With the one store "" a bare id is that store's, as today; a token
// naming a store is none.
func TestRouterVersionOfOneStoreIsBare(t *testing.T) {
	t.Parallel()
	r := New(routerSpaces, func() []Key { return []Key{""} }, func(Key, string, storage.NameRules) (storage.Store, error) {
		return historyBySame{}, nil
	}, routerRules)
	if v, h, ok := r.Version("abc1234"); !ok || h == nil || v != (storage.VersionAt{ID: "abc1234"}) {
		t.Errorf("Version of a bare id on one store: %+v, %v; want store \"\"", v, ok)
	}
	if _, _, ok := r.Version("abc1234@dev"); ok {
		t.Error("Version of a token naming a store the wiki hasn't: taken")
	}
}

// historyBySame: a store whose history says it has every version.
type historyBySame struct{ storage.Store }

func (historyBySame) VersionForm(string) bool { return true }
