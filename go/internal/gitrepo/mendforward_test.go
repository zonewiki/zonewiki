package gitrepo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// cutBehind: the branch's file as it was when it was last written at at, at id.
func (h *mendHist) cutBehind(id string, at int64) {
	h.t.Helper()
	mendIndexWrite(h.t, h.ref(), []byte(id+"\n"))
	h.wrote(at)
}

// typedBehind: a person's commit a hundred seconds after the last save, of
// which the cut took the branch's file; its id.
func (h *mendHist) typedBehind(more ...string) string {
	h.t.Helper()
	at, was := h.now, h.git("rev-parse", "HEAD")
	h.now += 100
	own := h.typed("a", more...)
	h.cutBehind(was, at)
	return own
}

// A branch's file older than the person's commit its log ends at goes forward
// to it, and the index with it.
func TestMendHistoryGoesForwardToAPersonsCommit(t *testing.T) {
	whole, sha256 := mendHistRepo(t, 0, 1), mendSha256(t)
	for _, c := range []struct {
		name string
		of   *mendHist
		do   func(h *mendHist) (own string)
	}{
		{"on a save's", whole, func(h *mendHist) string { return h.typedBehind() }},
		{"SHA-256", sha256, func(h *mendHist) string { return h.typedBehind() }},
		{"no note", whole, func(h *mendHist) string { h.noNote(); return h.typedBehind() }},
		{"the last save's line open", whole, func(h *mendHist) string { h.open(); return h.typedBehind() }},
		{"amended", whole, func(h *mendHist) string {
			h.now += 5
			h.typed("b")
			return h.typedBehind("--amend")
		}},
		{"the index from before", whole, func(h *mendHist) string {
			index := mendIndexRead(h.t, h.path("index"))
			own := h.typedBehind()
			mendIndexWrite(h.t, h.path("index"), index)
			return own
		}},
		{"the index damaged", whole, func(h *mendHist) string {
			own := h.typedBehind()
			mendIndexWrite(h.t, h.path("index"), mendIndexRead(h.t, h.path("index"))[:90])
			return own
		}},
		{"a torn object no branch needs", whole, func(h *mendHist) string {
			h.empty(h.aside(1, "HEAD~2", "HEAD~3"))
			return h.typedBehind()
		}},
		{"a save on it lost, its log line too", whole, func(h *mendHist) string {
			at, was := h.now, h.git("rev-parse", "HEAD")
			h.now += 100
			own := h.typed("a")
			h.save(7)
			h.emptySince(1)
			h.logCut(1)
			mendIndexWrite(h.t, h.path("logs/HEAD"), mendIndexRead(h.t, h.log()))
			h.cutBehind(was, at)
			return own
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := c.of.copied(t)
			own := c.do(h)
			was := h.git("rev-parse", "HEAD")
			state, done, said := h.r.MendHistory(context.Background(), time.Minute, h.landings)
			if _, id := HeadID(h.path("")); state != HistoryForward || !done || id != own || !strings.Contains(said, "went forward from "+was+" to "+own) {
				t.Errorf("state %d, done %v, at %s, want forward from %s to %s: %s", state, done, id, was, own, said)
			}
			if log := string(mendIndexRead(t, h.log())); strings.Contains(log, wentBack) || !strings.HasSuffix(log, "\n") {
				t.Errorf("the branch's log got a line of its own: %s", log)
			}
			if staged := h.git("diff", "--cached", "--name-only", "HEAD"); staged != "" {
				t.Errorf("the index differs from the commit in %s", staged)
			}
			if state, said := h.mend(); state != HistoryWhole || said != "" {
				t.Errorf("the next run: state %d: %s", state, said)
			}
		})
	}
}

// One stopped on the way forward is finished by the next start.
func TestMendHistoryGoesForwardAfterAStop(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	for _, step := range []string{"graph", "index", "ref"} {
		h := whole.copied(t)
		own := h.typedBehind()
		_, done, said := h.r.mendHistory(context.Background(), time.Minute, h.landings, func(at string) error {
			if at == step {
				return errors.New("the power went")
			}
			return nil
		})
		if done || !strings.Contains(said, own) {
			t.Errorf("stopped at %s: done %v: %s", step, done, said)
		}
		h.mend()
		h.r.MendIndex(context.Background(), time.Minute)
		if _, id := HeadID(h.path("")); id != own || h.git("status", "--porcelain") != "" {
			t.Errorf("stopped at %s: at %s, want %s; status %q", step, id, own, h.git("status", "--porcelain"))
		}
	}
}

// Where a reset, or anything but the cut, may have left the older id in the
// branch's file, the branch stays, and Zonewiki's log names what it hasn't got.
func TestMendHistoryNamesWhatItDoesntGoForwardTo(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	for _, c := range []struct {
		name string
		do   func(h *mendHist) (left []string)
		why  string
	}{
		{"the file written in the commit's second", func(h *mendHist) []string {
			own := h.typedBehind()
			h.wrote(h.now)
			return []string{own}
		}, "isn't known to be older"},
		{"the commit dated later than it was made", func(h *mendHist) []string {
			own := h.typedBehind()
			at := time.Unix(h.now-101, 0)
			if err := os.Chtimes(h.object(own), at, at); err != nil {
				h.t.Fatal(err)
			}
			return []string{own}
		}, "isn't known to be older"},
		{"the branch only in packed-refs", func(h *mendHist) []string {
			own := h.typedBehind()
			h.git("pack-refs", "--all")
			return []string{own}
		}, "isn't known to be older"},
		{"packed", func(h *mendHist) []string {
			own := h.typedBehind()
			h.git("update-ref", "refs/heads/x", own)
			h.pack()
			return []string{own}
		}, "not a loose object"},
		{"reset, ORIG_HEAD left", func(h *mendHist) []string {
			own := h.typedBehind()
			h.put("ORIG_HEAD", own+"\n")
			return []string{own}
		}, "a reset may"},
		{"ORIG_HEAD torn", func(h *mendHist) []string {
			own := h.typedBehind()
			h.put("ORIG_HEAD", "")
			return []string{own}
		}, "a reset may"},
		{"reset, by HEAD's log", func(h *mendHist) []string {
			own := h.typedBehind()
			head := string(mendIndexRead(h.t, h.path("logs/HEAD")))
			h.put("logs/HEAD", head+own+" "+h.landings[5].Made+" a <a@example.org> 1790000200 +0000\treset: moving to HEAD~1\n")
			return []string{own}
		}, "a reset may"},
		{"reset from a commit on it, by HEAD's log", func(h *mendHist) []string {
			at, was := h.now, h.last().Made
			h.now += 100
			own := h.typed("a")
			next := h.typed("b")
			h.git("reset", "-q", "--hard", was)
			h.logCut(2)
			h.put("ORIG_HEAD", next+"\n")
			h.cutBehind(was, at)
			return []string{own}
		}, "a reset may"},
		{"HEAD's log not read", func(h *mendHist) []string {
			own := h.typedBehind()
			h.unread(h.path("logs/HEAD"))
			return []string{own}
		}, "a reset may"},
		{"a save since that found it elsewhere", func(h *mendHist) []string {
			own := h.typedBehind()
			h.landings = append(h.landings, SavedLanding{At: h.now, Head: h.last().Made, Files: map[string]*[2]int64{"z": {1, 1}}})
			return []string{own}
		}, "didn't find the branch there"},
		{"two of them", func(h *mendHist) []string {
			at := h.now
			h.now += 100
			own := []string{h.typed("a"), h.typed("b")}
			h.cutBehind(h.last().Made, at)
			return own
		}, "isn't of a commit made by hand on the branch's"},
		{"a merge", func(h *mendHist) []string {
			at, side := h.now, h.aside(1, "HEAD~2", "HEAD~3")
			h.now += 100
			h.merge(side)
			own := h.git("rev-parse", "HEAD")
			h.cutBehind(h.last().Made, at)
			return []string{own, side}
		}, "isn't of a commit made by hand"},
		{"the log's end torn", func(h *mendHist) []string {
			own := h.typedBehind()
			mendIndexWrite(h.t, h.log(), append(mendIndexRead(h.t, h.log()), make([]byte, 40)...))
			return []string{own}
		}, "its last line isn't whole"},
		{"under a whole save", func(h *mendHist) []string {
			at, was := h.now, h.last().Made
			h.now += 100
			own := h.typed("a")
			h.save(7)
			h.cutBehind(was, at)
			return []string{own}
		}, "is a save's"},
		{"under a lost save", func(h *mendHist) []string {
			at, was := h.now, h.last().Made
			h.now += 100
			own := h.typed("a")
			h.save(7)
			h.remove(h.object("HEAD"))
			h.cutBehind(was, at)
			h.git("read-tree", "HEAD")
			return []string{own}
		}, "its last line isn't whole"},
		{"under a whole save on a lost one", func(h *mendHist) []string {
			at, was := h.now, h.last().Made
			h.now += 100
			own := h.typed("a")
			h.save(7)
			lost := h.object("HEAD")
			h.save(8)
			h.remove(lost)
			h.cutBehind(was, at)
			h.git("read-tree", "HEAD")
			return []string{own}
		}, "is a save's"},
		{"a cherry-pick under way", func(h *mendHist) []string {
			own := h.typedBehind()
			h.put("CHERRY_PICK_HEAD", own+"\n")
			return []string{own}
		}, "CHERRY_PICK_HEAD"},
		{"put elsewhere by checkout -B, its line in HEAD's log alone", func(h *mendHist) []string {
			at, was := h.now, h.last().Made
			h.now += 100
			own := h.typed("a")
			h.git("checkout", "-q", "-B", h.git("symbolic-ref", "--short", "HEAD"), was)
			h.logCut(1)
			h.cutBehind(was, at)
			return []string{own}
		}, "a reset may"},
		{"a git at work", func(h *mendHist) []string {
			own := h.typedBehind()
			h.put("index.lock", "")
			return []string{own}
		}, "index.lock"},
		{"a stopped run's lock on the branch", func(h *mendHist) []string {
			own := h.typedBehind()
			mendIndexWrite(h.t, h.ref()+".lock", nil)
			return []string{own}
		}, ".lock, or"},
		{"git doesn't say what it stands on", func(h *mendHist) []string {
			own := h.typedBehind()
			mendIndexGitScript(h.t, `case " $* " in *" rev-list "*|*" fsck "*" `+own+` "*) exit 1;; esac`)
			return []string{own}
		}, "that can't be told"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := whole.copied(t)
			left := c.do(h)
			was := h.kept()
			state, done, said := h.r.MendHistory(context.Background(), time.Minute, h.landings)
			// Beside a lock the next start looks again: a moment later it is gone.
			if strings.Contains(said, notCommitted) == done {
				t.Errorf("done %v, and it says of what is saved and has no commit: %s", done, said)
			}
			if state != HistoryWhole || done == strings.Contains(c.why, ".lock") || h.kept() != was || !strings.Contains(said, c.why) {
				t.Errorf("state %d, done %v, want it whole and kept as %q: %s", state, done, c.why, said)
			}
			_, ids, _ := strings.Cut(said, "hasn't got: ")
			ids, _, _ = strings.Cut(ids, ";")
			if named := strings.Fields(ids); !slices.Equal(slices.Sorted(slices.Values(named)), slices.Sorted(slices.Values(left))) {
				t.Errorf("it names %v, want %v: %s", named, left, said)
			}
		})
	}
}

// A log not read is said; one that leads to nothing but a save's, or to
// nothing the branch hasn't got, isn't.
func TestMendHistoryAndALogThatEndsElsewhere(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	for name, do := range map[string]func(h *mendHist){
		"an older one of its own": func(h *mendHist) { h.logCut(2) },
		"a save's":                func(h *mendHist) { h.cutBehind(h.landings[4].Made, h.now-1) },
		"no log":                  func(h *mendHist) { h.typedBehind(); h.remove(h.log()); h.remove(h.path("logs/HEAD")) },
	} {
		h := whole.copied(t)
		do(h)
		was := h.kept()
		if state, said := h.mend(); state != HistoryWhole || said != "" || h.kept() != was {
			t.Errorf("%s: state %d: %s", name, state, said)
		}
	}
	h := whole.copied(t)
	h.typedBehind()
	h.unread(h.log())
	if state, said := h.mend(); state != HistoryWhole || !strings.Contains(said, "its log can't be read") {
		t.Errorf("state %d: %s", state, said)
	}
}

// Going forward holds git's own lock on the branch: one that has it may be
// writing a newer commit, which the branch must not lose.
func TestMendHistoryGoesForwardUnderTheBranchsLock(t *testing.T) {
	h := mendHistRepo(t, 0, 1).copied(t)
	own, was, lock := h.typedBehind(), h.git("rev-parse", "HEAD"), h.ref()+".lock"
	state, done, said := h.r.mendHistory(context.Background(), time.Minute, h.landings, func(at string) error {
		if at == "index" {
			mendIndexWrite(t, lock, nil)
		}
		return nil
	})
	if state != HistoryWhole || done || h.git("rev-parse", "HEAD") != was || !strings.Contains(said, own) || !strings.Contains(said, ".lock") {
		t.Errorf("beside a git that writes the branch: state %d, done %v, at %s, want %s: %s", state, done, h.git("rev-parse", "HEAD"), was, said)
	}
	if _, err := os.Lstat(h.path("index")); err != nil {
		t.Errorf("the index isn't back: %v", err)
	}
	h.remove(lock) // that git ended
	if state, said := h.mend(); state != HistoryForward {
		t.Errorf("the next run: state %d: %s", state, said)
	}
	if _, err := os.Lstat(lock); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("its own lock is left: %v", err)
	}
}

// One another git has written meanwhile stays where that put it, and no lock is left.
func TestMendHistoryLeavesABranchWrittenMeanwhile(t *testing.T) {
	h := mendHistRepo(t, 0, 1).copied(t)
	h.typedBehind()
	theirs := h.git("commit-tree", "-p", "HEAD", "-m", "theirs", "HEAD^{tree}")
	_, done, said := h.r.mendHistory(context.Background(), time.Minute, h.landings, func(at string) error {
		if at == "index" {
			h.git("update-ref", h.git("symbolic-ref", "HEAD"), theirs)
		}
		return nil
	})
	if done || h.git("rev-parse", "HEAD") != theirs || !strings.Contains(said, "wrote the branch meanwhile") {
		t.Errorf("done %v, at %s, want %s: %s", done, h.git("rev-parse", "HEAD"), theirs, said)
	}
	if _, err := os.Lstat(h.ref() + ".lock"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("its own lock is left: %v", err)
	}
}

// A line of Zonewiki's log names no more than the newest of many.
func TestMendHistoryNamesTheNewestOfMany(t *testing.T) {
	ids := strings.Fields(strings.Repeat("a ", namedAtMost) + "b c")
	if said, all := newest(ids), newest(ids[:namedAtMost]); !strings.HasSuffix(said, " a and 2 more") || strings.Contains(all, "more") || strings.Count(all, "a") != namedAtMost {
		t.Errorf("%q, and all of fewer %q", said, all)
	}
}

// What only HEAD's log still leads to, the branch's own log damaged or its
// last line lost, is named once, and the branch stays: but for a save's, and
// for what a ref has.
func TestMendHistoryNamesWhatOnlyHeadsLogKnows(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	lineLost := func(h *mendHist) string { own := h.typedBehind(); h.logCut(1); return own }
	underASave := func(h *mendHist) string {
		at, was := h.now, h.last().Made
		h.now += 100
		own := h.typed("a")
		h.save(7)
		h.logCut(2)
		h.cutBehind(was, at)
		return own
	}
	for _, c := range []struct {
		name string
		do   func(h *mendHist) (own string) // "": nothing is named
		says string
	}{
		{"its line lost", lineLost, "brings them in"},
		{"no note", func(h *mendHist) string { h.noNote(); return lineLost(h) }, ""},
		{"no log of the branch's", func(h *mendHist) string { own := h.typedBehind(); h.remove(h.log()); return own }, ""},
		{"its line damaged", func(h *mendHist) string {
			own := h.typedBehind()
			log := mendIndexRead(h.t, h.log())
			clear(log[strings.LastIndex(strings.TrimSpace(string(log)), "\n")+1:])
			mendIndexWrite(h.t, h.log(), log)
			return own
		}, ""},
		{"in the branch's log too", func(h *mendHist) string {
			own := h.typedBehind()
			h.wrote(h.now)
			return own
		}, "isn't known to be older"},
		{"under a whole save", underASave, ""},
		{"under a lost save", func(h *mendHist) string {
			own := underASave(h)
			h.remove(h.object(h.last().Made))
			h.git("read-tree", "HEAD")
			return own
		}, ""},
		{"a repair's own line behind it", func(h *mendHist) string {
			own := lineLost(h)
			head := string(mendIndexRead(h.t, h.path("logs/HEAD")))
			h.put("logs/HEAD", head+own+" "+h.last().Made+" a <a@example.org> 1790000200 +0000\t"+wentBack+"\n")
			return own
		}, ""},
		{"maybe the last save's", func(h *mendHist) string {
			at, was := h.now, h.last().Made
			h.save(7)
			own := h.last().Made
			h.open()
			h.logCut(1)
			h.cutBehind(was, at)
			return own
		}, "one may be the last save's own"},
		{"git doesn't tell what the refs have", func(h *mendHist) string {
			own := lineLost(h)
			mendIndexGitScript(h.t, `case " $* " in *" rev-list "*) exit 1;; esac`)
			return own
		}, "that may be on no branch"},
		{"on another branch", func(h *mendHist) string { h.git("update-ref", "refs/heads/x", lineLost(h)); return "" }, ""},
		{"only the stash has it", func(h *mendHist) string {
			at, was := h.now, h.last().Made
			h.now += 100
			own := h.typed("a")
			h.put("../same.md", "not committed\n")
			h.git("stash", "-q")
			h.logCut(1)
			h.cutBehind(was, at)
			return own
		}, "but maybe the stash"},
		{"a save's", func(h *mendHist) string { h.logCut(1); h.cutBehind(h.landings[4].Made, h.now-1); return "" }, ""},
		{"reset by hand", func(h *mendHist) string {
			h.typed("a")
			h.person("reset", "-q", "--hard", "HEAD~1")
			h.logCut(2)
			return ""
		}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := whole.copied(t)
			own := c.do(h)
			was := h.kept()
			state, done, said := h.r.MendHistory(context.Background(), time.Minute, h.landings)
			if state != HistoryWhole || !done || h.kept() != was || !strings.Contains(said, c.says) {
				t.Errorf("state %d, done %v, want it whole and kept, with %q: %s", state, done, c.says, said)
			}
			_, ids, _ := strings.Cut(said, ": ")
			ids, _, _ = strings.Cut(ids, ";")
			if times := strings.Count(said, " leads to commits "); ids != own || times > 1 || (times == 1) != (own != "") {
				t.Errorf("it names %q, want %q: %s", ids, own, said)
			}
		})
	}
	h := whole.copied(t)
	lineLost(h)
	h.unread(h.path("logs/HEAD"))
	if state, said := h.mend(); state != HistoryWhole || !strings.Contains(said, "HEAD's log can't be read") {
		t.Errorf("state %d: %s", state, said)
	}
}

// A whole history whose logs end where the branch is costs one git, the check.
func TestMendHistoryAsksGitOnceOfAWholeOne(t *testing.T) {
	h := mendHistRepo(t, 0, 1).copied(t)
	h.typed("a")
	asked := filepath.Join(t.TempDir(), "asked")
	mendIndexGitScript(t, `echo "$*" >> '`+asked+`'`)
	if state, said := h.mend(); state != HistoryWhole || said != "" {
		t.Errorf("state %d: %s", state, said)
	}
	if calls := string(mendIndexRead(t, asked)); strings.Count(calls, "\n") != 1 || !strings.Contains(calls, " fsck ") {
		t.Errorf("git was asked: %s", calls)
	}
}

// A commit that stands on what is lost is named, by either log, but no merge of
// it: that would bring the loss into a whole history.
func TestMendHistoryAdvisesNoMergeOfABrokenOne(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	for name, cut := range map[string]int{"the branch's log": 0, "HEAD's log": 2} {
		h := whole.copied(t)
		at, was := h.now, h.last().Made
		h.now += 100
		h.typed("a")
		tree := h.object("HEAD^{tree}")
		own := h.typed("b")
		h.logCut(cut)
		h.cutBehind(was, at)
		h.git("read-tree", was)
		h.remove(tree)
		state, said := h.mend()
		if state != HistoryWhole || !strings.Contains(said, own) || strings.Contains(said, "brings them in") || !strings.Contains(said, "don't merge "+own) {
			t.Errorf("%s: state %d: %s", name, state, said)
		}
	}
}
