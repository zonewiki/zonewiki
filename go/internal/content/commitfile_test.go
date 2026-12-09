package content

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
)

// CommitFile asks itself whether the user may commit the file, as the
// web's Commit and Commit all do: a viewer's commit of a shared page, or
// anyone's of a private page not theirs, is refused and commits nothing;
// a writer's commit of it lands.
func TestCommitFileRefusesWhoMayNotCommit(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	for _, rel := range []string{"index.md", "spaces/~/bob/notes.md"} {
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("# Changed\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	head := headSHA(t, cn)
	for _, c := range []struct {
		user, rel string
		kind      refusal.Refusal
	}{{"vera", "index.md", refusal.RefusedReadOnly}, {"alice", "spaces/~/bob/notes.md", refusal.RefusedNotFound}} {
		err := cn.CommitFile(access.AsUser(c.user), c.rel)
		if rf, refused := refusal.RefusalOf(err); !refused || rf.Kind != c.kind {
			t.Errorf("%s committing %s: %v, want a refusal of kind %d", c.user, c.rel, err, c.kind)
		}
		if got := headSHA(t, cn); got != head {
			t.Fatalf("%s's refused commit of %s committed (HEAD %s, was %s)", c.user, c.rel, got, head)
		}
	}
	if err := cn.CommitFile(access.AsUser("alice"), "index.md"); err != nil || headSHA(t, cn) == head {
		t.Errorf("alice's commit of index.md: %v, HEAD moved: %v", err, headSHA(t, cn) != head)
	}
}
