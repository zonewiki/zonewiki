package gitrepo

import (
	"maps"
	"path/filepath"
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
		{"on a save's lost one", func(h *mendHist) string { h.typed("a"); h.empty("HEAD~1"); return refuses }, "is whole itself"},
		{"on a save's lost one, torn", func(h *mendHist) string { h.typed("a"); h.empty("HEAD~1"); h.tear(h.now); return refuses }, ""},
		{"on a save's lost one, no note", func(h *mendHist) string { h.typed("a"); h.empty("HEAD~1"); h.noNote(); return refuses }, "is whole itself"},
		{"on a save's without its tree", func(h *mendHist) string { h.typed("a"); h.empty("HEAD~1^{tree}"); return refuses }, "is whole itself"},
		{"on a person's lost one", func(h *mendHist) string { h.typed("a"); h.typed("b"); h.empty("HEAD~1"); return refuses }, "is whole itself"},
		{"on a person's without its tree", func(h *mendHist) string {
			h.typed("a")
			h.typed("b")
			h.empty("HEAD~1^{tree}")
			return refuses
		}, "is whole itself"},
		{"on a person's without a text", func(h *mendHist) string {
			h.typed("a")
			h.git("rm", "-q", "--cached", "a")
			h.typed("b")
			h.empty("HEAD~1:a")
			return refuses
		}, "is whole itself"},
		{"under a save's lost one, on a lost one", func(h *mendHist) string {
			h.typed("a")
			h.save(7)
			h.empty("HEAD", "HEAD~2")
			return refuses
		}, "is whole itself"},
		{"a text of it lost, on a save's lost one", func(h *mendHist) string { h.typed("a"); h.empty("HEAD:a", "HEAD~1"); return made(5) }, ""},
		{"its tree lost, on a save's lost one", func(h *mendHist) string { h.typed("a"); h.empty("HEAD^{tree}", "HEAD~1"); return made(5) }, ""},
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
		}, "is whole itself"},

		// The one that an amend, a rebase or a reset left.
		{"amended", func(h *mendHist) string {
			own := h.typed("a")
			h.typed("b", "--amend")
			h.empty("HEAD^{tree}")
			return own
		}, ""},
		{"amended, no note", func(h *mendHist) string {
			own := h.typed("a")
			h.typed("b", "--amend")
			h.empty("HEAD:b")
			h.noNote()
			return own
		}, ""},
		{"a save's amended", func(h *mendHist) string { h.typed("b", "--amend"); h.empty("HEAD^{tree}"); return made(6) }, ""},
		{"amended twice, both without a text", func(h *mendHist) string {
			own := h.typed("a")
			h.typed("b", "--amend")
			h.typed("c", "--amend")
			h.empty("HEAD:b", "HEAD:c")
			return own
		}, ""},
		{"amended, both without a text", func(h *mendHist) string {
			h.typed("a")
			h.typed("b", "--amend")
			h.empty("HEAD:a", "HEAD:b")
			return made(6)
		}, ""},
		{"amended and lost, its amended one without a text", func(h *mendHist) string {
			own := h.typed("a")
			h.typed("b", "--amend")
			h.empty("HEAD:b", own)
			return made(6)
		}, ""},
		{"amended, on a lost one", func(h *mendHist) string {
			h.typed("a")
			h.typed("b", "--amend")
			h.empty("HEAD:b", "HEAD~1")
			return refuses
		}, "is whole itself"},
		{"amended, its line lost", func(h *mendHist) string {
			h.typed("a")
			h.typed("b", "--amend")
			h.empty("HEAD^{tree}")
			h.logCut(1)
			return refuses
		}, "beside"},
		{"amended, its line lost, no note", func(h *mendHist) string {
			h.typed("a")
			h.typed("b", "--amend")
			h.empty("HEAD^{tree}")
			h.logCut(1)
			h.noNote()
			return refuses
		}, "beside"},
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
			mendIndexWrite(h.t, filepath.Join(h.r.Dir, "b"), []byte("b\n"))
			h.git("add", "b")
			h.now++
			h.git("update-ref", "-m", "rebase (finish): refs/heads/m onto x", "HEAD", h.git("commit-tree", h.git("write-tree"), "-p", made(5), "-m", "a"))
			h.empty("HEAD:b")
			return refuses
		}, "beside"},
		{"reset away before a commit", func(h *mendHist) string {
			h.typed("a")
			h.person("reset", "-q", "--soft", made(6))
			h.typed("b")
			h.empty("HEAD:b")
			return made(6)
		}, ""},

		// Merged in.
		{"merged in, the merge without its tree", func(h *mendHist) string {
			h.merge(h.aside(-900, "HEAD", made(2)))
			h.empty("HEAD^{tree}")
			return refuses
		}, "beside"},
		{"merged in, a save on the merge, both without their trees", func(h *mendHist) string {
			h.merge(h.aside(-900, "HEAD", made(2)))
			h.save(7)
			h.empty("HEAD^{tree}", "HEAD~1^{tree}")
			return refuses
		}, "beside"},
		{"merged in without its text, the merge without its tree", func(h *mendHist) string {
			side := h.typed("a")
			h.git("reset", "-q", "--hard", made(6))
			h.merge(side)
			h.empty("HEAD^{tree}", side+":a")
			return made(6)
		}, ""},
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
			return made(6)
		}, ""},
		{"from before on another branch, a commit without its text, no note", func(h *mendHist) string {
			h.git("branch", "side", h.aside(-900, "HEAD~1", made(3)))
			h.typed("a")
			h.empty("HEAD:a")
			h.noNote()
			return made(6)
		}, ""},
		{"from before on another branch at the place, a commit without its text, no note", func(h *mendHist) string {
			h.git("branch", "side", h.aside(0, "HEAD~1", made(6)))
			h.typed("a")
			h.empty("HEAD:a")
			h.noNote()
			return made(6)
		}, ""},
		{"on a broken one, the branch's file old", func(h *mendHist) string {
			own := h.typed("a")
			h.git("rm", "-q", "--cached", "a")
			h.typed("b")
			h.empty(own + ":a")
			mendIndexWrite(h.t, h.ref(), []byte(own+"\n"))
			return refuses
		}, "is newer than what is lost"},
		{"rebased onto a newer one, the one it came from lost", func(h *mendHist) string {
			own := h.typed("a")
			mendIndexWrite(h.t, filepath.Join(h.r.Dir, "b"), []byte("b\n"))
			h.git("add", "b")
			h.now++
			h.git("update-ref", "-m", "rebase (finish): refs/heads/m onto x", "HEAD", h.git("commit-tree", h.git("write-tree"), "-p", made(5), "-m", "a"))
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
		}, "as the last save"},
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
	h.empty("HEAD:a")
	h.remove(h.log())
	h.tear(h.now)
	if _, said := h.mend(); !strings.Contains(said, "broken themselves, and left out: "+own) {
		t.Errorf("it says %q", said)
	}
}
