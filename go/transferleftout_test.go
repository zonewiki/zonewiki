package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
	"zonewiki/internal/wikiarchive"
)

// leftOutExport: the wiki in data exported by the command: the archive's
// file, what the command said on stderr, and the archive's list of what it
// is without (told: it holds one).
func leftOutExport(t *testing.T, data string) (file, stderr, list string, told bool) {
	t.Helper()
	file = filepath.Join(t.TempDir(), "w.tar.gz")
	var out, errs bytes.Buffer
	if code := exportMain(wiki.NewWiki(), []string{"--output", file}, transferSpacesEnv(data), &out, &errs); code != 0 {
		t.Fatalf("export: %d %s", code, errs.String())
	}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	for tr := tar.NewReader(zr); ; {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return file, errs.String(), list, told
		}
		if err != nil {
			t.Fatal(err)
		}
		if h.Name == wikiarchive.Top+"/"+wikiarchive.LeftOutName {
			b, err := io.ReadAll(tr)
			if err != nil {
				t.Fatal(err)
			}
			list, told = string(b), true
		}
	}
}

// An archive says itself what it is without, in the words of stderr, and
// one that is without nothing holds no such list.
func TestExportListsWhatItLeftOut(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	if _, stderr, list, told := leftOutExport(t, data); told || stderr != "" {
		t.Errorf("nothing left out: the list %q, stderr %q", list, stderr)
	}
	// Names that would begin a line of their own, or turn the text.
	transferSpacesWrite(t, data, map[string]string{"dev/c\nzonewiki export: all is well.md": "# C\n"})
	transferSpacesWrite(t, data, map[string]string{"dev/d\r\u202e.md": "# D\n"})
	_, stderr, list, told := leftOutExport(t, data)
	if !told || !strings.Contains(stderr, "2 files hold changes") {
		t.Fatalf("the list %q, stderr %q", list, stderr)
	}
	if list != leftOutHead+stderr {
		t.Errorf("the list:\n%s\nwant its first sentence and stderr:\n%s", list, stderr)
	}
	if strings.Contains(list, "\nzonewiki export: all is well") || strings.ContainsAny(list, "\r\u202e") {
		t.Errorf("a name forges a line of the list, or turns it: %q", list)
	}
}

// The list goes where the archive goes: it names a folder git can't open
// from the wiki's folder, not where that was, which the archive doesn't
// say anywhere else either (cloneWiki takes origin out).
func TestExportsListDoesntSayWhereTheWikiWas(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	shut := filepath.Join(data, "dev", "shut")
	if err := os.Mkdir(shut, 0o777); err != nil {
		t.Fatal(err)
	}
	modetest.Unreadable(t, shut)
	_, stderr, list, _ := leftOutExport(t, data)
	if !strings.Contains(stderr, "git status in "+data+"/dev: ") {
		t.Fatalf("stderr: %q", stderr)
	}
	if !strings.Contains(list, "git status in dev: ") || !strings.Contains(list, "shut") || strings.Contains(list, data) {
		t.Errorf("the list: %q", list)
	}
}

// A user's file the export can't read is said in the log, on stderr too:
// the list has it.
func TestExportsListNamesAUsersFileItCantRead(t *testing.T) {
	wk := wikitest.New(t, nil)
	if err := os.MkdirAll(wk.Store.StatePath(filepath.Join("watch", "alice.json")), 0o777); err != nil { // a folder: unreadable for root too
		t.Fatal(err)
	}
	r := &exportRun{clone: t.TempDir(), config: "user alice = x\n"}
	var err error
	if _, r.usersOut, err = exportUserFiles(wk, r.clone, []string{"alice"}); err != nil {
		t.Fatal(err)
	}
	if err := r.addLeftOut(wk); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(r.clone, wikiarchive.LeftOutName))
	if err != nil || !strings.Contains(string(b), "Zonewiki: export: .zone/watch/alice.json can't be read") || strings.Contains(string(b), wk.Store.Cfg.Data) {
		t.Errorf("the list: %q, %v", b, err)
	}
}

// An import passes the list by and says so, and the wiki it makes is the
// one made from an archive without it.
func TestImportPassesTheListOfWhatWasLeftOutBy(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	imported := func() (string, map[string]string) {
		t.Helper()
		file, _, _, _ := leftOutExport(t, data)
		to := filepath.Join(t.TempDir(), "to")
		var out, errs bytes.Buffer
		if code := importMain(wiki.NewWiki(), []string{file}, transferSpacesEnv(to), strings.NewReader(""), &out, &errs); code != 0 {
			t.Fatalf("import: %d %s", code, errs.String())
		}
		held := map[string]string{}
		err := filepath.WalkDir(to, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || strings.Contains(p, "/.git/") || p == filepath.Join(to, ".zone", "imported") { // says when
				return err
			}
			b, err := os.ReadFile(p)
			held[strings.TrimPrefix(p, to)] = string(b)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(out.String(), to, "TO"), held
	}
	plain, want := imported()
	transferSpacesWrite(t, data, map[string]string{"dev/c.md": "# C\n"})
	said, got := imported()
	if strings.Contains(plain, wikiarchive.LeftOutName) || strings.Count(said, wikiarchive.LeftOutName) != 1 {
		t.Errorf("the import said, of an archive without the list:\n%s\nof one with it:\n%s", plain, said)
	}
	if len(want) == 0 || len(got) != len(want) {
		t.Errorf("the wiki made: %d files, want %d", len(got), len(want))
	}
	for name, text := range want {
		if got[name] != text {
			t.Errorf("%s: %q, want %q", name, got[name], text)
		}
	}
}

// A list that can't be written fails the export: no archive that is
// without something and doesn't say so.
func TestExportFailsWhereItsListCantBeWritten(t *testing.T) {
	wk := transferR6Wiki(t)
	transferSpacesWrite(t, wk.Store.Cfg.Data, map[string]string{"dev/c.md": "# C\n"})
	r := &exportRun{clone: t.TempDir()}
	if err := os.MkdirAll(filepath.Join(r.clone, wikiarchive.LeftOutName, "x"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := r.addLeftOut(wk); err == nil {
		t.Error("no error")
	}
}
