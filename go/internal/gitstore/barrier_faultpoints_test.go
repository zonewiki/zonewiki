//go:build faultpoints

package gitstore

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// A task's move (b.md gains it, the barrier, a.md loses it) killed at
// each placing (ZONE_FAULT=write:<n>:kill, in a process of its own):
// killed before the barrier, the old files hold the task; after it,
// b.md holds it durably and a.md still does (in two files at worst,
// never in none).
func TestGitstoreLandKilledAroundItsBarrier(t *testing.T) {
	if dir := os.Getenv("BARRIER_KILL_DIR"); dir != "" {
		_, err := gitBarrierOpen(t, dir).Land(context.Background(), gitBarrierMove())
		t.Fatalf("not killed: %v", err)
	}
	for n, want := range map[int][2]string{1: {"t\n", "\n"}, 2: {"t\n", "t\n"}} {
		st := gitBarrierOpen(t, "")
		cmd := exec.Command(os.Args[0], "-test.run=^TestGitstoreLandKilledAroundItsBarrier$", "-test.count=1", "-test.v")
		cmd.Env = append(os.Environ(), fmt.Sprintf("ZONE_FAULT=write:%d:kill", n), "BARRIER_KILL_DIR="+st.root)
		out, err := cmd.CombinedOutput()
		if err == nil || !strings.Contains(string(out), fmt.Sprintf("fault point write %d", n)) {
			t.Fatalf("write %d: not killed: %v\n%s", n, err, out)
		}
		if got := gitBarrierTexts(t, st); got != want {
			t.Errorf("killed at write %d (%s): left %q, want %q", n, []string{"", "b.md's gain", "a.md's loss"}[n], got, want)
		}
	}
}
