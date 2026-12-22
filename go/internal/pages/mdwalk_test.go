package pages

import (
	"math/rand"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
)

// bareEnds says of every position a destination can start at what reading
// on from there says: the run up to a space or a ")" that closes none
// opened in it, an escaped character part of it.
func TestBareEndsAreWhereReadingFromEachPlaceEnds(t *testing.T) {
	t.Parallel()
	read := func(s string, p int) int {
		opened := 0
		for i := p; i < len(s); i++ {
			switch c := s[i]; {
			case c == '\\' && i+1 < len(s) && mdPunct(s[i+1]):
				i++
			case c == '(':
				opened++
			case c == ')' && opened == 0:
				return i
			case c == ')':
				opened--
			case mdSpace(c):
				return i
			}
		}
		return len(s)
	}
	r := rand.New(rand.NewSource(1))
	for range 20000 {
		b := make([]byte, r.Intn(24))
		for i := range b {
			b[i] = `(()) \\a]`[r.Intn(9)]
		}
		s := string(b)
		ends := bareEnds(s)
		for p := range len(s) + 1 {
			if p > 0 && s[p-1] == '\\' {
				continue // no destination starts after a backslash
			}
			if got, want := int(ends[p]), read(s, p); got != want {
				t.Fatalf("%q from %d: %d, want %d", s, p, got, want)
			}
		}
	}
}

// Finding a page's uploads costs in proportion to its text, however its
// links nest: a megabyte of them is read in well under a second, not in
// minutes (by the square of its length), as a move reads it several times
// while every other page write waits. Eight times the text may take four
// times eight times as long, half of what the square would: a limit in
// seconds alone fails on a busy machine and under the race detector.
func TestUploadsAreFoundInProportionToTheText(t *testing.T) {
	t.Parallel()
	took := func(part string, size int) time.Duration {
		text := strings.Repeat(part, size/len(part)) + strings.Repeat(")", size/len(part))
		at := time.Now()
		UploadRefs(text, "wiki.example.org", nil)
		for _, r := range relativeUploadRefs(text, nil) {
			pagefiles.ResolveUploadIn(place.SpaceStores, place.Everyone(), "main/x", r.link)
		}
		return time.Since(at)
	}
	for _, part := range []string{"](", "](x", "]:", "[x]: ", "](x)", "](<", "](/", "\\"} {
		var small, large time.Duration
		for range 3 { // other work on the machine may fall on one of the two
			small, large = took(part, 1<<15), took(part, 1<<18)
			if large < time.Second || large < 32*small {
				break
			}
		}
		if large >= time.Second && large >= 32*small {
			t.Errorf("32 KB of %q took %v, 256 KB %v", part, small, large)
		}
	}
}
