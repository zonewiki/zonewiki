package shared

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// 4g0: KeepPendingPages commits per store, one commit per author per
// store.

// keepPendingStoresWiki: a wiki with git, its pages committed, split where each space is a store
// (main, dev) where split; skipped without git or where the
// wiki is kept in another store.
func keepPendingStoresWiki(t *testing.T, split bool, pages map[string]string) *Shared {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || storetest.KeptWhole() {
		t.Skip("no git, or the wiki kept in another store")
	}
	sh := testShared(t, pages)
	accesstest.Groups(t, sh.Access, nil, "alice:dev")
	storetest.GitOn(t, sh.Store)
	sh.HistoryKeys() // the pages opened: a landing asks them
	return sh
}

// keepPendingStoresLast: rel's last version and the store it is in.
func keepPendingStoresLast(t *testing.T, sh *Shared, rel string) (storage.StoreKey, storage.Change) {
	t.Helper()
	key, h, err := sh.HistoryOfRel(rel)
	if err != nil {
		t.Fatal(err)
	}
	var last storage.Change
	err = h.Log(context.Background(), storage.LogAsk{Rel: rel, Max: 1}, func(c storage.Change) bool { last = c; return false })
	if err != nil || last.ID == "" {
		t.Fatalf("%s's log: %+v, %v", rel, last, err)
	}
	return key, last
}

// keepPendingStoresKeep: KeepPendingPages over rels under the pages lock.
func keepPendingStoresKeep(sh *Shared, rels ...string) (n int, err error) {
	var paths []string
	for _, rel := range rels {
		paths = append(paths, filepath.Join(sh.Cfg.Data, filepath.FromSlash(rel)))
	}
	sh.WithPagesLocked(func(ph PagesHeld) { n, err = sh.KeepPendingPages(ph, paths, "many") })
	return n, err
}

// keepPendingStoresWriters: rel's draft's writers, nil where it has none.
func keepPendingStoresWriters(t *testing.T, sh *Shared, rel string) (ws []string) {
	t.Helper()
	var err error
	sh.WithPagesLocked(func(ph PagesHeld) {
		var d storage.Unversioned
		d, err = sh.DraftHeld(ph, rel)
		ws = d.Writers
	})
	if err != nil {
		t.Fatal(err)
	}
	return ws
}

// Drafts by two authors in main and dev: one commit per author per
// store, none refused as reaching two stores.
func TestKeepPendingPagesPerStoreOnTwoRoots(t *testing.T) {
	sh := keepPendingStoresWiki(t, true, map[string]string{"main/a": "# A\n", "main/c": "# C\n", "dev/b": "# B\n", "dev/d": "# D\n"})
	accesstest.LandEdit(t, sh.Access, "alice", "main/a.md", "# A\nalice's\n", true)
	accesstest.LandEdit(t, sh.Access, "alice", "dev/b.md", "# B\nalice's\n", true)
	accesstest.LandEdit(t, sh.Access, "bob", "main/c.md", "# C\nbob's\n", true)
	accesstest.LandEdit(t, sh.Access, "bob", "dev/d.md", "# D\nbob's\n", true)
	n, err := keepPendingStoresKeep(sh, "main/a.md", "dev/b.md", "main/c.md", "dev/d.md")
	if err != nil || n != 4 {
		t.Fatalf("kept %d, %v; want 4, no error (ErrAcrossStores: %v)", n, err, errors.Is(err, storage.ErrAcrossStores))
	}
	ids := map[storage.VersionAt]string{}
	for rel, want := range map[string]struct {
		store  storage.StoreKey
		author string
	}{"main/a.md": {"main", "alice"}, "dev/b.md": {"dev", "alice"}, "main/c.md": {"main", "bob"}, "dev/d.md": {"dev", "bob"}} {
		key, c := keepPendingStoresLast(t, sh, rel)
		if key != want.store || c.Author != want.author || !strings.HasPrefix(c.Message, "Save many") {
			t.Errorf("%s's last version: %s in %q, %q; want %s's Save many in %q", rel, c.Author, key, c.Message, want.author, want.store)
		}
		at := storage.VersionAt{Store: key, ID: c.ID}
		if other, ok := ids[at]; ok {
			t.Errorf("%s and %s in one version %v", rel, other, at)
		}
		ids[at] = rel
		if ws := keepPendingStoresWriters(t, sh, rel); len(ws) != 0 {
			t.Errorf("%s still a draft of %q", rel, ws)
		}
	}
}

// Drafts of one space by one author, in two folders, make one commit,
// another author's another.
func TestKeepPendingPagesOfOneSpaceByAuthor(t *testing.T) {
	sh := keepPendingStoresWiki(t, true, map[string]string{"main/a": "# A\n", "main/notes/b": "# B\n", "main/c": "# C\n"})
	accesstest.LandEdit(t, sh.Access, "alice", "main/a.md", "# A\nalice's\n", true)
	accesstest.LandEdit(t, sh.Access, "alice", "main/notes/b.md", "# B\nalice's\n", true)
	accesstest.LandEdit(t, sh.Access, "bob", "main/c.md", "# C\nbob's\n", true)
	if n, err := keepPendingStoresKeep(sh, "main/a.md", "main/c.md", "main/notes/b.md"); err != nil || n != 3 {
		t.Fatalf("kept %d, %v", n, err)
	}
	_, a := keepPendingStoresLast(t, sh, "main/a.md")
	_, b := keepPendingStoresLast(t, sh, "main/notes/b.md")
	_, c := keepPendingStoresLast(t, sh, "main/c.md")
	if a.ID != b.ID || a.Author != "alice" || a.Message != b.Message || !strings.HasPrefix(a.Message, "Save many") {
		t.Errorf("alice's drafts: %s %q, %s %q; want one version, alice's Save many", a.ID, a.Message, b.ID, b.Message)
	}
	if c.ID == a.ID || c.Author != "bob" || !strings.HasPrefix(c.Message, "Save many") {
		t.Errorf("bob's draft: %s by %s %q; want its own version, bob's Save many", c.ID, c.Author, c.Message)
	}
}

// A commit that fails in one store stops the write and leaves the other
// store's drafts alone: dev's, committed before main's fails, whole in
// dev; main's still drafts of their writers.
func TestKeepPendingPagesFailedStoreLeavesOthersDrafts(t *testing.T) {
	sh := keepPendingStoresWiki(t, true, map[string]string{"main/a": "# A\n", "dev/b": "# B\n", "dev/d": "# D\n"})
	accesstest.LandEdit(t, sh.Access, "alice", "dev/b.md", "# B\nalice's\n", true)
	accesstest.LandEdit(t, sh.Access, "bob", "dev/d.md", "# D\nbob's\n", true)
	accesstest.LandEdit(t, sh.Access, "alice", "main/a.md", "# A\nalice's\n", true)
	_, before := keepPendingStoresLast(t, sh, "main/a.md")
	lock := filepath.Join(sh.Cfg.Data, "main", ".git", "index.lock")
	if err := errors.Join(os.WriteFile(lock, nil, 0o644), os.Chtimes(lock, time.Unix(1, 0), time.Unix(1, 0))); err != nil { // old: no save waits for it
		t.Fatal(err)
	}
	if _, err := keepPendingStoresKeep(sh, "dev/b.md", "dev/d.md", "main/a.md"); err == nil {
		t.Fatal("main's commit, its index locked: no error")
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	for rel, author := range map[string]string{"dev/b.md": "alice", "dev/d.md": "bob"} {
		if key, c := keepPendingStoresLast(t, sh, rel); key != "dev" || c.Author != author || !strings.HasPrefix(c.Message, "Save many") {
			t.Errorf("%s's last version: %s in %q, %q; want %s's Save many in dev", rel, c.Author, key, c.Message, author)
		}
		if ws := keepPendingStoresWriters(t, sh, rel); len(ws) != 0 {
			t.Errorf("%s still a draft of %q", rel, ws)
		}
	}
	if _, c := keepPendingStoresLast(t, sh, "main/a.md"); c.ID != before.ID {
		t.Errorf("main/a.md committed (%s %q) though main's commit failed", c.Author, c.Message)
	}
	if ws := keepPendingStoresWriters(t, sh, "main/a.md"); !slices.Equal(ws, []string{"alice"}) {
		t.Errorf("main/a.md's draft: writers %q; want alice's still", ws)
	}
	got, err := os.ReadFile(filepath.Join(sh.Cfg.Data, "main", "a.md"))
	if err != nil || string(got) != "# A\nalice's\n" {
		t.Errorf("main/a.md: %q, %v; want alice's draft as it was", got, err)
	}
}

// A commit that fails in the store whose drafts come first stops the
// write before the other stores: main's fails, dev's drafts are not
// committed and stay their writers' drafts.
func TestKeepPendingPagesFirstStoreFailsOthersUntouched(t *testing.T) {
	sh := keepPendingStoresWiki(t, true, map[string]string{"main/a": "# A\n", "dev/b": "# B\n", "dev/d": "# D\n"})
	accesstest.LandEdit(t, sh.Access, "alice", "main/a.md", "# A\nalice's\n", true)
	accesstest.LandEdit(t, sh.Access, "alice", "dev/b.md", "# B\nalice's\n", true)
	accesstest.LandEdit(t, sh.Access, "bob", "dev/d.md", "# D\nbob's\n", true)
	before := map[string]storage.Version{}
	for _, rel := range []string{"main/a.md", "dev/b.md", "dev/d.md"} {
		_, c := keepPendingStoresLast(t, sh, rel)
		before[rel] = c.ID
	}
	lock := filepath.Join(sh.Cfg.Data, "main", ".git", "index.lock")
	if err := errors.Join(os.WriteFile(lock, nil, 0o644), os.Chtimes(lock, time.Unix(1, 0), time.Unix(1, 0))); err != nil { // old: no save waits for it
		t.Fatal(err)
	}
	if _, err := keepPendingStoresKeep(sh, "main/a.md", "dev/b.md", "dev/d.md"); err == nil {
		t.Fatal("main's commit, its index locked: no error")
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	for rel, author := range map[string]string{"main/a.md": "alice", "dev/b.md": "alice", "dev/d.md": "bob"} {
		if _, c := keepPendingStoresLast(t, sh, rel); c.ID != before[rel] {
			t.Errorf("%s committed (%s %q) though main's commit failed first", rel, c.Author, c.Message)
		}
		if ws := keepPendingStoresWriters(t, sh, rel); !slices.Equal(ws, []string{author}) {
			t.Errorf("%s's draft: writers %q; want %s's still", rel, ws, author)
		}
	}
}
