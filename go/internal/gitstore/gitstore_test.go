package gitstore

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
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
	st, err := Open(dir, rules, Options{})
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
	}, func(t *testing.T, st storage.Pages, rel string) { gitstoreUnlistable(t, st.(*Store), rel) })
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

// gitstoreFilesFailing: the file rel in st's wiki, its folder made
// unreadable (gitstoreLocked): neither it nor its facts can be read.
func gitstoreFilesFailing(t *testing.T, st *Store, rel string) {
	t.Helper()
	p := filepath.Join(st.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("locked"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitstoreLocked(t, st, filepath.ToSlash(filepath.Dir(rel)))
}

// gitstoreLocked: the folder rel of st's wiki made unreadable (mode 0,
// put back at the test's end); skips the test where the process reads it
// still (root, unless it dropped DAC_OVERRIDE and DAC_READ_SEARCH).
func gitstoreLocked(t *testing.T, st *Store, rel string) {
	t.Helper()
	p := filepath.Join(st.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(p, 0o700) })
	if _, err := os.ReadDir(p); err == nil {
		t.Skip("the process reads what it may not (root): drop DAC_OVERRIDE and DAC_READ_SEARCH")
	}
}

// A folder the server may not read (as a user that isn't root) fails
// every listing that covers it, where the name rules accept the folder; a
// folder they refuse (lost+found at the wiki's top, where a mount puts
// it, which is root's; _x; .git) is never read, so it fails none. The contract holds
// the same with a failure root can't get around (gitstoreUnlistable).
func TestGitstoreListsPastOnlyTheFoldersItWouldNotList(t *testing.T) {
	t.Parallel()
	st := gitstoreFails(t)
	ctx := context.Background()
	for _, rel := range []string{"lost+found", "_x", ".git"} {
		gitstoreLocked(t, st, rel)
	}
	if err := st.Names(ctx, storage.Whole(), func(string) bool { return true }); err != nil {
		t.Errorf("Names past folders the rules refuse: %v", err)
	}
	if got, err := st.Folders(ctx, ""); err != nil || !slices.Equal(got, []string{"notes"}) {
		t.Errorf("Folders(\"\") past folders the rules refuse: %q, %v", got, err)
	}
	gitstoreLocked(t, st, "notes/locked")
	if err := st.Names(ctx, storage.Whole(), func(string) bool { return true }); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Names over a folder it can't read: %v", err)
	}
	if got, err := st.Folders(ctx, "notes"); err == nil {
		t.Errorf("Folders(\"notes\") over a folder it can't read: %q", got)
	}
}

// lost+found is the file system's only at the wiki's top: below it, it is
// a folder like any other, its pages listed and read, and one that can't
// be listed an error, never "none" (gitstoreUnlistable: root too).
func TestGitstoreTakesLostFoundBelowTheTopAsAFolder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"notes/lost+found/p.md": "# P\n", "lost+found/q.md": "# Q\n"})
	var names []string
	if err := st.Names(ctx, storage.Whole(), func(slug string) bool { names = append(names, slug); return true }); err != nil || !slices.Equal(names, []string{"notes/lost+found/p"}) {
		t.Errorf("Names: %q, %v", names, err)
	}
	if text, _, err := st.Read(ctx, "notes/lost+found/p"); err != nil || text != "# P\n" {
		t.Errorf("Read: %q, %v", text, err)
	}
	if _, _, err := st.Read(ctx, "lost+found/q"); !errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Read at the top's lost+found: %v", err)
	}
	if got, err := st.Folders(ctx, "notes"); err != nil || !slices.Equal(got, []string{"notes/lost+found"}) {
		t.Errorf("Folders(\"notes\"): %q, %v", got, err)
	}
	gitstoreUnlistable(t, st, "notes/lost+found/locked")
	if err := st.Names(ctx, storage.Whole(), func(string) bool { return true }); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Names over notes/lost+found that can't be listed: %v", err)
	}
	if got, err := st.Folders(ctx, "notes/lost+found"); err == nil {
		t.Errorf("Folders(\"notes/lost+found\") over a folder it can't list: %q", got)
	}
}

// A page's file that is no file fails Read and Stat with an error that is
// not ErrNotExist (it may be a page that can't be read now); a listing
// that meets a page's name on something that is no file fails too, rather
// than reading it (a pipe would wait). A path through a file (ENOTDIR) is
// no page: not there, as /page/<file>/x was before the store. Root gets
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
	for _, slug := range []string{"notes/file/x", "notes/file/x/y"} {
		if _, _, err := st.Read(ctx, slug); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Read(%q) through a file: %v", slug, err)
		}
		if there, err := storage.Exists(ctx, st, slug); there || err != nil {
			t.Errorf("Exists(%q) through a file: %v, %v", slug, there, err)
		}
	}
	for _, slug := range []string{"notes/dir"} {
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
	// Which can be no page's file says so: a folder, a file on the way.
	for slug, want := range map[string]error{"notes/dir": syscall.EISDIR, "notes/file/x": syscall.ENOTDIR} {
		if _, _, err := st.Read(ctx, slug); !errors.Is(err, want) {
			t.Errorf("Read(%q): %v, not %v", slug, err, want)
		}
	}
	// And so does the open, where a folder took the file's place after
	// Read's look at it (here asked straight).
	if _, _, err := st.readFile("notes/dir"); !errors.Is(err, syscall.EISDIR) {
		t.Errorf("readFile of a folder: %v, not %v", err, syscall.EISDIR)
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
	for _, rel := range []string{"x.md", "sub/y.md", "sub/deeper/z.md"} {
		p := filepath.Join(outside, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("# X\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"index.md": "# Home\n", "notes/a.md": "# A\n", "notes/deep/b.md": "# B\n",
		"spaces/ops/plans/p.md": "# P\n"})
	links := map[string]string{"linked": outside, "notes/l.md": filepath.Join(outside, "x.md"), "notes/broken.md": filepath.Join(outside, "none.md"),
		"spaces/dev": filepath.Join(st.root, "notes"), "notes/inner": outside, "spaces/other": filepath.Join(st.root, "spaces", "ops")}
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
	for _, slug := range []string{"linked/x", "linked/sub/y", "notes/l", "notes/broken", "notes/inner/sub/y", "spaces/dev/a", "spaces/dev/deep/b", "spaces/other/plans/p"} {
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
	if want := []string{"index", "notes/a", "notes/deep/b", "spaces/ops/plans/p"}; !slices.Equal(got, want) {
		t.Errorf("Names: %q, want %q", got, want)
	}
	for under, want := range map[string][]string{"": {"notes", "spaces"}, "notes": {"notes/deep"}, "spaces": {"spaces/ops"},
		"linked": nil, "linked/sub": nil, "notes/inner": nil, "notes/inner/sub": nil, "spaces/dev": nil, "spaces/other": nil} {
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

// Open refuses a store without a page rule, a folder that isn't one and
// one whose links can't be followed; a wiki's folder reached through a
// link is the folder it leads to. It walks nothing.
func TestGitstoreOpensOnlyAFolderWithRules(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if _, err := Open(dir, storage.NameRules{}, Options{}); err == nil {
		t.Error("opened without a page rule")
	}
	if _, err := Open(filepath.Join(dir, "none"), storagetest.Rules(), Options{}); err == nil {
		t.Error("opened a folder that isn't there")
	}
	f := filepath.Join(dir, "f")
	if err := os.WriteFile(f, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(f, storagetest.Rules(), Options{}); err == nil {
		t.Error("opened a file")
	}
	loop := filepath.Join(dir, "loop")
	if err := os.Symlink("loop", loop); err != nil {
		t.Fatal(err)
	}
	if st, err := Open(filepath.Join(loop, "wiki"), storagetest.Rules(), Options{}); err == nil {
		t.Errorf("opened a folder whose links can't be followed, at %s", st.root)
	}
	wiki := filepath.Join(dir, "wiki")
	if err := os.MkdirAll(filepath.Join(wiki, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wiki, "notes", "a.md"), []byte("# A\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(wiki, filepath.Join(dir, "current")); err != nil {
		t.Fatal(err)
	}
	st, err := Open(filepath.Join(dir, "current"), storagetest.Rules(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.Read(context.Background(), "notes/a"); err != nil {
		t.Errorf("a page of a wiki opened through a link: %v", err)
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

// A listing skips an entry it can't read (a page's name on a socket, a
// folder below the top no one can list) and hands out every other page,
// naming what it skipped (storage.Skipped: the page by its slug, the
// folder by its path): a list shown keeps them, a decision on the whole
// refuses. A listing that fails as a whole (its context ended) is that
// error, never a Skipped.
func TestGitstoreListingsSkipWhatTheyCantRead(t *testing.T) {
	t.Parallel()
	st := gitstoreFails(t)
	gitstoreUnlistable(t, st, "notes/locked")
	l, err := net.Listen("unix", filepath.Join(st.root, "notes", "s.md"))
	if err != nil {
		t.Skipf("no unix socket: %v", err)
	}
	defer l.Close()
	listings := map[string]func(context.Context, func(string) bool) error{
		"Names": func(ctx context.Context, see func(string) bool) error { return st.Names(ctx, storage.Whole(), see) },
		"List": func(ctx context.Context, see func(string) bool) error {
			return st.List(ctx, storage.Whole(), func(pi storage.PageInfo) bool { return see(pi.Slug) })
		},
		"Texts": func(ctx context.Context, see func(string) bool) error {
			return st.Texts(ctx, storage.Whole(), func(pi storage.PageInfo, _ string) bool { return see(pi.Slug) })
		},
	}
	for name, list := range listings {
		var got []string
		err := list(context.Background(), func(slug string) bool { got = append(got, slug); return true })
		var sk *storage.Skipped
		if !errors.As(err, &sk) || len(sk.Entries) != 2 || !slices.Equal(sk.Pages, []string{"notes/s"}) || len(sk.Folders) != 1 {
			t.Errorf("%s past a socket and a folder it can't list: %v", name, err)
		}
		if slices.Sort(got); !slices.Equal(got, []string{"index", "notes/a"}) {
			t.Errorf("%s handed out %q", name, got)
		}
		ended, cancel := context.WithCancel(context.Background())
		cancel()
		if err := list(ended, func(string) bool { return true }); !errors.Is(err, context.Canceled) || storage.OnlySkipped(err) {
			t.Errorf("%s of an ended request: %v", name, err)
		}
	}
}

// Taken goes through each folder on the way in any case, and a folder it
// can't list is the error, never "not taken" (access's FolderLies reads it
// as taken).
func TestGitstoreTakenFailsWhereAFolderCantBeListed(t *testing.T) {
	t.Parallel()
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"spaces/~/Alice/p.md": "# P\n"})
	ctx := context.Background()
	if taken, err := st.Taken(ctx, "spaces/~/alice"); err != nil || !taken {
		t.Fatalf("Alice in another case: %v, %v", taken, err)
	}
	gitstoreUnlistable(t, st, "spaces/~/bob")
	deep := "spaces/~/bob" + strings.Repeat("/"+strings.Repeat("d", 250), 20) + "/x"
	if taken, err := st.Taken(ctx, deep); err == nil {
		t.Errorf("past a folder it can't list: %v and no error", taken)
	}
}
