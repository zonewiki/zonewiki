package gitstore

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// gitAsideFailing: st's placing of the file named base refused (failAt
// "write"), as the disk would.
func gitAsideFailing(st *Store, base string) {
	st.failAt = func(what, path string) error {
		if what == "write" && filepath.Base(path) == base {
			return errors.New("the disk refused")
		}
		return nil
	}
}

// gitAsideUnwritable: dir made read-only for the test's span; the test
// skipped where that keeps nobody from writing in it (root with
// CAP_DAC_OVERRIDE).
func gitAsideUnwritable(t *testing.T, dir string) {
	t.Helper()
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	probe := filepath.Join(dir, "probe")
	if err := os.WriteFile(probe, nil, 0o644); err == nil {
		os.Remove(probe)
		t.Skip("a read-only folder keeps nobody out here (root?)")
	}
}

// gitAsideLeft: what .zone/aside holds (each landing's folder), none
// where it isn't there.
func gitAsideLeft(t *testing.T, st *Store) []string {
	t.Helper()
	es, err := os.ReadDir(filepath.Join(st.root, ".zone", "aside"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	var names []string
	for _, e := range es {
		names = append(names, e.Name())
	}
	return names
}

// A take-back after the second write fails gives the first file back its
// own inode and bytes (set aside, not read and written anew), and the
// landing's aside folder is gone after.
func TestGitstoreLandTakeBackKeepsTheOldInode(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"a.md": "# A\n", "_assets/x.png": "png", "b.md": "# B\n"})
	var was []fs.FileInfo
	for _, rel := range []string{"a.md", "_assets/x.png"} {
		info, err := os.Lstat(filepath.Join(st.root, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		was = append(was, info)
	}
	gitAsideFailing(st, "b.md")
	body := func(w io.Writer) error { _, err := io.WriteString(w, "new"); return err }
	if _, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "a.md", Text: storagetest.Text("A2")}, {Rel: "_assets/x.png", Body: body, Size: 3}, {Rel: "b.md", Text: storagetest.Text("B2")},
	}}); err == nil || pagefiles.WrittenAnyway(err) {
		t.Fatalf("%v: want the write's error", err)
	}
	for i, rel := range []string{"a.md", "_assets/x.png"} {
		p := filepath.Join(st.root, filepath.FromSlash(rel))
		info, err := os.Lstat(p)
		if b, _ := os.ReadFile(p); err != nil || !os.SameFile(info, was[i]) || string(b) != map[string]string{"a.md": "# A\n", "_assets/x.png": "png"}[rel] {
			t.Errorf("%s: %q, %v, same inode %v", rel, b, err, err == nil && os.SameFile(info, was[i]))
		}
	}
	if left := gitAsideLeft(t, st); len(left) != 0 {
		t.Errorf(".zone/aside holds %q", left)
	}
}

// A removal of a link removes the link, not what it points to; where the
// landing is taken back, the link is made again, as the link it was.
func TestGitstoreLandRemovesALinkNotItsTarget(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"index.md": "# Home\n", "_assets/x.png": "png"})
	out := filepath.Join(t.TempDir(), "target.png")
	if err := os.WriteFile(out, []byte("theirs"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(st.root, "_assets", "l.png")
	if err := os.Symlink(out, link); err != nil {
		t.Fatal(err)
	}
	gitAsideFailing(st, "fails.md")
	ws := []storage.Write{{Rel: "_assets/l.png"}, {Rel: "fails.md", Text: storagetest.Text("F")}}
	if _, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: ws}); err == nil || pagefiles.WrittenAnyway(err) {
		t.Fatalf("%v: want the write's error", err)
	}
	if to, err := os.Readlink(link); err != nil || to != out {
		t.Errorf("after the take-back the link points to %q, %v", to, err)
	}
	st.failAt = nil
	if d, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: ws[:1]}); err != nil || !slices.Equal(d.Written, []string{"_assets/l.png"}) {
		t.Fatalf("%+v, %v; want the link removed", d, err)
	}
	if _, err := os.Lstat(link); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the link: %v", err)
	}
	if b, err := os.ReadFile(out); err != nil || string(b) != "theirs" {
		t.Errorf("its target: %q, %v", b, err)
	}
}

// A removal may name a clean rel the rules refuse (a hand file in a "_"
// folder) and lands; reading it and writing it stay refused, and so does
// a removal through a link on the way.
func TestGitstoreLandRemovesARelTheRulesRefuse(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"index.md": "# Home\n", "place/_x/hand.pdf": "pdf", "place/keep.md": "k"})
	ctx := context.Background()
	if d, err := st.Land(ctx, storage.Landing{Writes: []storage.Write{{Rel: "place/_x/hand.pdf", Text: storagetest.Text("x")}}}); !errors.Is(err, storage.ErrBadName) {
		t.Errorf("a write of it: %+v, %v; want ErrBadName", d, err)
	}
	if _, err := st.Files().Stat(ctx, "place/_x/hand.pdf"); err == nil {
		t.Error("a read of it: no error; want refused")
	}
	out := t.TempDir()
	if err := os.WriteFile(filepath.Join(out, "hand.pdf"), []byte("theirs"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, filepath.Join(st.root, "place", "_l")); err != nil {
		t.Fatal(err)
	}
	if d, err := st.Land(ctx, storage.Landing{Writes: []storage.Write{{Rel: "place/_l/hand.pdf"}}}); !errors.Is(err, storage.ErrBadName) {
		t.Errorf("a removal through a link: %+v, %v; want ErrBadName", d, err)
	}
	info, err := os.Lstat(filepath.Join(st.root, "place", "_x", "hand.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	d, err := st.Land(ctx, storage.Landing{User: "alice", Message: "m", Writes: []storage.Write{{Rel: "place/_x/hand.pdf"}},
		Expect: []storage.Expect{{Rel: "place/_x/hand.pdf", At: storage.FileStamp(info)}}})
	if err != nil || d.Version == "" || !slices.Equal(d.Changed, []string{"place/_x/hand.pdf"}) {
		t.Errorf("%+v, %v; want the removal committed", d, err)
	}
	if b, err := os.ReadFile(filepath.Join(out, "hand.pdf")); err != nil || string(b) != "theirs" {
		t.Errorf("behind the link: %q, %v", b, err)
	}
}

// A removal of a file git doesn't track lands, and a failed git ls-files
// refuses a removal before anything is removed (never "none tracked").
func TestGitstoreLandRemovesAnUntrackedFile(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"index.md": "# Home\n"})
	for _, rel := range []string{"notes/x.pdf", "_assets/y.png"} {
		p := filepath.Join(st.root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("hand"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	failing := st.With(st.opts)
	failing.opts.Git = gitLandAltered{st.opts.Git, func(args []string, r gitrepo.Result) gitrepo.Result {
		if slices.Contains(args, "ls-files") {
			return gitrepo.Result{Code: 128, Stderr: "index file corrupt"}
		}
		return r
	}}
	l := storage.Landing{User: "alice", Message: "m", Writes: []storage.Write{{Rel: "notes/x.pdf"}, {Rel: "index.md", Text: storagetest.Text("x")}}}
	if d, err := failing.Land(context.Background(), l); err == nil || pagefiles.WrittenAnyway(err) || len(d.Written) != 0 {
		t.Errorf("ls-files failing: %+v, %v; want refused, nothing written", d, err)
	}
	if _, err := os.Stat(filepath.Join(st.root, "notes", "x.pdf")); err != nil {
		t.Errorf("removed though refused: %v", err)
	}
	l.Writes = append(l.Writes, storage.Write{Rel: "_assets/y.png"})
	if d, err := st.Land(context.Background(), l); err != nil || d.Version == "" || !slices.Equal(d.Changed, []string{"index.md"}) {
		t.Errorf("%+v, %v; want landed, index.md alone in the version", d, err)
	}
}

// An overwrite whose old file can't be set aside (.zone/aside not
// writable) refuses the landing before anything is placed: what it held
// could never be put back.
func TestGitstoreLandRefusesWhereItCantSetAside(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"index.md": "# Home\n", "p.md": "# P\n"})
	aside := filepath.Join(st.root, ".zone", "aside")
	if err := os.MkdirAll(aside, 0o755); err != nil {
		t.Fatal(err)
	}
	gitAsideUnwritable(t, aside)
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "index.md", Text: storagetest.Text("x")}, {Rel: "p.md", Text: storagetest.Text("y")},
	}})
	if !errors.Is(err, fs.ErrPermission) || pagefiles.WrittenAnyway(err) || len(d.Written) != 0 {
		t.Errorf("%+v, %v: want the set-aside's error, nothing written", d, err)
	}
	os.Chmod(aside, 0o755)
	if now := gitLandFiles(t, st); now["index.md"] != "# Home\n" || now["p.md"] != "# P\n" {
		t.Errorf("written though refused: %q", now)
	}
}

// A take-back that can't put a removed file back (its aside folder made
// unwritable as the next write fails) says so: ErrTakeBack naming the
// removed rel, never success or "nothing written"; the aside is kept,
// its folder renamed kept-<n> (which the start's sweep leaves) and named
// in the error.
func TestGitstoreLandSaysARemovalItCouldntPutBack(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"index.md": "# Home\n", "r.md": "# R\n"})
	var dir string
	st.failAt = func(what, path string) error {
		if what != "write" || filepath.Base(path) != "fails.md" {
			return nil
		}
		ds, _ := filepath.Glob(filepath.Join(st.root, ".zone", "aside", "*"))
		if len(ds) == 1 {
			dir = ds[0]
			gitAsideUnwritable(t, dir)
		}
		return errors.New("the disk refused")
	}
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "r.md"}, {Rel: "fails.md", Text: storagetest.Text("F")}}})
	if !errors.Is(err, storage.ErrTakeBack) || !slices.Equal(d.Written, []string{"r.md"}) {
		t.Errorf("%+v, %v; want ErrTakeBack naming r.md", d, err)
	}
	kept := gitAsideKept(t, st, dir, err)
	os.Chmod(kept, 0o755)
	if b, err := os.ReadFile(filepath.Join(kept, "0")); err != nil || string(b) != "# R\n" {
		t.Errorf("the aside of r.md: %q, %v; want kept", b, err)
	}
}

// gitAsideKept: the folder kept-<n> a failed take-back made of the
// landing's aside folder dir (.zone/aside/<n>), its only entry, which err
// names.
func gitAsideKept(t *testing.T, st *Store, dir string, err error) string {
	t.Helper()
	kept := filepath.Join(st.root, ".zone", "aside", "kept-"+filepath.Base(dir))
	if left := gitAsideLeft(t, st); dir == "" || !slices.Equal(left, []string{filepath.Base(kept)}) {
		t.Errorf(".zone/aside holds %q; want only %s", left, filepath.Base(kept))
	}
	if err == nil || !strings.Contains(err.Error(), kept) {
		t.Errorf("%v; want it to name %s", err, kept)
	}
	return kept
}

// A take-back whose copy back fails (.zone on another file system: the
// removed file was copied aside; its folder made unwritable as the next
// write fails) names the kept aside folder too, as one whose undo the
// test refuses (backFault) does.
func TestGitstoreLandNamesTheKeptAsideWhereACopyBackFails(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"index.md": "# Home\n", "sub/r.md": "# R\n"})
	other, err := os.MkdirTemp("/dev/shm", "zone-aside-")
	if err != nil {
		t.Skip("no /dev/shm here:", err)
	}
	t.Cleanup(func() { os.RemoveAll(other) })
	var a, b syscall.Stat_t
	if syscall.Stat(other, &a) != nil || syscall.Stat(st.root, &b) != nil || a.Dev == b.Dev {
		t.Skip("/dev/shm is the wiki's file system here")
	}
	if err := os.Symlink(other, filepath.Join(st.root, ".zone")); err != nil {
		t.Fatal(err)
	}
	var dir string
	st.failAt = func(what, path string) error {
		if what != "write" || filepath.Base(path) != "fails.md" {
			return nil
		}
		ds, _ := filepath.Glob(filepath.Join(st.root, ".zone", "aside", "*"))
		dir = strings.Join(ds, "")
		gitAsideUnwritable(t, filepath.Join(st.root, "sub"))
		return errors.New("the disk refused")
	}
	_, err = st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "sub/r.md"}, {Rel: "fails.md", Text: storagetest.Text("F")}}})
	if !errors.Is(err, storage.ErrTakeBack) {
		t.Errorf("%v; want ErrTakeBack", err)
	}
	gitAsideKept(t, st, dir, err)
	os.RemoveAll(filepath.Join(st.root, ".zone", "aside"))
	st.failAt = func(what, path string) error {
		if what == "back" || filepath.Base(path) == "fails.md" {
			dir = strings.Join(gitAsideLeft(t, st), "")
			return errors.New("the disk refused")
		}
		return nil
	}
	_, err = st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "index.md", Text: storagetest.Text("H2")}, {Rel: "fails.md", Text: storagetest.Text("F")}}})
	gitAsideKept(t, st, filepath.Join(st.root, ".zone", "aside", dir), err)
}

// The folders a removal empties go, up to the deepest one in which a
// write of the landing still has something, never the top.
func TestGitstoreLandTakesAwayTheFoldersARemovalEmptied(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"index.md": "# Home\n", "a/b/c/x.md": "x", "a/y/z.png": "z", "top.md": "t"})
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "a/b/c/x.md"}, {Rel: "a/y/z.png"}, {Rel: "a/n.md", Text: storagetest.Text("n")}}})
	if err != nil || d.Version == "" {
		t.Fatalf("%+v, %v", d, err)
	}
	files := gitLandFiles(t, st)
	for _, gone := range []string{"a/b/", "a/b/c/", "a/y/"} {
		if _, ok := files[gone]; ok {
			t.Errorf("%s left: %q", gone, files)
		}
	}
	if files["a/n.md"] != "n" {
		t.Errorf("a/n.md: %q", files)
	}
	if _, err := st.Land(context.Background(), storage.Landing{Writes: []storage.Write{{Rel: "top.md"}, {Rel: "index.md"}, {Rel: "a/n.md"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(st.root); err != nil {
		t.Errorf("the top: %v", err)
	}
}

// The folders a move's From empties go as a removal's do: from the
// From's folder up while one is empty, never the top; a folder with
// something else in it stays.
func TestGitstoreLandTakesAwayTheFoldersAMoveEmptied(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"index.md": "# Home\n", "a/b/x.png": "x", "k/l/y.png": "y", "k/z.md": "z"})
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "n/x.png", From: "a/b/x.png"}, {Rel: "n/y.png", From: "k/l/y.png"}}})
	if err != nil || d.Version == "" {
		t.Fatalf("%+v, %v", d, err)
	}
	for _, gone := range []string{"a/b", "a", "k/l"} {
		if _, err := os.Lstat(filepath.Join(st.root, gone)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: %v, want gone", gone, err)
		}
	}
	files := gitLandFiles(t, st)
	if files["n/x.png"] != "x" || files["n/y.png"] != "y" || files["k/z.md"] != "z" {
		t.Errorf("%q", files)
	}
}

// A MayFail text whose staging fails (its folder read-only) fails alone,
// as a MayFail Body does: the rest lands.
func TestGitstoreLandAMayFailTextFailingAtStagingFailsAlone(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"index.md": "# Home\n", "locked/a.md": "# A\n"})
	gitAsideUnwritable(t, filepath.Join(st.root, "locked"))
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "m", Writes: []storage.Write{
		{Rel: "locked/b.md", Text: storagetest.Text("b"), MayFail: true}, {Rel: "n.md", Text: storagetest.Text("n")}}})
	if err != nil || !slices.Equal(d.Written, []string{"n.md"}) || len(d.Failed) != 1 || d.Failed[0].Rel != "locked/b.md" {
		t.Errorf("%+v, %v; want n.md written, locked/b.md failed alone", d, err)
	}
}

// Where .zone lies on another file system than the wiki's files (EXDEV:
// no link, no rename), the old files are copied aside as a stream and
// copied back: an overwrite and a removal taken back hold their bytes.
func TestGitstoreLandSetsAsideAcrossFileSystems(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"index.md": "# Home\n", "a.md": "# A\n", "r.md": "# R\n"})
	other, err := os.MkdirTemp("/dev/shm", "zone-aside-")
	if err != nil {
		t.Skip("no /dev/shm here:", err)
	}
	t.Cleanup(func() { os.RemoveAll(other) })
	var a, b syscall.Stat_t
	if syscall.Stat(other, &a) != nil || syscall.Stat(st.root, &b) != nil || a.Dev == b.Dev {
		t.Skip("/dev/shm is the wiki's file system here")
	}
	if err := os.Symlink(other, filepath.Join(st.root, ".zone")); err != nil {
		t.Fatal(err)
	}
	gitAsideFailing(st, "fails.md")
	if _, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "a.md", Text: storagetest.Text("A2")}, {Rel: "r.md"}, {Rel: "fails.md", Text: storagetest.Text("F")}}}); err == nil || pagefiles.WrittenAnyway(err) {
		t.Fatalf("%v: want the write's error, all taken back", err)
	}
	for rel, want := range map[string]string{"a.md": "# A\n", "r.md": "# R\n"} {
		if b, err := os.ReadFile(filepath.Join(st.root, rel)); err != nil || string(b) != want {
			t.Errorf("%s: %q, %v", rel, b, err)
		}
	}
}

// An overwrite of a 200 MB file costs its take-back no memory of its
// size: the old file is set aside, never read whole (measured against a
// write of as many bytes to a new rel). Not parallel: TotalAlloc is the
// process's.
func TestGitstoreLandOverwritesABigFileInLittleMemory(t *testing.T) {
	if testing.Short() {
		t.Skip("200 MB")
	}
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"index.md": "# Home\n"})
	st = st.With(Options{NoHistory: true})
	const size = 200 << 20
	zeros := make([]byte, 32<<10)
	body := func(w io.Writer) error {
		for left := size; left > 0; left -= len(zeros) {
			if _, err := w.Write(zeros); err != nil {
				return err
			}
		}
		return nil
	}
	alloc := func(rel string) uint64 {
		var m0, m1 runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&m0)
		if _, err := st.Land(context.Background(), storage.Landing{Writes: []storage.Write{{Rel: rel, Body: body, Size: size}}}); err != nil {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&m1)
		return m1.TotalAlloc - m0.TotalAlloc
	}
	fresh := alloc("_assets/big.bin")
	over := alloc("_assets/big.bin")
	if over > fresh+1<<20 {
		t.Errorf("the overwrite allocated %d bytes, a new file %d: the take-back costs %d", over, fresh, over-fresh)
	}
	if info, err := os.Stat(filepath.Join(st.root, "_assets", "big.bin")); err != nil || info.Size() != size {
		t.Errorf("big.bin: %v", err)
	}
	if left := gitAsideLeft(t, st); len(left) != 0 {
		t.Errorf(".zone/aside holds %q", left)
	}
}

// A removal names a file or a link, never a folder: one of a folder (with
// files in it) is refused before anything is placed, its files kept (the
// set-aside would move the whole folder aside, and its end take it away).
func TestGitstoreLandRefusesARemovalOfAFolder(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"index.md": "# Home\n", "notes/a.md": "# A\n"})
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{{Rel: "notes"}, {Rel: "index.md", Text: storagetest.Text("x")}}})
	if !errors.Is(err, fs.ErrExist) || len(d.Written) != 0 {
		t.Errorf("%+v, %v; want refused, a folder", d, err)
	}
	if now := gitLandFiles(t, st); now["notes/a.md"] != "# A\n" || now["index.md"] != "# Home\n" {
		t.Errorf("after: %q", now)
	}
}

// The set-aside's copies (another file system) keep a file's bytes and a
// link's target, and refuse what is neither; its comparison tells the
// same bytes or target from others, and a file it can't read from one
// that holds the same.
func TestGitstoreAsideCopiesAndCompares(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	write := func(name, text string) {
		if err := os.WriteFile(at(name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a", "same bytes")
	write("other", "same bytez")
	write("short", "same")
	if err := os.Symlink("a", at("l")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("other", at("l2")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(at("fifo"), 0o644); err != nil {
		t.Fatal(err)
	}
	for from, to := range map[string]string{"a": "a.copy", "l": "l.copy"} {
		if err := asideCopy(at(from), at(to)); err != nil || !asideSame(at(from), at(to)) {
			t.Errorf("%s copied: %v, same %v", from, err, asideSame(at(from), at(to)))
		}
	}
	if err := asideCopy(at("fifo"), at("fifo.copy")); err == nil {
		t.Error("a fifo copied aside")
	}
	if err := asideCopy(at("gone"), at("gone.copy")); err == nil {
		t.Error("nothing copied aside without an error")
	}
	for _, pair := range [][2]string{{"a", "other"}, {"a", "short"}, {"a", "l"}, {"l", "l2"}, {"fifo", "fifo"}, {"a", "gone"}} {
		if asideSame(at(pair[0]), at(pair[1])) {
			t.Errorf("%s and %s: the same", pair[0], pair[1])
		}
	}
	write("unread", "same bytes")
	gitLandUnreadable(t, at("unread"), 0o200)
	if asideSame(at("a"), at("unread")) || asideSame(at("unread"), at("a")) {
		t.Error("a file it can't read: the same")
	}
	if err := asideCopyBack(at("l.copy"), at("l.back"), false); err != nil || !asideSame(at("l"), at("l.back")) {
		t.Errorf("a link copied back: %v", err)
	}
	if err := asideCopyBack(at("a.copy"), at("other"), false); err != nil || !asideSame(at("a"), at("other")) {
		t.Errorf("a file copied back over another: %v", err)
	}
	if err := asideCopyBack(at("gone"), at("x"), false); err == nil {
		t.Error("nothing copied back without an error")
	}
}
