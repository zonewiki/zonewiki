//go:build faultpoints && unix

package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// formatFaultEnv: where the test binary, run again by
// TestFormatKillLoopEqualsUnkilledRun, finds the wiki it formats.
const formatFaultEnv = "ZONE_FORMAT_FAULT_DIR"

// Killed at each of the format's points in turn (ZONE_FAULT=format:<n>:kill,
// the matrix's build: each step of the stage, each step of the switch,
// each of its renames), and the run after it killed once more at its
// second point (formatFaultKillAgain: inside a resume), the run after
// those formats the wiki as a run never killed does, the root saying 4
// from before anything moves (formatSwitchGuardFirst): the same files,
// modes, repositories (heads, status, config) and archive. After each
// kill Zonewiki 0.8 is started too, and what it leaves before it refuses
// is there (formatSwitchOldStart). The loop ends at the first n the run passes unkilled.
func TestFormatKillLoopEqualsUnkilledRun(t *testing.T) {
	if dir := os.Getenv(formatFaultEnv); dir != "" {
		os.Exit(formatSwitchMainIn(dir))
	}
	template, _ := formatSwitchWiki(t, true)
	// A main space's folder ~ and alice's private page: the rename of ~
	// into the archive comes before the one that makes ~/alice for
	// ~/alice/home, so a kill once that folder is made leaves ~ there
	// again (renameRefilled's folders alone).
	for rel, text := range map[string]string{"~/note.md": "# Note\n", "spaces/~/alice/p.md": "# P\n", "_assets/pic.png": "PIC",
		".zone/watch/alice.json": `{"watch": {}, "seen": {"spaces/dev/b": {"at": 1, "sha": "o"}}}`} {
		formatFrameWrite(t, template, rel, text)
	}
	formatFrameCommit(t, template)
	ref, getenv := formatSwitchCopy(t, template)
	if code, out, errs := formatStageRun(t, getenv, nil); code != 0 {
		t.Fatalf("unkilled: exit %d: %s %s", code, out, errs)
	}
	want := formatSwitchSnapshot(t, ref)
	for n := 1; ; n++ {
		if n > 500 {
			t.Fatal("still killed at point 500: the loop doesn't end")
		}
		dir, getenv := formatSwitchCopy(t, template)
		cmd := exec.Command(os.Args[0], "-test.run=^TestFormatKillLoopEqualsUnkilledRun$", "-test.count=1")
		cmd.Env = append(os.Environ(), formatFaultEnv+"="+dir, "ZONE_FAULT=format:"+strconv.Itoa(n)+":kill")
		var errs bytes.Buffer
		cmd.Stderr = &errs
		err := cmd.Run()
		if !strings.Contains(errs.String(), "fault point format "+strconv.Itoa(n)+" ") {
			if err != nil {
				t.Fatalf("point %d: no fault, but ended %v: %s", n, err, errs.String())
			}
			formatFrameSame(t, want, formatSwitchSnapshot(t, dir))
			if n < 20 {
				t.Errorf("only %d points: the switch's renames aren't all points", n-1)
			}
			return
		}
		if exit := (*exec.ExitError)(nil); !errors.As(err, &exit) || exit.ExitCode() != -1 {
			t.Fatalf("point %d: not killed: %v: %s", n, err, errs.String())
		}
		formatSwitchGuardFirst(t, dir, "point "+strconv.Itoa(n))
		formatSwitchOldStart(t, dir) // 0.8 started after each kill, refused by the guard
		formatFaultKillAgain(t, dir, n)
		formatSwitchOldStart(t, dir)
		late := formatSwitchRenamed(t, dir)
		if code, out, errs := formatStageRun(t, getenv, nil); code != 0 {
			t.Fatalf("killed at point %d, the next run: exit %d: %s %s", n, code, out, errs)
		}
		if late { // left to lie: a formatted wiki's start passes over it
			if err := os.Remove(filepath.Join(dir, "_assets")); err != nil {
				t.Errorf("point %d: the refused start's _assets/: %v", n, err)
			}
		}
		formatFrameSame(t, want, formatSwitchSnapshot(t, dir))
	}
}

// formatFaultKillAgain: the test binary run again on the wiki in dir,
// killed at its second point (ZONE_FAULT=format:2:kill): after a kill
// at point n in the switch, a kill inside the resume. A run that passes
// fewer points finishes, exit 0.
func formatFaultKillAgain(t *testing.T, dir string, n int) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestFormatKillLoopEqualsUnkilledRun$", "-test.count=1")
	cmd.Env = append(os.Environ(), formatFaultEnv+"="+dir, "ZONE_FAULT=format:2:kill")
	var errs bytes.Buffer
	cmd.Stderr = &errs
	err := cmd.Run()
	if !strings.Contains(errs.String(), "fault point format 2 ") {
		if err != nil {
			t.Fatalf("point %d, then the next run: no fault, but ended %v: %s", n, err, errs.String())
		}
		return
	}
	if exit := (*exec.ExitError)(nil); !errors.As(err, &exit) || exit.ExitCode() != -1 {
		t.Fatalf("point %d, then the next run at its point 2: not killed: %v: %s", n, err, errs.String())
	}
}
