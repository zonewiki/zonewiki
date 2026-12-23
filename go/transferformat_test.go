package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/wikiarchive"
)

// transferFormatClones: a folder holding a clone of each of folders of
// the wiki in data, at its folder, its settings file and dev's space
// file, and then files (rel: text) written over it: the tree an export
// writes an archive of.
func transferFormatClones(t *testing.T, data string, folders []string, files map[string]string) string {
	t.Helper()
	tree := t.TempDir()
	for _, folder := range folders {
		transferSpacesGit(t, tree, "clone", "-q", "--no-local", filepath.Join(data, filepath.FromSlash(folder)),
			filepath.Join(tree, filepath.FromSlash(folder)))
	}
	for _, rel := range []string{".zone/config", people.SpaceFileName("dev")} {
		if b, err := os.ReadFile(filepath.Join(data, filepath.FromSlash(rel))); err == nil {
			transferSpacesWrite(t, tree, map[string]string{rel: string(b)})
		}
	}
	transferSpacesWrite(t, tree, files)
	return tree
}

// transferFormatWhole: a folder of a wiki kept whole, one repository at
// its top whose format file says format (none for 0), with a page.
func transferFormatWhole(t *testing.T, format int) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{"home.md": "# Home\n"}
	if format > 0 {
		files[store.OldFormatFileName] = strconv.Itoa(format) + "\n"
	}
	transferSpacesWrite(t, dir, files)
	transferSpacesGit(t, dir, "init", "-q", "-b", "main")
	transferSpacesGit(t, dir, "add", "-A")
	transferSpacesGit(t, dir, "commit", "-q", "-m", "first")
	return dir
}

// transferFormatArchive: the archive of tree's repositories (folders)
// written as an export does, saying the wiki's format, as a new file,
// its path; with list not "", its list of repositories replaced by list
// (an older archive's, or a hand-made one).
func transferFormatArchive(t *testing.T, tree string, folders []string, format int, list string) string {
	t.Helper()
	var buf bytes.Buffer
	if err := wikiarchive.Write(&buf, tree, folders, format, false); err != nil {
		t.Fatal(err)
	}
	b := buf.Bytes()
	if list != "" {
		b = transferFormatRelist(t, b, list)
	}
	file := filepath.Join(t.TempDir(), "w.tar.gz")
	if err := os.WriteFile(file, b, 0o666); err != nil {
		t.Fatal(err)
	}
	return file
}

// transferFormatRelist: the archive b with its list of repositories'
// text replaced by list.
func transferFormatRelist(t *testing.T, b []byte, list string) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(zr)
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	tw := tar.NewWriter(zw)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		if h.Name == wikiarchive.Top+"/.zone/"+wikiarchive.ListName {
			body, h.Size = []byte(list), int64(len(list))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// transferFormatRefusedEarly: the import of file into a new folder is
// refused with want, before anything is fetched (the archive's last
// repository has a branch without a commit, which a fetch would refuse
// with other words), and leaves the folder empty.
func transferFormatRefusedEarly(t *testing.T, name, file, want string) {
	t.Helper()
	to := filepath.Join(t.TempDir(), "w")
	err := transferSpacesImport(t, file, to)
	if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "no commit") {
		t.Errorf("%s: %v, want %q before any fetch", name, err, want)
	}
	if names := folderNames(t, to); len(names) != 0 {
		t.Errorf("%s: the refused import left %q", name, names)
	}
}

// An archive whose list says the wiki's files are in a format above the
// one this Zonewiki knows for how the archive keeps them (a newer
// Zonewiki wrote it), or in a per-space archive any format but the one
// of a repository per space, is refused before anything is fetched.
func TestImportRefusesNewerFormatArchive(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	folders := []string{"main", "dev", "~/alice/home"}
	tree := transferFormatClones(t, data, folders, map[string]string{"~/alice/home/.git/HEAD": "ref: refs/heads/gone\n"})
	whole := transferFormatWhole(t, store.WikiFormat)
	transferSpacesWrite(t, whole, map[string]string{".git/HEAD": "ref: refs/heads/gone\n"})
	newer := strconv.Itoa(store.ReposFormat+1) + " (its list of repositories), which a newer Zonewiki wrote"
	transferFormatRefusedEarly(t, "per space, newer", transferFormatArchive(t, tree, folders, store.ReposFormat+1, ""), newer)
	transferFormatRefusedEarly(t, "per space, format 3", transferFormatArchive(t, tree, folders, 3, ""), "which only format 4 does")
	transferFormatRefusedEarly(t, "whole, newer", transferFormatArchive(t, whole, []string{""}, store.WikiFormat+1, ""),
		strconv.Itoa(store.WikiFormat+1)+" (its list of repositories), which a newer Zonewiki wrote")
}

// An old archive (its list says no format) of a wiki kept whole whose
// format file (.zone-format) can't be read, or says a format a wiki kept
// whole never has (4 and up, newer ones too), is refused saying "its
// format file", not .zone/format, which a whole wiki doesn't have.
func TestImportNamesAWholeWikisFormatFile(t *testing.T) {
	for _, says := range []string{"four", strconv.Itoa(store.ReposFormat), strconv.Itoa(store.WikiFormat + 1)} {
		whole := transferFormatWhole(t, 0)
		transferSpacesWrite(t, whole, map[string]string{store.OldFormatFileName: says + "\n"})
		transferSpacesGit(t, whole, "add", "-A")
		transferSpacesGit(t, whole, "commit", "-q", "-m", "format")
		file := transferFormatArchive(t, whole, []string{""}, 3, `{"format":2,"repos":[{"folder":""}]}`)
		err := transferSpacesImport(t, file, filepath.Join(t.TempDir(), "w"))
		if err == nil || !strings.Contains(err.Error(), "the archive's format file can't be read") {
			t.Errorf("a .zone-format saying %s: %v", says, err)
		}
	}
}

// An archive of a wiki kept whole whose list says another format than
// its own format file is refused: which one is right can't be told.
func TestImportRefusesFormatOtherThanItsFile(t *testing.T) {
	file := transferFormatArchive(t, transferFormatWhole(t, 3), []string{""}, 2, "")
	to := filepath.Join(t.TempDir(), "w")
	if err := transferSpacesImport(t, file, to); err == nil || !strings.Contains(err.Error(), "says the wiki's files are in format 2, and its format file says 3") {
		t.Errorf("an archive saying 2 of a wiki whose file says 3: %v", err)
	}
	if names := folderNames(t, to); len(names) != 0 {
		t.Errorf("the refused import left %q", names)
	}
}

// An archive of a wiki of Zonewiki 0.8 or older (format 1, 2 or no format
// file) is refused, whether its list says the format or, as 0.8's own
// archives, doesn't: no upgrade, 0.8 runs it and imports it. One whose
// format can't be read, or is said otherwise by its list, is refused for
// that, never taken for one without a format file or for format 4. The
// folder is left empty, and the next import into it goes ahead.
func TestImportRefusesAnArchiveOf08(t *testing.T) {
	const old, whole = `{"format":2,"repos":[{"folder":""}]}`, `{"format":3,"wiki_format":%d,"repos":[{"folder":""}]}`
	const runsOn, cantRead = "there is no upgrade: it runs on with Zonewiki 0.8, whose own zonewiki import takes the archive", "the archive's format file can't be read"
	saying := func(text string) string { return imp9WholeSaying(t, text) }
	link := transferFormatWhole(t, 0)
	if err := os.Symlink("home.md", filepath.Join(link, store.OldFormatFileName)); err != nil {
		t.Fatal(err)
	}
	folder := transferFormatWhole(t, 0)
	transferSpacesWrite(t, folder, map[string]string{store.OldFormatFileName + "/x.md": "2\n"})
	for _, dir := range []string{link, folder} {
		transferSpacesGit(t, dir, "add", "-A")
		transferSpacesGit(t, dir, "commit", "-q", "-m", "format")
	}
	if err := os.Remove(filepath.Join(link, store.OldFormatFileName)); err != nil { // the history alone holds it: an archive holds no link
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ tree, list, want string }{
		"1":                       {saying("1\n"), old, "in format 1 (.zone-format), from Zonewiki 0.8 or older"},
		"2":                       {saying("2\n"), old, "in format 2 (.zone-format), from Zonewiki 0.8 or older"},
		"none":                    {transferFormatWhole(t, 0), old, "has no format file, as one of Zonewiki 0.8 or older"},
		"1, its list saying it":   {saying("1\n"), fmt.Sprintf(whole, 1), "in format 1 (.zone-format), from Zonewiki 0.8 or older"},
		"2, its list saying it":   {saying("2\n"), fmt.Sprintf(whole, 2), "in format 2 (.zone-format), from Zonewiki 0.8 or older"},
		"an empty file":           {saying(" \n"), old, cantRead},
		"below zero":              {saying("-1\n"), old, cantRead},
		"a link":                  {link, old, cantRead},
		"a folder":                {folder, old, cantRead},
		"none, its list saying 3": {transferFormatWhole(t, 0), fmt.Sprintf(whole, 3), "says the wiki's files are in format 3, and it has no format file"},
		"none, its list saying 4": {transferFormatWhole(t, 0), fmt.Sprintf(whole, 4), "says the wiki's files are in format 4, and it has no format file"},
		"2, its list saying 3":    {saying("2\n"), fmt.Sprintf(whole, 3), "says the wiki's files are in format 3, and its format file says 2"},
		"3, its list saying 2":    {transferFormatWhole(t, 3), fmt.Sprintf(whole, 2), "says the wiki's files are in format 2, and its format file says 3"},
	} {
		to := filepath.Join(t.TempDir(), "w")
		err := transferSpacesImport(t, transferFormatArchive(t, c.tree, []string{""}, 3, c.list), to)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		} else if of08 := strings.Contains(c.want, "0.8"); strings.Contains(err.Error(), runsOn) != of08 {
			t.Errorf("%s: %v; %q said: want %v", name, err, runsOn, of08)
		}
		if names := folderNames(t, to); len(names) != 0 {
			t.Errorf("%s: the refused import left %q", name, names)
			continue
		}
		if err := transferSpacesImport(t, transferFormatArchive(t, transferFormatWhole(t, 3), []string{""}, 3, ""), to); err != nil {
			t.Errorf("%s: the next import: %v", name, err)
		}
	}
}

// An old archive (format 2: its list doesn't say the wiki's format) of
// a wiki kept whole in format 3 lands as it was: one repository at the
// top, told of the old layout's uploads' folders, its format file saying
// 3, for the format command to take on. One
// of format 2 with a repository per space is of format 4, the one
// format that keeps them so.
func TestImportOldArchiveLandsFormat3(t *testing.T) {
	old := transferFormatArchive(t, transferFormatWhole(t, 3), []string{""}, 3, `{"format":2,"repos":[{"folder":""}]}`)
	to := filepath.Join(t.TempDir(), "w")
	if err := transferSpacesImport(t, old, to); err != nil {
		t.Fatalf("the import of an old archive: %v", err)
	}
	if n, err := store.ReadFormatIn(to); err != nil || n != 3 {
		t.Errorf("the landed folder's format: %d %v, want 3", n, err)
	}
	if _, err := os.Stat(filepath.Join(to, ".git")); err != nil {
		t.Errorf("no repository at the top: %v", err)
	}
	if _, err := os.Stat(filepath.Join(to, "main")); err == nil {
		t.Error("a main folder in a wiki kept whole")
	}
	want := gitrepo.AsStoredAttributes + "\n"
	for _, folder := range []string{"_assets", "spaces/*/_assets", "_tasks/files/*/_assets", "spaces/*/_tasks/files/*/_assets",
		"spaces/~/*/_assets", "spaces/~/*/_tasks/files/*/_assets", "spaces/~/*/*/_assets", "spaces/~/*/*/_tasks/files/*/_assets"} {
		want += folder + "/** -delta\n"
	}
	if b, err := os.ReadFile(filepath.Join(to, ".git", "info", "attributes")); err != nil || string(b) != want {
		t.Errorf("its uploads' folders: %q %v, want the old layout's: %q", b, err, want)
	}

	data := transferSpacesWiki(t, nil)
	folders := []string{"main", "dev", "~/alice/home"}
	list := `{"format":2,"repos":[{"folder":"main"},{"folder":"dev"},{"folder":"~/alice/home"}]}`
	to = filepath.Join(t.TempDir(), "w")
	if err := transferSpacesImport(t, transferFormatArchive(t, transferFormatClones(t, data, folders, nil), folders, 4, list), to); err != nil {
		t.Fatalf("the import of a format-2 archive per space: %v", err)
	}
	if n, err := store.ReadFormatIn(to); err != nil || n != store.ReposFormat {
		t.Errorf("the landed folder's format: %d %v, want %d", n, err, store.ReposFormat)
	}
}

// An export of a wiki kept in a store per space says its format in the
// archive's list: the root's format file is in none of its repositories.
func TestExportFormat4ArchiveSaysItsFormat(t *testing.T) {
	file := transferSpacesExport(t, transferSpacesWiki(t, nil))
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	found, err := wikiarchive.Read(f, t.TempDir(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if !found.HasWikiFormat || found.WikiFormat != store.ReposFormat {
		t.Errorf("the archive says format %d (%v), want %d", found.WikiFormat, found.HasWikiFormat, store.ReposFormat)
	}
}

// What a user watches and has seen, kept beside the settings at the
// wiki's root (no repository's in a wiki per space), comes along in an
// export and import of a wiki kept in a store per space.
func TestImportWatchSeenPerSpace(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	transferSpacesWrite(t, data, map[string]string{
		".zone/watch/alice.json": `{"watch":{"dev/b":1700000000}}`,
		".zone/seen/alice.json":  `{"abcd1234":{"at":"2026-01-02T15:04"}}`,
	})
	to := filepath.Join(t.TempDir(), "w")
	if err := transferSpacesImport(t, transferSpacesExport(t, data), to); err != nil {
		t.Fatalf("import: %v", err)
	}
	for rel, want := range map[string]string{".zone/watch/alice.json": `"dev/b"`, ".zone/seen/alice.json": `"abcd1234"`} {
		if b, err := os.ReadFile(filepath.Join(to, filepath.FromSlash(rel))); err != nil || !strings.Contains(string(b), want) {
			t.Errorf("%s: %q %v, want it with %s", rel, b, err, want)
		}
	}
}

// The checks of whose an archive's repositories are (a user the settings
// list, a space whose file comes along) run before anything is fetched
// or written: a refused archive leaves the folder empty.
func TestImportChecksOwnersBeforeFetch(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	folders := []string{"main", "dev", "~/alice/home"}
	gone := map[string]string{"~/alice/home/.git/HEAD": "ref: refs/heads/gone\n"}
	carol := map[string]string{"~/alice/home/.git/HEAD": gone["~/alice/home/.git/HEAD"],
		".zone/config": "[user carol]\npassword = " + people.HashPassword("carol-pw") + "\n"}
	noUser := transferFormatClones(t, data, folders, carol)
	transferFormatRefusedEarly(t, "a user not listed", transferFormatArchive(t, noUser, folders, store.ReposFormat, ""),
		"~/alice/home is of the user alice")
	noSpace := transferFormatClones(t, data, folders, gone)
	if err := os.Remove(filepath.Join(noSpace, filepath.FromSlash(people.SpaceFileName("dev")))); err != nil {
		t.Fatal(err)
	}
	transferFormatRefusedEarly(t, "a space without its file", transferFormatArchive(t, noSpace, folders, store.ReposFormat, ""),
		"dev is of the space dev")
}

// An import of a wiki kept in a store per space gives each space's
// repository the uploads' globs as they lie inside it
// (history.NoDeltaForUploadsIn, a store per space' globs), not the globs of
// a wiki kept whole.
func TestImportPerSpaceWritesNoDeltaPerRepo(t *testing.T) {
	to := filepath.Join(t.TempDir(), "w")
	if err := transferSpacesImport(t, transferSpacesExport(t, transferSpacesWiki(t, nil)), to); err != nil {
		t.Fatalf("import: %v", err)
	}
	want := gitrepo.AsStoredAttributes + "\n_assets/** -delta\n_tasks/files/*/_assets/** -delta\n"
	for _, folder := range []string{"main", "dev", "~/alice/home"} {
		path := filepath.Join(to, filepath.FromSlash(folder), ".git", "info", "attributes")
		if b, err := os.ReadFile(path); err != nil || string(b) != want {
			t.Errorf("%s: %q %v, want %q", folder, b, err, want)
		}
	}
}
