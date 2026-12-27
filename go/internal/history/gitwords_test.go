package history

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// gitWordsCommits: a repository with a commit of each message, and what
// git's log says of each: %s and %B, in the order given.
func gitWordsCommits(t *testing.T, messages []string) [][2]string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	var in strings.Builder
	for _, msg := range messages {
		fmt.Fprintf(&in, "commit refs/heads/main\ncommitter a <a@x> 1800000000 +0000\ndata %d\n%s\n", len(msg), msg)
	}
	git := func(input string, args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir, cmd.Stdin = dir, strings.NewReader(input)
		cmd.Env = append(os.Environ(), "LC_ALL=C", "LANGUAGE=")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	git("", "init", "-q", ".")
	git(in.String(), "fast-import", "--quiet")
	var out [][2]string
	for _, rec := range strings.Split(git("", "log", "--topo-order", "--reverse", "--format=%s%x00%B%x01", "main"), "\x01") {
		if f := strings.SplitN(strings.TrimPrefix(rec, "\n"), "\x00", 2); len(f) == 2 {
			out = append(out, [2]string{f[0], f[1]})
		}
	}
	return out
}

// Subject says what git's %s says of messages with blank lines first, a
// paragraph of several lines, trailing white space, a "\r", a vertical tab
// and none of it.
func TestSubjectAsGitSaysIt(t *testing.T) {
	messages := []string{
		"one line",
		"one line\n",
		"\n\n  \nafter blank lines\n\nbody",
		"first line\nsecond line\n\nbody\n",
		"trailing space  \t\nnext\r\n\r\nbody",
		"cr\rinside\n",
		"vt\v\nnext",
		"Update p\n\nAssistant: x\n",
		"",
	}
	got := gitWordsCommits(t, messages)
	if len(got) != len(messages) {
		t.Fatalf("git gave %d commits, not %d", len(got), len(messages))
	}
	for _, g := range got {
		if s := Subject(g[1]); s != g[0] {
			t.Errorf("message %q: Subject %q, git %q", g[1], s, g[0])
		}
	}
}
