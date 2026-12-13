package history

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// gitWordsCommits: a repository with a commit for each author time (unix
// seconds, the same index's message), and what git's log says of each
// with now as its clock (GIT_TEST_DATE_NOW): %at, %ar, %s and %B, newest
// first as given.
func gitWordsCommits(t *testing.T, now int64, times []int64, messages []string) [][4]string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	var in strings.Builder
	for i, at := range times {
		msg := messages[i%len(messages)]
		fmt.Fprintf(&in, "commit refs/heads/main\nauthor a <a@x> %d +0000\ncommitter a <a@x> %d +0000\ndata %d\n%s\n", at, at, len(msg), msg)
	}
	git := func(input string, args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir, cmd.Stdin = dir, strings.NewReader(input)
		cmd.Env = append(os.Environ(), fmt.Sprintf("GIT_TEST_DATE_NOW=%d", now), "LC_ALL=C", "LANGUAGE=")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	git("", "init", "-q", ".")
	git(in.String(), "fast-import", "--quiet")
	var out [][4]string
	for _, rec := range strings.Split(git("", "log", "--topo-order", "--reverse", "--format=%at%x00%ar%x00%s%x00%B%x01", "main"), "\x01") {
		if f := strings.SplitN(strings.TrimLeft(rec, "\n"), "\x00", 4); len(f) == 4 {
			out = append(out, [4]string{f[0], f[1], f[2], f[3]})
		}
	}
	return out
}

// RelativeAge says what git's %ar says, at each of its steps' edges and
// between them, singular and plural, the future too; Subject what %s
// says of messages with blank lines first, a paragraph of several lines,
// trailing white space, a "\r", a vertical tab and none of it.
func TestGitWordsAsGitSaysThem(t *testing.T) {
	const now = 1_800_000_000
	var ages []int64
	for _, d := range []int64{0, 1, 2, 59, 89, 90, 91, 149, 150, 3600, 5369, 5370, 5400, 86400 + 1799, 129599, 129600, 2 * 86400} {
		ages = append(ages, d)
	}
	for _, days := range []int64{1, 2, 6, 7, 10, 11, 13, 14, 17, 18, 24, 25, 45, 69, 70, 74, 75, 100, 300, 344, 345, 364, 365, 380, 395, 410, 500, 700, 730, 745, 1000, 1500, 1824, 1825, 1826, 2000, 2007, 2008, 3650, 20000} {
		ages = append(ages, days*86400-43201, days*86400-43200, days*86400, days*86400+43199)
	}
	times := []int64{now + 1, now + 100000}
	for _, a := range ages {
		times = append(times, now-a)
	}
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
	got := gitWordsCommits(t, now, times, messages)
	if len(got) != len(times) {
		t.Fatalf("git gave %d commits, not %d", len(got), len(times))
	}
	for i, g := range got {
		at := times[i]
		if g[0] != fmt.Sprint(at) {
			t.Fatalf("commit %d: git's time %s, not %d", i, g[0], at)
		}
		if r := RelativeAge(time.Unix(at, 0), time.Unix(now, 0)); r != g[1] {
			t.Errorf("%d seconds before now: RelativeAge %q, git %q", now-at, r, g[1])
		}
		if s := Subject(g[3]); s != g[2] {
			t.Errorf("message %q: Subject %q, git %q", g[3], s, g[2])
		}
	}
}
