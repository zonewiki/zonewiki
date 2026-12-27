package wiki

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// storeFolderWiki: wk with its folder pointed at a new empty one, holding
// files (name → text; a name ending in / a folder), for the start's
// folder checks (folderError).
func storeFolderWiki(t *testing.T, wk *Wiki, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		p := filepath.Join(dir, name)
		var err error
		if strings.HasSuffix(name, "/") {
			err = os.MkdirAll(p, 0o777)
		} else if err = os.MkdirAll(filepath.Dir(p), 0o777); err == nil {
			err = os.WriteFile(p, []byte(text), 0o666)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	c := *wk.Store.Cfg
	c.Data = dir
	wk.Store.Cfg = &c
	return dir
}

// Zonewiki's own build (the git store) doesn't start on a folder that
// holds the SQLite store's database, its -wal or its -shm: it would serve
// an empty wiki and commit the database to git. A git wiki's folder
// starts.
func TestTheGitBuildRefusesASQLiteFolder(t *testing.T) {
	wk := testWiki(t, nil)
	for _, name := range store.DBFiles() {
		storeFolderWiki(t, wk, map[string]string{name: "x", store.FormatFileName: "4\n", "main/": ""})
		if err := wk.folderError(); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("a folder holding %s: %v", name, err)
		}
	}
	storeFolderWiki(t, wk, map[string]string{"main/index.md": "# Home\n", store.FormatFileName: "4\n"})
	if err := wk.folderError(); err != nil {
		t.Errorf("a git wiki's folder refused: %v", err)
	}
}

// A build that opens another store (the SQLite build, storetest.OpenerInUse()) doesn't
// start on a git wiki's folder: pages, .git or uploads on disk; a folder
// holding only .zone, .zone-format, the database's files and an empty
// _assets starts, its database not taken for a new wiki's files.
func TestTheSQLiteBuildRefusesAGitFolder(t *testing.T) {
	wk := testWiki(t, nil)
	t.Cleanup(func() { storetest.UseStore(nil) })
	storetest.UseStore(&store.Opener{Caps: storage.Caps{History: true}})
	if !storetest.KeptWhole() {
		t.Fatal("UseStore set no opener")
	}
	c := *wk.Store.Cfg
	c.Caps = storetest.OpenerInUse().Caps
	wk.Store.Cfg = &c
	for _, files := range []map[string]string{
		{"main/index.md": "# Home\n"},
		{".git/": ""},
		{"_assets/a.png": "png"},
		{"main/notes/": ""},
	} {
		files[store.FormatFileName] = "4\n"
		storeFolderWiki(t, wk, files)
		if err := os.MkdirAll(filepath.Join(wk.Store.Cfg.Data, "_assets"), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := wk.folderError(); err == nil || !strings.Contains(err.Error(), "the SQLite store doesn't open") {
			t.Errorf("a folder holding %v: %v", files, err)
		}
	}
	storeFolderWiki(t, wk, map[string]string{"_assets/": "", store.FormatFileName: "4\n",
		store.DBName: "db", store.DBName + "-wal": "wal", store.DBName + "-shm": "shm"})
	if err := wk.folderError(); err != nil {
		t.Errorf("a SQLite wiki's folder refused: %v", err)
	}
	storeFolderWiki(t, wk, map[string]string{store.DBName: "db"})
	if err := wk.folderError(); err != nil {
		t.Errorf("a new SQLite wiki's folder (its database made) refused as holding files: %v", err)
	}
}

// A start refuses a wiki whose change of format was cut off, its format
// file or its journal lost too: the journal there, or the stage and no
// journal; asked first of
// the folder (folderError), before the start writes anything there (the
// uploads' folder, which a switch past its root renames moved into the
// archive) or its git checks speak of the .git moved away
// (store.FormatRefusalIn). Even the temp file of a write of the format
// file cut off stays, which a start that goes on takes away.
func TestStartRefusesAnUnfinishedFormat(t *testing.T) {
	wk := testWiki(t, nil)
	moved := map[string]string{".zone/archive/before-format-4/git/": "", ".zone/archive/before-format-4/tree/index.md": "# Home\n", ".zone/format-stage/new/": "", ".zone/.format.tmp-1": ""}
	for _, c := range []struct{ name, format, journal string }{
		{"switch", "4\n", `{"step":"switch"}`},
		{"tombstone lost, switch", "3\n", `{"step":"switch"}`},
		{"tombstone lost, done", "3\n", `{"step":"done"}`},
		{"journal lost", "4\n", ""},
	} {
		files := map[string]string{store.FormatFileName: c.format}
		if c.format != "4\n" { // the tombstone lost: the old root file says the old format
			files = map[string]string{store.OldFormatFileName: c.format}
		}
		for k, v := range moved {
			files[k] = v
		}
		if c.journal != "" {
			files[".zone/format-journal.json"] = c.journal
		}
		dir := storeFolderWiki(t, wk, files)
		if err := wk.folderError(); err == nil || !strings.Contains(err.Error(), "start 0.10.0 on it first") {
			t.Errorf("%s: %v", c.name, err)
		}
		if _, err := os.Lstat(filepath.Join(dir, ".zone", ".format.tmp-1")); err != nil {
			t.Errorf("%s: a refused folder's temp file: %v", c.name, err)
		}
	}
}

// A formatted folder whose tombstone was lost without a journal (no
// .zone-format, or one below 4, beside the archive the switch left) isn't
// started: the start would make the root a repository over the spaces'
// own. It says to write 4 into .zone-format. An archive that can't be
// looked for refuses too.
func TestStartRefusesATombstoneLostBesideTheArchive(t *testing.T) {
	wk := testWiki(t, nil)
	spaces := map[string]string{".zone/archive/before-format-4/git/": "", "dev/.git/": "", "dev/a.md": "# A\n"}
	for _, format := range []string{"", "3\n"} {
		files := maps.Clone(spaces)
		if format != "" {
			files[store.OldFormatFileName] = format
		}
		storeFolderWiki(t, wk, files)
		if err := wk.folderError(); err == nil || !strings.Contains(err.Error(), "write 4 into "+store.FormatFileName) {
			t.Errorf("format %q: %v", format, err)
		}
	}
	dir := storeFolderWiki(t, wk, map[string]string{".zone/": ""})
	if err := os.Symlink("archive", filepath.Join(dir, ".zone", "archive")); err != nil { // a loop: unreadable for root too
		t.Fatal(err)
	}
	if err := wk.folderError(); err == nil || !strings.Contains(err.Error(), "can't be looked for") {
		t.Errorf("archive unreadable: %v", err)
	}
	storeFolderWiki(t, wk, map[string]string{store.FormatFileName: "4\n", "main/a.md": "# A\n"})
	if err := wk.folderError(); err != nil {
		t.Errorf("no archive: %v", err)
	}
}

// A newer Zonewiki's folder cut off in its own switch (.zone/format a
// file, its journal past the stage) is refused at the start in the newer
// layout's words, not as this release's switch to finish.
func TestStartWordsANewerSwitchCutOffAsNewer(t *testing.T) {
	wk := testWiki(t, nil)
	storeFolderWiki(t, wk, map[string]string{".zone/format": "5\n", ".zone/format-journal.json": `{"step":"switch"}`, "main/.git/": ""})
	if err := wk.folderError(); err == nil || !strings.Contains(err.Error(), "which a newer Zonewiki wrote") || strings.Contains(err.Error(), "0.9") {
		t.Errorf("%v", err)
	}
}
