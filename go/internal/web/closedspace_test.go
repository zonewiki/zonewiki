package web

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// closedSpaceLists: views made from the pages of the whole wiki.
var closedSpaceLists = []string{"/search?q=p", "/folder/dev", "/api/pages-list", "/updates"}

// closedSpace: dev, a space with a store, closed: its line taken off the
// list of the repositories Zonewiki made, so that its .git is another's; or
// its folder gone too, and once it reads as not made yet what put puts in
// its place. The stores read again; all put back at the test's end, which
// looks at every page.
func closedSpace(t *testing.T, wk *wiki.Wiki, put func(dir string) error) {
	t.Helper()
	list := wk.Store.StatePath(store.ReposListName)
	b, err := os.ReadFile(list)
	if err != nil {
		t.Fatal(err)
	}
	lines := slices.DeleteFunc(strings.SplitAfter(string(b), "\n"), func(l string) bool { return strings.HasPrefix(l, "dev\t") })
	if err := os.WriteFile(list, []byte(strings.Join(lines, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	dir, away := filepath.Join(wk.Store.Cfg.Data, "dev"), filepath.Join(t.TempDir(), "dev")
	t.Cleanup(func() {
		if put != nil {
			_ = os.Remove(dir)
			_ = os.Rename(away, dir)
		}
		_ = os.WriteFile(list, b, 0o600)
		storetest.ReadAgain(wk.Store)
	})
	if put != nil {
		if err := os.Rename(dir, away); err != nil {
			t.Fatal(err)
		}
		storetest.ReadAgain(wk.Store)
		if err := put(dir); err != nil {
			t.Fatal(err)
		}
	}
	storetest.ReadAgain(wk.Store)
}

// A space that is closed, another's repository, a file or a link at its
// place: bob, a member, is told by every door that names a page there that
// it couldn't be read (a change: that nothing was changed), and by the
// views of the whole wiki that a part couldn't be; alice, an admin outside
// it, dana and a visitor get byte for byte what they got while it was
// whole, which is what a space that isn't there gives.
func TestAClosedSpaceIsSaidToWhoSeesIt(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a store's folder")
	for name, put := range map[string]func(dir string) error{
		"another's repository": nil,
		"a file":               func(dir string) error { return os.WriteFile(dir, []byte("x"), 0o666) },
		"a link":               func(dir string) error { return os.Symlink(t.TempDir(), dir) },
	} {
		t.Run(name, func(t *testing.T) {
			wk, do := brokenPastWeb(t)
			outside, before := []string{"alice", "dana", ""}, map[string]string{}
			each := func(see func(key, said string)) {
				for _, user := range outside {
					for _, a := range nameUnreadAsks {
						target := strings.Replace(a.target, "%s", "dev/p", 1)
						see(user+a.method+target, nameUnreadAnswer(do(user, a.method, target, a.form)))
					}
					for _, target := range closedSpaceLists {
						see(user+"GET"+target, nameUnreadAnswer(do(user, "GET", target, nil)))
					}
				}
			}
			each(func(key, said string) { before[key] = said })
			closedSpace(t, wk, put)
			each(func(key, said string) {
				if said != before[key] {
					t.Errorf("%s: %.300s\nwant as before: %.300s", key, said, before[key])
				}
			})
			for _, a := range nameUnreadAsks {
				want := wiki.MsgPartUnread.With().String()
				if a.method == "POST" {
					want = wiki.MsgNothingChanged.With().String()
				}
				for _, slug := range []string{"dev/p", "dev/nosuch"} {
					if w := do("bob", a.method, strings.Replace(a.target, "%s", slug, 1), a.form); w.Code != 500 || strings.TrimSpace(w.Body.String()) != want {
						t.Errorf("bob, %s %s of %s: %d %.200s; want 500 %q", a.method, a.target, slug, w.Code, w.Body, want)
					}
				}
			}
			for _, target := range closedSpaceLists[:3] { // /updates says it of a page he watches (updatesunread_test.go)
				if w := do("bob", "GET", target, nil); w.Code != 500 && !strings.Contains(w.Body.String(), "couldn") {
					t.Errorf("bob, %s: %d %.300s; want that a part couldn't be read", target, w.Code, w.Body)
				}
			}
		})
	}
}
