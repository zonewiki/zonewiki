package wiki_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/mdimport"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// Where each space is a store, an import into alice's private space journal goes
// into its own store, ~/alice/journal: ImportFolder names the folder
// there, the import is taken and its pages land in that store's folder,
// none at the top or in main. A space spelled otherwise (Journal) or a
// group's folder spelled otherwise (Dev) is no folder of hers: none, or
// the group's as spelled, never folded to another's. One into the main
// space goes into main's folder and lands there, never at the wiki's top
// (no store there).
func TestImportSpacedLandsInThePrivateSpacesStore(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	wikitest.OnStores(t, wk, "main", "~/alice/home", "~/alice/journal")
	p := wk.Access.StatePath(people.SpaceFilesDir, "~alice/journal")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("title = Journal\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.Access.TakeSpacesNow()
	alice := access.AsUser("alice")
	folder := typedImportFolder(t, wk, alice, "private:journal", "", "My Vault.zip")
	if folder != "~/alice/journal/my-vault" {
		t.Fatalf("folder %q, want ~/alice/journal/my-vault", folder)
	}
	if got := typedImportFolder(t, wk, alice, "private:Journal", "", "My Vault.zip"); got != "" {
		t.Errorf("private:Journal: folder %q, want none", got)
	}
	for _, typed := range []string{"~/Alice/journal/v", " ~/alice/journal /v", "~/zed"} {
		typedImportFolderRefused(t, wk, alice, "", typed)
	}
	if got := typedImportFolder(t, wk, alice, "group:dev", "", "x.zip"); got != "dev/x" {
		t.Errorf("group:dev: folder %q, want dev/x", got)
	}
	for typed, want := range map[string]string{"": "main/x", "main/notes": "main/notes", "notes": "main/notes"} {
		if got := typedImportFolder(t, wk, alice, "", typed, "x.zip"); got != want {
			t.Errorf("the main space, %q typed: folder %q, want %s", typed, got, want)
		}
	}
	importR7hLand(t, wk, alice, folder)
	importR7hLand(t, wk, alice, typedImportFolder(t, wk, alice, "", "", "x.zip"))
	data := wk.Store.Cfg.Data
	for _, rel := range []string{"~/alice/journal/my-vault/garden.md", "~/alice/journal/my-vault/index.md", "main/x/garden.md", "main/x/index.md"} {
		if _, err := os.Stat(filepath.Join(data, filepath.FromSlash(rel))); err != nil {
			t.Errorf("%s: %v", rel, err)
		}
	}
	for _, rel := range []string{"my-vault", "main/my-vault", "main/~", "~/alice/home/my-vault", "spaces", "x"} {
		if _, err := os.Stat(filepath.Join(data, filepath.FromSlash(rel))); !os.IsNotExist(err) {
			t.Errorf("%s: there (%v)", rel, err)
		}
	}
}

// importR7hLand: an import of a vault of two pages into folder, its
// options taken and its pages landed as user.
func importR7hLand(t *testing.T, wk *wiki.Wiki, user access.Asker, folder string) {
	t.Helper()
	if _, err := wk.Pages.ImportOptions(user, folder); err != nil {
		t.Fatalf("the folder %s refused: %v", folder, err)
	}
	plan := &mdimport.Plan{
		Pages: []mdimport.Page{{Slug: folder + "/garden", Text: "# Garden\n"}},
		Index: mdimport.Page{Slug: folder + "/index", Text: "# My Vault\n\n- [[" + folder + "/garden]]\n"},
	}
	var err error
	wk.Pages.WithPagesLocked(func(ph shared.PagesHeld) {
		_, err = wk.Pages.ImportOp(ph, user, folder, plan, os.DirFS(t.TempDir()), "My Vault", "")
	})
	if err != nil {
		t.Fatalf("the import into %s: %v", folder, err)
	}
}

// Where each space is a store, a typed folder with a climb ("." or "..") or one
// that slugs to nothing ("!!!") is refused, quoting what was typed: never
// the zip's folder instead, nor the name slugged without the climb
// (main/dev/notes).
func TestImportSpacedRefusesATypedClimb(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	wikitest.OnStores(t, wk, "main", "~/alice/home")
	alice := access.AsUser("alice")
	for _, typed := range []string{"ops/../dev/notes", "main/./notes", " .. /notes", "!!!", "-"} {
		for _, who := range []string{"", "private"} {
			typedImportFolderRefused(t, wk, alice, who, typed)
		}
	}
}

// typedImportFolderRefused: ImportFolder refuses the typed folder, quoting
// it (spaces trimmed), and names none.
func typedImportFolderRefused(t *testing.T, wk *wiki.Wiki, user access.Asker, who, typed string) {
	t.Helper()
	folder, err := wk.ImportFolder(user, who, typed, "x.zip")
	if want := strconv.Quote(strings.TrimSpace(typed)) + " can't be a page's or folder's name"; folder != "" || err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("%q typed, for %q: folder %q, %v; want none, refused saying %s", typed, who, folder, err, want)
	}
}

// typedImportFolder: wk.ImportFolder's folder, the test failed where it
// refuses the name.
func typedImportFolder(t *testing.T, wk *wiki.Wiki, user access.Asker, who, typed, zip string) string {
	t.Helper()
	folder, err := wk.ImportFolder(user, who, typed, zip)
	if err != nil {
		t.Fatalf("ImportFolder(%q, %q): %v", who, typed, err)
	}
	return folder
}
