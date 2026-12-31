package wiki

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/mdimport"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/wikiarchive"
)

func importZip(t *testing.T, names ...string) (file string, size int64) {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for _, name := range names {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(name, "/") {
			fmt.Fprint(w, "x")
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	file = filepath.Join(t.TempDir(), "v.zip")
	if err := os.WriteFile(file, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return file, int64(b.Len())
}

func many(n int, format string) (names []string) {
	for i := range n {
		names = append(names, fmt.Sprintf(format, i))
	}
	return names
}

// A zip whose list of names alone is over importMaxList is refused as that,
// not read into memory.
func TestAnImportsListOfNamesIsBounded(t *testing.T) {
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for i := range importMaxList/65535 + 8 {
		if _, err := zw.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("n/%d.md", i), Comment: strings.Repeat("x", 65535)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	_, err := lookIntoImport(wikiarchive.Zip(bytes.NewReader(b.Bytes()), int64(b.Len()), importMaxList))
	if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != refusal.RefusedTooLarge || !strings.Contains(pe.Text(), "too many files to look through") {
		t.Errorf("%v; want refused as too many files to look through", err)
	}
}

// A zip's names are gone through, not kept: looking through many of them,
// each deep in folders, holds hardly more than the zip's own list does.
func TestLookingThroughAZipKeepsNoNames(t *testing.T) {
	const files = 60000
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	names := append([]string{"pages/a.txt"}, many(files, "cache/"+strings.Repeat("a/", importMaxDepth-1)+"%d.i")...)
	for _, name := range names {
		if _, err := zw.CreateHeader(&zip.FileHeader{Name: name}); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	src := wikiarchive.Zip(bytes.NewReader(b.Bytes()), int64(b.Len()), importMaxList)
	if err := wikiarchive.Look(src, importNot, func([]string, wikiarchive.Kind) error { return nil }); err != nil {
		t.Fatal(err)
	}
	src.Rewind()
	inUse := func() int64 { // what is held, garbage aside
		var m runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc)
	}
	list, done, most := inUse(), make(chan error), int64(0)
	go func() {
		look, err := lookIntoImport(src)
		if err == nil && look.files != 1 {
			err = fmt.Errorf("%d files to unpack, want the one page", look.files)
		}
		done <- err
	}()
	for {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
			// The names' parts alone, kept, take 16 bytes each and more; what
			// is made as it is measured (some 25 MB) counts too.
			if held, kept := most-list, int64(files*importMaxDepth*16); held > kept {
				t.Errorf("%d MB held besides the zip's list; want its names not kept (%d MB)", held>>20, kept>>20)
			}
			return
		default:
			most = max(most, inUse())
		}
	}
}

// What an import unpacks of a zip: a DokuWiki's pages and media alone, and
// only what it unpacks counts toward importMaxEntries, before a file is
// written.
func TestUnpackImportTakesAndCountsWhatIsImported(t *testing.T) {
	cache := many(importMaxEntries+1, "data/cache/%d.i")
	tooDeep := strings.Repeat("a/", importMaxDepth+3) + "b.md"
	for name, c := range map[string]struct {
		names      []string
		want       []string // unpacked; nil: refused as too many, or as too deep
		root, name string
		attic      bool
		obsidian   bool
	}{
		"a DokuWiki's data folder": {append([]string{"data/", "data/pages/a.txt", "data/media/p.png", "data/attic/a.1.txt.gz", "data/meta/a.meta"}, cache...),
			[]string{"data/media/p.png", "data/pages/a.txt"}, "data", "v", true, false},
		"a whole install": {append([]string{"lib/plugins/x/README.md", "doku.php", "data/pages/a.txt"}, cache...),
			[]string{"data/pages/a.txt"}, "", "v", false, false},
		"an install in its folder": {[]string{"wiki/inc/a.php", "wiki/data/pages/a.txt", "wiki/data/attic/a.1.txt.gz"},
			[]string{"wiki/data/pages/a.txt"}, "wiki", "wiki", true, false},
		"notes with a pages folder": {[]string{"n/pages/a.txt", "n/cache/b.txt", "n/b.md"},
			[]string{"n/b.md", "n/cache/b.txt", "n/pages/a.txt"}, "n", "n", false, false},
		"a vault with a big trash":       {append([]string{"n/a.md"}, many(importMaxEntries+1, "n/.trash/%d.md")...), []string{"n/a.md"}, "n", "n", false, false},
		"a vault beside what a Mac adds": {names: []string{"n/a.md", "__MACOSX/n/._a.md", "__MACOSX/._n"}, want: []string{"n/a.md"}, root: "n", name: "n"},
		"a vault's settings":             {names: []string{"n/a.md", "n/.obsidian/app.json"}, want: []string{"n/a.md"}, root: "n", name: "n", obsidian: true},
		"settings of no vault":           {names: []string{"n/a.md", "n/sub/.obsidian/app.json", ".obsidian/app.json"}, want: []string{"n/a.md"}, root: "n", name: "n"},
		"too many notes":                 {many(importMaxEntries+1, "n/%d.md"), nil, "", "", false, false},
		// Folders no entry of the zip is, only its files' names have.
		"too many folders":                          {many(importMaxEntries/importMaxDepth+1, "n%d/"+strings.Repeat("a/", importMaxDepth-1)+"b.md"), nil, "", "", false, false},
		"a note too deep":                           {[]string{strings.Repeat("a/", importMaxDepth+1) + "b.md"}, nil, "", "", false, false},
		"a note too deep whose name turns the text": {[]string{strings.Repeat("a\u202e/", importMaxDepth+1) + "b.md"}, nil, "", "", false, false},
		"a folder too deep":                         {[]string{strings.TrimSuffix(tooDeep, "b.md")}, nil, "", "", false, false},
		// A .md file makes it notes, however deep it lies: not left out unsaid.
		"a note too deep beside a pages folder": {[]string{"pages/a.txt", tooDeep}, nil, "", "", false, false},
		"a DokuWiki with a deep cache":          {[]string{"pages/a.txt", "cache/" + strings.Repeat("a/", importMaxDepth) + "b.i"}, []string{"pages/a.txt"}, "", "v", false, false},
		"a note as deep as may be, beside a deeper one left out": {[]string{strings.Repeat("a/", importMaxDepth) + "b.md", "a/.trash/" + strings.Repeat("a/", importMaxDepth) + "b.md"},
			[]string{strings.Repeat("a/", importMaxDepth) + "b.md"}, "a", "a", false, false},
	} {
		wk := testWiki(t, nil)
		wi := WaitingImport{ID: "look", User: "alice"}
		if err := os.MkdirAll(wi.Dir(wk), 0o700); err != nil {
			t.Fatal(err)
		}
		file, size := importZip(t, c.names...)
		var told []int
		err := wk.UnpackImport(&wi, file, size, "v", func(done, total int) error { told = append(told, done, total); return nil })
		var got []string
		filepath.WalkDir(filepath.Join(wi.Dir(wk), "notes"), func(p string, e fs.DirEntry, err error) error {
			if err == nil && !e.IsDir() {
				rel, _ := filepath.Rel(filepath.Join(wi.Dir(wk), "notes"), p)
				got = append(got, filepath.ToSlash(rel))
			}
			return nil
		})
		if c.want == nil {
			pe, ok := refusal.RefusalOf(err)
			if !ok || pe.Kind != refusal.RefusedTooLarge || got != nil {
				t.Errorf("%s: %v, %d files written; want refused as too large, none written", name, err, len(got))
				continue
			}
			deep := slices.ContainsFunc(c.names, func(n string) bool { return strings.HasPrefix(n, strings.Repeat("a/", importMaxDepth+1)) })
			if strings.Contains(pe.Text(), "\u202e") {
				t.Errorf("%s: %q; want what turns the text escaped", name, pe.Text())
			}
			if named := strings.Contains(pe.Text(), "“"+strings.Repeat("a/", 30)+"…”"); named != deep {
				t.Errorf("%s: %q; want the one too deep named, shortened, and no other", name, pe.Text())
			}
			continue
		}
		if err != nil || !slices.Equal(got, c.want) || wi.Root != c.root || wi.Name != c.name || wi.Attic != c.attic || wi.Obsidian != c.obsidian {
			t.Errorf("%s: %v, %v, root %q, name %q, attic %v, obsidian %v; want %+v", name, err, got, wi.Root, wi.Name, wi.Attic, wi.Obsidian, c.want)
		}
		if n := len(c.want); len(told) != 2*n || told[len(told)-2] != n-1 || told[len(told)-1] != n {
			t.Errorf("%s: progress %v, want %d files counted", name, told, n)
		}
	}
}

// A fault of the server's disk is no fault of the zip's: an error with the
// path, not a refusal; the import's work tells it in the log.
func TestUnpackImportRefusesNoZipForTheDisksFault(t *testing.T) {
	for what, broken := range map[string]func(wi WaitingImport, wk *Wiki, zip string) error{
		"the zip can't be read": func(_ WaitingImport, _ *Wiki, zip string) error {
			return errors.Join(os.Remove(zip), os.Mkdir(zip, 0o700))
		},
		"a note can't be written": func(wi WaitingImport, wk *Wiki, _ string) error { // to a folder that takes no file
			notes := filepath.Join(wi.Dir(wk), "notes")
			return errors.Join(os.Remove(notes), os.Symlink("/proc/self", notes))
		},
	} {
		wk := testWiki(t, nil)
		wi := WaitingImport{ID: "look", User: "alice"}
		if err := os.MkdirAll(wi.Dir(wk), 0o700); err != nil {
			t.Fatal(err)
		}
		file, size := importZip(t, "a.md")
		progress := func(int, int) error { return broken(wi, wk, file) }
		if strings.Contains(what, "read") {
			if err := broken(wi, wk, file); err != nil {
				t.Fatal(err)
			}
		}
		err := wk.UnpackImport(&wi, file, size, "v", progress)
		var fault *fs.PathError
		if _, refused := refusal.RefusalOf(err); refused || !errors.As(err, &fault) || !strings.Contains(err.Error(), fault.Path) {
			t.Errorf("%s: %v; want the error with its path, no refusal", what, err)
		}
		said := plaintest.StderrOf(t, func() {
			err = wk.StartImport(access.AsUser("alice"), ImportUpload{Waiting: wi, Zip: file, Size: size, Name: "v"}).Wait()
		})
		if !errors.As(err, &fault) || !strings.Contains(said, "an import's zip couldn't be unpacked and checked: "+err.Error()) {
			t.Errorf("%s: the import's work ended with %v, the log says %q; want the disk's error in both", what, err, said)
		}
	}
}

// An import's work, one at a time: the second waits its turn, says so to its
// uploader alone, and Cancel ends it with its folder gone; Settle ends the
// rest. A converter's panic is the import's failure, not the server's.
func TestImportWork(t *testing.T) {
	wk := testWiki(t, nil)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	start := func(user access.Asker, id string, link func(string) (string, bool)) (*ImportJob, WaitingImport) {
		wi := WaitingImport{ID: strings.Repeat(id, 32), User: user.Name, Folder: "v"}
		if err := os.MkdirAll(wi.Dir(wk), 0o700); err != nil {
			t.Fatal(err)
		}
		file, size := importZip(t, "n/a.md")
		return wk.StartImport(user, ImportUpload{Waiting: wi, Options: mdimport.Options{Folder: "v", Link: link}, Zip: file, Size: size, Name: "v"}), wi
	}
	link := func(slug string) (string, bool) { return slug, true }
	gone := func(wi WaitingImport) bool { _, err := os.Stat(wi.Dir(wk)); return errors.Is(err, os.ErrNotExist) }

	wk.importTurn <- struct{}{} // another's import under way
	job, wi := start(alice, "a", link)
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Millisecond) {
		if s, ok := wk.ImportWork(alice, wi.ID); ok && s.Step == "Waiting for another import" {
			break
		} else if !ok || time.Now().After(end) {
			t.Fatalf("%+v, %v; want waiting its turn", s, ok)
		}
	}
	if _, ok := wk.ImportWork(bob, wi.ID); ok || wk.CancelImportWork(bob, wi.ID) {
		t.Error("bob sees or cancels alice's import")
	}
	if !wk.CancelImportWork(alice, wi.ID) || job.Wait() == nil || !gone(wi) {
		t.Error("alice's Cancel didn't end the work with its folder gone")
	}
	// Cancelled as its work was just done: its report isn't kept either.
	late, lateWi := start(alice, "f", link)
	if !wk.CancelImportWork(alice, lateWi.ID) || late.Wait() == nil {
		t.Error("the late Cancel didn't end the work")
	}
	if err := os.MkdirAll(lateWi.Dir(wk), 0o700); err != nil {
		t.Fatal(err)
	}
	late.ended = make(chan struct{})
	wk.endImport(late, ImportUpload{Waiting: lateWi}, []byte("{}"), nil)
	if late.Wait() == nil || !gone(lateWi) {
		t.Error("an import cancelled as its work was done waits all the same")
	}
	replaced, first := start(alice, "b", link)
	next, second := start(alice, "c", link)
	if replaced.Wait() == nil || !gone(first) {
		t.Error("a newer upload didn't end the work on the older one")
	}
	<-wk.importTurn
	if err := next.Wait(); err != nil {
		t.Fatal(err)
	}
	if got, ok := wk.UserImport(alice, second.ID); !ok || got.Pages != 1 {
		t.Errorf("%+v, %v; want the import waiting, one page", got, ok)
	}
	bobs, failed := start(bob, "d", func(string) (string, bool) { panic("a bug") })
	if err := bobs.Wait(); err == nil || !gone(failed) {
		t.Errorf("a panic in the converter: %v; want an error, the folder gone", err)
	}
	if s, ok := wk.ImportWork(bob, failed.ID); !ok || s.Err == nil {
		t.Error("why it failed isn't said")
	}
	wk.importTurn <- struct{}{}
	left, _ := start(bob, "e", link)
	wk.Settle()
	if left.running() {
		t.Error("Settle left an import's work running")
	}
}
