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

// A read of a store keys lacks (Read, Stat, Files' Open and Stat) is
// ErrNotExist where Unmade names its folder (nothing there yet) or no
// list names it (Unmade's ErrNotExist), and without Unmade; Unmade's
// error where something is at its place or the registry can't judge:
// never "nothing there", or an upload's "not there" writes over a file
// put there by hand at the first write (6e-unmade). ErrClosed after Close.
func TestUnmadeReadsFailClosed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var asked []Key
	r := unmadeRouter(t.TempDir(), &asked)
	reads := map[string]func(r *Router, rel string) error{
		"Read":       func(r *Router, rel string) error { _, _, err := r.Read(ctx, rel); return err },
		"Stat":       func(r *Router, rel string) error { _, err := r.Stat(ctx, rel); return err },
		"Files.Open": func(r *Router, rel string) error { _, err := r.Files().Open(ctx, rel); return err },
		"Files.Stat": func(r *Router, rel string) error { _, err := r.Files().Stat(ctx, rel); return err },
	}
	plain := New(routerSpaces, func() []Key { return []Key{"main"} }, nil, unmadeRules)
	for what, read := range reads {
		if err := read(r, "ops/_assets/f.txt"); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("%s(ops/...), nothing there: %v, want ErrNotExist", what, err)
		}
		if err := read(r, "bad/_assets/f.txt"); err == nil || err.Error() != "can't be told" {
			t.Errorf("%s(bad/...): %v, want Unmade's error", what, err)
		}
		if err := read(plain, "ops/p"); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("%s without Unmade: %v, want ErrNotExist", what, err)
		}
	}
	r.Close()
	for what, read := range reads {
		if err := read(r, "ops/p"); !errors.Is(err, ErrClosed) {
			t.Errorf("%s after Close: %v, want ErrClosed", what, err)
		}
	}
}

// PagePath under a context ended is its error, Unmade not asked (review
// 6e-unmade part 1, L3).
func TestUnmadePagePathContextEnded(t *testing.T) {
	t.Parallel()
	var asked []Key
	r := unmadeRouter(t.TempDir(), &asked)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.PagePath(ctx, "ops/p"); !errors.Is(err, context.Canceled) || len(asked) != 0 {
		t.Errorf("PagePath under an ended context: %v, asked %q; want context.Canceled, none asked", err, asked)
	}
}
