package content

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// r5SplitLand: lands text at rel as user, a commit of rel's store.
func r5SplitLand(t *testing.T, cn *Content, user, rel, text string) {
	t.Helper()
	if _, err := cn.LandWrites(context.Background(), store.Landing{User: user, Message: commitwords.Subject("Edit " + rel),
		Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
		t.Fatal(err)
	}
}

// r5SplitCount: how many versions the store key's log has.
func r5SplitCount(t *testing.T, cn *Content, key storage.StoreKey) int {
	t.Helper()
	h, err := cn.HistoryIn(key)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	if err := h.Log(context.Background(), storage.LogAsk{In: storage.Whole()}, func(storage.Change) bool { n++; return true }); err != nil {
		t.Fatal(err)
	}
	return n
}

// On two roots Changes merges both stores' logs, and a reader of main
// alone is shown nothing of dev: no row, none counted against the
// list's length (the newest main row still comes first where dev's are
// newer), and no undo offer, not even for dev's rows handed in; who sees
// both is shown both.
func TestR5SplitChangesShowNothingOfAStoreNotSeen(t *testing.T) {
	cn, _ := versionsPrintedSplit(t)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,main", "bob:main")
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	r5SplitLand(t, cn, "bob", "main/a.md", "# A\n\nmain's\n")
	for i := range 3 { // dev's newest: a list of one row would be dev's
		r5SplitLand(t, cn, "alice", "dev/b.md", "# B\n\n"+strings.Repeat("x", i+1)+"\n")
	}
	all, err := cn.WikiChanges(alice, history.ChangesOf{}, 100)
	if err != nil {
		t.Fatal(err)
	}
	if want := r5SplitCount(t, cn, "main") + r5SplitCount(t, cn, "dev"); len(all) != want {
		t.Fatalf("alice's Changes: %d rows, want both stores' %d", len(all), want)
	}
	stores := map[storage.StoreKey]int{}
	for _, e := range all {
		stores[e.Sha.Store]++
	}
	if stores["main"] == 0 || stores["dev"] == 0 {
		t.Errorf("alice's Changes by store: %v", stores)
	}
	seen, err := cn.WikiChanges(bob, history.ChangesOf{}, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(seen) != r5SplitCount(t, cn, "main") {
		t.Errorf("bob's Changes: %d rows, want main's %d", len(seen), r5SplitCount(t, cn, "main"))
	}
	for _, e := range seen {
		if e.Sha.Store != "main" || strings.Contains(e.Msg, "dev/") || strings.Contains(strings.Join(e.Files, " "), "dev/") {
			t.Errorf("bob's Changes shows %+v", e)
		}
	}
	one, err := cn.WikiChanges(bob, history.ChangesOf{}, 1)
	if err != nil || len(one) != 1 || one[0].Sha != seen[0].Sha || one[0].Author != "bob" {
		t.Errorf("bob's Changes of one row: %+v, %v; want main's newest", one, err)
	}
	for v, o := range cn.UndoOffers(bob, all, history.ChangedTasks{}) {
		if v.Store == "dev" || o.Undo.Store == "dev" {
			t.Errorf("bob is offered to undo %v: %+v", v, o)
		}
		for _, s := range o.Session {
			if s.Store == "dev" {
				t.Errorf("bob's offer %v takes dev's %v with it", v, s)
			}
		}
	}
	offered := 0
	for v := range cn.UndoOffers(alice, all, history.ChangedTasks{}) {
		if v.Store == "dev" {
			offered++
		}
	}
	if offered == 0 {
		t.Error("alice is offered no undo of dev's changes")
	}
}

// A store that can't give its log fails Changes for who sees it (never a
// partial list), with an error that names no store, and for nobody else.
func TestR5SplitChangesFailClosedNamingNoStore(t *testing.T) {
	cn, _ := versionsPrintedSplit(t)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,main", "bob:main")
	before := plaintest.Must(cn.WikiChanges(access.AsUser("bob"), history.ChangesOf{}, 100))
	objects := filepath.Join(cn.Cfg.Data, "dev", ".git", "objects")
	if err := os.RemoveAll(objects); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(objects, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, err := cn.WikiChanges(access.AsUser("alice"), history.ChangesOf{}, 100); err == nil {
		t.Errorf("alice's Changes with dev unreadable: %d rows, no error", len(got))
	} else if msg := err.Error(); strings.Contains(msg, "dev") || strings.Contains(msg, cn.Cfg.Data) {
		t.Errorf("alice's Changes: %q names the store", msg)
	}
	if got, err := cn.WikiChanges(access.AsUser("bob"), history.ChangesOf{}, 100); err != nil || len(before) == 0 || len(got) != len(before) {
		t.Errorf("bob's Changes with dev unreadable: %d rows, %v; want the %d there were", len(got), err, len(before))
	}
}

// An assistant's run of work is one store's: edits in main and in dev,
// interleaved within SessionGap, are two runs, so no session undo offer
// takes versions of both stores (which UndoChangesOp refuses), and each
// offered run is undone whole.
func TestR5SplitAnAssistantsRunIsOneStores(t *testing.T) {
	cn, _ := versionsPrintedSplit(t)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,main")
	alice := access.AsUser("alice")
	trailers := history.CommitTrailers("Claude", "")
	for i, rel := range []string{"main/a.md", "dev/b.md", "main/a.md", "dev/b.md"} {
		text := "# X\n\n" + strings.Repeat("y", i+1) + "\n"
		if _, err := cn.LandWrites(context.Background(), store.Landing{User: "alice", Message: commitwords.Subject("Edit " + rel + trailers),
			Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
			t.Fatal(err)
		}
	}
	all, err := cn.WikiChanges(alice, history.ChangesOf{}, 100)
	if err != nil {
		t.Fatal(err)
	}
	runs := map[storage.StoreKey][]storage.VersionAt{}
	for v, o := range cn.UndoOffers(alice, all, history.ChangedTasks{}) {
		if len(o.Session) == 0 {
			continue
		}
		for _, s := range o.Session {
			if s.Store != v.Store {
				t.Errorf("the run offered at %v takes %v of another store: %v", v, s, o.Session)
			}
		}
		runs[v.Store] = o.Session
	}
	if len(runs["main"]) != 2 || len(runs["dev"]) != 2 {
		t.Fatalf("runs offered by store: %v; want main's 2 and dev's 2", runs)
	}
	ph := sharedtest.HoldPages(t, cn)
	for key, run := range runs {
		if _, err := cn.UndoChangesOp(ph, alice, run, "", nil); err != nil {
			t.Errorf("undo of %s's run %v: %v", key, run, err)
		}
	}
}
