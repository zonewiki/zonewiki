package gitrepo

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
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

// Where the branch's log ends at a commit the branch hasn't got, be it by a cut
// or by a reset, the branch, its log and the index stay, and Zonewiki's log
// names the commit and what brings it in.
func TestMendHistoryNamesWhatItDoesntGoForwardTo(t *testing.T) {
	whole, sha256 := mendHistRepo(t, 0, 1), mendSha256(t)
	for _, c := range []struct {
		name string
		do   func(h *mendHist) (left []string)
		help bool // the merge that brings them in is named
	}{
		{"on a save's", func(h *mendHist) []string { return []string{h.typedBehind()} }, true},
		{"SHA-256", func(h *mendHist) []string { return []string{h.typedBehind()} }, true},
		{"no note", func(h *mendHist) []string { h.noNote(); return []string{h.typedBehind()} }, true},
		{"the last save's line open", func(h *mendHist) []string { h.open(); return []string{h.typedBehind()} }, true},
		{"amended", func(h *mendHist) []string {
			h.now += 5
			h.typed("b")
			return []string{h.typedBehind("--amend")}
		}, true},
		{"the index from before", func(h *mendHist) []string {
			index := mendIndexRead(h.t, h.path("index"))
			own := h.typedBehind()
			mendIndexWrite(h.t, h.path("index"), index)
			return []string{own}
		}, true},
		{"the index damaged", func(h *mendHist) []string {
			own := h.typedBehind()
			mendIndexWrite(h.t, h.path("index"), mendIndexRead(h.t, h.path("index"))[:90])
			return []string{own}
		}, true},
		{"a torn object no branch needs", func(h *mendHist) []string {
			h.empty(h.aside(1, "HEAD~2", "HEAD~3"))
			return []string{h.typedBehind()}
		}, true},
		{"a save on it lost, its log line too", func(h *mendHist) []string {
			at, was := h.now, h.git("rev-parse", "HEAD")
			h.now += 100
			own := h.typed("a")
			h.save(7)
			h.emptySince(1)
			h.logCut(1)
			mendIndexWrite(h.t, h.path("logs/HEAD"), mendIndexRead(h.t, h.log()))
			h.cutBehind(was, at)
			h.git("read-tree", "HEAD")
			return []string{own}
		}, true},
		{"the file written in the commit's second", func(h *mendHist) []string {
			own := h.typedBehind()
			h.wrote(h.now)
			return []string{own}
		}, true},
		{"the commit dated later than it was made", func(h *mendHist) []string {
			own := h.typedBehind()
			at := time.Unix(h.now-101, 0)
			if err := os.Chtimes(h.object(own), at, at); err != nil {
				h.t.Fatal(err)
			}
			return []string{own}
		}, true},
		{"the branch only in packed-refs", func(h *mendHist) []string {
			own := h.typedBehind()
			h.git("pack-refs", "--all")
			return []string{own}
		}, true},
		{"packed", func(h *mendHist) []string {
			own := h.typedBehind()
			h.git("update-ref", "refs/heads/x", own)
			h.pack()
			return []string{own}
		}, true},
		{"reset, ORIG_HEAD left", func(h *mendHist) []string {
			own := h.typedBehind()
			h.put("ORIG_HEAD", own+"\n")
			return []string{own}
		}, true},
		{"ORIG_HEAD torn", func(h *mendHist) []string {
			own := h.typedBehind()
			h.put("ORIG_HEAD", "")
			return []string{own}
		}, true},
		{"reset, by HEAD's log", func(h *mendHist) []string {
			own := h.typedBehind()
			head := string(mendIndexRead(h.t, h.path("logs/HEAD")))
			h.put("logs/HEAD", head+own+" "+h.landings[5].Made+" a <a@example.org> 1790000200 +0000\treset: moving to HEAD~1\n")
			return []string{own}
		}, true},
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
		}, true},
		{"HEAD's log not read", func(h *mendHist) []string {
			own := h.typedBehind()
			h.unread(h.path("logs/HEAD"))
			return []string{own}
		}, true},
		{"a save since that found it elsewhere", func(h *mendHist) []string {
			own := h.typedBehind()
			h.landings = append(h.landings, SavedLanding{At: h.now, Head: h.last().Made, Files: map[string]*[2]int64{"z": {1, 1}}})
			return []string{own}
		}, true},
		{"two of them", func(h *mendHist) []string {
			at := h.now
			h.now += 100
			own := []string{h.typed("a"), h.typed("b")}
			h.cutBehind(h.last().Made, at)
			return own
		}, true},
		{"a merge", func(h *mendHist) []string {
			at, side := h.now, h.aside(1, "HEAD~2", "HEAD~3")
			h.now += 100
			h.merge(side)
			own := h.git("rev-parse", "HEAD")
			h.cutBehind(h.last().Made, at)
			return []string{own, side}
		}, true},
		{"the log's end torn", func(h *mendHist) []string {
			own := h.typedBehind()
			mendIndexWrite(h.t, h.log(), append(mendIndexRead(h.t, h.log()), make([]byte, 40)...))
			return []string{own}
		}, true},
		{"under a whole save", func(h *mendHist) []string {
			at, was := h.now, h.last().Made
			h.now += 100
			own := h.typed("a")
			h.save(7)
			h.cutBehind(was, at)
			return []string{own}
		}, true},
		{"under a lost save", func(h *mendHist) []string {
			at, was := h.now, h.last().Made
			h.now += 100
			own := h.typed("a")
			h.save(7)
			h.remove(h.object("HEAD"))
			h.cutBehind(was, at)
			h.git("read-tree", "HEAD")
			return []string{own}
		}, true},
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
		}, false},
		{"a cherry-pick under way", func(h *mendHist) []string {
			own := h.typedBehind()
			h.put("CHERRY_PICK_HEAD", own+"\n")
			return []string{own}
		}, true},
		{"put elsewhere by checkout -B, its line in HEAD's log alone", func(h *mendHist) []string {
			at, was := h.now, h.last().Made
			h.now += 100
			own := h.typed("a")
			h.git("checkout", "-q", "-B", h.git("symbolic-ref", "--short", "HEAD"), was)
			h.logCut(1)
			h.cutBehind(was, at)
			return []string{own}
		}, true},
		{"a git at work", func(h *mendHist) []string {
			own := h.typedBehind()
			h.put("index.lock", "")
			return []string{own}
		}, true},
		{"a stopped run's lock on the branch", func(h *mendHist) []string {
			own := h.typedBehind()
			mendIndexWrite(h.t, h.ref()+".lock", nil)
			return []string{own}
		}, true},
		{"git doesn't say what it stands on", func(h *mendHist) []string {
			own := h.typedBehind()
			mendIndexGitScript(h.t, `case " $* " in *" rev-list "*|*" fsck "*" `+own+` "*) exit 1;; esac`)
			return []string{own}
		}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := whole.copied(t)
			if c.name == "SHA-256" {
				h = sha256.copied(t)
			}
			left := c.do(h)
			was, log := h.kept(), string(mendIndexRead(t, h.log()))
			state, done, said := h.r.MendHistory(context.Background(), time.Minute, h.landings)
			// Beside a lock the next start looks again: a moment later it is gone.
			if locked := strings.Contains(c.name, "a git at work") || strings.Contains(c.name, "lock"); done == locked || strings.Contains(said, notCommitted) != locked {
				t.Errorf("done %v, beside a lock %v: %s", done, locked, said)
			}
			// A torn object no branch needs is set aside, and nothing else changed.
			if state != HistoryWhole && state != HistoryMended || h.kept() != was {
				t.Errorf("state %d, want it whole and kept: %s", state, said)
			}
			if now := string(mendIndexRead(t, h.log())); !strings.HasPrefix(log, now) || !strings.Contains(now, left[0]) {
				t.Errorf("the branch's log doesn't keep the line of %s: %s", left[0], now)
			}
			if merge := regexp.MustCompile("git -C '" + h.r.Dir + "' merge [0-9a-f]+ brings them in"); merge.MatchString(said) != c.help {
				t.Errorf("the merge named %v, want %v: %s", !c.help, c.help, said)
			}
			_, ids, _ := strings.Cut(said, "hasn't got: ")
			ids, _, _ = strings.Cut(ids, ";")
			if named := strings.Fields(ids); !slices.Equal(slices.Sorted(slices.Values(named)), slices.Sorted(slices.Values(left))) {
				t.Errorf("it names %v, want %v: %s", named, left, said)
			}
		})
	}
}

// The commit named stays for the admin, by the line in the branch's log alone:
// a save on the older one and a prune after two weeks don't take it.
func TestMendHistoryNamedCommitOutlivesAPrune(t *testing.T) {
	h := mendHistRepo(t, 0, 1).copied(t)
	own := h.typedBehind()
	h.git("read-tree", "HEAD")
	h.remove(h.path("logs/HEAD"))
	if state, said := h.mend(); state != HistoryWhole || !strings.Contains(said, own) {
		t.Fatalf("state %d: %s", state, said)
	}
	h.now += 100
	h.save(7)
	h.remove(h.path("logs/HEAD"))
	_, res := h.r.PruneUnreachable(context.Background(), time.Minute, time.Now().Add(15*24*time.Hour))
	if res.Code != 0 || h.git("cat-file", "-t", own) != "commit" {
		t.Errorf("the prune %+v", res)
	}
	h.git("merge", "-q", "-m", "brought in", own)
	h.git("fsck", "--no-dangling", "--no-progress")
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
	was := h.kept()
	if state, said := h.mend(); state != HistoryWhole || !strings.Contains(said, "is an older one can't be told, as its log can't be read") || h.kept() != was {
		t.Errorf("state %d: %s", state, said)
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
// last line lost, is named once, and the branch stays: but for a save's, for
// what a ref has, and for what the branch's log shows it was taken back from.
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
		}, "never moves a branch forward"},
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
		{"reset by hand, its line taken out of HEAD's log", func(h *mendHist) string {
			h.typed("a")
			h.person("reset", "-q", "--hard", "HEAD~1")
			h.git("reflog", "delete", "HEAD@{0}")
			return ""
		}, ""},
		{"reset by hand and back to it, that line lost", func(h *mendHist) string {
			at, was := h.now, h.last().Made
			h.now += 100
			own := h.typed("a")
			h.person("reset", "-q", "--hard", was)
			h.person("reset", "-q", "--hard", own)
			h.logCut(1)
			h.cutBehind(was, at)
			return own
		}, "brings them in"},
		{"taken back by a git without words", func(h *mendHist) string {
			was := h.last().Made
			own := h.typed("a")
			h.git("update-ref", "refs/heads/m", was)
			h.wrote(h.now)
			h.git("reflog", "delete", "HEAD@{0}")
			return own
		}, "brings them in"},
		{"taken back by a repair", func(h *mendHist) string {
			was := h.last().Made
			own := h.typed("a")
			h.git("update-ref", "-m", wentBack, "refs/heads/m", was)
			h.wrote(h.now)
			return own
		}, "brings them in"},
		{"reset by hand to elsewhere, and what came after it lost", func(h *mendHist) string {
			at, was := h.now, h.last().Made
			h.now += 100
			own := h.typed("a")
			h.person("reset", "-q", "--hard", "HEAD~2")
			h.git("reflog", "delete", "HEAD@{0}")
			h.cutBehind(was, at)
			return own
		}, "brings them in"},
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
