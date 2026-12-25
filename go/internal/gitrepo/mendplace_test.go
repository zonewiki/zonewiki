package gitrepo

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// lineCut: the last line of the branch's log cut to its first n bytes, or by
// -n at its end.
func (h *mendHist) lineCut(n int) {
	h.t.Helper()
	before, line := h.logLast()
	if n < 0 {
		n += len(line) + 1
	}
	mendIndexWrite(h.t, h.log(), []byte(before+line[:n]))
}

// headLogCut: HEAD's log without its last n lines.
func (h *mendHist) headLogCut(n int) {
	h.t.Helper()
	lines := strings.SplitAfter(string(mendIndexRead(h.t, h.path("logs/HEAD"))), "\n")
	mendIndexWrite(h.t, h.path("logs/HEAD"), []byte(strings.Join(lines[:len(lines)-1-n], "")))
}

// lateOnSave: a commit's line in the log lost, and the branch's file torn, written
// over a minute after the last save.
func lateOnSave(h *mendHist) {
	h.logCut(1)
	h.tear(h.now + landingTakes + 1)
}

// madeWritable: the object file f, so that it can be written.
func (h *mendHist) madeWritable(f string) string {
	h.t.Helper()
	h.setMode(f, 0o644)
	return f
}

// placeUnder: a person's commit and a save on it, both lost: the commit under
// them, and them.
func (h *mendHist) placeUnder(more ...string) (back, lost string) {
	h.t.Helper()
	back = h.git("rev-parse", "HEAD")
	own := h.typed("a", more...)
	h.save(7)
	lost = h.last().Made + " " + own
	h.empty("HEAD", own)
	return back, lost
}

// placeTwo: two commits of a person's in a row, both lost.
func (h *mendHist) placeTwo() (back, lost string) {
	h.t.Helper()
	back = h.git("rev-parse", "HEAD")
	first := h.typed("a")
	lost = h.typed("b") + " " + first
	h.empty("HEAD", first)
	return back, lost
}

// placeOlder: a save, the commits of a person's that do makes and two saves on
// them, all lost, and the branch's file still at the first of these: the commit
// under them, and them as they are named.
func (h *mendHist) placeOlder(do func()) (back, lost string) {
	h.t.Helper()
	back = h.git("rev-parse", "HEAD")
	h.save(7)
	first := h.last().Made
	do()
	own := strings.Fields(h.git("rev-list", first+"..HEAD"))
	h.save(8)
	second := h.last().Made
	h.save(9)
	lost = strings.Join(append([]string{h.last().Made, first, second}, own...), " ")
	h.empty(append([]string{"HEAD", "HEAD~1", first}, own...)...)
	h.oldFile(first)
	return back, lost
}

// placeOlderNoLine: placeOlder with one commit of a person's, whose line the
// branch's log hasn't got.
func (h *mendHist) placeOlderNoLine() (back, lost string) {
	h.t.Helper()
	back, lost = h.placeOlder(func() { h.typed("a") })
	h.withoutLineTo(strings.Fields(lost)[3])
	return back, lost
}

// placeOlderCut: placeOlder with one commit of a person's, the branch's log
// without its last n lines.
func (h *mendHist) placeOlderCut(n int) (back, lost string) {
	h.t.Helper()
	back, lost = h.placeOlder(func() { h.typed("a") })
	h.logCut(n)
	return back, lost
}

// placeAtOwn: placeUnder, but the branch's file still at the person's commit, and
// the log without its last n lines; whole: the save's own object is there.
func (h *mendHist) placeAtOwn(n int, whole bool) (back, lost string) {
	h.t.Helper()
	back = h.git("rev-parse", "HEAD")
	own := h.typed("a")
	h.save(7)
	lost = h.last().Made + " " + own
	if h.empty(own); !whole {
		h.empty("HEAD")
	}
	h.logCut(n)
	h.oldFile(own)
	return back, lost
}

// placeThen: a cut, and then do.
func placeThen(name string, cut func(h *mendHist) (string, string), do func(h *mendHist)) handCut {
	return handCut{name, func(h *mendHist) (string, string) {
		back, lost := cut(h)
		do(h)
		return back, lost
	}}
}

// placeCuts: by the design's rows: a commit whose line in the log is lost (3),
// a torn file without a note, later than the log (4), lost ones under a
// save's lost one with their lines (7) or without (8), the branch's file still
// at the person's, a lost one on what a
// save made whose line is open (9), two of a killed save (10), an amend (11),
// a last line cut behind its ids (13) or in them (14); and two in a row.
var placeCuts = func() []handCut {
	lose := func(h *mendHist) (string, string) { return h.handLost("a") }
	under := func(h *mendHist) (string, string) { return h.placeUnder() }
	two := func(h *mendHist) (string, string) { return h.placeTwo() }
	whole := func(h *mendHist) (string, string) { return h.typed("a"), "" }
	saved := func(h *mendHist) (string, string) { h.now++; return h.git("rev-parse", "HEAD"), "" }
	onOpen := func(h *mendHist) (string, string) { h.save(7); h.open(); return h.handLost("a") }
	late := func(h *mendHist) { h.noNote(); h.tear(h.now + landingTakes + 1) }
	torn := func(h *mendHist) { h.tear(h.now) }
	id := func(h *mendHist) int { return len(h.landings[0].Made) }
	// cut in a line whose commit HEAD's log names, or nothing but what is left of it
	inLine := func(h *mendHist) (string, string) { back, lost := h.handLost("a"); h.tear(h.now); return back, lost }
	unnamed := func(h *mendHist) (string, string) { back, _ := inLine(h); return back, "" }
	return []handCut{
		placeThen("a line, no note", lose, (*mendHist).noNote),
		placeThen("3", lose, func(h *mendHist) { h.logCut(1) }),
		placeThen("3, no note", lose, func(h *mendHist) { h.logCut(1); h.noNote() }),
		placeThen("3, a day later", func(h *mendHist) (string, string) { h.now += 86400; return h.handLost("a") }, func(h *mendHist) { h.logCut(1) }),
		placeThen("3, on a person's", func(h *mendHist) (string, string) { h.typed("b"); return h.handLost("a") }, func(h *mendHist) { h.logCut(1) }),
		placeThen("3, zeros in its place", lose, func(h *mendHist) {
			h.logCut(1)
			mendIndexWrite(h.t, h.log(), append(mendIndexRead(h.t, h.log()), make([]byte, 99)...))
		}),
		placeThen("3, the save's line lost too", lose, func(h *mendHist) { h.logCut(2) }),
		placeThen("3, a broken one beside", func(h *mendHist) (string, string) {
			mendIndexWrite(h.t, h.r.Dir+"/n", []byte("n\n"))
			h.git("add", "n")
			tree := h.git("write-tree")
			h.git("commit-tree", tree, "-p", "HEAD~2", "-m", "aside")
			h.git("reset", "-q")
			h.remove(h.r.Dir + "/n")
			back, lost := h.handLost("a")
			mendIndexWrite(h.t, h.madeWritable(h.object(tree)), nil)
			return back, lost
		}, func(h *mendHist) { h.logCut(1) }),
		placeThen("4", saved, late),
		placeThen("4, a person's", whole, late),
		placeThen("4, with a note", lose, lateOnSave),
		placeThen("4, with a note, a day later", func(h *mendHist) (string, string) { h.now += 86400; return h.handLost("a") }, lateOnSave),
		placeThen("4, with a note, two", two, func(h *mendHist) { h.logCut(1); lateOnSave(h) }),
		placeThen("4, with a note, amended", func(h *mendHist) (string, string) {
			back := h.git("rev-parse", "HEAD")
			lost := h.typed("a", "--amend")
			h.empty("HEAD")
			return back, lost
		}, lateOnSave),
		placeThen("4, with a note, HEAD's log lost its line too", unnamed, func(h *mendHist) { h.headLogCut(1); lateOnSave(h) }),
		placeThen("4, with a note, the save's lost too", func(h *mendHist) (string, string) {
			back, save := h.git("rev-parse", "HEAD~1"), h.git("rev-parse", "HEAD")
			_, lost := h.handLost("a")
			h.empty(save)
			return back, lost + " " + save
		}, lateOnSave),
		{"7", under},
		placeThen("7, torn", under, torn),
		placeThen("7, the save's line open", under, (*mendHist).open),
		placeThen("7, the save's line in the log lost", under, func(h *mendHist) { h.logCut(1) }),
		{"7, two saves", func(h *mendHist) (string, string) {
			back := h.git("rev-parse", "HEAD")
			own := h.typed("a")
			h.save(7)
			first := h.last().Made
			h.save(8)
			h.empty("HEAD", first, own)
			return back, h.last().Made + " " + first + " " + own
		}},
		{"7, amended", func(h *mendHist) (string, string) { return h.placeUnder("--amend") }},
		{"8", func(h *mendHist) (string, string) {
			back, lost := h.placeUnder()
			h.withoutLineTo(strings.Fields(lost)[1])
			return back, lost
		}},
		placeThen("8, both lines lost", under, func(h *mendHist) { h.logCut(2) }),
		placeThen("8, both lines lost, torn", under, func(h *mendHist) { h.logCut(2); h.tear(h.now) }),
		placeThen("9", onOpen, func(h *mendHist) { h.logCut(1) }),
		{"9, on a person's", func(h *mendHist) (string, string) {
			h.handKilled()
			h.typed("a")
			back, lost := h.handLost("b")
			h.logCut(1)
			return back, lost
		}},
		{"10", func(h *mendHist) (string, string) {
			back := h.git("rev-parse", "HEAD")
			h.save(7)
			first := h.last().Made
			h.open()
			h.save(8)
			h.empty("HEAD", first)
			return back, h.last().Made + " " + first
		}},
		{"11", func(h *mendHist) (string, string) {
			back := h.git("rev-parse", "HEAD")
			lost := h.typed("a", "--amend")
			h.empty("HEAD")
			return back, lost
		}},
		{"11, a person's, torn", func(h *mendHist) (string, string) {
			back := h.typed("a")
			lost := h.typed("b", "--amend")
			h.empty("HEAD")
			h.tear(h.now)
			return back, lost
		}},
		{"an older file, at the person's", func(h *mendHist) (string, string) { return h.placeAtOwn(2, false) }},
		{"an older file, at the person's, the save's whole", func(h *mendHist) (string, string) { return h.placeAtOwn(2, true) }},
		{"an older file, at the person's, its line there", func(h *mendHist) (string, string) { return h.placeAtOwn(1, false) }},
		{"an older file, at the person's, two whole saves on it", func(h *mendHist) (string, string) {
			back := h.git("rev-parse", "HEAD")
			own := h.typed("a")
			h.save(7)
			first := h.last().Made
			h.save(8)
			h.empty(own)
			h.logCut(3)
			h.oldFile(own)
			return back, h.last().Made + " " + own + " " + first
		}},
		{"a person's, a killed save on it", func(h *mendHist) (string, string) {
			back := h.git("rev-parse", "HEAD")
			lost := h.typed("a")
			h.opened()
			h.empty("HEAD")
			return back, lost
		}},
		{"an older file", func(h *mendHist) (string, string) { return h.placeOlder(func() { h.typed("a") }) }},
		{"an older file, two", func(h *mendHist) (string, string) { return h.placeOlder(func() { h.typed("a"); h.typed("b") }) }},
		{"an older file, no line", func(h *mendHist) (string, string) { return h.placeOlderNoLine() }},
		{"an older file, the log's end lost", func(h *mendHist) (string, string) { return h.placeOlderCut(3) }},
		{"an older file, the log's end lost before it", func(h *mendHist) (string, string) { return h.placeOlderCut(4) }},
		{"an older file, the person's line cut behind its ids", func(h *mendHist) (string, string) {
			back, lost := h.placeOlderCut(2)
			h.lineCut(90)
			return back, lost
		}},
		placeThen("13, but for the line's end", lose, func(h *mendHist) { h.lineCut(-1) }),
		placeThen("13, torn, no note", lose, func(h *mendHist) { h.lineCut(-1); h.noNote(); h.tear(h.now) }),
		placeThen("13, in its words", lose, func(h *mendHist) { h.lineCut(-6) }),
		placeThen("13, behind its ids, torn", lose, func(h *mendHist) { h.lineCut(2*id(h) + 1); h.tear(h.now) }),
		placeThen("14", lose, func(h *mendHist) { h.lineCut(id(h) + 9) }),
		placeThen("14, torn", inLine, func(h *mendHist) { h.lineCut(id(h) + 9) }),
		placeThen("14, nothing left of the id, torn", inLine, func(h *mendHist) { h.lineCut(id(h) + 1) }),
		placeThen("14, in the first id, torn", unnamed, func(h *mendHist) { h.lineCut(9); h.headLogCut(1) }),
		placeThen("14, torn, no note", func(h *mendHist) (string, string) { back, lost := inLine(h); h.noNote(); return back, lost },
			func(h *mendHist) { h.lineCut(49) }),
		{"two in a row", two},
		placeThen("two in a row, torn", two, torn),
		placeThen("two in a row, no note", two, (*mendHist).noNote),
		{"on a save's lost one", func(h *mendHist) (string, string) {
			back, save := h.git("rev-parse", "HEAD~1"), h.git("rev-parse", "HEAD")
			_, lost := h.handLost("a")
			h.empty(save)
			return back, lost + " " + save
		}},
		{"a text of the one under it too", func(h *mendHist) (string, string) {
			back, save := h.git("rev-parse", "HEAD~1"), h.git("rev-parse", "HEAD")
			lost := h.typed("a")
			h.empty("HEAD", "HEAD~1:same.md")
			return back, lost + " " + save
		}},
	}
}()

// A lost commit goes back also where the note and the log say less: no line, or
// a cut one, but nothing whole beside; stopped after any step too.
func TestMendHistoryGoesBackToTheLastKnownPlace(t *testing.T) { handMendAll(t, placeCuts) }

// Zonewiki's log says that more may be lost where the branch's file is torn or
// a line is missing, and doesn't where a whole line shows all.
func TestMendHistorySaysWhereMoreMayBeLost(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	want := map[string]bool{"1": false, "1, an older file": true, "2": true, "5": true, "6": false, "6, torn": true, "3": true, "4": true, "4, with a note": true, "7": false, "8": true,
		"9": true, "10": false, "11": false, "14, torn": true, "two in a row": false}
	for _, c := range slices.Concat(handCuts, placeCuts) {
		if unknown, asked := want[c.name]; asked {
			delete(want, c.name)
			t.Run(c.name, func(t *testing.T) {
				h := whole.copied(t)
				c.do(h)
				_, said := h.mend()
				h.handSays(said, "what else was lost there isn't known", unknown)
			})
		}
	}
	if len(want) > 0 {
		t.Errorf("no such cases: %v", want)
	}
}

// So it does where the last save's note alone shows the way: a person's commit
// after it may be lost with its line in the log.
func TestMendHistorySaysMoreMayBeLostByTheNote(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	for name, cut := range map[string]func(h *mendHist){
		"torn":               func(h *mendHist) { h.tear(h.now) },
		"torn, open":         func(h *mendHist) { h.open(); h.tear(h.now) },
		"two on an open one": func(h *mendHist) { h.open(); h.logCut(1) },
	} {
		t.Run(name, func(t *testing.T) {
			h := whole.copied(t)
			h.save(7)
			back := h.last().Made
			first := h.typed("a")
			h.typed("b")
			h.empty("HEAD", first)
			h.logCut(2)
			if name != "torn" {
				back = h.last().Head
				h.empty(h.last().Made)
			}
			cut(h)
			_, said := h.mend()
			if _, id := HeadID(h.path("")); id != back {
				t.Errorf("at %s, not %s: %s", id, back, said)
			}
			h.handSays(said, "what else was lost there isn't known", true)
		})
	}
}

// A person's commit that lacks a text, or its tree, is named where its line in
// the log and the branch's file are lost.
func TestMendHistoryNamesABrokenCommitWithoutItsLine(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	for _, what := range []string{":a", "^{tree}"} {
		h := whole.copied(t)
		back := h.git("rev-parse", "HEAD")
		own := h.typed("a")
		h.empty(own + what)
		lateOnSave(h)
		_, said := h.mend()
		if _, id := HeadID(h.path("")); id != back {
			t.Errorf("without %s: at %s, not %s: %s", what, id, back, said)
		}
		h.handSays(said, "broken themselves, and left out: "+own, true)
	}
}

// One that the branch had left long before, as its log says, is named where the
// line of the lost commit is lost; it holds up nothing.
func TestMendHistoryNamesOneLeftLongBeforeALostLine(t *testing.T) {
	h := mendHistRepo(t, 0, 1)
	left := h.typed("a")
	h.person("reset", "-q", "--soft", "HEAD~1")
	h.now += lostSpan
	h.save(7)
	h.typed("c")
	back, _ := h.handLost("b")
	h.logCut(1)
	_, said := h.mend()
	if _, id := HeadID(h.path("")); id != back {
		t.Errorf("at %s, not %s: %s", id, back, said)
	}
	h.handSays(said, "goes back from them, but may have lost its end: "+left, true)
}

// A branch that can't be written leaves the space as it was, its index too, and
// the next start goes back; an index another git wrote meanwhile stays.
func TestMendHistoryPutsTheIndexBack(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	path := os.Getenv("PATH")
	for _, torn := range []bool{false, true} {
		h := whole.copied(t)
		back, _ := h.handLost("a")
		mendIndexGitScript(t, `case " $* " in *" update-ref "*) echo no >&2; exit 1;; esac`)
		heads := h.path("refs/heads")
		if torn {
			h.tear(h.now)
			h.setMode(heads, 0o500)
			t.Cleanup(func() { _ = os.Chmod(heads, 0o700) })
			if os.WriteFile(heads+"/x", nil, 0o600) == nil {
				t.Skip("this user writes anywhere")
			}
		}
		h.cantTell("saves there may not be committed")
		if _, err := os.Stat(h.path("index.damaged")); err == nil {
			t.Errorf("torn %v: the index lies aside still", torn)
		}
		t.Setenv("PATH", path)
		h.setMode(heads, 0o700)
		h.back(back)
	}
	// Where git wrote the branch and then failed, it went back all the same.
	h := whole.copied(t)
	back, lost := h.handLost("a")
	mendIndexGitScript(t, `case " $* " in *" update-ref "*) PATH='`+path+`' git "$@"; exit 1;; esac`)
	if state, done, said := h.r.MendHistory(t.Context(), time.Minute, h.landings); state != HistoryBack || done || !strings.Contains(said, "commits given up: 1: "+lost) {
		t.Errorf("written, then failed: state %d, done %v: %s", state, done, said)
	}
	if _, id := HeadID(h.path("")); id != back || h.git("diff", "--cached", "--name-only", "HEAD") != "" {
		t.Errorf("at %s, not %s, or the index isn't the branch's", id, back)
	}
	t.Setenv("PATH", path)
	h = whole.copied(t)
	h.handLost("a")
	mendIndexGitScript(t, `case " $* " in *" update-ref "*) echo other > .git/index; exit 1;; esac`)
	if _, said := h.mend(); !strings.Contains(said, "stays at "+h.path("index.damaged")) || string(mendIndexRead(t, h.path("index"))) != "other\n" {
		t.Errorf("it says %q", said)
	}
}
