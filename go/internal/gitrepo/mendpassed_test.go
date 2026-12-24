package gitrepo

import (
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// mendPassed: a mendHist whose last save was cut short: its line isn't
// closed, and the branch's log doesn't name its commit yet.
func mendPassed(t *testing.T, whole *mendHist) *mendHist {
	h := whole.copied(t)
	h.open()
	h.logCut(1)
	h.last().Files = maps.Clone(h.last().Files)
	return h
}

// replaced: the last save's commit made as id in its place.
func (h *mendHist) replaced(id string) {
	h.t.Helper()
	was := h.object("HEAD")
	h.git("update-ref", "HEAD", id)
	h.logCut(1)
	h.remove(was)
	h.wrote(h.last().At)
}

// amended: the last save's commit made anew with what do changed in the
// index, after seconds after the save's line.
func (h *mendHist) amended(after int64, do ...string) {
	h.t.Helper()
	if len(do) > 0 {
		h.git(do...)
	}
	h.now += after
	h.replaced(h.git("commit-tree", h.git("write-tree"), "-p", "HEAD~1", "-m", "save 6"))
	h.now -= after
}

// mendPassedWays: how a cut leaves the branch's file and more around the
// commit that only lies there.
var mendPassedWays = []struct {
	name  string
	whole bool // only where no object is lost: a pack takes them all
	do    func(h *mendHist)
}{
	{"torn", false, func(h *mendHist) { h.tear(h.last().At) }},
	{"torn, the index too", false, func(h *mendHist) {
		h.tear(h.last().At)
		index := mendIndexRead(h.t, h.path("index"))
		mendIndexWrite(h.t, h.path("index"), index[:len(index)/2])
	}},
	{"at a lost commit", false, func(h *mendHist) { h.atLost() }},
	{"torn, packed", true, func(h *mendHist) { h.pack(); h.tear(h.last().At) }},
	{"at a lost commit, packed", true, func(h *mendHist) { h.pack(); h.atLost() }},
}

// atLost: the branch's file names a commit that is lost and in no log.
func (h *mendHist) atLost() {
	h.t.Helper()
	mendIndexWrite(h.t, h.ref(), []byte(strings.Repeat("1", 40)+"\n"))
	h.wrote(h.last().At)
}

// The commit of a last save cut short that lies there and that nothing of
// the branch names is passed over, named, and its texts are committed anew:
// where it changes only what the save's line says, or is broken itself.
func TestMendHistoryPassesOverTheLastSavesOwn(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	for _, c := range []struct {
		name string
		lost bool // an object is
		do   func(h *mendHist)
		to   int // the save whose commit the branch goes to
	}{
		{"as noted", false, func(*mendHist) {}, 5},
		{"fewer than noted", false, func(h *mendHist) {
			h.last().Files["p1.md"] = &[2]int64{1, 7}
			h.last().Files["never.md"] = nil
		}, 5},
		{"a file removed", false, func(h *mendHist) {
			h.last().Files["p1.md"] = nil
			h.amended(0, "rm", "-q", "p1.md")
		}, 5},
		{"a page in a folder", false, func(h *mendHist) {
			rel := "d/e/a \"ü\"\nb.md"
			if err := os.MkdirAll(filepath.Join(h.r.Dir, "d/e"), 0o755); err != nil {
				h.t.Fatal(err)
			}
			mendIndexWrite(h.t, filepath.Join(h.r.Dir, rel), []byte("n\n"))
			h.last().Files[rel] = &[2]int64{1, 2}
			h.amended(0, "add", rel)
		}, 5},
		{"a minute after the line", false, func(h *mendHist) { h.amended(60) }, 5},
		{"its tree lost", true, func(h *mendHist) { h.empty("HEAD^{tree}") }, 5},
		{"a text lost", true, func(h *mendHist) { h.empty("HEAD:p6.md") }, 5},
		{"a text lost, not as noted", true, func(h *mendHist) {
			h.last().Files = nil
			h.empty("HEAD:p6.md")
		}, 5},
		{"the one under it lost", true, func(h *mendHist) { h.empty("HEAD~1") }, 4},
		{"the tree of the one under it lost", true, func(h *mendHist) { h.empty("HEAD~1^{tree}") }, 4},
	} {
		for _, way := range mendPassedWays {
			if way.whole && c.lost {
				continue
			}
			t.Run(c.name+"/"+way.name, func(t *testing.T) {
				h := mendPassed(t, whole)
				c.do(h)
				id := h.git("rev-parse", "HEAD")
				way.do(h)
				h.passes(id, whole.landings[c.to-1].Made)
				h.saves()
			})
		}
	}
	t.Run("the one under it lost/the branch at that", func(t *testing.T) {
		h := mendPassed(t, whole)
		id := h.git("rev-parse", "HEAD")
		h.empty("HEAD~1")
		mendIndexWrite(t, h.ref(), []byte(whole.landings[4].Made+"\n"))
		h.passes(id, whole.landings[3].Made)
		h.saves()
	})
}

// passes: MendHistory takes the branch to to, and names the commit id among
// those given up, their number known.
func (h *mendHist) passes(id, to string) {
	h.t.Helper()
	state, said := h.mend()
	if _, at := HeadID(h.path("")); state != HistoryBack || at != to {
		h.t.Fatalf("state %d, at %s, want back at %s: %s", state, at, to, said)
	}
	_, given, _ := strings.Cut(said, "commits given up: ")
	if given, _, _ = strings.Cut(given, ";"); !strings.Contains(given, id) || strings.Contains(given, "at most") {
		h.t.Errorf("given up are %q, not %s among them: %s", given, id, said)
	}
}

// Any other that lies there may be someone else's, and nothing is changed.
func TestMendHistoryPassesOverNothingElse(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	side := func(h *mendHist, after int64, on ...string) { // a commit on on, on no branch
		h.now += after
		h.git(append([]string{"commit-tree", "HEAD^{tree}", "-m", "own"}, on...)...)
		h.now -= after
	}
	broken := func(h *mendHist) { h.empty("HEAD:p6.md") }
	for _, c := range []struct {
		name string
		lost bool // an object is
		do   func(h *mendHist)
	}{
		{"one path more", false, func(h *mendHist) {
			mendIndexWrite(h.t, filepath.Join(h.r.Dir, "n.md"), []byte("n\n"))
			h.amended(0, "add", "n.md")
		}},
		{"one more removed", false, func(h *mendHist) { h.amended(0, "rm", "-q", "p1.md") }},
		{"another's mode", false, func(h *mendHist) { h.amended(0, "update-index", "--chmod=+x", "p1.md") }},
		{"another size", false, func(h *mendHist) { h.last().Files["p6.md"] = &[2]int64{1, 8} }},
		{"there, noted as gone", false, func(h *mendHist) { h.last().Files["p6.md"] = nil }},
		{"gone, noted as there", false, func(h *mendHist) {
			h.last().Files["p1.md"] = &[2]int64{1, 7}
			h.amended(0, "rm", "-q", "p1.md")
		}},
		{"no file changed", false, func(h *mendHist) { h.amended(0, "read-tree", "HEAD~1") }},
		{"two there", false, func(h *mendHist) { side(h, 1, "-p", "HEAD~1") }},
		{"two there, the first broken", true, func(h *mendHist) {
			h.git("commit-tree", "HEAD~1^{tree}", "-p", "HEAD~1", "-m", "own")
			broken(h)
		}},
		{"an earlier save's own beside it", false, func(h *mendHist) {
			id := h.git("commit-tree", "HEAD~1^{tree}", "-p", "HEAD~1", "-m", "an earlier save")
			h.landings = append([]SavedLanding{{At: h.now, Head: h.last().Head, Closed: true, Made: id}}, h.landings...)
		}},
		{"the save's own in the log, lost", true, func(h *mendHist) {
			side(h, 1, "-p", "HEAD~1")
			mendIndexWrite(h.t, h.log(), mendIndexRead(h.t, whole.log()))
			h.empty("HEAD")
		}},
		{"one on it", false, func(h *mendHist) { side(h, 1, "-p", "HEAD") }},
		{"one on it by an old clock", false, func(h *mendHist) { side(h, -100, "-p", "HEAD") }},
		{"broken, one on it by an old clock", true, func(h *mendHist) { side(h, -100, "-p", "HEAD"); broken(h) }},
		{"on another too", false, func(h *mendHist) {
			h.replaced(h.git("commit-tree", "HEAD^{tree}", "-p", "HEAD~1", "-p", "HEAD~3", "-m", "save 6"))
		}},
		{"before the line", false, func(h *mendHist) { h.amended(-1) }},
		{"over a minute after", false, func(h *mendHist) { h.amended(61) }},
		{"broken, before the line", true, func(h *mendHist) { h.amended(-1); broken(h) }},
		{"broken, over a minute after", true, func(h *mendHist) { h.amended(61); broken(h) }},
		{"the line closed", false, func(h *mendHist) { h.last().Closed = true }},
		{"broken, the line closed", true, func(h *mendHist) { h.last().Closed = true; broken(h) }},
	} {
		for _, way := range mendPassedWays {
			if way.whole && c.lost {
				continue
			}
			t.Run(c.name+"/"+way.name, func(t *testing.T) {
				h := mendPassed(t, whole)
				c.do(h)
				way.do(h)
				h.cantTell()
			})
		}
	}
}

// Where git can't answer for the commit, it isn't passed over: a check
// that fails with nothing lost, or a listing that ends early or isn't one.
func TestMendHistoryPassesOverNothingGitCantRead(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	made, found := whole.landings[5].Made, whole.landings[4].Made
	for _, answer := range []string{`fsck "*" ` + made + ` ") exit 1`, `ls-tree "*" ` + made + ` ") exit 1`, `ls-tree "*" ` + found + ` ") exit 1`,
		`ls-tree "*" ` + made + ` ") '` + real + `' "$@"; exit 1`, `ls-tree "*" ` + made + ` ") printf "half\\0"`} {
		t.Run(answer, func(t *testing.T) {
			h := mendPassed(t, whole)
			for i := range 5 { // so that a Head without files would differ in noted ones alone
				h.last().Files[fmt.Sprintf("p%d.md", i+1)] = &[2]int64{1, 7}
			}
			h.tear(h.now)
			mendIndexGitScript(t, `case " $* " in *" `+answer+`;; esac`)
			h.cantTell(made)
		})
	}
}
