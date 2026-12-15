package tasks

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
)

// Following a list looks up what alice unfollowed in one read of the task
// files, however many ids she unfollowed: not one read of every file and
// archive per id.
func TestFollowingAListReadsTheTaskFilesOnce(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	teamList(t, ph, cn, "alice")
	alice := access.AsUser("alice")
	ids := []string{
		"0a1b2c3d-0000-4000-8000-0000000f0001", "0a1b2c3d-0000-4000-8000-0000000f0002",
		"0a1b2c3d-0000-4000-8000-0000000f0003", "0a1b2c3d-0000-4000-8000-0000000f0004",
		"0a1b2c3d-0000-4000-8000-0000000f0005", "0a1b2c3d-0000-4000-8000-0000000f0006",
	}
	looked := func(unfollowed []string, on bool) int64 {
		cn.ChangeWatches("alice", func(w *shared.Watched) bool {
			w.Unfollowed = unfollowed
			return true
		})
		before := cn.TaskFiles.Looked()
		if _, err := cn.FollowListOp(alice, "team", on); err != nil {
			t.Fatal(err)
		}
		return cn.TaskFiles.Looked() - before
	}
	one := looked(ids[:1], true)
	six := looked(ids, false)
	if one == 0 || six != one {
		t.Errorf("following with one id unfollowed looked at %d task files, with six %d", one, six)
	}
}

// With nothing unfollowed, following a list reads no task file at all.
func TestFollowingAListWithNothingUnfollowedReadsNoTaskFile(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	teamList(t, ph, cn, "alice")
	cn.ChangeWatches("alice", func(w *shared.Watched) bool { w.Unfollowed = nil; return true })
	before := cn.TaskFiles.Looked()
	if _, err := cn.FollowListOp(access.AsUser("alice"), "team", true); err != nil {
		t.Fatal(err)
	}
	if n := cn.TaskFiles.Looked() - before; n != 0 {
		t.Errorf("following with nothing unfollowed looked at %d task files", n)
	}
}
