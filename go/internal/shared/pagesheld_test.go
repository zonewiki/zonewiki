// The page writes' lock as a value (PagesHeld, pagesheld.go):
// WithPagesLocked holds the lock while its callback runs, lets it go
// after, also after a panic, and hands out the value of its own Shared,
// which the zero value and another Shared's value are not.

package shared

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// WithPagesLocked holds the lock inside the callback, and its value is its
// own Shared's: not the zero value's, not another Shared's.
func TestWithPagesLockedHoldsItsOwnSharedsLock(t *testing.T) {
	sh, other := testShared(t, nil), testShared(t, nil)
	ran := false
	sh.WithPagesLocked(func(ph PagesHeld) {
		ran = true
		if sh.pagesMu.TryLock() {
			t.Fatal("the lock was free inside WithPagesLocked")
		}
		if !sh.holds(ph) {
			t.Error("WithPagesLocked's value doesn't hold its own Shared's lock")
		}
		if other.holds(ph) {
			t.Error("one Shared's value holds another's lock")
		}
		if sh.holds(PagesHeld{}) {
			t.Error("the zero value holds the lock")
		}
		if !other.pagesMu.TryLock() {
			t.Fatal("another Shared's lock taken by this one's WithPagesLocked")
		}
		other.pagesMu.Unlock()
	})
	if !ran {
		t.Fatal("the callback didn't run")
	}
	if !sh.pagesMu.TryLock() {
		t.Fatal("the lock still held after the callback")
	}
	sh.pagesMu.Unlock()
}

// A panic in the callback passes through WithPagesLocked, and the lock is
// free after it.
func TestWithPagesLockedLetsGoOnAPanic(t *testing.T) {
	sh := testShared(t, nil)
	func() {
		defer func() {
			if r := recover(); r != "planted" {
				t.Errorf("the panic didn't pass through: %v", r)
			}
		}()
		sh.WithPagesLocked(func(PagesHeld) {
			if sh.pagesMu.TryLock() {
				t.Error("the lock was free inside WithPagesLocked")
			}
			panic("planted")
		})
	}()
	if !sh.pagesMu.TryLock() {
		t.Fatal("the lock still held after a panic in the callback")
	}
	sh.pagesMu.Unlock()
}

// InVersion speaks of the last landing that wrote a file or took it away.
func TestInVersionIsOfTheLastLanding(t *testing.T) {
	testShared(t, nil).WithPagesLocked(func(ph PagesHeld) {
		text := func(rel string) storage.Write { return storage.Write{Rel: rel, Text: plaintest.TextPtr("x")} }
		for i, c := range []struct {
			writes  []storage.Write
			changed []string
			want    []string // of a, b and c
		}{
			{nil, nil, nil},
			{[]storage.Write{text("a"), text("b")}, []string{"a", "c"}, []string{"a", "c"}}, // c: a task file's, or taken along
			{[]storage.Write{text("a")}, nil, []string{"c"}},                                // written again, in no version
			{[]storage.Write{{Rel: "a", From: "c"}}, []string{"a"}, []string{"a"}},          // moved from where git holds nothing of it
			{[]storage.Write{{Rel: "a"}}, []string{"a"}, []string{"a"}},                     // taken away, in a version
		} {
			ph.landed(c.writes, storage.Landed{Changed: c.changed})
			var got []string
			for _, rel := range []string{"a", "b", "c"} {
				if ph.InVersion(rel) {
					got = append(got, rel)
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("after landing %d: %q in a version, want %q", i, got, c.want)
			}
		}
	})
}

// PagesPut names the pages that lie where a landing under ph put them: one
// that failed changes nothing, one without a version counts.
func TestPagesPutAreThoseInPlace(t *testing.T) {
	testShared(t, nil).WithPagesLocked(func(ph PagesHeld) {
		text := func(rel string) storage.Write { return storage.Write{Rel: rel, Text: plaintest.TextPtr("x")} }
		for i, c := range []struct {
			writes  []storage.Write
			written []string
			want    []string
		}{
			{nil, nil, nil},
			{[]storage.Write{text("b.md"), text("a.md"), text("t.json"), text("_assets/n.md")}, []string{"b.md", "a.md", "t.json", "_assets/n.md"}, []string{"a", "b"}},
			{[]storage.Write{text("c.md"), {Rel: "a.md"}}, nil, []string{"a", "b"}},                                     // nothing in place
			{[]storage.Write{text("c.md"), {Rel: "a.md"}}, []string{"c.md"}, []string{"a", "b", "c"}},                   // one of them failed
			{[]storage.Write{{Rel: "d.md", From: "b.md"}, {Rel: "a.md"}}, []string{"d.md", "a.md"}, []string{"c", "d"}}, // moved, taken away
			{[]storage.Write{{Rel: "d.md"}, {Rel: "d.md", From: "c.md"}}, []string{"d.md"}, []string{"d"}},              // named twice, in their order
		} {
			ph.landed(c.writes, storage.Landed{Written: c.written})
			if got := ph.PagesPut(); !slices.Equal(got, c.want) {
				t.Errorf("after landing %d: %q, want %q", i, got, c.want)
			}
		}
	})
}

// pagesHeldRefusals: run with each value a Shared's LandFiles and
// CommitThere must refuse: another Shared's, under that one's lock, and
// the zero value.
func pagesHeldRefusals(t *testing.T, run func(what string, ph PagesHeld)) {
	t.Helper()
	testShared(t, nil).WithPagesLocked(func(ph PagesHeld) { run("another Shared's value", ph) })
	run("the zero value", PagesHeld{})
}

// LandFiles refuses a PagesHeld not of its Shared before it writes
// anything, and says so in the log; the same landing under its own lock
// lands.
func TestLandFilesRefusesAnotherSharedsLock(t *testing.T) {
	sh := importOpContent(t)
	head := accesstest.HeadSHA(t, sh.Access)
	landA := func(ph PagesHeld) ([]string, error) {
		written, _, err := sh.LandFiles(ph, []FileLand{{Path: filepath.Join(sh.Cfg.Data, "main", "a.md"), Text: plaintest.TextPtr("# A\n")}},
			FileWrites{}, store.Landing{User: "alice", Message: "Add a"})
		return written, err
	}
	pagesHeldRefusals(t, func(what string, ph PagesHeld) {
		var written []string
		var err error
		log := plaintest.StderrOf(t, func() { written, err = landA(ph) })
		if err == nil || written != nil {
			t.Errorf("%s: LandFiles landed (%v, %v)", what, written, err)
		}
		if !strings.Contains(log, "LandFiles: called without this wiki's page lock") {
			t.Errorf("%s: the refusal wasn't logged: %q", what, log)
		}
	})
	if h := accesstest.HeadSHA(t, sh.Access); h != head {
		t.Errorf("a commit made: HEAD %s, was %s", h, head)
	}
	sh.WithPagesLocked(func(ph PagesHeld) {
		if _, err := landA(ph); err != nil || accesstest.HeadSHA(t, sh.Access) == head {
			t.Errorf("under its own lock: %v", err)
		}
	})
}

// CommitThere refuses a PagesHeld not of its Shared: a text left
// uncommitted stays so, until it is committed under its own lock.
func TestCommitThereRefusesAnotherSharedsLock(t *testing.T) {
	sh := importOpContent(t)
	head := accesstest.HeadSHA(t, sh.Access)
	accesstest.ByHand(t, sh.Access, "main/b.md", plaintest.TextPtr("# B\n"))
	pagesHeldRefusals(t, func(what string, ph PagesHeld) {
		if err := sh.CommitThere(ph, "alice", "Save b", false, filepath.Join(sh.Cfg.Data, "main", "b.md")); err == nil {
			t.Errorf("%s: CommitThere committed", what)
		}
	})
	if h := accesstest.HeadSHA(t, sh.Access); h != head {
		t.Errorf("a commit made: HEAD %s, was %s", h, head)
	}
	sh.WithPagesLocked(func(ph PagesHeld) {
		if err := sh.CommitThere(ph, "alice", "Save b", false, filepath.Join(sh.Cfg.Data, "main", "b.md")); err != nil || accesstest.HeadSHA(t, sh.Access) == head {
			t.Errorf("under its own lock: %v", err)
		}
	})
}

// KeepPendingPages, LandPlace and LandApart refuse a PagesHeld not of
// their Shared before they read or commit anything, also with nothing to
// commit or land, where they would else answer nothing done.
func TestTheLandingsRefuseAnotherSharedsLock(t *testing.T) {
	sh := importOpContent(t)
	pagesHeldRefusals(t, func(what string, ph PagesHeld) {
		if _, err := sh.KeepPendingPages(ph, nil, "pages"); err == nil {
			t.Errorf("%s: KeepPendingPages answered", what)
		}
		if _, _, err := sh.LandPlace(ph, &TheirPlace{}, nil, "Re-point", nil); err == nil {
			t.Errorf("%s: LandPlace answered", what)
		}
		if err := sh.LandApart(ph, access.Asker{}, "Re-point", nil, nil); err == nil {
			t.Errorf("%s: LandApart answered", what)
		}
	})
}
