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
