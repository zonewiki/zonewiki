package gitrepo

import (
	"cmp"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// typed: a person's commit of a file name of its own, by git commit with
// more arguments; its id.
func (h *mendHist) typed(name string, more ...string) string {
	h.t.Helper()
	mendIndexWrite(h.t, filepath.Join(h.r.Dir, name), []byte("by hand: "+name+"\n"))
	h.git("add", name)
	h.person(append([]string{"commit", "-q", "-m", name}, more...)...)
	return h.git("rev-parse", "HEAD")
}

// aside: a commit of the tree of rev on parents, on no branch, after by seconds.
func (h *mendHist) aside(by int64, rev string, parents ...string) string {
	h.t.Helper()
	at := h.now
	h.now += by
	defer func() { h.now = at }()
	args := []string{"commit-tree", rev + "^{tree}", "-m", "aside"}
	for _, p := range parents {
		args = append(args, "-p", p)
	}
	return h.git(args...)
}

// noNote: no line of a saved note is there.
func (h *mendHist) noNote() { h.landings = nil }

// Nobody's whole commit is given up unseen: one that no line of the note
// made, and that is whole by itself, leaves the history to the admin,
// wherever it stood. What is broken itself holds up nothing.
func TestMendHistoryKeepsAPersonsWholeCommit(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	made := func(at int) string { return whole.landings[at-1].Made }
	const refuses = "" // left to the admin
	for _, c := range []struct {
		name string
		do   func(h *mendHist) (back string)
		says string // among its words, where it refuses
	}{
		// On the way back.
		{"on a save's lost one", func(h *mendHist) string { h.typed("a"); h.empty("HEAD~1"); return refuses }, "isn't Zonewiki's"},
		{"on a save's lost one, torn", func(h *mendHist) string { h.typed("a"); h.empty("HEAD~1"); h.tear(h.now); return refuses }, ""},
		{"on a save's lost one, no note", func(h *mendHist) string { h.typed("a"); h.empty("HEAD~1"); h.noNote(); return refuses }, "isn't Zonewiki's"},
		{"on a save's without its tree", func(h *mendHist) string { h.typed("a"); h.empty("HEAD~1^{tree}"); return refuses }, "isn't Zonewiki's"},
		{"on a person's lost one", func(h *mendHist) string { h.typed("a"); h.typed("b"); h.empty("HEAD~1"); return refuses }, "isn't Zonewiki's"},
		{"on a person's without its tree", func(h *mendHist) string {
			h.typed("a")
			h.typed("b")
			h.empty("HEAD~1^{tree}")
			return refuses
		}, "isn't Zonewiki's"},
		{"on a person's without a text", func(h *mendHist) string {
			h.typed("a")
			h.git("rm", "-q", "--cached", "a")
			h.typed("b")
			h.empty("HEAD~1:a")
			return refuses
		}, "isn't Zonewiki's"},
		{"under a save's lost one, on a lost one", func(h *mendHist) string {
			h.typed("a")
			h.save(7)
			h.empty("HEAD", "HEAD~2")
			return refuses
		}, "isn't Zonewiki's"},
		{"a text of it lost, on a save's lost one", func(h *mendHist) string { h.typed("a"); h.empty("HEAD:a", "HEAD~1"); return refuses }, "isn't Zonewiki's"},
		{"its tree lost, on a save's lost one", func(h *mendHist) string { h.typed("a"); h.empty("HEAD^{tree}", "HEAD~1"); return refuses }, "isn't Zonewiki's"},
		{"between two saves, the branch's file from before", func(h *mendHist) string {
			h.typed("a")
			h.save(7)
			mendIndexWrite(h.t, h.ref(), []byte(made(5)+"\n"))
			h.empty(made(5))
			return refuses
		}, ""},
		{"on a save's lost one, noted as found by one that made none", func(h *mendHist) string {
			own := h.typed("a")
			h.landings = append(h.landings, SavedLanding{At: h.now + 1, Head: own, Closed: true})
			h.empty("HEAD~1")
			return refuses
		}, "isn't Zonewiki's"},

		// The one that an amend, a rebase or a reset left.
		{"amended", func(h *mendHist) string {
			h.typed("a")
			h.typed("b", "--amend")
			h.empty("HEAD^{tree}")
			return refuses
		}, "isn't Zonewiki's"},
		{"amended, no note", func(h *mendHist) string {
			h.typed("a")
			h.typed("b", "--amend")
			h.empty("HEAD:b")
			h.noNote()
			return refuses
		}, "isn't Zonewiki's"},
		{"a save's amended", func(h *mendHist) string { h.typed("b", "--amend"); h.empty("HEAD^{tree}"); return refuses }, "isn't Zonewiki's"},
		{"amended twice, both without a text", func(h *mendHist) string {
			h.typed("a")
			h.typed("b", "--amend")
			h.typed("c", "--amend")
			h.empty("HEAD:b", "HEAD:c")
			return refuses
		}, "isn't Zonewiki's"},
		{"amended, both without a text", func(h *mendHist) string {
			h.typed("a")
			h.typed("b", "--amend")
			h.empty("HEAD:a", "HEAD:b")
			return refuses
		}, "isn't Zonewiki's"},
		{"amended and lost, its amended one without a text", func(h *mendHist) string {
			own := h.typed("a")
			h.typed("b", "--amend")
			h.empty("HEAD:b", own)
			return refuses
		}, "isn't Zonewiki's"},
		{"amended, on a lost one", func(h *mendHist) string {
			h.typed("a")
			h.typed("b", "--amend")
			h.empty("HEAD:b", "HEAD~1")
			return refuses
		}, "isn't Zonewiki's"},
		{"amended, its line lost", func(h *mendHist) string {
			h.typed("a")
			h.typed("b", "--amend")
			h.empty("HEAD^{tree}")
			h.logCut(1)
			return refuses
		}, "isn't Zonewiki's"},
		{"amended, its line lost, no note", func(h *mendHist) string {
			h.typed("a")
			h.typed("b", "--amend")
			h.empty("HEAD^{tree}")
			h.logCut(1)
			h.noNote()
			return refuses
		}, "isn't Zonewiki's"},
		{"amended, its line cut in its words", func(h *mendHist) string {
			h.typed("a")
			h.typed("b", "--amend")
			h.empty("HEAD^{tree}")
			b := mendIndexRead(h.t, h.log())
			mendIndexWrite(h.t, h.log(), b[:len(b)-9])
			return refuses
		}, ""},
		{"rebased", func(h *mendHist) string {
			h.typed("a")
			h.rebased(made(5))
			h.empty("HEAD:b")
			return refuses
		}, "isn't Zonewiki's"},
		{"reset away before a commit", func(h *mendHist) string {
			h.typed("a")
			h.person("reset", "-q", "--soft", made(6))
			h.typed("b")
			h.empty("HEAD:b")
			return refuses
		}, "isn't Zonewiki's"},

		// Merged in.
		{"merged in, the merge without its tree", func(h *mendHist) string {
			h.merge(h.aside(-900, "HEAD", made(2)))
			h.empty("HEAD^{tree}")
			return refuses
		}, "isn't Zonewiki's"},
		{"merged in, a save on the merge, both without their trees", func(h *mendHist) string {
			h.merge(h.aside(-900, "HEAD", made(2)))
			h.save(7)
			h.empty("HEAD^{tree}", "HEAD~1^{tree}")
			return refuses
		}, "isn't Zonewiki's"},
		{"merged in without its text, the merge without its tree", func(h *mendHist) string {
			side := h.typed("a")
			h.git("reset", "-q", "--hard", made(6))
			h.merge(side)
			h.empty("HEAD^{tree}", side+":a")
			return refuses
		}, "isn't Zonewiki's"},
		{"merged in and lost, the merge without its tree", func(h *mendHist) string {
			side := h.aside(-900, "HEAD", made(2))
			h.merge(side)
			h.empty("HEAD^{tree}", side)
			return refuses
		}, "can't be told"},

		// Beside the way.
		{"from before on another branch, a commit without its text", func(h *mendHist) string {
			h.git("branch", "side", h.aside(-900, "HEAD~1", made(3)))
			h.typed("a")
			h.empty("HEAD:a")
			return refuses
		}, "isn't Zonewiki's"},
		{"from before on another branch, a commit without its text, no note", func(h *mendHist) string {
			h.git("branch", "side", h.aside(-900, "HEAD~1", made(3)))
			h.typed("a")
			h.empty("HEAD:a")
			h.noNote()
			return refuses
		}, "isn't Zonewiki's"},
		{"from before on another branch at the place, a commit without its text, no note", func(h *mendHist) string {
			h.git("branch", "side", h.aside(0, "HEAD~1", made(6)))
			h.typed("a")
			h.empty("HEAD:a")
			h.noNote()
			return refuses
		}, "isn't Zonewiki's"},
		{"on a broken one, the branch's file old", func(h *mendHist) string {
			own := h.typed("a")
			h.git("rm", "-q", "--cached", "a")
			h.typed("b")
			h.empty(own + ":a")
			mendIndexWrite(h.t, h.ref(), []byte(own+"\n"))
			return refuses
		}, "isn't Zonewiki's"},
		{"rebased onto a newer one, the one it came from lost", func(h *mendHist) string {
			own := h.typed("a")
			h.rebased(made(5))
			h.empty("HEAD:b", own)
			return refuses
		}, "can't be told"},
		{"dated before, its parent lost, torn", func(h *mendHist) string {
			under := h.aside(-900, "HEAD~1", made(2))
			h.aside(-900, "HEAD~2", under)
			h.empty(under)
			h.tear(h.now)
			return refuses
		}, "beside"},
		{"without a text, torn", func(h *mendHist) string {
			h.typed("a")
			h.empty("HEAD:a")
			h.remove(h.log())
			h.tear(h.now)
			return made(6)
		}, ""},
		{"over a minute after the last save's open line, without a text, torn", func(h *mendHist) string {
			h.open()
			h.logCut(1)
			h.amended(61)
			h.empty("HEAD:p6.md")
			h.tear(h.now)
			return made(5)
		}, ""},
		{"without its tree and an older one on it, torn", func(h *mendHist) string {
			own := h.typed("a")
			h.aside(-900, made(4), own)
			h.empty("HEAD^{tree}")
			h.remove(h.log())
			h.tear(h.now)
			return refuses
		}, "beside"},
		{"reset away in the last minutes, torn", func(h *mendHist) string {
			h.typed("a")
			h.person("reset", "-q", "--soft", made(6))
			h.save(7)
			h.empty("HEAD")
			h.tear(h.now)
			return refuses
		}, "beside"},
		{"reset away long before, torn", func(h *mendHist) string {
			h.typed("a")
			h.person("reset", "-q", "--soft", made(6))
			h.now += 3600
			h.save(7)
			h.empty("HEAD")
			h.tear(h.now)
			return made(6)
		}, ""},
		{"reset away, the branch's file and log whole", func(h *mendHist) string {
			h.typed("a")
			h.person("reset", "-q", "--soft", made(6))
			h.save(7)
			h.empty("HEAD")
			return made(6)
		}, ""},
		{"on the lost one the last save found, from before it", func(h *mendHist) string {
			h.aside(0, "HEAD~1", made(6))
			h.now += 9
			h.save(7)
			h.empty("HEAD", "HEAD~1")
			return refuses
		}, "beside"},

		// Come from one that is lost, so what that stood on isn't known.
		{"rebased from a lost one, reset away, the branch's file old", func(h *mendHist) string {
			own := h.typed("a")
			h.oldAt(h.rebased(made(5)), own)
			return refuses
		}, "which is lost, so what that stood on can't be told"},
		{"rebased from a lost one, amended, reset away, the branch's file old", func(h *mendHist) string {
			own := h.typed("a")
			between := h.rebased(made(5))
			h.oldAt(h.typed("c", "--amend"), own, between)
			return refuses
		}, "which is lost, so what that stood on can't be told"},
		{"amended from a lost one, reset away, the branch's file old", func(h *mendHist) string {
			own := h.typed("a")
			h.oldAt(h.typed("b", "--amend"), own)
			return made(6)
		}, ""},
		{"rebased, its line lost, reset away, the branch's file old", func(h *mendHist) string {
			own := h.typed("a")
			to := h.rebased(made(5))
			h.oldAt(to, own)
			lines := strings.SplitAfter(string(mendIndexRead(h.t, h.log())), "\n")
			lines = slices.DeleteFunc(lines, func(l string) bool { return strings.HasPrefix(l, own+" "+to) })
			mendIndexWrite(h.t, h.log(), []byte(strings.Join(lines, "")))
			return refuses
		}, "the branch's log has no line that says how it came to"},
		{"rebased from a lost one, without a text, under a save, the branch's file from before", func(h *mendHist) string {
			own := h.typed("a")
			h.rebased(made(5))
			h.save(7)
			h.empty("HEAD~1:b", own, made(5))
			mendIndexWrite(h.t, h.ref(), []byte(made(5)+"\n"))
			return refuses
		}, "which is lost, so what that stood on can't be told"},

		// Taken for the last save's own, whose line isn't closed.
		{"in the last save's minute, on a lost one", func(h *mendHist) string {
			h.last().Files = maps.Clone(h.last().Files)
			delete(h.last().Files, "p6.md")
			h.open()
			h.empty("HEAD~1")
			return refuses
		}, "as the last save"},
		{"in the last save's minute, on a lost one, not in the log", func(h *mendHist) string {
			h.last().Files = maps.Clone(h.last().Files)
			delete(h.last().Files, "p6.md")
			h.open()
			h.empty("HEAD~1")
			h.logCut(1)
			h.tear(h.now)
			return refuses
		}, "as the last save"},
		{"in the last save's minute, on a lost one, the branch elsewhere", func(h *mendHist) string {
			h.last().Files = maps.Clone(h.last().Files)
			delete(h.last().Files, "p6.md")
			h.open()
			h.logCut(1)
			h.git("update-ref", "refs/heads/m", made(4))
			own := h.typed("a")
			h.empty(own+":a", made(5))
			return refuses
		}, "isn't Zonewiki's"},
		{"the last save's own, on a lost one", func(h *mendHist) string { h.open(); h.empty("HEAD~1"); return made(4) }, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := whole.copied(t)
			if back := c.do(h); back != refuses {
				h.back(back)
			} else {
				h.cantTell(c.says)
			}
		})
	}
}

// rebased: the branch at a commit on onto, with a file b, as a rebase leaves
// it; its id.
func (h *mendHist) rebased(onto string) string {
	h.t.Helper()
	mendIndexWrite(h.t, filepath.Join(h.r.Dir, "b"), []byte("b\n"))
	h.git("add", "b")
	h.now++
	id := h.git("commit-tree", h.git("write-tree"), "-p", onto, "-m", "a")
	h.git("update-ref", "-m", "rebase (finish): refs/heads/m onto x", "HEAD", id)
	return id
}

// oldAt: the branch reset from its commit id to the last save's, and a save
// begun there; then a cut that leaves the branch's file at id, and takes id and
// lost.
func (h *mendHist) oldAt(id string, lost ...string) {
	h.t.Helper()
	h.person("reset", "-q", "--soft", h.last().Made)
	h.now++
	h.landings = append(h.landings, SavedLanding{At: h.now, Head: h.last().Made})
	h.empty(append(lost, id)...)
	mendIndexWrite(h.t, h.ref(), []byte(id+"\n"))
	h.wrote(h.now)
}

// merge: a person's merge of side, with a file of its own.
func (h *mendHist) merge(side string) {
	h.t.Helper()
	h.now += h.step
	mendIndexWrite(h.t, filepath.Join(h.r.Dir, "merged"), []byte("merged\n"))
	h.git("add", "merged")
	h.git("update-ref", "-m", "commit (merge): side", "HEAD", h.git("commit-tree", h.git("write-tree"), "-m", "side", "-p", "HEAD", "-p", side))
	h.wrote(h.now)
}

// Where git doesn't say whether a commit is whole itself, it isn't given up.
func TestMendHistoryAsksWhetherACommitIsWhole(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	h := whole.copied(t)
	h.typed("a")
	tree := h.git("rev-parse", "HEAD^{tree}")
	h.empty("HEAD~1")
	for _, git := range []string{`fsck "*" ` + tree + ` "*) exit 1`, `cat-file -p "*) exit 1`} {
		mendIndexGitScript(t, `case " $* " in *" `+git+`;; esac`)
		h.cantTell()
	}
}

// A commit beside the way that is left out is named: one broken itself, and
// one the branch had gone back from by a log that may lack its end.
func TestMendHistoryNamesWhatItLeavesBeside(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	h := whole.copied(t)
	own := h.typed("a")
	h.person("reset", "-q", "--soft", "HEAD~1")
	h.now += 3600
	h.save(7)
	h.tear(h.now)
	if _, said := h.mend(); !strings.Contains(said, "may have lost its end: "+own) {
		t.Errorf("it says %q", said)
	}
	h = whole.copied(t)
	own = h.typed("a")
	h.person("reset", "-q", "--soft", "HEAD~1")
	h.save(7)
	h.empty("HEAD")
	if _, said := h.mend(); !strings.Contains(said, "log goes back from them: "+own) {
		t.Errorf("it says %q", said)
	}
	h = whole.copied(t)
	own = h.typed("a")
	h.empty("HEAD:a")
	h.remove(h.log())
	h.tear(h.now)
	if _, said := h.mend(); !strings.Contains(said, "broken themselves, and left out: "+own) {
		t.Errorf("it says %q", said)
	}
}

// moved: the branch rebased by git onto a commit of a file c on rev.
func (h *mendHist) moved(rev string) {
	h.t.Helper()
	h.git("checkout", "-q", "-b", "x", rev)
	h.typed("c")
	h.git("checkout", "-q", "m")
	h.now += 5
	h.git("rebase", "-q", "x")
	h.wrote(h.now)
}

// oldFile: the branch's file as it was at id.
func (h *mendHist) oldFile(id string) {
	h.t.Helper()
	mendIndexWrite(h.t, h.ref(), []byte(id+"\n"))
	h.wrote(h.now)
}

// opened: the open line of a save on the branch that made no commit.
func (h *mendHist) opened() {
	h.landings = append(h.landings, SavedLanding{At: h.now + 1, Head: h.git("rev-parse", "HEAD"), Files: map[string]*[2]int64{"z": {1, 1}}})
}

// Where the cut took more than the commits (the last lines of the branch's
// log, the branch's file, the lines of the note), a person's whole commit
// that only what is left shows is still found; and what the note or the log
// accounts for holds up nothing.
func TestMendHistoryFindsAPersonsCommitByWhatIsLeft(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	made := func(at int) string { return whole.landings[at-1].Made }
	const refuses = "" // left to the admin
	for _, c := range []struct {
		name string
		do   func(h *mendHist) (back string)
		says string // among its words, where it refuses
	}{
		// The log's last lines lost.
		{"squashed, the reset's line and the commit's lost", func(h *mendHist) string {
			h.typed("a")
			h.person("reset", "-q", "--soft", made(5))
			h.typed("b")
			h.logCut(2)
			h.empty("HEAD:b")
			return refuses
		}, "isn't Zonewiki's"},
		{"squashed, the commit's line lost", func(h *mendHist) string {
			h.typed("a")
			h.person("reset", "-q", "--soft", made(5))
			h.typed("b")
			h.logCut(1)
			h.empty("HEAD:b")
			return refuses
		}, "isn't Zonewiki's"},
		{"squashed an hour later, the log gone", func(h *mendHist) string {
			h.typed("a")
			h.now += 3600
			h.person("reset", "-q", "--soft", made(5))
			h.typed("b")
			h.remove(h.log())
			h.empty("HEAD:b")
			return refuses
		}, "isn't Zonewiki's"},
		{"squashed with a save whose line doesn't say what it was on, the log gone", func(h *mendHist) string {
			h.typed("a")
			h.save(7)
			h.last().Head = ""
			h.now += 3600
			h.person("reset", "-q", "--soft", made(5))
			h.typed("b")
			h.remove(h.log())
			h.empty("HEAD:b")
			return refuses
		}, "isn't Zonewiki's"},
		{"rebased, its line lost", func(h *mendHist) string {
			h.typed("a")
			h.moved(made(5))
			h.logCut(1)
			h.empty("HEAD^{tree}")
			return refuses
		}, "isn't Zonewiki's"},
		{"two rebased, their line lost", func(h *mendHist) string {
			h.typed("a")
			h.typed("b")
			h.moved(made(5))
			h.logCut(1)
			h.empty("HEAD^{tree}")
			return refuses
		}, "isn't Zonewiki's"},
		{"rebased, its line and the commit's lost, no note", func(h *mendHist) string {
			h.typed("a")
			h.moved(made(6))
			h.logCut(2)
			h.empty("HEAD^{tree}")
			h.noNote()
			return refuses
		}, "isn't Zonewiki's"},
		{"rebased, no log, no note", func(h *mendHist) string {
			h.typed("a")
			h.moved(made(6))
			h.remove(h.log())
			h.empty("HEAD^{tree}")
			h.noNote()
			return refuses
		}, "isn't Zonewiki's"},
		{"rebased and a save on it, their lines lost", func(h *mendHist) string {
			h.typed("a")
			h.moved(made(5))
			h.save(7)
			h.logCut(2)
			h.empty("HEAD^{tree}", "HEAD~1^{tree}")
			return refuses
		}, "isn't Zonewiki's"},
		{"amended, two saves on it, their lines lost", func(h *mendHist) string {
			h.typed("a")
			own := h.typed("b", "--amend")
			h.save(7)
			h.save(8)
			h.logCut(2)
			h.empty("HEAD^{tree}", "HEAD~1^{tree}")
			return own
		}, ""},
		{"none, one gone back from an hour before, the last commit's line lost", func(h *mendHist) string {
			h.typed("a")
			h.person("reset", "-q", "--soft", made(6))
			h.now += 3600
			h.save(7)
			h.typed("b")
			h.logCut(1)
			h.empty("HEAD:b")
			return refuses
		}, "isn't Zonewiki's"},
		{"none, one on another branch an hour before, the last commit's line lost", func(h *mendHist) string {
			h.now += 7200
			h.git("branch", "side", h.aside(-3600, "HEAD", made(4)))
			h.typed("a")
			h.logCut(1)
			h.empty("HEAD:a")
			return refuses
		}, "isn't Zonewiki's"},
		{"gone back from long before, but found there by an open line", func(h *mendHist) string {
			h.typed("a")
			h.opened()
			h.now += 3600
			h.person("reset", "-q", "--soft", made(6))
			h.person("reset", "-q", "--soft", made(5))
			h.typed("b")
			h.logCut(2)
			h.empty("HEAD:b")
			return refuses
		}, "isn't Zonewiki's"},

		// The branch's file an older one.
		{"gone back from, but found there by an open line", func(h *mendHist) string {
			h.typed("a")
			h.opened()
			h.person("reset", "-q", "--soft", made(6))
			h.empty("HEAD^{tree}")
			return refuses
		}, "beside"},
		{"on the save the file names, under a save whose line doesn't say so", func(h *mendHist) string {
			h.typed("a")
			h.save(7)
			h.last().Head = ""
			h.empty(made(6) + "^{tree}")
			h.oldFile(made(6))
			return refuses
		}, "beside"},
		{"on the save the file names, under a lost save whose line doesn't say so", func(h *mendHist) string {
			h.typed("a")
			h.save(7)
			h.last().Head = ""
			h.empty("HEAD", made(6)+"^{tree}")
			h.oldFile(made(6))
			return refuses
		}, "can't be told"},
		{"on the save the file names, an open line on it", func(h *mendHist) string {
			h.typed("a")
			h.opened()
			h.empty(made(6) + "^{tree}")
			h.oldFile(made(6))
			return refuses
		}, "beside"},
		{"on the lost save the file names, an open line on it", func(h *mendHist) string {
			h.typed("a")
			h.opened()
			h.empty(made(6))
			h.oldFile(made(6))
			return refuses
		}, "beside"},
		{"on the save the file names, the log's lines since lost too", func(h *mendHist) string {
			h.typed("a")
			h.opened()
			h.empty(made(6) + "^{tree}")
			h.oldFile(made(6))
			h.logCut(1)
			return refuses
		}, "beside"},
		{"on the save the file names, under a lost save", func(h *mendHist) string {
			h.typed("a")
			h.save(7)
			h.empty("HEAD", made(6)+"^{tree}")
			h.oldFile(made(6))
			return refuses
		}, "beside"},
		{"two saves later than the file's, under a lost one", func(h *mendHist) string {
			h.typed("a")
			h.save(7)
			h.empty("HEAD", made(5)+"^{tree}")
			h.oldFile(made(5))
			return refuses
		}, "beside"},
		{"under two lost saves, the file older", func(h *mendHist) string {
			h.typed("a")
			h.save(7)
			h.save(8)
			h.empty("HEAD", "HEAD~1", made(6)+"^{tree}")
			h.oldFile(made(6))
			return refuses
		}, "beside"},
		{"none, two saves lost, the file older", func(h *mendHist) string {
			h.empty("HEAD", "HEAD~1", "HEAD~2")
			h.oldFile(made(4))
			return made(3)
		}, ""},
		{"later than the broken one of a person that the file names", func(h *mendHist) string {
			one := h.typed("a")
			h.git("rm", "-q", "a")
			two := h.typed("b")
			h.git("rm", "-q", "b")
			h.save(7)
			h.typed("c")
			h.opened()
			h.empty(one+":a", two+":b")
			h.oldFile(one)
			return refuses
		}, "isn't Zonewiki's"},

		// Its time says nothing of when the cut could take what is under it.
		{"fetched, days old, on one that is lost, torn", func(h *mendHist) string {
			other := h.copied(h.t)
			other.now -= 86400
			other.typed("a")
			own := other.typed("b")
			h.git("fetch", "-q", other.r.Dir, "m")
			h.git("merge", "-q", "--ff-only", own)
			h.logCut(1)
			h.empty("HEAD~1")
			h.tear(h.now)
			return refuses
		}, "beside"},

		// What the log says of it.
		{"under a save that the branch had gone back from", func(h *mendHist) string {
			h.typed("a")
			h.save(7)
			h.person("reset", "-q", "--soft", made(6))
			h.typed("b")
			h.empty("HEAD:b")
			return refuses
		}, "isn't Zonewiki's"},
		{"gone back from and merged in later", func(h *mendHist) string {
			side := h.typed("a")
			h.git("reset", "-q", "--hard", made(6))
			h.merge(side)
			h.empty("HEAD^{tree}")
			return refuses
		}, "isn't Zonewiki's"},
		{"gone back from, and gone to again", func(h *mendHist) string {
			broken := h.typed("a")
			h.git("reset", "-q", "--hard", made(6))
			own := h.typed("b")
			h.git("reset", "-q", "--hard", made(6))
			h.git("reset", "-q", "--hard", own)
			h.git("reset", "-q", "--hard", broken)
			h.empty("HEAD:a")
			return refuses
		}, "isn't Zonewiki's"},
		{"gone back from to a save by a rebase, both lost", func(h *mendHist) string {
			own := h.typed("a")
			h.git("update-ref", "-m", "rebase (finish): refs/heads/m onto x", "HEAD", made(6))
			h.empty(own, made(6)+"^{tree}")
			return made(5)
		}, ""},
		{"under an earlier save, dated ahead, gone back from", func(h *mendHist) string {
			h.now += 100
			h.typed("a")
			h.now -= 100
			h.save(7)
			h.person("reset", "-q", "--hard", made(5))
			h.save(8)
			h.empty("HEAD")
			h.tear(h.now)
			return made(5)
		}, ""},
		{"from before on another branch, on a save given up", func(h *mendHist) string {
			h.git("branch", "side", h.aside(-900, "HEAD~1", made(6)))
			h.typed("a")
			h.empty("HEAD:a", made(6)+"^{tree}")
			return refuses
		}, "isn't Zonewiki's"},

		// Taken for the last save's own, whose line isn't closed.
		{"in the last save's minute, on a lost one, a file as a save without a commit noted it", func(h *mendHist) string {
			own := *h.last()
			h.last().Files = maps.Clone(own.Files)
			delete(h.last().Files, "p6.md")
			h.open()
			none := SavedLanding{At: own.At, Head: own.Head, Closed: true, Files: own.Files}
			h.landings = slices.Insert(h.landings, len(h.landings)-1, none)
			h.empty("HEAD~1")
			return refuses
		}, "as the last save"},
		{"in the last save's minute, without a change, the branch elsewhere", func(h *mendHist) string {
			h.opened()
			h.person("commit", "-q", "--allow-empty", "-m", "a note")
			h.git("reset", "-q", "--hard", made(6))
			h.now += 100
			h.typed("a")
			h.empty("HEAD:a")
			return refuses
		}, "isn't Zonewiki's"},
		{"none, the last save undid the lost one before", func(h *mendHist) string { h.undone(); return made(6) }, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := whole.copied(t)
			if back := c.do(h); back != refuses {
				h.back(back)
			} else {
				h.cantTell(c.says)
			}
		})
	}
}

// undone: save 7 lost, and on it an open one that took it back.
func (h *mendHist) undone() {
	h.t.Helper()
	h.save(7)
	h.now++
	h.git("rm", "-q", "p7.md")
	mendIndexWrite(h.t, filepath.Join(h.r.Dir, "same.md"), []byte("run 6\n"))
	h.git("commit", "-q", "-a", "-m", "undo")
	h.wrote(h.now)
	h.landings = append(h.landings, SavedLanding{At: h.now, Head: h.last().Made, Files: map[string]*[2]int64{"p7.md": nil, "same.md": {h.now * 1e9, 6}}})
	h.empty("HEAD~1")
}

// A git that lists no file of either commit doesn't show them to be the same.
func TestMendHistoryTakesNoSilentGitForTheSameFiles(t *testing.T) {
	h := mendHistRepo(t, 0, 1)
	h.undone()
	mendIndexGitScript(t, `case " $* " in *" ls-tree "*) exit 0;; esac`)
	h.cantTell("as the last save")
}

// One found by what is left of the log and the note is found so too where
// the ids are SHA-256.
func TestMendHistoryFindsAPersonsCommitInSHA256(t *testing.T) {
	for _, old := range []bool{true, false} {
		h, says := mendSha256(t), "beside"
		h.typed("a")
		if old {
			h.opened()
			h.empty("HEAD~1^{tree}")
			h.oldFile(h.landings[2].Made)
		} else {
			h.person("reset", "-q", "--soft", h.landings[1].Made)
			h.save(7)
			h.logCut(2)
			h.empty("HEAD")
			says = "the branch's log ends at"
		}
		h.headAt(mendHistStart)
		h.cantTell(says)
	}
}

// A person's whole commit that the branch may have had by a line the cut took,
// but that is too old to say so, holds up nothing and is named: where it is on
// another ref, or the log is whole, it isn't.
func TestMendHistoryNamesAWholeCommitOnNoBranch(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	merged := func(h *mendHist) string {
		side := h.aside(-99, "HEAD", h.aside(-100, "HEAD", "HEAD~3"))
		h.merge(side)
		h.empty("HEAD")
		h.logCut(1)
		h.tear(h.now)
		return side
	}
	for _, c := range []struct {
		name string
		do   func(h *mendHist) (left string)
		to   int
		want string // says this of it; "": nothing
	}{
		{"an old side merged, the merge lost", merged, 6, "may have had them before the cut: "},
		{"what the side stands on", func(h *mendHist) string { return h.git("rev-parse", merged(h)+"^") }, 6, "may have had them before the cut: "},
		{"the side on a branch still", func(h *mendHist) string {
			side := merged(h)
			mendIndexWrite(h.t, h.path("refs/heads/side"), []byte(side+"\n"))
			return side
		}, 6, ""},
		{"the side under a tag", func(h *mendHist) string {
			side := merged(h)
			h.git("tag", "-a", "-m", "t", "t", side)
			return side
		}, 6, ""},
		{"git doesn't list the refs", func(h *mendHist) string {
			side := merged(h)
			mendIndexWrite(h.t, h.path("refs/heads/side"), []byte(side+"\n"))
			mendIndexGitScript(h.t, `case " $* " in *" for-each-ref "*) exit 1;; esac`)
			return side
		}, 6, "may have had them before the cut: "},
		{"a reset to an old one", func(h *mendHist) string {
			old := h.aside(-99, "HEAD", "HEAD~2")
			h.now += 5
			h.person("reset", "-q", "--soft", old)
			h.logCut(1)
			h.tear(h.now)
			return old
		}, 6, "may have had them before the cut: "},
		{"amended, the clock set back, the last save without a commit", func(h *mendHist) string {
			h.now += 100
			h.opened()
			h.now -= 30
			own := h.typed("a", "--amend")
			h.logCut(1)
			h.tear(h.now)
			return own
		}, 6, "may have had them before the cut: "},
		{"the log whole", func(h *mendHist) string {
			old := h.aside(-99, "HEAD", "HEAD~2")
			h.save(7)
			h.empty("HEAD")
			return old
		}, 6, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := whole.copied(t)
			left := c.do(h)
			state, said := h.mend()
			_, id := HeadID(h.path(""))
			_, after, there := strings.Cut(said, cmp.Or(c.want, "no such words"))
			named, _, _ := strings.Cut(after, ";")
			if state != HistoryBack || id != whole.landings[c.to-1].Made || there != (c.want != "") || strings.Contains(said, left) != there || there && !strings.Contains(named, left) {
				t.Errorf("state %d, at %s, want %s named %q: %s", state, id, left, c.want, said)
			}
		})
	}
}
