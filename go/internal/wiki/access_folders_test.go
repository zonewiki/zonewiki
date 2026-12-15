package wiki_test

import (
	"os/exec"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki/wikitest"
)

// What lies uncommitted in a group's folder that the writer isn't in, or
// in another user's, is committed first, under the folder's name: as
// Zonewiki's for a group, as the user's for theirs.
func TestOthersFilesInAGroupsFolderAreSavedUnderItsName(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, c := range []struct{ files, want string }{
		{"spaces/dev/a.md spaces/dev/b.md", "Save 2 files in spaces/dev"},
		{"spaces/~/alice/a.md spaces/~/alice/notes/b.md", "Save 2 files in spaces/~/alice"},
	} {
		wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\ngroups = dev\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
		wk.Cfg.Caps.History = true
		wk.GitSetup()
		for _, rel := range strings.Fields(c.files) {
			wikitest.WritePage(t, wk, rel)
		}
		if err := wk.Pages.CommitOthersDrafts(access.AsUser("bob"), nil); err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(wk.RunGit("log", "-1", "--format=%s").Stdout); got != c.want {
			t.Errorf("the commit of %s: %q, want %q", c.files, got, c.want)
		}
	}
}
