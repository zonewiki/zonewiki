package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/history"
)

// committerNameStart: a wiki whose main has name and mail ("": none) in its
// config, started again; what it has then, a name and a mail.
func committerNameStart(t *testing.T, name, mail string, before func()) (st *Store, gotName, gotMail string) {
	t.Helper()
	st = gitStoreRepo(t)
	for _, kv := range [][2]string{{"user.name", name}, {"user.email", mail}} {
		args := []string{"config", kv[0], kv[1]}
		if kv[1] == "" {
			args = []string{"config", "--unset", kv[0]}
		}
		if r := gitStoreMain(st).RunGit(args...); r.Code != 0 {
			t.Fatalf("git %q: %s", args, r.Stderr)
		}
	}
	before()
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	config, err := os.ReadFile(filepath.Join(st.Cfg.Data, "main", ".git", "config"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(config), "\n") {
		switch k, v, _ := strings.Cut(strings.TrimSpace(line), " = "); k {
		case "name":
			gotName = v
		case "email":
			gotMail = v
		}
	}
	return st, gotName, gotMail
}

// A start gives a repository the half of its committer that is missing, and
// keeps the half a person set: a commit goes through then.
func TestAStartGivesTheCommittersMissingHalf(t *testing.T) {
	for _, c := range []struct{ name, mail, wantName, wantMail string }{
		{"Ann", "", "Ann", history.OwnEmail},
		{"", "ann@example.org", AppName, "ann@example.org"},
		{"Ann", "ann@example.org", "Ann", "ann@example.org"},
		{"", "", AppName, history.OwnEmail},
	} {
		st, name, mail := committerNameStart(t, c.name, c.mail, func() {})
		if name != c.wantName || mail != c.wantMail {
			t.Errorf("%q <%s> is %q <%s> after a start, want %q <%s>", c.name, c.mail, name, mail, c.wantName, c.wantMail)
		}
		gitStoreWrite(t, st, "main/p.md", "# P\n")
		if err := st.GitCommit("alice", "Add p", filepath.Join(st.Cfg.Data, "main", "p.md")); err != nil {
			t.Errorf("%q <%s>: %v", c.name, c.mail, err)
		}
	}
}

// Where git can't say whether there is a name, nothing is written over it.
func TestAStartKeepsACommitterGitCantRead(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	path := os.Getenv("PATH")
	for _, code := range []string{"128", "1"} { // 1 with an error: as a git that can't start
		_, name, mail := committerNameStart(t, "Ann", "ann@example.org", func() {
			bin := t.TempDir()
			script := "#!/bin/sh\nfor last; do :; done\ncase \"$last\" in user.*) echo 'fatal: failing on purpose' >&2; exit " + code + ";; esac\nexec '" + real + "' \"$@\"\n"
			if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+path)
		})
		t.Setenv("PATH", path)
		if name != "Ann" || mail != "ann@example.org" {
			t.Errorf("exit %s: the committer is %q <%s> now, want Ann's kept", code, name, mail)
		}
	}
}
