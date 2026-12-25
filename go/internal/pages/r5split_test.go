package pages

import (
	"context"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// r5SplitPages: test pages on two roots, the stores main and dev
// (Data/main, Data/dev in a store per space, each its own repository
// holding its first commit) with two pages in each; alice in the groups
// dev and main, bob in main alone. Skipped without git, or where the wiki
// is kept in another store.
func r5SplitPages(t *testing.T) *Pages {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || storetest.KeptWhole() {
		t.Skip("no git, or the wiki kept in another store")
	}
	pg := testPages(t, map[string]string{"main/a": "# A\n", "main/c": "# C\n", "dev/b": "# B\n", "dev/d": "# D\n"})
	pg.SplitStores([]storage.StoreKey{"main", "dev"})
	storetest.GitOn(t, pg.Store)
	if keys := pg.HistoryKeys(); !slices.Equal(keys, []storage.StoreKey{"main", "dev"}) {
		t.Fatalf("HistoryKeys: %q", keys)
	}
	accesstest.Groups(t, pg.Access, nil, "alice:dev,main", "bob:main")
	return pg
}

// r5SplitLand: lands text at rel as user (nil: rel deleted), a commit of
// rel's store.
func r5SplitLand(t *testing.T, pg *Pages, user, rel string, text *string) {
	t.Helper()
	if _, err := pg.LandWrites(context.Background(), store.Landing{User: user, Message: commitwords.Subject("Change " + rel),
		Writes: []storage.Write{{Rel: rel, Text: text}}}); err != nil {
		t.Fatal(err)
	}
}

// r5SplitText: a page's text, for r5SplitLand.
func r5SplitText(s string) *string { return &s }

// On two roots "last changed by" keeps a head per store: a commit in dev
// asks nothing of main (main's stamp is the same: no git), a commit in
// main nothing of dev, and a reset in dev scans dev again alone; a page's
// last commit is its own store's whatever the other did, so who reads
// main alone is told main's authors only.
func TestR5SplitLastCommitsAskOnlyTheStoreThatMoved(t *testing.T) {
	pg := r5SplitPages(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	r5SplitLand(t, pg, "bob", "main/a.md", r5SplitText("# A\n\nbob's\n"))
	r5SplitLand(t, pg, "bob", "dev/b.md", r5SplitText("# B\n\nbob's\n"))
	wantWho(t, "scanned", whoFor(t, pg, bob, "main/a"), map[string]string{"main/a": "by bob"})
	asked := func(what string) {
		t.Helper()
		before, scanned := pg.lastCommitGits.Load(), pg.scannedCommits.Load()
		if pg.WhoChanged(&shared.Req{User: alice}) == nil {
			t.Fatalf("%s: not known", what)
		}
		if n := pg.lastCommitGits.Load() - before; n != 2 {
			t.Errorf("%s: git asked %d times, want 2 (the store's head, its log since)", what, n)
		}
		if n := pg.scannedCommits.Load() - scanned; n != 0 {
			t.Errorf("%s: %d commits scanned", what, n)
		}
	}
	r5SplitLand(t, pg, "alice", "dev/b.md", r5SplitText("# B\n\nalice's\n"))
	asked("a commit in dev")
	wantWho(t, "dev moved", whoFor(t, pg, bob, "main/a"), map[string]string{"main/a": "by bob"})
	wantWho(t, "dev moved", whoFor(t, pg, alice, "dev/b"), map[string]string{"dev/b": "by alice"})
	r5SplitLand(t, pg, "alice", "main/c.md", r5SplitText("# C\n\nalice's\n"))
	asked("a commit in main")
	if out, err := exec.Command("git", "-C", pg.Cfg.Data+"/dev", "reset", "-q", "--hard", "HEAD~1").CombinedOutput(); err != nil {
		t.Fatalf("reset dev: %v, %s", err, out)
	}
	// The reset wrote dev/b.md anew: in a later second than bob's commit
	// its mtime would say "changed since" (changedBy). Set it back.
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(pg.Cfg.Data, "dev", "b.md"), old, old); err != nil {
		t.Fatal(err)
	}
	before, scanned := pg.lastCommitGits.Load(), pg.scannedCommits.Load()
	wantWho(t, "dev reset", whoFor(t, pg, alice, "main/a", "main/c", "dev/b"),
		map[string]string{"main/a": "by bob", "main/c": "by alice", "dev/b": "by bob"})
	// dev's head and log since (no longer in its line), then dev's scan
	// (head, log): main isn't asked.
	if n := pg.lastCommitGits.Load() - before; n != 4 {
		t.Errorf("a reset in dev: git asked %d times, want 4", n)
	}
	if n := pg.scannedCommits.Load() - scanned; n < 1 || n > 2 {
		t.Errorf("a reset in dev: %d commits scanned, want dev's alone (1 or 2)", n)
	}
}

// On two roots Deleted Pages lists both stores' deletions, newest first
// by when each was made; who reads main alone sees main's alone. A commit
// in one store reads that store on and leaves the other's read as it was.
func TestR5SplitDeletedPagesMergeTheStores(t *testing.T) {
	pg := r5SplitPages(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	r5SplitLand(t, pg, "alice", "dev/b.md", nil)
	r5SplitLand(t, pg, "alice", "main/a.md", nil)
	slugs := func(user access.Asker) []string {
		var out []string
		for _, p := range must(pg.DeletedPagesFor(&shared.Req{User: user})) {
			out = append(out, p.Slug)
		}
		slices.Sort(out)
		return out
	}
	if got := slugs(alice); !slices.Equal(got, []string{"dev/b", "main/a"}) {
		t.Errorf("alice's deleted pages: %q", got)
	}
	if got := slugs(bob); !slices.Equal(got, []string{"main/a"}) {
		t.Errorf("bob's deleted pages: %q", got)
	}
	pg.deletions.Lock()
	if pg.deletions.stores["dev"] == nil {
		t.Error("dev's list, read for alice, was dropped by the look of bob, who doesn't see dev")
	}
	mainRead := pg.deletions.stores["main"]
	mainHead, devHead := mainRead.head, pg.deletions.stores["dev"].head
	pg.deletions.Unlock()
	r5SplitLand(t, pg, "alice", "dev/d.md", nil)
	if got := slugs(alice); !slices.Equal(got, []string{"dev/b", "dev/d", "main/a"}) {
		t.Errorf("alice's deleted pages after dev/d: %q", got)
	}
	pg.deletions.Lock()
	defer pg.deletions.Unlock()
	if sd := pg.deletions.stores["main"]; sd != mainRead || sd.head != mainHead {
		t.Errorf("main's read was dropped by a commit in dev: %+v", sd)
	}
	if sd := pg.deletions.stores["dev"]; sd.head == devHead || len(sd.pages) != 2 {
		t.Errorf("dev's read after a commit in dev: %+v", sd)
	}
}

// mergeDeletions interleaves the stores' lists by when each deletion was
// made, newest first, each list's own order kept, a tie to the list
// given first.
func TestR5SplitMergeDeletionsByTime(t *testing.T) {
	at := func(s int) time.Time { return time.Unix(int64(1_800_000_000+s), 0) }
	mainList := []DeletedPage{{Slug: "m3", at: at(3)}, {Slug: "m1", at: at(1)}}
	devList := []DeletedPage{{Slug: "d4", at: at(4)}, {Slug: "d3", at: at(3)}, {Slug: "d0", at: at(0)}}
	var got []string
	for _, p := range mergeDeletions([][]DeletedPage{mainList, devList}) {
		got = append(got, p.Slug)
	}
	if want := []string{"d4", "m3", "d3", "m1", "d0"}; !slices.Equal(got, want) {
		t.Errorf("merged: %q, want %q", got, want)
	}
}

// A store whose history can't be read stops nobody who doesn't see it:
// they get their list as ever; who does is refused, never told there are
// none.
func TestR5SplitDeletedPagesFailClosed(t *testing.T) {
	pg := r5SplitPages(t)
	r5SplitLand(t, pg, "alice", "main/a.md", nil)
	objects := filepath.Join(pg.Cfg.Data, "dev", ".git", "objects")
	if err := os.RemoveAll(objects); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(objects, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := pg.DeletedPagesFor(&shared.Req{User: access.AsUser("alice")}); err == nil {
		t.Errorf("alice's deleted pages with dev unreadable: %+v, no error", got)
	}
	if got := must(pg.DeletedPagesFor(&shared.Req{User: access.AsUser("bob")})); len(got) != 1 || got[0].Slug != "main/a" {
		t.Errorf("bob's deleted pages with dev unreadable: %+v", got)
	}
}

// commitsRenames asks each version's own store: a rename in main and
// one in dev, asked together, each give what they moved, keyed with
// their store; a version not in a store's form is left out, never handed
// to git; none asked gives none.
func TestR5SplitCommitsRenamesAskEachStore(t *testing.T) {
	pg := r5SplitPages(t)
	moved := func(key storage.StoreKey, from, to string) storage.VersionAt {
		t.Helper()
		landed, err := pg.LandWrites(context.Background(), store.Landing{User: "alice", Message: commitwords.Subject("Rename " + from),
			Writes: []storage.Write{{Rel: to, From: from}}})
		if err != nil {
			t.Fatal(err)
		}
		return storage.VersionAt{Store: key, ID: landed.Version}
	}
	m, d := moved("main", "main/a.md", "main/a2.md"), moved("dev", "dev/b.md", "dev/b2.md")
	got := pg.commitsRenames([]storage.VersionAt{m, d, {Store: "dev", ID: "--all"}})
	want := map[storage.VersionAt]map[string]string{m: {"main/a.md": "main/a2.md"}, d: {"dev/b.md": "dev/b2.md"}}
	if len(got) != len(want) || !maps.Equal(got[m], want[m]) || !maps.Equal(got[d], want[d]) {
		t.Errorf("commitsRenames: %v, want %v", got, want)
	}
	if got := pg.commitsRenames(nil); len(got) != 0 {
		t.Errorf("commitsRenames of none: %v", got)
	}
}

// A look at Deleted Pages that fails (dev's history can't say its head)
// keeps what was read of dev as it was: the next look, the history back,
// reads on from that head, not the whole history again.
func TestR5SplitDeletedPagesKeepTheirReadOnAFailedLook(t *testing.T) {
	pg := r5SplitPages(t)
	alice := &shared.Req{User: access.AsUser("alice")}
	r5SplitLand(t, pg, "alice", "dev/b.md", nil)
	if got := must(pg.DeletedPagesFor(alice)); len(got) != 1 {
		t.Fatalf("alice's deleted pages: %+v", got)
	}
	pg.deletions.Lock()
	devRead := pg.deletions.stores["dev"]
	devHead := devRead.head
	pg.deletions.Unlock()
	objects := filepath.Join(pg.Cfg.Data, "dev", ".git", "objects")
	if err := os.Rename(objects, objects+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(objects, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := pg.DeletedPagesFor(alice); err == nil {
		t.Errorf("alice's deleted pages with dev unreadable: %+v, no error", got)
	}
	pg.deletions.Lock()
	if sd := pg.deletions.stores["dev"]; sd != devRead || sd.head != devHead {
		t.Errorf("dev's read after a failed look: %+v, want %+v kept", sd, devRead)
	}
	pg.deletions.Unlock()
	if err := os.Remove(objects); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(objects+".aside", objects); err != nil {
		t.Fatal(err)
	}
	r5SplitLand(t, pg, "alice", "dev/d.md", nil)
	if got := must(pg.DeletedPagesFor(&shared.Req{User: alice.User})); len(got) != 2 {
		t.Errorf("alice's deleted pages after dev/d: %+v", got)
	}
	pg.deletions.Lock()
	defer pg.deletions.Unlock()
	if sd := pg.deletions.stores["dev"]; sd != devRead || sd.head == devHead || len(sd.pages) != 2 {
		t.Errorf("dev's read after dev/d: %+v, want the kept one read on", sd)
	}
}

// commitsRenames gives none at all where a store can't say, never the
// other stores' alone: a version of a store not opened, or one whose
// Changes fails (dev's .git gone).
func TestR5SplitCommitsRenamesNoneWhereAStoreFails(t *testing.T) {
	pg := r5SplitPages(t)
	moved := func(key storage.StoreKey, from, to string) storage.VersionAt {
		t.Helper()
		landed, err := pg.LandWrites(context.Background(), store.Landing{User: "alice", Message: commitwords.Subject("Rename " + from),
			Writes: []storage.Write{{Rel: to, From: from}}})
		if err != nil {
			t.Fatal(err)
		}
		return storage.VersionAt{Store: key, ID: landed.Version}
	}
	m, d := moved("main", "main/a.md", "main/a2.md"), moved("dev", "dev/b.md", "dev/b2.md")
	if got := pg.commitsRenames([]storage.VersionAt{m, {Store: "nosuch", ID: d.ID}}); len(got) != 0 {
		t.Errorf("commitsRenames with a store not opened: %v, want none", got)
	}
	dotGit := filepath.Join(pg.Cfg.Data, "dev", ".git")
	if err := os.Rename(dotGit, dotGit+".aside"); err != nil {
		t.Fatal(err)
	}
	if got := pg.commitsRenames([]storage.VersionAt{m, d}); len(got) != 0 {
		t.Errorf("commitsRenames with dev unreadable: %v, want none", got)
	}
}
