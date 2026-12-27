package spacerepo

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/history"
	"zonewiki/internal/plaintest"
)

// committerRepo: a repository whose own config says of the user what user
// holds, lines of its section ("": there is none).
func committerRepo(t *testing.T, user string) Repo {
	t.Helper()
	r := repoOfFiles(t)
	r.RunGit("config", "--remove-section", "user") // where there is one
	if user != "" {
		config := filepath.Join(r.GitDir(), "config")
		if err := os.WriteFile(config, []byte(plaintest.FileText(t, config)+"[user]\n"+user), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

// committerOf: the name and address the repository's own config gives.
func committerOf(r Repo) string {
	name, mail := r.RunGit("config", "--local", "user.name"), r.RunGit("config", "--local", "user.email")
	return strings.TrimSpace(name.Stdout) + " <" + strings.TrimSpace(mail.Stdout) + ">"
}

// Each half of the committer is given only where git has none: a person's
// own is never written over.
func TestGiveCommitterFillsWhatIsMissing(t *testing.T) {
	t.Parallel()
	for user, want := range map[string]string{
		"":                                    history.OwnName + " <" + history.OwnEmail + ">",
		"\tname = Ann\n":                      "Ann <" + history.OwnEmail + ">",
		"\temail = ann@example.org\n":         history.OwnName + " <ann@example.org>",
		"\tname =\n\temail = a@example.org\n": history.OwnName + " <a@example.org>",
		"\tname = Ann\n\temail = ann@example.org\n": "Ann <ann@example.org>",
	} {
		r := committerRepo(t, user)
		r.GiveCommitter()
		if got := committerOf(r); got != want {
			t.Errorf("%q: the committer is %s, want %s", user, got, want)
		}
	}
}

// Where git's read of the committer fails, or says it found one and names
// none, nothing is written and the log says so. Not in parallel: it changes
// PATH and reads the log.
func TestGiveCommitterLeavesWhatGitCantRead(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	path := os.Getenv("PATH")
	for _, code := range []string{"128", "1", "0"} {
		r := committerRepo(t, "\tname = Ann\n\temail = ann@example.org\n")
		bin := t.TempDir()
		script := "#!/bin/sh\nfor a; do [ \"$a\" = --get-regexp ] && { echo 'fatal: on purpose' >&2; exit " + code + "; }; done\nexec '" + real + "' \"$@\"\n"
		if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+path)
		said := plaintest.StderrOf(t, r.GiveCommitter)
		if got := committerOf(r); got != "Ann <ann@example.org>" {
			t.Errorf("exit %s: the committer is %s now, want Ann's kept", code, got)
		}
		if !strings.Contains(said, "can't be read in "+r.Dir+", and are left as they are: fatal: on purpose") {
			t.Errorf("exit %s: the log says %q", code, said)
		}
	}
}

// A config git can't write (its lock is there) is said, once for each half.
// Not in parallel: it reads the log.
func TestGiveCommitterSaysWhatItCantWrite(t *testing.T) {
	r := committerRepo(t, "")
	if err := os.WriteFile(filepath.Join(r.GitDir(), ConfigLock), nil, 0o666); err != nil {
		t.Fatal(err)
	}
	said := plaintest.StderrOf(t, r.GiveCommitter)
	for _, key := range []string{"user.name", "user.email"} {
		if strings.Count(said, "git config "+key+" failed in "+r.Dir) != 1 {
			t.Errorf("the log says %q, want that %s failed", said, key)
		}
	}
}
