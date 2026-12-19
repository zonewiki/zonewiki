package pages

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
)

// A page leaving alice's private space takes copies of her uploads alone:
// a link she wrote to bob's (his personal space's, his private space of
// the same name) names nothing of hers, and stays as it is
// (docs/spec/spaces.md, Moving pages between spaces).
func TestAPageLeavingAPrivateSpaceTakesNoOtherUsersUploads(t *testing.T) {
	cn := spacesWiki(t)
	writeSpace(t, cn, "~alice/journal", "title = Journal\n")
	writeSpace(t, cn, "~bob/journal", "title = His\n")
	writeSpace(t, cn, "dev", "members = alice:owns, bob:writes\n")
	for _, f := range []string{layouttest.Uploads(layouttest.Own("bob"), "s.png"), layouttest.Uploads(layouttest.Own("bob", "journal"), "s.png"), layouttest.Uploads(layouttest.Own("alice", "journal"), "j.png"), layouttest.Own("alice", "journal/p.md")} {
		storeByHand(t, cn, f, storeText("# P\n![](/spaces/~bob/_assets/s.png) ![](/spaces/~bob/journal/_assets/s.png) ![](/spaces/~alice/journal/_assets/j.png)\n"))
	}
	plan, err := cn.PlanUploads(map[string]string{layouttest.Own("alice", "journal/p"): layouttest.Space("dev", "p")})
	if err != nil || len(plan.Copies) != 1 || !strings.HasSuffix(plan.Copies[0].Src, filepath.FromSlash("alice/journal/_assets/j.png")) {
		t.Errorf("copies %+v, %v", plan.Copies, err)
	}
}
