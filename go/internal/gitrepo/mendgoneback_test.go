package gitrepo

import (
	"strings"
	"testing"
)

// again: the branch, rebased onto x (moved), rebased once more, onto a
// commit of a file e on rev.
func (h *mendHist) again(rev string) {
	h.t.Helper()
	h.git("checkout", "-q", "-b", "y", rev)
	h.typed("e")
	h.git("checkout", "-q", "m")
	h.now += 5
	h.git("rebase", "-q", "y")
	h.wrote(h.now)
}

// A person's whole commit is found through a broken one that was made of it,
// and one made in an open save's minute that has none of that save's files
// isn't taken for the save's.
func TestMendHistoryKeepsAPersonsCommitBehindABrokenOne(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	made := func(at int) string { return whole.landings[at-1].Made }
	for _, c := range []struct {
		name string
		do   func(h *mendHist)
		says string
	}{
		{"rebased twice, both broken", func(h *mendHist) {
			h.typed("a")
			h.moved(made(6))
			one := h.git("rev-parse", "HEAD")
			h.now += 5
			h.again("x")
			h.empty("HEAD^{tree}", one+"^{tree}")
		}, "stood on the branch"},
		{"amended and rebased, both broken", func(h *mendHist) {
			h.typed("a")
			one := h.typed("b", "--amend")
			h.now += 5
			h.moved(made(5))
			h.empty("HEAD^{tree}", one+"^{tree}")
		}, "stood on the branch"},
		{"rebased, one on it broken and gone back from", func(h *mendHist) {
			h.typed("a")
			h.now += 5
			h.moved(made(5))
			one := h.git("rev-parse", "HEAD")
			two := h.typed("d")
			h.person("reset", "-q", "--hard", one)
			h.empty(one+"^{tree}", two+"^{tree}")
		}, "stood on the branch"},
		{"rebased, then amended, the rebased one lost", func(h *mendHist) {
			h.typed("a")
			h.moved(made(5))
			one := h.git("rev-parse", "HEAD")
			h.now += 5
			h.typed("b", "--amend")
			h.empty("HEAD^{tree}", one)
		}, "stood on the branch"},
		{"rebased, then amended twice, both before lost", func(h *mendHist) {
			h.typed("a")
			h.moved(made(5))
			one := h.git("rev-parse", "HEAD")
			h.now += 5
			two := h.typed("b", "--amend")
			h.typed("d", "--amend")
			h.empty("HEAD^{tree}", one, two)
		}, "stood on the branch"},
		{"rebased, gone back from and merged again", func(h *mendHist) {
			h.typed("a")
			h.moved(made(5))
			one := h.git("rev-parse", "HEAD")
			h.person("reset", "-q", "--hard", made(5))
			h.person("merge", "-q", "--ff-only", one)
			h.empty("HEAD^{tree}")
		}, "stood on the branch"},
		{"rebased twice, the first one's line of the log lost", func(h *mendHist) {
			h.typed("a")
			h.now += 5
			h.git("rebase", "-q", "--onto", made(5), made(6))
			one := h.git("rev-parse", "HEAD")
			h.git("rebase", "-q", "--onto", made(4), made(5))
			h.wrote(h.now)
			h.withoutLineTo(one)
			h.empty("HEAD^{tree}", one+"^{tree}")
		}, "has no line"},
		{"of an old date, rebased, both lines of the log lost", func(h *mendHist) {
			h.now -= 1e6
			h.typed("a")
			h.now += 1e6
			h.git("rebase", "-q", "--onto", made(5), made(6))
			h.wrote(h.now)
			h.logCut(2)
			h.empty("HEAD^{tree}")
		}, "stood on the branch"},
		{"a lost save reverted in an open save's minute", func(h *mendHist) {
			h.save(7)
			h.opened()
			h.now++
			h.git("revert", "--no-edit", "HEAD")
			h.wrote(h.now)
			h.empty(h.landings[6].Made)
		}, "as the last save"},
		{"without a change in an open save's minute, on a lost save", func(h *mendHist) {
			h.opened()
			h.person("commit", "-q", "--allow-empty", "-m", "a note")
			h.empty(made(6))
		}, "as the last save"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := whole.copied(t)
			c.do(h)
			h.cantTell(c.says)
		})
	}
}

// withoutLineTo: the lines of the branch's log to id zeroed.
func (h *mendHist) withoutLineTo(id string) {
	h.t.Helper()
	var log strings.Builder
	for line := range strings.Lines(string(mendIndexRead(h.t, h.log()))) {
		if strings.Contains(line, " "+id+" ") {
			line = strings.Repeat("\x00", len(line))
		}
		log.WriteString(line)
	}
	mendIndexWrite(h.t, h.log(), []byte(log.String()))
}

// Asking where a broken commit came from ends, and holds up nothing where all
// that it was made of is broken or a save's.
func TestMendHistoryGoesBackPastBrokenOnesOfOnes(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	made := func(at int) string { return whole.landings[at-1].Made }
	for _, c := range []struct {
		name string
		do   func(h *mendHist)
		to   int
	}{
		{"made on a lost save, then rebased", func(h *mendHist) {
			one := h.typed("a")
			h.git("rebase", "-q", "--onto", made(5), made(6))
			h.wrote(h.now)
			h.empty("HEAD^{tree}", one+"^{tree}", made(6))
		}, 5},
		{"amended, the log leading round", func(h *mendHist) {
			one := h.typed("a")
			two := h.typed("b", "--amend")
			h.git("update-ref", "-m", "commit (amend): a", "HEAD", one)
			three := h.typed("d", "--amend")
			h.wrote(h.now)
			h.empty(one, two, three+"^{tree}")
		}, 6},
		{"none known, the note's only line open, one gone back from long before", func(h *mendHist) {
			h.typed("a")
			h.now += 3600
			h.person("reset", "-q", "--hard", made(5))
			h.landings = nil
			h.opened()
			h.tear(h.now + 1)
		}, 5},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := whole.copied(t)
			c.do(h)
			state, said := h.mend()
			if _, id := HeadID(h.path("")); state != HistoryBack || id != made(c.to) {
				t.Errorf("state %d, at %s, want back at %s: %s", state, id, made(c.to), said)
			}
		})
	}
}

// What is left out though it holds up nothing is named: a commit the branch
// had gone back from before the one given up, however old, and the one passed
// over where the way back began elsewhere.
func TestMendHistoryNamesWhatTheBranchHadLeft(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	made := func(at int) string { return whole.landings[at-1].Made }
	for _, c := range []struct {
		name string
		do   func(h *mendHist) (left string)
		to   int
		says string // before its id
	}{
		{"squashed", func(h *mendHist) string {
			own := h.typed("a")
			h.now += 3600
			h.person("reset", "-q", "--soft", made(5))
			h.typed("b")
			h.empty("HEAD:b")
			return own
		}, 5, "goes back from them: "},
		{"gone back from in two steps", func(h *mendHist) string {
			own := h.typed("a")
			h.now += 3600
			h.person("reset", "-q", "--soft", made(4))
			h.person("reset", "-q", "--soft", made(6))
			h.typed("b")
			h.empty("HEAD:b")
			return own
		}, 6, "goes back from them: "},
		{"passed over, the branch at a broken one elsewhere, no log", func(h *mendHist) string {
			h.save(7)
			h.open()
			own := h.git("rev-parse", "HEAD")
			h.person("reset", "-q", "--soft", made(5))
			h.typed("b")
			h.remove(h.log())
			h.empty("HEAD:b")
			return own
		}, 5, "commits given up: 3: "},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := whole.copied(t)
			left := c.do(h)
			state, said := h.mend()
			_, id := HeadID(h.path(""))
			_, after, _ := strings.Cut(said, c.says)
			if named, _, _ := strings.Cut(after, ";"); state != HistoryBack || id != made(c.to) || !strings.Contains(named, left) {
				t.Errorf("state %d, at %s, want back at %s with %s named: %s", state, id, made(c.to), left, said)
			}
		})
	}
	h := whole.copied(t) // one gone back from before a commit that is kept isn't
	own := h.typed("a")
	h.person("reset", "-q", "--hard", made(5))
	h.save(7)
	h.save(8)
	h.empty("HEAD")
	if _, said := h.mend(); strings.Contains(said, own) {
		t.Errorf("it says %q", said)
	}
}

// A whole save given up with the last one is named, also where another branch
// has it too.
func TestMendHistoryNamesAGivenUpSaveOnAnotherBranchToo(t *testing.T) {
	h := mendHistRepo(t, 0, 1)
	h.save(7)
	first := h.last().Made
	h.save(8)
	between := h.last().Made
	h.save(9)
	h.git("branch", "x")
	h.empty(first)
	h.oldFile(first)
	up := strings.Join([]string{"; commits given up: 3:", h.last().Made, first, between}, " ") + ";"
	if state, said := h.mend(); state != HistoryBack || !strings.Contains(said, up) {
		t.Errorf("state %d, want back with %q: %s", state, up, said)
	}
}

// A save on another branch, which has it still, isn't named as given up.
func TestMendHistoryNamesNoSaveOfAnotherBranch(t *testing.T) {
	h := mendHistRepo(t, 0, 1)
	back := h.typed("a")
	h.git("checkout", "-q", "-b", "x")
	h.save(7)
	h.git("checkout", "-q", "m")
	h.now += 5
	lost := h.typed("b")
	h.empty("HEAD:b")
	state, said := h.mend()
	if _, id := HeadID(h.path("")); state != HistoryBack || id != back {
		t.Errorf("state %d, at %s, want back at %s: %s", state, id, back, said)
	}
	h.handSays(said, "; commits given up: 1: "+lost+";", true)
}

// Nor is another branch's old commit named as on none, where git can't read the
// lost one that the branch names.
func TestMendHistoryNamesNoCommitOfAnotherBranch(t *testing.T) {
	h := mendHistRepo(t, 0, 1)
	h.git("branch", "x", h.aside(-3000, "HEAD", "HEAD~3"))
	h.save(7)
	first := h.last().Made
	h.save(8)
	h.empty(first)
	h.oldFile(first)
	h.logCut(2)
	if state, said := h.mend(); state != HistoryBack || strings.Contains(said, "on no branch") {
		t.Errorf("state %d, want back, naming no commit on none: %s", state, said)
	}
}
