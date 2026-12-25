package pages

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/store/storetest"
)

// A page leaving alice's private space takes copies of her uploads alone:
// a link she wrote to bob's (his personal space's, his private space of
// the same name) names nothing of hers, and stays as it is
// (docs/spec/spaces.md, Moving pages between spaces).
func TestAPageLeavingAPrivateSpaceTakesNoOtherUsersUploads(t *testing.T) {
	cn := spacesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "~alice/journal", "title = Journal\n")
	accesstest.WriteSpace(t, cn.Access, "~bob/journal", "title = His\n")
	accesstest.WriteSpace(t, cn.Access, "dev", "members = alice:owns, bob:writes\n")
	storetest.GitOn(t, cn.Store, "~/bob/home", "~/bob/journal", "~/alice/journal") // each a store
	for _, f := range []string{layouttest.Uploads(layouttest.Own("bob"), "s.png"), layouttest.Uploads(layouttest.Private("bob", "journal"), "s.png"), layouttest.Uploads(layouttest.Private("alice", "journal"), "j.png"), layouttest.Private("alice", "journal", "p.md")} {
		accesstest.ByHand(t, cn.Access, f, storeText("# P\n![](/uploads/~bob/s.png) ![](/spaces/~bob/journal/_assets/s.png) ![](/uploads/~alice/journal/j.png)\n"))
	}
	plan, err := cn.PlanUploads(map[string]string{layouttest.Private("alice", "journal", "p"): layouttest.Space("dev", "p")})
	if err != nil || len(plan.Copies) != 1 || !strings.HasSuffix(plan.Copies[0].Src, filepath.FromSlash("alice/journal/_assets/j.png")) {
		t.Errorf("copies %+v, %v", plan.Copies, err)
	}
}
