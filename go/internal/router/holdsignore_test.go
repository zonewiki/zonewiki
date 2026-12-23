package router

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// routerHoldsIgnoreRouter: a router over a git repository per key in a
// fresh wiki folder holding files (by the wiki's rels), split as storeOf
// does (place.StoreOf, or place.KeptWholeOf for one store "") and with
// place.StoreKeeps, as the wiki hands them in. A file whose text is "-> " and a path is a link to that path.
func routerHoldsIgnoreRouter(t *testing.T, storeOf func(place.StoreLayout, string) (string, string, bool), keys []Key, files map[string]string) *Router {
	t.Helper()
	data := t.TempDir()
	for _, key := range keys {
		dir := filepath.Join(data, filepath.FromSlash(string(key)))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		routerGitIn(t, dir, "init", "-q")
	}
	for rel, text := range files {
		p := filepath.Join(data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if to, link := strings.CutPrefix(text, "-> "); link {
			if err := os.Symlink(to, p); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	open := func(key Key, prefix string, rules storage.NameRules) (storage.Store, error) {
		dir := filepath.Join(data, filepath.FromSlash(prefix))
		return gitstore.Open(dir, rules, gitstore.Options{Git: routerGit{gitrepo.Repo{Dir: dir}}})
	}
	layout := func(rel string) (Key, string, bool) {
		key, inner, ok := storeOf(place.SpaceStores, rel)
		return Key(key), inner, ok
	}
	return New(layout, Fixed(keys...), open, routerRules).
		WithKeeps(func(rel string) bool { return place.StoreKeeps(place.SpaceStores, rel) })
}

// A space's store holding only its own .gitignore (place.StoreIgnoreFile,
// which every store gets with its history) holds nothing: an empty user's
// home isn't among Folders("~"); with one page, one file at its top or
// one task file besides it, it holds. The one store "" of a
// wiki kept whole (place.KeptWholeOf) keeps no such file at its top
// (place.StoreKeeps): its .gitignore holds.
func TestHoldsLeavesTheStoresIgnoreFileOut(t *testing.T) {
	t.Parallel()
	ig := place.StoreIgnoreFile
	keys := []Key{"main", "~/alice/home", "~/bob/home", "~/carol/home", "~/dave/home"}
	r := routerHoldsIgnoreRouter(t, place.StoreOf, keys, map[string]string{
		"main/" + ig: "x\n", "main/a.md": "# A\n",
		"~/alice/home/" + ig: "x\n",
		"~/bob/home/" + ig:   "x\n", "~/bob/home/p.md": "# P\n",
		"~/carol/home/" + ig: "x\n", "~/carol/home/notes.txt": "n\n",
		"~/dave/home/" + ig: "x\n", "~/dave/home/_tasks/lists.json": "{}\n",
	})
	got, err := r.Folders(context.Background(), "~")
	if want := []string{"~/bob", "~/carol", "~/dave"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("Folders(~): %q, %v; want %q", got, err, want)
	}
	one := routerHoldsIgnoreRouter(t, place.KeptWholeOf, []Key{""}, map[string]string{ig: "x\n"})
	if holds, err := one.holds(context.Background(), Listed{}); err != nil || !holds {
		t.Errorf("the one store with its .gitignore alone: holds %v, %v; want true", holds, err)
	}
}

// A store whose one entry is a link put there by hand, which no store
// reads, holds something: its folder is among Folders, so what looks for
// a task's files there (access's TaskFolderAnywhere) meets the link.
func TestHoldsCountsALinkAlone(t *testing.T) {
	t.Parallel()
	ig := place.StoreIgnoreFile
	r := routerHoldsIgnoreRouter(t, place.StoreOf, []Key{"main", "~/alice/home", "~/bob/home"}, map[string]string{
		"main/a.md": "# A\n", "~/alice/home/" + ig: "x\n",
		"~/bob/home/" + ig: "x\n", "~/bob/home/_tasks/files/an-id": "-> " + t.TempDir(),
	})
	if got, err := r.Folders(context.Background(), "~"); err != nil || !slices.Equal(got, []string{"~/bob"}) {
		t.Errorf("Folders(~): %q, %v; want ~/bob alone", got, err)
	}
}
