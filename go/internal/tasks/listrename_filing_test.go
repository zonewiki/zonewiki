package tasks

import (
	"errors"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// A list's rename whose own landing is placed and not committed (its
// sync or its commit fails) is made: the other places land after it all
// the same, in Zonewiki's commits, so bob's pin, re-pointed in his
// registry, is never left on disk uncommitted, where the next commit
// taking it in would carry someone else's name.
func TestAListRenameNotCommittedStillLandsOtherPlaces(t *testing.T) {
	t.Parallel()
	storetest.OnDiskOnly(t, "a landing placed and not committed: SQLite's landing is all or nothing, with no sync step")
	for _, step := range []store.Step{store.StepSync, store.StepCommit} {
		t.Run(string(step), func(t *testing.T) {
			t.Parallel()
			cn := importOpContent(t)
			ph := sharedtest.HoldPages(t, cn)
			mustList(t, ph, cn, "alice", "board", false)
			if err := cn.PinListOp(access.AsUser("bob"), "board", "1"); err != nil {
				t.Fatal(err)
			}
			cn.Steps = func(s store.Step, l store.Landing) error {
				if s == step && strings.HasPrefix(string(l.Message), "Rename list #board") {
					return errors.New("the filing fails")
				}
				return nil
			}
			if _, err := cn.RenameListOp(ph, access.AsUser("alice"), "board", "plank", ""); err == nil {
				t.Fatal("the rename's filing didn't fail")
			}
			if st := storetest.GitIn(t, cn.Store, "~/bob/home", "status", "--porcelain", "-uall").Stdout; st != "" {
				t.Errorf("bob's pin left uncommitted:\n%s", st)
			}
		})
	}
}
