package textdiff

import (
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// textdiffPairs: the texts content's and the history contract's tests
// diff (a page's update, a line added, a move that changed a line, a last
// line without its "\n"), and some a person writes: paragraphs, a list
// reordered, a heading renamed, blank lines added, a page emptied.
var textdiffPairs = [][2]string{
	{"# A\nold\n", "# A\nnew\n"},
	{"# A\none\n", "# A\ntwo\n"},
	{"# A\ntwo\n", "# A\nthree\n"},
	{"# Home\nline\n", "# Home\nline\nedited\n"},
	{"", "# New\n"},
	{"# A\nnew\n", ""},
	{"1\n2\n3\n4\n5\n", "1\n2\n3\n4\nfive\n"},
	{"# B\nmoved text\n", "# B\nmoved text\n"},
	{"# A\nnew", "# A\nnew\n"},
	{"# A\nnew\n", "# A\nnew"},
	{"x", "y"},
	{"# T\n\nOne para.\n\nTwo para.\n", "# T\n\nOne para.\n\nNew para.\n\nTwo para.\n"},
	{"- a\n- b\n- c\n- d\n", "- d\n- a\n- b\n- c\n"},
	{"# Old title\n\ntext\n", "# New title\n\ntext\n"},
	{strings.Repeat("line\n", 20) + "end\n", "start\n" + strings.Repeat("line\n", 20) + "end\n"},
	{"a\nb\nc\nd\ne\nf\ng\nh\ni\nj\nk\nl\nm\nn\n", "a\nB\nc\nd\ne\nf\ng\nh\ni\nj\nk\nL\nm\nn\n"},
	{"a\nb\nc\nd\ne\nf\ng\nh\ni\n", "a\nB\nc\nd\ne\nf\ng\nH\ni\n"},
	{"}\n\nfunc a() {\n}\n", "}\n\nfunc b() {\n}\n\nfunc a() {\n}\n"},
}

// textdiffGit: git's diff of a and b (git diff --no-index, its own
// config only), from the first hunk on, hunk headers without function
// context; and its numstat counts.
func textdiffGit(t *testing.T, a, b string, args ...string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{"a": a, "b": b} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("git", append(append([]string{"diff", "--no-index", "--no-color", "--no-ext-diff", "--no-textconv"}, args...), "--", "a", "b")...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "HOME="+dir)
	out, err := cmd.Output()
	if e, ok := err.(*exec.ExitError); err != nil && !(ok && e.ExitCode() == 1) {
		t.Fatalf("git diff: %v", err)
	}
	return string(out)
}

// textdiffHunks: d from its first hunk on, the function context git
// writes after a hunk header left out.
func textdiffHunks(d string) string {
	if at := strings.Index(d, "\n@@ "); at >= 0 {
		d = d[at+1:]
	} else if !strings.HasPrefix(d, "@@ ") {
		return ""
	}
	return regexp.MustCompile(`(?m)^(@@ [^@]* @@).*$`).ReplaceAllString(d, "$1")
}

// textdiffCheck: Unified's hunks are git's without the indent heuristic,
// and Count is git's numstat, with it as without.
func textdiffCheck(t *testing.T, a, b string) {
	t.Helper()
	got := textdiffHunks(Unified(File{Rel: "x.md", Text: a}, File{Rel: "x.md", Text: b}))
	if want := textdiffHunks(textdiffGit(t, a, b, "--no-indent-heuristic")); got != want {
		t.Errorf("%q -> %q:\ngot\n%s\ngit\n%s", a, b, got, want)
	}
	added, deleted := Count(a, b)
	for _, heuristic := range []string{"--indent-heuristic", "--no-indent-heuristic"} {
		want := "0\t0\t"
		if a != b {
			want = strconv.Itoa(added) + "\t" + strconv.Itoa(deleted) + "\t"
		}
		if n := textdiffGit(t, a, b, "--numstat", heuristic); !strings.HasPrefix(n, want) && !(a == b && n == "") {
			t.Errorf("%q -> %q: Count +%d -%d, git's numstat (%s) %q", a, b, added, deleted, heuristic, n)
		}
	}
}

// Unified and Count agree with git's diff on the texts the tests diff.
func TestTextdiffIsGitsOnTheTestsTexts(t *testing.T) {
	t.Parallel()
	for _, p := range textdiffPairs {
		textdiffCheck(t, p[0], p[1])
	}
}

// textdiffRandom: a text of up to n lines of a few kinds (so that lines
// repeat, as blank lines and list marks do), its last "\n" sometimes left
// out.
func textdiffRandom(r *rand.Rand, n int) string {
	kinds := []string{"\n", "a\n", "b\n", "- item\n", "# head\n", "text\n", "c\n"}
	var b strings.Builder
	for range r.IntN(n + 1) {
		b.WriteString(kinds[r.IntN(len(kinds))])
	}
	s := b.String()
	if s != "" && r.IntN(5) == 0 {
		s = s[:len(s)-1]
	}
	return s
}

// textdiffEdit: s with some lines changed, added and taken away, as an
// edit makes it.
func textdiffEdit(r *rand.Rand, s string) string {
	ls := lines(s)
	for range r.IntN(4) + 1 {
		at := r.IntN(len(ls) + 1)
		switch r.IntN(3) {
		case 0:
			ls = append(ls[:at], append([]string{"new " + strconv.Itoa(r.IntN(3)) + "\n"}, ls[at:]...)...)
		case 1:
			if at < len(ls) {
				ls = append(ls[:at], ls[at+1:]...)
			}
		default:
			if at < len(ls) {
				ls[at] = "\n"
			}
		}
	}
	return strings.Join(ls, "")
}

// On texts made at random, edited and not, Unified and Count agree with
// git's diff (git's minimal script and compaction, its numstat).
func TestTextdiffIsGitsOnRandomTexts(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(1, 2))
	for range 400 {
		a := textdiffRandom(r, 30)
		b := textdiffRandom(r, 30)
		if r.IntN(2) == 0 {
			b = textdiffEdit(r, a)
		}
		textdiffCheck(t, a, b)
	}
}

// Unified writes git's headers: a file made (/dev/null before), taken
// away, moved with and without a change, binary, an empty file made; ""
// for no difference.
func TestTextdiffUnifiedHeaders(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		from, to File
		want     string
	}{
		{File{Rel: "a.md", Text: "x\n"}, File{Rel: "a.md", Text: "x\n"}, ""},
		{File{Rel: "a.md", None: true}, File{Rel: "a.md", None: true}, ""},
		{File{Rel: "a.md", None: true}, File{Rel: "a.md", Text: "x\n"}, "diff --git a/a.md b/a.md\n--- /dev/null\n+++ b/a.md\n@@ -0,0 +1 @@\n+x\n"},
		{File{Rel: "a.md", Text: "x\n"}, File{Rel: "a.md", None: true}, "diff --git a/a.md b/a.md\n--- a/a.md\n+++ /dev/null\n@@ -1 +0,0 @@\n-x\n"},
		{File{Rel: "a.md", Text: "x\n"}, File{Rel: "b.md", Text: "x\n"}, "diff --git a/a.md b/b.md\nrename from a.md\nrename to b.md\n"},
		{File{Rel: "a.md", Text: "x\n"}, File{Rel: "b.md", Text: "y\n"}, "diff --git a/a.md b/b.md\nrename from a.md\nrename to b.md\n--- a/a.md\n+++ b/b.md\n@@ -1 +1 @@\n-x\n+y\n"},
		{File{Rel: "a.png", Text: "\x00x"}, File{Rel: "a.png", Text: "\x00y"}, "diff --git a/a.png b/a.png\nBinary files a/a.png and b/a.png differ\n"},
		{File{Rel: "a.png", None: true}, File{Rel: "a.png", Text: "\x00y"}, "diff --git a/a.png b/a.png\nBinary files /dev/null and b/a.png differ\n"},
		{File{Rel: "e.md", None: true}, File{Rel: "e.md"}, "diff --git a/e.md b/e.md\n"},
	} {
		if got := Unified(c.from, c.to); got != c.want {
			t.Errorf("Unified(%+v, %+v):\n%q\nwant\n%q", c.from, c.to, got, c.want)
		}
	}
}

// Count of a long rewrite and of texts alike but for one line far down,
// in linear space (no table of every pair of lines).
func TestTextdiffCountLong(t *testing.T) {
	t.Parallel()
	var a, b strings.Builder
	for i := range 20000 {
		a.WriteString("a " + strconv.Itoa(i) + "\n")
		b.WriteString("b " + strconv.Itoa(i) + "\n")
	}
	if added, deleted := Count(a.String(), b.String()); added != 20000 || deleted != 20000 {
		t.Errorf("a rewrite: +%d -%d", added, deleted)
	}
	if added, deleted := Count(a.String(), a.String()+"z\n"); added != 1 || deleted != 0 {
		t.Errorf("a line added at the end: +%d -%d", added, deleted)
	}
}

// On long texts changed in many places (past the 256 edits where git's
// diff stops seeking the shortest script and cuts where it got furthest,
// or at a long run of equal lines), Unified and Count are still git's.
func TestTextdiffIsGitsOnLargeChanges(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(3, 4))
	for range 6 {
		var a, b strings.Builder
		for range 3000 {
			line := "line " + strconv.Itoa(r.IntN(40)) + "\n"
			a.WriteString(line)
			switch r.IntN(6) {
			case 0:
				b.WriteString("other " + strconv.Itoa(r.IntN(40)) + "\n")
			case 1:
			case 2:
				b.WriteString(line + "line " + strconv.Itoa(r.IntN(40)) + "\n")
			default:
				b.WriteString(line)
			}
		}
		textdiffCheck(t, a.String(), b.String())
	}
}

// Long texts (past 65,536 lines in all, where git lets a split cost more
// than 256 edits) changed every few lines but for runs of 25 lines left
// alone: git's diff, past 256 edits, cuts at such a run (its snake
// heuristic), and so does Unified.
func TestTextdiffIsGitsAtALongRunAfterManyEdits(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(5, 6))
	var a, b strings.Builder
	for i := range 34000 {
		line := "w " + strconv.Itoa(r.IntN(300)) + "\n"
		a.WriteString(line)
		if i%500 >= 25 && r.IntN(8) == 0 {
			line = "w " + strconv.Itoa(r.IntN(300)) + "\n"
		}
		b.WriteString(line)
	}
	textdiffCheck(t, a.String(), b.String())
}

// Changes is the script Count counts: the lines taken away and added, a
// last line without its "\n" a line of its own.
func TestTextdiffChangesIsCountsScript(t *testing.T) {
	t.Parallel()
	ca, cb := Changes("a\nb\nc", "a\nB\nc\n")
	if want := []bool{false, true, true}; !slices.Equal(ca, want) || !slices.Equal(cb, want) {
		t.Errorf("%v %v", ca, cb)
	}
	if ca, cb := Changes("", ""); len(ca) != 0 || len(cb) != 0 {
		t.Errorf("empty: %v %v", ca, cb)
	}
}
