package content

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/access"
)

// A head git couldn't read when the scan of who changed the pages starts
// is the scan's error, as a failed log is: no "by" lines, not a wiki of no
// commit whose pages nobody changed (LC1).
func TestLastCommitsScanTakesAFailedHeadAsAnError(t *testing.T) {
	cn := lastCommitsWiki(t, true)
	commitPage(t, cn, "p.md", "alice", "Update p")
	failingGit(t, "rev-parse")
	if by := cn.WhoChanged(&Req{User: access.AsUser("alice")}); by != nil {
		t.Errorf("the head failed: known, p %q", whoOfP(t, cn, by))
	}
}

// A head git couldn't read when the repository moved leaves who changed
// the pages not known that time, and asked again the next.
func TestLastCommitsNowAsksAgainAfterAFailedHead(t *testing.T) {
	cn := lastCommitsWiki(t, true)
	commitPage(t, cn, "p.md", "alice", "Update p")
	alice := access.AsUser("alice")
	wantWho(t, "scanned", whoFor(t, cn, alice, "p"), map[string]string{"p": "by alice"})
	commitPage(t, cn, "p.md", "bob", "Update p again")
	t.Run("failing", func(t *testing.T) {
		failingGit(t, "rev-parse")
		if by := cn.WhoChanged(&Req{User: alice}); by != nil {
			t.Errorf("the head failed: known, p %q", whoOfP(t, cn, by))
		}
	})
	wantWho(t, "git again", whoFor(t, cn, alice, "p"), map[string]string{"p": "by bob"})
}

// whoOfP: what by says of p.md's last change.
func whoOfP(t *testing.T, cn *Content, by func(string, time.Time) string) string {
	t.Helper()
	st, err := os.Stat(filepath.Join(cn.Cfg.Data, "p.md"))
	if err != nil {
		t.Fatal(err)
	}
	return by("p", st.ModTime())
}
