package gitrepo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// handCut: a person's commits after the last save, and what a cut took.
type handCut struct {
	name string
	do   func(h *mendHist) (back, lost string) // the whole commit the branch goes to, and the lost one
}

// handKilled: a save on the last one that a kill stopped before its commit,
// long before what a person does next.
func (h *mendHist) handKilled() {
	h.opened()
	h.now += 100
}

// handLost: a person's commit of name, its object lost: the commit under it,
// and it.
func (h *mendHist) handLost(name string) (under, lost string) {
	h.t.Helper()
	under = h.git("rev-parse", "HEAD")
	lost = h.typed(name)
	h.empty("HEAD")
	return under, lost
}

// handPicked: a commit older than the last save, picked from another branch, its
// object lost, with git's own words in the branch's log, or with these (git
// commit's after a conflict): the commit under it, and it.
func (h *mendHist) handPicked(words string) (under, lost string) {
	h.t.Helper()
	at := h.now
	h.now -= 99
	h.git("checkout", "-q", "-b", "side", "HEAD~3")
	h.typed("a")
	h.git("checkout", "-q", "m")
	h.now = at + 1
	under = h.git("rev-parse", "HEAD")
	h.git("cherry-pick", "side")
	lost = h.git("rev-parse", "HEAD")
	if words != "" {
		h.logCut(1)
		h.oldFile(under)
		h.git("update-ref", "-m", words, "HEAD", lost)
	}
	h.wrote(h.now)
	h.empty("HEAD")
	return under, lost
}

// handCuts: what the branch's log alone mends, by the design's rows: the file
// names the lost commit (1), is torn (2), and the same behind a person's
// whole one (6); only the file is torn (5).
var handCuts = []handCut{
	{"1", func(h *mendHist) (string, string) { return h.handLost("a") }},
	{"1, the save's line open", func(h *mendHist) (string, string) { h.open(); return h.handLost("a") }},
	{"1, the last save made none", func(h *mendHist) (string, string) {
		h.opened()
		h.last().Closed = true
		h.now++
		return h.handLost("a")
	}},
	{"1, a day later", func(h *mendHist) (string, string) { h.now += 86400; return h.handLost("a") }},
	{"1, HEAD written since", func(h *mendHist) (string, string) {
		back, lost := h.handLost("a")
		h.headAt(h.now)
		return back, lost
	}},
	{"1, reverted", func(h *mendHist) (string, string) {
		back := h.git("rev-parse", "HEAD")
		h.person("revert", "--no-edit", "HEAD")
		lost := h.git("rev-parse", "HEAD")
		h.empty("HEAD")
		return back, lost
	}},
	{"1, picked", func(h *mendHist) (string, string) { return h.handPicked("") }},
	{"1, picked by commit", func(h *mendHist) (string, string) { return h.handPicked("commit (cherry-pick): a") }},
	{"2", func(h *mendHist) (string, string) {
		back, lost := h.handLost("a")
		h.tear(h.now)
		return back, lost
	}},
	{"2, the save's line open", func(h *mendHist) (string, string) {
		h.open()
		back, lost := h.handLost("a")
		h.tear(h.now)
		return back, lost
	}},
	{"2, a minute in an editor", func(h *mendHist) (string, string) {
		back, lost := h.handLost("a")
		h.tear(h.now + landingTakes)
		return back, lost
	}},
	{"2, no note", func(h *mendHist) (string, string) {
		h.noNote()
		back, lost := h.handLost("a")
		h.tear(h.now)
		return back, lost
	}},
	{"2, no note, amended", func(h *mendHist) (string, string) {
		h.noNote()
		own := h.typed("a")
		lost := h.typed("b", "--amend")
		h.empty("HEAD")
		h.tear(h.now)
		return own, lost
	}},
	{"5", func(h *mendHist) (string, string) {
		own := h.typed("a")
		h.tear(h.now)
		return own, ""
	}},
	{"5, two", func(h *mendHist) (string, string) {
		h.typed("a")
		own := h.typed("b")
		h.tear(h.now)
		return own, ""
	}},
	{"5, the save's line open", func(h *mendHist) (string, string) {
		h.open()
		own := h.typed("a")
		h.tear(h.now)
		return own, ""
	}},
	{"5, on a killed save's", func(h *mendHist) (string, string) {
		h.handKilled()
		own := h.typed("a")
		h.tear(h.now)
		return own, ""
	}},
	{"5, no note", func(h *mendHist) (string, string) {
		h.noNote()
		own := h.typed("a")
		h.tear(h.now)
		return own, ""
	}},
	{"6", func(h *mendHist) (string, string) { h.typed("a"); return h.handLost("b") }},
	{"6, torn", func(h *mendHist) (string, string) {
		h.typed("a")
		back, lost := h.handLost("b")
		h.tear(h.now)
		return back, lost
	}},
}

// A person's lost commit is given up and named, and a whole one kept, where
// the branch's log has a whole line that says git commit made it; also by the
// next start where the run was stopped after any step. No file is changed.
func TestMendHistoryGoesBackByAPersonsLine(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	whole.git("commit-graph", "write", "--reachable")
	for _, c := range handCuts {
		for _, stop := range []string{"", "found", "graph", "ref"} {
			t.Run(c.name+", stop "+stop, func(t *testing.T) {
				t.Parallel()
				h := whole.copied(t)
				back, lost := c.do(h)
				was, said := h.handFiles(), ""
				if stop != "" {
					_, _, said = h.r.mendHistory(context.Background(), time.Minute, h.landings, func(step string) error {
						if step == stop {
							return errors.New("the power went")
						}
						return nil
					})
					if !strings.Contains(said, "the power went") {
						t.Fatalf("not stopped: %s", said)
					}
					h.r.MendIndex(context.Background(), time.Minute) // the next start's
				}
				state, said := h.mend()
				if _, id := HeadID(h.path("")); id != back || state == HistoryCantTell || stop != "ref" && state != HistoryBack {
					t.Fatalf("state %d, at %s, want %s: %s", state, id, back, said)
				}
				for _, words := range []string{"; commits given up: 1: " + lost, "; not noted as Zonewiki's: " + lost + ": "} {
					if stop != "ref" && strings.Contains(said, words) != (lost != "") {
						t.Errorf("it says %q; %q in it: %v", said, words, lost == "")
					}
				}
				if state, said := h.mend(); state != HistoryWhole || said != "" {
					t.Errorf("a further run: state %d, %q", state, said)
				}
				if got := h.handFiles(); got != was {
					t.Errorf("the files are %q, not %q", got, was)
				}
				h.git("fsck", "--no-full", "--no-dangling", "--cache", "HEAD")
				h.git("reflog", "expire", "--stale-fix", "--expire=never", "--all")
			})
		}
	}
}

// handFiles: the names and texts of the working tree's files.
func (h *mendHist) handFiles() string {
	h.t.Helper()
	files, err := filepath.Glob(filepath.Join(h.r.Dir, "[^.]*"))
	if err != nil || len(files) == 0 {
		h.t.Fatalf("no files: %v", err)
	}
	var b strings.Builder
	for _, f := range files {
		b.WriteString(filepath.Base(f) + ":" + string(mendIndexRead(h.t, f)))
	}
	return b.String()
}

// Whatever leaves a doubt of how the branch came to the lost commit, or of
// what stands beside it, still leaves the history to the admin.
func TestMendHistoryDoubtsAPersonsLine(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	log := func(h *mendHist, change func(log string) string) {
		h.t.Helper()
		mendIndexWrite(h.t, h.log(), []byte(change(string(mendIndexRead(h.t, h.log())))))
	}
	torn := func(after int64, do func(h *mendHist)) func(h *mendHist) {
		return func(h *mendHist) { do(h); h.tear(h.now + after) }
	}
	lose := func(h *mendHist) { h.handLost("a") }
	for name, do := range map[string]func(h *mendHist){
		// The words.
		"amended":       func(h *mendHist) { h.typed("a", "--amend"); h.empty("HEAD") },
		"amended, torn": torn(0, func(h *mendHist) { h.typed("a", "--amend") }),
		"a merge": func(h *mendHist) {
			h.merge(h.aside(-9, "HEAD", "HEAD~3"))
			h.empty("HEAD")
		},
		"a pull": func(h *mendHist) {
			h.git("update-ref", "-m", "pull: Fast-forward", "HEAD", h.aside(1, "HEAD", "HEAD"))
			h.empty("HEAD")
		},
		"a pull before it": func(h *mendHist) {
			h.git("update-ref", "-m", "pull: Fast-forward", "HEAD", h.aside(1, "HEAD", "HEAD"))
			lose(h)
		},
		"a reset before it": func(h *mendHist) { h.person("reset", "-q", "--soft", "HEAD~2"); lose(h) },
		"a reset, torn":     torn(0, func(h *mendHist) { h.typed("a"); h.person("reset", "-q", "--soft", "HEAD~3") }),

		// The line.
		"no note":                           func(h *mendHist) { lose(h); h.noNote() },
		"no line":                           func(h *mendHist) { lose(h); h.logCut(1) },
		"no note, no line":                  torn(0, func(h *mendHist) { h.typed("a"); h.noNote(); h.logCut(1) }),
		"no note, a log that can't be read": torn(0, func(h *mendHist) { h.typed("a"); h.noNote(); h.unread(h.log()) }),
		"no note, a whole one amended and whole, torn": torn(0, func(h *mendHist) { h.typed("a"); h.typed("b", "--amend"); h.noNote() }),
		"no note, a merge, torn":                       torn(0, func(h *mendHist) { h.merge(h.aside(-9, "HEAD", "HEAD~3")); h.noNote() }),
		"no note, a reset, torn":                       torn(0, func(h *mendHist) { h.person("reset", "-q", "--soft", "HEAD~2"); h.noNote() }),
		"no note, a revert, torn":                      torn(0, func(h *mendHist) { h.person("revert", "--no-edit", "HEAD"); h.noNote() }),
		"no note, a pull, torn": torn(0, func(h *mendHist) {
			h.git("update-ref", "-m", "pull: Fast-forward", "HEAD", h.aside(1, "HEAD", "HEAD"))
			h.noNote()
		}),
		"cut in its words": func(h *mendHist) {
			lose(h)
			log(h, func(log string) string { return log[:len(log)-1] })
		},
		"cut in its words, torn, no note": torn(0, func(h *mendHist) {
			lose(h)
			h.noNote()
			log(h, func(log string) string { return log[:len(log)-1] })
		}),
		"another's zeros behind it": func(h *mendHist) {
			lose(h)
			log(h, func(log string) string { return log + strings.Repeat("\x00", 99) })
		},
		"another's zeros in its words": func(h *mendHist) {
			lose(h)
			log(h, func(log string) string { return log[:len(log)-1] + strings.Repeat("\x00", 99) + "\n" })
		},
		"another without words in its words": func(h *mendHist) {
			_, lost := h.handLost("a")
			log(h, func(log string) string {
				return log[:len(log)-1] + lost + " " + strings.Repeat("a", 40) + " a <a@example.org> 1790000009 +0000\n"
			})
		},
		"behind half a line": func(h *mendHist) {
			lose(h)
			log(h, func(log string) string {
				at := strings.LastIndex(log[:len(log)-1], "\n")
				return log[:at-9] + log[at+1:]
			})
		},
		"the line of the one before it lost": func(h *mendHist) {
			own := h.typed("a")
			h.handLost("b")
			h.withoutLineTo(own)
		},
		"dated before the save":       func(h *mendHist) { h.now -= 100; lose(h) },
		"dated before the save, torn": torn(0, func(h *mendHist) { h.now -= 100; h.typed("a") }),
		"a log that begins after the save": func(h *mendHist) {
			h.typed("b")
			lose(h)
			log(h, func(log string) string { return log[strings.LastIndex(log[:len(log)-1], "\n")+1:] })
		},
		"a line gone among those since the save": func(h *mendHist) {
			h.typed("a")
			h.typed("b")
			h.handLost("c")
			log(h, func(log string) string {
				lines := strings.SplitAfter(log, "\n")
				return strings.Join(append(lines[:len(lines)-3], lines[len(lines)-2]), "")
			})
		},
		"the branch at another lost one": func(h *mendHist) {
			other := h.aside(1, "HEAD", "HEAD~3")
			lose(h)
			h.empty(other)
			h.oldFile(other)
		},
		"behind a part of an id": func(h *mendHist) {
			lose(h)
			log(h, func(log string) string {
				at := strings.LastIndex(log[:len(log)-1], "\n") + 1
				return log[:at] + "abcdef" + log[at:]
			})
		},
		"another behind it": func(h *mendHist) {
			back, lost := h.handLost("a")
			log(h, func(log string) string {
				return log + lost + " " + back + " a <a@example.org> 1790000009 +0000\treset: moving to HEAD~1\n"
			})
		},

		// The torn file's time.
		"torn from before":                 torn(-1, lose),
		"torn over a minute later":         torn(landingTakes+1, lose),
		"whole, torn over a minute later":  torn(landingTakes+1, func(h *mendHist) { h.typed("a") }),
		"no note, torn over a minute late": torn(landingTakes+1, func(h *mendHist) { h.typed("a"); h.noNote() }),

		// What it stands on.
		"on a save's lost one": func(h *mendHist) { h.typed("a"); h.empty("HEAD", "HEAD~1") },
		"on a person's lost one": func(h *mendHist) {
			h.typed("a")
			h.typed("b")
			h.empty("HEAD", "HEAD~1")
		},
		"whole, on a lost one, torn":     torn(0, func(h *mendHist) { h.typed("a"); h.empty("HEAD~1") }),
		"whole, on a person's lost one":  torn(0, func(h *mendHist) { h.typed("a"); h.typed("b"); h.empty("HEAD~1") }),
		"on a killed save's":             func(h *mendHist) { h.handKilled(); lose(h) },
		"without its tree, torn":         torn(0, func(h *mendHist) { h.typed("a"); h.empty("HEAD^{tree}") }),
		"a text of the one under it too": func(h *mendHist) { h.typed("a"); h.empty("HEAD", "HEAD~1:same.md") },

		// Beside it.
		"a whole one on it": func(h *mendHist) { lost := h.typed("a"); h.aside(1, "HEAD", lost); h.empty("HEAD") },
		"an old one on it":  func(h *mendHist) { lost := h.typed("a"); h.aside(-99, "HEAD", lost); h.empty("HEAD") },
		"a whole one on the save's": func(h *mendHist) {
			h.aside(-99, "HEAD", "HEAD")
			lose(h)
		},
		"one since the save elsewhere": func(h *mendHist) {
			h.now += 5
			h.aside(-3, "HEAD", "HEAD~3")
			lose(h)
		},
		"torn, an old one on the whole one, no note": torn(0, func(h *mendHist) {
			own := h.typed("a")
			h.aside(-9999, "HEAD", own)
			h.noNote()
		}),
		"torn, one since elsewhere, no note": torn(0, func(h *mendHist) {
			h.typed("a")
			h.aside(1, "HEAD", "HEAD~3")
			h.noNote()
		}),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := whole.copied(t)
			do(h)
			h.cantTell("saves there may not be committed")
		})
	}
}

// Without a note a commit from long before the line holds up nothing, nor
// does one that the branch had gone back from, which is named.
func TestMendHistoryGoesBackBesideOldOnes(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	h := whole.copied(t)
	h.aside(0, "HEAD", "HEAD~3")
	h.now += 99
	own := h.typed("a")
	h.tear(h.now)
	h.noNote()
	h.back(own)

	h = whole.copied(t)
	left := h.typed("a")
	h.person("reset", "-q", "--soft", "HEAD~1")
	back, _ := h.handLost("b")
	if _, said := h.mend(); !strings.Contains(said, "goes back from them: "+left) {
		t.Errorf("it says %q", said)
	}
	if _, id := HeadID(h.path("")); id != back {
		t.Errorf("at %s, not %s", id, back)
	}
}

// Of a SHA-256 id the log's line is read whole.
func TestMendHistoryGoesBackByAPersonsLineSHA256(t *testing.T) {
	whole := mendSha256(t)
	for _, c := range handCuts {
		t.Run(c.name, func(t *testing.T) {
			h := whole.copied(t)
			back, _ := c.do(h)
			h.back(back)
		})
	}
}

// A landing that made no commit in the second in which the save before it
// made one: the branch's file, torn, is that save's.
func TestMendHistoryTornInTheSecondOfTwoLandings(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	none := func(after int64) *mendHist {
		h := whole.copied(t)
		h.landings = append(h.landings, SavedLanding{At: h.now + after, Head: h.last().Made, Closed: true})
		h.tear(h.now + after)
		return h
	}
	h := none(0)
	h.back(whole.landings[5].Made)
	none(1).cantTell("made no commit")
	h = none(0)
	h.wrote(h.now + 1)
	h.cantTell("made no commit")
	h = none(0)
	h.landings[5].Made = h.landings[4].Made // another landing's of that second
	h.cantTell("made no commit")
	if _, err := os.Stat(h.path("zonewiki-torn")); err == nil {
		t.Error("something was set aside")
	}
}
