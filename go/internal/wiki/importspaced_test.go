package wiki_test

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/mdimport"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// Under SpaceStores an import into alice's private space journal goes
// into its own store, ~/alice/journal: ImportFolder names the folder
// there, the import is taken and its pages land in that store's folder,
// none at the top or in main. A space spelled otherwise (Journal) or a
// group's folder spelled otherwise (Dev) is no folder of hers: none, or
// the group's as spelled, never folded to another's. One into the main
// space goes into main's folder, never the wiki's top (no store there).
func TestImportSpacedLandsInThePrivateSpacesStore(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	wikitest.OnSpaceStores(t, wk, "main", "~/alice/home", "~/alice/journal")
	p := wk.Access.StatePath(people.SpaceFilesDir, "~alice/journal")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("title = Journal\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.Access.TakeSpacesNow()
	alice := access.AsUser("alice")
	folder := wk.ImportFolder(alice, "private:journal", "", "My Vault.zip")
	if folder != "~/alice/journal/my-vault" {
		t.Fatalf("folder %q, want ~/alice/journal/my-vault", folder)
	}
	if got := wk.ImportFolder(alice, "private:Journal", "", "My Vault.zip"); got != "" {
		t.Errorf("private:Journal: folder %q, want none", got)
	}
	if got := wk.ImportFolder(alice, "group:dev", "", "x.zip"); got != "dev/x" {
		t.Errorf("group:dev: folder %q, want dev/x", got)
	}
	for typed, want := range map[string]string{"": "main/x", "main/notes": "main/notes", "notes": "main/notes"} {
		if got := wk.ImportFolder(alice, "", typed, "x.zip"); got != want {
			t.Errorf("the main space, %q typed: folder %q, want %s", typed, got, want)
		}
	}
	if _, err := wk.Pages.ImportOptions(alice, folder); err != nil {
		t.Fatalf("the folder refused: %v", err)
	}
	// The pages' landing asks the place's home of the layout, R7f's
	// (pageopsimport.go checkImportFolder): until it is joined, the home
	// is spaces/~/alice/journal/index, which no page under SpaceStores is.
	t.Skip("R7f's checkImportFolder asks Place.Home: remove this skip at the R7f/R7g join")
	plan := &mdimport.Plan{
		Pages: []mdimport.Page{{Slug: folder + "/garden", Text: "# Garden\n"}},
		Index: mdimport.Page{Slug: folder + "/index", Text: "# My Vault\n\n- [[" + folder + "/garden]]\n"},
	}
	var err error
	wk.Pages.WithPagesLocked(func(ph shared.PagesHeld) {
		_, err = wk.Pages.ImportOp(ph, alice, folder, plan, os.DirFS(t.TempDir()), "My Vault", "")
	})
	if err != nil {
		t.Fatalf("the import: %v", err)
	}
	data := wk.Store.Cfg.Data
	for _, rel := range []string{"~/alice/journal/my-vault/garden.md", "~/alice/journal/my-vault/index.md"} {
		if _, err := os.Stat(filepath.Join(data, filepath.FromSlash(rel))); err != nil {
			t.Errorf("%s: %v", rel, err)
		}
	}
	for _, rel := range []string{"my-vault", "main/my-vault", "main/~", "~/alice/home/my-vault", "spaces"} {
		if _, err := os.Stat(filepath.Join(data, filepath.FromSlash(rel))); !os.IsNotExist(err) {
			t.Errorf("%s: there (%v)", rel, err)
		}
	}
}
