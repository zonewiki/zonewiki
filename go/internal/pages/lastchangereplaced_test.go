package pages

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// lastReplacedUnread: a wiki whose dev couldn't be read once, and can be
// again since, its wait not over.
func lastReplacedUnread(t *testing.T) (*Pages, *time.Time) {
	t.Helper()
	storeOnDiskOnly(t, "a space's folder that can't be read; a damaged row leaves the history readable")
	pg, now := lastAgainWiki(t)
	lastAgainSays(t, pg, "bob", "dev/a")
	mend := lastAgainShut(t, pg)
	lastAgainSays(t, pg, "bob", "main/a")
	mend()
	if got := pg.LastCommitsUnread(); !slices.Equal(got, []string{"dev"}) {
		t.Fatalf("unread: %q", got)
	}
	return pg, now
}

// lastReplacedKnown: whether a last commit of slug is kept.
func lastReplacedKnown(pg *Pages, slug string) bool {
	pg.LastCommits.RLock()
	defer pg.LastCommits.RUnlock()
	_, ok := pg.LastCommits.Pages[slug+".md"]
	return ok
}

// lastReplacedAnew: another dev made in the place of the one there, with
// one page, dev/z, by alice.
func lastReplacedAnew(t *testing.T, pg *Pages) {
	t.Helper()
	keys := pg.HistoryKeys()
	pg.SplitStores(pg.Layout(), slices.DeleteFunc(slices.Clone(keys), func(k storage.StoreKey) bool { return k == "dev" }))
	dir := filepath.Join(pg.Cfg.Data, "dev")
	if err := os.Rename(dir, filepath.Join(t.TempDir(), "old")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	pg.SplitStores(pg.Layout(), keys)
	storetest.GitOn(t, pg.Store, "dev")
	pg.PageStore() // opened before the landing
	r5SplitLand(t, pg, "alice", "dev/z.md", r5SplitText("# Z\n"))
}

// lastReplacedUntold: the wiki's folder taken anew, so that its stores
// can't be told until they are read.
func lastReplacedUntold(t *testing.T, pg *Pages) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(pg.Cfg.Data, store.FormatFileName), []byte("4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := pg.TakeFolder(pg.Cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := pg.HistoryMarks(); err == nil {
		t.Fatal("the stores are told")
	}
}

// A space made anew at the key of one that is unread isn't the one before:
// nothing kept of that one's pages is told of it, and it is scanned at once.
func TestLastCommitsForgetAReplacedSpace(t *testing.T) {
	pg, _ := lastReplacedUnread(t)
	lastReplacedAnew(t, pg)
	if got := lastAgainSays(t, pg, "alice", "main/a", "dev/z"); !slices.Equal(got, []string{"by bob", "by alice"}) {
		t.Errorf("alice: %q", got)
	}
	if lastReplacedKnown(pg, "dev/a") || len(pg.LastCommitsUnread()) != 0 {
		t.Errorf("of the dev before: dev/a kept %v, unread %q", lastReplacedKnown(pg, "dev/a"), pg.LastCommitsUnread())
	}
}

// A space gone while it is unread takes along what was kept of it.
func TestLastCommitsForgetAnUnreadSpaceThatIsGone(t *testing.T) {
	pg, _ := lastReplacedUnread(t)
	marks := must(pg.HistoryMarks())
	delete(marks, "dev")
	pg.forgetStores(marks)
	if lastReplacedKnown(pg, "dev/a") || !lastReplacedKnown(pg, "main/a") || len(pg.LastCommitsUnread()) != 0 {
		t.Errorf("dev/a kept %v, main/a kept %v, unread %q", lastReplacedKnown(pg, "dev/a"), lastReplacedKnown(pg, "main/a"), pg.LastCommitsUnread())
	}
}

// While the stores can't be told, who changed the pages isn't known, and
// what is known and what is unread stay as they are.
func TestLastCommitsStayWhileTheStoresCantBeTold(t *testing.T) {
	storeOnDiskOnly(t, "a table of the stores: a wiki kept whole has one")
	pg, _ := lastReplacedUnread(t)
	lastReplacedUntold(t, pg)
	if pg.LastCommitsNow(nil) {
		t.Error("known though the stores can't be told")
	}
	if got := pg.LastCommitsUnread(); !slices.Equal(got, []string{"dev"}) || !lastReplacedKnown(pg, "main/a") {
		t.Errorf("unread %q, want dev; main/a kept: %v", got, lastReplacedKnown(pg, "main/a"))
	}
}

// A space replaced after the first scan was started ahead of a search, and
// before anyone asked for what it read, isn't the one that scan couldn't
// read: it is scanned at once, not after that one's wait.
func TestLastCommitsForgetASpaceReplacedAfterAScanStartedAhead(t *testing.T) {
	storeOnDiskOnly(t, "a space's folder that can't be read; a damaged row leaves the history readable")
	pg, _ := lastAgainWiki(t)
	mend := lastAgainShut(t, pg)
	pg.LastCommitsSoon(nil)
	<-pg.LastCommits.done
	mend()
	if got := pg.LastCommitsUnread(); !slices.Equal(got, []string{"dev"}) {
		t.Fatalf("unread: %q", got)
	}
	lastReplacedAnew(t, pg)
	if got := lastAgainSays(t, pg, "alice", "main/a", "dev/z"); !slices.Equal(got, []string{"by bob", "by alice"}) {
		t.Errorf("alice: %q", got)
	}
}

// Where a scan has to list the pages again and can't, the stores it was
// for are unread, what was known of their pages kept: not read as stores
// without a page.
func TestLastCommitsTakeNoStoreAsReadOnAFailedSecondListing(t *testing.T) {
	storeOnDiskOnly(t, "a table of the stores: a wiki kept whole has one")
	pg, _ := lastAgainWiki(t)
	lastAgainSays(t, pg, "bob", "main/a")
	keys := pg.HistoryKeys()
	hs := pg.openStores(keys)
	for key, o := range hs {
		o.at.stamp = "" // may have moved since the listing
		hs[key] = o
	}
	lastReplacedUntold(t, pg)
	lc := &pg.LastCommits
	lc.Lock()
	pg.startScan(nil, access.Unlisted{}, hs)
	done := lc.done
	lc.Unlock()
	<-done
	if got := pg.LastCommitsUnread(); len(got) != len(keys) || !lastReplacedKnown(pg, "main/a") || !lastReplacedKnown(pg, "dev/a") {
		t.Errorf("unread %q, want %q; main/a kept %v, dev/a kept %v", got, keys, lastReplacedKnown(pg, "main/a"), lastReplacedKnown(pg, "dev/a"))
	}
}

// lastStampFails: a history whose stamp can't be read.
type lastStampFails struct{ storage.History }

func (lastStampFails) Stamp(context.Context) (storage.Stamp, error) {
	return storage.Stamp{}, os.ErrPermission
}

// A store whose stamp can't be read, neither when it was opened nor at its
// head, may have moved in between.
func TestLastCommitsTakeAStoreWithoutAStampAsMoved(t *testing.T) {
	pg, _ := lastAgainWiki(t)
	hs := pg.openStores([]storage.StoreKey{pg.HistoryKeys()[0]})
	if pg.readHeads(hs) {
		t.Error("moved though nothing was landed")
	}
	for key, o := range hs {
		h := lastStampFails{o.h}
		hs[key] = openedStore{h: h, at: lastAt{stamp: stampOf(h)}}
	}
	if !pg.readHeads(hs) {
		t.Error("not moved though its stamp can't be read")
	}
}

// A look at an unread space whose result comes too late is dropped: after
// a scan began it is made again at the next request; of a space replaced
// meanwhile nothing is taken.
func TestLastCommitsDropALateLook(t *testing.T) {
	late := func(t *testing.T, meanwhile func(pg *Pages)) (*Pages, *time.Time) {
		pg, now := lastReplacedUnread(t)
		r5SplitLand(t, pg, "alice", "dev/a.md", r5SplitText("# A\n\nalice's\n"))
		*now = now.Add(time.Minute)
		lc := &pg.LastCommits
		lc.moves.Lock() // the look waits for it before it hands anything over
		pg.tryUnreadAgain()
		again := lc.again
		meanwhile(pg)
		lc.moves.Unlock()
		if again == nil {
			t.Fatal("not looked at")
		}
		<-again
		return pg, now
	}
	t.Run("a scan began", func(t *testing.T) {
		pg, _ := late(t, func(pg *Pages) {
			pg.LastCommits.Lock()
			pg.LastCommits.done = make(chan struct{})
			close(pg.LastCommits.done)
			pg.LastCommits.Unlock()
		})
		if got := pg.LastCommitsUnread(); !slices.Equal(got, []string{"dev"}) {
			t.Fatalf("taken though a scan began: unread %q", got)
		}
		if !lastAgainLooked(pg) {
			t.Error("not looked at again at the next request")
		}
		if got := lastAgainSays(t, pg, "bob", "dev/a"); got[0] != "by alice" {
			t.Errorf("then: %q", got)
		}
	})
	t.Run("replaced", func(t *testing.T) {
		pg, _ := late(t, func(pg *Pages) {
			marks := must(pg.HistoryMarks())
			marks["dev"]++
			pg.forgetStores(marks)
		})
		pg.LastCommits.RLock()
		defer pg.LastCommits.RUnlock()
		if _, at := pg.LastCommits.at["dev"]; at || len(pg.LastCommits.unread) != 0 {
			t.Errorf("taken of the space before: its head %v, unread %v", at, pg.LastCommits.unread)
		}
	})
}

// A history that couldn't be read once is read on from where it was, not
// from its start again; a page landed meanwhile is known then.
func TestLastCommitsReadOnAfterAFailure(t *testing.T) {
	pg, now := lastReplacedUnread(t)
	r5SplitLand(t, pg, "alice", "dev/new.md", r5SplitText("# New\n"))
	*now = now.Add(time.Minute)
	scanned, walks := pg.scannedCommits.Load(), pg.PageWalks.Load()
	if !lastAgainLooked(pg) {
		t.Fatal("not looked at")
	}
	if n, w := pg.scannedCommits.Load()-scanned, pg.PageWalks.Load()-walks; n != 0 || w != 0 {
		t.Errorf("%d commits scanned and the pages listed %d times, want neither", n, w)
	}
	if got := lastAgainSays(t, pg, "bob", "dev/a", "dev/new"); !slices.Equal(got, []string{"by bob", "by alice"}) {
		t.Errorf("bob: %q", got)
	}
}

// Pages that weren't listed at the scan are still looked for after the
// history failed too: reading on from the head known would lose them.
func TestLastCommitsScanPartsAfterTheHistoryFailedToo(t *testing.T) {
	pg, now := lastReplacedUnread(t)
	lc := &pg.LastCommits
	lc.Lock()
	u := lc.unread["dev"]
	u.whole = false
	lc.unread["dev"] = u
	delete(lc.Pages, "dev/a.md") // as a scan leaves it that couldn't list dev
	pg.unreadLocked("dev", nil, []string{"dev"})
	pg.unreadLocked("dev", os.ErrPermission, nil)
	lc.Unlock()
	*now = now.Add(time.Hour)
	lastAgainLooked(pg)
	if got := lastAgainSays(t, pg, "bob", "dev/a"); got[0] != "by bob" {
		t.Errorf("dev/a: %q", got)
	}
}

// lastHeadHook: a SQLite store whose Head calls before first.
type lastHeadHook struct {
	storage.Store
	before func()
}

func (s lastHeadHook) Head(ctx context.Context) (storage.Version, error) {
	s.before()
	return s.Store.Head(ctx)
}

// A page landed just before the head of its space is read, after the pages
// were listed for a scan or before they are for a look at what was unread,
// isn't lost: it is known at the next request.
func TestLastCommitsKnowAPageLandedBesideAScanOnEveryStore(t *testing.T) {
	land := func(t *testing.T, pg *Pages) {
		if _, err := pg.LandWrites(context.Background(), store.Landing{User: "alice", Message: "Add dev/new",
			Writes: []storage.Write{{Rel: "dev/new.md", Text: r5SplitText("# New\n")}}}); err != nil {
			t.Error(err)
		}
	}
	check := func(t *testing.T, arm func(pg *Pages), landed func() bool) {
		for _, when := range []string{"at the first scan", "at a look again"} {
			t.Run(when, func(t *testing.T) {
				pg, now := lastAgainWiki(t)
				if when == "at a look again" {
					breaks := lastAgainShut
					if store.OpenerInUse() != nil {
						breaks = lastAgainDamage
					}
					mend := breaks(t, pg)
					lastAgainSays(t, pg, "bob", "main/a")
					mend()
					*now = now.Add(time.Minute)
				}
				arm(pg)
				pg.LastCommitsNow(nil)
				lastAgainLooked(pg)
				if !landed() {
					t.Fatal("no page landed beside the scan")
				}
				if got := lastAgainSays(t, pg, "bob", "dev/a", "dev/new"); !slices.Equal(got, []string{"by bob", "by alice"}) {
					t.Errorf("bob: %q", got)
				}
			})
		}
	}
	t.Run("git", func(t *testing.T) {
		storeOnDiskOnly(t, "git's own case")
		real, err := exec.LookPath("git")
		if err != nil {
			t.Skip("no git")
		}
		bin := t.TempDir()
		flag := filepath.Join(bin, "armed")
		script := `#!/bin/sh
case "$PWD $* " in *dev*rev-parse*) if [ -f '` + flag + `' ]; then
	dir=$(cat '` + flag + `') && rm '` + flag + `'
	(unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE; cd "$dir" && echo '# New' > new.md && '` + real + `' add new.md &&
		'` + real + `' -c user.name=alice -c user.email=alice@zone commit -q -m 'Add dev/new' new.md) >&2
fi;; esac
exec '` + real + `' "$@"
`
		if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		check(t, func(pg *Pages) {
			if err := os.WriteFile(flag, []byte(filepath.Join(pg.Cfg.Data, "dev")), 0o644); err != nil {
				t.Fatal(err)
			}
		}, func() bool { _, err := os.Stat(flag); return os.IsNotExist(err) })
	})
	t.Run("sqlite", func(t *testing.T) {
		var armed *Pages
		x4WrapStores(t, "the SQLite store is in the build with the tag sqlitestore alone", func(s storage.Store) storage.Store {
			return lastHeadHook{Store: s, before: func() {
				if pg := armed; pg != nil {
					armed = nil
					land(t, pg)
				}
			}}
		})
		check(t, func(pg *Pages) { armed = pg }, func() bool { return armed == nil })
	})
}
