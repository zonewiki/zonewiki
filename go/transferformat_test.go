package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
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
	return transferFormatEdited(t, b, func(h *tar.Header, body []byte) []byte {
		if h.Name == wikiarchive.Top+"/.zone/"+wikiarchive.ListName {
			return []byte(list)
		}
		return body
	})
}

// transferFormatEdited: the archive b with each entry as edit leaves its
// header and returns its text.
func transferFormatEdited(t *testing.T, b []byte, edit func(h *tar.Header, body []byte) []byte) []byte {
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
		body = edit(h, body)
		h.Size = int64(len(body))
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

// The archive of a wiki kept whole, one repository at its top, is refused
// before anything is fetched, by the format its list says, with what to do
// where something can be done: format 3 goes through Zonewiki 0.9; 1, 2 and
// none are Zonewiki 0.8's; one whose list says no format is told of both;
// one saying 4 can't be. The next import into the folder goes ahead.
func TestImportRefusesAWikiKeptWhole(t *testing.T) {
	const runsOn = "there is no upgrade: it runs on with Zonewiki 0.8, whose own zonewiki import takes the archive"
	whole := transferFormatWhole(t, 3)
	transferSpacesWrite(t, whole, map[string]string{".git/HEAD": "ref: refs/heads/gone\n"})
	saying := func(n int) string { return transferFormatArchive(t, whole, []string{""}, n, "") }
	for name, c := range map[string]struct{ file, want string }{
		"3":       {saying(3), "is in format 3, and this Zonewiki imports format 4 only: import it with Zonewiki 0.9, run its zonewiki format on it there, and export it again."},
		"2":       {saying(2), "is in format 2 (.zone-format), from Zonewiki 0.8 or older: "},
		"1":       {saying(1), "is in format 1 (.zone-format), from Zonewiki 0.8 or older: "},
		"none":    {saying(0), "has no format file, as one of Zonewiki 0.8 or older"},
		"0.8's":   {saying(2), runsOn},
		"4":       {saying(4), "says the wiki's files are in format 4, and keeps them in one repository"},
		"unsaid":  {transferFormatArchive(t, whole, []string{""}, 3, `{"format":2,"repos":[{"folder":""}]}`), "if its .zone-format says 3, import it with Zonewiki 0.9, run its zonewiki format"},
		"unsaid2": {transferFormatArchive(t, whole, []string{""}, 3, `{"format":2,"repos":[{"folder":""}]}`), "of Zonewiki 0.8 or older, whose own zonewiki import takes the archive"},
	} {
		transferFormatRefusedEarly(t, name, c.file, c.want)
	}
	to := filepath.Join(t.TempDir(), "w")
	if err := transferSpacesImport(t, saying(3), to); err == nil {
		t.Fatal("an archive of format 3 imported")
	}
	if err := transferSpacesImport(t, transferSpacesExport(t, transferSpacesWiki(t, nil)), to); err != nil {
		t.Errorf("the next import: %v", err)
	}
}

// An old archive (format 2: its list doesn't say the wiki's format) with a
// repository per space is of format 4, the one format that keeps them so.
func TestImportOldArchivePerSpaceIsFormat4(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	folders := []string{"main", "dev", "~/alice/home"}
	list := `{"format":2,"repos":[{"folder":"main"},{"folder":"dev"},{"folder":"~/alice/home"}]}`
	to := filepath.Join(t.TempDir(), "w")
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
