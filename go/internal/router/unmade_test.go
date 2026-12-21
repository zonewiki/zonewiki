package router

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// unmadeRules: the wiki's name rules of these tests: no part led by "_"
// or "." (as access's).
var unmadeRules = storage.NameRules{Page: func(slug string) bool {
	for part := range strings.SplitSeq(slug, "/") {
		if strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}}

// unmadeRouter: a router over main and dev, of no files (routerListing),
// its Unmade the folder root/<key> for ops and an error for bad, each
// key it is asked recorded in asked.
func unmadeRouter(root string, asked *[]Key) *Router {
	open := func(key Key, _ string, _ storage.NameRules) (storage.Store, error) {
		return routerListing{key: key}, nil
	}
	r := New(routerSpaces, func() []Key { return []Key{"main", "dev"} }, open, unmadeRules)
	return r.WithUnmade(func(key Key) (string, error) {
		*asked = append(*asked, key)
		if key == "bad" {
			return "", errors.New("can't be told")
		}
		return filepath.Join(root, string(key)), nil
	})
}

// PagePath of a page in a store keys lacks gives Unmade's folder joined
// with its name, there or not; Unmade's error as it is; ErrNotExist for a
// name the rules below the store refuse (Unmade not asked), ErrClosed
// after Close; without Unmade, ErrNotExist as for no one's.
func TestUnmadePagePath(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	root := t.TempDir()
	var asked []Key
	r := unmadeRouter(root, &asked)
	if p, err := r.PagePath(ctx, "ops/notes/p"); err != nil || p != filepath.Join(root, "ops", "notes", "p.md") {
		t.Errorf("PagePath(ops/notes/p): %q, %v", p, err)
	}
	if _, err := r.PagePath(ctx, "bad/p"); err == nil || err.Error() != "can't be told" {
		t.Errorf("PagePath(bad/p): %v, want Unmade's error", err)
	}
	asked = nil
	for _, slug := range []string{"ops/_assets/x", "ops/.git/x", "ops/a/../b", "recipes"} {
		if _, err := r.PagePath(ctx, slug); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("PagePath(%s): %v, want ErrNotExist", slug, err)
		}
	}
	if len(asked) != 0 {
		t.Errorf("Unmade asked of %q for names refused", asked)
	}
	if _, err := r.PagePath(ctx, "dev/p"); !errors.Is(err, storage.ErrNoFile) {
		t.Errorf("PagePath(dev/p), a made store: %v, want its own answer", err)
	}
	r.Close()
	if _, err := r.PagePath(ctx, "ops/p"); !errors.Is(err, ErrClosed) {
		t.Errorf("PagePath after Close: %v, want ErrClosed", err)
	}
	plain := New(routerSpaces, func() []Key { return []Key{"main"} }, nil, unmadeRules)
	if _, err := plain.PagePath(ctx, "ops/p"); !errors.Is(err, storage.ErrNotExist) {
		t.Errorf("PagePath without Unmade: %v, want ErrNotExist", err)
	}
}
