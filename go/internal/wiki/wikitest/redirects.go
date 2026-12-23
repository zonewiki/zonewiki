// A wiki that zonewiki format moved, for the tests of its old addresses.

package wikitest

import (
	"os"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/wiki"
)

// WithRedirects: wk with the redirect table text in its .zone, its folder
// taken again as a start takes it, under the settings it has.
func WithRedirects(t testing.TB, wk *wiki.Wiki, table string) {
	t.Helper()
	if err := os.WriteFile(wk.Store.StatePath(place.RedirectsName), []byte(table), 0o600); err != nil {
		t.Fatal(err)
	}
	s := wk.Store.Settings()
	if err := wk.Store.TakeFolder(wk.Store.Cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.Store.StartStores(s); err != nil {
		t.Fatal(err)
	}
}
