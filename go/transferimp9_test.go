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

// An archive holding .zone/format, which no export writes there, is
// refused with what it says, or as one whose format can't be read, never
// imported as an old one.
func TestImp9ImportRefusesAFormatFileInState(t *testing.T) {
	whole := transferFormatWhole(t, 3)
	transferSpacesWrite(t, whole, map[string]string{".git/HEAD": "ref: refs/heads/gone\n"})
	file := transferFormatArchive(t, whole, []string{""}, 3, "")
	transferFormatRefusedEarly(t, ".zone/format 5", imp9WithEntry(t, file, ".zone/format", strconv.Itoa(store.WikiFormat+1)+"\n"),
		"in format 5 (.zone/format), which a newer Zonewiki wrote")
	transferFormatRefusedEarly(t, ".zone/format 3", imp9WithEntry(t, file, ".zone/format", "3\n"),
		"holds .zone/format (format 3), which zonewiki export doesn't write there")
	transferFormatRefusedEarly(t, ".zone/format x", imp9WithEntry(t, file, ".zone/format", "x\n"),
		"the archive's wiki/.zone/format, a wiki's format file, can't be read")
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
		"4, its list saying it": {transferFormatArchive(t, transferFormatWhole(t, 4), []string{""}, 4, ""), "the archive's format file can't be read (.zone-format says format 4"},
		"4, an old list":        {transferFormatArchive(t, transferFormatWhole(t, 4), []string{""}, 4, old), "the archive's format file can't be read (.zone-format says format 4"},
		"x, an old list":        {transferFormatArchive(t, imp9WholeSaying(t, "x\n"), []string{""}, 3, old), "the archive's format file can't be read"},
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
	transferSpacesWrite(t, dir, map[string]string{"home.md": "# Home\n", store.OldFormatFileName: text})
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
	if n, err := store.ReadFormatIn(to); err != nil || n != 3 {
		t.Errorf("the landed folder's format: %d %v, want 3", n, err)
	}
}
