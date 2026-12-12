package gitstore

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// gitstoreWith: a git store over a new folder holding files (rel to
// text), opened with rules.
func gitstoreWith(t *testing.T, rules storage.NameRules, files map[string]string) *Store {
	t.Helper()
	dir := t.TempDir()
	for rel, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	st, err := Open(dir, rules)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// The git store holds the pages' contract.
func TestGitstoreHoldsThePagesContract(t *testing.T) {
	t.Parallel()
	storagetest.RunPages(t, func(t *testing.T, rules storage.NameRules, files map[string]string) storage.Pages {
		return gitstoreWith(t, rules, files)
	})
}

// gitstoreFails: a store over a wiki with notes/a and the folder notes/deep,
// for the failure tests.
func gitstoreFails(t *testing.T) *Store {
	t.Helper()
	return gitstoreWith(t, storagetest.Rules(), map[string]string{"index.md": "# Home\n", "notes/a.md": "# A\n"})
}

// gitstoreUnlistable: a folder in st's wiki at rel that no one can list,
// root neither: below it a chain of folders whose path is longer than the
// system takes (ENAMETOOLONG), made by names relative to each folder, with
// a page at its end.
func gitstoreUnlistable(t *testing.T, st *Store, rel string) {
	t.Helper()
	r, err := os.OpenRoot(st.root)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.MkdirAll(rel, 0o755); err != nil {
		t.Fatal(err)
	}
	cur, err := r.OpenRoot(rel)
	if err != nil {
		t.Fatal(err)
	}
	name := strings.Repeat("d", 250)
	for range 20 { // 20 × 251 bytes: past PATH_MAX (4096)
		if err := cur.Mkdir(name, 0o755); err != nil {
			t.Fatal(err)
		}
		next, err := cur.OpenRoot(name)
		cur.Close()
		if err != nil {
			t.Fatal(err)
		}
		cur = next
	}
	if err := cur.WriteFile("deep.md", []byte("# Deep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cur.Close()
}

// A folder that can't be listed fails every listing that goes into it:
// an error, and no shorter list taken for the whole (access's walk read
// it as a wiki without that folder's pages). Names, List and Texts of a
// scope that doesn't go into it still answer.
func TestGitstoreListingsFailWhereAFolderCantBeListed(t *testing.T) {
	t.Parallel()
	st := gitstoreFails(t)
	gitstoreUnlistable(t, st, "notes/long")
	gitstoreUnlistable(t, st, "only/long")
	ctx := context.Background()
	listings := map[string]func(storage.Scope) error{
		"Names": func(in storage.Scope) error { return st.Names(ctx, in, func(string) bool { return true }) },
		"List":  func(in storage.Scope) error { return st.List(ctx, in, func(storage.PageInfo) bool { return true }) },
		"Texts": func(in storage.Scope) error {
			return st.Texts(ctx, in, func(storage.PageInfo, string) bool { return true })
		},
	}
	for name, list := range listings {
		for _, in := range []storage.Scope{storage.Whole(), storage.Under("notes")} {
			if err := list(in); err == nil || errors.Is(err, storage.ErrNotExist) {
				t.Errorf("%s(%+v) through a folder that can't be listed: %v", name, in, err)
			}
		}
		if err := list(storage.In("")); err != nil {
			t.Errorf("%s(In(\"\")), which doesn't go into it: %v", name, err)
		}
	}
	if got, err := st.Folders(ctx, ""); err == nil {
		t.Errorf("Folders(\"\") with only/ holding nothing but a folder that can't be listed: %q", got)
	}
	if got, err := st.Folders(ctx, "notes/long/"+strings.Repeat("d", 250)); err == nil {
		t.Errorf("Folders of a folder that can't be listed: %q", got)
	}
}

// A page's file that is no file, or a path through a file, fails Read and
// Stat with an error that is not ErrNotExist (it may be a page that can't
// be read now); a listing that meets a page's name on something that is no
// file fails too, rather than reading it (a pipe would wait). Root gets
// around none of these.
func TestGitstoreReadsFailWhereAFileIsNoPage(t *testing.T) {
	t.Parallel()
	st := gitstoreFails(t)
	ctx := context.Background()
	if err := os.Mkdir(filepath.Join(st.root, "notes", "dir.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(st.root, "notes", "file"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"notes/dir", "notes/file/x"} {
		if _, _, err := st.Read(ctx, slug); err == nil || errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Read(%q): %v", slug, err)
		}
		if _, err := st.Stat(ctx, slug); err == nil || errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Stat(%q): %v", slug, err)
		}
		if there, err := storage.Exists(ctx, st, slug); there || err == nil {
			t.Errorf("Exists(%q): %v, %v", slug, there, err)
		}
	}
	if got, err := st.Folders(ctx, "notes/file"); err == nil {
		t.Errorf("Folders through a file: %q", got)
	}
	sock := filepath.Join(st.root, "notes", "s.md")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Skipf("no unix socket at %s: %v", sock, err)
	}
	defer l.Close()
	if _, _, err := st.Read(ctx, "notes/s"); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Read of a socket: %v", err)
	}
	if err := st.Texts(ctx, storage.Whole(), func(storage.PageInfo, string) bool { return true }); err == nil {
		t.Error("Texts over a socket named as a page: no error")
	}
}

// A slug reached through a symlink, a link named as a page and one that
// leads nowhere are not there to Read and Stat, and no listing names them
// or walks into a linked folder: a link would take a page's name to
// another place's page, or out of the wiki.
func TestGitstoreReachesNoPageThroughALink(t *testing.T) {
	t.Parallel()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "x.md"), []byte("# X\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := gitstoreFails(t)
	links := map[string]string{"linked": outside, "notes/l.md": filepath.Join(outside, "x.md"), "notes/broken.md": filepath.Join(outside, "none.md"),
		"spaces/dev": filepath.Join(st.root, "notes")}
	for at, to := range links {
		p := filepath.Join(st.root, filepath.FromSlash(at))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(to, p); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	for _, slug := range []string{"linked/x", "notes/l", "notes/broken", "spaces/dev/a"} {
		if _, _, err := st.Read(ctx, slug); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Read(%q): %v", slug, err)
		}
		if _, err := st.Stat(ctx, slug); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Stat(%q): %v", slug, err)
		}
	}
	var got []string
	if err := st.Names(ctx, storage.Whole(), func(slug string) bool { got = append(got, slug); return true }); err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	if want := []string{"index", "notes/a"}; !slices.Equal(got, want) {
		t.Errorf("Names: %q, want %q", got, want)
	}
	for under, want := range map[string][]string{"": {"notes"}, "linked": nil, "spaces/dev": nil, "spaces": nil} {
		if got, err := st.Folders(ctx, under); err != nil || !slices.Equal(got, want) {
			t.Errorf("Folders(%q): %q, %v; want %q", under, got, err, want)
		}
	}
}

// The zero Scope asks the store nothing: it answers nil where a wiki whose
// folder is gone fails every scope that is read.
func TestGitstoreReadsNothingForTheZeroScope(t *testing.T) {
	t.Parallel()
	st := gitstoreFails(t)
	if err := os.RemoveAll(st.root); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := st.Names(ctx, storage.Scope{}, func(string) bool { t.Error("a page seen"); return true }); err != nil {
		t.Errorf("the zero Scope: %v", err)
	}
	if err := st.Names(ctx, storage.Whole(), func(string) bool { return true }); err == nil {
		t.Error("Whole() of a wiki whose folder is gone: no error")
	}
}

// A context that has ended ends every method with its error.
func TestGitstoreStopsAtTheContextsEnd(t *testing.T) {
	t.Parallel()
	st := gitstoreFails(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := st.Read(ctx, "index"); !errors.Is(err, context.Canceled) {
		t.Errorf("Read: %v", err)
	}
	if _, err := st.Stat(ctx, "index"); !errors.Is(err, context.Canceled) {
		t.Errorf("Stat: %v", err)
	}
	if err := st.Names(ctx, storage.Whole(), func(string) bool { return true }); !errors.Is(err, context.Canceled) {
		t.Errorf("Names: %v", err)
	}
	if _, err := st.Folders(ctx, ""); !errors.Is(err, context.Canceled) {
		t.Errorf("Folders: %v", err)
	}
}

// Open refuses a store without a page rule and a folder that isn't one;
// it walks nothing.
func TestGitstoreOpensOnlyAFolderWithRules(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if _, err := Open(dir, storage.NameRules{}); err == nil {
		t.Error("opened without a page rule")
	}
	if _, err := Open(filepath.Join(dir, "none"), storagetest.Rules()); err == nil {
		t.Error("opened a folder that isn't there")
	}
	f := filepath.Join(dir, "f")
	if err := os.WriteFile(f, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(f, storagetest.Rules()); err == nil {
		t.Error("opened a file")
	}
}

// A page written anew (a rename of a new file, as every write of
// Zonewiki's) has another stamp, even at the same size and mtime.
func TestGitstoreStampsAPageWrittenAnew(t *testing.T) {
	t.Parallel()
	st := gitstoreFails(t)
	ctx := context.Background()
	before, err := st.Stat(ctx, "notes/a")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(st.root, "notes", "a.md")
	tmp := p + ".new"
	if err := os.WriteFile(tmp, []byte("# Z\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(tmp, before.Modified, before.Modified); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, p); err != nil {
		t.Fatal(err)
	}
	after, err := st.Stat(ctx, "notes/a")
	if err != nil || after.At == before.At || after.Size != before.Size || !after.Modified.Equal(before.Modified) {
		t.Errorf("before %+v, after %+v, %v", before, after, err)
	}
}
