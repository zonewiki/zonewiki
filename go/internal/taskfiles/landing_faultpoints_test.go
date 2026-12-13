//go:build faultpoints

package taskfiles

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// A task write on the real store (a git store keeping no history), its
// n-th placing stopped by the fault point of the matrix's build
// (ZONE_FAULT=write:<n>:fail|kill, in a process of its own), for every n
// the write comes to: failed, the store takes it back, every file as it
// was (all or none); killed, every task is in a file of the space it
// was in or went to, never in none.
func TestATaskWriteStoppedByTheFaultPoint(t *testing.T) {
	if root := os.Getenv("LANDING_FAULT_DIR"); root != "" {
		err := landingFaultWrite(t, root)
		fmt.Printf("the write: %v\n", err)
		return
	}
	reached := 0
	for n := 1; n < 40; n++ {
		stopped := false
		for _, how := range []string{"fail", "kill"} {
			f := landingFaultSeed(t)
			before := f.look(t)
			cmd := exec.Command(os.Args[0], "-test.run=^TestATaskWriteStoppedByTheFaultPoint$", "-test.count=1", "-test.v")
			cmd.Env = append(os.Environ(), fmt.Sprintf("ZONE_FAULT=write:%d:%s", n, how), "LANDING_FAULT_DIR="+f.root)
			out, _ := cmd.CombinedOutput()
			if !bytes.Contains(out, []byte(fmt.Sprintf("fault point write %d", n))) {
				continue
			}
			stopped = true
			after := f.look(t)
			if how == "fail" {
				if !strings.Contains(string(out), "the write: ") || strings.Contains(string(out), "the write: <nil>") {
					t.Errorf("failed at %d: %s", n, out)
				}
				if changed := changedFiles(partRun{before: before, after: after}); len(changed) > 0 {
					t.Errorf("failed at %d: changed %q: not all or none", n, changed)
				}
				continue
			}
			for id, was := range before.tasks {
				if len(after.tasks[id]) == 0 {
					t.Errorf("killed at %d: %s is in no file", n, id)
				}
				for _, h := range after.tasks[id] {
					if h.owner != was[0].owner && h.owner != garden && !h.owner.Shared() {
						t.Errorf("killed at %d: %s in %q's files", n, id, h.owner)
					}
				}
			}
		}
		if !stopped {
			break
		}
		reached = n
	}
	if reached < 5 {
		t.Errorf("the fault point stopped %d placings only", reached)
	}
	t.Logf("stopped at each of %d placings", reached)
}
