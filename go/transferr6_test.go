package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
	"zonewiki/internal/wikiarchive"
)

// transferR6Wiki: a wiki with a page in main/ and one in dev/, on one
// store or, split, on the stores main and dev (Data/main, Data/dev, each
// its repository), set up. Skipped without git, or on another store.
func transferR6Wiki(t *testing.T, split bool) *wiki.Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n", "dev/b": "# B\n"})
	if split {
		wikitest.OnSpaceStores(t, wk, "main", "dev")
	} else {
		wikitest.OnDiskOnly(t, "git repositories")
	}
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	return wk
}

// transferR6Export: wk exported to a new file through the command's
// steps (ZONE_DATA its folder), the archive read back into a folder.
func transferR6Export(t *testing.T, wk *wiki.Wiki) (wikiarchive.Found, string) {
	t.Helper()
	data := wk.Store.Cfg.Data
	out := filepath.Join(t.TempDir(), "w.tar.gz")
	r, code := exportOptions([]string{"--output", out}, os.Stdout, os.Stderr)
	if r == nil {
		t.Fatalf("export options: %d", code)
	}
	if err := exportWiki(wk, r, func(k string) string { return map[string]string{"ZONE_DATA": data}[k] }); err != nil {
		t.Fatalf("export: %v", err)
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	dir := t.TempDir()
	found, err := wikiarchive.Read(f, dir, 1<<30)
	if err != nil {
		t.Fatalf("the archive read back: %v", err)
	}
	return found, filepath.Join(dir, wikiarchive.Top)
}

// A wiki kept whole exports its one repository at the top, as before:
// the folder's repository, a file not committed named as git names it.
func TestTransferR6OneStoreExportsTheTopRepository(t *testing.T) {
	wk := transferR6Wiki(t, false)
	if got, err := exportRepos(wk); err != nil || !slices.Equal(got, []exportRepo{{folder: "", dir: wk.Store.Cfg.Data, key: ""}}) {
		t.Errorf("exportRepos: %+v", got)
	}
	found, top := transferR6Export(t, wk)
	if !slices.Equal(found.Repos, []string{""}) {
		t.Errorf("the archive's repositories: %q", found.Repos)
	}
	if _, err := os.Stat(filepath.Join(top, ".git", "HEAD")); err != nil {
		t.Errorf("the top's history not in the archive: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, "dev", "c.md"), []byte("# C\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if got, err := notInGit(wk); err != nil || !slices.Equal(got, []string{"dev/c.md"}) {
		t.Errorf("notInGit: %q", got)
	}
}

// A wiki on the stores main and dev exports each store's repository at
// its folder, never the wiki's folder as "the" repository (it has none):
// the archive lists both and holds each one's history; a file not
// committed in dev is named from the wiki's folder.
func TestTransferR6SpaceStoresExportEachStoresRepository(t *testing.T) {
	wk := transferR6Wiki(t, true)
	data := wk.Store.Cfg.Data
	want := []exportRepo{{folder: "main", dir: filepath.Join(data, "main"), key: "main"}, {folder: "dev", dir: filepath.Join(data, "dev"), key: "dev"}}
	if got, err := exportRepos(wk); err != nil || !slices.Equal(got, want) {
		t.Errorf("exportRepos: %+v, want %+v", got, want)
	}
	found, top := transferR6Export(t, wk)
	if !slices.Equal(found.Repos, []string{"main", "dev"}) {
		t.Errorf("the archive's repositories: %q", found.Repos)
	}
	for _, rel := range []string{"main/.git/HEAD", "dev/.git/HEAD"} {
		if _, err := os.Stat(filepath.Join(top, filepath.FromSlash(rel))); err != nil {
			t.Errorf("%s not in the archive: %v", rel, err)
		}
	}
	if err := os.WriteFile(filepath.Join(data, "dev", "c.md"), []byte("# C\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if got, err := notInGit(wk); err != nil || !slices.Equal(got, []string{"dev/c.md"}) {
		t.Errorf("notInGit: %q", got)
	}
}

// A store without its repository (store.NoRepository: none made, none
// set up in the command's process) refuses the export as a wiki without
// history, though the other store has one.
func TestTransferR6AStoreWithoutItsRepositoryRefusesTheExport(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n", "dev/b": "# B\n"})
	wikitest.OnSpaceStores(t, wk, "main", "dev")
	data := wk.Store.Cfg.Data
	if out, err := exec.Command("git", "init", "-q", filepath.Join(data, "main")).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	r, _ := exportOptions([]string{"--output", filepath.Join(t.TempDir(), "w.tar.gz")}, os.Stdout, os.Stderr)
	err := r.openWiki(wk, func(k string) string { return map[string]string{"ZONE_DATA": data}[k] })
	if err == nil || !strings.Contains(err.Error(), filepath.Join(data, "dev")+" keeps no history") {
		t.Errorf("an export with dev's repository missing: %v; want dev named as keeping no history", err)
	}
}
