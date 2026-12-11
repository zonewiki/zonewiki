package content

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A page moved between a user's personal space and a private space of
// theirs asks nothing, as a move inside one space: nobody gains or loses
// it (docs/spec/spaces.md, Share… between spaces). Into another user's
// folder it still asks.
func TestAMoveBetweenOnesPrivateSpacesAsksNothing(t *testing.T) {
	cn := spacesWiki(t)
	writeSpace(t, cn, "~alice/journal", "title = Journal\n")
	writeSpace(t, cn, "~alice/papers", "title = Papers\n")
	for from, to := range map[string]string{"spaces/~/alice/x": "spaces/~/alice/journal/x", "spaces/~/alice/journal/x": "spaces/~/alice/papers/x"} {
		if ask := cn.MoveQuestion(map[string]string{from: to}); ask != nil {
			t.Errorf("%s → %s asks %q", from, to, ask.Said)
		}
	}
	if cn.MoveQuestion(map[string]string{"spaces/~/alice/journal/x": "spaces/~/bob/x"}) == nil {
		t.Error("into bob's folder asks nothing")
	}
}

// A page leaving alice's private space takes copies of her uploads alone:
// a link she wrote to bob's (his personal space's, his private space of
// the same name) names nothing of hers, and stays as it is
// (docs/spec/spaces.md, Moving pages between spaces).
func TestAPageLeavingAPrivateSpaceTakesNoOtherUsersUploads(t *testing.T) {
	cn := spacesWiki(t)
	writeSpace(t, cn, "~alice/journal", "title = Journal\n")
	writeSpace(t, cn, "~bob/journal", "title = His\n")
	writeSpace(t, cn, "dev", "members = alice:owns, bob:writes\n")
	for _, f := range []string{"spaces/~/bob/_assets/s.png", "spaces/~/bob/journal/_assets/s.png", "spaces/~/alice/journal/_assets/j.png", "spaces/~/alice/journal/p.md"} {
		path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("# P\n![](/spaces/~bob/_assets/s.png) ![](/spaces/~bob/journal/_assets/s.png) ![](/spaces/~alice/journal/_assets/j.png)\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	plan, err := cn.PlanUploads(map[string]string{"spaces/~/alice/journal/p": "spaces/dev/p"})
	if err != nil || len(plan.Copies) != 1 || !strings.HasSuffix(plan.Copies[0].Src, filepath.FromSlash("alice/journal/_assets/j.png")) {
		t.Errorf("copies %+v, %v", plan.Copies, err)
	}
}
