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
	"zonewiki/internal/store"
	"zonewiki/internal/wikiarchive"
)

// imp9WithEntry: the archive file with a file name (under wiki/) holding
// body added at its end, as a new file, its path.
func imp9WithEntry(t *testing.T, file, name, body string) string {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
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
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := io.Copy(tw, tr); err != nil {
			t.Fatal(err)
		}
	}
	h := &tar.Header{Name: wikiarchive.Top + "/" + name, Mode: 0o600, Size: int64(len(body)), Typeflag: tar.TypeReg}
	if err := tw.WriteHeader(h); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(t.TempDir(), "w.tar.gz")
	if err := os.WriteFile(to, out.Bytes(), 0o666); err != nil {
		t.Fatal(err)
	}
	return to
}

// An archive of a repository per space (format 4, which no start of
// this Zonewiki serves) is refused before anything is fetched, whether
// its list says the format or not, and leaves the folder empty: an
// import of it made a folder this Zonewiki's own start refused.
// --unserved imports it, as zonewiki format --unserved switches.
func TestImp9ImportRefusesPerSpaceArchiveNotServed(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	folders := []string{"main", "dev", "~/alice/home"}
	broken := transferFormatClones(t, data, folders, map[string]string{"~/alice/home/.git/HEAD": "ref: refs/heads/gone\n"})
	served := strconv.Itoa(store.WikiFormat)
	transferFormatRefusedEarly(t, "per space, its list saying 4", transferFormatArchive(t, broken, folders, store.ReposFormat, ""),
		"in format 4 (its list of repositories), which a newer Zonewiki wrote; this one ("+store.Version+") knows format "+served)
	list := `{"format":2,"repos":[{"folder":"main"},{"folder":"dev"},{"folder":"~/alice/home"}]}`
	transferFormatRefusedEarly(t, "per space, an old list", transferFormatArchive(t, broken, folders, 4, list),
		"in format 4 (a git repository per space), which a newer Zonewiki wrote")

	to := filepath.Join(t.TempDir(), "w")
	file := transferFormatArchive(t, transferFormatClones(t, data, folders, nil), folders, store.ReposFormat, "")
	if err := transferSpacesImport(t, file, to, "--unserved"); err != nil {
		t.Fatalf("the import with --unserved: %v", err)
	}
	if n, err := store.ReadFormatFile(filepath.Join(to, store.FormatFileName)); err != nil || n != store.ReposFormat {
		t.Errorf("the landed folder's format: %d %v, want %d", n, err, store.ReposFormat)
	}
}

// An archive holding .zone/format, where a newer Zonewiki keeps the
// wiki's format, is refused with what it says, or as one whose format
// can't be read, never imported as an old one; --unserved too.
func TestImp9ImportRefusesANewerFormatFile(t *testing.T) {
	whole := transferFormatWhole(t, 3)
	transferSpacesWrite(t, whole, map[string]string{".git/HEAD": "ref: refs/heads/gone\n"})
	file := transferFormatArchive(t, whole, []string{""}, 3, "")
	transferFormatRefusedEarly(t, ".zone/format 4", imp9WithEntry(t, file, ".zone/format", "4\n"),
		"in format 4 (.zone/format), which a newer Zonewiki wrote")
	transferFormatRefusedEarly(t, ".zone/format 3", imp9WithEntry(t, file, ".zone/format", "3\n"),
		"holds .zone/format (format 3), where only a newer Zonewiki keeps")
	transferFormatRefusedEarly(t, ".zone/format x", imp9WithEntry(t, file, ".zone/format", "x\n"),
		"the archive's wiki/.zone/format, where a newer Zonewiki keeps the wiki's format, can't be read")
	to := filepath.Join(t.TempDir(), "w")
	err := transferSpacesImport(t, imp9WithEntry(t, file, ".zone/format", "4\n"), to, "--unserved")
	if err == nil || !strings.Contains(err.Error(), "which a newer Zonewiki wrote") {
		t.Errorf("--unserved with .zone/format: %v", err)
	}
	if names := folderNames(t, to); len(names) != 0 {
		t.Errorf("the refused import left %q", names)
	}
}

// An archive of a wiki kept whole whose own .zone-format says 4, or
// can't be read, is refused and leaves the folder empty, the list
// saying no format (an older archive's) as much as one saying it.
func TestImp9ImportRefusesWholeArchiveFormat4(t *testing.T) {
	old := `{"format":2,"repos":[{"folder":""}]}`
	for name, c := range map[string]struct {
		file string
		want string
	}{
		"4, its list saying it": {transferFormatArchive(t, transferFormatWhole(t, 4), []string{""}, 4, ""), "in format 4 (its list of repositories)"},
		"4, an old list":        {transferFormatArchive(t, transferFormatWhole(t, 4), []string{""}, 4, old), "in format 4 (.zone-format)"},
		"x, an old list":        {transferFormatArchive(t, imp9WholeSaying(t, "x\n"), []string{""}, 3, old), "the archive's .zone-format can't be read"},
	} {
		to := filepath.Join(t.TempDir(), "w")
		if err := transferSpacesImport(t, c.file, to); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
		if names := folderNames(t, to); len(names) != 0 {
			t.Errorf("%s: the refused import left %q", name, names)
		}
	}
}

// imp9WholeSaying: a folder of a wiki kept whole, one repository at its
// top, whose .zone-format holds text.
func imp9WholeSaying(t *testing.T, text string) string {
	t.Helper()
	dir := t.TempDir()
	transferSpacesWrite(t, dir, map[string]string{"home.md": "# Home\n", store.FormatFileName: text})
	transferSpacesGit(t, dir, "init", "-q", "-b", "main")
	transferSpacesGit(t, dir, "add", "-A")
	transferSpacesGit(t, dir, "commit", "-q", "-m", "first")
	return dir
}

// An archive of a wiki kept whole in format 3, its list saying so, lands
// as it was.
func TestImp9ImportFormat3ArchiveLands(t *testing.T) {
	to := filepath.Join(t.TempDir(), "w")
	if err := transferSpacesImport(t, transferFormatArchive(t, transferFormatWhole(t, 3), []string{""}, 3, ""), to); err != nil {
		t.Fatalf("the import of a format-3 archive: %v", err)
	}
	if n, err := store.ReadFormatFile(filepath.Join(to, store.FormatFileName)); err != nil || n != 3 {
		t.Errorf("the landed folder's format: %d %v, want 3", n, err)
	}
}
