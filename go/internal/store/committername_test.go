package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/plaintest"
)

// committerNameEmpty: a name or mail set by hand to nothing (user.name =).
const committerNameEmpty = "(empty)"

// committerNameStart: a wiki whose main has name and mail ("": none) in its
// config, started again; what it has then, a name and a mail.
func committerNameStart(t *testing.T, name, mail string, before func(*Store)) (st *Store, gotName, gotMail string) {
	t.Helper()
	st = gitStoreRepo(t)
	for _, kv := range [][2]string{{"user.name", name}, {"user.email", mail}} {
		args := []string{"config", kv[0], kv[1]}
		switch kv[1] {
		case "":
			args = []string{"config", "--unset", kv[0]}
		case committerNameEmpty:
			args[2] = ""
		}
		if r := gitStoreMain(st).RunGit(args...); r.Code != 0 {
			t.Fatalf("git %q: %s", args, r.Stderr)
		}
	}
	before(st)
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
// keeps the half a person set (an empty one is none): a commit goes through then.
func TestAStartGivesTheCommittersMissingHalf(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, mail, wantName, wantMail, more string }{
		{"Ann", "", "Ann", history.OwnEmail, ""},
		{"", "ann@example.org", AppName, "ann@example.org", ""},
		{"Ann", "ann@example.org", "Ann", "ann@example.org", ""},
		{"", "", AppName, history.OwnEmail, ""},
		{committerNameEmpty, "ann@example.org", AppName, "ann@example.org", ""},
		{"Ann", committerNameEmpty, "Ann", history.OwnEmail, ""},
		{`Ann "O'Neil" #1; é`, "ann@example.org", `"Ann \"O'Neil\" #1; é"`, "ann@example.org", ""},
		{"Ann", "ann@example.org", "Bea", "ann@example.org", "name = Bea"}, // the last one wins
		{committerNameEmpty, "ann@example.org", "Bea", "ann@example.org", "name = Bea"},
		{"", "ann@example.org", AppName, "ann@example.org", "name"}, // no value at all
		{"", "ann@example.org", AppName, "ann@example.org", `name = " "`},
	} {
		st, name, mail := committerNameStart(t, c.name, c.mail, func(st *Store) {
			if c.more == "" {
				return
			}
			config := filepath.Join(st.Cfg.Data, "main", ".git", "config")
			if err := os.WriteFile(config, []byte(plaintest.FileText(t, config)+"[user]\n\t"+c.more+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		})
		if name != c.wantName || mail != c.wantMail {
			t.Errorf("%q <%s> is %q <%s> after a start, want %q <%s>", c.name, c.mail, name, mail, c.wantName, c.wantMail)
		}
		gitStoreWrite(t, st, "main/p.md", "# P\n")
		if _, err := st.Land(Landing{User: "alice", Message: "Add p", Paths: []string{filepath.Join(st.Cfg.Data, "main", "p.md")}}); err != nil {
			t.Errorf("%q <%s>: %v", c.name, c.mail, err)
		}
	}
}

// What the host's config gives, by a file it includes too, is a person's as
// well: the repository's own config is left without it. In a process of its
// own, as Zonewiki takes git's environment when it starts.
func TestAStartKeepsTheHostsCommitter(t *testing.T) {
	t.Parallel()
	if os.Getenv("ZONE_COMMITTER_NAME_HOST") == "" {
		dir := t.TempDir()
		host, more := filepath.Join(dir, "host"), filepath.Join(dir, "more")
		for path, text := range map[string]string{host: "[user]\n\tname = Ann\n[include]\n\tpath = " + more + "\n", more: "[user]\n\temail = ann@example.org\n"} {
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command(os.Args[0], "-test.run=^TestAStartKeepsTheHostsCommitter$", "-test.v")
		cmd.Env = append(os.Environ(), "ZONE_COMMITTER_NAME_HOST=1", "GIT_CONFIG_GLOBAL="+host)
		if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "--- PASS") {
			t.Errorf("%v\n%s", err, out)
		}
		return
	}
	if _, name, mail := committerNameStart(t, "", "", func(*Store) {}); name != "" || mail != "" {
		t.Errorf("the repository has %q <%s> of its own, want the host's kept", name, mail)
	}
}

// Where git can't say whether there is a name, nothing is written over it.
func TestAStartKeepsACommitterGitCantRead(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	path := os.Getenv("PATH")
	for _, code := range []string{"128", "1", "0"} { // 1 with an error: as a git that can't start; 0: found, and nothing said
		_, name, mail := committerNameStart(t, "Ann", "ann@example.org", func(*Store) {
			bin := t.TempDir()
			script := "#!/bin/sh\nfor last; do :; done\ncase \"$last\" in *user*) echo 'fatal: failing on purpose' >&2; exit " + code + ";; esac\nexec '" + real + "' \"$@\"\n"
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
