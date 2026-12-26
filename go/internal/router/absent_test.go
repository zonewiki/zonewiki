package router

import (
	"context"
	"errors"
	"fmt"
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

// absentRouter: a router over main and dev, of no files (routerListing),
// its Absent saying of ops that it isn't made yet, of bad that it can't be
// told and of any other nothing, each key it is asked recorded in asked.
func absentRouter(asked *[]Key) *Router {
	open := func(key Key, _ string, _ storage.NameRules) (storage.Store, error) {
		return routerListing{key: key}, nil
	}
	r := New(routerSpaces, Fixed("main", "dev"), open, unmadeRules)
	return r.WithAbsent(func(key Key) error {
		*asked = append(*asked, key)
		return map[Key]error{"ops": fmt.Errorf("ops: %w", ErrNotMade), "bad": errAbsent}[key]
	})
}

var errAbsent = errors.New("can't be told")

// PagePath of a page and For of a landing in a store the list lacks are
// refused with Absent's why, one not made yet too; where Absent says
// nothing, and without one, ErrNotExist and ErrBadName as for no one's.
// ErrClosed after Close; Absent not asked under a context ended, nor of a
// store that is listed.
func TestAWriteToAStoreNotListedIsRefusedWithWhy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var asked []Key
	r := absentRouter(&asked)
	path := func(r *Router, slug string) error { _, err := r.PagePath(ctx, slug); return err }
	land := func(r *Router, rel string) error {
		_, err := r.For(storage.Landing{Also: []string{"main/a.md", rel}})
		return err
	}
	for what, c := range map[string]struct{ err, want error }{
		"PagePath, not made":    {path(r, "ops/p"), ErrNotMade},
		"PagePath, not told":    {path(r, "bad/p"), errAbsent},
		"PagePath, no one's":    {path(r, "recipes/p"), storage.ErrNotExist},
		"PagePath, in no store": {path(r, "recipes"), storage.ErrNotExist},
		"For, not made":         {land(r, "ops/p.md"), ErrNotMade},
		"For, not told":         {land(r, "bad/p.md"), errAbsent},
		"For, no one's":         {land(r, "recipes/p.md"), storage.ErrBadName},
		"PagePath, no Absent":   {path(New(routerSpaces, Fixed("main"), nil, unmadeRules), "ops/p"), storage.ErrNotExist},
		"For, no Absent":        {land(New(routerSpaces, Fixed("main"), nil, unmadeRules), "ops/p.md"), storage.ErrBadName},
	} {
		if !errors.Is(c.err, c.want) || c.want != storage.ErrNotExist && errors.Is(c.err, storage.ErrNotExist) {
			t.Errorf("%s: %v, want %v", what, c.err, c.want)
		}
	}
	asked = nil
	if err := path(r, "dev/p"); !errors.Is(err, storage.ErrNoFile) || asked != nil {
		t.Errorf("PagePath(dev/p), a listed store: %v, asked %q; want its own answer", err, asked)
	}
	ended, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := r.PagePath(ended, "ops/p"); !errors.Is(err, context.Canceled) || asked != nil {
		t.Errorf("PagePath under an ended context: %v, asked %q; want context.Canceled, none asked", err, asked)
	}
	r.Close()
	if err := path(r, "ops/p"); !errors.Is(err, ErrClosed) {
		t.Errorf("PagePath after Close: %v, want ErrClosed", err)
	}
}

// A read (Read, Stat, Files' Open and Stat) of a store the list lacks is
// ErrNotExist where it isn't made yet, where Absent says nothing and without
// one, and Absent's error where that can't be told, never "nothing there".
// ErrClosed after Close.
func TestAReadOfAStoreNotListedFailsClosed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var asked []Key
	r := absentRouter(&asked)
	reads := map[string]func(r *Router, rel string) error{
		"Read":       func(r *Router, rel string) error { _, _, err := r.Read(ctx, rel); return err },
		"Stat":       func(r *Router, rel string) error { _, err := r.Stat(ctx, rel); return err },
		"Files.Open": func(r *Router, rel string) error { _, err := r.Files().Open(ctx, rel); return err },
		"Files.Stat": func(r *Router, rel string) error { _, err := r.Files().Stat(ctx, rel); return err },
	}
	plain := New(routerSpaces, Fixed("main"), nil, unmadeRules)
	for what, read := range reads {
		if err := read(r, "ops/_assets/f.txt"); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("%s(ops/...), not made yet: %v, want ErrNotExist", what, err)
		}
		if err := read(r, "bad/_assets/f.txt"); !errors.Is(err, errAbsent) {
			t.Errorf("%s(bad/...): %v, want Absent's error", what, err)
		}
		if err := read(r, "recipes/p"); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("%s(recipes/p), no one's: %v, want ErrNotExist", what, err)
		}
		if err := read(plain, "ops/p"); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("%s without Absent: %v, want ErrNotExist", what, err)
		}
	}
	r.Close()
	for what, read := range reads {
		if err := read(r, "ops/p"); !errors.Is(err, ErrClosed) {
			t.Errorf("%s after Close: %v, want ErrClosed", what, err)
		}
	}
}

// closedBeside: a routerListing that holds a folder and a byte.
type closedBeside struct{ routerListing }

func (closedBeside) Folders(context.Context, string) ([]string, error) { return []string{"f"}, nil }
func (closedBeside) Size(context.Context) (int64, error)               { return 1, nil }

// What is asked of the wiki's stores together answers without a closed one
// (Keys, Marks, the folders above the stores, the size), as if its space had
// none; what is asked of it by its folder, and every listing of pages, fails.
// The whole wiki's history leaves out only one that never had any
// (ErrNotOurs).
func TestAClosedStoreIsLeftOutOfWhatIsAskedOfAllTogether(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for what, c := range map[string]struct {
		why     error
		history bool
	}{
		"never ours":    {fmt.Errorf("another's: %w", ErrNotOurs), true},
		"can't be told": {errAbsent, false},
	} {
		stores := storesOf(func() ([]Listed, error) {
			return []Listed{{Key: "main", Mark: 1}, {Key: "dev", Closed: true}, {Key: "~/bob/home", Closed: true}}, nil
		})
		open := func(key Key, _ string, _ storage.NameRules) (storage.Store, error) {
			return closedBeside{routerListing{key: key}}, nil
		}
		r := New(routerSpaces, stores, open, unmadeRules).WithWay(func(key Key) error {
			if key == "main" {
				return nil
			}
			return c.why
		})
		marks, err := r.Marks()
		if keys := r.Keys(); len(keys) != 1 || keys[0] != "main" || len(marks) != 1 || err != nil {
			t.Errorf("%s: keys %q, marks %v, %v; want main's", what, keys, marks, err)
		}
		for _, under := range []string{"", "~", "~/bob"} {
			if _, err := r.Folders(ctx, under); err != nil {
				t.Errorf("%s: the folders in %q: %v", what, under, err)
			}
		}
		if _, err := r.Size(ctx); err != nil {
			t.Errorf("%s: the size: %v", what, err)
		}
		asked := func(in storage.Scope) (n int, err error) {
			err = r.EachHistory(storage.LogAsk{In: in}, func(Key, storage.History) error { n++; return nil })
			return n, err
		}
		if n, err := asked(storage.Whole()); n != 1 || (err == nil) != c.history {
			t.Errorf("%s: the whole wiki's history: %d asked, %v", what, n, err)
		}
		if _, err := asked(storage.Under("dev")); err == nil {
			t.Errorf("%s: dev's history: no error", what)
		}
		if _, err := r.Folders(ctx, "dev"); err == nil {
			t.Errorf("%s: dev's folders: no error", what)
		}
		if err := r.Names(ctx, storage.Whole(), func(string) bool { return true }); err == nil {
			t.Errorf("%s: every page's name: no error", what)
		}
	}
}
