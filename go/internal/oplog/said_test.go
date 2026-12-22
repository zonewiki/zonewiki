package oplog

import (
	"strings"
	"testing"
)

// A failure is logged once per cause: not again while it lasts, nor where
// another kind of question meets the same cause; again when the cause
// changes, and when the kind that failed answered in between, another's
// answer ending nothing.
func TestSaidLogsAFailureOncePerCause(t *testing.T) {
	var s Said
	for i, c := range []struct {
		do   func()
		want string
	}{
		{func() { s.Failed("dev", "pages", "dev: shut") }, "dev: shut"},
		{func() { s.Failed("dev", "pages", "dev: shut") }, ""},
		{func() { s.Failed("dev", "files", "dev: shut") }, ""},
		{func() { s.Failed("dev", "history", "dev: torn") }, "dev: torn"},
		{func() { s.Failed("dev", "pages", "dev: shut") }, ""},
		{func() { s.Failed("zeta", "pages", "dev: shut") }, "dev: shut"},
		{func() { s.Failed("dev", "pages", "dev: gone") }, "dev: gone"},
		{func() { s.Answered("dev", "pages"); s.Failed("dev", "history", "dev: torn") }, ""},
		{func() { s.Failed("dev", "pages", "dev: gone") }, "dev: gone"},
	} {
		if got := strings.TrimSuffix(strings.TrimPrefix(oplogStderrOf(t, c.do), "Zonewiki: "), "\n"); got != c.want {
			t.Errorf("step %d logged %q, want %q", i+1, got, c.want)
		}
	}
}

// Whatever kind of question answers, the cause it failed by is over for
// every kind that met it: the next failure by it is logged, asked by any.
func TestSaidLogsACauseAgainOnceAnyKindAnswered(t *testing.T) {
	var s Said
	oplogStderrOf(t, func() {
		s.Failed("dev", "pages", "dev: shut")
		s.Failed("dev", "grep", "dev: shut")
		s.Answered("dev", "pages")
	})
	for _, want := range []int{1, 0} {
		if got := strings.Count(oplogStderrOf(t, func() { s.Failed("dev", "pages", "dev: shut") }), "dev: shut"); got != want {
			t.Errorf("logged %d times, want %d", got, want)
		}
	}
}
