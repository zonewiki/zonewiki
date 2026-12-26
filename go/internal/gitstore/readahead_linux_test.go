package gitstore

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// readAheadReference: walk as filepath.WalkDir makes it, what the store's
// own tree walk is held to.
func readAheadReference(s *Store, ctx context.Context, in storage.Scope, page func(p, slug string, d fs.DirEntry) (bool, error)) error {
	w := walker{s: s, ctx: ctx, in: in, page: page}
	err := filepath.WalkDir(s.root, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return w.visit(p, d, err)
		case p == s.root:
			return rootFolder(p, d)
		case d.IsDir():
			if err := ctx.Err(); err != nil {
				return err
			}
			_, err := s.pageAt(in, s.root, p, d)
			return err
		}
		return w.visit(p, d, nil)
	})
	if err == nil && w.skipped != nil {
		return &storage.Skipped{Entries: w.skipped, Folders: w.folders, Pages: w.pages, Unread: w.unread}
	}
	return err
}

// readAheadCores: test with n cores, so with n-1 helpers (n up to
// walkReaders).
func readAheadCores(t *testing.T, n int, test func(t *testing.T)) {
	t.Run(fmt.Sprintf("%d cores", n), func(t *testing.T) {
		defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(n))
		test(t)
	})
}

// readAheadNothingLeft fails where a helper still runs or a folder of the
// wiki's is still open.
func readAheadNothingLeft(t *testing.T, st *Store, after string) {
	t.Helper()
	stacks := make([]byte, 1<<20)
	if stacks = stacks[:runtime.Stack(stacks, true)]; strings.Contains(string(stacks), "readAhead).help(") {
		t.Fatalf("%s: a helper still runs:\n%s", after, stacks)
	}
	fds, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatal(err)
	}
	for _, fd := range fds {
		if to, err := os.Readlink("/proc/self/fd/" + fd.Name()); err == nil && strings.HasPrefix(to, st.root) {
			t.Fatalf("%s: %s is still open", after, to)
		}
	}
}

// readAheadTree fills dir with entries drawn by r, three folders deep: pages,
// folders, links, pipes, folders that can't be listed or looked into, and
// names at the edge of the rules or of the order.
func readAheadTree(t *testing.T, r *rand.Rand, dir, outside string, depth int) {
	t.Helper()
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	names := []string{"a", "a.b", "a-b", "a b", "B", "b", "é", "z\n", "~u", "_x", ".git", "main", "c"}
	r.Shuffle(len(names), func(i, j int) { names[i], names[j] = names[j], names[i] })
	for _, name := range names[:8+r.IntN(len(names)-7)] {
		p := filepath.Join(dir, name)
		switch k := r.IntN(20); {
		case k < 8:
			must(os.WriteFile(p+".md", []byte(strings.Repeat("x", r.IntN(50))), 0o644))
		case k == 8:
			must(os.WriteFile(p, nil, 0o644))
		case k == 9:
			must(os.Symlink(outside, p))
		case k == 10:
			must(os.Symlink(filepath.Join(outside, "secret.md"), p+".md"))
		case k == 11:
			must(syscall.Mkfifo(p+".md", 0o644))
		case k == 12:
			must(os.Mkdir(p+".md", 0o755))
		case depth < 2:
			must(os.Mkdir(p, 0o755))
			readAheadTree(t, r, p, outside, depth+1)
			if mode := map[int]fs.FileMode{13: 0, 14: 0o444}[k]; k < 15 { // can't be listed; its files can't be looked at
				must(os.Chmod(p, mode))
				t.Cleanup(func() { os.Chmod(p, 0o755) })
			}
			if k > 16 && !slices.Contains(names, name+".md") { // a page beside the folder of its name
				must(os.WriteFile(p+".md", []byte("beside"), 0o644))
			}
		}
	}
}

// What the walk hands out, in which order, with which facts, and what it
// says it skipped, is what filepath.WalkDir's walk does, over generated
// trees, ended by page or by its context at any page too; and nothing of
// it is left running or open.
func TestTheReadAheadWalkIsWalkDirs(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.md"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	type way func(*Store, context.Context, storage.Scope, bool, func(p, slug string, d fs.DirEntry) (bool, error)) error
	// seen: what a walk handed out until its page end, where stop has it
	// answer false, or its context ends.
	seen := func(st *Store, walk way, in storage.Scope, facts bool, end int, stop bool) ([]string, error) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		if end == 0 && !stop {
			cancel()
		}
		var got []string
		err := walk(st, ctx, in, facts, func(p, slug string, d fs.DirEntry) (bool, error) {
			line := p + " " + slug + " " + d.Name()
			if facts {
				fi, err := d.Info()
				if err != nil {
					return true, skipEntry{error: err}
				}
				line += fmt.Sprintf(" %+v %v", pageInfo(slug, fi), fi.Mode())
			}
			got = append(got, line)
			if len(got) == end && !stop {
				cancel()
			}
			return len(got) != end || !stop, nil
		})
		return got, err
	}
	reference := func(st *Store, ctx context.Context, in storage.Scope, _ bool, page func(p, slug string, d fs.DirEntry) (bool, error)) error {
		return readAheadReference(st, ctx, in, page)
	}
	for _, cores := range []int{1, 4} {
		readAheadCores(t, cores, func(t *testing.T) {
			pages, skips := 0, 0
			for seed := range uint64(25) {
				st := gitstoreWith(t, storagetest.Rules(), nil)
				readAheadTree(t, rand.New(rand.NewPCG(seed, 1)), st.root, outside, 0)
				for _, in := range []storage.Scope{storage.Whole(), storage.Under("a"), storage.In("b")} {
					for _, facts := range []bool{true, false} {
						all, _ := seen(st, reference, in, facts, -1, true)
						pages += len(all)
						for end := -1; end <= len(all); end++ {
							for _, stop := range []bool{true, false} {
								want, wantErr := seen(st, reference, in, facts, end, stop)
								got, err := seen(st, (*Store).walk, in, facts, end, stop)
								what := fmt.Sprintf("seed %d, %+v, facts %v, end %d, stop %v", seed, in, facts, end, stop)
								if !slices.Equal(got, want) || !reflect.DeepEqual(err, wantErr) && fmt.Sprintf("%#v", err) != fmt.Sprintf("%#v", wantErr) {
									t.Fatalf("%s:\n got %q, %v\nwant %q, %v", what, got, err, want, wantErr)
								}
								if err != nil {
									skips++
								}
							}
						}
						readAheadNothingLeft(t, st, fmt.Sprintf("seed %d", seed))
					}
				}
			}
			if pages < 1000 || skips < 1000 {
				t.Errorf("%d pages and %d walks with an error: the trees show too little", pages, skips)
			}
		})
	}
}

// A folder too deep to be opened is named as filepath.WalkDir's walk names
// it; one in a folder the rules refuse is never come to.
func TestTheReadAheadWalkSkipsWhatIsTooDeep(t *testing.T) {
	t.Parallel()
	st := gitstoreFails(t)
	gitstoreUnlistable(t, st, "main/"+strings.Repeat("e", 100))
	gitstoreUnlistable(t, st, "main/_x")
	none := func(_, _ string, _ fs.DirEntry) (bool, error) { return true, nil }
	want := readAheadReference(st, context.Background(), storage.Whole(), none)
	got := st.walk(context.Background(), storage.Whole(), false, none)
	var skWant, sk *storage.Skipped
	if !errors.As(want, &skWant) || !errors.As(got, &sk) || len(sk.Folders) != 1 || !errors.Is(got, syscall.ENAMETOOLONG) && !strings.Contains(sk.Entries[0], "file name too long") {
		t.Errorf("%v; want as %v", got, want)
	}
}

// The wiki's folder whose listing fails halfway is the error, never fewer
// pages; a folder below it is skipped and named.
func TestTheReadAheadWalkFailsWithItsTop(t *testing.T) {
	t.Parallel()
	st := gitstoreFails(t)
	for rel, skipped := range map[string]int{".": 0, "main": 1} {
		w := walker{s: st, ctx: context.Background(), in: storage.Whole(), ahead: &readAhead{read: func(f *walkFolder) { f.err = syscall.EIO }}}
		err := w.folder(&walkFolder{rel: rel, path: filepath.Join(st.root, rel)})
		if len(w.skipped) != skipped || (skipped == 0) != errors.Is(err, syscall.EIO) {
			t.Errorf("%s: %v, skipped %q", rel, err, w.skipped)
		}
	}
}

// What changes below the walk between a folder's listing and its opening:
// a folder swapped for a link is skipped and named, never gone through;
// one that went away is gone; the wiki's folder itself swapped for a link
// or a file is the error.
func TestTheReadAheadWalkMeetsChanges(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.md"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, cores := range []int{1, 4} {
		readAheadCores(t, cores, func(t *testing.T) {
			for _, link := range []bool{true, false} {
				st := gitstoreWith(t, storagetest.Rules(), map[string]string{"a.md": "a", "b/one.md": "1", "c/d/two.md": "2", "e.md": "e"})
				var got []string
				err := st.List(context.Background(), storage.Whole(), func(pi storage.PageInfo) bool {
					if got = append(got, pi.Slug); pi.Slug == "a" {
						for _, dir := range []string{"b", "c"} {
							if err := os.Rename(filepath.Join(st.root, dir), filepath.Join(t.TempDir(), dir)); err != nil {
								t.Fatal(err)
							}
							if link {
								if err := os.Symlink(outside, filepath.Join(st.root, dir)); err != nil {
									t.Fatal(err)
								}
							}
						}
					}
					return true
				})
				if slices.ContainsFunc(got, func(slug string) bool { return strings.Contains(slug, "secret") }) || got[len(got)-1] != "e" {
					t.Errorf("link %v: %q", link, got)
				}
				if sk, ok := storage.SkippedOf(err); link && cores == 1 && (!ok || !slices.Equal(sk.Folders, []string{"b", "c"})) || !link && err != nil {
					t.Errorf("link %v: %v", link, err)
				}
			}
		})
	}
	st := gitstoreFails(t)
	if err := os.Rename(st.root, st.root+"-moved"); err != nil {
		t.Fatal(err)
	}
	for what, put := range map[string]func() error{
		"nothing": func() error { return nil },
		"a link":  func() error { return os.Symlink(outside, st.root) },
		"a file":  func() error { return os.WriteFile(st.root, nil, 0o644) },
	} {
		if err := put(); err != nil {
			t.Fatal(err)
		}
		want := map[bool]error{true: fs.ErrNotExist, false: syscall.ENOTDIR}[what == "nothing"]
		if err := st.List(context.Background(), storage.Whole(), func(pi storage.PageInfo) bool { t.Errorf("%s: %s", what, pi.Slug); return true }); !errors.Is(err, want) {
			t.Errorf("%s in the wiki's place: %v; want %v", what, err, want)
		}
		os.Remove(st.root)
	}
}

// A panic in page leaves no helper and no open folder.
func TestTheReadAheadWalkEndsWithAPanic(t *testing.T) {
	files := map[string]string{}
	for i := range 200 {
		files[layouttest.Space(fmt.Sprintf("s%d", i%40), fmt.Sprintf("p%d.md", i))] = "p"
	}
	st := gitstoreWith(t, storagetest.Rules(), files)
	readAheadCores(t, 4, func(t *testing.T) {
		func() {
			defer func() {
				if recover() == nil {
					t.Error("no panic came through")
				}
			}()
			_ = st.List(context.Background(), storage.Whole(), func(storage.PageInfo) bool { panic("page") })
		}()
		readAheadNothingLeft(t, st, "a panic")
	})
}

// The helpers read no more than walkAhead folders the walk hasn't come to,
// walkReaders-1 at a time, each folder once; with one core none runs.
func TestTheReadAheadIsBounded(t *testing.T) {
	for _, cores := range []int{1, 2, 16} {
		readAheadCores(t, cores, func(t *testing.T) {
			var reads, now, most atomic.Int32
			a := &readAhead{read: func(f *walkFolder) {
				if n := now.Add(1); n > most.Load() {
					most.Store(n)
				}
				reads.Add(1)
				f.entries = []fs.DirEntry{&looked{}}
				now.Add(-1)
			}}
			a.more.L = &a.mu
			var subs []*walkFolder
			for i := range 100 {
				subs = append(subs, &walkFolder{rel: fmt.Sprint(i), read: make(chan struct{})})
			}
			a.add(subs)
			ahead := int32(walkAhead)
			if cores == 1 {
				ahead = 0
			}
			for end := time.Now().Add(10 * time.Second); reads.Load() < ahead && time.Now().Before(end); {
				time.Sleep(time.Millisecond)
			}
			time.Sleep(20 * time.Millisecond) // one more would be read by now
			if got := reads.Load(); got != ahead || a.helpers != min(cores, walkReaders)-1 {
				t.Errorf("%d folders read ahead by %d helpers; want %d by %d", got, a.helpers, ahead, min(cores, walkReaders)-1)
			}
			for _, f := range subs {
				if entries, err := a.take(f); len(entries) != 1 || err != nil || f.entries != nil {
					t.Fatalf("folder %s: %v, %v", f.rel, entries, err)
				}
			}
			a.end(func() {})
			if reads.Load() != 100 || a.taken != 0 || most.Load() > walkReaders {
				t.Errorf("%d reads of 100 folders, %d at once, %d left", reads.Load(), most.Load(), a.taken)
			}
		})
	}
}

// An entry looked at in its open folder has os.Lstat's facts.
func TestLookerHasLstatsFacts(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := errors.Join(os.WriteFile(filepath.Join(dir, "f"), []byte("abc"), 0o640), os.Mkdir(filepath.Join(dir, "d"), 0o750),
		os.Symlink("f", filepath.Join(dir, "l")), os.Symlink("gone", filepath.Join(dir, "dangling"))); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	entries, err := f.ReadDir(-1)
	if err != nil || len(entries) != 4 {
		t.Fatal(entries, err)
	}
	look := looker(f)
	for _, d := range entries {
		want, err := os.Lstat(filepath.Join(dir, d.Name()))
		if err != nil {
			t.Fatal(err)
		}
		got, err := look(d)
		if err != nil || got.Name() != want.Name() || got.Size() != want.Size() || got.Mode() != want.Mode() || !got.ModTime().Equal(want.ModTime()) ||
			got.IsDir() != want.IsDir() || !reflect.DeepEqual(got.Sys(), want.Sys()) {
			t.Errorf("%s: %+v, %v; want %+v", d.Name(), got, err, want)
		}
	}
	if err := os.Remove(filepath.Join(dir, "f")); err != nil {
		t.Fatal(err)
	}
	for _, d := range entries {
		if _, err := look(d); d.Name() == "f" && !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("a file gone: %v", err)
		}
	}
}
