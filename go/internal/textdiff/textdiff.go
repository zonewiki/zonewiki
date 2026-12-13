// Package textdiff: what changed between two texts, line by line, as git
// diffs them: the lines added and taken away (Count) and a unified diff
// (Unified). A leaf: the SQLite store's history diffs and counts with it
// (storage design, B6.4d), held to git's diff by its tests.
//
// How it finds the change: Myers' shortest edit script (in linear space),
// the lines both texts begin and end with set aside first, then each run
// of changed lines slid down as far as the same lines allow and back up
// to meet a change of the other text, as git's xdiff does without its
// indent heuristic (--no-indent-heuristic). Where git's default output
// differs, it is only in that: the heuristic may place an ambiguous run
// (a blank line added between two paragraphs) a few lines up; the lines
// gone and come, and so Count, are git's. Unlike git's, Unified's hunk
// headers carry no function context, its file headers no index or mode
// line, and names are never quoted.
//
// What it costs: both texts are held whole, and the lines of each as
// strings beside them (memory linear in their size); the time is
// git's, about the lines times the lines changed, each split's search cut
// off as git's is (past about the square root of the lines, at least
// 256 edits: maxCostMin). Git reads no blob over its
// core.bigFileThreshold (512 MiB) and takes it for binary; Binary reads
// what it is given, so a caller that may hand it such a blob says so
// itself (the SQLite store does: bigBlob). Changes hands out the edit
// script itself, which textmerge's three-way merge walks.
package textdiff

import (
	"fmt"
	"math"
	"strings"
)

// Count: the lines b adds to a and takes away from it (a last line
// without its "\n" is a line, and differs from the same line with one).
func Count(a, b string) (added, deleted int) {
	x, y := lines(a), lines(b)
	cx, cy := changes(x, y)
	for _, c := range cx {
		if c {
			deleted++
		}
	}
	for _, c := range cy {
		if c {
			added++
		}
	}
	return added, deleted
}

// Changes: which lines of a git's diff takes away (ca) and which of b it
// adds (cb), the lines cut after each "\n" (a last line without one is a
// line): the edit script Count and Unified write, for a caller that walks
// it (textmerge's three-way merge).
func Changes(a, b string) (ca, cb []bool) {
	return changes(lines(a), lines(b))
}

// Binary: s is what git takes for binary: a NUL byte in its first 8000.
func Binary(s string) bool {
	return strings.IndexByte(s[:min(len(s), 8000)], 0) >= 0
}

// File: one side of a diff: its name and text, or None where the side
// has no such file (git's /dev/null).
type File struct {
	Rel  string
	Text string
	None bool
}

// context: the unchanged lines a hunk shows around a change, as git's.
const context = 3

// Unified: the unified diff of from to to, as git's diff writes it
// (headers "diff --git a/… b/…", "rename from/to" where the names differ,
// "--- a/…" or "/dev/null", "+++ b/…"; "\ No newline at end of file";
// "Binary files … differ" where either is Binary); "" where both are the
// same file with the same text, or both None.
func Unified(from, to File) string {
	if from.None && to.None || from.Rel == to.Rel && from.None == to.None && from.Text == to.Text {
		return ""
	}
	var b strings.Builder
	minus, plus := header(&b, from, to)
	switch {
	case from.Text == to.Text && !from.None && !to.None:
	case Binary(from.Text) || Binary(to.Text):
		fmt.Fprintf(&b, "Binary files %s and %s differ\n", minus, plus)
	case from.Text == "" && to.Text == "": // an empty file made or taken away: no lines
	default:
		fmt.Fprintf(&b, "--- %s\n+++ %s\n", minus, plus)
		x, y := lines(from.Text), lines(to.Text)
		cx, cy := changes(x, y)
		hunks(&b, x, y, cx, cy)
	}
	return b.String()
}

// header: the diff's first lines ("diff --git", a rename's), and the
// names its "---" and "+++" lines give each side.
func header(b *strings.Builder, from, to File) (minus, plus string) {
	fromRel, toRel := from.Rel, to.Rel
	if from.None {
		fromRel = toRel
	} else if to.None {
		toRel = fromRel
	}
	fmt.Fprintf(b, "diff --git a/%s b/%s\n", fromRel, toRel)
	if fromRel != toRel {
		fmt.Fprintf(b, "rename from %s\nrename to %s\n", fromRel, toRel)
	}
	minus, plus = "a/"+fromRel, "b/"+toRel
	if from.None {
		minus = "/dev/null"
	} else if to.None {
		plus = "/dev/null"
	}
	return minus, plus
}

// lines: s cut after each "\n", a last line without one kept.
func lines(s string) []string {
	out := strings.SplitAfter(s, "\n")
	if out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

// changes: which lines of x and of y the shortest edit script changes,
// each run of them compacted as git's (compact).
func changes(x, y []string) (cx, cy []bool) {
	ids := map[string]int{}
	num := func(ls []string) []int {
		out := make([]int, len(ls))
		for i, l := range ls {
			id, ok := ids[l]
			if !ok {
				id = len(ids)
				ids[l] = id
			}
			out[i] = id
		}
		return out
	}
	a, b := num(x), num(y)
	cx, cy = make([]bool, len(a)), make([]bool, len(b))
	lo, ha, hb := 0, len(a), len(b) // the lines both begin and end with set aside
	for lo < ha && lo < hb && a[lo] == b[lo] {
		lo++
	}
	for ha > lo && hb > lo && a[ha-1] == b[hb-1] {
		ha, hb = ha-1, hb-1
	}
	ka, kb := kept(a, b, lo, ha, cx), kept(b, a, lo, hb, cy)
	m := newMyers(pick(a, ka), pick(b, kb))
	m.diff(0, len(ka), 0, len(kb), false)
	for i, c := range m.ca {
		cx[ka[i]] = c
	}
	for i, c := range m.cb {
		cy[kb[i]] = c
	}
	compact(a, b, cx, cy)
	compact(b, a, cy, cx)
	return cx, cy
}

// pick: the lines of a at the indexes is.
func pick(a []int, is []int) []int {
	out := make([]int, len(is))
	for i, at := range is {
		out[i] = a[at]
	}
	return out
}

// kept: the lines of a[lo:hi] the edit script is searched over, as git's
// xdl_cleanup_records keeps them; the others marked changed in c: a line
// b hasn't, and one b has many times (at least about the square root of
// a's length) where it stands among such lines and more of them have no
// match than many.
func kept(a, b []int, lo, hi int, c []bool) []int {
	inB := map[int]int{}
	for _, l := range b {
		inB[l]++
	}
	many := 1
	for n := len(a); n > 0; n >>= 2 {
		many <<= 1
	}
	many = min(many, 1024)
	dis := make([]int, len(a)) // 0: no match, 1: kept, 2: many matches
	for i := lo; i < hi; i++ {
		switch nm := inB[a[i]]; {
		case nm == 0:
			dis[i] = 0
		case nm >= many:
			dis[i] = 2
		default:
			dis[i] = 1
		}
	}
	var out []int
	for i := lo; i < hi; i++ {
		if dis[i] == 1 || dis[i] == 2 && !amongUnmatched(dis, i, lo, hi-1) {
			out = append(out, i)
		} else {
			c[i] = true
		}
	}
	return out
}

// amongUnmatched: the line i of many matches stands among lines of no or
// many matches on both sides, the unmatched ones more than a fourth of
// them, within 100 lines of it (git's xdl_clean_mmatch).
func amongUnmatched(dis []int, i, s, e int) bool {
	s, e = max(s, i-100), min(e, i+100)
	none, multi := 0, 1
	for r := 1; i-r >= s && dis[i-r] != 1; r++ {
		if dis[i-r] == 0 {
			none++
		} else {
			multi++
		}
	}
	if none == 0 {
		return false
	}
	noneAfter, multiAfter := 0, 1
	for r := 1; i+r <= e && dis[i+r] != 1; r++ {
		if dis[i+r] == 0 {
			noneAfter++
		} else {
			multiAfter++
		}
	}
	if noneAfter == 0 {
		return false
	}
	none, multi = none+noneAfter, multi+multiAfter
	return multi*4 < multi+none
}

// myers: Myers' linear-space search of a against b, as git's xdiff
// does it (xdl_recs_cmp, xdl_split: its order of diagonals, its ties, and
// its two ways of giving up the shortest script on a large change, so
// that its counts stay git's), marking the lines it takes away (ca) and
// adds (cb).
type myers struct {
	a, b     []int
	ca, cb   []bool
	fwd, bwd []int // by diagonal x-y, offset by off: the furthest x forward, the least backward
	off      int
	maxCost  int // past this many edits a split is taken where it got furthest
}

// git's xdiff's limits: a split past heurMin edits may be taken at a run
// of snakeRun equal lines that came kHeur times as far as its cost; past
// maxCostMin (or the square root of the lines) the furthest point is.
const (
	heurMin    = 256
	snakeRun   = 20
	kHeur      = 4
	maxCostMin = 256
)

// newMyers: the search of a against b, its limits as git's.
func newMyers(a, b []int) *myers {
	n := len(a) + len(b) + 3
	m := &myers{a: a, b: b, ca: make([]bool, len(a)), cb: make([]bool, len(b)), off: len(b) + 1}
	m.fwd, m.bwd = make([]int, n), make([]int, n)
	m.maxCost = 1
	for d := n; d > 0; d >>= 2 {
		m.maxCost <<= 1
	}
	m.maxCost = max(m.maxCost, maxCostMin)
	return m
}

// diff: the lines of a[x0:x1] and b[y0:y1] marked, the ends both share
// set aside, the rest split (split) and each half searched, the shortest
// script only where least says so.
func (m *myers) diff(x0, x1, y0, y1 int, least bool) {
	for x0 < x1 && y0 < y1 && m.a[x0] == m.b[y0] {
		x0, y0 = x0+1, y0+1
	}
	for x0 < x1 && y0 < y1 && m.a[x1-1] == m.b[y1-1] {
		x1, y1 = x1-1, y1-1
	}
	switch {
	case x0 == x1:
		for ; y0 < y1; y0++ {
			m.cb[y0] = true
		}
	case y0 == y1:
		for ; x0 < x1; x0++ {
			m.ca[x0] = true
		}
	default:
		x, y, lo, hi := m.split(x0, x1, y0, y1, least)
		m.diff(x0, x, y0, y, lo)
		m.diff(x, x1, y, y1, hi)
	}
}

// box: one split's search (xdl_split's state): the part of a and b, the
// diagonals each way reached, and whether a round passed a long run of
// equal lines.
type box struct {
	x0, x1, y0, y1         int
	dmin, dmax, fmid, bmid int
	fmin, fmax, bmin, bmax int
	odd, snake             bool
}

// split: where the script of a[x0:x1] against b[y0:y1] is cut in two
// (xdl_split), and whether each half must be the shortest.
func (m *myers) split(x0, x1, y0, y1 int, least bool) (x, y int, lo, hi bool) {
	bx := &box{x0: x0, x1: x1, y0: y0, y1: y1, dmin: x0 - y1, dmax: x1 - y0, fmid: x0 - y0, bmid: x1 - y1}
	bx.odd = (bx.fmid-bx.bmid)&1 != 0
	bx.fmin, bx.fmax, bx.bmin, bx.bmax = bx.fmid, bx.fmid, bx.bmid, bx.bmid
	m.fwd[m.off+bx.fmid], m.bwd[m.off+bx.bmid] = x0, x1
	for cost := 1; ; cost++ {
		bx.snake = false
		if x, y, ok := m.forward(bx); ok {
			return x, y, true, true
		}
		if x, y, ok := m.backward(bx); ok {
			return x, y, true, true
		}
		if least {
			continue
		}
		if bx.snake && cost > heurMin {
			if x, y, ok := m.forwardSnake(bx, cost); ok {
				return x, y, true, false
			}
			if x, y, ok := m.backwardSnake(bx, cost); ok {
				return x, y, false, true
			}
		}
		if cost >= m.maxCost {
			return m.furthest(bx)
		}
	}
}

// forward: one round of the search from the start, each diagonal a step
// further and along its equal lines; the point where it meets the search
// from the end, where it does.
func (m *myers) forward(bx *box) (x, y int, met bool) {
	f, o := m.fwd, m.off
	if bx.fmin > bx.dmin {
		bx.fmin--
		f[o+bx.fmin-1] = -1
	} else {
		bx.fmin++
	}
	if bx.fmax < bx.dmax {
		bx.fmax++
		f[o+bx.fmax+1] = -1
	} else {
		bx.fmax--
	}
	for d := bx.fmax; d >= bx.fmin; d -= 2 {
		i := f[o+d+1]
		if f[o+d-1] >= f[o+d+1] {
			i = f[o+d-1] + 1
		}
		prev, j := i, i-d
		for i < bx.x1 && j < bx.y1 && m.a[i] == m.b[j] {
			i, j = i+1, j+1
		}
		bx.snake = bx.snake || i-prev > snakeRun
		f[o+d] = i
		if bx.odd && bx.bmin <= d && d <= bx.bmax && m.bwd[o+d] <= i {
			return i, j, true
		}
	}
	return 0, 0, false
}

// backward: forward's twin from the end.
func (m *myers) backward(bx *box) (x, y int, met bool) {
	bk, o := m.bwd, m.off
	if bx.bmin > bx.dmin {
		bx.bmin--
		bk[o+bx.bmin-1] = math.MaxInt
	} else {
		bx.bmin++
	}
	if bx.bmax < bx.dmax {
		bx.bmax++
		bk[o+bx.bmax+1] = math.MaxInt
	} else {
		bx.bmax--
	}
	for d := bx.bmax; d >= bx.bmin; d -= 2 {
		i := bk[o+d+1] - 1
		if bk[o+d-1] < bk[o+d+1] {
			i = bk[o+d-1]
		}
		prev, j := i, i-d
		for i > bx.x0 && j > bx.y0 && m.a[i-1] == m.b[j-1] {
			i, j = i-1, j-1
		}
		bx.snake = bx.snake || prev-i > snakeRun
		bk[o+d] = i
		if !bx.odd && bx.fmin <= d && d <= bx.fmax && i <= m.fwd[o+d] {
			return i, j, true
		}
	}
	return 0, 0, false
}

// forwardSnake: the forward diagonal that got furthest for its cost,
// ending a run of snakeRun equal lines, where one did.
func (m *myers) forwardSnake(bx *box, cost int) (x, y int, ok bool) {
	best := 0
	for d := bx.fmax; d >= bx.fmin; d -= 2 {
		i := m.fwd[m.off+d]
		j := i - d
		v := (i - bx.x0) + (j - bx.y0) - abs(d-bx.fmid)
		if v > kHeur*cost && v > best && bx.x0+snakeRun <= i && i < bx.x1 && bx.y0+snakeRun <= j && j < bx.y1 {
			for k := 1; m.a[i-k] == m.b[j-k]; k++ {
				if k == snakeRun {
					best, x, y = v, i, j
					break
				}
			}
		}
	}
	return x, y, best > 0
}

// backwardSnake: forwardSnake's twin from the ends.
func (m *myers) backwardSnake(bx *box, cost int) (x, y int, ok bool) {
	best := 0
	for d := bx.bmax; d >= bx.bmin; d -= 2 {
		i := m.bwd[m.off+d]
		j := i - d
		v := (bx.x1 - i) + (bx.y1 - j) - abs(d-bx.bmid)
		if v > kHeur*cost && v > best && bx.x0 < i && i <= bx.x1-snakeRun && bx.y0 < j && j <= bx.y1-snakeRun {
			for k := 0; m.a[i+k] == m.b[j+k]; k++ {
				if k == snakeRun-1 {
					best, x, y = v, i, j
					break
				}
			}
		}
	}
	return x, y, best > 0
}

// furthest: the point either search got furthest to, the cost spent.
func (m *myers) furthest(bx *box) (x, y int, lo, hi bool) {
	x0, x1, y0, y1 := bx.x0, bx.x1, bx.y0, bx.y1
	fbest, fx := -1, -1
	for d := bx.fmax; d >= bx.fmin; d -= 2 {
		i := min(m.fwd[m.off+d], x1)
		j := i - d
		if y1 < j {
			i, j = y1+d, y1
		}
		if fbest < i+j {
			fbest, fx = i+j, i
		}
	}
	bbest, bxx := math.MaxInt, math.MaxInt
	for d := bx.bmax; d >= bx.bmin; d -= 2 {
		i := max(x0, m.bwd[m.off+d])
		j := i - d
		if j < y0 {
			i, j = y0+d, y0
		}
		if i+j < bbest {
			bbest, bxx = i+j, i
		}
	}
	if (x1+y1)-bbest < fbest-(x0+y0) {
		return fx, fbest - fx, true, false
	}
	return bxx, bbest - bxx, false, true
}

// abs: |n|.
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// compact: each run of changed lines of a (ca) slid as git's
// xdl_change_compact slides it without the indent heuristic: up as far as
// the same lines allow, then down as far, runs merging on the way, and
// back up to end where a change of b (cb, whose runs lie between the same
// unchanged lines) ends, if one was passed.
func compact(a, b []int, ca, cb []bool) {
	g, o := firstRun(ca), firstRun(cb)
	for {
		if g.end != g.start {
			var size, earliest int
			matching := -1
			for {
				size, matching = g.end-g.start, -1
				for g.up(a, ca) {
					o.previous(cb)
				}
				earliest = g.end
				if o.end > o.start {
					matching = g.end
				}
				for g.down(a, ca) {
					if o.next(cb); o.end > o.start {
						matching = g.end
					}
				}
				if size == g.end-g.start {
					break
				}
			}
			if g.end != earliest && matching != -1 {
				for o.end == o.start {
					g.up(a, ca)
					o.previous(cb)
				}
			}
		}
		if !g.next(ca) {
			return
		}
		o.next(cb)
	}
}

// run: the changed lines [start, end) of a text (an empty run between
// two unchanged lines too), as xdiff's group.
type run struct{ start, end int }

// firstRun: the run at the text's top.
func firstRun(c []bool) run {
	g := run{}
	for g.end < len(c) && c[g.end] {
		g.end++
	}
	return g
}

// next: the run after g; false at the text's end.
func (g *run) next(c []bool) bool {
	if g.end == len(c) {
		return false
	}
	g.start = g.end + 1
	g.end = g.start
	for g.end < len(c) && c[g.end] {
		g.end++
	}
	return true
}

// previous: the run before g.
func (g *run) previous(c []bool) {
	g.end = g.start - 1
	g.start = g.end
	for g.start > 0 && c[g.start-1] {
		g.start--
	}
}

// down: g one line down, where the line after it is its first line's
// equal (merging with the run it meets); false where it can't.
func (g *run) down(a []int, c []bool) bool {
	if g.end >= len(c) || a[g.start] != a[g.end] {
		return false
	}
	c[g.start], c[g.end] = false, true
	g.start, g.end = g.start+1, g.end+1
	for g.end < len(c) && c[g.end] {
		g.end++
	}
	return true
}

// up: g one line up, where the line before it is its last line's equal.
func (g *run) up(a []int, c []bool) bool {
	if g.start == 0 || a[g.start-1] != a[g.end-1] {
		return false
	}
	c[g.start-1], c[g.end-1] = true, false
	g.start, g.end = g.start-1, g.end-1
	for g.start > 0 && c[g.start-1] {
		g.start--
	}
	return true
}

// hunks: the changes of x and y (cx, cy) written as git's hunks, with
// context lines around each and two closer than twice that joined.
func hunks(b *strings.Builder, x, y []string, cx, cy []bool) {
	i, j := 0, 0
	for {
		// the next change, from the lines before it both share
		for i < len(x) && j < len(y) && !cx[i] && !cy[j] {
			i, j = i+1, j+1
		}
		if i == len(x) && j == len(y) {
			return
		}
		si, sj := max(i-context, 0), max(j-context, 0)
		ei, ej := hunkEnd(i, j, cx, cy)
		fmt.Fprintf(b, "@@ -%s +%s @@\n", span(si, ei-si), span(sj, ej-sj))
		writeHunk(b, x, y, cx, cy, si, sj, ei, ej)
		i, j = ei, ej
	}
}

// hunkEnd: where the hunk of the change at i and j ends: past its
// changes until more than twice context lines unchanged follow, or the
// texts end, with context lines after its last.
func hunkEnd(i, j int, cx, cy []bool) (int, int) {
	for {
		for i < len(cx) && cx[i] {
			i++
		}
		for j < len(cy) && cy[j] {
			j++
		}
		same := 0
		for i+same < len(cx) && j+same < len(cy) && !cx[i+same] && !cy[j+same] {
			same++
		}
		if i+same == len(cx) && j+same == len(cy) || same > 2*context {
			return i + min(same, context), j + min(same, context)
		}
		i, j = i+same, j+same
	}
}

// writeHunk: the lines of x[si:ei] and y[sj:ej], each run of changes its
// lines taken away first.
func writeHunk(b *strings.Builder, x, y []string, cx, cy []bool, si, sj, ei, ej int) {
	for i, j := si, sj; i < ei || j < ej; {
		switch {
		case i < ei && cx[i]:
			line(b, '-', x[i])
			i++
		case j < ej && cy[j]:
			line(b, '+', y[j])
			j++
		default:
			line(b, ' ', x[i])
			i, j = i+1, j+1
		}
	}
}

// span: a hunk's side as git writes it: its first line (from 1; the line
// before it where it has none) and, but for one, its count.
func span(start, n int) string {
	switch n {
	case 0:
		return fmt.Sprintf("%d,0", start)
	case 1:
		return fmt.Sprint(start + 1)
	}
	return fmt.Sprintf("%d,%d", start+1, n)
}

// line: one line of a hunk, git's mark after a last line without "\n".
func line(b *strings.Builder, mark byte, l string) {
	b.WriteByte(mark)
	b.WriteString(l)
	if !strings.HasSuffix(l, "\n") {
		b.WriteString("\n\\ No newline at end of file\n")
	}
}
