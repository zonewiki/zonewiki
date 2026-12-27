package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// NoRepository: a folder with no .git where GitSetup set none up has none;
// a .git that can't be looked at is an error; once GitSetup found
// the repository, a .git gone is no proof of none, for that folder only;
// noRepositoryOf answers for the folder it was bound to.
func TestNoRepositoryOnlyWhereNoneWasSetUp(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := startedStore(t, nil)
	st.Cfg.Caps.History = true
	if none, err := st.NoRepository(mainStore); !none || err != nil {
		t.Errorf("no .git, none set up: %v %v", none, err)
	}
	dotGit := filepath.Join(gitStoreMain(st).dir(), ".git")
	if err := os.Symlink(".git", dotGit); err != nil {
		t.Fatal(err)
	}
	if none, err := st.NoRepository(mainStore); none || err == nil {
		t.Errorf("a .git that can't be looked at: %v %v", none, err)
	}
	if err := os.Remove(dotGit); err != nil {
		t.Fatal(err)
	}
	// Made here, as GitSetup makes none in a space's folder: it finds it.
	if r := gitStoreMain(st).gitRepo().RunGitIn(time.Minute, "", "init", "-q"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dotGit, dotGit+"-away"); err != nil {
		t.Fatal(err)
	}
	if none, err := st.NoRepository(mainStore); none || err != nil {
		t.Errorf(".git gone after GitSetup: %v %v", none, err)
	}
	data := st.Cfg.Data
	bound := gitStoreMain(st).noRepositoryOf(gitStoreMain(st).dir())
	st.Cfg.Data = t.TempDir()
	if none, err := st.NoRepository(mainStore); !none || err != nil {
		t.Errorf("another folder, none set up there: %v %v", none, err)
	}
	// The hook the git store is opened with stays bound to its own folder.
	if none, err := bound(); none || err != nil {
		t.Errorf("bound to the folder set up, after Cfg.Data moved: %v %v", none, err)
	}
	st.Cfg.Data = data
}
