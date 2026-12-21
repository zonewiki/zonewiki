//go:build unix

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/store"
)

// formatReposList: the list of the repositories Zonewiki made in the
// wiki's folder dir, as its file holds it.
func formatReposList(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, ".zone", store.ReposListName))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The switch puts every space's repository on the list of those Zonewiki
// made (format, its first commit), the list made whole: a line the old
// .zone carried in (one nobody made) doesn't stay. A run stopped in the
// switch before or after the list is written, run again, ends with the
// same list as a run never stopped.
func TestFormatSwitchWritesRepos(t *testing.T) {
	template, _ := formatSwitchWiki(t, true)
	formatFrameWrite(t, template, ".zone/"+store.ReposListName, "ops\tformat\t\n")
	ref, getenv := formatSwitchCopy(t, template)
	if code, out, errs := formatStageRun(t, getenv, nil, "--unserved"); code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, errs)
	}
	want := formatReposList(t, ref)
	for _, key := range []string{"main", "dev", "~/alice/home"} {
		first, err := exec.Command("git", "-C", filepath.Join(ref, filepath.FromSlash(key)), "rev-list", "--max-parents=0", "HEAD").Output()
		if line := key + "\tformat\t" + strings.TrimSpace(string(first)) + "\n"; err != nil || !strings.Contains(want, line) {
			t.Errorf("list %q, want the line %q (%v)", want, line, err)
		}
	}
	if strings.Contains(want, "ops") {
		t.Errorf("list %q keeps the line the old .zone carried in", want)
	}
	for _, step := range []string{formatIndexDir, "repos list", "about"} {
		dir, getenv := formatSwitchCopy(t, template)
		if code, _, errs := formatStageRun(t, getenv, formatSwitchStopAt(step), "--unserved"); code != formatExitSwitch {
			t.Fatalf("at %s: exit %d: %s", step, code, errs)
		}
		if code, out, errs := formatStageRun(t, getenv, nil, "--unserved"); code != 0 {
			t.Fatalf("after %s: exit %d: %s %s", step, code, out, errs)
		}
		if got := formatReposList(t, dir); got != want {
			t.Errorf("after a stop at %s the list is %q, want %q", step, got, want)
		}
	}
}
