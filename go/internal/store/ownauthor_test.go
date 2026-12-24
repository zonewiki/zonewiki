package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
)

// Every commit Zonewiki makes for itself names Zonewiki as its author: the
// first of a repository it makes and a landing's, whatever the environment
// it was started with (read once per process, so in a run of its own) and
// the repository's config say. A user's commit stays the user's.
func TestZonewikisOwnCommitsNameTheirAuthor(t *testing.T) {
	if os.Getenv("ZONE_OWN_AUTHOR_ENV") == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.count=1", "-test.v")
		cmd.Env = append(os.Environ(), "ZONE_OWN_AUTHOR_ENV=1", "GIT_AUTHOR_NAME=Host Person", "GIT_AUTHOR_EMAIL=host@example.com")
		out, err := cmd.CombinedOutput()
		if strings.Contains(string(out), "--- SKIP") {
			t.Skip(string(out))
		}
		if err != nil || !strings.Contains(string(out), "--- PASS") {
			t.Fatalf("the run with an author in its environment: %v\n%s", err, out)
		}
		return
	}
	st, main, _ := perRepoStore(t, true)
	git := func(args ...string) string {
		t.Helper()
		r := main.RunGit(args...)
		if r.Code != 0 {
			t.Fatalf("git %v: %s", args, r.Stderr)
		}
		return r.Stdout
	}
	git("commit", "-q", "--allow-empty", "-m", "Save settings")
	git("config", "user.name", "Config Person")
	git("config", "user.email", "config@example.com")
	for user, msg := range map[string]string{"": "Own landing", "alice": "Alice's landing"} {
		rel := "main/by-" + user + ".md"
		writeRel(t, st, rel, "# "+msg+"\n")
		if err := st.GitCommit(user, msg, filepath.Join(st.Cfg.Data, rel)); err != nil {
			t.Fatal(err)
		}
	}
	by := map[string]string{}
	for _, line := range strings.Split(git("log", "--format=%s|%an <%ae>"), "\n") {
		subject, author, _ := strings.Cut(line, "|")
		by[subject] = author
	}
	own := AppName + " <" + history.OwnEmail + ">"
	for subject, want := range map[string]string{commitwords.SpaceHistoryStarted.Say(): own, "Own landing": own,
		"Alice's landing": "alice <alice@zone>", "Save settings": "Host Person <host@example.com>"} { // the last by hand: the environment counts
		if by[subject] != want {
			t.Errorf("%q is by %q, want %q", subject, by[subject], want)
		}
	}
}
