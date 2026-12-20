//go:build faultpoints && unix

package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
)

// formatFaultEnv: where the test binary, run again by
// TestFormatKillLoopEqualsUnkilledRun, finds the wiki it formats.
const formatFaultEnv = "ZONE_FORMAT_FAULT_DIR"

// Killed at each of the format's points in turn (ZONE_FAULT=format:<n>:kill,
// the matrix's build: each step of the stage, each step of the switch,
// each of its renames), the run after it formats the wiki as a run never
// killed does: the same files, modes and repositories' heads, the same
// archive. The loop ends at the first n the run passes unkilled.
func TestFormatKillLoopEqualsUnkilledRun(t *testing.T) {
	if dir := os.Getenv(formatFaultEnv); dir != "" {
		os.Exit(formatSwitchMainIn(dir, "--unserved"))
	}
	template, _ := formatSwitchWiki(t, true)
	ref, getenv := formatSwitchCopy(t, template)
	if code, out, errs := formatStageRun(t, getenv, nil, "--unserved"); code != 0 {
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
		if code, out, errs := formatStageRun(t, getenv, nil, "--unserved"); code != 0 {
			t.Fatalf("killed at point %d, the next run: exit %d: %s %s", n, code, out, errs)
		}
		formatFrameSame(t, want, formatSwitchSnapshot(t, dir))
	}
}
