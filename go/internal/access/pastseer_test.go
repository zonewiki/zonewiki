package access

// Who reads the past: a PastSeer asked anew once the settings change, and
// a list's name in a commit's message hidden by the registries the commit
// had (tests moved from the wiki's changes_test.go).

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/taskmodel"
)

// movedGitAccess, a copy of the wiki tests' importOpWiki: users alice (in
// dev), bob and vera (a viewer), a home page, and git.
func movedGitAccess(t *testing.T) *Access {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	ac, _ := configAccess(t, entriesUser("alice", "groups = dev\n")+entriesUser("bob", "")+entriesUser("vera", "role = viewer\n"))
	if err := os.WriteFile(filepath.Join(ac.Cfg.Data, "index.md"), []byte("# Home\n\nWelcome.\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	ac.Cfg.GitEnabled = true
	ac.GitSetup()
	return ac
}

// movedHeadSHA, a copy of the wiki tests' headSHA: the commit HEAD names.
func movedHeadSHA(t *testing.T, ac *Access) string {
	t.Helper()
	return strings.TrimSpace(ac.RunGit("rev-parse", "HEAD").Stdout)
}

// What a PastSeer asked once is asked anew once other settings are in
// effect: a request held up past DrainWait sees a change come in, and
// a reader taken out of a space mustn't go on being told its files from
// what was asked of the settings before, any more than when each file is
// asked alone.
func TestAPastSeerAsksAnewOnceTheSettingsChange(t *testing.T) {
	t.Parallel()
	ac, _ := configAccess(t, "[user alice]\npassword = "+people.HashPassword("a")+"\ngroups = dev\n[user bob]\npassword = "+people.HashPassword("b")+"\n")
	past := ac.PastSeer(AsUser("alice"))
	if !past.At("spaces/dev/plan.md", "") {
		t.Fatal("alice, in dev, doesn't see spaces/dev/plan.md")
	}
	if err := ac.SetSpaceMembers("", "dev", []people.SpaceEntry{{Who: "bob", Role: people.SpaceOwns}}); err != nil {
		t.Fatal(err)
	}
	if ac.CanSeeInHistoryAt(AsUser("alice"), "spaces/dev/plan.md", "") {
		t.Fatal("alice still in dev once its list names bob alone")
	}
	if past.At("spaces/dev/plan.md", "") {
		t.Error("the PastSeer still tells alice spaces/dev/plan.md, from the settings before")
	}
}

// A registry committed that doesn't parse hides a list's name from who
// doesn't see its space.
func TestAListNameStaysHiddenWhenItsRegistryDoesntParse(t *testing.T) {
	ac := movedGitAccess(t)
	path := ac.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev"))
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not json"), 0o666); err != nil {
		t.Fatal(err)
	}
	rel, _ := ac.WikiRel(path)
	msg := "Change list #secretboard"
	if r := ac.RunGit("add", "--", rel); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if r := ac.RunGit("commit", "-qm", msg); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	sha := movedHeadSHA(t, ac)
	if got, hidden := ac.HideCommitNames(AsUser("bob"), sha, msg, []string{rel}), MsgListChangedHidden.With().String(); got != hidden {
		t.Errorf("bob, registry not JSON: %q, want %q", got, hidden)
	}
}

// A first commit has no before to read: a registry it holds still tells
// which lists it names, and a list not in it isn't hidden.
func TestAFirstCommitsRegistryIsReadWithoutABefore(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	ac, _ := configAccess(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\ngroups = dev\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	path := ac.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev"))
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"lists":[{"name":"secretboard"}]}`), 0o666); err != nil {
		t.Fatal(err)
	}
	ac.Cfg.GitEnabled = true
	if err := ac.GitSetup(); err != nil {
		t.Fatal(err)
	}
	sha := movedHeadSHA(t, ac)
	if p := strings.TrimSpace(ac.RunGit("log", "-1", "--format=%P", sha).Stdout); p != "" {
		t.Fatalf("HEAD has parents %q, want a first commit", p)
	}
	rel, _ := ac.WikiRel(path)
	for _, c := range []struct{ msg, want string }{
		{"Add list #board", "Add list #board"},
		{"Add list #secretboard", MsgListChangedHidden.With().String()},
	} {
		for _, user := range []string{"alice", "bob"} {
			want := c.want
			if user == "alice" {
				want = c.msg
			}
			if got := ac.HideCommitNames(AsUser(user), sha, c.msg, []string{rel}); got != want {
				t.Errorf("%s, %q: %q, want %q", user, c.msg, got, want)
			}
		}
	}
}
