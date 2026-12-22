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
		} else if err = os.MkdirAll(filepath.Dir(p), 0o777); err == nil {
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

// A folder an import was cut off in while it moved the wiki into place
// (its .zone and main/ moved, dev/ not yet) is emptied, what its list says
// it left beside its stage too, and a new stage made.
func TestImportStartsOverInAnUnfinishedOne(t *testing.T) {
	wk := importFolder(t, store.ImportDirName+"/wiki/.zone/", store.ImportDirName+"/wiki/dev/", ".zone/"+store.ImportedName, "main/", "main/page.md", "main/.git/")
	transferSpacesWrite(t, wk.Store.Cfg.Data, map[string]string{store.ImportDirName + "/" + moveListName: `[".zone/imported", "dev", "main"]`})
	var said bytes.Buffer
	r := &importRun{stderr: &said}
	if err := r.makeStage(wk); err != nil {
		t.Fatal(err)
	}
	if want := "zonewiki import: an import didn't finish in " + wk.Store.Cfg.Data + ": starting over.\n"; said.String() != want {
		t.Errorf("said %q, want %q", said.String(), want)
	}
	if got := folderNames(t, wk.Store.Cfg.Data); !slices.Equal(got, []string{".zone", store.ImportDirName}) || len(folderNames(t, filepath.Join(wk.Store.Cfg.Data, ".zone"))) > 0 {
		t.Errorf("the folder holds %v, want only the stage and an empty .zone", got)
	}
	if got := folderNames(t, r.stage); len(got) > 0 {
		t.Errorf("the new stage holds %v", got)
	}
}

// An import starts over only what an import left: what somebody wrote
// beside a stage from before anything was moved, or at a name the cut-off
// move hadn't got to, or a wiki of theirs, is refused and stays, the stage
// too, on which no Zonewiki starts. A lock's file alone is no one's.
func TestImportStartingOverKeepsWhatSomebodyWrote(t *testing.T) {
	const stage = store.ImportDirName
	for name, tc := range map[string]struct {
		holds []string
		says  string
	}{
		"killed while unpacking":        {[]string{stage + "/archive/", "precious/", "precious/notes.md"}, "(it holds precious)"},
		"killed before the move":        {[]string{stage + "/wiki/.zone/", stage + "/wiki/.zone/config", "precious/notes.md"}, "(it holds precious)"},
		"a wiki copied in":              {[]string{stage + "/archive/", ".zone/" + store.ImportedName, "main/page.md"}, "(it holds .zone/imported, main)"},
		"killed while .zone was moved":  {[]string{stage + "/wiki/.zone/", stage + "/wiki/.zone/imported", ".zone/config"}, "(it holds .zone/config)"},
		"a name not on the list":        {[]string{stage + "/wiki/dev/", ".zone/imported", "main/page.md", "notes.md"}, "(it holds notes.md)"},
		"a folder the move had to make": {[]string{stage + "/wiki/.zone/", stage + "/wiki/dev/", ".zone/imported", "main/page.md", "dev/notes.md"}, "(it holds dev)"},
	} {
		t.Run(name, func(t *testing.T) {
			wk := importFolder(t, tc.holds...)
			if strings.Contains(name, "move had to") || strings.Contains(name, "the list") {
				transferSpacesWrite(t, wk.Store.Cfg.Data, map[string]string{stage + "/" + moveListName: `[".zone/imported", "dev", "main"]`})
			}
			r := &importRun{stderr: &bytes.Buffer{}}
			if err := r.makeStage(wk); err == nil || !strings.Contains(err.Error(), " isn't empty "+tc.says) {
				t.Errorf("makeStage: %v, want refused, saying %q", err, tc.says)
			}
			for _, rel := range tc.holds {
				if _, err := os.Stat(filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))); err != nil {
					t.Errorf("gone: %v", err)
				}
			}
		})
	}
	for _, holds := range [][]string{{".zone/config.lock"}, {".zone/config.lock", stage + "/archive/"}} {
		if err := (&importRun{stderr: &bytes.Buffer{}}).makeStage(importFolder(t, holds...)); err != nil {
			t.Errorf("%q: %v", holds, err)
		}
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

// An import says what comes next for the wiki's format, and only what
// works there: in format 4 a start, and without users a user first
// (zonewiki user add NAME); in format 3 zonewiki format, and without users
// the settings file back, as user add refuses such a wiki; an older one,
// with users or not, isn't opened by this release at all.
func TestAnImportSaysWhatComesNextForItsFormat(t *testing.T) {
	wk := importFolder(t)
	old := []string{"there is no upgrade", "runs on with Zonewiki 0.8"}
	notOld := []string{"Start Zonewiki on it now", "zonewiki user add", "zonewiki format", "signs in again"}
	for _, c := range []struct {
		format     int
		users      []string
		want, lack []string
	}{
		{store.WikiFormat, nil, []string{"zonewiki user add NAME", "Start Zonewiki on it now."}, []string{"0.8", "zonewiki format"}},
		{store.WikiFormat, []string{"alice"}, []string{"Start Zonewiki on it now."}, []string{"0.8", "user add", "zonewiki format"}},
		{store.TabsFormat, nil, []string{"restore its settings file", "run zonewiki format on it"}, []string{"0.8", "user add", "Start Zonewiki on it now"}},
		{store.TabsFormat, []string{"alice"}, []string{"signs in again", "run zonewiki format on it"}, []string{"0.8", "restore", "Start Zonewiki on it now"}},
		{2, []string{"alice"}, old, notOld},
		{2, nil, old, notOld},
		{1, nil, old, notOld},
		{0, nil, old, notOld},
	} {
		var out bytes.Buffer
		(&importRun{stdout: &out, format: c.format, users: c.users}).report(wk)
		for _, want := range c.want {
			if !strings.Contains(out.String(), want) {
				t.Errorf("format %d, users %v: no %q: %s", c.format, c.users, want, out.String())
			}
		}
		for _, lack := range c.lack {
			if strings.Contains(out.String(), lack) {
				t.Errorf("format %d, users %v: says %q: %s", c.format, c.users, lack, out.String())
			}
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
