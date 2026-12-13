//go:build faultpoints

package store

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/storage"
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

// A landing that removes a hand file in a "_" folder and then writes a
// page, killed after the removal moved its file aside and before the page
// is placed (ZONE_FAULT=write:<n>:kill, in a process of its own: the nth
// write point is the page's placing): the removed file lies in the
// landing's aside folder, the removal stands uncommitted (B6.1's kill
// rule), the page as it was, and git sees nothing under .zone; the next
// start clears the folder (content's SweepAtStart, its own test).
func TestLandKilledAfterASetAsideKeepsItOutOfGit(t *testing.T) {
	if dir := os.Getenv("ASIDE_KILL_DIR"); dir != "" {
		asideKillLand(t, dir)
		return
	}
	st := textGitRepo(t)
	textGitWrite(t, st, "place/_x/a.pdf", "pdf")
	textGitWrite(t, st, "index.md", "# Home\n")
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "first"}} {
		if r := st.RunGit(args...); r.Code != 0 {
			t.Fatalf("git %s: %s", args[0], r.Stderr)
		}
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestLandKilledAfterASetAsideKeepsItOutOfGit$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), "ZONE_FAULT=write:2:kill", "ASIDE_KILL_DIR="+st.Cfg.Data)
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "fault point write 2 (\""+filepath.Join(st.Cfg.Data, "index.md")) {
		t.Fatalf("not killed at the page's placing: %v\n%s", err, out)
	}
	asides, _ := filepath.Glob(filepath.Join(st.Cfg.Data, ".zone", "aside", "*", "0"))
	if b, err := os.ReadFile(strings.Join(asides, "")); len(asides) != 1 || err != nil || string(b) != "pdf" {
		t.Errorf("set aside: %q (%q, %v); want the removed file", asides, b, err)
	}
	if b, _ := os.ReadFile(filepath.Join(st.Cfg.Data, "index.md")); string(b) != "# Home\n" {
		t.Errorf("index.md holds %q", b)
	}
	status := st.RunGit("status", "--porcelain", "--untracked-files=all")
	if status.Code != 0 || strings.Contains(status.Stdout, ".zone") || !strings.Contains(status.Stdout, "D place/_x/a.pdf") {
		t.Errorf("git status after the kill: %q, %s", status.Stdout, status.Stderr)
	}
}

// asideKillLand: the store of the wiki in dir opened as a start opens
// it, and the landing TestLandKilledAfterASetAsideKeepsItOutOfGit kills.
func asideKillLand(t *testing.T, dir string) {
	st, err := NewIn(dir, nil, "", func(Commit) {}, func() {}, func(old, s *Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	st.Cfg.GitEnabled = true
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	text := "# New\n"
	_, err = st.LandWrites(context.Background(), Landing{User: "alice", Message: "m", Writes: []storage.Write{
		{Rel: "place/_x/a.pdf"}, {Rel: "index.md", Text: &text}}})
	t.Fatalf("not killed: %v", err)
}
