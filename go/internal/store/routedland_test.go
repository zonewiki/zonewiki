package store

// The wiki's landings through the router (OpenPages, LandWrites' For) on
// two repositories, main and dev (perRepoStore: a store per space,
// sibling folders): a landing reaches its space's repository, its hook
// hears the wiki's rels and the repository; one across the two is
// refused whole; drafts and their co-writers stay each repository's.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/said"
	"zonewiki/internal/storage"
)

// routedStore: perRepoStore, set up, its pages opened through the
// router, and the commits its hook hears (Committed), in order.
func routedStore(t *testing.T) (st *Store, main, dev *repo, heard func() []Commit) {
	t.Helper()
	st, main, dev = perRepoStore(t, true)
	var mu sync.Mutex
	var commits []Commit
	st.Committed = func(c Commit) {
		mu.Lock()
		defer mu.Unlock()
		commits = append(commits, c)
	}
	st.OpenPages(storage.NameRules{Page: func(string) bool { return true }, File: func(string) bool { return true }})
	return st, main, dev, func() []Commit {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(commits)
	}
}

// routedText: a Write of text to rel.
func routedText(rel, text string) storage.Write { return storage.Write{Rel: rel, Text: &text} }

// routedRepoState: what r holds that a landing would change: its HEAD,
// its index, its status and its files (a walk of its folder, .git aside).
func routedRepoState(t *testing.T, r *repo) string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(r.dir(), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() && d.Name() == ".git" {
			return err
		}
		if !d.IsDir() {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			files = append(files, p+"="+string(b))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return r.RunGit("rev-parse", "HEAD").Stdout + r.RunGit("ls-files", "-s").Stdout +
		r.RunGit("status", "--porcelain", "--untracked-files=all").Stdout + strings.Join(files, "\n")
}

// A landing in each store: its file in its repository's folder, its
// commit there by the inner rel, the other repository untouched; what
// LandWrites hands back and the hook's Commit name the wiki's rels and
// the repository.
func TestRoutedLandingReachesItsStore(t *testing.T) {
	t.Parallel()
	st, main, dev, heard := routedStore(t)
	for i, c := range []struct {
		r, other *repo
		rel      string
	}{{main, dev, "main/notes/a.md"}, {dev, main, "dev/b.md"}} {
		before := routedRepoState(t, c.other)
		d, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: commitwords.Subject("Write " + c.rel),
			Writes: []storage.Write{routedText(c.rel, "# x\n")}, Expect: []storage.Expect{{Rel: c.rel}}})
		if err != nil {
			t.Fatalf("%s: %v", c.rel, err)
		}
		inner := strings.TrimPrefix(c.rel, string(c.r.key)+"/")
		if b, err := os.ReadFile(filepath.Join(c.r.dir(), filepath.FromSlash(inner))); err != nil || string(b) != "# x\n" {
			t.Errorf("%s: on disk %q, %v", c.rel, b, err)
		}
		if got := c.r.RunGit("log", "-1", "--format=%H", "--name-only").Stdout; !strings.Contains(got, string(d.Version)) || !strings.HasSuffix(got, "\n"+inner+"\n") {
			t.Errorf("%s: %s's last commit %q, want %s naming %s", c.rel, c.r.key, got, d.Version, inner)
		}
		if after := routedRepoState(t, c.other); after != before {
			t.Errorf("%s: %s changed:\n%s\nwas\n%s", c.rel, c.other.key, after, before)
		}
		if !slices.Equal(d.Changed, []string{c.rel}) {
			t.Errorf("%s: LandWrites' Changed %q, want the wiki's rel", c.rel, d.Changed)
		}
		commits := heard()
		if len(commits) != i+1 {
			t.Fatalf("%s: the hook heard %d commits, want %d", c.rel, len(commits), i+1)
		}
		if got := commits[i]; got.Sha != (storage.VersionAt{Store: c.r.key, ID: d.Version}) || !slices.Equal(got.Changed, []string{c.rel}) {
			t.Errorf("%s: the hook's Commit %+v, want key %q, sha %s, changed the wiki's rel", c.rel, got, c.r.key, d.Version)
		}
	}
}

// A landing whose rels lie in both stores (a write in each, a move from
// one to the other, an Expect or an Also in the other, a draft, files on
// disk in both) is refused before either store is asked: the refusal
// says the wiki's one message and is storage.ErrAcrossStores; nothing is
// written in either (files, index, HEAD, status), no draft noted, no
// hook told.
func TestRoutedLandingAcrossStoresWritesNothing(t *testing.T) {
	t.Parallel()
	st, main, dev, heard := routedStore(t)
	loose := filepath.Join(dev.dir(), "loose.md")
	if err := os.WriteFile(loose, []byte("by hand\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	befores := []string{routedRepoState(t, main), routedRepoState(t, dev)}
	text := "x\n"
	for name, l := range map[string]Landing{
		"a write in each": {Writes: []storage.Write{routedText("main/a.md", "a\n"), routedText("dev/b.md", "b\n")}},
		"a move across":   {Writes: []storage.Write{{Rel: "dev/index.md", From: "main/index.md", Text: &text}}},
		"an Expect":       {Writes: []storage.Write{routedText("main/a.md", "a\n")}, Expect: []storage.Expect{{Rel: "dev/index.md"}}},
		"an Also":         {Writes: []storage.Write{routedText("main/a.md", "a\n")}, Also: []string{loose}},
		"a draft":         {Draft: true, Writes: []storage.Write{routedText("main/index.md", "m\n"), routedText("dev/index.md", "d\n")}},
		"files on disk":   {Paths: []string{filepath.Join(main.dir(), "index.md"), loose}},
	} {
		l.User, l.Message = "alice", commitwords.Subject("Write "+name)
		_, err := st.LandWrites(t.Context(), l)
		if !errors.Is(err, storage.ErrAcrossStores) {
			t.Errorf("%s: %v, want ErrAcrossStores", name, err)
			continue
		}
		if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict || err.Error() != msgAcrossStoresText {
			t.Errorf("%s: %q, want the conflict %q", name, err, msgAcrossStoresText)
		}
	}
	for i, r := range []*repo{main, dev} {
		if after := routedRepoState(t, r); after != befores[i] {
			t.Errorf("%s changed:\n%s\nwas\n%s", r.key, after, befores[i])
		}
	}
	if ds, err := st.Drafts(); err != nil || len(ds) > 0 {
		t.Errorf("drafts noted: %v, %v", ds, err)
	}
	if got := heard(); len(got) > 0 {
		t.Errorf("the hook heard %+v", got)
	}
}

// msgAcrossStoresText: what the refusal of a landing across stores says
// (pagefiles' message, which this package can't name).
const msgAcrossStoresText = "This change reaches two spaces, which are kept apart: nothing was written."

// msgSpaceErasingText: pagefiles' msgSpaceErasing, as a write refused
// beside a space's open deletion says it; msgSequenceUnreadText: its
// msgSequenceUnread, where an intent can't be read.
const msgSequenceUnreadText = "Nothing was written: the record of an unfinished change can't be read, so Zonewiki can't tell what it holds back. An admin must look at it (the Admin page and the log say more); trying again won't help until then."
const msgSpaceErasingText = "A space this change writes in is being deleted for good: nothing was written."

// Drafts and their co-writers are each store's: index.md drafted in
// both by two writers, a version of main's names main's co-writer alone,
// in main's repository, and dev's draft stays its writer's.
func TestRoutedDraftsAndCoWritersPerStore(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	for _, c := range []struct{ user, rel string }{{"bob", "main/index.md"}, {"carol", "dev/index.md"}} {
		if _, err := st.LandWrites(t.Context(), Landing{User: c.user, Draft: true, Writes: []storage.Write{routedText(c.rel, c.user+"'s\n")}}); err != nil {
			t.Fatalf("%s's draft of %s: %v", c.user, c.rel, err)
		}
	}
	for rel, want := range map[string]string{"main/index.md": "bob", "dev/index.md": "carol"} {
		if w, err := st.Writer(rel); err != nil || w != want {
			t.Errorf("Writer(%s) = %q, %v; want %s", rel, w, err, want)
		}
	}
	devHead := dev.RunGit("rev-parse", "HEAD").Stdout
	if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Write index",
		Writes: []storage.Write{routedText("main/index.md", "alice's\n")}}); err != nil {
		t.Fatal(err)
	}
	msg := main.RunGit("log", "-1", "--format=%B").Stdout
	if !strings.Contains(msg, storage.CoWriterTrailer("bob")) || strings.Contains(msg, "carol") {
		t.Errorf("main's version: %q, want bob's trailer alone", msg)
	}
	if got := dev.RunGit("rev-parse", "HEAD").Stdout; got != devHead {
		t.Errorf("dev's HEAD moved: %s, was %s", got, devHead)
	}
	if w, err := st.Writer("dev/index.md"); err != nil || w != "carol" {
		t.Errorf("dev's draft after main's version: %q, %v; want carol's", w, err)
	}
	if w, err := st.Writer("main/index.md"); err != nil || w != "" {
		t.Errorf("main's draft after its version: %q, %v; want none", w, err)
	}
}

// What the wiki holds (UsedBytes) is its stores' sum (router.Size), each
// repository's files, and what lies outside them, each counted once.
func TestRoutedUsageIsTheStoresSumAndTheRest(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	freshUsage(t, st)
	var want int64
	for _, r := range []*repo{main, dev} {
		n, err := gitstore.SizeOf(t.Context(), r.dir())
		if err != nil {
			t.Fatal(err)
		}
		want += n
	}
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, "outside.md"), make([]byte, 1000), 0o666); err != nil {
		t.Fatal(err)
	}
	if got, err := st.UsedBytes(true); err != nil || got != want+1000 || want == 0 {
		t.Errorf("UsedBytes = %d, %v; want main's and dev's %d and 1000 outside", got, err, want)
	}
}

// Files on disk in a store other than "" land there: Paths by their
// rels inside it, an Also file beside a write too; what LandWrites hands
// back and the hook's Commit name the wiki's rels and the store.
func TestRoutedFilesOnDiskLandInTheirStore(t *testing.T) {
	t.Parallel()
	st, main, dev, heard := routedStore(t)
	mainHead := main.RunGit("rev-parse", "HEAD").Stdout
	for _, name := range []string{"loose.md", "also.md"} {
		if err := os.WriteFile(filepath.Join(dev.dir(), name), []byte(name+"\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	for i, c := range []struct {
		l           Landing
		inner, wiki []string
	}{
		{Landing{Paths: []string{filepath.Join(dev.dir(), "loose.md")}}, []string{"loose.md"}, []string{"dev/loose.md"}},
		{Landing{Writes: []storage.Write{routedText("dev/c.md", "c\n")}, Also: []string{filepath.Join(dev.dir(), "also.md")}},
			[]string{"also.md", "c.md"}, []string{"dev/also.md", "dev/c.md"}},
	} {
		c.l.User, c.l.Message = "alice", commitwords.Subject(fmt.Sprintf("Land %d", i))
		d, err := st.LandWrites(t.Context(), c.l)
		if err != nil {
			t.Fatalf("%d: %v", i, err)
		}
		if got := strings.Fields(dev.RunGit("show", "--format=", "--name-only", "HEAD").Stdout); !slices.Equal(got, c.inner) {
			t.Errorf("%d: dev's last commit names %q, want %q", i, got, c.inner)
		}
		changed := slices.Sorted(slices.Values(d.Changed))
		if !slices.Equal(changed, c.wiki) {
			t.Errorf("%d: LandWrites' Changed %q, want %q", i, d.Changed, c.wiki)
		}
		commits := heard()
		if len(commits) != i+1 {
			t.Fatalf("%d: the hook heard %d commits, want %d", i, len(commits), i+1)
		}
		if got := commits[i]; got.Sha.Store != "dev" || !slices.Equal(slices.Sorted(slices.Values(got.Changed)), c.wiki) {
			t.Errorf("%d: the hook's Commit %+v, want key dev, changed %q", i, got, c.wiki)
		}
	}
	if got := main.RunGit("rev-parse", "HEAD").Stdout; got != mainHead {
		t.Errorf("main's HEAD moved: %s, was %s", got, mainHead)
	}
}

// A landing whose store can't be opened after storeFor found it (dev's
// folder a file now) is an error: nothing written in either store, no
// draft, no hook told. A rel in no store is a bad name to storeFor.
func TestRoutedLandingInAStoreThatWontOpen(t *testing.T) {
	t.Parallel()
	st, main, dev, heard := routedStore(t)
	before := routedRepoState(t, main)
	if err := os.Rename(dev.dir(), dev.dir()+".away"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dev.dir(), []byte("not a folder\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	for _, draft := range []bool{false, true} {
		_, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Write", Draft: draft, AsksNoRoom: true,
			Writes: []storage.Write{routedText("dev/index.md", "x\n")}})
		if err == nil {
			t.Errorf("draft %v: landed in a store that can't be opened", draft)
		}
	}
	if b, err := os.ReadFile(dev.dir()); err != nil || string(b) != "not a folder\n" {
		t.Errorf("dev's place: %q, %v", b, err)
	}
	if got := routedRepoState(t, main); got != before {
		t.Errorf("main changed:\n%s\nwas\n%s", got, before)
	}
	if ds, err := st.Drafts(); err != nil || len(ds) > 0 {
		t.Errorf("drafts noted: %v, %v", ds, err)
	}
	if got := heard(); len(got) > 0 {
		t.Errorf("the hook heard %+v", got)
	}
	if _, err := st.storeFor(storage.Landing{Writes: []storage.Write{routedText("top.md", "x\n")}}); !errors.Is(err, storage.ErrBadName) {
		t.Errorf("a rel in no store: %v, want ErrBadName", err)
	}
}

// Each store's folder is the same to the router (its Prefix) and to its repository
// (place.StoreFolder).
func TestRoutedFoldersAreOne(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	st.pageStore.Lock()
	r := st.pageStore.router
	st.pageStore.Unlock()
	for _, rp := range []*repo{main, dev} {
		e, err := r.Store(rp.key)
		if err != nil {
			t.Fatal(err)
		}
		if folder := place.StoreFolder(string(rp.key)); e.Prefix != folder || rp.dir() != filepath.Join(st.Cfg.Data, folder) {
			t.Errorf("%s: the router's folder %q, the repository's %s, place's %q", rp.key, e.Prefix, rp.dir(), folder)
		}
	}
}

// A landing that takes away a file git was told not to look at, or restores
// over what only the disk has there (one git ignores too), is refused whole: its writer hears of no
// file's name, which they may not see, the error has it as the wiki's, and
// neither file nor history changed.
func TestRoutedLandingOfAMarkedFileIsRefused(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		last storage.Write
		said said.Message
	}{
		"taken away":            {storage.Write{Rel: "main/index.md"}, msgMarked},
		"restored over":         {routedText("main/index.md", "# older\n"), msgMarked},
		"ignored, written over": {routedText("main/hidden.md", "# older\n"), msgUntracked},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, main, _, heard := routedStore(t)
			if r := main.RunGit("update-index", "--skip-worktree", "index.md"); r.Code != 0 {
				t.Fatal(r.Stderr)
			}
			for file, text := range map[string]string{strings.TrimPrefix(c.last.Rel, "main/"): "in no version\n", ".git/info/exclude": "hidden.md\n"} {
				if err := os.WriteFile(filepath.Join(main.dir(), file), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			files, state := sequenceStopFiles(t, main), routedRepoState(t, main)
			d, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Undo", Restores: true, Writes: []storage.Write{routedText("main/new.md", "# new\n"), c.last}})
			if marked := (*MarkedError)(nil); !errors.As(err, &marked) || marked.Rel != c.last.Rel {
				t.Errorf("%v; want %s in it", err, c.last.Rel)
			}
			if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict || err.Error() != c.said.With().String() {
				t.Errorf("%v; want the wiki's refusal, no file named", err)
			}
			if len(d.Written) != 0 || d.Version != "" || len(heard()) != 0 || sequenceStopFiles(t, main) != files || routedRepoState(t, main) != state {
				t.Errorf("%+v, commits %v; want nothing written", d, heard())
			}
		})
	}
}
