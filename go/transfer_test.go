package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/people"
	"zonewiki/internal/spaces"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// importFolder: a wiki whose folder holds the given files and folders (a
// name ending in / is a folder), for an import's steps that look at it.
func importFolder(t *testing.T, names ...string) *wiki.Wiki {
	t.Helper()
	wk := wiki.NewWiki()
	wk.Store.Cfg = &store.Config{Data: t.TempDir()}
	for _, name := range names {
		p := filepath.Join(wk.Store.Cfg.Data, name)
		var err error
		if name[len(name)-1] == '/' {
			err = os.MkdirAll(p, 0o777)
		} else {
			err = os.WriteFile(p, []byte("x"), 0o666)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	return wk
}

func folderNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// An import keeps the editor a user chose when it is one and drops
// another value; a file holding only a choice is still written.
func TestImportedWatchKeepsTheEditorChosen(t *testing.T) {
	t.Parallel()
	if got := importedWatch([]byte(`{"watch": {}, "editor": "visual"}`)); !strings.Contains(got, `"editor": "visual"`) {
		t.Errorf("visual: %q", got)
	}
	if got := importedWatch([]byte(`{"watch": {"a": 1}, "editor": "<b>"}`)); got == "" || strings.Contains(got, "editor") {
		t.Errorf("not an editor: %q", got)
	}
}

// An import goes into an empty folder only: one that holds anything is
// refused as it is, without a stage made in it.
func TestImportRefusesAFolderThatIsNotEmpty(t *testing.T) {
	wk := importFolder(t, "a.md", "b.md", "c.md", "_assets/")
	var said bytes.Buffer
	r := &importRun{stderr: &said}
	err := r.makeStage(wk)
	want := wk.Store.Cfg.Data + " isn't empty (it holds _assets, a.md, b.md and 1 more). An import makes a whole wiki and never adds to one: " +
		"empty the folder, or set ZONE_DATA to a new one."
	if err == nil || err.Error() != want {
		t.Fatalf("makeStage: %v, want %q", err, want)
	}
	if got := folderNames(t, wk.Store.Cfg.Data); !slices.Equal(got, []string{"_assets", "a.md", "b.md", "c.md"}) {
		t.Errorf("the folder holds %v after the refusal", got)
	}
	if said.Len() > 0 {
		t.Errorf("said %q", said.String())
	}
}

// A folder an import didn't finish in is emptied, what the import left
// beside its stage too, and a new stage made.
func TestImportStartsOverInAnUnfinishedOne(t *testing.T) {
	wk := importFolder(t, store.ImportDirName+"/archive/", "main/", "main/page.md", "main/.git/")
	var said bytes.Buffer
	r := &importRun{stderr: &said}
	if err := r.makeStage(wk); err != nil {
		t.Fatal(err)
	}
	if want := "zonewiki import: an import didn't finish in " + wk.Store.Cfg.Data + ": starting over.\n"; said.String() != want {
		t.Errorf("said %q, want %q", said.String(), want)
	}
	if got := folderNames(t, wk.Store.Cfg.Data); !slices.Equal(got, []string{store.ImportDirName}) {
		t.Errorf("the folder holds %v, want only the stage", got)
	}
	if got := folderNames(t, r.stage); len(got) > 0 {
		t.Errorf("the new stage holds %v", got)
	}
}

// A failure before the wiki is moved into place leaves the folder empty;
// one while it is moved keeps the stage, which marks what is there as
// unfinished.
func TestImportGivesUpByWhetherMovingHasBegun(t *testing.T) {
	for _, moving := range []bool{false, true} {
		wk := importFolder(t)
		r := &importRun{stderr: &bytes.Buffer{}}
		if err := r.makeStage(wk); err != nil {
			t.Fatal(err)
		}
		r.moving = moving
		r.giveUp()
		if _, err := os.Stat(r.stage); (err == nil) != moving {
			t.Errorf("moving %v: the stage is there: %v", moving, err == nil)
		}
	}
}

// What an import says it brought counts the pages the wiki then has
// (IterPages): none in Zonewiki's own folders, nor behind a "~" that hides
// one's name (spaces/~/_x/, spaces/~/.x/, notes/~x/), nor where a user's folder was before spaces/~/ (spaces/~f/).
func TestAnImportCountsThePagesTheWikiHas(t *testing.T) {
	dir := t.TempDir()
	for _, rel := range []string{"a.md", "spaces/~/alice/b.md", "spaces/dev/c.md", "_assets/x.md", ".zone/y.md",
		"spaces/~/_x/d.md", "spaces/~/.x/e.md", "spaces/~f/f.md", "notes/~x/g.md"} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("# P\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if n := countPages(dir, false); n != 3 {
		t.Errorf("%d pages", n)
	}
	// A wiki per space: its users folder at the top, main and a space
	// beside it.
	dir = t.TempDir()
	transferSpacesWrite(t, dir, map[string]string{"main/a.md": "", "dev/b.md": "", "~/alice/home/c.md": "", "~/alice/_x/d.md": "",
		"main/_assets/x.md": "", "main/.zone/y.md": "", "~/.x/e.md": ""})
	if n := countPages(dir, true); n != 3 {
		t.Errorf("per space: %d pages, want 3", n)
	}
}

// An import writes the spaces' files, the private spaces' and their log
// durably: each synced before its rename, its folder after.
func TestAnImportWritesTheSpacesFilesDurably(t *testing.T) {
	var synced []string
	was := atomicfile.SyncFile
	atomicfile.SyncFile = func(f *os.File) error { synced = append(synced, f.Name()); return nil }
	defer func() { atomicfile.SyncFile = was }()
	dir := t.TempDir()
	f := spaceFiles{files: map[string]string{"dev": "members = alice:owns\n"}, private: map[string]string{"~alice/diary": "members = alice:owns\n"},
		log: "{}\n"}
	if err := f.write(dir); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(dir, people.StateDirName)
	for _, p := range []string{filepath.Join(state, spaces.SpaceFilesFolder, "dev"), filepath.Join(state, spaces.SpaceFilesFolder, "~alice", "diary"), filepath.Join(state, spaces.SpacesLogFile)} {
		d, base := filepath.Split(p)
		i := slices.IndexFunc(synced, func(s string) bool { return strings.HasPrefix(s, d+"."+base+".tmp-") })
		if i < 0 || !slices.Contains(synced[i+1:], filepath.Clean(d)) {
			t.Errorf("%s not written durably: synced %q", p, synced)
		}
	}
}

// An import without users says what its start will ask: for a named wiki
// (format 2) a user (zonewiki user add NAME), as the start's refusal does;
// for an older one, the users again with Zonewiki 0.8.
func TestAnImportWithoutUsersSaysHowToAddThem(t *testing.T) {
	wk := importFolder(t)
	for _, c := range []struct {
		format int
		want   string
	}{{store.WikiFormat, "zonewiki user add NAME"}, {1, "Zonewiki 0.8"}} {
		var out bytes.Buffer
		(&importRun{stdout: &out, format: c.format}).report(wk)
		if !strings.Contains(out.String(), c.want) || c.format == store.WikiFormat && strings.Contains(out.String(), "0.8") {
			t.Errorf("format %d: %s", c.format, out.String())
		}
	}
}

// An import carries the clone setting, as it does mcp-oauth: it is the
// wiki's, not the host's.
func TestImportedSettingsKeepTheCloneSetting(t *testing.T) {
	t.Parallel()
	out, _, left, err := importedSettings("clone = yes\noauth-log = yes\n", false)
	if err != nil || !strings.Contains(out, "clone = yes") || slices.Contains(left, "clone") || !slices.Contains(left, "oauth-log") {
		t.Errorf("clone: %q %v %v", out, left, err)
	}
}
