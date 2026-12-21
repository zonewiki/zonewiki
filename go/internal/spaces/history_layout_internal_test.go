package spaces

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A history git can't read may name the user as an author: the name is
// taken then, as one it names, not free (authoredBy).
func TestASignupNameIsTakenWhereGitCantReadTheAuthors(t *testing.T) {
	spacesOnDiskOnly(t, "git's .git and its log's failures")
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := testSpaces(t, nil) // its stores repositories (storetest.GitOn)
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
	wk := testSpaces(t, nil)
	wk.Cfg.Caps.History = true
	if wk.userNameHasHistory("carol") {
		t.Error("taken in a folder with no repository")
	}
}

// A .git that can't be looked at (here a link to itself; a folder without
// the right to enter it alike) is no folder without a repository: its
// history may name the user, or hold the private folder, so the name is
// taken, not free.
func TestASignupNameIsTakenWhereGitFolderCantBeRead(t *testing.T) {
	spacesOnDiskOnly(t, "git's .git and its log's failures")
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := testSpaces(t, nil) // its stores repositories (storetest.GitOn)
	dotGit := filepath.Join(wk.Cfg.Data, "main", ".git")
	if err := os.Rename(dotGit, dotGit+"-away"); err != nil || os.Symlink(".git", dotGit) != nil {
		t.Fatal("the link")
	}
	if !wk.userNameHasHistory("carol") {
		t.Error("a .git that can't be read is read as no repository")
	}
}
