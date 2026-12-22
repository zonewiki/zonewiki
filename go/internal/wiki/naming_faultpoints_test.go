//go:build faultpoints

package wiki

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// A start that names the wiki, killed at each of its writes in turn, the
// durable ones (the format file, .zone/repos, the main space's file) and
// the others (the fault matrix's build: ZONE_FAULT=<step>:<n>:kill, in a process of its
// own, the test run again, as Zonewiki's start reads it), is finished by
// the next start: the wiki named, in format 4. Until a start runs through
// without reaching the nth write.
func TestNamingKilledAtEachWriteIsFinishedByTheNextStart(t *testing.T) {
	if dir := os.Getenv("NAMING_FAULT_DIR"); dir != "" {
		namingFaultStart(t, os.Getenv("ZONE_FAULT") == "")
		return
	}
	durable := namingFaultKills(t, "durable")
	for _, file := range []string{store.FormatFileName, ".zone/" + store.ReposListName, people.SpaceFileName(place.MainSpaceFile)} {
		if !strings.Contains(durable, "/"+file+"\"") {
			t.Errorf("no kill at the write of %s: a naming's kill there isn't tested\n%s", file, durable)
		}
	}
	namingFaultKills(t, "write")
}

// namingFaultKills: a start naming a new wiki killed at its nth write that
// asks the fault point step, for each n, and the next start seen to
// finish it; the fault points reached, a line each.
func namingFaultKills(t *testing.T, step string) (reached string) {
	t.Helper()
	for n := 1; ; n++ {
		if n > 60 {
			t.Fatal("a start with more than 60 writes: the loop doesn't end")
		}
		wk := namingWiki(t, true)
		wk.Settle()
		out, err := namingFaultRun(wk.Store.Cfg.Data, step+":"+strconv.Itoa(n)+":kill")
		if !strings.Contains(out, "fault point "+step) {
			if err != nil {
				t.Fatalf("%s %d not reached, and the start failed: %v\n%s", step, n, err, out)
			}
			return reached // every write of the start was a kill point
		}
		for line := range strings.Lines(out) {
			if strings.HasPrefix(line, "fault point") {
				t.Log(strings.TrimSpace(line))
				reached += line
			}
		}
		if out, err := namingFaultRun(wk.Store.Cfg.Data, ""); err != nil {
			t.Errorf("killed at %s %d, the next start: %v\n%s", step, n, err, out)
		}
	}
}

// namingFaultRun: this test run again as a start of the wiki in dir, with
// ZONE_FAULT=fault ("": none); its output and error.
func namingFaultRun(dir, fault string) (string, error) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestNamingKilledAtEachWriteIsFinishedByTheNextStart$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), "NAMING_FAULT_DIR="+dir, "ZONE_DATA="+dir, "ZONE_FAULT="+fault)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// namingFaultStart: Zonewiki's start of the wiki in ZONE_DATA, as main
// makes it; where it is to finish (no fault point), the wiki named after.
func namingFaultStart(t *testing.T, finishes bool) {
	wk := NewWiki()
	s := wk.OpenFolder(false)
	format, kind := wk.StartFromSettings(s)
	wk.MakeReady(format, kind)
	wk.Settle()
	if !finishes {
		return
	}
	if kind == store.NotNamed {
		t.Error("the start found the wiki not named")
	}
	namingNamed(t, wk)
}
