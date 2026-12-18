package textmerge

import (
	"errors"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/textdiff"
)

// textmergeCase: three texts and the merge git merge-file makes of them.
type textmergeCase struct {
	name, mine, base, theirs, want string
	clean                          bool
}

// textmergeCases: the merges content's tests made with
// git, and the probes of git's forms (B6.5 design, T1 to T10): conflicts
// joined across lines with no ASCII letter or digit, a last line without
// "\n" in a conflict, a refined block, hunks that overlap or touch.
var textmergeCases = []textmergeCase{
	{"different sections", "# P\n\n## One\n\nFirst.\n\n## Two\n\nSecond, by Alice.\n", "# P\n\n## One\n\nFirst.\n\n## Two\n\nSecond.\n",
		"# P\n\n## One\n\nFirst, by Bob.\n\n## Two\n\nSecond.\n", "# P\n\n## One\n\nFirst, by Bob.\n\n## Two\n\nSecond, by Alice.\n", true},
	{"the same change on both sides", "a\nSame.\nc\n", "a\nb\nc\n", "a\nSame.\nc\n", "a\nSame.\nc\n", true},
	{"mine only", "a\nMore.\n", "a\n", "a\n", "a\nMore.\n", true},
	{"theirs only", "a\n", "a\n", "a\nMore.\n", "a\nMore.\n", true},
	{"no final newline", "a\nb\nC", "a\nb\nc", "A\nb\nc", "A\nb\nC", true},
	{"empty base", "New.\n", "", "", "New.\n", true},
	{"the same line", "a\nAlice's.\nc\n", "a\nb\nc\n", "a\nBob's.\nc\n", "a\n<<<<<<< yours\nAlice's.\n=======\nBob's.\n>>>>>>> bob\nc\n", false},
	{"store's clean", "A\nb\nc\nd\n", "a\nb\nc\nd\n", "a\nb\nc\nD\n", "A\nb\nc\nD\n", true},
	{"store's conflict", "x\n", "a\n", "y\n", "<<<<<<< yours\nx\n=======\ny\n>>>>>>> bob\n", false},
	{"T1 two conflicts 2 lines apart: one", "A\nb\nc\nD\ne\n", "a\nb\nc\nd\ne\n", "X\nb\nc\nY\ne\n",
		"<<<<<<< yours\nA\nb\nc\nD\n=======\nX\nb\nc\nY\n>>>>>>> bob\ne\n", false},
	{"T2 4 lines apart, no alnum between: one", "A\n-\n-\n-\n-\nE\n", "a\n-\n-\n-\n-\ne\n", "X\n-\n-\n-\n-\nY\n",
		"<<<<<<< yours\nA\n-\n-\n-\n-\nE\n=======\nX\n-\n-\n-\n-\nY\n>>>>>>> bob\n", false},
	{"T2b 4 lines of ä between: one", "A\nä\nä\nä\nä\nE\n", "a\nä\nä\nä\nä\ne\n", "X\nä\nä\nä\nä\nY\n",
		"<<<<<<< yours\nA\nä\nä\nä\nä\nE\n=======\nX\nä\nä\nä\nä\nY\n>>>>>>> bob\n", false},
	{"T2c 4 lines of w between: two", "A\nw\nw\nw\nw\nE\n", "a\nw\nw\nw\nw\ne\n", "X\nw\nw\nw\nw\nY\n",
		"<<<<<<< yours\nA\n=======\nX\n>>>>>>> bob\nw\nw\nw\nw\n<<<<<<< yours\nE\n=======\nY\n>>>>>>> bob\n", false},
	{"T3 no final newline in a conflict", "b", "a", "c", "<<<<<<< yours\nb\n=======\nc\n>>>>>>> bob\n", false},
	{"T6 three far conflicts", "X\na\nb\nc\nd\nX\na\nb\nc\nd\nX\n", "1\na\nb\nc\nd\n2\na\nb\nc\nd\n3\n", "Y\na\nb\nc\nd\nY\na\nb\nc\nd\nY\n",
		"<<<<<<< yours\nX\n=======\nY\n>>>>>>> bob\na\nb\nc\nd\n<<<<<<< yours\nX\n=======\nY\n>>>>>>> bob\na\nb\nc\nd\n<<<<<<< yours\nX\n=======\nY\n>>>>>>> bob\n", false},
	{"T8 refine: the common middle out of the conflict", "A\nb2\nc2\nd2\ne2\nf2\ng2\nH\n", "a\nb\nc\nd\ne\nf\ng\nh\n", "Z\nb2\nc2\nd2\ne2\nf2\ng2\nY\n",
		"<<<<<<< yours\nA\n=======\nZ\n>>>>>>> bob\nb2\nc2\nd2\ne2\nf2\ng2\n<<<<<<< yours\nH\n=======\nY\n>>>>>>> bob\n", false},
	{"T9 overlapping hunks, one line changed alike", "X\nb\n", "a\nb\n", "X\nB\n", "X\n<<<<<<< yours\nb\n=======\nB\n>>>>>>> bob\n", false},
	{"T10 touching hunks", "a\nb", "a\nb\n", "A\nb\n", "<<<<<<< yours\na\nb\n=======\nA\nb\n>>>>>>> bob\n", false},
	{"insertions at one place: theirs, then mine", "a\nM\nb\n", "a\nb\n", "a\nT\nb\n", "a\nT\nM\nb\n", true},
	{"both append to a list", "# N\n\n- a\n- b\n- alice's\n", "# N\n\n- a\n- b\n", "# N\n\n- a\n- b\n- bob's\n",
		"# N\n\n- a\n- b\n- bob's\n- alice's\n", true},
	{"both insert at the top", "M\nM2\na\n", "a\n", "T\na\n", "T\nM\nM2\na\n", true},
	{"both insert the same lines: once", "a\nX\nY\nb\n", "a\nb\n", "a\nX\nY\nb\n", "a\nX\nY\nb\n", true},
	{"both insert, a first line in common: once", "a\nX\nM\nb\n", "a\nb\n", "a\nX\nT\nb\n", "a\nX\nT\nM\nb\n", true},
	{"mine's insert goes on theirs'", "a\nX\nY\nb\n", "a\nb\n", "a\nX\nb\n", "a\nX\nY\nb\n", true},
	{"theirs' insert goes on mine's", "a\nX\nb\n", "a\nb\n", "a\nX\nY\nb\n", "a\nX\nY\nb\n", true},
	{"both add a section of one name", "# P\n## Notes\nb\n", "# P\n", "# P\n## Notes\na\n", "# P\n## Notes\na\nb\n", true},
	{"both add a task with the same last line: each whole", "# L\n- [ ] old\n- [ ] task A\n  - due: Monday\n", "# L\n- [ ] old\n",
		"# L\n- [ ] old\n- [ ] task B\n  - due: Monday\n", "# L\n- [ ] old\n- [ ] task B\n  - due: Monday\n- [ ] task A\n  - due: Monday\n", true},
	{"both add a section with a line in its middle in common: each whole", "x\n## Alice\nfoo\n\n", "x\n", "x\n## Bob\nfoo\n\n",
		"x\n## Bob\nfoo\n\n## Alice\nfoo\n\n", true},
	{"both add blocks with a run in common: not interleaved", "x\nA\nc1\nc2\nc3\nc4\nB\n", "x\n", "x\nA2\nc1\nc2\nc3\nc4\nB2\n",
		"x\nA2\nc1\nc2\nc3\nc4\nB2\nA\nc1\nc2\nc3\nc4\nB\n", true},
	{"mine's append goes on theirs' last line without a newline", "a\nX\nY", "a\n", "a\nX", "a\nX\nY", true},
	{"theirs' last line without a newline, mine's with", "a\nX\n", "a\n", "a\nX", "a\nX\n", true},
	{"both write an empty page", "M\n", "", "T\n", "T\nM\n", true},
	{"both append without a last newline", "a\nM", "a\n", "a\nT", "a\nT\nM", true},
	{"insert against a change of the line above", "a\nb\nM\n", "a\nb\n", "a\nB\n", "a\n<<<<<<< yours\nb\nM\n=======\nB\n>>>>>>> bob\n", false},
	{"insert against a change of the line below", "a\nM\nb\n", "a\nb\n", "a\nB\n", "a\n<<<<<<< yours\nM\nb\n=======\nB\n>>>>>>> bob\n", false},
	{"insert against a deletion of the line above", "a\nb\nM\n", "a\nb\n", "a\n", "a\n<<<<<<< yours\nb\nM\n=======\n>>>>>>> bob\n", false},
	{"insert and change against insert", "a\nM\nB\n", "a\nb\n", "a\nT\nb\n", "a\n<<<<<<< yours\nM\nB\n=======\nT\nb\n>>>>>>> bob\n", false},
	{"delete against edit", "a\nc\n", "a\nb\nc\n", "a\nB\nc\n", "a\n<<<<<<< yours\n=======\nB\n>>>>>>> bob\nc\n", false},
	{"a conflict whose sides come out equal", "b\n-\na\nä\nb", "b\n-\na\na\nä\nb\n", "b\nc\n-\n-\na\nä\nb\n", "b\nc\n-\n-\na\nä\nb", true},
	{"digits between conflicts keep them apart", "A\n1\n-\n-\n-\nE\n", "a\n1\n-\n-\n-\ne\n", "X\n1\n-\n-\n-\nY\n",
		"<<<<<<< yours\nA\n=======\nX\n>>>>>>> bob\n1\n-\n-\n-\n<<<<<<< yours\nE\n=======\nY\n>>>>>>> bob\n", false},
	{"a \r inside a line is text", "a\rx\nb\nc\n", "a\nb\nc\n", "a\nb\nc\rC\n", "a\rx\nb\nc\rC\n", true},
}

// textmergeGit: git merge-file -p of the three texts (its own config
// only), and whether it was clean; ok false where git isn't there.
func textmergeGit(t *testing.T, mine, base, theirs, name string) (merged string, clean, ok bool) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		return "", false, false
	}
	dir := t.TempDir()
	for f, text := range map[string]string{"m": mine, "b": base, "t": theirs} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("git", "merge-file", "-p", "-L", "yours", "-L", "base", "-L", name, "m", "b", "t")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "HOME="+dir)
	out, err := cmd.Output()
	var e *exec.ExitError
	if err != nil && !(errors.As(err, &e) && e.ExitCode() > 0 && e.ExitCode() < 128) {
		t.Fatalf("git merge-file: %v", err)
	}
	return string(out), err == nil, true
}

// textmergeCheck: merge3 without keeping additions is git's merge, bytes
// and cleanness; Merge3 is git's wherever git's is clean (it differs only
// in conflicts of lines both added, which it keeps); both hold the
// invariants that catch a side lost (textmergeInvariants).
func textmergeCheck(t *testing.T, mine, base, theirs, name string) {
	t.Helper()
	got, clean, err := Merge3(mine, base, theirs, name)
	plain, plainClean, perr := merge3(mine, base, theirs, name, false)
	if err != nil || perr != nil {
		t.Fatalf("%q %q %q: %v %v", mine, base, theirs, err, perr)
	}
	textmergeInvariants(t, mine, base, theirs, got, clean)
	textmergeInvariants(t, mine, base, theirs, plain, plainClean)
	want, wantClean, ok := textmergeGit(t, mine, base, theirs, name)
	if ok && (plain != want || plainClean != wantClean) {
		t.Errorf("mine %q base %q theirs %q:\ngot %v %q\ngit %v %q", mine, base, theirs, plainClean, plain, wantClean, want)
	}
	if ok && wantClean && (got != want || !clean) {
		t.Errorf("mine %q base %q theirs %q: git clean %q, kept additions gave %v %q", mine, base, theirs, want, clean, got)
	}
}

// textmergeInvariants: what holds without git: a side unchanged gives the
// other, the same change on both sides is that change, and a clean merge
// holds every line each side added (a last line without "\n" may be
// given one: Merge3 keeps theirs' added lines before mine's).
func textmergeInvariants(t *testing.T, mine, base, theirs, got string, clean bool) {
	t.Helper()
	for _, c := range [][4]string{{mine, base, base, mine}, {base, base, theirs, theirs}, {mine, base, mine, mine}} {
		if m, ok, err := Merge3(c[0], c[1], c[2], "bob"); err != nil || !ok || m != c[3] {
			t.Errorf("Merge3(%q, %q, %q) = %q %v %v, want %q clean", c[0], c[1], c[2], m, ok, err, c[3])
		}
	}
	if !clean {
		return
	}
	have := map[string]int{}
	for _, l := range lines(got) {
		have[strings.TrimSuffix(l, "\n")]++
	}
	for _, side := range []string{mine, theirs} {
		added := map[string]int{}
		_, cb := textdiff.Changes(base, side)
		for i, l := range lines(side) {
			if cb[i] {
				added[strings.TrimSuffix(l, "\n")]++
			}
		}
		for l, n := range added {
			if have[l] < n {
				t.Errorf("mine %q base %q theirs %q: clean %q lost the line %q of %q", mine, base, theirs, got, l, side)
			}
		}
	}
}

func TestMerge3Cases(t *testing.T) {
	t.Parallel()
	for _, c := range textmergeCases {
		got, clean, err := Merge3(c.mine, c.base, c.theirs, "bob")
		if err != nil || got != c.want || clean != c.clean {
			t.Errorf("%s: %q %v %v, want %q %v", c.name, got, clean, err, c.want, c.clean)
		}
		textmergeCheck(t, c.mine, c.base, c.theirs, "bob")
	}
}

// Saves from one base arriving one after another, each merged onto the
// page the ones before made, keep all their additions at one place in
// the order they arrived.
func TestMerge3KeepsAdditionsInTheOrderOfArrival(t *testing.T) {
	t.Parallel()
	base := "# Notes\n\n- a\n"
	page := base
	for _, who := range []string{"alice", "bob", "carol", "dave"} {
		merged, clean, err := Merge3(base+"- "+who+"'s\n", base, page, "theirs")
		if err != nil || !clean {
			t.Fatalf("%s's save: %q %v %v", who, merged, clean, err)
		}
		page = merged
	}
	if want := base + "- alice's\n- bob's\n- carol's\n- dave's\n"; page != want {
		t.Errorf("%q, want %q", page, want)
	}
}

// In a text of "\r\n" line ends, theirs' last line without one, kept
// before mine's lines, is given "\r\n".
func TestMerge3KeepsAdditionsInCRLF(t *testing.T) {
	t.Parallel()
	got, clean, err := Merge3("a\r\nM", "a\r\n", "a\r\nT", "bob")
	if want := "a\r\nT\r\nM"; err != nil || !clean || got != want {
		t.Errorf("%q %v %v, want %q clean", got, clean, err, want)
	}
}

// Two sides that only add at one place merge clean, as theirs' added
// lines whole, then mine's but for the lines they begin with in common
// with theirs': nothing interleaved, nothing lost. The added lines are
// none of the base's, so each side's addition is one hunk where it was
// made; the seed of a run is in its failures.
func TestMerge3KeepsTwoAdditionsWhole(t *testing.T) {
	t.Parallel()
	seed := rand.Uint64()
	r := rand.New(rand.NewPCG(seed, 0))
	t.Logf("seed %d", seed)
	for range 2000 {
		var base []string
		for i := range r.IntN(5) {
			base = append(base, "base "+string(rune('0'+i))+"\n")
		}
		at := r.IntN(len(base) + 1)
		t1, t2 := textmergeText(r, r.IntN(5)), textmergeText(r, r.IntN(5))
		if r.IntN(3) == 0 { // a run in common at the start
			c := textmergeText(r, 1+r.IntN(2))
			t1, t2 = append(slices.Clone(c), t1...), append(slices.Clone(c), t2...)
		}
		k := 0
		for k < len(t1) && k < len(t2) && t1[k] == t2[k] {
			k++
		}
		with := func(add []string) string { return strings.Join(slices.Concat(base[:at], add, base[at:]), "") }
		mine, theirs := with(t1), with(t2)
		want := strings.Join(slices.Concat(base[:at], t2, t1[k:], base[at:]), "")
		got, clean, err := Merge3(mine, strings.Join(base, ""), theirs, "bob")
		if err != nil || !clean || got != want {
			t.Fatalf("seed %d: mine %q theirs %q: %q %v %v, want %q", seed, mine, theirs, got, clean, err, want)
		}
	}
}

// A binary text (a NUL in its first 8000 bytes) is an error, nothing
// merged: git merge-file refuses it.
func TestMerge3RefusesBinary(t *testing.T) {
	t.Parallel()
	for _, c := range [][3]string{{"a\x00\n", "b\n", "c\n"}, {"a\n", "b\x00\n", "c\n"}, {"a\n", "b\n", "c\x00\n"}} {
		if got, clean, err := Merge3(c[0], c[1], c[2], "bob"); !errors.Is(err, ErrBinary) || got != "" || clean {
			t.Errorf("%q: %q %v %v", c, got, clean, err)
		}
	}
	if _, _, err := Merge3(strings.Repeat("a", 8000)+"\x00\n", "b\n", "b\n", "bob"); err != nil {
		t.Errorf("a NUL past 8000 bytes: %v", err)
	}
}

// textmergeAlphabet: the lines random texts are made of: equal lines
// that make hunks ambiguous, lines with no ASCII letter or digit (one
// with a non-ASCII letter), a digit, an empty line, a "\r" inside a line.
var textmergeAlphabet = []string{"a", "b", "c", "", "-", "ä", "1", "x\ry"}

// textmergeText: n random lines, the last's "\n" dropped at random.
func textmergeText(r *rand.Rand, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = textmergeAlphabet[r.IntN(len(textmergeAlphabet))] + "\n"
	}
	return out
}

// textmergeEdit: base's lines randomly edited: lines kept, taken away,
// changed, added; the last line's "\n" dropped at random.
func textmergeEdit(r *rand.Rand, base []string) string {
	var out []string
	for _, l := range base {
		switch r.IntN(8) {
		case 0:
		case 1:
			out = append(out, textmergeText(r, 1)...)
		case 2:
			out = append(append(out, textmergeText(r, 1+r.IntN(2))...), l)
		default:
			out = append(out, l)
		}
	}
	if r.IntN(6) == 0 {
		out = append(out, textmergeText(r, 1+r.IntN(2))...)
	}
	return textmergeJoin(r, out)
}

// textmergeJoin: the lines as a text, the last's "\n" dropped one time in four.
func textmergeJoin(r *rand.Rand, ls []string) string {
	s := strings.Join(ls, "")
	if r.IntN(4) == 0 {
		s = strings.TrimSuffix(s, "\n")
	}
	return s
}

// Random texts over a small alphabet merge as git merges them; the seed
// of a run is in its failures.
func TestMerge3RandomAgainstGit(t *testing.T) {
	t.Parallel()
	seed := rand.Uint64()
	r := rand.New(rand.NewPCG(seed, 0))
	t.Logf("seed %d", seed)
	for range 2000 {
		baseLines := textmergeText(r, r.IntN(16))
		base := textmergeJoin(r, baseLines)
		mine, theirs := textmergeEdit(r, baseLines), textmergeEdit(r, baseLines)
		textmergeCheck(t, mine, base, theirs, "bob")
		if t.Failed() {
			t.Fatalf("seed %d", seed)
		}
	}
}

// Long random texts (200 to 2000 lines, hundreds of edits a side, past
// the 256 edits where textdiff, as git, stops seeking the shortest
// script) merge as git merges them; the seed of a run is in its failures.
func TestMerge3LongTextsAgainstGit(t *testing.T) {
	t.Parallel()
	seed := rand.Uint64()
	r := rand.New(rand.NewPCG(seed, 1))
	t.Logf("seed %d", seed)
	long := append(slices.Clone(textmergeAlphabet), "{", "}", "\tx", "  y", "d", "e", "f", "g", "h", "2")
	for range 20 {
		baseLines := make([]string, 200+r.IntN(1800))
		for i := range baseLines {
			baseLines[i] = long[r.IntN(len(long))] + "\n"
		}
		base := textmergeJoin(r, baseLines)
		mine, theirs := textmergeEdit(r, baseLines), textmergeEdit(r, baseLines)
		textmergeCheck(t, mine, base, theirs, "bob")
		if t.Failed() {
			t.Fatalf("seed %d", seed)
		}
	}
}

// Mark2 of two texts is git merge-file's merge of them from an empty
// base (every run they differ in between markers, the lines they share
// once), for the cases' sides and for random texts; a binary text is an
// error.
func TestMark2IsGitsMergeFromNothing(t *testing.T) {
	t.Parallel()
	seed := rand.Uint64()
	r := rand.New(rand.NewPCG(seed, 2))
	t.Logf("seed %d", seed)
	pairs := [][2]string{{"", ""}, {"a\n", ""}, {"", "b\n"}, {"a\nb\n", "a\nb\n"}, {"a\nb\nc\n", "a\nB\nc\n"}, {"x", "y"}}
	for _, c := range textmergeCases {
		pairs = append(pairs, [2]string{c.mine, c.theirs})
	}
	for range 500 {
		base := textmergeText(r, r.IntN(12))
		pairs = append(pairs, [2]string{textmergeEdit(r, base), textmergeEdit(r, base)})
	}
	for _, p := range pairs {
		got, clean, err := Mark2(p[0], p[1], "bob")
		if err != nil {
			t.Fatalf("%q %q: %v", p[0], p[1], err)
		}
		if want, wantClean, ok := textmergeGit(t, p[0], "", p[1], "bob"); ok && (got != want || clean != wantClean) {
			t.Fatalf("seed %d, mine %q theirs %q:\ngot %v %q\ngit %v %q", seed, p[0], p[1], clean, got, wantClean, want)
		}
	}
	if _, _, err := Mark2("a\x00\n", "b\n", "bob"); !errors.Is(err, ErrBinary) {
		t.Errorf("binary: %v", err)
	}
}
