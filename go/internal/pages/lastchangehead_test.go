package pages

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
)

// A head git couldn't read when the scan of who changed the pages starts
// leaves them not known yet: no "by" lines, not a wiki of no commit whose
// pages nobody changed (LC1); and it is read again after a minute, not
// only after a restart.
func TestLastCommitsScanTakesAFailedHeadAsNotKnownYet(t *testing.T) {
	storeOnDiskOnly(t, "git rev-parse failing")
	cn := lastCommitsWiki(t)
	accesstest.CommitPage(t, cn.Access, "main/p.md", "alice", "Update p")
	alice := access.AsUser("alice")
	t.Run("failing", func(t *testing.T) {
		plaintest.FailingGit(t, "rev-parse")
		for range 2 {
			if by := cn.WhoChanged(&shared.Req{User: alice}); by != nil {
				t.Errorf("the head failed: known, p %q", whoOfP(t, cn, by))
			}
		}
	})
	lastAgainMinute(cn)
	wantWho(t, "git again", whoFor(t, cn, alice, "main/p"), map[string]string{"main/p": "by alice"})
}

// A head git couldn't read when the repository moved leaves who changed
// the pages not known, and is asked again after a minute.
func TestLastCommitsNowAsksAgainAfterAFailedHead(t *testing.T) {
	storeOnDiskOnly(t, "git rev-parse failing")
	cn := lastCommitsWiki(t)
	accesstest.CommitPage(t, cn.Access, "main/p.md", "alice", "Update p")
	alice := access.AsUser("alice")
	wantWho(t, "scanned", whoFor(t, cn, alice, "main/p"), map[string]string{"main/p": "by alice"})
	accesstest.CommitPage(t, cn.Access, "main/p.md", "bob", "Update p again")
	t.Run("failing", func(t *testing.T) {
		plaintest.FailingGit(t, "rev-parse")
		if by := cn.WhoChanged(&shared.Req{User: alice}); by != nil && whoOfP(t, cn, by) != "" {
			t.Errorf("the head failed: known, p %q", whoOfP(t, cn, by))
		}
	})
	lastAgainMinute(cn)
	wantWho(t, "git again", whoFor(t, cn, alice, "main/p"), map[string]string{"main/p": "by bob"})
}

// A request that ended before its pages were listed starts no scan of
// who changed them, the first time or when the repository moved: the
// scan's "no page has a last commit" would be every later request's
// (review B4.3a1 M1). The next request's scan knows them.
func TestLastCommitsTakeNoListingOfAnEndedRequest(t *testing.T) {
	cn := lastCommitsWiki(t)
	accesstest.CommitPage(t, cn.Access, "main/p.md", "alice", "Update p")
	alice := access.AsUser("alice")
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	cn.WhoChanged(&shared.Req{User: alice, Ctx: ended})
	wantWho(t, "after an ended request", whoFor(t, cn, alice, "main/p"), map[string]string{"main/p": "by alice"})
	accesstest.CommitPage(t, cn.Access, "main/p.md", "bob", "Update p again")
	cn.WhoChanged(&shared.Req{User: alice, Ctx: ended})
	wantWho(t, "moved, after an ended request", whoFor(t, cn, alice, "main/p"), map[string]string{"main/p": "by bob"})
}

// whoOfP: what by says of p.md's last change.
func whoOfP(t *testing.T, cn *Pages, by func(string, time.Time) string) string {
	t.Helper()
	st, err := cn.PageStore().Stat(context.Background(), "main/p")
	if err != nil {
		t.Fatal(err)
	}
	return by("main/p", st.Modified)
}

// The scan reads the repository the wiki was in when it started, though
// the wiki moved to another before its goroutine ran (a test's swap): the
// reader is taken before (review 6.4-C2 L2). One processor, so that the
// goroutine runs only once the test waits for it, after the move.
func TestLastCommitsScanReadsTheRepositoryItStartedIn(t *testing.T) {
	cn := lastCommitsWiki(t)
	accesstest.CommitPage(t, cn.Access, "main/p.md", "alice", "Update p")
	other := lastCommitsWiki(t)
	accesstest.CommitPage(t, other.Access, "main/p.md", "bob", "Update p")
	data, pages, keys := cn.Cfg.Data, (&shared.Req{User: access.AsUser("alice")}).PageFiles(cn.Shared), cn.HistoryKeys()
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	lc := &cn.LastCommits
	lc.Lock()
	lc.Wiki, lc.done = data, nil
	cn.startScan(pages, access.Unlisted{}, cn.openStores(keys))
	cn.Cfg.Data = other.Cfg.Data
	done := lc.done
	lc.Unlock()
	<-done
	cn.Cfg.Data = data
	lc.RLock()
	c, ok := lc.Pages["main/p.md"]
	lc.RUnlock()
	if !ok || c.Author != "alice" {
		t.Errorf("p's last commit: %+v %v", c, ok)
	}
}

// Nor when the history was rewritten (a reset: the head it knew is no
// longer in it), which scans the history anew: a request whose listing
// failed starts no scan, which would know no page's last commit (review
// B4.3a1 r2 L2); the next request's does.
func TestLastCommitsNowScansNothingOnAFailedListingAfterARewrite(t *testing.T) {
	storeOnDiskOnly(t, "a history rewritten by git reset")
	cn := lastCommitsWiki(t)
	accesstest.CommitPage(t, cn.Access, "main/p.md", "alice", "Update p")
	alice := access.AsUser("alice")
	wantWho(t, "scanned", whoFor(t, cn, alice, "main/p"), map[string]string{"main/p": "by alice"})
	accesstest.CommitPage(t, cn.Access, "main/p.md", "bob", "Update p again")
	wantWho(t, "moved", whoFor(t, cn, alice, "main/p"), map[string]string{"main/p": "by bob"})
	if r := storetest.GitIn(t, cn.Store, "main", "reset", "-q", "--hard", "HEAD~1"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(cn.Cfg.Data, "main", "p.md"), past, past); err != nil {
		t.Fatal(err)
	}
	lc := &cn.LastCommits
	lc.RLock()
	scan := lc.done
	lc.RUnlock()
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	cn.LastCommitsNow(&shared.Req{User: alice, Ctx: ended})
	lc.RLock()
	started := lc.done != scan
	lc.RUnlock()
	if started {
		t.Error("a scan started on a listing that failed")
	}
	wantWho(t, "rewritten", whoFor(t, cn, alice, "main/p"), map[string]string{"main/p": "by alice"})
}
