package content

import (
	"errors"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/store"
)

// A list's rename whose filing fails (at its sync, or placed
// and not committed) still commits what it wrote of other places: bob's
// pin, re-pointed in his registry, isn't left on disk uncommitted, where
// the next commit taking it in would carry someone else's name.
func TestAListRenameWhoseFilingFailsCommitsOtherPlacesFiles(t *testing.T) {
	t.Parallel()
	for _, step := range []store.Step{store.StepSync, store.StepCommit} {
		t.Run(string(step), func(t *testing.T) {
			t.Parallel()
			cn := importOpContent(t)
			mustList(t, cn, "alice", "board", false)
			if err := cn.PinListOp(access.AsUser("bob"), "board", "1"); err != nil {
				t.Fatal(err)
			}
			cn.Steps = func(s store.Step, l store.Landing) error {
				if s == step && strings.HasPrefix(l.Message, "Rename list #board") {
					return errors.New("the filing fails")
				}
				return nil
			}
			if _, err := cn.RenameListOp(access.AsUser("alice"), "board", "plank", ""); err == nil {
				t.Fatal("the rename's filing didn't fail")
			}
			if st := cn.RunGit("status", "--porcelain", "-uall").Stdout; strings.Contains(st, "spaces/~/bob/") {
				t.Errorf("bob's pin left uncommitted:\n%s", st)
			}
		})
	}
}
