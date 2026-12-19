package store

// The wiki's landings through the router (OpenPages, LandWrites' For) on
// two repositories, main and dev (perRepoStore: place.SpaceStores,
// sibling folders): a landing reaches its space's repository, its hook
// hears the wiki's rels and the repository; one across the two is
// refused whole; drafts and their co-writers stay each repository's.

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/refusal"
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
	st, main, dev, heard := routedStore(t)
	for i, c := range []struct {
		r, other *repo
		rel      string
	}{{main, dev, "main/notes/a.md"}, {dev, main, "dev/b.md"}} {
		before := routedRepoState(t, c.other)
		d, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Write " + c.rel,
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
		if got := commits[i]; got.Key != c.r.key || got.Sha != string(d.Version) || !slices.Equal(got.Changed, []string{c.rel}) {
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
		l.User, l.Message = "alice", "Write "+name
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

// Drafts and their co-writers are each store's: index.md drafted in
// both by two writers, a version of main's names main's co-writer alone,
// in main's repository, and dev's draft stays its writer's.
func TestRoutedDraftsAndCoWritersPerStore(t *testing.T) {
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

// What the wiki holds (UsedBytes) is its stores' sum (router.Size): each
// repository's files, not what lies outside them.
func TestRoutedUsageIsTheStoresSum(t *testing.T) {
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
	if got, err := st.UsedBytes(true); err != nil || got != want || want == 0 {
		t.Errorf("UsedBytes = %d, %v; want main's and dev's %d", got, err, want)
	}
}
