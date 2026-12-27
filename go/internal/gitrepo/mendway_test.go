package gitrepo

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// handCut: a person's commits after the last save, and what a cut took.
type handCut struct {
	name string
	do   func(h *mendHist) (under, lost string) // the newest whole commit, and the lost ones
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

// handLacks: a person's commit that lacks what, its own object whole, and the
// branch's file torn, written after by seconds: the commit under it (that it
// amended), and it.
func (h *mendHist) handLacks(what string, after int64, more ...string) (under, broken string) {
	h.t.Helper()
	under = h.git("rev-parse", "HEAD")
	broken = h.typed("a", more...)
	h.empty(broken + what)
	h.tear(h.now + after)
	return under, broken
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

// handBehind: two saves and what do commits on them, each lost, with the
// branch's file still as it was n commits before the last: the commit under them,
// and them.
func (h *mendHist) handBehind(n int, do func()) (back, lost string) {
	h.t.Helper()
	back = h.git("rev-parse", "HEAD")
	h.save(7)
	h.save(8)
	do()
	ids := strings.Fields(h.git("rev-list", back+"..HEAD"))
	at, err := strconv.ParseInt(h.git("show", "-s", "--format=%ct", ids[n]), 10, 64)
	if err != nil {
		h.t.Fatal(err)
	}
	h.oldFile(ids[n])
	h.wrote(at)
	h.empty(ids...)
	return back, strings.Join(ids, " ")
}

// handCuts: a person's commit after the last save, by a whole line of the
// branch's log: the file names the lost commit (1), is torn (2), and the same
// behind a person's whole one (6); only the file is torn (5).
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
	{"1, an older file", func(h *mendHist) (string, string) { return h.handBehind(2, func() { h.typed("a") }) }},
	{"1, an older file, at the last save's", func(h *mendHist) (string, string) { return h.handBehind(1, func() { h.typed("a") }) }},
	{"1, an older file, at a person's", func(h *mendHist) (string, string) { return h.handBehind(1, func() { h.typed("a"); h.typed("b") }) }},
	{"1, an older file, no note", func(h *mendHist) (string, string) {
		back, lost := h.handBehind(2, func() { h.typed("a") })
		h.noNote()
		return back, lost
	}},
	{"1, an older file, only its tree lost", func(h *mendHist) (string, string) {
		var own string
		var object []byte
		back, lost := h.handBehind(2, func() {
			h.typed("a")
			own, object = h.object("HEAD"), mendIndexRead(h.t, h.object("HEAD"))
			h.empty("HEAD^{tree}")
		})
		mendIndexWrite(h.t, own, object)
		return back, lost
	}},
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
	{"2, the file from before", func(h *mendHist) (string, string) {
		back, lost := h.handLost("a")
		h.tear(h.last().At)
		return back, lost
	}},
	{"2, the file from before, no note", func(h *mendHist) (string, string) {
		h.noNote()
		back, lost := h.handLost("a")
		h.tear(h.now - 99)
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
	{"2, only its tree lost", func(h *mendHist) (string, string) { return h.handLacks("^{tree}", 0) }},
	{"2, only a text of it lost", func(h *mendHist) (string, string) { return h.handLacks(":a", 0) }},
	{"2, only a text of it lost, the file from before", func(h *mendHist) (string, string) { return h.handLacks(":a", -99) }},
	{"2, only a text of it lost, no note", func(h *mendHist) (string, string) { h.noNote(); return h.handLacks(":a", 0) }},
	{"2, only a text of it lost, amended", func(h *mendHist) (string, string) { return h.handLacks(":a", 0, "--amend") }},
	{"5", func(h *mendHist) (string, string) {
		own := h.typed("a")
		h.tear(h.now)
		return own, ""
	}},
	{"5, the file from before", func(h *mendHist) (string, string) {
		own := h.typed("a")
		h.tear(h.now - 99)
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

// handDoubts: cuts that leave a doubt of how the branch came to a person's
// commit, or of what stands beside it.
var handDoubts = func() map[string]func(h *mendHist) {
	log := func(h *mendHist, change func(log string) string) {
		h.t.Helper()
		mendIndexWrite(h.t, h.log(), []byte(change(string(mendIndexRead(h.t, h.log())))))
	}
	torn := func(after int64, do func(h *mendHist)) func(h *mendHist) {
		return func(h *mendHist) { do(h); h.tear(h.now + after) }
	}
	lose := func(h *mendHist) { h.handLost("a") }
	behind := func(h *mendHist) (own string) {
		_, lost := h.handBehind(2, func() { h.typed("a") })
		return strings.Fields(lost)[0]
	}
	return map[string]func(h *mendHist){
		// The words.
		"amended, the one before lost too": func(h *mendHist) {
			was := h.object("HEAD")
			h.typed("a", "--amend")
			h.empty("HEAD")
			mendIndexWrite(h.t, h.madeWritable(was), nil)
		},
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
		"no note, a pull": func(h *mendHist) {
			h.git("update-ref", "-m", "pull: Fast-forward", "HEAD", h.aside(1, "HEAD", "HEAD"))
			h.empty("HEAD")
			h.noNote()
		},
		"no line, an old one elsewhere": func(h *mendHist) { h.aside(-99, "HEAD", "HEAD~3"); lose(h); h.logCut(1) },
		"no line, a whole one on it":    func(h *mendHist) { h.aside(-99, "HEAD", h.typed("a")); h.empty("HEAD"); h.logCut(1) },
		"no line, a whole one before it": func(h *mendHist) {
			h.typed("a")
			h.handLost("b")
			h.logCut(2)
		},
		"no line, no log": func(h *mendHist) { lose(h); h.remove(h.log()) },
		"no line, a reset at the log's end": func(h *mendHist) {
			h.person("reset", "-q", "--soft", "HEAD~2")
			lose(h)
			h.logCut(1)
		},
		"no line, the file from before the save": func(h *mendHist) { lose(h); h.logCut(1); h.wrote(h.last().At - 1) },
		"no line, a reset and one undoing it, whose line is lost too": func(h *mendHist) {
			own := h.typed("a")
			h.person("reset", "-q", "--soft", "HEAD~1")
			h.person("reset", "-q", "--soft", own)
			h.handLost("b")
			h.logCut(2)
		},
		"no note, no line":                             torn(0, func(h *mendHist) { h.typed("a"); h.noNote(); h.logCut(1) }),
		"no note, a log that can't be read":            torn(0, func(h *mendHist) { h.typed("a"); h.noNote(); h.unread(h.log()) }),
		"no note, a whole one amended and whole, torn": torn(0, func(h *mendHist) { h.typed("a"); h.typed("b", "--amend"); h.noNote() }),
		"no note, a merge, torn":                       torn(0, func(h *mendHist) { h.merge(h.aside(-9, "HEAD", "HEAD~3")); h.noNote() }),
		"no note, a reset, torn":                       torn(0, func(h *mendHist) { h.person("reset", "-q", "--soft", "HEAD~2"); h.noNote() }),
		"no note, a revert, torn":                      torn(0, func(h *mendHist) { h.person("revert", "--no-edit", "HEAD"); h.noNote() }),
		"no note, a pull, torn": torn(0, func(h *mendHist) {
			h.git("update-ref", "-m", "pull: Fast-forward", "HEAD", h.aside(1, "HEAD", "HEAD"))
			h.noNote()
		}),
		"a reset, cut in the id it went to, torn": torn(0, func(h *mendHist) {
			h.person("reset", "-q", "--soft", "HEAD~3")
			h.lineCut(50)
		}),
		"a reset, cut behind its ids, torn, no note": torn(0, func(h *mendHist) {
			h.person("reset", "-q", "--soft", "HEAD~3")
			h.noNote()
			h.lineCut(82)
		}),
		"cut in the words of a pull": func(h *mendHist) {
			h.git("update-ref", "-m", "pull: Fast-forward", "HEAD", h.aside(1, "HEAD", "HEAD"))
			h.empty("HEAD")
			h.lineCut(-3)
		},
		"cut, to another than the branch's": func(h *mendHist) {
			lose(h)
			h.lineCut(50)
			h.oldFile(strings.Repeat("1", 40))
		},
		"cut, an old one elsewhere": func(h *mendHist) { h.aside(-99, "HEAD", "HEAD~3"); lose(h); h.lineCut(-1) },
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

		// Torn over a minute after the save, the log's end at that or before.
		"no line, late, the save's line open": func(h *mendHist) { h.open(); lose(h); lateOnSave(h) },
		"no line, late, the save made none": func(h *mendHist) {
			h.opened()
			h.last().Closed = true
			h.now++
			lose(h)
			lateOnSave(h)
		},
		"no line, late, the save's line lost too":       func(h *mendHist) { lose(h); h.logCut(1); lateOnSave(h) },
		"no line, late, on a person's":                  func(h *mendHist) { h.typed("b"); lose(h); lateOnSave(h) },
		"no line, late, an old one elsewhere":           func(h *mendHist) { h.aside(-99, "HEAD", "HEAD~3"); lose(h); lateOnSave(h) },
		"no line, late, a whole one on it":              func(h *mendHist) { h.aside(-99, "HEAD", h.typed("a")); h.empty("HEAD"); lateOnSave(h) },
		"no line, late, HEAD written since":             func(h *mendHist) { lose(h); lateOnSave(h); h.headAt(h.now) },
		"no line, late, whole":                          func(h *mendHist) { h.typed("a"); h.headLogCut(1); lateOnSave(h) },
		"no line, late, a reset in HEAD's log":          func(h *mendHist) { h.person("reset", "-q", "--soft", "HEAD~2"); lateOnSave(h) },
		"no line, late, a reset under it in HEAD's log": func(h *mendHist) { h.person("reset", "-q", "--soft", "HEAD~2"); lose(h); h.logCut(1); lateOnSave(h) },
		"no line, late, a reset in HEAD's log, its lines before that lost": func(h *mendHist) {
			lost := h.typed("a")
			h.person("reset", "-q", "--soft", "HEAD~2")
			h.person("reset", "-q", "--soft", "HEAD~1")
			h.empty(lost)
			h.logCut(2)
			lateOnSave(h)
			lines := strings.SplitAfter(string(mendIndexRead(h.t, h.path("logs/HEAD"))), "\n")
			end := len(lines) - 2
			mendIndexWrite(h.t, h.path("logs/HEAD"), []byte(strings.Join(lines[:end-3], "")+strings.Repeat("\x00", 99)+lines[end]))
		},
		"no line, late, HEAD's log can't be read": func(h *mendHist) { lose(h); lateOnSave(h); h.unread(h.path("logs/HEAD")) },
		"no line, late, zeros before the save's": func(h *mendHist) {
			lose(h)
			lateOnSave(h)
			before, line := h.logLast()
			mendIndexWrite(h.t, h.log(), []byte(before+strings.Repeat("\x00", 99)+line+"\n"))
		},
		"no line, late, zeros in its first part": func(h *mendHist) {
			lose(h)
			before, line := h.logLast()
			h.tear(h.now + landingTakes + 1)
			mendIndexWrite(h.t, h.log(), []byte(before+strings.Repeat("\x00", 30)+line[30:]+"\n"))
		},

		// The branch's file an older one, a person's lost commit under later saves.
		"an older file, a pull": func(h *mendHist) {
			h.placeOlder(func() { h.git("update-ref", "-m", "pull: Fast-forward", "HEAD", h.aside(1, "HEAD", "HEAD")) })
		},
		"an older file, amended": func(h *mendHist) { h.placeOlder(func() { h.typed("a", "--amend") }) },
		"an older file, no line, an old one elsewhere": func(h *mendHist) {
			h.aside(-99, "HEAD", "HEAD~3")
			h.placeOlderNoLine()
		},
		"an older file, the log's end lost, an old one elsewhere": func(h *mendHist) {
			h.aside(-99, "HEAD", "HEAD~3")
			h.placeOlderCut(3)
		},
		"an older file, the log's end lost, a whole one under it": func(h *mendHist) {
			var own string
			var text []byte
			h.placeOlder(func() { h.typed("a"); own = h.object("HEAD"); text = mendIndexRead(h.t, own); h.typed("b") })
			mendIndexWrite(h.t, own, text)
			h.logCut(4)
		},
		"an older file, the log's end lost before it, HEAD written since": func(h *mendHist) {
			h.placeOlderCut(4)
			h.headAt(h.now)
		},
		"an older file, the log's end lost before it, HEAD written before the saves on it": func(h *mendHist) {
			h.placeOlderCut(4)
			h.headAt(h.landings[len(h.landings)-3].At)
		},
		"an older file, two, the first one's line lost": func(h *mendHist) {
			_, lost := h.placeOlder(func() { h.typed("a"); h.typed("b") })
			h.withoutLineTo(strings.Fields(lost)[4])
		},
		"an older file, zeros before its line": func(h *mendHist) {
			_, lost := h.placeOlder(func() { h.typed("a") })
			log(h, func(log string) string {
				at := strings.Index(log, " "+strings.Fields(lost)[3]+" ") - 40
				return log[:at] + strings.Repeat("\x00", 99) + log[at:]
			})
		},
		"an older file, a whole one on it": func(h *mendHist) {
			h.placeOlder(func() { h.aside(-99, "HEAD", h.typed("a")) })
		},
		"an older file, a whole one under it": func(h *mendHist) {
			var own string
			var text []byte
			h.placeOlder(func() { h.typed("a"); own = h.object("HEAD"); text = mendIndexRead(h.t, own); h.typed("b") })
			mendIndexWrite(h.t, own, text)
		},

		"an older file, at the person's, an old one elsewhere": func(h *mendHist) {
			h.aside(-99, "HEAD", "HEAD~3")
			h.placeAtOwn(2, true)
		},
		"an older file, at the person's, another whole one on it": func(h *mendHist) {
			own := h.typed("a")
			h.aside(-99, "HEAD", own)
			h.save(7)
			h.empty(own)
			h.logCut(2)
			h.oldFile(own)
		},
		"at the person's, a killed save and a whole one on it": func(h *mendHist) {
			own := h.typed("a")
			h.opened()
			h.aside(1, "HEAD", own)
			h.empty(own)
		},
		"an older file, at the person's, a pull": func(h *mendHist) {
			own := h.aside(1, "HEAD", "HEAD")
			h.git("update-ref", "-m", "pull: Fast-forward", "HEAD", own)
			h.save(7)
			h.empty(own)
			h.logCut(1)
			h.oldFile(own)
		},
		"an older file, at the person's, the saves on it far apart": func(h *mendHist) {
			own := h.typed("a")
			h.save(7)
			h.now += lostSpan
			h.save(8)
			h.empty(own)
			h.logCut(3)
			h.oldFile(own)
		},
		"an older file, at a lost save, the next ones far apart": func(h *mendHist) {
			h.save(7)
			first := h.last().Made
			h.save(8)
			h.now += lostSpan
			h.save(9)
			h.empty(first)
			h.oldFile(first)
			h.logCut(2)
		},
		"an older file, at a lost save, the ones on a person's far apart": func(h *mendHist) {
			h.save(7)
			first := h.last().Made
			own := h.typed("a")
			h.save(8)
			h.now += lostSpan
			h.save(9)
			h.empty(first, own)
			h.oldFile(first)
		},
		"an older file, at a lost save, no line of a person's, the saves on it far apart": func(h *mendHist) {
			h.save(7)
			first := h.last().Made
			own := h.typed("a")
			h.save(8)
			h.now += lostSpan
			h.save(9)
			h.empty(first, own)
			h.oldFile(first)
			h.logCut(3)
		},
		"an older file, at a person's without its tree, the saves on the next far apart": func(h *mendHist) {
			own := h.typed("a")
			next := h.typed("b")
			h.save(7)
			h.now += lostSpan
			h.save(8)
			h.empty(next, own+"^{tree}")
			h.oldFile(own)
		},

		// The torn file's time.
		"torn from before, a reset's line lost": torn(-1, func(h *mendHist) {
			h.typed("b")
			h.person("reset", "-q", "--soft", "HEAD~1")
			lose(h)
			h.withoutLineTo(h.last().Made)
		}),
		"torn from before, a whole one on it":            torn(-1, func(h *mendHist) { lost := h.typed("a"); h.aside(-99, "HEAD", lost); h.empty("HEAD") }),
		"torn from before, a whole one begun anew":       torn(-1, func(h *mendHist) { h.aside(1, "HEAD~1"); lose(h) }),
		"torn from before, whole, one amended, set back": torn(-1, func(h *mendHist) { h.aside(-99, "HEAD", "HEAD"); h.typed("a") }),
		"torn from before, rebased since, the clock set back": func(h *mendHist) {
			h.typed("a")
			log := mendIndexRead(h.t, h.log())
			h.now -= 3600
			h.moved("HEAD~4")
			mendIndexWrite(h.t, h.log(), log)
			h.headAt(h.last().At - 1)
			h.tear(h.now + landingTakes)
		},
		"torn over a minute later":        torn(landingTakes+1, lose),
		"whole, torn over a minute later": torn(landingTakes+1, func(h *mendHist) { h.typed("a") }),
		"no note, torn over a minute late, an old one elsewhere": torn(landingTakes+1, func(h *mendHist) {
			h.aside(-99, "HEAD", "HEAD~3")
			h.typed("a")
			h.noNote()
		}),

		// What it stands on.
		"on a save's whole one, on a lost one": func(h *mendHist) { h.typed("a"); h.empty("HEAD", "HEAD~2") },
		"on a person's whole one, on a lost one": func(h *mendHist) {
			h.typed("a")
			h.typed("b")
			h.empty("HEAD", "HEAD~2")
		},
		"under a save's, whole, on a lost one": func(h *mendHist) {
			h.typed("a")
			h.typed("b")
			h.save(7)
			h.empty("HEAD", "HEAD~2")
		},
		"under a save's, no line, an old one elsewhere": func(h *mendHist) {
			h.aside(-99, "HEAD", "HEAD~3")
			own := h.typed("a")
			h.save(7)
			h.empty("HEAD", "HEAD~1")
			h.withoutLineTo(own)
		},
		"under a save's, a reset before it": func(h *mendHist) {
			h.person("reset", "-q", "--soft", "HEAD~2")
			h.placeUnder()
		},
		"a reset to an older save after a killed one, torn": torn(0, func(h *mendHist) {
			was := h.git("rev-parse", "HEAD")
			h.person("reset", "-q", "--soft", "HEAD~1")
			h.opened()
			h.now++
			h.person("reset", "-q", "--soft", was)
		}),
		"under a save's, amended, zeros before its line": func(h *mendHist) {
			h.placeUnder("--amend")
			before, line := h.logLast()
			at := strings.LastIndex(strings.TrimSuffix(before, "\n"), "\n") + 1
			mendIndexWrite(h.t, h.log(), []byte(before[:at]+strings.Repeat("\x00", 99)+before[at:]+line+"\n"))
		},
		"under a save's, no line, one left just before": func(h *mendHist) {
			h.typed("b")
			h.person("reset", "-q", "--soft", "HEAD~1")
			_, lost := h.placeUnder()
			h.withoutLineTo(strings.Fields(lost)[1])
		},
		"no line, a whole one under a save's, whose lines are lost": func(h *mendHist) {
			h.typed("b")
			h.save(7)
			h.person("reset", "-q", "--soft", "HEAD~3")
			h.now += lostSpan
			h.save(8)
			_, line := h.logLast()
			lose(h)
			mendIndexWrite(h.t, h.log(), []byte(line+"\n"))
		},
		"no line, the save's line lost too, HEAD written since": func(h *mendHist) {
			lose(h)
			h.logCut(2)
			h.headAt(h.now)
		},
		"no note, torn, an amend dated long before, its line lost": torn(1, func(h *mendHist) {
			h.typed("a")
			h.now -= 5000
			h.git("commit", "-q", "--amend", "-m", "amended")
			h.now += 5000
			h.logCut(1)
			h.noNote()
		}),
		"torn, on a save that made none, an amend dated before it, its line lost": torn(1, func(h *mendHist) {
			h.now += 100
			h.landings = append(h.landings, SavedLanding{At: h.now, Head: h.git("rev-parse", "HEAD"), Files: map[string]*[2]int64{"z": {1, 1}}})
			h.now -= 30
			h.typed("a", "--amend")
			h.now += 30
			h.logCut(1)
		}),
		"under a save's, a pull": func(h *mendHist) {
			h.git("update-ref", "-m", "pull: Fast-forward", "HEAD", h.aside(1, "HEAD", "HEAD"))
			h.now++
			h.save(7)
			h.empty("HEAD", "HEAD~1")
		},
		"whole, on a lost one, torn":                 torn(0, func(h *mendHist) { h.typed("a"); h.empty("HEAD~1") }),
		"whole, on a person's lost one":              torn(0, func(h *mendHist) { h.typed("a"); h.typed("b"); h.empty("HEAD~1") }),
		"on a killed save's":                         func(h *mendHist) { h.handKilled(); lose(h) },
		"without its tree, torn, on a killed save's": func(h *mendHist) { h.handKilled(); h.handLacks("^{tree}", 0) },
		"without a text, torn, a whole one on it": func(h *mendHist) {
			_, own := h.handLacks(":a", 0)
			h.git("commit-tree", h.landings[2].Made+"^{tree}", "-p", own, "-m", "on it")
		},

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

		// An older file of the branch, where a reset may have written it, or
		// where what the log ends at is no lost commit made by hand on the file's.
		"an older file, in its second": func(h *mendHist) { behind(h); h.wrote(h.now) },
		"an older file, from later":    func(h *mendHist) { behind(h); h.wrote(h.now + 1) },
		"an older file, in packed-refs alone": func(h *mendHist) {
			behind(h)
			ref, id := HeadID(h.path(""))
			mendIndexWrite(h.t, h.path("packed-refs"), []byte(id+" "+ref+"\n"))
			if err := os.Remove(h.path(ref)); err != nil {
				h.t.Fatal(err)
			}
		},
		"an older file, ORIG_HEAD": func(h *mendHist) {
			mendIndexWrite(h.t, h.path("ORIG_HEAD"), []byte(behind(h)+"\n"))
		},
		"an older file, a reset in HEAD's log": func(h *mendHist) {
			own := behind(h)
			log := string(mendIndexRead(h.t, h.path("logs/HEAD")))
			mendIndexWrite(h.t, h.path("logs/HEAD"), []byte(log+own+" "+h.last().Made+" a <a@example.org> 1790000009 +0000\treset: moving to HEAD~1\n"))
		},
		"an older file, whole itself": func(h *mendHist) {
			var own string
			var object []byte
			h.handBehind(2, func() { h.typed("a"); own, object = h.object("HEAD"), mendIndexRead(h.t, h.object("HEAD")) })
			mendIndexWrite(h.t, own, object)
		},
		"an older file, a whole one on the last": func(h *mendHist) {
			h.handBehind(2, func() { h.aside(-99, "HEAD", h.typed("a")) })
		},
		"an older file, a whole one on the place":                   func(h *mendHist) { h.aside(-99, "HEAD", "HEAD"); behind(h) },
		"an older file, a whole one beside the place":               func(h *mendHist) { h.aside(-99, "HEAD", "HEAD~1"); behind(h) },
		"an older file, one from just before the file's, elsewhere": func(h *mendHist) { h.aside(-30, "HEAD", "HEAD~3"); behind(h) },
		"an older file, a pull at the end": func(h *mendHist) {
			h.handBehind(2, func() { h.git("update-ref", "-m", "pull: Fast-forward", "HEAD", h.aside(1, "HEAD", "HEAD")) })
		},
		"an older file, at one elsewhere": func(h *mendHist) {
			other := h.aside(1, "HEAD", "HEAD~3")
			at := h.now
			behind(h)
			h.empty(other)
			h.oldFile(other)
			h.wrote(at)
		},

		// More beside it.
		"no note, torn, one long before the line elsewhere": torn(0, func(h *mendHist) {
			h.aside(0, "HEAD", "HEAD~3")
			h.now += 99
			h.typed("a")
			h.noNote()
		}),
		"one the branch had gone back from": func(h *mendHist) {
			h.typed("a")
			h.person("reset", "-q", "--soft", "HEAD~1")
			h.handLost("b")
		},
		"no line, one left long before": func(h *mendHist) {
			h.typed("a")
			h.person("reset", "-q", "--soft", "HEAD~1")
			h.now += lostSpan
			h.save(7)
			h.typed("c")
			h.handLost("b")
			h.logCut(1)
		},
		"without a text, no line, torn late":   func(h *mendHist) { h.empty(h.typed("a") + ":a"); lateOnSave(h) },
		"without its tree, no line, torn late": func(h *mendHist) { h.empty(h.typed("a") + "^{tree}"); lateOnSave(h) },
	}
}()

// A person's commit that is lost, or that stands on what is, or that only the
// branch's torn or older file hides, leaves the history to the admin, whatever
// the branch's log still says of it: nothing is changed, and Zonewiki's log
// names a commit to look from and the command that goes back.
func TestMendHistoryLeavesAPersonsCommitToTheAdmin(t *testing.T) {
	cuts := slices.Concat(handCuts, placeCuts)
	of := map[string]*mendHist{"SHA-1": mendHistRepo(t, 0, 1), "SHA-256": mendSha256(t)}
	leaves := func(name string, whole *mendHist, do func(h *mendHist) (under, lost string)) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := whole.copied(t)
			under, lost := do(h)
			h.leavesToTheAdmin(strings.Fields(under + " " + lost))
		})
	}
	for hash, whole := range of {
		for _, c := range cuts {
			leaves(hash+", "+c.name, whole, c.do)
		}
	}
	for name, do := range handDoubts {
		leaves(name, of["SHA-1"], func(h *mendHist) (string, string) { do(h); return "", "" })
	}
}

// leavesToTheAdmin: MendHistory can't tell, twice over, says what helps, names
// one of ids, if there are any, and leaves the branch, the index, the packs, the
// logs and the files as they were.
func (h *mendHist) leavesToTheAdmin(ids []string) {
	h.t.Helper()
	all := func() string {
		logs := ""
		for _, name := range []string{"HEAD", "refs/heads/m"} {
			b, err := os.ReadFile(h.path("logs/" + name))
			logs += fmt.Sprintf("%q %v\n", b, err)
		}
		return h.kept() + logs + h.handFiles()
	}
	was := all()
	for range 2 {
		state, done, said := h.r.MendHistory(context.Background(), time.Minute, h.landings)
		if state != HistoryCantTell || done || all() != was {
			h.t.Errorf("state %d, done %v, want can't tell, not done and all as it was: %s", state, done, said)
		}
		h.handSays(said, "git -C '"+h.r.Dir+"' update-ref 'refs/heads/m' COMMIT", true)
		h.handSays(said, "saves there may not be committed", true)
		if len(ids) > 0 && !slices.ContainsFunc(ids, func(id string) bool { return strings.Contains(said, id) }) {
			h.t.Errorf("it names none of %v: %s", ids, said)
		}
	}
}

// handSays: words are in said, or not.
func (h *mendHist) handSays(said, words string, want bool) {
	h.t.Helper()
	if strings.Contains(said, words) != want {
		h.t.Errorf("it says %q; want %q in it: %v", said, words, want)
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

// An old whole commit beside where a killed save found the branch holds up
// nothing, unless the torn file was written after that save.
func TestMendHistoryGoesBackBesideOldOnes(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	for _, since := range []int64{0, 1} {
		h := whole.copied(t)
		at := h.git("rev-parse", "HEAD")
		h.aside(-99, "HEAD", "HEAD~1")
		h.now += 9
		h.landings = append(h.landings, SavedLanding{At: h.now, Head: at, Files: map[string]*[2]int64{"z": {1, 1}}})
		h.tear(h.now + since)
		if since == 0 {
			h.back(at)
		} else {
			h.cantTell("isn't on the way back")
		}
	}
}

// A landing that made no commit in the second in which the save before it, or
// a person, made one: the branch's file, torn, is that one's, and where that is a
// person's lost one the admin decides. Not where it was written later, or its
// commit made earlier: then someone else wrote it.
func TestMendHistoryTornInTheSecondOfTwoLandings(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	made := func(at int) string { return whole.landings[at-1].Made }
	none := func(h *mendHist, after int64) { // a landing on the branch as it is, and the file torn
		h.now += after
		_, head := HeadID(h.path(""))
		h.landings = append(h.landings, SavedLanding{At: h.now, Head: head, Closed: true})
		h.tear(h.now)
	}
	person := func(h *mendHist, logLost int) (id string) { // a commit by hand and its object lost, and lines of the log
		_, id = h.handLost("a")
		h.logCut(logLost)
		return id
	}
	const refuses = "" // left to the admin
	for _, c := range []struct {
		name string
		do   func(h *mendHist) (back, says string)
	}{
		{"a save's", func(h *mendHist) (string, string) { none(h, 0); return made(6), "" }},
		{"a save's, a second before", func(h *mendHist) (string, string) { none(h, 1); return refuses, "made no commit" }},
		{"a save's, the file later", func(h *mendHist) (string, string) {
			none(h, 0)
			h.wrote(h.now + 1)
			return refuses, "made no commit"
		}},
		{"a person's", func(h *mendHist) (string, string) { id := h.typed("a"); none(h, 0); return id, "" }},
		{"a person's, a second before", func(h *mendHist) (string, string) {
			h.typed("a")
			h.logCut(1)
			h.headLogCut(1)
			none(h, 1)
			return refuses, "made no commit"
		}},
		{"a person's lost", func(h *mendHist) (string, string) {
			id := person(h, 1)
			none(h, 0)
			return refuses, id
		}},
		{"a person's lost, on a save's lost", func(h *mendHist) (string, string) {
			id := person(h, 2)
			h.empty(made(6))
			none(h, 0)
			return refuses, id
		}},
		{"a person's lost, its line a second before", func(h *mendHist) (string, string) {
			person(h, 0)
			none(h, 1)
			return refuses, "made no commit"
		}},
		{"a person's lost, found there a second before", func(h *mendHist) (string, string) {
			id := person(h, 1)
			h.headLogCut(1)
			none(h, 0)
			h.now++
			h.landings = append(h.landings, SavedLanding{At: h.now, Head: id, Closed: true})
			h.tear(h.now)
			return refuses, "made no commit"
		}},
		{"a person's lost, HEAD's log with its line a second before", func(h *mendHist) (string, string) {
			person(h, 1)
			none(h, 1)
			return refuses, "made no commit"
		}},
		{"a person's lost, no log names it", func(h *mendHist) (string, string) {
			id := person(h, 1)
			h.headLogCut(1)
			none(h, 0)
			return refuses, id
		}},
		{"a person's, HEAD's log can't be read", func(h *mendHist) (string, string) {
			h.typed("a")
			none(h, 0)
			h.unread(h.path("logs/HEAD"))
			return refuses, "made no commit"
		}},
		{"a person's, gone back from after the landing", func(h *mendHist) (string, string) {
			id := h.typed("a")
			none(h, 0)
			h.put("logs/refs/heads/m", string(mendIndexRead(h.t, h.log()))+fmt.Sprintf("%s %s a <a@example.org> %d +0000\treset: moving to HEAD~1\n", id, made(6), h.now))
			return refuses, "made no commit"
		}},
		{"a whole one that says no time", func(h *mendHist) (string, string) {
			text := "tree " + h.git("rev-parse", "HEAD^{tree}") + "\nauthor a <a@example.org> 0 +0000\ncommitter a <a@example.org> 0 +0000\n\nold\n"
			id := strings.TrimSpace(must(h.t, h.r, Call{Input: text}, "hash-object", "-t", "commit", "-w", "--stdin"))
			h.git("update-ref", "HEAD", id)
			h.logCut(1)
			h.headLogCut(1)
			none(h, 1)
			return refuses, "made no commit"
		}},
		{"a person's lost, a whole one on it", func(h *mendHist) (string, string) {
			id := h.typed("a")
			h.aside(0, id, id)
			h.empty(id)
			h.logCut(1)
			none(h, 0)
			return refuses, id
		}},
		{"a person's lost, a whole one beside", func(h *mendHist) (string, string) {
			h.aside(-3, made(3), made(3))
			id := person(h, 1)
			none(h, 0)
			return refuses, id
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := whole.copied(t)
			back, says := c.do(h)
			if back == refuses {
				h.cantTell(says)
				if _, err := os.Stat(h.path("zonewiki-torn")); err == nil && !strings.Contains(c.name, "lost") {
					t.Error("something was set aside")
				}
				return
			}
			state, said := h.mend()
			if _, id := HeadID(h.path("")); state != HistoryBack || id != back || !strings.Contains(said, says) {
				t.Errorf("state %d, at %s, want back at %s, saying %q: %s", state, id, back, says, said)
			}
		})
	}
}

// Where the last save's note shows the way for a torn or an older file,
// Zonewiki's log says that more may be lost: a person's commit after that save, its
// line in the log lost too.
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

// A branch that can't be written leaves the space as it was, its index too, and
// the next start goes back; an index another git wrote meanwhile stays.
func TestMendHistoryPutsTheIndexBack(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	path := os.Getenv("PATH")
	saveLost := func(h *mendHist) (back, lost string) {
		h.save(7)
		h.empty("HEAD")
		return h.last().Head, h.last().Made
	}
	for _, torn := range []bool{false, true} {
		h := whole.copied(t)
		back, _ := saveLost(h)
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
	back, lost := saveLost(h)
	mendIndexGitScript(t, `case " $* " in *" update-ref "*) PATH='`+path+`' git "$@"; exit 1;; esac`)
	if state, done, said := h.r.MendHistory(t.Context(), time.Minute, h.landings); state != HistoryBack || done || !strings.Contains(said, "commits given up: 1: "+lost) {
		t.Errorf("written, then failed: state %d, done %v: %s", state, done, said)
	}
	if _, id := HeadID(h.path("")); id != back || h.git("diff", "--cached", "--name-only", "HEAD") != "" {
		t.Errorf("at %s, not %s, or the index isn't the branch's", id, back)
	}
	t.Setenv("PATH", path)
	h = whole.copied(t)
	saveLost(h)
	mendIndexGitScript(t, `case " $* " in *" update-ref "*) echo other > .git/index; exit 1;; esac`)
	if _, said := h.mend(); !strings.Contains(said, "stays at "+h.path("index.damaged")) || string(mendIndexRead(t, h.path("index"))) != "other\n" {
		t.Errorf("it says %q", said)
	}
}
