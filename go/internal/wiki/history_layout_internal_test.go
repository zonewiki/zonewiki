package wiki

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A stranger's sign-up never takes the name of a user whose private folder
// the history holds from before spaces/ (private/<name>/, in any case):
// that history is read by a user of the name (HistoryPlaceOf), so the name
// is taken, as it was before the folders moved (userNameHasHistory).
func TestASignupNameWithAnOldFolderIsTaken(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := testWiki(t, nil)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	for _, rel := range []string{"private/carol/x.md", "Private/Dora/x.md"} {
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o777)
		_ = os.WriteFile(p, []byte("# X\n"), 0o666)
		if err := wk.GitCommit("", "Save", p); err != nil {
			t.Fatal(err)
		}
		_ = os.RemoveAll(filepath.Dir(p))
		if err := wk.GitCommit("", "Delete", p); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]bool{"carol": true, "dora": true, "dave": false} {
		if got := wk.userNameHasHistory(name); got != want {
			t.Errorf("userNameHasHistory(%s) = %v", name, got)
		}
	}
	// Left on disk there, not committed: taken too.
	p := filepath.Join(wk.Cfg.Data, "private", "erin", "x.md")
	_ = os.MkdirAll(filepath.Dir(p), 0o777)
	_ = os.WriteFile(p, []byte("# X\n"), 0o666)
	if !wk.userNameHasHistory("erin") {
		t.Error("a private folder from before left on disk")
	}
}

// A history git can't read may name the user as an author: the name is
// taken then, as one it names, not free (authoredBy).
func TestASignupNameIsTakenWhereGitCantReadTheAuthors(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := testWiki(t, nil)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	if wk.authoredBy("carol") {
		t.Fatal("carol wrote nothing")
	}
	corruptHead(t, wk)
	if !wk.authoredBy("carol") {
		t.Error("a log git couldn't give names no one")
	}
}

// A wiki folder with no repository yet (the command line before the first
// start) has no author under any name.
func TestASignupNameIsFreeWithoutARepository(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := testWiki(t, nil)
	wk.Cfg.GitEnabled = true
	if wk.userNameHasHistory("carol") {
		t.Error("taken in a folder with no repository")
	}
}

// A .git that can't be looked at (here a link to itself; a folder without
// the right to enter it alike) is no folder without a repository: its
// history may name the user, or hold the private folder, so the name is
// taken, not free.
func TestASignupNameIsTakenWhereGitFolderCantBeRead(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := testWiki(t, nil)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	dotGit := filepath.Join(wk.Cfg.Data, ".git")
	if err := os.Rename(dotGit, dotGit+"-away"); err != nil || os.Symlink(".git", dotGit) != nil {
		t.Fatal("the link")
	}
	if !wk.userNameHasHistory("carol") {
		t.Error("a .git that can't be read is read as no repository")
	}
}
