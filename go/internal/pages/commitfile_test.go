package pages

import (
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
)

// CommitFile asks itself whether the user may commit the file, as the
// web's Commit and Commit all do: a viewer's commit of a shared page, or
// anyone's of a private page not theirs, is refused and commits nothing;
// a writer's commit of it lands.
func TestCommitFileRefusesWhoMayNotCommit(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	for _, rel := range []string{"main/index.md", layouttest.Own("bob", "notes.md")} {
		x3Draft(t, cn, rel, "# Changed\n")
	}
	head := accesstest.Head(t, cn.Access)
	for _, c := range []struct {
		user, rel string
		kind      refusal.Refusal
	}{{"vera", "main/index.md", refusal.RefusedReadOnly}, {"alice", layouttest.Own("bob", "notes.md"), refusal.RefusedNotFound}} {
		err := cn.CommitFile(ph, access.AsUser(c.user), c.rel)
		if rf, refused := refusal.RefusalOf(err); !refused || rf.Kind != c.kind {
			t.Errorf("%s committing %s: %v, want a refusal of kind %d", c.user, c.rel, err, c.kind)
		}
		if got := accesstest.Head(t, cn.Access); got != head {
			t.Fatalf("%s's refused commit of %s committed (HEAD %s, was %s)", c.user, c.rel, got, head)
		}
	}
	if err := cn.CommitFile(ph, access.AsUser("alice"), "main/index.md"); err != nil || accesstest.Head(t, cn.Access) == head {
		t.Errorf("alice's commit of index.md: %v, HEAD moved: %v", err, accesstest.Head(t, cn.Access) != head)
	}
	if v := accesstest.Change(t, cn.Access, accesstest.Head(t, cn.Access)); v.Author != "alice" || !slices.Equal(accesstest.ChangedFiles(t, cn.Access, string(v.ID)), []string{"main/index.md"}) {
		t.Errorf("alice's commit: by %q, of %v", v.Author, accesstest.ChangedFiles(t, cn.Access, string(v.ID)))
	}
	if got := accesstest.Text(cn.Access, "main/index.md"); got != "# Changed\n" {
		t.Errorf("index.md after alice's commit: %q", got)
	}
}
