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
	if given, _, _ = strings.Cut(given, ";"); strings.Count(given, id) != 1 || strings.Contains(given, "at most") {
		h.t.Errorf("given up are %q, not %s among them, once: %s", given, id, said)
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
		{"broken, one on it by an old clock", true, func(h *mendHist) {
			h.now -= 100
			h.git("commit-tree", "HEAD~1^{tree}", "-m", "own", "-p", "HEAD")
			h.now += 100
			broken(h)
		}},
		{"on another too", false, func(h *mendHist) {
			h.replaced(h.git("commit-tree", "HEAD^{tree}", "-p", "HEAD~1", "-p", "HEAD~3", "-m", "save 6"))
		}},
		{"before the line", false, func(h *mendHist) { h.amended(-1) }},
		{"over a minute after", false, func(h *mendHist) { h.amended(61) }},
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

// logLast: the branch's log without its last line, and that one, without
// its newline.
func (h *mendHist) logLast() (before, line string) {
	h.t.Helper()
	log := strings.TrimSuffix(string(mendIndexRead(h.t, h.log())), "\n")
	at := strings.LastIndex(log, "\n") + 1
	return log[:at], log[at:]
}

// The log's last line cut short names the very commit that is passed over,
// made on the last save's Head: it says no more than the commit itself, and
// the log is mended too, also where only its cut line names what is lost.
func TestMendHistoryPassesOverTheCutLinesCommit(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	under, save := whole.landings[4].Made, whole.landings[5].Made
	for _, c := range []struct {
		name string
		do   func(h *mendHist)
		to   int // the save whose commit the branch goes to
	}{
		{"whole", func(*mendHist) {}, 5},
		{"its tree lost", func(h *mendHist) { h.empty("HEAD^{tree}") }, 5},
		{"the one under it lost", func(h *mendHist) { h.empty("HEAD~1") }, 4},
	} {
		for _, end := range []string{save, save + " ", "@exam", "+0000", "\t", "\tcommit"} { // where the line ends
			for name, leave := range map[string]func(h *mendHist){
				"torn":                func(h *mendHist) { h.tear(h.last().At) },
				"at a lost commit":    (*mendHist).atLost,
				"at the one under it": func(h *mendHist) { mendIndexWrite(h.t, h.ref(), []byte(under+"\n")); h.wrote(h.last().At) },
			} {
				if name == "at the one under it" && c.to == 5 { // that is whole
					continue
				}
				t.Run(fmt.Sprintf("%s/%q/%s", c.name, end, name), func(t *testing.T) {
					h := whole.copied(t)
					h.open()
					before, line := h.logLast()
					cut := []byte(before + line[:strings.Index(line, end)+len(end)])
					mendIndexWrite(t, h.log(), cut)
					mendIndexWrite(t, h.path("logs/HEAD"), cut)
					c.do(h)
					leave(h)
					h.passes(save, whole.landings[c.to-1].Made)
					mendIndexWrite(t, filepath.Join(h.r.Dir, "n.md"), []byte("n\n")) // or the next commit brings the lost tree again
					h.saves()
					h.logsPacks("saved")
				})
			}
		}
	}
}

// Any other cut line may be someone else's, and nothing is changed.
func TestMendHistoryPassesOverNoOtherCutLine(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	head, save, other := whole.landings[4].Made, whole.landings[5].Made, strings.Repeat("2", 40)
	const by = " a <a@exam"
	for _, c := range []struct {
		name, line string
		do         func(h *mendHist)
	}{
		{"another commit", head + " " + other + by, nil},
		{"not from the save's Head", other + " " + save + by, nil},
		{"a commit not passed over, as it is lost", head + " " + save + by, func(h *mendHist) { h.empty("HEAD") }},
		{"another's words", head + " " + save + " a <a@example.org> 1790000006 +0000\treset: mov", nil},
		{"another's line behind it", head + " " + save + by + save + " " + other + by, nil},
		{"behind an earlier cut's zeros", "\x00\x00" + head + " " + save + by, nil},
		{"more behind its id", head + " " + save + "0" + by, nil},
		{"not cut, but without words", head + " " + save + " a <a@example.org> 1790000006 +0000\n", nil},
	} {
		for _, way := range mendPassedWays[:3] {
			t.Run(c.name+"/"+way.name, func(t *testing.T) {
				h := whole.copied(t)
				h.open()
				before, _ := h.logLast()
				mendIndexWrite(t, h.log(), []byte(before+c.line))
				if c.do != nil {
					c.do(h)
				}
				way.do(h)
				h.cantTell("isn't Zonewiki's")
			})
		}
	}
}

// A SHA-256 id is compared whole too: one cut short is refused.
func TestMendHistoryCutLineSha256(t *testing.T) {
	for _, short := range []int{0, 1, 24} {
		h := mendSha256(t)
		h.save(4)
		h.open()
		before, _ := h.logLast()
		save, found := h.git("rev-parse", "HEAD"), h.last().Head
		mendIndexWrite(t, h.log(), []byte(before+found+" "+save[:64-short]))
		h.tear(h.now)
		if short == 0 {
			h.passes(save, found)
		} else {
			h.cantTell("isn't Zonewiki's")
		}
	}
}

// The branch's file is an old one, at a person's lost commit that the note
// names only as a later save's Head: where the way back from the last save
// leads to it again, that commit is why, and no circle. Where it leads past
// it, to a whole one, the branch goes there.
func TestMendHistoryAtALostHeadOfTheNote(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	for name, past := range map[string]bool{"under the last save": false, "beside it": true} {
		t.Run(name, func(t *testing.T) {
			h := whole.copied(t)
			h.person("commit", "-q", "--allow-empty", "-m", "own")
			own := h.git("rev-parse", "HEAD")
			h.save(7)
			lost := []string{own, h.git("rev-parse", "HEAD")}
			if past {
				h.person("reset", "-q", "--soft", "HEAD~2")
			}
			h.save(8)
			h.open()
			h.logCut(1)
			h.empty(append(lost, "HEAD")...)
			mendIndexWrite(t, h.ref(), []byte(own+"\n"))
			h.wrote(h.now)
			if past {
				h.back(whole.landings[5].Made)
			} else {
				h.cantTell("the lost commit " + own + " isn't Zonewiki's, or not known to be")
			}
		})
	}
}

// A cut line from the last save's Head whose second id is cut short is
// compared as far as it goes: another than the commit passed over may be
// someone else's. Where none is known, it is named.
func TestMendHistoryPassesOverShortIds(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	head, save, other := whole.landings[4].Made, whole.landings[5].Made, "22222"
	for _, c := range []struct {
		name, line string
		refused    bool
	}{
		{"the commit's", head + " " + save[:5], false},
		{"none", head + " ", false},
		{"a save's", head + " " + whole.landings[2].Made[:5], false},
		{"another's", head + " " + other, true},
		{"another's, from an earlier commit", whole.landings[2].Made + " " + other, false}, // the log lost more than its end
		{"what the branch names", head + " 11111", false},
	} {
		for _, way := range mendPassedWays[:3] {
			if c.name == "what the branch names" && way.name != "at a lost commit" {
				continue
			}
			t.Run(c.name+"/"+way.name, func(t *testing.T) {
				h := mendPassed(t, whole)
				mendIndexWrite(t, h.log(), append(mendIndexRead(t, h.log()), c.line...))
				way.do(h)
				if c.refused {
					h.cantTell("a cut line to " + other)
				} else {
					h.passes(save, head)
				}
			})
		}
	}
	t.Run("not known", func(t *testing.T) {
		h := mendPassed(t, whole)
		mendIndexWrite(t, h.log(), append(mendIndexRead(t, h.log()), head+" "+other...))
		h.empty("HEAD")
		h.tear(h.now)
		if state, said := h.mend(); state != HistoryBack || !strings.HasSuffix(said, "cut short: "+other) {
			t.Errorf("state %d: %s", state, said)
		}
	})
}

// leftOver: a commit on the last save's Head, made before seconds before the
// save's line, with a text of its own that is lost where broken: an earlier
// start gave it up for Head.
func (h *mendHist) leftOver(before int64, broken bool) (id string) {
	h.t.Helper()
	file := filepath.Join(h.t.TempDir(), "old.md")
	mendIndexWrite(h.t, file, fmt.Appendf(nil, "old %d\n", before))
	text := h.git("hash-object", "-w", file)
	h.git("update-index", "--add", "--cacheinfo", "100644,"+text+",old.md")
	h.now -= before
	id = h.git("commit-tree", h.git("write-tree"), "-p", h.last().Head, "-m", "old")
	h.now += before
	h.git("rm", "-q", "--cached", "old.md")
	if broken {
		h.empty(text)
	}
	return id
}

// on: a commit on the commit under, made before seconds before the save's
// line, all of its own whole.
func (h *mendHist) on(under string, before int64) (id string) {
	h.t.Helper()
	h.now -= before
	id = h.git("commit-tree", "HEAD^{tree}", "-p", under, "-m", "on it")
	h.now += before
	return id
}

// A broken commit from before the last save's line, on its Head, is one that
// an earlier start gave up for that: the branch goes back beside it, however
// the save's own commit shows, and it is named too.
func TestMendHistoryGoesBackBesideOneGivenUpBefore(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	for _, c := range []struct {
		name  string
		known bool              // the save's own
		do    func(h *mendHist) // that is HEAD
		to    int               // the save whose commit the branch goes to
	}{
		{"the save's lost", false, func(h *mendHist) { h.empty("HEAD") }, 5},
		{"the save's passed over", false, func(*mendHist) {}, 5},
		{"the save's passed over, broken", false, func(h *mendHist) { h.empty("HEAD:p6.md") }, 5},
		{"the save's in the log, broken", true, func(h *mendHist) {
			mendIndexWrite(h.t, h.log(), mendIndexRead(h.t, whole.log()))
			h.empty("HEAD:p6.md")
		}, 5},
		{"the save's closed, broken", true, func(h *mendHist) {
			h.last().Closed, h.last().Made = true, h.git("rev-parse", "HEAD")
			h.empty("HEAD:p6.md")
		}, 5},
		{"the one under both broken", false, func(h *mendHist) { h.empty("HEAD~1^{tree}") }, 4},
		{"two of them", false, func(h *mendHist) { h.leftOver(200, true) }, 5},
		{"an earlier line's own", false, func(h *mendHist) {
			id := h.leftOver(200, true)
			h.landings = append([]SavedLanding{{At: h.now - 200, Head: h.last().Head, Closed: true, Made: id}}, h.landings...)
		}, 5},
		{"an earlier line's Head", false, func(h *mendHist) {
			h.landings = append([]SavedLanding{{At: h.now - 50, Head: h.leftOver(200, true), Closed: true}}, h.landings...)
		}, 5},
	} {
		for _, way := range mendPassedWays[:3] {
			if c.known && way.name == "at a lost commit" { // that is someone else's
				continue
			}
			t.Run(c.name+"/"+way.name, func(t *testing.T) {
				h := mendPassed(t, whole)
				old := h.leftOver(100, true)
				h.on(h.on(old, 99), 98) // given up with it
				c.do(h)
				way.do(h)
				state, said := h.mend()
				if _, at := HeadID(h.path("")); state != HistoryBack || at != whole.landings[c.to-1].Made {
					t.Fatalf("state %d, at %s, want back at save %d's: %s", state, at, c.to, said)
				}
				_, given, _ := strings.Cut(said, "commits given up: ")
				if given, _, _ = strings.Cut(given, ";"); strings.Count(given, old) != 1 {
					t.Errorf("given up are %q, not %s among them, once: %s", given, old, said)
				}
				h.saves()
			})
		}
	}
	t.Run("the branch at it", func(t *testing.T) {
		h := mendPassed(t, whole)
		old := h.leftOver(100, true)
		mendIndexWrite(t, h.ref(), []byte(old+"\n"))
		h.passes(old, whole.landings[4].Made)
	})
}

// Any other old commit there may be someone's, and nothing is changed.
func TestMendHistoryGoesBackBesideNoOther(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	for _, c := range []struct {
		name string
		do   func(h *mendHist)
		says string
	}{
		{"a whole one", func(h *mendHist) { h.leftOver(100, false) }, "someone else's commit"},
		{"a whole one beside a broken one", func(h *mendHist) { h.leftOver(100, false); h.leftOver(200, true) }, "someone else's commit"},
		{"a newer one on it", func(h *mendHist) { h.on(h.leftOver(100, true), 0) }, "someone else's commit"},
		{"a newer one on one on it", func(h *mendHist) { h.on(h.on(h.leftOver(100, true), 99), -100) }, "someone else's commit"},
		{"a broken one without a time", func(h *mendHist) {
			file := filepath.Join(h.t.TempDir(), "commit")
			text := h.git("cat-file", "commit", h.leftOver(100, true))
			mendIndexWrite(h.t, file, []byte(strings.ReplaceAll(text, fmt.Sprintf(" %d +0000", h.now-100), "")+"\n"))
			h.git("hash-object", "-t", "commit", "-w", "--literally", file)
		}, "invalid author/committer line"}, // git's check then says so of any commit
		{"a merge into another, that one whole", func(h *mendHist) {
			h.now -= 100
			other := h.git("commit-tree", "HEAD~2^{tree}", "-p", "HEAD~2", "-m", "other")
			h.git("commit-tree", "HEAD^{tree}", "-p", other, "-p", "HEAD~1", "-m", "merge")
			h.now += 100
			h.empty("HEAD~1^{tree}")
		}, "someone else's commit"},
	} {
		for _, own := range []string{"lost", "passed over"} {
			t.Run(c.name+"/the save's "+own, func(t *testing.T) {
				h := mendPassed(t, whole)
				c.do(h)
				if own == "lost" {
					h.empty("HEAD")
				}
				h.tear(h.now)
				h.cantTell(c.says)
			})
		}
	}
	for name, before := range map[string]int64{"the line's second": 0, "after the line": -1} { // may be the save's own (passOver)
		t.Run("a broken one of "+name, func(t *testing.T) {
			h := mendPassed(t, whole)
			h.leftOver(before, true)
			h.tear(h.now)
			h.cantTell("someone else's commit")
		})
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for name, answer := range map[string]string{
		"the check says nothing":     "exit 1",
		"the check can't run":        "exit 127",
		"the check is killed":        "kill -9 $$",
		"what it misses is there":    `echo "missing blob ` + whole.git("rev-parse", "HEAD~1:p1.md") + `"; exit 2`,
		"the check fails, all there": `'` + real + `' "$@"; exit 1`,
	} {
		t.Run(name, func(t *testing.T) {
			h := mendPassed(t, whole)
			old := h.leftOver(100, name != "the check fails, all there")
			tree := h.git("rev-parse", old+"^{tree}") // the check asks whether that is whole
			h.empty("HEAD")
			h.tear(h.now)
			mendIndexGitScript(t, `case " $* " in *" fsck "*" `+tree+` ") `+answer+`;; esac`)
			h.cantTell("someone else's commit " + old)
		})
	}
}
