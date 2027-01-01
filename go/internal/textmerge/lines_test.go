package textmerge

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// diffLinesSides: the two texts a diff's lines hold.
func diffLinesSides(ls []Line) (before, after string) {
	var b, a strings.Builder
	for _, l := range ls {
		text := l.Text
		if !l.Unended {
			text += "\n"
		}
		if l.Change != Added {
			b.WriteString(text)
		}
		if l.Change != Removed {
			a.WriteString(text)
		}
	}
	return b.String(), a.String()
}

func TestDiffLines(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		before, after string
		want          []Line
	}{
		"both empty":         {"", "", nil},
		"from empty":         {"", "a\nb\n", []Line{{Added, "a", false}, {Added, "b", false}}},
		"to empty":           {"a\n", "", []Line{{Removed, "a", false}}},
		"empty to a break":   {"", "\n", []Line{{Added, "", false}}},
		"the same":           {"a\nb", "a\nb", []Line{{Kept, "a", false}, {Kept, "b", true}}},
		"a line changed":     {"a\nb\nc\n", "a\nB\nc\n", []Line{{Kept, "a", false}, {Removed, "b", false}, {Added, "B", false}, {Kept, "c", false}}},
		"removed come first": {"a\nb\n", "A\nB\n", []Line{{Removed, "a", false}, {Removed, "b", false}, {Added, "A", false}, {Added, "B", false}}},
		"CRLF to LF":         {"a\r\nb\n", "a\nb\n", []Line{{Removed, "a\r", false}, {Added, "a", false}, {Kept, "b", false}}},
		"last break gone":    {"a\nb\n", "a\nb", []Line{{Kept, "a", false}, {Removed, "b", false}, {Added, "b", true}}},
		"last break come":    {"a", "a\n", []Line{{Removed, "a", true}, {Added, "a", false}}},
		"only LF ends a line": {"a\rb\u2028c\u2029d\x00", "a\rb\u2028c\u2029d\x00\n",
			[]Line{{Removed, "a\rb\u2028c\u2029d\x00", true}, {Added, "a\rb\u2028c\u2029d\x00", false}}},
	} {
		if got := DiffLines(c.before, c.after); !slices.Equal(got, c.want) {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

// Nothing is folded: far from a change too, a diff's lines hold both texts
// to the byte, and a text that differs has a line that says so.
func TestDiffLinesHoldBothTextsWhole(t *testing.T) {
	t.Parallel()
	seed := rand.Uint64()
	r := rand.New(rand.NewPCG(seed, 1))
	for range 1000 {
		base := textmergeText(r, r.IntN(60))
		before, after := textmergeJoin(r, base), textmergeEdit(r, base)
		ls := DiffLines(before, after)
		if b, a := diffLinesSides(ls); b != before || a != after {
			t.Fatalf("seed %d: %q to %q came as %q to %q", seed, before, after, b, a)
		}
		if changed := slices.ContainsFunc(ls, func(l Line) bool { return l.Change != Kept }); changed != (before != after) {
			t.Fatalf("seed %d: %q to %q: a change shown: %v", seed, before, after, changed)
		}
	}
}

// Long texts too, past where textdiff stops seeking the shortest script:
// with no line in common, and with the same lines in another order.
func TestDiffLinesOfLongTexts(t *testing.T) {
	t.Parallel()
	const n = 100000
	var a, b, c strings.Builder
	for i, j := range rand.New(rand.NewPCG(7, 8)).Perm(n) {
		a.WriteString("a " + strconv.Itoa(i) + "\n")
		b.WriteString("b " + strconv.Itoa(i) + "\n")
		c.WriteString("a " + strconv.Itoa(j) + "\n")
	}
	for name, after := range map[string]string{"nothing in common": b.String(), "in another order": c.String()} {
		if x, y := diffLinesSides(DiffLines(a.String(), after)); x != a.String() || y != after {
			t.Errorf("%s: the lines aren't the two texts", name)
		}
	}
}
