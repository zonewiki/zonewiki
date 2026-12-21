package probetest

import (
	"fmt"
	"testing"
)

// probetestRecorder: a testing.TB that keeps what Errorf was told.
type probetestRecorder struct {
	testing.TB
	errs []string
}

func (r *probetestRecorder) Errorf(format string, args ...any) {
	r.errs = append(r.errs, fmt.Sprintf(format, args...))
}

// TestTheProbeFailsOnAnUnseenPlaceAskedWhileArmed: a rel of each of the
// nine places told the store inside Unseen fails the test, one outside
// them or outside Unseen doesn't, and the triples' names are of equal
// length.
func TestTheProbeFailsOnAnUnseenPlaceAskedWhileArmed(t *testing.T) {
	r := &probetestRecorder{TB: t}
	p := New(r)
	p.Routed("zqmade/x")
	p.Unseen(func() {
		for _, f := range Places() {
			p.Routed(f + "/" + Page)
		}
		p.Routed("main/x")
		p.Routed("zqmadex/y")
		p.Routed(ReadOnly + "/x")
	})
	if len(r.errs) != len(Places()) {
		t.Errorf("the probe failed %d times, want %d: %q", len(r.errs), len(Places()), r.errs)
	}
	for _, tr := range Triples {
		if len(tr.Made) != len(tr.Unmade) || len(tr.Made) != len(tr.Absent) {
			t.Errorf("%v: names of unequal length", tr)
		}
	}
	if got := Swap("zqlist/a and ~/carol/home/b"); got != "PLACE/a and PLACE/b" {
		t.Errorf("Swap = %q", got)
	}
}
