package gitstore

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// errTakeBackDisk: why a take-back test's last write fails.
var errTakeBackDisk = errors.New("the disk refused")

// appends: a line written into the file at path, its inode kept.
func (h disturbedHand) appends(path string) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	h.must(err)
	_, err = f.WriteString("by hand\n")
	h.must(errors.Join(err, f.Close()))
}

// deletes: the file at path taken away.
func (h disturbedHand) deletes(path string) { h.must(os.Remove(path)) }

// tells: the file at path edited so that only its inode, its size or its
// mtime (by) is another.
func (h disturbedHand) tells(by, path string) {
	st, err := os.Lstat(path)
	h.must(err)
	time.Sleep(20 * time.Millisecond) // past a coarse clock's tick
	switch by {
	case "inode":
		h.must(os.WriteFile(path+".hand", []byte("mew\n"), 0o644))
		h.must(os.Rename(path+".hand", path))
	case "size":
		h.appends(path)
	case "mtime":
		h.must(os.WriteFile(path, []byte("mew\n"), 0o644))
		return
	}
	h.must(os.Chtimes(path, st.ModTime(), st.ModTime()))
}

// takeBackLand: writes landed in st, then main/fails.md, whose placing
// fails with why once hand has edited rel.
func takeBackLand(t *testing.T, st *Store, why error, hand func(disturbedHand, string), rel string, writes ...storage.Write) (storage.Landed, error) {
	t.Helper()
	st.failAt = func(what, path string) error {
		if what != "write" || filepath.Base(path) != "fails.md" {
			return nil
		}
		if hand != nil {
			hand(disturbedHand{t}, filepath.Join(st.root, rel))
		}
		return why
	}
	return st.Land(context.Background(), storage.Landing{User: "alice", Message: "Land",
		Writes: append(slices.Clone(writes), storage.Write{Rel: "main/fails.md", Text: storagetest.Text("F")})})
}

// takeBackKept: the texts in st's kept-<n> folders, sorted; any other folder
// of a landing left, or one kept with nothing in it, fails the test.
func takeBackKept(t *testing.T, st *Store) []string {
	t.Helper()
	var texts []string
	for _, name := range gitAsideLeft(t, st) {
		if !strings.HasPrefix(name, "kept-") {
			t.Errorf(".zone/aside/%s is left", name)
		}
		files, _ := filepath.Glob(filepath.Join(st.root, ".zone", "aside", name, "*"))
		if len(files) == 0 {
			t.Errorf(".zone/aside/%s is kept, though it holds nothing", name)
		}
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			texts = append(texts, string(b))
		}
	}
	slices.Sort(texts)
	return texts
}

// A take-back leaves what a person edited since it was placed: their file
// stays, the old text is in kept-<n>, Written names the rel, all else is as
// it was. A file moved goes back with their edit; one they deleted is put
// back, as no text of theirs is lost.
func TestGitstoreATakeBackLeavesWhatWasEditedSince(t *testing.T) {
	text := storagetest.Text("new\n")
	a, b, r := storage.Write{Rel: "main/a.md", Text: text}, storage.Write{Rel: "main/b.md", Text: text}, storage.Write{Rel: "main/sub/r.md"}
	durable := a
	durable.Durable = true
	const hand = "# Hand!\n"
	for name, c := range map[string]struct {
		writes  []storage.Write
		hand    func(disturbedHand, string)
		rel     string            // whose file is edited
		holds   map[string]string // what differs from before
		written []string
		kept    []string
	}{
		"replaced":                           {[]storage.Write{a, b, r}, disturbedHand.replaces, "main/a.md", map[string]string{"main/a.md": hand}, []string{"main/a.md"}, []string{"# A\n"}},
		"written into":                       {[]storage.Write{a, b, r}, disturbedHand.appends, "main/a.md", map[string]string{"main/a.md": "new\nby hand\n"}, []string{"main/a.md"}, []string{"# A\n"}},
		"a new file edited":                  {[]storage.Write{{Rel: "main/n/n.md", Text: text}, b}, disturbedHand.replaces, "main/n/n.md", map[string]string{"main/n/n.md": hand}, []string{"main/n/n.md"}, nil},
		"a removed file made again":          {[]storage.Write{b, r}, disturbedHand.replaces, "main/sub/r.md", map[string]string{"main/sub/r.md": hand}, []string{"main/sub/r.md"}, []string{"# R\n"}},
		"a file at a move's old name":        {[]storage.Write{{Rel: "main/m.md", From: "main/a.md"}, b}, disturbedHand.replaces, "main/a.md", map[string]string{"main/a.md": hand, "main/m.md": "# A\n"}, []string{"main/m.md", "main/a.md"}, nil},
		"a moved file edited":                {[]storage.Write{{Rel: "main/m.md", From: "main/a.md"}, b}, disturbedHand.replaces, "main/m.md", map[string]string{"main/a.md": hand}, nil, nil},
		"a moved file's new text edited":     {[]storage.Write{{Rel: "main/m.md", From: "main/a.md", Text: text}, b}, disturbedHand.replaces, "main/m.md", map[string]string{"main/a.md": hand}, []string{"main/a.md"}, []string{"# A\n"}},
		"written, then moved and edited":     {[]storage.Write{durable, {Rel: "main/m.md", From: "main/a.md"}}, disturbedHand.replaces, "main/m.md", map[string]string{"main/a.md": hand}, []string{"main/a.md"}, []string{"# A\n"}},
		"one that can't be looked at":        {[]storage.Write{r, b}, disturbedHand.loops, "main/sub/r.md", map[string]string{"main/sub/r.md": "-"}, []string{"main/sub/r.md"}, []string{"# R\n"}},
		"edited, told by its inode alone":    {[]storage.Write{a, b}, func(h disturbedHand, p string) { h.tells("inode", p) }, "main/a.md", map[string]string{"main/a.md": "mew\n"}, []string{"main/a.md"}, []string{"# A\n"}},
		"edited, told by its size alone":     {[]storage.Write{a, b}, func(h disturbedHand, p string) { h.tells("size", p) }, "main/a.md", map[string]string{"main/a.md": "new\nby hand\n"}, []string{"main/a.md"}, []string{"# A\n"}},
		"edited, told by its mtime alone":    {[]storage.Write{a, b}, func(h disturbedHand, p string) { h.tells("mtime", p) }, "main/a.md", map[string]string{"main/a.md": "mew\n"}, []string{"main/a.md"}, []string{"# A\n"}},
		"a removed file's folder taken away": {[]storage.Write{r, b}, func(h disturbedHand, p string) { h.deletes(filepath.Dir(p)) }, "main/sub/r.md", map[string]string{"main/sub/r.md": "-"}, []string{"main/sub/r.md"}, []string{"# R\n"}},
		"a folder where a file was removed":  {[]storage.Write{r, b}, func(h disturbedHand, p string) { h.must(os.Mkdir(p, 0o755)) }, "main/sub/r.md", map[string]string{"main/sub/r.md": "-"}, []string{"main/sub/r.md"}, []string{"# R\n"}},
		"a new one that can't be looked at":  {[]storage.Write{{Rel: "main/n/n.md", Text: text}, b}, disturbedHand.loops, "main/n/n.md", nil, []string{"main/n/n.md"}, nil},
		"deleted by hand":                    {[]storage.Write{a, b}, disturbedHand.deletes, "main/a.md", nil, nil, nil},
		"a new file deleted by hand":         {[]storage.Write{{Rel: "main/n/n.md", Text: text}, b}, disturbedHand.deletes, "main/n/n.md", nil, nil, nil},
		"written twice, nobody's edit":       {[]storage.Write{durable, {Rel: "main/a.md", Text: storagetest.Text("newer\n")}}, nil, "", nil, nil, nil},
		"written, then removed, nobody's":    {[]storage.Write{durable, {Rel: "main/a.md"}}, nil, "", nil, nil, nil},
		"written, then moved, nobody's":      {[]storage.Write{durable, {Rel: "main/m.md", From: "main/a.md", Text: text}}, nil, "", nil, nil, nil},
		"a removal with the same text back":  {[]storage.Write{r, b}, func(h disturbedHand, p string) { h.must(os.WriteFile(p, []byte("# R\n"), 0o644)) }, "main/sub/r.md", nil, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			before := map[string]string{"main/a.md": "# A\n", "main/b.md": "# B\n", "main/sub/r.md": "# R\n"}
			st, drafts := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, before)
			d, err := takeBackLand(t, st, errTakeBackDisk, c.hand, c.rel, c.writes...)
			if !errors.Is(err, errTakeBackDisk) || errors.Is(err, storage.ErrTakeBack) != (c.written != nil) || !slices.Equal(d.Written, c.written) {
				t.Errorf("%+v, %v; want %q left", d, err, c.written)
			}
			for _, rel := range []string{"main/a.md", "main/b.md", "main/sub/r.md", "main/m.md", "main/n/n.md"} {
				want, ok := c.holds[rel]
				if !ok {
					want, ok = before[rel]
				}
				if !ok {
					want = "-"
				}
				got := "-"
				if b, err := os.ReadFile(filepath.Join(st.root, rel)); err == nil {
					got = string(b)
				}
				if got != want {
					t.Errorf("%s holds %q, want %q", rel, got, want)
				}
			}
			if kept := takeBackKept(t, st); !slices.Equal(kept, c.kept) {
				t.Errorf("kept %q, want %q", kept, c.kept)
			}
			if len(drafts.by) != len(c.written) {
				t.Errorf("drafts %v, want those of %q", drafts.by, c.written)
			}
		})
	}
}

// A file edited between a landing's two writes of it: the edit is there
// again after the take-back, not what the file held before the landing.
func TestGitstoreATakeBackKeepsAnEditBetweenTwoWrites(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
	writes := 0
	st.failAt = func(what, path string) error {
		switch {
		case what == "write" && filepath.Base(path) == "fails.md":
			return errTakeBackDisk
		case what == "write":
			if writes++; writes == 2 {
				disturbedHand{t}.replaces(path)
			}
		}
		return nil
	}
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Land", Writes: []storage.Write{
		{Rel: "main/a.md", Text: storagetest.Text("one\n"), Durable: true}, {Rel: "main/a.md", Text: storagetest.Text("two\n")}, {Rel: "main/fails.md", Text: storagetest.Text("F")}}})
	if !errors.Is(err, storage.ErrTakeBack) || !slices.Equal(d.Written, []string{"main/a.md"}) {
		t.Errorf("%+v, %v; want a.md left", d, err)
	}
	if b, _ := os.ReadFile(filepath.Join(st.root, "main/a.md")); string(b) != "# Hand!\n" {
		t.Errorf("a.md holds %q", b)
	}
	if kept := takeBackKept(t, st); !slices.Contains(kept, "# A\n") {
		t.Errorf("kept %q, want the old text among them", kept)
	}
}

// With a barrier the take-back stops at the first file edited since: that
// one keeps its edit, those placed before it stay new though nobody edited
// them, all named, and the task is in one file at least.
func TestGitstoreATakeBackWithABarrierStopsAtAnEdit(t *testing.T) {
	t.Parallel()
	st, _ := gitBarrierStore(t)
	l := gitBarrierMove(storage.Write{Rel: "main/c.md", Text: storagetest.Text("c\n")})
	d, err := takeBackLand(t, st, errTakeBackDisk, disturbedHand.appends, "main/a.md", l.Writes...)
	if !errors.Is(err, storage.ErrTakeBack) || !slices.Equal(d.Written, []string{"main/b.md", "main/a.md"}) {
		t.Errorf("%+v, %v; want a.md and b.md left", d, err)
	}
	if got := gitBarrierTexts(t, st); got != [2]string{"\nby hand\n", "t\n"} {
		t.Errorf("left %q; want the edit in a.md, the task in b.md", got)
	}
	if _, err := os.Lstat(filepath.Join(st.root, "main/c.md")); !notThere(err) {
		t.Errorf("c.md, placed after the edited file: %v; want it taken back", err)
	}
	if kept := takeBackKept(t, st); !slices.Equal(kept, []string{"\n", "t\n"}) {
		t.Errorf("kept %q, want both old texts", kept)
	}
}

// ErrChanged promises that nothing was written, so a landing refused with it
// and taken back only in part doesn't answer it; taken back whole it does.
func TestGitstoreAnErrTakeBackIsNoErrChanged(t *testing.T) {
	t.Parallel()
	why := fmt.Errorf("main/fails.md: %w", storage.ErrChanged)
	for _, hand := range []func(disturbedHand, string){nil, disturbedHand.replaces} {
		st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
		_, err := takeBackLand(t, st, why, hand, "main/a.md", storage.Write{Rel: "main/a.md", Text: storagetest.Text("new\n")})
		left := hand != nil
		if errors.Is(err, storage.ErrTakeBack) != left || errors.Is(err, storage.ErrChanged) == left || !strings.Contains(err.Error(), why.Error()) {
			t.Errorf("edited %v: %v", left, err)
		}
	}
}

// Where the old files are copied aside (another file system), a rel written
// twice is taken back whole: the copy put back between the two is the
// landing's own, no edit; and an edit since stays there too.
func TestGitstoreATakeBackAcrossFileSystemsKnowsItsOwn(t *testing.T) {
	t.Parallel()
	for _, hand := range []func(disturbedHand, string){nil, disturbedHand.replaces} {
		st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
		link := filepath.Join(st.root, "main", "l.md")
		if err := os.Symlink("a.md", link); err != nil {
			t.Fatal(err)
		}
		other, err := os.MkdirTemp("/dev/shm", "zone-aside-")
		if err != nil {
			t.Skip("no /dev/shm here:", err)
		}
		t.Cleanup(func() { os.RemoveAll(other) })
		var x, y syscall.Stat_t
		if syscall.Stat(other, &x) != nil || syscall.Stat(st.root, &y) != nil || x.Dev == y.Dev {
			t.Skip("/dev/shm is the wiki's file system here")
		}
		st.opts.Aside = other
		d, err := takeBackLand(t, st, errTakeBackDisk, hand, "main/a.md", storage.Write{Rel: "main/l.md"},
			storage.Write{Rel: "main/a.md", Text: storagetest.Text("one\n"), Durable: true}, storage.Write{Rel: "main/a.md", Text: storagetest.Text("two\n")})
		want := "# A\n"
		if hand != nil {
			want = "# Hand!\n"
		}
		if errors.Is(err, storage.ErrTakeBack) != (hand != nil) {
			t.Errorf("edited %v: %+v, %v", hand != nil, d, err)
		}
		if b, _ := os.ReadFile(filepath.Join(st.root, "main/a.md")); string(b) != want {
			t.Errorf("a.md holds %q, want %q", b, want)
		}
		if to, err := os.Readlink(link); hand == nil && (err != nil || to != "a.md") {
			t.Errorf("the link: %q, %v", to, err)
		}
	}
}

// The same with the old files copied aside: an edit between two writes of a
// file, put back as a copy, is still the person's to the first write's undo.
func TestGitstoreATakeBackAcrossFileSystemsKeepsAnEditBetweenTwoWrites(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
	other, err := os.MkdirTemp("/dev/shm", "zone-aside-")
	if err != nil {
		t.Skip("no /dev/shm here:", err)
	}
	t.Cleanup(func() { os.RemoveAll(other) })
	var x, y syscall.Stat_t
	if syscall.Stat(other, &x) != nil || syscall.Stat(st.root, &y) != nil || x.Dev == y.Dev {
		t.Skip("/dev/shm is the wiki's file system here")
	}
	st.opts.Aside = other
	writes := 0
	st.failAt = func(what, path string) error {
		if what != "write" {
			return nil
		}
		switch writes++; writes {
		case 2:
			disturbedHand{t}.replaces(path)
		case 3:
			return errTakeBackDisk
		}
		return nil
	}
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Land", Writes: []storage.Write{
		{Rel: "main/a.md", Text: storagetest.Text("one\n"), Durable: true}, {Rel: "main/a.md", Text: storagetest.Text("two\n")}, {Rel: "main/fails.md", Text: storagetest.Text("F")}}})
	if !errors.Is(err, storage.ErrTakeBack) || !slices.Equal(d.Written, []string{"main/a.md"}) {
		t.Errorf("%+v, %v; want a.md left", d, err)
	}
	if b, _ := os.ReadFile(filepath.Join(st.root, "main/a.md")); string(b) != "# Hand!\n" {
		t.Errorf("a.md holds %q", b)
	}
}

// Where the file system takes no link (EPERM) the old file is copied aside
// beside the wiki and the copy renamed back: the landing's own text to the
// undo of its first write, a person's edit none.
func TestGitstoreATakeBackKnowsItsOwnCopyWithoutLinks(t *testing.T) {
	t.Parallel()
	for _, edited := range []bool{false, true} {
		st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "one\n"})
		path, aside := filepath.Join(st.root, "main/a.md"), filepath.Join(st.root, "main", "0")
		first, err := os.Lstat(path) // as the first write put it
		if err != nil {
			t.Fatal(err)
		}
		if edited {
			disturbedHand{t}.replaces(path)
		}
		p := &landPlan{s: st, put: map[string]fs.FileInfo{}, aside: &asides{root: st.root}}
		if err := p.aside.copyAside(path, aside); err != nil {
			t.Fatal(err)
		}
		disturbedHand{t}.replaces(path) // the second write
		if p.put[path], err = os.Lstat(path); err != nil {
			t.Fatal(err)
		}
		if err := p.undoPut(path, aside, first); err != nil {
			t.Fatal(err)
		}
		if _, same, err := p.asPut(path); err != nil || same == edited {
			t.Errorf("edited between %v: the landing's own %v, %v", edited, same, err)
		}
	}
}

// The folder a take-back names as kept is on disk under that name before
// Land answers, where the store syncs: its files, itself, and the folders
// made for it, each by the folder that holds it. One that can't be synced is
// said. (Not parallel: it swaps SyncFile.)
func TestGitstoreAKeptAsideIsOnDisk(t *testing.T) {
	was := atomicfile.SyncFile
	t.Cleanup(func() { atomicfile.SyncFile = was })
	for name, c := range map[string]struct{ sync, fails bool }{"synced": {true, false}, "the disk refuses": {true, true}, "not synced": {false, false}} {
		t.Run(name, func(t *testing.T) {
			st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
			st.opts.Sync = c.sync
			var mu sync.Mutex
			var seen []string // under .zone, and the wiki's folder, once kept-<n> is named
			atomicfile.SyncFile = func(f *os.File) error {
				mu.Lock()
				defer mu.Unlock()
				rel, err := filepath.Rel(st.root, f.Name())
				kept, _ := filepath.Glob(filepath.Join(st.root, ".zone", "aside", "kept-*"))
				if err != nil || len(kept) == 0 {
					return nil
				}
				seen = append(seen, strings.Replace(rel, filepath.Base(kept[0]), "kept", 1))
				if c.fails {
					return errTakeBackDisk
				}
				return nil
			}
			_, err := takeBackLand(t, st, errors.New("no room"), disturbedHand.replaces, "main/a.md", storage.Write{Rel: "main/a.md", Text: storagetest.Text("new\n")})
			if !errors.Is(err, storage.ErrTakeBack) || strings.Contains(err.Error(), errTakeBackDisk.Error()) != c.fails {
				t.Errorf("%v; want ErrTakeBack, the failed sync said: %v", err, c.fails)
			}
			var want []string
			if c.sync {
				want = []string{".zone/aside/kept/0-main+a.md", ".zone/aside/kept", ".zone/aside", ".zone", "."}
			}
			for _, rel := range want {
				if !c.fails && !slices.Contains(seen, rel) {
					t.Errorf("%s isn't synced once the folder is kept: %q", rel, seen)
				}
			}
			if !c.sync && len(seen) != 0 {
				t.Errorf("synced %q, though the store doesn't sync", seen)
			}
		})
	}
}
