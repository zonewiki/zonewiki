package shared

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"zonewiki/internal/storage"
)

// What a write commits first is asked of the spaces its files lie in: with
// dev's git broken, main's pending page is committed before a write to it,
// and a write to dev's is refused.
func TestKeepPendingPagesAsksTheSpacesOfItsFiles(t *testing.T) {
	sh, _, _ := historyByRelShared(t)
	at := func(rel string) string { return filepath.Join(sh.Cfg.Data, filepath.FromSlash(rel)) }
	for _, rel := range []string{"main/a.md", "dev/b.md"} {
		if err := os.WriteFile(at(rel), []byte("by hand\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Rename(at("dev/.git/objects"), at("dev/.git/away")); err != nil {
		t.Fatal(err)
	}
	sh.WithPagesLocked(func(ph PagesHeld) {
		if n, err := sh.KeepPendingPages(ph, []string{at("main/a.md")}, "a"); n != 1 || err != nil {
			t.Errorf("main's page: %d kept, %v; want 1", n, err)
		}
		if n, err := sh.KeepPendingPages(ph, []string{at("main/a.md"), at("dev/b.md")}, "both"); n != 0 || err == nil {
			t.Errorf("dev's page too: %d kept, %v; want an error", n, err)
		}
	})
}

// The spaces files lie in, each once; none for a file in no space or
// outside the wiki.
func TestPartsOfNamesTheSpacesOfTheFiles(t *testing.T) {
	sh := testShared(t, nil)
	at := func(rel string) string { return filepath.Join(sh.Cfg.Data, filepath.FromSlash(rel)) }
	got := sh.partsOf([]string{at("main/a.md"), at("~/alice/home/x.md"), at("dev/b.md"), at("main/n/c.md"), at("loose.md"), "/elsewhere/dev/x.md"})
	if want := storage.Under("dev", "main", "~/alice/home"); !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
	if got := sh.partsOf([]string{at("loose.md")}); !got.Empty() {
		t.Errorf("a file in no space: %+v, want nothing", got)
	}
}
