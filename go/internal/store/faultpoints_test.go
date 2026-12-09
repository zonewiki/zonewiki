//go:build faultpoints

package store

import (
	"os"
	"os/exec"
	"testing"
)

// The fault point of the matrix's build stops Land at each of its steps as
// a test's Steps does: at sync and commit an error, the page uncommitted
// and alice's draft, no hook; at tell the commit stands, nil, no hook.
// Each step in a process of its own (this test run again), whose start
// reads ZONE_FAULT as Zonewiki's does: the point is set once, at start.
func TestLandAsksTheFaultPointAtEachStep(t *testing.T) {
	if stop := Step(os.Getenv("FAULTPOINTS_TEST_STEP")); stop != "" {
		landUnderFault(t, stop)
		return
	}
	for _, stop := range []Step{StepSync, StepCommit, StepTell} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestLandAsksTheFaultPointAtEachStep$", "-test.count=1", "-test.v")
		cmd.Env = append(os.Environ(), "ZONE_FAULT="+string(stop)+":1:fail", "FAULTPOINTS_TEST_STEP="+string(stop))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("fault at %s: %v\n%s", stop, err, out)
		}
	}
}

// landUnderFault: Land of a page, in the process whose fault point stops
// it at stop, held to what a stop there leaves.
func landUnderFault(t *testing.T, stop Step) {
	r := landStopped(t, true, "")
	if stop == StepTell {
		if r.err != nil || r.sha == "" || !r.committed(t) || len(r.hooked) != 0 {
			t.Errorf("fault at tell: %q, %v; committed %v, hooked %v", r.sha, r.err, r.committed(t), r.hooked)
		}
		return
	}
	if r.err == nil || r.committed(t) || r.st.DraftAuthor(r.path) != "alice" || len(r.hooked) != 0 {
		t.Errorf("fault at %s: %v; committed %v, draft of %q, hooked %v", stop, r.err, r.committed(t), r.st.DraftAuthor(r.path), r.hooked)
	}
}
