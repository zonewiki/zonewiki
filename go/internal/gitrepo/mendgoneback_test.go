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
		}, 5, "commits given up: 2: "},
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
