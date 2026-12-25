package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
	"zonewiki/internal/wikiarchive"
)

// transferR6Wiki: a wiki with a page in main/ and one in dev/, on the
// stores main and dev (Data/main, Data/dev, each its repository), set
// up. Skipped without git, or on another store.
func transferR6Wiki(t *testing.T) *wiki.Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n", "dev/b": "# B\n"})
	transferR6Dev(t, wk)
	storetest.GitOn(t, wk.Store)
	return wk
}

// transferR6Dev: dev a made space of wk (its space's file), its stores
// read again by it: an export takes it as the start does (TakeFolder),
// main and dev its stores.
func transferR6Dev(t *testing.T, wk *wiki.Wiki) {
	t.Helper()
	transferSpacesWrite(t, wk.Store.Cfg.Data, map[string]string{people.SpaceFileName("dev"): "title = Dev\n"})
	storetest.StartStores(t, wk.Store, wk.Store.Settings())
}

// transferReposListed: keys on the list of the repositories Zonewiki
// made in the wiki's folder data.
func transferReposListed(t *testing.T, data string, keys ...string) {
	t.Helper()
	for _, k := range keys {
		if err := store.ListRepos(data, false, store.RepoMade{Key: k, How: store.RepoByFormat}); err != nil {
			t.Fatal(err)
		}
	}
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

// A wiki on the stores main and dev exports each store's repository at
// its folder, never the wiki's folder as "the" repository (it has none):
// the archive lists both and holds each one's history; a file not
// committed in dev is named from the wiki's folder.
func TestTransferR6ExportEachStoresRepository(t *testing.T) {
	wk := transferR6Wiki(t)
	data := wk.Store.Cfg.Data
	want := []exportRepo{{folder: "dev", dir: filepath.Join(data, "dev"), key: "dev"}, {folder: "main", dir: filepath.Join(data, "main"), key: "main"}} // as the stores are read, by key
	if got, err := exportRepos(wk); err != nil || !slices.Equal(got, want) {
		t.Errorf("exportRepos: %+v, want %+v", got, want)
	}
	transferSpacesWrite(t, data, map[string]string{".zone/config": "[user alice]\npassword = " + people.HashPassword("p") + "\n"}) // without users no space comes along
	found, top := transferR6Export(t, wk)
	if !slices.Equal(found.Repos, []string{"dev", "main"}) { // as the folder's scan lists them (TakeFolder)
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
	if got, err := notInGit(wk, nil, ""); err != nil || !slices.Equal(got.pending, []string{"dev/c.md"}) {
		t.Errorf("notInGit: %q", got)
	}
}

// A file not committed whose name git quotes without -z (a letter outside
// ASCII, a '"' in a deeper part) is named as it is on disk, never as git's
// quoted text ("\"q.md").
func TestTransferR6NotInGitNamesQuotedNamesAsTheyAre(t *testing.T) {
	wk := transferR6Wiki(t)
	dev := filepath.Join(wk.Store.Cfg.Data, "dev")
	if err := os.MkdirAll(filepath.Join(dev, "a"), 0o777); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"Kündigung.md", `a/"q.md`, " lead.md", "trail .md "} {
		if err := os.WriteFile(filepath.Join(dev, filepath.FromSlash(rel)), []byte("# X\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	held, err := notInGit(wk, nil, "")
	got := held.pending
	slices.Sort(got)
	if want := []string{"dev/ lead.md", "dev/Kündigung.md", `dev/a/"q.md`, "dev/trail .md "}; err != nil || !slices.Equal(got, want) {
		t.Errorf("notInGit: %q, %v, want %q", got, err, want)
	}
}

// A git status that fails (a repository git can't read) is said as such,
// never read as "nothing uncommitted": export warns it can't tell. So is an
// index of the export's own that can't be made (unmarkedIndex), without the
// folder it was to be in: the archive's list says it too.
func TestTransferR6NotInGitSaysAStatusThatFails(t *testing.T) {
	wk := transferR6Wiki(t)
	dev := filepath.Join(wk.Store.Cfg.Data, "dev")
	transferSpacesGit(t, dev, "update-index", "--assume-unchanged", "b.md")
	gone := filepath.Join(t.TempDir(), "gone")
	if held, err := notInGit(wk, nil, gone); err == nil || len(held.untold) != 1 || strings.Contains(held.untold[0], gone) {
		t.Errorf("notInGit without a folder for its index: %q, %v", held.untold, err)
	}
	head := filepath.Join(dev, ".git", "HEAD")
	if err := os.WriteFile(head, []byte("not a ref\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if held, err := notInGit(wk, nil, ""); err == nil {
		t.Errorf("notInGit on a repository git can't read: %q, no error", held)
	}
}

// A folder git can't open is only a warning of git's, its exit code 0: it
// is said, beside the files found elsewhere.
func TestTransferR6NotInGitSaysAFolderGitCantOpen(t *testing.T) {
	wk := transferR6Wiki(t)
	dev := filepath.Join(wk.Store.Cfg.Data, "dev")
	if err := os.Mkdir(filepath.Join(dev, "shut"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dev, "c.md"), []byte("# C\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	modetest.Unreadable(t, filepath.Join(dev, "shut"))
	held, err := notInGit(wk, nil, "")
	pending := held.pending
	if err == nil || !strings.Contains(err.Error(), "shut") || !slices.Equal(pending, []string{"dev/c.md"}) {
		t.Errorf("notInGit with a folder git can't open: %q, %v", pending, err)
	}
}

// Of a repository inside a space no commit takes a file, whether git
// ignores it, doesn't track it or holds it as a gitlink (then it is no
// change to git status): each is told, an uploads' or tasks' folder and one
// no page can lie in too, as a markdown file there would be.
func TestTransferR6NotInGitTellsARepositoryInside(t *testing.T) {
	wk := transferR6Wiki(t)
	dev := filepath.Join(wk.Store.Cfg.Data, "dev")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dev, "-c", "user.name=a", "-c", "user.email=a@example.com"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v %s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(dev, ".git", "info", "exclude"), []byte("/_assets/\n/_tasks/\n/.tool/\n/_old/\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"_assets", "_tasks", ".tool", "_old", "linked", "new"} {
		git("init", "-q", name)
	}
	git("-C", "linked", "commit", "-q", "--allow-empty", "-m", "x")
	git("add", "linked")
	git("commit", "-q", "-m", "A gitlink")
	held, err := notInGit(wk, nil, "")
	slices.Sort(held.repos)
	if want := []string{"dev/.tool/", "dev/_assets/", "dev/_old/", "dev/_tasks/", "dev/linked/", "dev/new/"}; err != nil || !slices.Equal(held.repos, want) || held.pending != nil || held.ignored != nil {
		t.Errorf("notInGit: %q, %v, want the repositories %q alone", held, err, want)
	}
}

// Names and git's warnings are said on one line, a long list cut with its
// number: a line break in a name begins no line of its own.
func TestTransferR6ShownNamesIsOneLine(t *testing.T) {
	if got, want := shownNames([]string{"a\nzonewiki export: b", "c", "d", "e", "f"}), `a\nzonewiki export: b, c, d and 2 more`; got != want {
		t.Errorf("shownNames: %q, want %q", got, want)
	}
}

// What git ignores is told apart from what isn't committed, where the wiki
// shows it: pages, uploads and task files, each by its name in an ignored
// folder too, a markdown file whose name the wiki refuses as a page's, and a
// repository inside the space; no editor's backup or temp file, nothing in a
// .git or .zone, and no file git tracks though a rule names it.
func TestTransferR6NotInGitTellsWhatGitIgnores(t *testing.T) {
	wk := transferR6Wiki(t)
	dev := filepath.Join(wk.Store.Cfg.Data, "dev")
	for rel, text := range map[string]string{
		".gitignore": "/b.md\n/secret/\n/vendored/\n*~\n.*.swp\n*.png\n/_tasks/\n/_assets/.note.md\n", // b.md: tracked
		"b.md":       "# B, changed\n", "new.md": "# New\n",
		"secret/diary.md": "# D\n", "secret/deep/ä.md": "# E\n", "secret/x.o": "x",
		"b.md~": "old", ".b.md.swp": "swp", "_assets/shot.png": "png", "_assets/.tmp.png": "png",
		"_tasks/tasks.json": "[]", "vendored/.git/HEAD": "ref: refs/heads/main\n", "vendored/.git/config": "",
		"secret/_draft.md": "# F\n", "secret/.hidden.md": "# G\n", `secret/a\b.md`: "# H\n", "secret/README.MD": "# I\n", "secret/_old/p.md": "# K\n",
		"secret/.zone/state.md": "x", "_assets/.note.md": "# J\n",
		"vendored/.git/objects/x": "", "vendored/.git/refs/x": "", "vendored/p.md": "# P\n",
	} {
		p := filepath.Join(dev, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	held, err := notInGit(wk, nil, "")
	pending, ignored := held.pending, held.ignored
	slices.Sort(pending)
	slices.Sort(ignored)
	if want := []string{"dev/.gitignore", "dev/b.md", "dev/new.md"}; err != nil || !slices.Equal(pending, want) {
		t.Errorf("not committed: %q, %v, want %q", pending, err, want)
	}
	if want := []string{"dev/_assets/.note.md", "dev/_assets/shot.png", "dev/_tasks/tasks.json", "dev/secret/.hidden.md", "dev/secret/README.MD",
		"dev/secret/_draft.md", "dev/secret/_old/p.md", `dev/secret/a\b.md`, "dev/secret/deep/ä.md", "dev/secret/diary.md"}; !slices.Equal(ignored, want) {
		t.Errorf("ignored: %q, want %q", ignored, want)
	}
	if want := []string{"dev/vendored/"}; !slices.Equal(held.repos, want) {
		t.Errorf("repositories: %q, want %q", held.repos, want)
	}
}

// A store without its repository (listed, its folder without .git: one
// the folder's scan can't open) refuses the export, though the other
// store has one: never a backup without it.
func TestTransferR6AStoreWithoutItsRepositoryRefusesTheExport(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n", "dev/b": "# B\n"})
	transferR6Dev(t, wk)
	data := wk.Store.Cfg.Data
	transferReposListed(t, data, "dev")
	if out, err := exec.Command("git", "init", "-q", filepath.Join(data, "main")).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	r, _ := exportOptions([]string{"--output", filepath.Join(t.TempDir(), "w.tar.gz")}, os.Stdout, os.Stderr)
	err := r.openWiki(wk, func(k string) string { return map[string]string{"ZONE_DATA": data}[k] })
	if err == nil || !strings.Contains(err.Error(), `the store "dev" has no repository in its folder `+filepath.Join(data, "dev")) {
		t.Errorf("an export with dev's repository missing: %v; want dev named as without its repository", err)
	}
}

// A wiki with a space whose folder is gone, though Zonewiki made its
// repository, isn't exported: the archive would leave the space out.
func TestExportRefusesALostStore(t *testing.T) {
	wk := transferR6Wiki(t)
	data := wk.Store.Cfg.Data
	transferReposListed(t, data, "main", "dev")
	if err := os.Rename(filepath.Join(data, "dev"), filepath.Join(t.TempDir(), "dev")); err != nil {
		t.Fatal(err)
	}
	r, _ := exportOptions([]string{"--output", filepath.Join(t.TempDir(), "w.tar.gz")}, os.Stdout, os.Stderr)
	err := exportWiki(wk, r, func(k string) string { return map[string]string{"ZONE_DATA": data}[k] })
	if err == nil || !strings.Contains(err.Error(), "dev") {
		t.Errorf("exported without dev: %v", err)
	}
}
